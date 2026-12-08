// Package fakeapi is an in-memory fake of the Coalesce Quality public API for
// unit tests. It runs a gRPC server on a bufconn listener.
//
// The fake copies only the API behaviour that the provider depends on: etags,
// partial merge of upserts, config namespaces, validate_only, the delete of an
// unknown object and the canonical form of a ResolverQL expression. It does not
// check the API rules (buf.validate constraints), except a few that a test of
// the provider needs.
package fakeapi

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/alerts/services/v2/servicesv2grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/dataproducts/v2/dataproductsv2grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/members/v1/membersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/v2/domainsv2grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/coordinates/v1/coordinatesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/entities/v1/entitiesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/folders/v1/foldersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/resolve/v1/resolvev1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/integrations/v1/integrationsv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/queries/v1/queriesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/users/v1/usersv1grpc"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	domainsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/v2"
	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	foldersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/folders/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
)

// Server is the state of the fake API. All methods are safe for concurrent use.
type Server struct {
	mu sync.Mutex

	legacy   bool
	etagSeq  int
	failures map[string][]error
	requests map[string][]proto.Message

	owners       map[string]*ownersv1.Owner
	ownerships   map[string]*ownersv1.Ownership
	dataproducts map[string]*dataproductsv2.Dataproduct
	domains      map[string]*domainsv2.Domain
	members      map[string]map[string]bool // domain id -> user ids
	alerts       map[string]*alertsv2.Alert // by fqn
	users        map[string]*usersv1.User   // by id
	callerUserID string
	entities     map[string]bool   // known paths
	aliases      map[string]string // identifier key -> path
	sqlTables    map[string][]*coordinatesv1.DatabaseCoordinates
	noEntityIDs  bool

	entityInfo     map[string]*entitiesv1.Entity // by entity id
	folders        map[string]*foldersv1.Folder  // by folder entity id
	folderChildren map[string][]string           // parent id ("" for the roots) -> folder ids
	breadcrumbs    map[string][][]string         // entity id -> breadcrumbs of folder ids
	integrations   []*integrationsv1.Integration
	queryResults   map[string][]string // canonical resolver_ql -> entity ids

	ownersSrv
	dataproductsSrv
	domainsSrv
	membersSrv
	alertsSrv
	usersSrv
	resolveSrv
	queriesSrv
	coordinatesSrv
	entitiesSrv
	foldersSrv
	integrationsSrv
}

// New returns an empty fake with the namespace rules of the current server.
func New() *Server {
	s := &Server{
		failures:     map[string][]error{},
		requests:     map[string][]proto.Message{},
		owners:       map[string]*ownersv1.Owner{},
		ownerships:   map[string]*ownersv1.Ownership{},
		dataproducts: map[string]*dataproductsv2.Dataproduct{},
		domains:      map[string]*domainsv2.Domain{},
		members:      map[string]map[string]bool{},
		alerts:       map[string]*alertsv2.Alert{},
		users:        map[string]*usersv1.User{},
		entities:     map[string]bool{},
		aliases:      map[string]string{},
		sqlTables:    map[string][]*coordinatesv1.DatabaseCoordinates{},

		entityInfo:     map[string]*entitiesv1.Entity{},
		folders:        map[string]*foldersv1.Folder{},
		folderChildren: map[string][]string{},
		breadcrumbs:    map[string][][]string{},
		queryResults:   map[string][]string{},
	}
	s.ownersSrv.s = s
	s.dataproductsSrv.s = s
	s.domainsSrv.s = s
	s.membersSrv.s = s
	s.alertsSrv.s = s
	s.usersSrv.s = s
	s.resolveSrv.s = s
	s.queriesSrv.s = s
	s.coordinatesSrv.s = s
	s.entitiesSrv.s = s
	s.foldersSrv.s = s
	s.integrationsSrv.s = s
	return s
}

// Register adds every service of the fake to g.
func (s *Server) Register(g *grpc.Server) {
	ownersv1grpc.RegisterOwnersServiceServer(g, &s.ownersSrv)
	dataproductsv2grpc.RegisterDataproductsServiceServer(g, &s.dataproductsSrv)
	domainsv2grpc.RegisterDomainsServiceServer(g, &s.domainsSrv)
	membersv1grpc.RegisterDomainMembersServiceServer(g, &s.membersSrv)
	servicesv2grpc.RegisterAlertsServiceServer(g, &s.alertsSrv)
	usersv1grpc.RegisterUsersServiceServer(g, &s.usersSrv)
	resolvev1grpc.RegisterIdentifierResolveServiceServer(g, &s.resolveSrv)
	queriesv1grpc.RegisterQueriesServiceServer(g, &s.queriesSrv)
	coordinatesv1grpc.RegisterDatabaseCoordinatesServiceServer(g, &s.coordinatesSrv)
	entitiesv1grpc.RegisterEntitiesServiceServer(g, &s.entitiesSrv)
	foldersv1grpc.RegisterFoldersServiceServer(g, &s.foldersSrv)
	integrationsv1grpc.RegisterIntegrationsServiceServer(g, &s.integrationsSrv)
}

// Start starts the fake on a bufconn listener and returns it with a client
// that is connected to it. The test cleanup stops both.
func Start(t testing.TB) (*Server, *client.Client) {
	t.Helper()
	s := New()
	lis := bufconn.Listen(1 << 20)
	g := grpc.NewServer(grpc.UnaryInterceptor(s.intercept))
	s.Register(g)
	go func() { _ = g.Serve(lis) }()

	c, err := client.NewWithDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}, "terraform-provider-quality/test")
	if err != nil {
		g.Stop()
		t.Fatalf("connect to the fake API: %v", err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		g.Stop()
	})
	return s, c
}

// SetLegacy switches the fake to the server before the namespace change. If
// legacy is true, the fake ignores config_namespace, expected_config_namespace,
// config_origin and validate_only. So a request with validate_only writes the
// object.
func (s *Server) SetLegacy(legacy bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.legacy = legacy
}

// FailNext makes the next call of method return err, without a change of the
// state. method is the full gRPC method name, for example
// "/synq.owners.v1.OwnersService/UpsertOwner". Each call to FailNext adds one
// failure to the queue of the method.
func (s *Server) FailNext(method string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[method] = append(s.failures[method], err)
}

// Requests returns a copy of each request that the fake got for method, in
// the order of arrival. A request that FailNext failed is included.
func (s *Server) Requests(method string) []proto.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]proto.Message, len(s.requests[method]))
	copy(out, s.requests[method])
	return out
}

func (s *Server) intercept(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	s.mu.Lock()
	if m, ok := req.(proto.Message); ok {
		s.requests[info.FullMethod] = append(s.requests[info.FullMethod], proto.Clone(m))
	}
	if q := s.failures[info.FullMethod]; len(q) > 0 {
		err := q[0]
		s.failures[info.FullMethod] = q[1:]
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Unlock()
	return handler(ctx, req)
}

// nextEtag returns a new etag. The caller holds s.mu.
func (s *Server) nextEtag() string {
	s.etagSeq++
	return "etag-" + strconv.Itoa(s.etagSeq)
}

// checkEtag compares the etag of a request with the stored etag. exists is
// false if no object is stored. An etag for an object that does not exist is
// a conflict too.
func checkEtag(sent *string, stored string, exists bool) error {
	if sent == nil {
		return nil
	}
	if !exists || *sent != stored {
		return status.Errorf(codes.Aborted, "conflict: the object changed since etag %q was read", *sent)
	}
	return nil
}

// checkNamespace applies the namespace rules of UpsertOwnerRequest.config_namespace.
// stored is the namespace of the stored object, nil if unset. sent is the
// config_namespace of the request and expected its expected_config_namespace.
// The caller skips the check on the legacy server.
func checkNamespace(stored, sent, expected *string) error {
	st := deref(stored)
	if expected != nil {
		if *expected != st {
			return status.Errorf(codes.FailedPrecondition,
				"config namespace mismatch: expected_config_namespace is %q, but the object has the config namespace %q", *expected, st)
		}
		return nil
	}
	if st == "" || deref(sent) == st {
		return nil
	}
	return status.Errorf(codes.FailedPrecondition,
		"the object has the config namespace %q: only that config can change it, or a write with expected_config_namespace %q", st, st)
}

// namespaceAfterWrite returns the namespace to store after a write that
// passed checkNamespace.
func namespaceAfterWrite(stored, sent, expected *string) *string {
	if expected != nil || deref(stored) == "" {
		return nonEmpty(sent)
	}
	return stored
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func nonEmpty(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	v := *p
	return &v
}

func notFound(kind, id string) error {
	return status.Errorf(codes.NotFound, "%s %q not found", kind, id)
}

func invalid(format string, args ...any) error {
	return status.Error(codes.InvalidArgument, fmt.Sprintf(format, args...))
}

func clone[T proto.Message](m T) T {
	return proto.Clone(m).(T)
}
