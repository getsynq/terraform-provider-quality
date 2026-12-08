package fakeapi

import (
	"context"
	"strconv"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/entities/v1/entitiesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/folders/v1/foldersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/integrations/v1/integrationsv1grpc"
	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	entitiesentitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/entities/v1"
	foldersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/folders/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	commonv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/v1"
)

// This file holds the RPCs of the asset selection: entity details, folders,
// integrations and the evaluation of a ResolverQL text.

type entitiesSrv struct {
	entitiesv1grpc.UnimplementedEntitiesServiceServer
	s *Server
}

type foldersSrv struct {
	foldersv1grpc.UnimplementedFoldersServiceServer
	s *Server
}

type integrationsSrv struct {
	integrationsv1grpc.UnimplementedIntegrationsServiceServer
	s *Server
}

// PutEntityInfo stores the name and the type of the asset with the entity id.
// BatchGetEntities returns them. It does not store the asset for
// BatchResolveIdentifiers: call PutEntity for that.
func (s *Server) PutEntityInfo(entityID, name string, typ entitiesv1.EntityType) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entityInfo[entityID] = &entitiesv1.Entity{Name: name, EntityType: &typ}
}

// BatchGetEntities returns one entity for each requested identifier that
// PutEntityInfo stored. It leaves out an unknown identifier.
func (e *entitiesSrv) BatchGetEntities(_ context.Context, req *entitiesentitiesv1.BatchGetEntitiesRequest) (*entitiesentitiesv1.BatchGetEntitiesResponse, error) {
	s := e.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &entitiesentitiesv1.BatchGetEntitiesResponse{}
	for _, id := range req.GetIds() {
		path := id.GetSynqPath().GetPath()
		if path == "" {
			path = s.aliases[identifierKey(id)]
		}
		info, ok := s.entityInfo[path]
		if !ok {
			continue
		}
		out := clone(info)
		out.Id = clone(id)
		out.Id.EntityId = path
		out.SynqPath = path
		resp.Entities = append(resp.Entities, out)
	}
	return resp, nil
}

// BatchDatabaseCoordinates returns the candidates of PutSQLTable that have an
// identifier with a requested entity id.
func (c *coordinatesSrv) BatchDatabaseCoordinates(_ context.Context, req *coordinatesv1.BatchDatabaseCoordinatesRequest) (*coordinatesv1.BatchDatabaseCoordinatesResponse, error) {
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &coordinatesv1.BatchDatabaseCoordinatesResponse{}
	for _, id := range req.GetIds() {
		path := id.GetSynqPath().GetPath()
		if path == "" {
			path = s.aliases[identifierKey(id)]
		}
		for _, cands := range s.sqlTables {
			for _, cand := range cands {
				for _, cid := range cand.GetIdentifiers() {
					if cid.GetEntityId() == path {
						resp.Coordinates = append(resp.Coordinates, clone(cand))
						break
					}
				}
			}
		}
	}
	return resp, nil
}

// PutFolder stores a folder under the folder with the id parent. An empty
// parent makes a root. Browse returns the folders of a parent in the order
// of PutFolder.
func (s *Server) PutFolder(parent string, f *foldersv1.Folder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.folders[f.GetFolderEntityId()] = clone(f)
	s.folderChildren[parent] = append(s.folderChildren[parent], f.GetFolderEntityId())
}

// PutBreadcrumb adds a breadcrumb for the asset with the entity id. The
// breadcrumb holds the folders with the ids, root first. Each folder must
// be stored with PutFolder.
func (s *Server) PutBreadcrumb(entityID string, folderIDs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breadcrumbs[entityID] = append(s.breadcrumbs[entityID], folderIDs)
}

// Browse returns the direct sub-folders of the parent, or the roots. The fake
// ignores filter and collapse_single_child_folders, and returns no members.
func (f *foldersSrv) Browse(_ context.Context, req *foldersv1.BrowseRequest) (*foldersv1.BrowseResponse, error) {
	s := f.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &foldersv1.BrowseResponse{}
	for _, id := range s.folderChildren[req.GetParentFolderEntityId()] {
		resp.Folders = append(resp.Folders, clone(s.folders[id]))
	}
	return resp, nil
}

// GetFolderOf returns the breadcrumbs of PutBreadcrumb. An unknown entity id
// is absent from the response.
func (f *foldersSrv) GetFolderOf(_ context.Context, req *foldersv1.GetFolderOfRequest) (*foldersv1.GetFolderOfResponse, error) {
	s := f.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &foldersv1.GetFolderOfResponse{BreadcrumbsByEntityId: map[string]*foldersv1.GetFolderOfResponse_Breadcrumbs{}}
	for _, id := range req.GetEntityIds() {
		crumbs := s.breadcrumbs[id]
		if len(crumbs) == 0 {
			continue
		}
		out := &foldersv1.GetFolderOfResponse_Breadcrumbs{}
		for _, crumb := range crumbs {
			b := &foldersv1.GetFolderOfResponse_Breadcrumb{}
			for _, fid := range crumb {
				b.Folders = append(b.Folders, clone(s.folders[fid]))
			}
			out.Breadcrumbs = append(out.Breadcrumbs, b)
		}
		resp.BreadcrumbsByEntityId[id] = out
	}
	return resp, nil
}

// PutIntegration stores an integration. ListIntegrations returns the
// integrations in the order of PutIntegration.
func (s *Server) PutIntegration(i *integrationsv1.Integration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.integrations = append(s.integrations, clone(i))
}

// ListIntegrations returns the stored integrations. It applies the disabled filter.
func (i *integrationsSrv) ListIntegrations(_ context.Context, req *integrationsv1.ListIntegrationsRequest) (*integrationsv1.ListIntegrationsResponse, error) {
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &integrationsv1.ListIntegrationsResponse{}
	for _, in := range s.integrations {
		if req.Disabled != nil && in.GetDisabled() != req.GetDisabled() {
			continue
		}
		resp.Integrations = append(resp.Integrations, clone(in))
	}
	return resp, nil
}

// SetQueryResult sets the entity ids that ResolveQuery returns for the
// ResolverQL text. The fake compares the canonical forms. A text with no
// result matches nothing.
func (s *Server) SetQueryResult(resolverQL string, entityIDs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := canonicalResolverQl(resolverQL)
	if err != nil {
		key = resolverQL
	}
	s.queryResults[key] = entityIDs
}

// ResolveQuery returns the entity ids of SetQueryResult, one page at a time.
// The cursor is the index of the first id of the page. A text that the
// canonicalizer refuses returns INVALID_ARGUMENT. The fake does not take a
// structured query.
func (q *queriesSrv) ResolveQuery(_ context.Context, req *queriesv1.ResolveQueryRequest) (*queriesv1.ResolveQueryResponse, error) {
	if req.GetResolverQl() == "" {
		return nil, invalid("resolver_ql: the fake takes only resolver_ql")
	}
	rendered, err := canonicalResolverQl(req.GetResolverQl())
	if err != nil {
		return nil, invalid("resolver_ql: %v", err)
	}
	s := q.s
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.queryResults[rendered]
	start := 0
	if c := req.GetPagination().GetCursor(); c != "" {
		if start, err = strconv.Atoi(c); err != nil || start < 0 || start > len(ids) {
			return nil, invalid("pagination.cursor: unknown cursor %q", c)
		}
	}
	size := len(ids) - start
	if ps := int(req.GetPagination().GetPageSize()); ps > 0 && ps < size {
		size = ps
	}
	resp := &queriesv1.ResolveQueryResponse{RenderedResolverQl: rendered, PageInfo: &commonv1.PageInfo{Count: int32(size)}}
	for _, id := range ids[start : start+size] {
		resp.EntityIds = append(resp.EntityIds, &entitiesv1.Identifier{
			Id:       &entitiesv1.Identifier_SynqPath{SynqPath: &entitiesv1.SynqPathIdentifier{Path: id}},
			EntityId: id,
		})
	}
	if start+size < len(ids) {
		resp.PageInfo.LastId = strconv.Itoa(start + size)
	}
	return resp, nil
}
