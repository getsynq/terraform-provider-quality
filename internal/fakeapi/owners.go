package fakeapi

import (
	"context"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	synqv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ownersSrv struct {
	ownersv1grpc.UnimplementedOwnersServiceServer
	s *Server
}

func ownerID(id string) string { return strings.TrimPrefix(id, "owner-") }

// PutOwner stores a copy of o as it is, for example with another config
// namespace or source. If o has no etag, the fake sets one.
func (s *Server) PutOwner(o *ownersv1.Owner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o = clone(o)
	o.Id = ownerID(o.Id)
	if o.EntityId == "" {
		o.EntityId = "owner-" + o.Id
	}
	if o.Etag == "" {
		o.Etag = s.nextEtag()
	}
	s.owners[o.Id] = o
}

// Owner returns a copy of the stored owner.
func (s *Server) Owner(id string) (*ownersv1.Owner, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.owners[ownerID(id)]
	if !ok {
		return nil, false
	}
	return clone(o), true
}

// PutOwnership stores a copy of o as it is. If o has no etag, the fake sets one.
func (s *Server) PutOwnership(o *ownersv1.Ownership) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o = clone(o)
	o.OwnerId = ownerID(o.OwnerId)
	if o.Etag == "" {
		o.Etag = s.nextEtag()
	}
	s.ownerships[o.Id] = o
}

// Ownership returns a copy of the stored ownership.
func (s *Server) Ownership(id string) (*ownersv1.Ownership, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.ownerships[id]
	if !ok {
		return nil, false
	}
	return clone(o), true
}

// withOwnerNamespace returns a copy of o with owner_config_namespace, the
// config namespace of its owner, as the server reads it. The caller holds
// s.mu.
func (s *Server) withOwnerNamespace(o *ownersv1.Ownership) *ownersv1.Ownership {
	o = clone(o)
	if owner, ok := s.owners[o.OwnerId]; ok && !s.legacy && owner.GetConfigNamespace() != "" {
		o.OwnerConfigNamespace = proto.String(owner.GetConfigNamespace())
	}
	return o
}

// storeOrigin returns the config origin to store after a write.
func storeOrigin(stored, sent *synqv1.ConfigOrigin, nsChanged bool) *synqv1.ConfigOrigin {
	switch {
	case sent != nil:
		o := clone(sent)
		o.WrittenAt = timestamppb.Now()
		return o
	case nsChanged:
		return nil
	default:
		return stored
	}
}

func (o *ownersSrv) UpsertOwner(_ context.Context, req *ownersv1.UpsertOwnerRequest) (*ownersv1.UpsertOwnerResponse, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()

	id := ownerID(req.Id)
	if id == "" {
		return nil, invalid("id: value is required")
	}
	stored, exists := s.owners[id]
	if exists {
		if err := checkEtag(req.Etag, stored.Etag, true); err != nil {
			return nil, err
		}
	} else {
		if err := checkEtag(req.Etag, "", false); err != nil {
			return nil, err
		}
		if req.GetTitle() == "" {
			return nil, invalid("title: value is required when the owner is created")
		}
		stored = &ownersv1.Owner{Id: id, EntityId: "owner-" + id, CreatedAt: timestamppb.Now()}
	}
	next := clone(stored)
	if !s.legacy {
		if err := checkNamespace(stored.ConfigNamespace, req.ConfigNamespace, req.ExpectedConfigNamespace); err != nil {
			return nil, err
		}
		next.ConfigNamespace = namespaceAfterWrite(stored.ConfigNamespace, req.ConfigNamespace, req.ExpectedConfigNamespace)
		next.ConfigOrigin = storeOrigin(stored.ConfigOrigin, req.ConfigOrigin, deref(next.ConfigNamespace) != deref(stored.ConfigNamespace))
	}
	if req.Title != nil {
		next.Title = *req.Title
	}
	if req.Contacts != nil {
		next.Contacts = clone(req.Contacts).Contacts
	}
	if req.Source != nil {
		next.Source = *req.Source
	}
	if !s.legacy && req.ValidateOnly {
		return &ownersv1.UpsertOwnerResponse{Owner: next}, nil
	}
	next.Etag = s.nextEtag()
	s.owners[id] = next
	return &ownersv1.UpsertOwnerResponse{Owner: clone(next)}, nil
}

func (o *ownersSrv) BatchGetOwners(_ context.Context, req *ownersv1.BatchGetOwnersRequest) (*ownersv1.BatchGetOwnersResponse, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &ownersv1.BatchGetOwnersResponse{Owners: map[string]*ownersv1.Owner{}}
	for _, id := range req.Ids {
		if ow, ok := s.owners[ownerID(id)]; ok {
			resp.Owners[id] = clone(ow)
		}
	}
	return resp, nil
}

func (o *ownersSrv) DeleteOwner(_ context.Context, req *ownersv1.DeleteOwnerRequest) (*ownersv1.DeleteOwnerResponse, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ownerID(req.Id)
	stored, ok := s.owners[id]
	if !ok {
		return &ownersv1.DeleteOwnerResponse{}, nil
	}
	if err := checkEtag(req.Etag, stored.Etag, true); err != nil {
		return nil, err
	}
	if !s.legacy {
		if err := checkNamespace(stored.ConfigNamespace, req.ConfigNamespace, nil); err != nil {
			return nil, err
		}
	}
	delete(s.owners, id)
	for oid, os := range s.ownerships {
		if os.OwnerId == id {
			delete(s.ownerships, oid)
		}
	}
	return &ownersv1.DeleteOwnerResponse{}, nil
}

// checkOwnerNamespace checks a write of an ownership against the namespace
// of its owner. A write of an ownership never changes the owner.
func (s *Server) checkOwnerNamespace(ownerIDValue string, sent *string) error {
	if s.legacy {
		return nil
	}
	ow, ok := s.owners[ownerIDValue]
	if !ok {
		return nil
	}
	return checkNamespace(ow.ConfigNamespace, sent, nil)
}

func (o *ownersSrv) UpsertOwnership(_ context.Context, req *ownersv1.UpsertOwnershipRequest) (*ownersv1.UpsertOwnershipResponse, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Id == "" {
		return nil, invalid("id: value is required")
	}
	if req.Selection == nil || req.Selection.Selection == nil {
		return nil, invalid("selection: value is required")
	}
	owner := ownerID(req.OwnerId)
	if _, ok := s.owners[owner]; !ok {
		return nil, status.Errorf(codes.NotFound, "owner %q not found", req.OwnerId)
	}
	stored, exists := s.ownerships[req.Id]
	if err := checkEtag(req.Etag, stored.GetEtag(), exists); err != nil {
		return nil, err
	}
	if err := s.checkOwnerNamespace(owner, req.ConfigNamespace); err != nil {
		return nil, err
	}
	if exists && stored.OwnerId != owner {
		if err := s.checkOwnerNamespace(stored.OwnerId, req.ConfigNamespace); err != nil {
			return nil, err
		}
	}
	sel := clone(req.Selection)
	if q := sel.GetQuery(); q != nil {
		rendered, err := canonicalResolverQl(q.ResolverQl)
		if err != nil {
			return nil, invalid("selection.query.resolver_ql: %v", err)
		}
		q.ResolverQl = ""
		q.RenderedResolverQl = rendered
	}
	next := &ownersv1.Ownership{
		Id:        req.Id,
		OwnerId:   owner,
		Selection: sel,
		CreatedAt: timestamppb.Now(),
	}
	if req.Alert != nil {
		next.Alert = clone(req.Alert)
	}
	if exists {
		next.CreatedAt = stored.CreatedAt
	}
	if !s.legacy && req.ValidateOnly {
		return &ownersv1.UpsertOwnershipResponse{Ownership: next}, nil
	}
	next.Etag = s.nextEtag()
	s.ownerships[req.Id] = next
	return &ownersv1.UpsertOwnershipResponse{Ownership: s.withOwnerNamespace(next)}, nil
}

func (o *ownersSrv) BatchGetOwnerships(_ context.Context, req *ownersv1.BatchGetOwnershipsRequest) (*ownersv1.BatchGetOwnershipsResponse, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &ownersv1.BatchGetOwnershipsResponse{Ownerships: map[string]*ownersv1.Ownership{}}
	for _, id := range req.Ids {
		if os, ok := s.ownerships[id]; ok {
			resp.Ownerships[id] = s.withOwnerNamespace(os)
		}
	}
	return resp, nil
}

func (o *ownersSrv) DeleteOwnership(_ context.Context, req *ownersv1.DeleteOwnershipRequest) (*ownersv1.DeleteOwnershipResponse, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.ownerships[req.Id]
	if !ok {
		return &ownersv1.DeleteOwnershipResponse{}, nil
	}
	if err := checkEtag(req.Etag, stored.Etag, true); err != nil {
		return nil, err
	}
	if err := s.checkOwnerNamespace(stored.OwnerId, req.ConfigNamespace); err != nil {
		return nil, err
	}
	delete(s.ownerships, req.Id)
	return &ownersv1.DeleteOwnershipResponse{}, nil
}
