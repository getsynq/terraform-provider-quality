package domain_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/v2/domainsv2grpc"
	domainsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/v2"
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
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/domain"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
	"github.com/getsynq/terraform-provider-quality/internal/resources/domain"
)

func TestMain(m *testing.M) { qacctest.Main(m) }

const (
	addr      = "quality_domain.test"
	upsertRPC = domainsv2grpc.DomainsService_Upsert_FullMethodName
	deleteRPC = domainsv2grpc.DomainsService_Delete_FullMethodName

	// The query of the tests is not in the canonical form of the fake.
	query     = `in_folder( static_paths("folder-finance"),  deep=true )`
	entityA   = "table-finance-orders"
	entityB   = "table-finance-invoices"
	fixedID   = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172"
	foreignID = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506173"
)

// config is a domain. extra is more HCL in the resource block.
func config(title, extra string) string {
	return fmt.Sprintf(`
resource "quality_domain" "test" {
  name = %q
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
  to = quality_domain.test
  id = %q
}
`, id)
}

// writes returns the Upsert requests that wrote, without the plan checks.
func writes(fake *fakeapi.Server) []*domainsv2.UpsertRequest {
	var out []*domainsv2.UpsertRequest
	for _, r := range fake.Requests(upsertRPC) {
		if rq := r.(*domainsv2.UpsertRequest); !rq.ValidateOnly {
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

func storedDefinition(resolverQL string, entityIDs ...string) *domainsv2.DomainDefinition {
	def := &domainsv2.DomainDefinition{}
	if resolverQL != "" {
		def.Parts = append(def.Parts, &domainsv2.DomainDefinition_Part{
			Id:   "part-q",
			Part: &domainsv2.DomainDefinition_Part_Query{Query: &domainsv2.DomainQuery{RenderedResolverQl: resolverQL}},
		})
	}
	for i, id := range entityIDs {
		def.Parts = append(def.Parts, &domainsv2.DomainDefinition_Part{
			Id:   fmt.Sprintf("part-e%d", i),
			Part: &domainsv2.DomainDefinition_Part_EntityId{EntityId: id},
		})
	}
	return def
}

func checkStored(t *testing.T, fake *fakeapi.Server, legacy bool, title, description string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
		d, ok := fake.Domain(id)
		if !ok {
			return fmt.Errorf("the fake has no domain %q", id)
		}
		if d.Name != title || d.Description != description {
			return fmt.Errorf("stored title, description = %q, %q, want %q, %q", d.Name, d.Description, title, description)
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

func TestDomainCRUD(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			domain.SetValidateOnly(t, !legacy)
			var id, etag string
			full := config("Finance", `
  description = "Finance reporting"
  `+definition(query, entityA, entityB))
			renamed := config("Finance marts", `
  `+definition(query, entityA, entityB))
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				CheckDestroy: func(*terraform.State) error {
					if _, ok := fake.Domain(id); ok {
						return fmt.Errorf("the domain %q still exists", id)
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
							resource.TestCheckResourceAttr(addr, "name", "Finance"),
							resource.TestCheckNoResourceAttr(addr, "parent_id"),
							resource.TestCheckResourceAttr(addr, "definition.parts.#", "3"),
							// The state keeps the configured text, not the canonical form.
							resource.TestCheckResourceAttr(addr, "definition.parts.0.query.resolver_ql", query),
							resource.TestCheckResourceAttr(addr, "definition.parts.1.entity_id", entityA),
							resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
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
							resource.TestCheckResourceAttr(addr, "name", "Finance marts"),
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
							d, _ := fake.Domain(id)
							d.Definition = storedDefinition(canonical(t, query), entityB, entityA)
							parts := d.Definition.Parts
							parts[0], parts[2] = parts[2], parts[0]
							d.Etag = ""
							fake.PutDomain(d)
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
			d := dels[0].(*domainsv2.DeleteRequest)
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

func TestDomainImportAdopts(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			domain.SetValidateOnly(t, !legacy)
			fake.PutDomain(&domainsv2.Domain{
				Id:         fixedID,
				Name:       "Finance",
				Definition: storedDefinition(canonical(t, query), entityA, entityB),
			})
			cfg := config("Finance", definition(canonical(t, query), entityA, entityB))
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
func TestDomainKeepsAppDefinition(t *testing.T) {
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
					d, _ := fake.Domain(id)
					d.Definition = storedDefinition(canonical(t, query), entityA)
					d.Etag = ""
					fake.PutDomain(d)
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
					resource.TestCheckResourceAttr(addr, "definition.parts.#", "2"),
					func(*terraform.State) error {
						d, _ := fake.Domain(id)
						if len(d.GetDefinition().GetParts()) != 2 {
							return fmt.Errorf("the update changed the definition: %v", d)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestDomainRefusesOtherNamespace(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutDomain(&domainsv2.Domain{Id: foreignID, Name: "Finance", ConfigNamespace: proto.String("synqcli")})
	var id string
	setNamespace := func(ns string) func() {
		return func() {
			d, _ := fake.Domain(id)
			d.ConfigNamespace = proto.String(ns)
			fake.PutDomain(d)
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// The import passes. The plan refuses the update and tells how
				// to take the domain over.
				Config:      importBlock(foreignID) + config("Finance", ""),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the domain: another tool manages it.*expected_config_namespace = "synqcli"`),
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
				ExpectError: regexp.MustCompile(`(?s)Cannot update the domain: another tool manages it.*tofu\s+state\s+rm`),
			},
			{
				Config: config("Finance", ""),
				// OpenTofu plans the configuration before a destroy, so the guard of
				// the update can stop it first. Both errors say what to do.
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Cannot (update|delete) the domain: another tool manages it`),
			},
			{
				PreConfig: setNamespace(common.Namespace),
				Config:    config("Finance", ""),
			},
		},
	})
	if d, ok := fake.Domain(foreignID); !ok || d.Name != "Finance" || d.GetConfigNamespace() != "synqcli" {
		t.Errorf("the domain of the other namespace changed: %v", d)
	}
}

func TestDomainTakeOver(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutDomain(&domainsv2.Domain{Id: foreignID, Name: "Finance", ConfigNamespace: proto.String("synqcli")})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      importBlock(foreignID) + config("Finance", `expected_config_namespace = "team-b"`),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the domain.*stored\s+namespace is "synqcli"`),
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
						d, _ := fake.Domain(foreignID)
						if d.GetConfigNamespace() != common.Namespace || d.Name != "Finance marts" {
							return fmt.Errorf("stored domain = %v, want the take over", d)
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

func TestDomainRefusesIntegrationSource(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutDomain(&domainsv2.Domain{Id: fixedID, Name: "Finance", Source: domainsv2.Domain_SOURCE_ATLAN})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock(fixedID) + config("Finance", ""),
			ExpectError: regexp.MustCompile(`(?s)comes from an integration.*SOURCE_ATLAN`),
		}},
	})
}

func TestDomainImportUnknownID(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock(fixedID) + config("Finance", ""),
			ExpectError: regexp.MustCompile(`does not exist`),
		}},
	})
}

func TestDomainPlanCheck(t *testing.T) {
	fake, c := fakeapi.Start(t)
	domain.SetValidateOnly(t, true)
	st, err := status.New(codes.InvalidArgument, "invalid request").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{
			Field:       "definition.parts[0].query.resolver_ql",
			Description: "the query references a domain",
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
				ExpectError: regexp.MustCompile(`(?s)refused the value of this attribute:\s+the\s+query\s+references\s+a\s+domain.*INVALID_ARGUMENT.*definition.parts\[0\].query.resolver_ql`),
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
	if !reqs[0].(*domainsv2.UpsertRequest).ValidateOnly {
		t.Error("the first request is not a plan check")
	}
	if w := writes(fake); len(w) != 1 {
		t.Fatalf("writes = %d, want 1", len(w))
	}
	checked := reqs[len(reqs)-2].(*domainsv2.UpsertRequest)
	if !checked.ValidateOnly || checked.GetConfigNamespace() != common.Namespace || checked.Id == "" || checked.Definition == nil {
		t.Errorf("plan check request = %v", checked)
	}
}

func TestDomainAborted(t *testing.T) {
	fake, c := fakeapi.Start(t)
	// The test checks the apply. The plan check would get the ABORTED first.
	domain.SetValidateOnly(t, false)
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

func TestDomainGone(t *testing.T) {
	fake, c := fakeapi.Start(t)
	cfg := config("Finance", definition(query, entityA))
	deleteAll := func() {
		for _, r := range writes(fake) {
			_, _ = c.Domains().Delete(context.Background(), &domainsv2.DeleteRequest{
				Id: r.Id, ConfigNamespace: proto.String(common.Namespace),
			})
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				// A person deletes the domain in the app. The plan
				// creates it again.
				PreConfig: deleteAll,
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
			{
				// The delete of a domain that is already gone succeeds.
				PreConfig: deleteAll,
				Config:    cfg,
				Destroy:   true,
			},
		},
	})
}

// A sub-domain names its parent, and its definition includes a data product
// and another domain of the same configuration.
func TestDomainHierarchy(t *testing.T) {
	fake, c := fakeapi.Start(t)
	parent := `
resource "quality_domain" "parent" {
  name = "Finance"
}
`
	product := `
resource "quality_data_product" "orders" {
  title = "Orders"
}
`
	sub := func(parentRef string) string {
		return parent + product + `
resource "quality_domain" "other" {
  name = "Payments"
}
` + config("Finance reporting", parentRef+`
  definition = {
    parts = [
      { dataproduct_id = quality_data_product.orders.id },
      { domain_id = quality_domain.other.id },
    ]
  }`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: sub("parent_id = quality_domain.parent.id"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(addr, "parent_id", "quality_domain.parent", "id"),
					resource.TestCheckResourceAttrPair(addr, "definition.parts.0.dataproduct_id", "quality_data_product.orders", "id"),
					resource.TestCheckResourceAttrPair(addr, "definition.parts.1.domain_id", "quality_domain.other", "id"),
					resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
						d, _ := fake.Domain(id)
						if d.GetParentId() == "" || len(d.GetDefinition().GetParts()) != 2 {
							return fmt.Errorf("stored domain = %v", d)
						}
						return nil
					}),
				),
			},
			{
				// The parent in the entity form is the same parent.
				Config: sub(`parent_id = "domain-${quality_domain.parent.id}"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// The config removes the parent: the update detaches the domain.
				Config: sub(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "parent_id"),
					resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
						if d, _ := fake.Domain(id); d.ParentId != nil {
							return fmt.Errorf("the domain still has the parent %q", d.GetParentId())
						}
						return nil
					}),
				),
			},
		},
	})
}

// The server reads a query that is only a domain reference back as a
// domain_id part. The plan converges, and a change of the domain in the query
// is still a change.
func TestDomainQueryOfOneDomain(t *testing.T) {
	_, c := fakeapi.Start(t)
	cfg := func(other string) string {
		return `
resource "quality_domain" "a" {
  name = "Payments"
}

resource "quality_domain" "b" {
  name = "Billing"
}
` + config("Finance", `
  definition = {
    parts = [
      { query = { resolver_ql = "in_domain( '${quality_domain.`+other+`.id}' )" } },
    ]
  }`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: cfg("a"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: cfg("b"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// The API refuses to delete a domain with sub-domains. The error names the
// server message.
func TestDomainDeleteWithSubDomain(t *testing.T) {
	fake, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: config("Finance", "")},
			{
				PreConfig: func() {
					var parentID string
					for _, w := range writes(fake) {
						parentID = w.Id
					}
					fake.PutDomain(&domainsv2.Domain{Id: fixedID, Name: "Payments", ParentId: proto.String(parentID)})
				},
				Config:      config("Finance", ""),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`(?s)FAILED_PRECONDITION.*sub-domains`),
			},
			{
				PreConfig: func() {
					_, _ = c.Domains().Delete(context.Background(), &domainsv2.DeleteRequest{Id: fixedID})
				},
				Config: config("Finance", ""),
			},
		},
	})
}

func TestSameDefinition(t *testing.T) {
	common.SetResolverQLTranslator(func(_ context.Context, text string) (string, error) {
		return fakeapi.CanonicalResolverQl(text)
	})
	t.Cleanup(func() { common.SetResolverQLTranslator(nil) })
	ctx := context.Background()
	partType := types.ObjectType{AttrTypes: gen.DomainDefinitionPartModel{}.AttrTypes()}
	queryType := gen.DomainQueryModel{}.AttrTypes()
	part := func(attrName, value string, query attr.Value) attr.Value {
		v := map[string]attr.Value{
			"entity_id":      types.StringNull(),
			"dataproduct_id": types.StringNull(),
			"domain_id":      types.StringNull(),
			"query":          types.ObjectNull(queryType),
		}
		if attrName == "query" {
			v["query"] = query
		} else {
			v[attrName] = types.StringValue(value)
		}
		return types.ObjectValueMust(partType.AttrTypes, v)
	}
	pin := func(id string) attr.Value { return part("entity_id", id, nil) }
	dp := func(id string) attr.Value { return part("dataproduct_id", id, nil) }
	dom := func(id string) attr.Value { return part("domain_id", id, nil) }
	q := func(text string) attr.Value {
		return part("query", "", types.ObjectValueMust(queryType, map[string]attr.Value{"resolver_ql": common.NewResolverQLValue(text)}))
	}
	def := func(parts ...attr.Value) types.Object {
		return types.ObjectValueMust(gen.DomainDefinitionModel{}.AttrTypes(), map[string]attr.Value{
			"parts": types.ListValueMust(partType, parts),
		})
	}
	null := types.ObjectNull(gen.DomainDefinitionModel{}.AttrTypes())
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
		{"same references", def(dp("x"), dom("y")), def(dom("y"), dp("x")), true},
		{"entity form of a reference", def(dp("dataproduct-x"), dom("domain-y")), def(dom("y"), dp("x")), true},
		{"one id in another kind of part", def(dp("x")), def(dom("x")), false},
		{"one id in another kind of part, pinned", def(pin("x")), def(dom("x")), false},
		{"domain reference as a query", def(dom("domain-x")), def(q(`in_domain( 'x' )`)), true},
		{"other domain in a query", def(dom("x")), def(q(`in_domain("y")`)), false},
		{"one query less", def(q("a(1)"), q("a(1)")), def(q("a(1)")), false},
		{"null is no parts", null, def(), true},
		{"null and parts", null, def(pin("x")), false},
		{"unknown", types.ObjectUnknown(gen.DomainDefinitionModel{}.AttrTypes()), def(), false},
	}
	for _, tc := range cases {
		got, diags := domain.SameDefinition(ctx, tc.a, tc.b)
		if diags.HasError() {
			t.Fatalf("%s: %v", tc.name, diags)
		}
		if got != tc.want {
			t.Errorf("%s: SameDefinition = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestAccDomain runs against a real workspace. It needs TF_ACC=1,
// QUALITY_CLIENT_ID, QUALITY_CLIENT_SECRET and QUALITY_API_ENDPOINT or
// QUALITY_REGION.
func TestAccDomain(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	title := "tf-acc-" + acctest.RandString(10)
	extra := `
  description = "Acceptance test"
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
					resource.TestCheckResourceAttr(addr, "name", title),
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

// TestAccDomainFilter uses a query with a filter argument. The server
// stores it in another form, and the plan must still converge.
func TestAccDomainFilter(t *testing.T) {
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

// TestAccDomainHierarchy writes a sub-domain. Its definition has a query
// that is only a domain reference. The server reads such a query back as a
// domain_id part, and the plan must still converge.
func TestAccDomainHierarchy(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	name := "tf-acc-" + acctest.RandString(10)
	cfg := fmt.Sprintf(`
resource "quality_domain" "parent" {
  name = "%[1]s-parent"
}

resource "quality_domain" "other" {
  name = "%[1]s-other"
}
`, name) + config(name, `
  parent_id = quality_domain.parent.id
  definition = {
    parts = [
      { query = { resolver_ql = "in_domain(\"${quality_domain.other.id}\")" } },
    ]
  }`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{{
			Config: cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.TestCheckResourceAttrPair(addr, "parent_id", "quality_domain.parent", "id"),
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
		if rs.Type != "quality_domain" {
			continue
		}
		res, err := c.Domains().BatchGet(context.Background(), &domainsv2.BatchGetRequest{Ids: []string{rs.Primary.ID}})
		if err != nil {
			return err
		}
		if len(res.GetDomains()) > 0 {
			return fmt.Errorf("the domain %q still exists", rs.Primary.ID)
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
