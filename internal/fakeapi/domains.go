package fakeapi

import (
	"context"
	"sort"
	"strconv"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/members/v1/membersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/v2/domainsv2grpc"
	membersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/members/v1"
	domainsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/v2"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The domain RPCs of the pinned SDK have no config namespace and no
// validate_only yet (API prerequisite A4). The fake implements what the SDK has.

type domainsSrv struct {
	domainsv2grpc.UnimplementedDomainsServiceServer
	s *Server
}

// PutDomain stores a copy of d as it is. If d has no etag, the fake sets one.
func (s *Server) PutDomain(d *domainsv2.Domain) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d = clone(d)
	if d.Etag == "" {
		d.Etag = s.nextEtag()
	}
	s.domains[d.Id] = d
}

// Domain returns a copy of the stored domain.
func (s *Server) Domain(id string) (*domainsv2.Domain, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.domains[id]
	if !ok {
		return nil, false
	}
	return clone(d), true
}

func renderDomainDefinition(def *domainsv2.DomainDefinition) (*domainsv2.DomainDefinition, error) {
	def = clone(def)
	for i, p := range def.Parts {
		if p.Id == "" {
			p.Id = "part-" + strconv.Itoa(i+1)
		}
		if q := p.GetQuery(); q != nil && (q.ResolverQl != "" || q.RenderedResolverQl == "") {
			rendered, err := canonicalResolverQl(q.ResolverQl)
			if err != nil {
				return nil, invalid("definition.parts[%d].query.resolver_ql: %v", i, err)
			}
			q.ResolverQl = ""
			q.RenderedResolverQl = rendered
		}
	}
	return def, nil
}

func (d *domainsSrv) Upsert(_ context.Context, req *domainsv2.UpsertRequest) (*domainsv2.UpsertResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Id == "" {
		return nil, invalid("id: value is required")
	}
	stored, exists := s.domains[req.Id]
	if err := checkEtag(req.Etag, stored.GetEtag(), exists); err != nil {
		return nil, err
	}
	if !exists {
		if req.GetName() == "" {
			return nil, invalid("name: value is required when the domain is created")
		}
		stored = &domainsv2.Domain{Id: req.Id, CreatedAt: timestamppb.Now()}
	}
	next := clone(stored)
	if req.Name != nil {
		next.Name = *req.Name
	}
	if req.Description != nil {
		next.Description = *req.Description
	}
	if req.ParentId != nil {
		next.ParentId = nonEmpty(req.ParentId)
	}
	if req.Source != nil {
		next.Source = *req.Source
	}
	if req.Definition != nil {
		def, err := renderDomainDefinition(req.Definition)
		if err != nil {
			return nil, err
		}
		next.Definition = def
	}
	next.Etag = s.nextEtag()
	next.UpdatedAt = timestamppb.Now()
	s.domains[req.Id] = next
	return &domainsv2.UpsertResponse{Domain: clone(next)}, nil
}

func (d *domainsSrv) BatchGet(_ context.Context, req *domainsv2.BatchGetRequest) (*domainsv2.BatchGetResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &domainsv2.BatchGetResponse{Domains: map[string]*domainsv2.Domain{}}
	for _, id := range req.Ids {
		if dm, ok := s.domains[id]; ok {
			dm = clone(dm)
			if req.ExcludeDefinition {
				dm.Definition = nil
			}
			resp.Domains[id] = dm
		}
	}
	return resp, nil
}

func (d *domainsSrv) Delete(_ context.Context, req *domainsv2.DeleteRequest) (*domainsv2.DeleteResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.domains[req.Id]
	if !ok {
		return &domainsv2.DeleteResponse{}, nil
	}
	if err := checkEtag(req.Etag, stored.Etag, true); err != nil {
		return nil, err
	}
	delete(s.domains, req.Id)
	delete(s.members, req.Id)
	return &domainsv2.DeleteResponse{}, nil
}

type membersSrv struct {
	membersv1grpc.UnimplementedDomainMembersServiceServer
	s *Server
}

// DomainMembers returns the sorted user ids of the members of a domain.
func (s *Server) DomainMembers(domainID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sortedMembers(domainID)
}

func (s *Server) sortedMembers(domainID string) []string {
	var ids []string
	for id := range s.members[domainID] {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (m *membersSrv) AddDomainMembers(_ context.Context, req *membersv1.AddDomainMembersRequest) (*membersv1.AddDomainMembersResponse, error) {
	s := m.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.domains[req.DomainId]; !ok {
		return nil, notFound("domain", req.DomainId)
	}
	if s.members[req.DomainId] == nil {
		s.members[req.DomainId] = map[string]bool{}
	}
	for _, u := range req.UserIds {
		s.members[req.DomainId][u] = true
	}
	return &membersv1.AddDomainMembersResponse{}, nil
}

func (m *membersSrv) ListDomainMembers(_ context.Context, req *membersv1.ListDomainMembersRequest) (*membersv1.ListDomainMembersResponse, error) {
	s := m.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.domains[req.DomainId]; !ok {
		return nil, notFound("domain", req.DomainId)
	}
	resp := &membersv1.ListDomainMembersResponse{}
	for _, u := range s.sortedMembers(req.DomainId) {
		resp.Memberships = append(resp.Memberships, &membersv1.DomainMembership{UserId: u, DomainId: req.DomainId})
	}
	return resp, nil
}

func (m *membersSrv) RemoveDomainMembers(_ context.Context, req *membersv1.RemoveDomainMembersRequest) (*membersv1.RemoveDomainMembersResponse, error) {
	s := m.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range req.UserIds {
		delete(s.members[req.DomainId], u)
	}
	return &membersv1.RemoveDomainMembersResponse{}, nil
}
