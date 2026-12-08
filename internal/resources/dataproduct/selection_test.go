package dataproduct_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	qacctest "github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

func TestDataProductWarnsEmptySelection(t *testing.T) {
	fake, c := fakeapi.Start(t)
	const (
		finance = `in_folder(static_paths("folder-finance"), deep=true)`
		empty   = `with_integration_ids("integration-empty")`
	)
	fake.SetQueryResult(finance, "entity-orders")
	config := map[string]any{
		"title": "Finance",
		"definition": map[string]any{"parts": []any{
			map[string]any{"entity_id": "entity-orders"},
			map[string]any{"query": map[string]any{"resolver_ql": finance}},
			map[string]any{"query": map[string]any{"resolver_ql": empty}},
			map[string]any{"query": map[string]any{"resolver_ql": qacctest.Unknown}},
		}},
	}
	w := qacctest.Warnings(t, qacctest.PlanCreate(t, c, "quality_data_product", config))
	want := tftypes.NewAttributePath().WithAttributeName("definition").WithAttributeName("parts").
		WithElementKeyInt(2).WithAttributeName("query").WithAttributeName("resolver_ql")
	if len(w) != 1 || w[0].Summary != "The selection matches no asset" || !w[0].Attribute.Equal(want) {
		t.Errorf("warnings = %v, want one on %s", w, want)
	}
	if n := len(fake.Requests("/synq.queries.v1.QueriesService/ResolveQuery")); n != 2 {
		t.Errorf("ResolveQuery calls = %d, want 2: one for each known text", n)
	}
}
