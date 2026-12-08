package fakeapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/alerts/services/v2/servicesv2grpc"
	servicesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/services/v2"
	templatesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/templates/v2"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The namespace rules of an alert are not those of the other objects: an
// unset namespace and "" are different values, and "" is not free. See
// checkAlertNamespace. On the legacy server, before the API change of A5, the
// namespace of an existing alert is fixed and a write must send the same
// value. The legacy server ignores expected_config_namespace, config_origin
// and validate_only, and a delete ignores config_namespace.

type alertsSrv struct {
	servicesv2grpc.UnimplementedAlertsServiceServer
	s *Server
}

// PutAlert stores a copy of a as it is. a must have an fqn. If a has no id or
// no etag, the fake sets one.
func (s *Server) PutAlert(a *alertsv2.Alert) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a = clone(a)
	if a.Id == "" {
		a.Id = uuid.NewString()
	}
	if a.Etag == "" {
		a.Etag = s.nextEtag()
	}
	s.alerts[a.GetFqn()] = a
}

// Alert returns a copy of the stored alert with the fqn.
func (s *Server) Alert(fqn string) (*alertsv2.Alert, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.alerts[fqn]
	if !ok {
		return nil, false
	}
	return clone(a), true
}

// setAlertKind copies the kind of req to a and returns the name of the kind.
func setAlertKind(a *alertsv2.Alert, req *servicesv2.UpsertRequest) string {
	switch k := req.Kind.(type) {
	case *servicesv2.UpsertRequest_IssueLifecycle:
		a.SetIssueLifecycle(clone(k.IssueLifecycle))
		return "issue_lifecycle"
	case *servicesv2.UpsertRequest_SchemaChange:
		a.SetSchemaChange(clone(k.SchemaChange))
		return "schema_change"
	case *servicesv2.UpsertRequest_IncidentLifecycle:
		a.SetIncidentLifecycle(clone(k.IncidentLifecycle))
		return "incident_lifecycle"
	}
	return ""
}

// renderTrigger sets the rendered_resolver_ql of the trigger to the canonical
// form of its resolver_ql. As on the server, resolver_ql stays as sent.
func renderTrigger(kind string, a *alertsv2.Alert) error {
	var t *alertsv2.Trigger
	switch {
	case a.HasIssueLifecycle():
		t = a.GetIssueLifecycle().GetTrigger()
	case a.HasSchemaChange():
		t = a.GetSchemaChange().GetTrigger()
	}
	if t == nil || t.GetResolverQl() == "" {
		return nil
	}
	rendered, err := canonicalResolverQl(t.GetResolverQl())
	if err != nil {
		return invalid("%s.trigger.resolver_ql: %v", kind, err)
	}
	t.SetRenderedResolverQl(rendered)
	return nil
}

func alertOwner(a *alertsv2.Alert) *alertsv2.Owner {
	switch {
	case a.HasIssueLifecycle():
		return a.GetIssueLifecycle().GetOwner()
	case a.HasSchemaChange():
		return a.GetSchemaChange().GetOwner()
	}
	return nil
}

func storedAlertKind(a *alertsv2.Alert) string {
	switch {
	case a.HasIssueLifecycle():
		return "issue_lifecycle"
	case a.HasSchemaChange():
		return "schema_change"
	case a.HasIncidentLifecycle():
		return "incident_lifecycle"
	}
	return ""
}

func (al *alertsSrv) Upsert(_ context.Context, req *servicesv2.UpsertRequest) (*servicesv2.UpsertResponse, error) {
	s := al.s
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Fqn == "" {
		return nil, invalid("fqn: value is required")
	}
	stored, exists := s.alerts[req.Fqn]
	if err := checkEtag(req.Etag, stored.GetEtag(), exists); err != nil {
		return nil, err
	}
	next := &alertsv2.Alert{Id: uuid.NewString(), Name: req.Name, Fqn: proto.String(req.Fqn), CreatedAt: timestamppb.Now()}
	kind := setAlertKind(next, req)
	if kind == "" {
		return nil, invalid("kind: exactly one kind is required")
	}
	if err := renderTrigger(kind, next); err != nil {
		return nil, err
	}
	// As the server: it stores the severities in their enum order.
	if il := next.GetIssueLifecycle(); il != nil {
		slices.Sort(il.GetSettings().GetSeverities())
	}
	if inc := next.GetIncidentLifecycle(); inc != nil {
		slices.Sort(inc.GetSettings().GetStates())
	}
	if !exists && req.ExpectedConfigNamespace != nil && !s.legacy {
		return nil, status.Errorf(codes.FailedPrecondition, "expected_config_namespace is set, but no alert has the fqn %q", req.Fqn)
	}
	next.ConfigNamespace = optString(req.ConfigNamespace)
	if exists {
		if s.legacy {
			if (stored.ConfigNamespace == nil) != (req.ConfigNamespace == nil) || deref(stored.ConfigNamespace) != deref(req.ConfigNamespace) {
				return nil, status.Errorf(codes.FailedPrecondition,
					"the alert has the config namespace %s, the request sent %s: they must be equal", nsText(stored.ConfigNamespace), nsText(req.ConfigNamespace))
			}
		} else if err := checkAlertNamespace(stored.ConfigNamespace, req.ConfigNamespace, req.ExpectedConfigNamespace); err != nil {
			return nil, err
		}
		if k := storedAlertKind(stored); k != kind {
			return nil, status.Errorf(codes.FailedPrecondition, "the alert is %s, it cannot change to %s", k, kind)
		}
		if !proto.Equal(alertOwner(stored), alertOwner(next)) {
			return nil, status.Errorf(codes.FailedPrecondition, "the owner of an alert cannot change: delete the alert and upsert it again")
		}
		next.Id = stored.Id
		next.CreatedAt = stored.CreatedAt
		next.IsDisabled = stored.IsDisabled
		next.ConfigOrigin = stored.ConfigOrigin
	}
	if !s.legacy {
		changed := next.HasConfigNamespace() != stored.HasConfigNamespace() || next.GetConfigNamespace() != stored.GetConfigNamespace()
		next.ConfigOrigin = storeOrigin(next.ConfigOrigin, req.ConfigOrigin, changed)
	}
	// As the server: only an issue alert stores the template. Another kind
	// accepts it and ignores it.
	if req.Template != nil && kind == "issue_lifecycle" {
		next.Template = clone(req.Template)
		nameBlocks(next.Template.GetStructured())
	}
	if req.IsDisabled != nil {
		next.IsDisabled = *req.IsDisabled
	}
	if req.ValidateOnly && !s.legacy {
		return &servicesv2.UpsertResponse{Alert: next, Created: !exists}, nil
	}
	next.Etag = s.nextEtag()
	s.alerts[req.Fqn] = next
	return &servicesv2.UpsertResponse{Alert: clone(next), Created: !exists}, nil
}

// nameBlocks gives each template block with no name a name, as the server
// does. A block in both tiers with the same content gets one name.
func nameBlocks(t *templatesv2.StructuredTemplate) {
	if t == nil {
		return
	}
	for _, b := range append(append([]*templatesv2.TemplateBlock(nil), t.GetSummary()...), t.GetIssueDetails()...) {
		if !b.HasName() {
			b.SetName(fmt.Sprintf("block-%x", sha256.Sum256([]byte(b.GetContent())))[:14])
		}
	}
}

// checkAlertNamespace applies the rules of UpsertRequest.config_namespace to
// a write of an existing alert. stored is the namespace of the alert, sent the
// config_namespace of the request and expected its expected_config_namespace.
// Each is nil if unset.
func checkAlertNamespace(stored, sent, expected *string) error {
	if expected != nil {
		if stored == nil || *stored != *expected {
			return status.Errorf(codes.FailedPrecondition,
				"expected_config_namespace is %q, but the alert has the config namespace %s", *expected, nsText(stored))
		}
		return nil
	}
	if stored == nil || (sent != nil && *sent == *stored) {
		return nil
	}
	return status.Errorf(codes.FailedPrecondition,
		"the alert has the config namespace %s: only that config can change it, or a write with expected_config_namespace %q", nsText(stored), *stored)
}

func optString(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func nsText(ns *string) string {
	if ns == nil {
		return "unset"
	}
	return fmt.Sprintf("%q", *ns)
}

// findAlert returns the stored alert of an identifier. The caller holds s.mu.
func (s *Server) findAlert(id *servicesv2.AlertIdentifier) (*alertsv2.Alert, string) {
	if fqn := id.GetFqn(); fqn != "" {
		return s.alerts[fqn], fqn
	}
	for _, a := range s.alerts {
		if a.Id == id.GetId() {
			return a, id.GetId()
		}
	}
	return nil, id.GetId()
}

// BatchGet keys each alert of the response by the id or the fqn of its
// identifier in the request.
func (al *alertsSrv) BatchGet(_ context.Context, req *servicesv2.BatchGetRequest) (*servicesv2.BatchGetResponse, error) {
	s := al.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &servicesv2.BatchGetResponse{Alerts: map[string]*alertsv2.Alert{}}
	for _, id := range req.Identifiers {
		if a, key := s.findAlert(id); a != nil {
			resp.Alerts[key] = clone(a)
		}
	}
	return resp, nil
}

func (al *alertsSrv) Delete(_ context.Context, req *servicesv2.DeleteRequest) (*servicesv2.DeleteResponse, error) {
	s := al.s
	s.mu.Lock()
	defer s.mu.Unlock()
	a, key := s.findAlert(req.Identifier)
	if a == nil {
		return nil, notFound("alert", key)
	}
	if err := checkEtag(req.Etag, a.Etag, true); err != nil {
		return nil, err
	}
	if !s.legacy {
		if err := checkAlertNamespace(a.ConfigNamespace, req.ConfigNamespace, nil); err != nil {
			return nil, err
		}
	}
	delete(s.alerts, a.GetFqn())
	return &servicesv2.DeleteResponse{}, nil
}
