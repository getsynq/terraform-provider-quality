package fakeapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/resolve/v1/resolvev1grpc"
	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"google.golang.org/protobuf/proto"
)

type resolveSrv struct {
	resolvev1grpc.UnimplementedIdentifierResolveServiceServer
	s *Server
}

// PutEntity stores an asset with the path. Each identifier in ids resolves
// to the path. A synq_path identifier resolves to its path with no PutEntity.
func (s *Server) PutEntity(path string, ids ...*entitiesv1.Identifier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entities[path] = true
	for _, id := range ids {
		s.aliases[identifierKey(id)] = path
	}
}

func identifierKey(id *entitiesv1.Identifier) string {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(id)
	return string(b)
}

// SetNoEntityIDs makes BatchResolveIdentifiers return identifiers with no
// entity_id, as a broken server would.
func (s *Server) SetNoEntityIDs(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noEntityIDs = on
}

// BatchResolveIdentifiers resolves each identifier to a path. The fake does
// not know the path rules of the real server: an identifier that is not a
// synq_path and that PutEntity did not store resolves to "fake:" and a
// hash. exists is set only if the request has check_existence.
func (r *resolveSrv) BatchResolveIdentifiers(_ context.Context, req *resolvev1.BatchResolveIdentifiersRequest) (*resolvev1.BatchResolveIdentifiersResponse, error) {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &resolvev1.BatchResolveIdentifiersResponse{}
	for _, id := range req.Ids {
		path := id.GetSynqPath().GetPath()
		if path == "" {
			var ok bool
			if path, ok = s.aliases[identifierKey(id)]; !ok {
				sum := sha256.Sum256([]byte(identifierKey(id)))
				path = "fake:" + hex.EncodeToString(sum[:6])
			}
		}
		// The fake uses the path as the opaque entity id. The real
		// server sets entity_id on every identifier that it returns.
		out := clone(id)
		if !s.noEntityIDs {
			out.EntityId = path
		}
		res := &resolvev1.ResolvedIdentifier{
			Id:                out,
			SynqPath:          path,
			Identities:        []*entitiesv1.Identifier{clone(out)},
			IdentitySynqPaths: []string{path},
		}
		if req.CheckExistence {
			res.Exists = proto.Bool(s.entities[path])
		}
		resp.ResolvedIdentifiers = append(resp.ResolvedIdentifiers, res)
	}
	return resp, nil
}
