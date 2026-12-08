package fakeapi

import (
	"context"
	"strconv"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/dataproducts/v2/dataproductsv2grpc"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type dataproductsSrv struct {
	dataproductsv2grpc.UnimplementedDataproductsServiceServer
	s *Server
}

func dataproductID(id string) string { return strings.TrimPrefix(id, "dataproduct-") }

// PutDataproduct stores a copy of d as it is. If d has no etag, the fake sets one.
func (s *Server) PutDataproduct(d *dataproductsv2.Dataproduct) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d = clone(d)
	d.Id = dataproductID(d.Id)
	if d.EntityId == "" {
		d.EntityId = "dataproduct-" + d.Id
	}
	if d.Etag == "" {
		d.Etag = s.nextEtag()
	}
	s.dataproducts[d.Id] = d
}

// Dataproduct returns a copy of the stored data product.
func (s *Server) Dataproduct(id string) (*dataproductsv2.Dataproduct, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.dataproducts[dataproductID(id)]
	if !ok {
		return nil, false
	}
	return clone(d), true
}

// renderDataproductDefinition replaces the resolver_ql of each query part
// with its canonical form in rendered_resolver_ql. A part with no id gets one.
func renderDataproductDefinition(def *dataproductsv2.DataproductDefinition) (*dataproductsv2.DataproductDefinition, error) {
	def = clone(def)
	for i, p := range def.Parts {
		if p.Id == "" {
			p.Id = "part-" + strconv.Itoa(i+1)
		}
		// A stored part has only the rendered form.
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

func (d *dataproductsSrv) Upsert(_ context.Context, req *dataproductsv2.UpsertRequest) (*dataproductsv2.UpsertResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()

	id := dataproductID(req.Id)
	if id == "" {
		return nil, invalid("id: value is required")
	}
	stored, exists := s.dataproducts[id]
	if err := checkEtag(req.Etag, stored.GetEtag(), exists); err != nil {
		return nil, err
	}
	if !exists {
		if req.GetTitle() == "" {
			return nil, invalid("title: value is required when the data product is created")
		}
		stored = &dataproductsv2.Dataproduct{Id: id, EntityId: "dataproduct-" + id, CreatedAt: timestamppb.Now()}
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
	if req.Description != nil {
		next.Description = *req.Description
	}
	if req.Folder != nil {
		next.Folder = *req.Folder
	}
	if req.Priority != nil {
		next.Priority = *req.Priority
	}
	if req.Source != nil {
		next.Source = *req.Source
	}
	if req.Definition != nil {
		def, err := renderDataproductDefinition(req.Definition)
		if err != nil {
			return nil, err
		}
		next.Definition = def
	}
	if !s.legacy && req.ValidateOnly {
		return &dataproductsv2.UpsertResponse{Dataproduct: next}, nil
	}
	next.Etag = s.nextEtag()
	next.UpdatedAt = timestamppb.Now()
	s.dataproducts[id] = next
	return &dataproductsv2.UpsertResponse{Dataproduct: clone(next)}, nil
}

func (d *dataproductsSrv) BatchGet(_ context.Context, req *dataproductsv2.BatchGetRequest) (*dataproductsv2.BatchGetResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &dataproductsv2.BatchGetResponse{Dataproducts: map[string]*dataproductsv2.Dataproduct{}}
	for _, id := range req.Ids {
		if dp, ok := s.dataproducts[dataproductID(id)]; ok {
			dp = clone(dp)
			if req.ExcludeDefinition {
				dp.Definition = nil
			}
			resp.Dataproducts[id] = dp
		}
	}
	return resp, nil
}

func (d *dataproductsSrv) Delete(_ context.Context, req *dataproductsv2.DeleteRequest) (*dataproductsv2.DeleteResponse, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	id := dataproductID(req.Id)
	stored, ok := s.dataproducts[id]
	if !ok {
		return &dataproductsv2.DeleteResponse{}, nil
	}
	if err := checkEtag(req.Etag, stored.Etag, true); err != nil {
		return nil, err
	}
	if !s.legacy {
		if err := checkNamespace(stored.ConfigNamespace, req.ConfigNamespace, nil); err != nil {
			return nil, err
		}
	}
	delete(s.dataproducts, id)
	return &dataproductsv2.DeleteResponse{}, nil
}

// changeDefinition runs the checks of a definition RPC on a stored data
// product and stores the result of change. A definition RPC adopts a data
// product with no namespace, as an upsert does.
func (s *Server) changeDefinition(id string, etag, ns *string, change func(*dataproductsv2.Dataproduct) error) (*dataproductsv2.Dataproduct, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.dataproducts[dataproductID(id)]
	if !ok {
		return nil, notFound("data product", id)
	}
	if err := checkEtag(etag, stored.Etag, true); err != nil {
		return nil, err
	}
	next := clone(stored)
	if !s.legacy {
		if err := checkNamespace(stored.ConfigNamespace, ns, nil); err != nil {
			return nil, err
		}
		next.ConfigNamespace = namespaceAfterWrite(stored.ConfigNamespace, ns, nil)
	}
	if err := change(next); err != nil {
		return nil, err
	}
	next.Etag = s.nextEtag()
	next.UpdatedAt = timestamppb.Now()
	s.dataproducts[next.Id] = next
	return clone(next), nil
}

func (d *dataproductsSrv) SetDefinition(_ context.Context, req *dataproductsv2.SetDefinitionRequest) (*dataproductsv2.SetDefinitionResponse, error) {
	dp, err := d.s.changeDefinition(req.Id, req.Etag, req.ConfigNamespace, func(dp *dataproductsv2.Dataproduct) error {
		def, err := renderDataproductDefinition(req.GetDefinition())
		dp.Definition = def
		return err
	})
	if err != nil {
		return nil, err
	}
	return &dataproductsv2.SetDefinitionResponse{Dataproduct: dp}, nil
}

func (d *dataproductsSrv) UpsertDefinitionPart(_ context.Context, req *dataproductsv2.UpsertDefinitionPartRequest) (*dataproductsv2.UpsertDefinitionPartResponse, error) {
	if req.Part == nil {
		return nil, invalid("part: value is required")
	}
	dp, err := d.s.changeDefinition(req.Id, req.Etag, req.ConfigNamespace, func(dp *dataproductsv2.Dataproduct) error {
		if dp.Definition == nil {
			dp.Definition = &dataproductsv2.DataproductDefinition{}
		}
		parts := dp.Definition.Parts
		replaced := false
		for i, p := range parts {
			if req.Part.Id != "" && p.Id == req.Part.Id {
				parts[i] = req.Part
				replaced = true
			}
		}
		if !replaced {
			parts = append(parts, req.Part)
		}
		def, err := renderDataproductDefinition(&dataproductsv2.DataproductDefinition{Parts: parts})
		dp.Definition = def
		return err
	})
	if err != nil {
		return nil, err
	}
	return &dataproductsv2.UpsertDefinitionPartResponse{Dataproduct: dp}, nil
}

func (d *dataproductsSrv) RemoveDefinitionPart(_ context.Context, req *dataproductsv2.RemoveDefinitionPartRequest) (*dataproductsv2.RemoveDefinitionPartResponse, error) {
	dp, err := d.s.changeDefinition(req.Id, req.Etag, req.ConfigNamespace, func(dp *dataproductsv2.Dataproduct) error {
		var parts []*dataproductsv2.DataproductDefinition_Part
		for _, p := range dp.GetDefinition().GetParts() {
			if p.Id != req.PartId {
				parts = append(parts, p)
			}
		}
		dp.Definition = &dataproductsv2.DataproductDefinition{Parts: parts}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &dataproductsv2.RemoveDefinitionPartResponse{Dataproduct: dp}, nil
}
