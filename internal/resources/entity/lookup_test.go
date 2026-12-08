package entity

import (
	"testing"

	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// TestCandidateEntityID checks that the identifier of the warehouse table
// wins over another identifier of the same candidate.
func TestCandidateEntityID(t *testing.T) {
	dbt := &entitiesv1.Identifier{EntityId: "entity-model", Id: &entitiesv1.Identifier_DbtCoreNode{
		DbtCoreNode: &entitiesv1.DbtCoreNodeIdentifier{IntegrationId: "shop", NodeId: "model.shop.orders"},
	}}
	table := &entitiesv1.Identifier{EntityId: "entity-table", Id: &entitiesv1.Identifier_SnowflakeTable{
		SnowflakeTable: &entitiesv1.SnowflakeTableIdentifier{Account: "acme", Database: "analytics", Schema: "finance", Table: "orders"},
	}}
	noID := &entitiesv1.Identifier{Id: &entitiesv1.Identifier_Custom{Custom: &entitiesv1.CustomIdentifier{Id: "x"}}}
	tests := []struct {
		name string
		ids  []*entitiesv1.Identifier
		want string
	}{
		{"table after another identifier", []*entitiesv1.Identifier{dbt, table}, "entity-table"},
		{"no table identifier", []*entitiesv1.Identifier{noID, dbt}, "entity-model"},
		{"no entity id", []*entitiesv1.Identifier{noID}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := candidateEntityID(&coordinatesv1.DatabaseCoordinates{Identifiers: tt.ids})
			if got != tt.want {
				t.Errorf("candidateEntityID = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMapResolveField(t *testing.T) {
	sels := []selector{
		{name: sqlFqnAttr, attr: path.Root(sqlFqnAttr)},
		{name: "redshift_table", attr: path.Root("items").AtListIndex(1).AtName("redshift_table"), id: &entitiesv1.Identifier{}},
	}
	tests := map[string]path.Path{
		"ids[0].synq_path.path":         path.Root(sqlFqnAttr),
		"ids[1].redshift_table.cluster": path.Root("items").AtListIndex(1).AtName("redshift_table").AtName("cluster"),
		"ids[1].redshift_table":         path.Root("items").AtListIndex(1).AtName("redshift_table"),
	}
	for field, want := range tests {
		got, ok := mapResolveField(field, sels)
		if !ok || !got.Equal(want) {
			t.Errorf("mapResolveField(%q) = %v, %v, want %v", field, got, ok, want)
		}
	}
	if _, ok := mapResolveField("ids[2].x", sels); ok {
		t.Error("an index out of range must not map")
	}
}
