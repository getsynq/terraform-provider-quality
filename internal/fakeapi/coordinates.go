package fakeapi

import (
	"context"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/coordinates/v1/coordinatesv1grpc"
	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
)

type coordinatesSrv struct {
	coordinatesv1grpc.UnimplementedDatabaseCoordinatesServiceServer
	s *Server
}

// PutSQLTable stores the candidates that BatchIdsByCoordinates returns for
// the SQL name fqn. Each candidate must have identifiers with entity_id set.
func (s *Server) PutSQLTable(fqn string, candidates ...*coordinatesv1.DatabaseCoordinates) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sqlTables[fqn] = append(s.sqlTables[fqn], candidates...)
}

// BatchIdsByCoordinates returns one match for each requested name, in the
// order of the request. An unknown name has no candidates.
func (c *coordinatesSrv) BatchIdsByCoordinates(_ context.Context, req *coordinatesv1.BatchIdsByCoordinatesRequest) (*coordinatesv1.BatchIdsByCoordinatesResponse, error) {
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &coordinatesv1.BatchIdsByCoordinatesResponse{}
	for _, fqn := range req.GetSqlFqn() {
		m := &coordinatesv1.BatchIdsByCoordinatesResponse_MatchedCoordinates{SqlFqn: fqn}
		for _, cand := range s.sqlTables[fqn] {
			m.Candidates = append(m.Candidates, clone(cand))
		}
		resp.MatchedCoordinates = append(resp.MatchedCoordinates, m)
	}
	return resp, nil
}
