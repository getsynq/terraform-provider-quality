package dataproduct_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/dataproducts/v2/dataproductsv2grpc"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	qacctest "github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/dataproduct"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
	"github.com/getsynq/terraform-provider-quality/internal/resources/dataproduct"
)

func TestMain(m *testing.M) { qacctest.Main(m) }

const (
	addr      = "quality_data_product.test"
	upsertRPC = dataproductsv2grpc.DataproductsService_Upsert_FullMethodName
	deleteRPC = dataproductsv2grpc.DataproductsService_Delete_FullMethodName

	// The query of the tests is not in the canonical form of the fake.
	query     = `in_folder( static_paths("folder-finance"),  deep=true )`
	entityA   = "table-finance-orders"
	entityB   = "table-finance-invoices"
	fixedID   = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172"
	foreignID = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506173"
)

// config is a data product. extra is more HCL in the resource block.
func config(title, extra string) string {
	return fmt.Sprintf(`
resource "quality_data_product" "test" {
  title = %q
  %s
}
`, title, extra)
}

// definition is the HCL of a definition with one query part and two pinned
// assets, in this order.
func definition(resolverQL string, entityIDs ...string) string {
	parts := []string{fmt.Sprintf(`{ query = { resolver_ql = %q } }`, resolverQL)}
	for _, id := range entityIDs {
		parts = append(parts, fmt.Sprintf(`{ entity_id = %q }`, id))
	}
	return "definition = {\n    parts = [\n      " + strings.Join(parts, ",\n      ") + ",\n    ]\n  }"
}

func importBlock(id string) string {
	return fmt.Sprintf(`
import {
  to = quality_data_product.test
  id = %q
}
`, id)
}

// writes returns the Upsert requests that wrote, without the plan checks.
func writes(fake *fakeapi.Server) []*dataproductsv2.UpsertRequest {
	var out []*dataproductsv2.UpsertRequest
	for _, r := range fake.Requests(upsertRPC) {
		if rq := r.(*dataproductsv2.UpsertRequest); !rq.ValidateOnly {
			out = append(out, rq)
		}
	}
	return out
}

func canonical(t *testing.T, expr string) string {
	t.Helper()
	c, err := fakeapi.CanonicalResolverQl(expr)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func storedDefinition(resolverQL string, entityIDs ...string) *dataproductsv2.DataproductDefinition {
	def := &dataproductsv2.DataproductDefinition{}
	if resolverQL != "" {
		def.Parts = append(def.Parts, &dataproductsv2.DataproductDefinition_Part{
			Id:   "part-q",
			Part: &dataproductsv2.DataproductDefinition_Part_Query{Query: &dataproductsv2.DataproductQuery{RenderedResolverQl: resolverQL}},
		})
	}
	for i, id := range entityIDs {
		def.Parts = append(def.Parts, &dataproductsv2.DataproductDefinition_Part{
			Id:   fmt.Sprintf("part-e%d", i),
			Part: &dataproductsv2.DataproductDefinition_Part_EntityId{EntityId: id},
		})
	}
	return def
}

func checkStored(t *testing.T, fake *fakeapi.Server, legacy bool, title, description string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
		d, ok := fake.Dataproduct(id)
		if !ok {
			return fmt.Errorf("the fake has no data product %q", id)
		}
		if d.Title != title || d.Description != description {
			return fmt.Errorf("stored title, description = %q, %q, want %q, %q", d.Title, d.Description, title, description)
		}
		if want := !legacy; (d.GetConfigNamespace() == common.Namespace) != want {
			return fmt.Errorf("stored config namespace = %q, legacy = %v", d.GetConfigNamespace(), legacy)
		}
		parts := d.GetDefinition().GetParts()
		if len(parts) != 3 || parts[0].GetQuery().GetRenderedResolverQl() != canonical(t, query) {
			return fmt.Errorf("stored definition = %v", d.GetDefinition())
		}
		return nil
	})
}

func TestDataProductCRUD(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			dataproduct.SetValidateOnly(t, !legacy)
			var id, etag string
			full := config("Finance", `
  description = "Finance reporting"
  folder      = "Finance"
  priority    = "PRIORITY_P1"
  `+definition(query, entityA, entityB))
			renamed := config("Finance marts", `
  folder   = "Finance"
  priority = "PRIORITY_P1"
  `+definition(query, entityA, entityB))
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				CheckDestroy: func(*terraform.State) error {
					if _, ok := fake.Dataproduct(id); ok {
						return fmt.Errorf("the data product %q still exists", id)
					}
					return nil
				},
				Steps: []resource.TestStep{
					{
						Config: full,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "title", "Finance"),
							resource.TestCheckResourceAttr(addr, "priority", "PRIORITY_P1"),
							resource.TestCheckResourceAttr(addr, "definition.parts.#", "3"),
							// The state keeps the configured text, not the canonical form.
							resource.TestCheckResourceAttr(addr, "definition.parts.0.query.resolver_ql", query),
							resource.TestCheckResourceAttr(addr, "definition.parts.1.entity_id", entityA),
							resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
							resource.TestCheckResourceAttrWith(addr, "entity_id", func(v string) error {
								if v == "" {
									return fmt.Errorf("entity_id is empty")
								}
								return nil
							}),
							resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
								id = v
								return nil
							}),
							resource.TestCheckResourceAttrWith(addr, "etag", func(v string) error {
								etag = v
								return nil
							}),
							checkStored(t, fake, legacy, "Finance", "Finance reporting"),
							func(*terraform.State) error {
								w := writes(fake)
								if len(w) != 1 {
									return fmt.Errorf("writes = %d, want 1", len(w))
								}
								if w[0].Etag != nil || w[0].GetConfigNamespace() != common.Namespace || w[0].Id != id || w[0].Definition == nil {
									return fmt.Errorf("create request = %v", w[0])
								}
								return nil
							},
						),
					},
					{
						ResourceName:      addr,
						ImportState:       true,
						ImportStateVerify: true,
						// The import reads the canonical form.
						ImportStateVerifyIgnore: append([]string{"definition.parts.0.query.resolver_ql"},
							ignoreIf(legacy, "config_namespace")...),
					},
					{
						// The config removes the description: the update clears it.
						Config: renamed,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "title", "Finance marts"),
							resource.TestCheckNoResourceAttr(addr, "description"),
							checkStored(t, fake, legacy, "Finance marts", ""),
							func(*terraform.State) error {
								w := writes(fake)
								last := w[len(w)-1]
								if last.GetEtag() != etag || last.Id != id || last.GetConfigNamespace() != common.Namespace {
									return fmt.Errorf("update request = %v, want the etag %q of the last read", last, etag)
								}
								return nil
							},
						),
					},
					{
						// The server returns the parts in another order, with
						// other part ids. The plan shows no change.
						PreConfig: func() {
							d, _ := fake.Dataproduct(id)
							d.Definition = storedDefinition(canonical(t, query), entityB, entityA)
							parts := d.Definition.Parts
							parts[0], parts[2] = parts[2], parts[0]
							d.Etag = ""
							fake.PutDataproduct(d)
						},
						Config: renamed,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
				},
			})
			dels := fake.Requests(deleteRPC)
			if len(dels) != 1 {
				t.Fatalf("Delete calls = %d, want 1", len(dels))
			}
			d := dels[0].(*dataproductsv2.DeleteRequest)
			if d.GetConfigNamespace() != common.Namespace || d.Etag == nil {
				t.Errorf("delete request = %v, want the namespace and the etag", d)
			}
		})
	}
}

func ignoreIf(cond bool, attrs ...string) []string {
	if cond {
		return attrs
	}
	return nil
}

func TestDataProductImportAdopts(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			dataproduct.SetValidateOnly(t, !legacy)
			fake.PutDataproduct(&dataproductsv2.Dataproduct{
				Id:         fixedID,
				Title:      "Finance",
				Priority:   dataproductsv2.Dataproduct_PRIORITY_P2,
				Definition: storedDefinition(canonical(t, query), entityA, entityB),
			})
			cfg := config("Finance", `
  priority = "PRIORITY_P2"
  `+definition(canonical(t, query), entityA, entityB))
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				Steps: []resource.TestStep{
					{
						// The import writes nothing. The plan shows only the
						// adoption of the config namespace.
						Config:             importBlock(fixedID) + cfg,
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PostApplyPostRefresh: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
								plancheck.ExpectKnownValue(addr, tfjsonpath.New("config_namespace"), knownvalue.StringExact(common.Namespace)),
							},
						},
					},
					{
						PreConfig: func() {
							if w := writes(fake); len(w) != 0 {
								t.Errorf("the import plan wrote %d times", len(w))
							}
						},
						Config: importBlock(fixedID) + cfg,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "id", fixedID),
							resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
						),
					},
					{
						Config: cfg,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
				},
			})
			if w := writes(fake); len(w) != 1 {
				t.Errorf("writes = %d, want only the adoption", len(w))
			}
		})
	}
}

// If the configuration does not set the definition, a change in the app
// shows no change in the plan, and the update keeps it.
func TestDataProductKeepsAppDefinition(t *testing.T) {
	fake, c := fakeapi.Start(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: config("Finance", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
					id = v
					return nil
				}),
			},
			{
				PreConfig: func() {
					d, _ := fake.Dataproduct(id)
					d.Definition = storedDefinition(canonical(t, query), entityA)
					d.Priority = dataproductsv2.Dataproduct_PRIORITY_P3
					d.Etag = ""
					fake.PutDataproduct(d)
				},
				Config:   config("Finance", ""),
				PlanOnly: true,
			},
			{
				Config: config("Finance marts", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "priority", "PRIORITY_P3"),
					resource.TestCheckResourceAttr(addr, "definition.parts.#", "2"),
					func(*terraform.State) error {
						d, _ := fake.Dataproduct(id)
						if len(d.GetDefinition().GetParts()) != 2 || d.Priority != dataproductsv2.Dataproduct_PRIORITY_P3 {
							return fmt.Errorf("the update changed the definition or the priority: %v", d)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestDataProductRefusesOtherNamespace(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutDataproduct(&dataproductsv2.Dataproduct{Id: foreignID, Title: "Finance", ConfigNamespace: proto.String("synqcli")})
	var id string
	setNamespace := func(ns string) func() {
		return func() {
			d, _ := fake.Dataproduct(id)
			d.ConfigNamespace = proto.String(ns)
			fake.PutDataproduct(d)
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// The import passes. The plan refuses the update and tells how
				// to take the data product over.
				Config:      importBlock(foreignID) + config("Finance", ""),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the data product: another tool manages it.*expected_config_namespace = "synqcli"`),
			},
			{
				Config: config("Finance", ""),
				Check: resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
					id = v
					return nil
				}),
			},
			{
				PreConfig:   setNamespace("synqcli"),
				Config:      config("Finance marts", ""),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the data product: another tool manages it.*tofu\s+state\s+rm`),
			},
			{
				Config: config("Finance", ""),
				// OpenTofu plans the configuration before a destroy, so the guard of
				// the update can stop it first. Both errors say what to do.
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Cannot (update|delete) the data product: another tool manages it`),
			},
			{
				PreConfig: setNamespace(common.Namespace),
				Config:    config("Finance", ""),
			},
		},
	})
	if d, ok := fake.Dataproduct(foreignID); !ok || d.Title != "Finance" || d.GetConfigNamespace() != "synqcli" {
		t.Errorf("the data product of the other namespace changed: %v", d)
	}
}

func TestDataProductTakeOver(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutDataproduct(&dataproductsv2.Dataproduct{Id: foreignID, Title: "Finance", ConfigNamespace: proto.String("synqcli")})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      importBlock(foreignID) + config("Finance", `expected_config_namespace = "team-b"`),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the data product.*stored\s+namespace is "synqcli"`),
			},
			{
				Config: importBlock(foreignID) + config("Finance marts", `expected_config_namespace = "synqcli"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
					func(*terraform.State) error {
						d, _ := fake.Dataproduct(foreignID)
						if d.GetConfigNamespace() != common.Namespace || d.Title != "Finance marts" {
							return fmt.Errorf("stored data product = %v, want the take over", d)
						}
						w := writes(fake)
						if len(w) != 1 || w[0].GetExpectedConfigNamespace() != "synqcli" {
							return fmt.Errorf("writes = %v, want one take over", w)
						}
						return nil
					},
				),
			},
			{
				Config: config("Finance", `expected_config_namespace = "synqcli"`),
				Check: func(*terraform.State) error {
					w := writes(fake)
					if len(w) != 2 || w[1].ExpectedConfigNamespace != nil {
						return fmt.Errorf("writes = %v, want an update without expected_config_namespace", w)
					}
					return nil
				},
			},
		},
	})
}

func TestDataProductRefusesIntegrationSource(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutDataproduct(&dataproductsv2.Dataproduct{Id: fixedID, Title: "Finance", Source: dataproductsv2.Dataproduct_SOURCE_ATLAN})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock(fixedID) + config("Finance", ""),
			ExpectError: regexp.MustCompile(`(?s)comes from an integration.*SOURCE_ATLAN`),
		}},
	})
}

func TestDataProductImportUnknownID(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock(fixedID) + config("Finance", ""),
			ExpectError: regexp.MustCompile(`does not exist`),
		}},
	})
}

func TestDataProductPlanCheck(t *testing.T) {
	fake, c := fakeapi.Start(t)
	dataproduct.SetValidateOnly(t, true)
	st, err := status.New(codes.InvalidArgument, "invalid request").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{
			Field:       "definition.parts[0].query.resolver_ql",
			Description: "the query references a data product",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNext(upsertRPC, st.Err())
	cfg := config("Finance", definition(query, entityA))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      cfg,
				ExpectError: regexp.MustCompile(`(?s)refused the value of this attribute:\s+the\s+query\s+references\s+a\s+data\s+product.*INVALID_ARGUMENT.*definition.parts\[0\].query.resolver_ql`),
			},
			{
				// The check passes: the plan sends validate_only, then the
				// apply writes.
				Config: cfg,
			},
		},
	})
	reqs := fake.Requests(upsertRPC)
	if len(reqs) < 3 {
		t.Fatalf("Upsert calls = %d, want the failed check, the check and the create", len(reqs))
	}
	if !reqs[0].(*dataproductsv2.UpsertRequest).ValidateOnly {
		t.Error("the first request is not a plan check")
	}
	if w := writes(fake); len(w) != 1 {
		t.Fatalf("writes = %d, want 1", len(w))
	}
	checked := reqs[len(reqs)-2].(*dataproductsv2.UpsertRequest)
	if !checked.ValidateOnly || checked.GetConfigNamespace() != common.Namespace || checked.Id == "" || checked.Definition == nil {
		t.Errorf("plan check request = %v", checked)
	}
}

func TestDataProductAborted(t *testing.T) {
	fake, c := fakeapi.Start(t)
	// The test checks the apply. The plan check would get the ABORTED first.
	dataproduct.SetValidateOnly(t, false)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: config("Finance", "")},
			{
				PreConfig: func() {
					fake.FailNext(upsertRPC, status.Error(codes.Aborted, "conflict: the object changed"))
				},
				Config:      config("Finance marts", ""),
				ExpectError: regexp.MustCompile(`(?s)ABORTED.*-refresh-only`),
			},
		},
	})
	// The provider does not retry a write that sent an etag.
	if n := len(writes(fake)); n != 2 {
		t.Errorf("writes = %d, want the create and one failed update", n)
	}
}

func TestDataProductGone(t *testing.T) {
	fake, c := fakeapi.Start(t)
	cfg := config("Finance", definition(query, entityA))
	deleteAll := func() {
		for _, r := range writes(fake) {
			_, _ = c.Dataproducts().Delete(context.Background(), &dataproductsv2.DeleteRequest{
				Id: r.Id, ConfigNamespace: proto.String(common.Namespace),
			})
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				// A person deletes the data product in the app. The plan
				// creates it again.
				PreConfig: deleteAll,
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
			{
				// The delete of a data product that is already gone succeeds.
				PreConfig: deleteAll,
				Config:    cfg,
				Destroy:   true,
			},
		},
	})
}

// An ownership can select a data product of the same configuration.
func TestDataProductOwnership(t *testing.T) {
	fake, c := fakeapi.Start(t)
	cfg := `
resource "quality_owner" "finance" {
  title = "Finance analytics"
}
` + config("Finance", definition(query, entityA)) + `
resource "quality_ownership" "finance" {
  owner_id = quality_owner.finance.id
  selection = {
    dataproduct_id = quality_data_product.test.id
  }
}
`
	const ownershipAddr = "quality_ownership.finance"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(ownershipAddr, "selection.dataproduct_id", addr, "id"),
				resource.TestCheckResourceAttrPair(ownershipAddr, "owner_id", "quality_owner.finance", "id"),
				resource.TestCheckResourceAttrWith(ownershipAddr, "id", func(id string) error {
					o, ok := fake.Ownership(id)
					if !ok {
						return fmt.Errorf("the fake has no ownership %q", id)
					}
					if _, ok := fake.Dataproduct(o.GetSelection().GetDataproductId()); !ok {
						return fmt.Errorf("the ownership selects the unknown data product %q", o.GetSelection().GetDataproductId())
					}
					return nil
				}),
			),
		}},
	})
}

func TestSameDefinition(t *testing.T) {
	common.SetResolverQLTranslator(func(_ context.Context, text string) (string, error) {
		return fakeapi.CanonicalResolverQl(text)
	})
	t.Cleanup(func() { common.SetResolverQLTranslator(nil) })
	ctx := context.Background()
	partType := types.ObjectType{AttrTypes: gen.DataproductDefinitionPartModel{}.AttrTypes()}
	queryType := gen.DataproductQueryModel{}.AttrTypes()
	pin := func(id string) attr.Value {
		return types.ObjectValueMust(partType.AttrTypes, map[string]attr.Value{
			"entity_id": types.StringValue(id),
			"query":     types.ObjectNull(queryType),
		})
	}
	q := func(text string) attr.Value {
		return types.ObjectValueMust(partType.AttrTypes, map[string]attr.Value{
			"entity_id": types.StringNull(),
			"query":     types.ObjectValueMust(queryType, map[string]attr.Value{"resolver_ql": common.NewResolverQLValue(text)}),
		})
	}
	def := func(parts ...attr.Value) types.Object {
		return types.ObjectValueMust(gen.DataproductDefinitionModel{}.AttrTypes(), map[string]attr.Value{
			"parts": types.ListValueMust(partType, parts),
		})
	}
	null := types.ObjectNull(gen.DataproductDefinitionModel{}.AttrTypes())
	cases := []struct {
		name string
		a, b types.Object
		want bool
	}{
		{"same", def(q("a(1)"), pin("x")), def(q("a(1)"), pin("x")), true},
		{"other order and text form", def(q(`a( 'x' )`), q("b(1)"), pin("x"), pin("y")), def(pin("y"), q("b(1)"), pin("x"), q(`a("x")`)), true},
		{"pinned ids as a set", def(pin("x"), pin("x")), def(pin("x")), true},
		{"other query", def(q("a(1)")), def(q("a(2)")), false},
		{"other pinned id", def(pin("x")), def(pin("y")), false},
		{"one query less", def(q("a(1)"), q("a(1)")), def(q("a(1)")), false},
		{"null is no parts", null, def(), true},
		{"null and parts", null, def(pin("x")), false},
		{"unknown", types.ObjectUnknown(gen.DataproductDefinitionModel{}.AttrTypes()), def(), false},
	}
	for _, tc := range cases {
		got, diags := dataproduct.SameDefinition(ctx, tc.a, tc.b)
		if diags.HasError() {
			t.Fatalf("%s: %v", tc.name, diags)
		}
		if got != tc.want {
			t.Errorf("%s: SameDefinition = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestAccDataProduct runs against a real workspace. It needs TF_ACC=1,
// QUALITY_CLIENT_ID, QUALITY_CLIENT_SECRET and QUALITY_API_ENDPOINT or
// QUALITY_REGION.
func TestAccDataProduct(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	title := "tf-acc-" + acctest.RandString(10)
	extra := `
  description = "Acceptance test"
  priority    = "PRIORITY_P2"
  definition = {
    parts = [
      { query = { resolver_ql = "with_type(  \"table\"  )" } },
    ]
  }`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config(title, extra),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "title", title),
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
				),
			},
			{
				Config: config(title+"-renamed", extra),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"definition.parts.0.query.resolver_ql"},
			},
		},
	})
}

// TestAccDataProductFilter uses a query with a filter argument. The server
// stores it in another form, and the plan must still converge.
func TestAccDataProductFilter(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	extra := `
  definition = {
    parts = [
      { query = { resolver_ql = "with_type(\"table\", filter=with_platform(\"snowflake\"))" } },
    ]
  }`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{{
			Config: config("tf-acc-"+acctest.RandString(10), extra),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		}},
	})
}

func checkAccDestroyed(s *terraform.State) error {
	c, err := accClient()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "quality_data_product" {
			continue
		}
		res, err := c.Dataproducts().BatchGet(context.Background(), &dataproductsv2.BatchGetRequest{Ids: []string{rs.Primary.ID}})
		if err != nil {
			return err
		}
		if len(res.GetDataproducts()) > 0 {
			return fmt.Errorf("the data product %q still exists", rs.Primary.ID)
		}
	}
	return nil
}

func accClient() (*client.Client, error) {
	return client.New(context.Background(), client.Config{
		ClientID:     os.Getenv("QUALITY_CLIENT_ID"),
		ClientSecret: os.Getenv("QUALITY_CLIENT_SECRET"),
		Endpoint:     os.Getenv("QUALITY_API_ENDPOINT"),
		Region:       os.Getenv("QUALITY_REGION"),
	})
}
