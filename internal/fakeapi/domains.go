package fakeapi

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/members/v1/membersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/v2/domainsv2grpc"
	membersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/members/v1"
	domainsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func domainID(id string) string { return strings.TrimPrefix(id, "domain-") }

type domainsSrv struct {
	domainsv2grpc.UnimplementedDomainsServiceServer
	s *Server
}

// PutDomain stores a copy of d as it is. If d has no etag, the fake sets one.
func (s *Server) PutDomain(d *domainsv2.Domain) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d = clone(d)
	d.Id = domainID(d.Id)
	if d.Etag == "" {
		d.Etag = s.nextEtag()
	}
	s.domains[d.Id] = d
}

// Domain returns a copy of the stored domain.
func (s *Server) Domain(id string) (*domainsv2.Domain, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.domains[domainID(id)]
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
			// As the real server: a query that is only a domain reference
			// is stored as a domain_id part.
			if m := inDomainOnly.FindStringSubmatch(rendered); m != nil {
				p.Part = &domainsv2.DomainDefinition_Part_DomainId{DomainId: domainID(m[1])}
			}
		}
	}
	return def, nil
}

var inDomainOnly = regexp.MustCompile(`^in_domain\("([^"\\]*)"\)$`)

func (d *domainsSrv) Upsert(_ context.Context, req *domainsv2.UpsertRequest) (*domainsv2.UpsertResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()

	id := domainID(req.Id)
	if id == "" {
		return nil, invalid("id: value is required")
	}
	stored, exists := s.domains[id]
	if err := checkEtag(req.Etag, stored.GetEtag(), exists); err != nil {
		return nil, err
	}
	if !exists {
		if req.GetName() == "" {
			return nil, invalid("name: value is required when the domain is created")
		}
		stored = &domainsv2.Domain{Id: id, CreatedAt: timestamppb.Now()}
	}
	next := clone(stored)
	if !s.legacy {
		if err := checkNamespace(stored.ConfigNamespace, req.ConfigNamespace, req.ExpectedConfigNamespace); err != nil {
			return nil, err
		}
		next.ConfigNamespace = namespaceAfterWrite(stored.ConfigNamespace, req.ConfigNamespace, req.ExpectedConfigNamespace)
		next.ConfigOrigin = storeOrigin(stored.ConfigOrigin, req.ConfigOrigin, deref(next.ConfigNamespace) != deref(stored.ConfigNamespace))
	}
	if req.Name != nil {
		next.Name = *req.Name
	}
	if req.Description != nil {
		next.Description = *req.Description
	}
	if req.ParentId != nil {
		parent := domainID(*req.ParentId)
		if err := s.checkParent(id, parent); err != nil {
			return nil, err
		}
		next.ParentId = nonEmpty(&parent)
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
	if !s.legacy && req.ValidateOnly {
		return &domainsv2.UpsertResponse{Domain: next}, nil
	}
	next.Etag = s.nextEtag()
	next.UpdatedAt = timestamppb.Now()
	s.domains[id] = next
	return &domainsv2.UpsertResponse{Domain: clone(next)}, nil
}

// checkParent refuses a parent that does not exist, and a parent that makes
// the hierarchy loop. An empty parent detaches the domain.
func (s *Server) checkParent(id, parent string) error {
	if parent == "" {
		return nil
	}
	for p := parent; p != ""; {
		if p == id {
			return invalid("parent_id: the parent %q makes the domain hierarchy loop", parent)
		}
		d, ok := s.domains[p]
		if !ok {
			return invalid("parent_id: the parent domain %q does not exist", parent)
		}
		p = d.GetParentId()
	}
	return nil
}

func (d *domainsSrv) BatchGet(_ context.Context, req *domainsv2.BatchGetRequest) (*domainsv2.BatchGetResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &domainsv2.BatchGetResponse{Domains: map[string]*domainsv2.Domain{}}
	for _, id := range req.Ids {
		if dm, ok := s.domains[domainID(id)]; ok {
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
	id := domainID(req.Id)
	stored, ok := s.domains[id]
	if !ok {
		return &domainsv2.DeleteResponse{}, nil
	}
	if err := checkEtag(req.Etag, stored.Etag, true); err != nil {
		return nil, err
	}
	if !s.legacy {
		if err := checkNamespace(stored.ConfigNamespace, req.ConfigNamespace, nil); err != nil {
			return nil, err
		}
	}
	for _, other := range s.domains {
		if other.GetParentId() == id {
			return nil, status.Errorf(codes.FailedPrecondition, "the domain %q has sub-domains: delete or re-parent them first", id)
		}
	}
	delete(s.domains, id)
	delete(s.members, id)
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
