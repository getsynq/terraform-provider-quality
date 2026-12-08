package ownership_test

import (
	"testing"

	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	qacctest "github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

const resolveQueryRPC = "/synq.queries.v1.QueriesService/ResolveQuery"

func TestOwnershipWarnsEmptySelection(t *testing.T) {
	fake, c := fakeapi.Start(t)
	putOwner(fake, ownerA, common.Namespace)
	const (
		finance = `in_folder(static_paths("folder-finance"), deep=true)`
		empty   = `in_folder(static_paths("folder-empty"), deep=true)`
	)
	fake.SetQueryResult(finance, "entity-orders", "entity-payments")
	config := func(rql any) map[string]any {
		return map[string]any{
			"owner_id": ownerA,
			"selection": map[string]any{"query": map[string]any{
				"name": "Finance marts", "resolver_ql": rql,
			}},
		}
	}

	if w := qacctest.Warnings(t, qacctest.PlanCreate(t, c, "quality_ownership", config(finance))); len(w) != 0 {
		t.Errorf("a selection with assets: warnings = %v, want none", w)
	}
	w := qacctest.Warnings(t, qacctest.PlanCreate(t, c, "quality_ownership", config(empty)))
	want := tftypes.NewAttributePath().WithAttributeName("selection").WithAttributeName("query").WithAttributeName("resolver_ql")
	if len(w) != 1 || w[0].Summary != "The selection matches no asset" || !w[0].Attribute.Equal(want) {
		t.Errorf("an empty selection: warnings = %v, want one on %s", w, want)
	}
	reqs := fake.Requests(resolveQueryRPC)
	if len(reqs) != 2 {
		t.Errorf("ResolveQuery calls = %d, want 2", len(reqs))
	}
	for _, r := range reqs {
		if ps := r.(*queriesv1.ResolveQueryRequest).GetPagination().GetPageSize(); ps != 1 {
			t.Errorf("ResolveQuery page_size = %d, want 1", ps)
		}
	}

	// An unknown text skips the check.
	if w := qacctest.Warnings(t, qacctest.PlanCreate(t, c, "quality_ownership", config(qacctest.Unknown))); len(w) != 0 {
		t.Errorf("an unknown selection: warnings = %v, want none", w)
	}
	if n := len(fake.Requests(resolveQueryRPC)); n != len(reqs) {
		t.Errorf("an unknown selection sent %d ResolveQuery calls, want none", n-len(reqs))
	}
	// An error of the API skips the check. INVALID_ARGUMENT is the job of
	// the validate_only check, so it gives no second diagnostic.
	for _, code := range []codes.Code{codes.Unavailable, codes.InvalidArgument, codes.PermissionDenied} {
		fake.FailNext(resolveQueryRPC, status.Error(code, "failed"))
		if w := qacctest.Warnings(t, qacctest.PlanCreate(t, c, "quality_ownership", config(empty))); len(w) != 0 {
			t.Errorf("ResolveQuery %v: warnings = %v, want none", code, w)
		}
	}
}
