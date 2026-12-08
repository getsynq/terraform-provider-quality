package entity

import (
	"context"

	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	entitiesentitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/entities/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

// details are the outputs of quality_entity that the resolve call does not give.
type details struct {
	name         types.String
	typ          types.String
	connectionID types.String
}

// readDetails reads the name and the type of the asset with BatchGetEntities.
// A SQL name gave the connection_id already. For an identifier arm, it reads
// the connection_id with BatchDatabaseCoordinates. A value that the API does
// not give is null.
func readDetails(ctx context.Context, c *client.Client, sel selector, res resolved) (details, diag.Diagnostics) {
	d := details{name: types.StringNull(), typ: types.StringNull(), connectionID: types.StringNull()}
	byPath := &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SynqPath{
		SynqPath: &entitiesv1.SynqPathIdentifier{Path: res.entityID},
	}}
	out, err := c.Entities().BatchGetEntities(ctx, &entitiesentitiesv1.BatchGetEntitiesRequest{
		Ids: []*entitiesv1.Identifier{byPath},
	})
	if err != nil {
		return d, common.Diagnose("read the asset "+sel.label, err, nil)
	}
	if e := pickEntity(out.GetEntities(), res.entityID); e != nil {
		if e.GetName() != "" {
			d.name = types.StringValue(e.GetName())
		}
		if e.EntityType != nil {
			d.typ = types.StringValue(e.GetEntityType().String())
		}
	}

	if res.connectionID != "" {
		d.connectionID = types.StringValue(res.connectionID)
		return d, nil
	}
	if sel.id == nil {
		return d, nil
	}
	coords, err := c.Coordinates().BatchDatabaseCoordinates(ctx, &coordinatesv1.BatchDatabaseCoordinatesRequest{
		Ids: []*entitiesv1.Identifier{sel.id},
	})
	if err != nil {
		return d, common.Diagnose("read the connection of the asset "+sel.label, err, nil)
	}
	// The request has one asset. If the coordinates disagree, the
	// connection_id stays null: the provider does not select one.
	conn := ""
	for _, co := range coords.GetCoordinates() {
		id := co.GetConnectionId()
		if id == "" || (conn != "" && conn != id) {
			conn = ""
			break
		}
		conn = id
	}
	if conn != "" {
		d.connectionID = types.StringValue(conn)
	}
	return d, nil
}

// pickEntity returns the entity of the response with the entity id. If no
// entity has it and the response has exactly one entity, that one: the
// server can give another asset of the identity group, as the app shows it.
func pickEntity(entities []*entitiesv1.Entity, entityID string) *entitiesv1.Entity {
	for _, e := range entities {
		if e.GetId().GetEntityId() == entityID || e.GetSynqPath() == entityID {
			return e
		}
	}
	if len(entities) == 1 {
		return entities[0]
	}
	return nil
}
