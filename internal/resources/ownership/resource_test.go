package ownership_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	alertsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v1"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	synqv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	qacctest "github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
	"github.com/getsynq/terraform-provider-quality/internal/resources/ownership"
)

func TestMain(m *testing.M) { qacctest.Main(m) }

const (
	addr      = "quality_ownership.test"
	upsertRPC = ownersv1grpc.OwnersService_UpsertOwnership_FullMethodName
	deleteRPC = ownersv1grpc.OwnersService_DeleteOwnership_FullMethodName

	// Owners that the fake has before a test. They stand for owners that
	// another OpenTofu configuration or the app manages.
	ownerA = "0b6f3c1e-2d4a-4c5b-8e7f-9a0b1c2d3e4f"
	ownerB = "1c7a4d2f-3e5b-4d6c-9f80-ab1c2d3e4f50"
	dpID   = "2d8b5e30-4f6c-4e7d-a091-bc2d3e4f5061"
)

// ownerBlock is an owner with a contact. The server refuses an ownership with
// an alert if its owner has no contact.
func ownerBlock(title string) string {
	return fmt.Sprintf(`
resource "quality_owner" "test" {
  title    = %q
  contacts = [{ slack = { channel = "#tf-acc" } }]
}
`, title)
}

// queryConfig is an ownership with a query selection. ownerID is an HCL
// expression. alert is the HCL of the alert attribute, or "".
func queryConfig(ownerID, resolverQL, alert string) string {
	return fmt.Sprintf(`
resource "quality_ownership" "test" {
  owner_id = %s
  selection = {
    query = {
      name        = "Finance marts"
      resolver_ql = %q
    }
  }
  %s
}
`, ownerID, resolverQL, alert)
}

func dataproductConfig(ownerID, dataproductID string) string {
	return fmt.Sprintf(`
resource "quality_ownership" "test" {
  owner_id = %s
  selection = {
    dataproduct_id = %q
  }
}
`, ownerID, dataproductID)
}

func importBlock(id string) string {
	return fmt.Sprintf(`
import {
  to = quality_ownership.test
  id = %q
}
`, id)
}

// writes returns the UpsertOwnership requests that wrote, without the plan checks.
func writes(fake *fakeapi.Server) []*ownersv1.UpsertOwnershipRequest {
	var out []*ownersv1.UpsertOwnershipRequest
	for _, r := range fake.Requests(upsertRPC) {
		if rq := r.(*ownersv1.UpsertOwnershipRequest); !rq.ValidateOnly {
			out = append(out, rq)
		}
	}
	return out
}

// checks returns the UpsertOwnership requests of the plan check.
func checks(fake *fakeapi.Server) []*ownersv1.UpsertOwnershipRequest {
	var out []*ownersv1.UpsertOwnershipRequest
	for _, r := range fake.Requests(upsertRPC) {
		if rq := r.(*ownersv1.UpsertOwnershipRequest); rq.ValidateOnly {
			out = append(out, rq)
		}
	}
	return out
}

func putOwner(fake *fakeapi.Server, id, namespace string) {
	o := &ownersv1.Owner{Id: id, Title: "Owner " + id[:4]}
	if namespace != "" {
		o.ConfigNamespace = proto.String(namespace)
	}
	fake.PutOwner(o)
}

func checkStoredQuery(fake *fakeapi.Server, resolverQL string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
		o, ok := fake.Ownership(id)
		if !ok {
			return fmt.Errorf("the fake has no ownership %q", id)
		}
		want, err := fakeapi.CanonicalResolverQl(resolverQL)
		if err != nil {
			return err
		}
		if got := o.GetSelection().GetQuery().GetRenderedResolverQl(); got != want {
			return fmt.Errorf("stored resolver_ql = %q, want %q", got, want)
		}
		return nil
	})
}

func TestOwnershipCRUD(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			ownership.SetValidateOnly(t, !legacy)
			putOwner(fake, ownerB, common.Namespace)
			fake.PutDataproduct(&dataproductsv2.Dataproduct{Id: dpID, Title: "Finance"})
			const (
				typed     = `in_folder( static_paths("folder-finance"),  deep=true )`
				canonical = `in_folder(static_paths("folder-marts"), deep=true)`
			)
			var id, etag string
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				CheckDestroy: func(*terraform.State) error {
					if _, ok := fake.Ownership(id); ok {
						return fmt.Errorf("the ownership %q still exists", id)
					}
					return nil
				},
				Steps: []resource.TestStep{
					{
						// The server stores the canonical form. The state keeps
						// the text of the configuration, and the plan converges.
						Config: ownerBlock("Finance") + queryConfig("quality_owner.test.id", typed, ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "selection.query.resolver_ql", typed),
							resource.TestCheckResourceAttr(addr, "selection.query.name", "Finance marts"),
							resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
							resource.TestCheckResourceAttrPair(addr, "owner_id", "quality_owner.test", "id"),
							resource.TestCheckResourceAttrWith(addr, "id", func(v string) error { id = v; return nil }),
							resource.TestCheckResourceAttrWith(addr, "etag", func(v string) error { etag = v; return nil }),
							checkStoredQuery(fake, typed),
							func(*terraform.State) error {
								w := writes(fake)
								if len(w) != 1 || w[0].Etag != nil || w[0].GetConfigNamespace() != common.Namespace || w[0].Id != id {
									return fmt.Errorf("create requests = %v", w)
								}
								return nil
							},
						),
					},
					{
						Config: ownerBlock("Finance") + queryConfig("quality_owner.test.id", canonical,
							`alert = { severities = ["SEVERITY_ERROR", "SEVERITY_FATAL"], notify_upstream = true }`),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "alert.severities.#", "2"),
							resource.TestCheckResourceAttr(addr, "alert.notify_upstream", "true"),
							resource.TestCheckResourceAttr(addr, "alert.is_disabled", "false"),
							checkStoredQuery(fake, canonical),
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
						ResourceName:      addr,
						ImportState:       true,
						ImportStateVerify: true,
						// The read of an ownership has no config namespace, so
						// the import shows the adoption.
						ImportStateVerifyIgnore: []string{"config_namespace"},
					},
					{
						// A change of the owner replaces the ownership.
						Config: ownerBlock("Finance") + queryConfig(fmt.Sprintf("%q", ownerB), canonical, ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionReplace)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "owner_id", ownerB),
							resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
								if v == id {
									return fmt.Errorf("the replace kept the id %q", v)
								}
								if _, ok := fake.Ownership(id); ok {
									return fmt.Errorf("the replace did not delete the ownership %q", id)
								}
								id = v
								return nil
							}),
						),
					},
					{
						// The entity form of an id stays in the state.
						Config: ownerBlock("Finance") + dataproductConfig(fmt.Sprintf("%q", "owner-"+ownerB), "dataproduct-"+dpID),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "owner_id", "owner-"+ownerB),
							resource.TestCheckResourceAttr(addr, "selection.dataproduct_id", "dataproduct-"+dpID),
							resource.TestCheckNoResourceAttr(addr, "selection.query"),
						),
					},
				},
			})
			for _, r := range fake.Requests(deleteRPC) {
				d := r.(*ownersv1.DeleteOwnershipRequest)
				if d.GetConfigNamespace() != common.Namespace || d.Etag == nil {
					t.Errorf("delete request = %v, want the namespace and the etag", d)
				}
			}
		})
	}
}

func TestOwnershipKeepsAlertOfTheApp(t *testing.T) {
	fake, c := fakeapi.Start(t)
	putOwner(fake, ownerA, common.Namespace)
	const rql = `in_folder(static_paths("folder-finance"), deep=true)`
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: queryConfig(fmt.Sprintf("%q", ownerA), rql, ""),
				Check:  resource.TestCheckResourceAttrWith(addr, "id", func(v string) error { id = v; return nil }),
			},
			{
				// A person changes the alert in the app. The configuration
				// does not set it, so the plan shows no change.
				PreConfig: func() {
					o, _ := fake.Ownership(id)
					o.Alert = &ownersv1.AlertConfig{
						Severities: []synqv1.Severity{synqv1.Severity_SEVERITY_ERROR},
						IsDisabled: true,
						Ongoing: &alertsv1.OngoingAlertsStrategy{
							Strategy: &alertsv1.OngoingAlertsStrategy_Stream_{Stream: &alertsv1.OngoingAlertsStrategy_Stream{}},
						},
					}
					o.Etag = ""
					fake.PutOwnership(o)
				},
				Config: queryConfig(fmt.Sprintf("%q", ownerA), rql, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "alert.is_disabled", "true"),
					resource.TestCheckResourceAttr(addr, "alert.severities.0", "SEVERITY_ERROR"),
				),
			},
			{
				// A change of one alert field sends the stored value of the others.
				Config: queryConfig(fmt.Sprintf("%q", ownerA), rql, `alert = { severities = ["SEVERITY_FATAL"] }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(*terraform.State) error {
					w := writes(fake)
					a := w[len(w)-1].GetAlert()
					if !a.GetIsDisabled() || a.GetOngoing().GetStream() == nil || fmt.Sprint(a.GetSeverities()) != "[SEVERITY_FATAL]" {
						return fmt.Errorf("update alert = %v, want is_disabled and ongoing of the app", a)
					}
					return nil
				},
			},
		},
	})
}

func TestOwnershipImportAdopts(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			ownership.SetValidateOnly(t, !legacy)
			putOwner(fake, ownerA, "")
			const id = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172"
			const rql = `in_folder(static_paths("folder-finance"), deep=true)`
			fake.PutOwnership(&ownersv1.Ownership{
				Id:      id,
				OwnerId: ownerA,
				Selection: &ownersv1.OwnershipSelection{Selection: &ownersv1.OwnershipSelection_Query{
					Query: &ownersv1.OwnershipQuery{Name: "Finance marts", RenderedResolverQl: rql},
				}},
				Alert: &ownersv1.AlertConfig{Severities: []synqv1.Severity{synqv1.Severity_SEVERITY_ERROR}},
			})
			cfg := queryConfig(fmt.Sprintf("%q", ownerA), rql, "")
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				Steps: []resource.TestStep{
					{
						Config:             importBlock(id) + cfg,
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
					{
						PreConfig: func() {
							if w := writes(fake); len(w) != 0 {
								t.Errorf("the import plan wrote %d times", len(w))
							}
						},
						Config: importBlock(id) + cfg,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "id", id),
							resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
							resource.TestCheckResourceAttr(addr, "alert.severities.0", "SEVERITY_ERROR"),
						),
					},
				},
			})
			w := writes(fake)
			if len(w) != 1 {
				t.Fatalf("writes = %d, want only the adoption", len(w))
			}
			if fmt.Sprint(w[0].GetAlert().GetSeverities()) != "[SEVERITY_ERROR]" {
				t.Errorf("the adoption changed the alert: %v", w[0].GetAlert())
			}
		})
	}
}

func TestOwnershipRefusesOtherNamespace(t *testing.T) {
	fake, c := fakeapi.Start(t)
	putOwner(fake, ownerA, "synqcli")
	putOwner(fake, ownerB, common.Namespace)
	const foreign = "4fad7052-6b8e-4091-c2b3-de4f50617283"
	const rql = `in_folder(static_paths("folder-finance"), deep=true)`
	fake.PutOwnership(&ownersv1.Ownership{
		Id:      foreign,
		OwnerId: ownerA,
		Selection: &ownersv1.OwnershipSelection{Selection: &ownersv1.OwnershipSelection_Query{
			Query: &ownersv1.OwnershipQuery{RenderedResolverQl: rql},
		}},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      importBlock(foreign) + queryConfig(fmt.Sprintf("%q", ownerA), rql, ""),
				ExpectError: regexp.MustCompile(`(?s)Cannot import the ownership: another tool manages its owner.*"synqcli".*expected_config_namespace = "synqcli"`),
			},
			{
				Config:      queryConfig(fmt.Sprintf("%q", ownerA), rql, ""),
				ExpectError: regexp.MustCompile(`(?s)Cannot create the ownership: another tool manages its owner.*"synqcli".*take the owner over\s+first`),
			},
			{Config: queryConfig(fmt.Sprintf("%q", ownerB), rql, "")},
			{
				PreConfig:   func() { putOwner(fake, ownerB, "synqcli") },
				Config:      queryConfig(fmt.Sprintf("%q", ownerB), `in_folder(static_paths("folder-other"), deep=true)`, ""),
				ExpectError: regexp.MustCompile(`Cannot update the ownership: another tool manages its owner`),
			},
			{
				// The read gives the namespace of the owner, so the next plan
				// of the same configuration refuses too.
				Config:      queryConfig(fmt.Sprintf("%q", ownerB), rql, ""),
				ExpectError: regexp.MustCompile(`Cannot update the ownership: another tool manages its owner`),
			},
			{
				// A configuration without the ownership deletes it.
				Config:      "locals {}",
				ExpectError: regexp.MustCompile(`Cannot delete the ownership: another tool manages it`),
			},
			{
				PreConfig: func() { putOwner(fake, ownerB, common.Namespace) },
				Config:    queryConfig(fmt.Sprintf("%q", ownerB), rql, ""),
			},
		},
	})
	if len(writes(fake)) != 1 {
		t.Errorf("writes = %d, want only the create under the owner of OpenTofu", len(writes(fake)))
	}
}

func TestOwnershipPlanCheck(t *testing.T) {
	fake, c := fakeapi.Start(t)
	ownership.SetValidateOnly(t, true)
	putOwner(fake, ownerA, common.Namespace)
	st, err := status.New(codes.InvalidArgument, "invalid request").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{Field: "selection.query.resolver_ql", Description: "unknown function in_fold"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNext(upsertRPC, st.Err())
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: queryConfig(fmt.Sprintf("%q", ownerA), `in_fold("finance")`, ""),
				ExpectError: regexp.MustCompile(
					`(?s)refused the value of this attribute:\s+unknown\s+function\s+in_fold.*INVALID_ARGUMENT.*selection.query.resolver_ql`),
			},
			{
				Config: queryConfig(fmt.Sprintf("%q", ownerA), `in_folder(static_paths("folder-finance"), deep=true)`, ""),
			},
		},
	})
	if n := len(writes(fake)); n != 1 {
		t.Errorf("writes = %d, want 1", n)
	}
	ch := checks(fake)
	if len(ch) < 2 || ch[0].GetConfigNamespace() != common.Namespace {
		t.Errorf("plan checks = %v, want the failed check and the passed check", ch)
	}
}

func TestOwnershipPlanCheckSkips(t *testing.T) {
	fake, c := fakeapi.Start(t)
	ownership.SetValidateOnly(t, true)
	putOwner(fake, ownerA, "")
	putOwner(fake, ownerB, common.Namespace)
	const rql = `in_folder(static_paths("folder-finance"), deep=true)`
	// Each plan check refers to an owner or a data product that the server
	// would refuse, or that the same plan creates or adopts.
	configs := []string{
		ownerBlock("Finance") + queryConfig("quality_owner.test.id", rql, ""),
		queryConfig(fmt.Sprintf("%q", ownerA), rql, ""),
		queryConfig(`"5a0b8163-7c9f-41a2-d3c4-ef5061728394"`, rql, ""),
		dataproductConfig(fmt.Sprintf("%q", ownerB), dpID),
	}
	steps := make([]resource.TestStep, 0, len(configs))
	for _, cfg := range configs {
		steps = append(steps, resource.TestStep{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: true})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: qacctest.Factories(c), Steps: steps})
	if n := len(fake.Requests(upsertRPC)); n != 0 {
		t.Errorf("UpsertOwnership calls = %d, want 0: each plan check must skip", n)
	}
}

func TestOwnershipAborted(t *testing.T) {
	fake, c := fakeapi.Start(t)
	// The test checks the apply. The plan check would get the ABORTED first.
	ownership.SetValidateOnly(t, false)
	putOwner(fake, ownerA, common.Namespace)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: queryConfig(fmt.Sprintf("%q", ownerA), `in_folder(static_paths("folder-finance"), deep=true)`, "")},
			{
				PreConfig: func() {
					fake.FailNext(upsertRPC, status.Error(codes.Aborted, "conflict: the object changed"))
				},
				Config:      queryConfig(fmt.Sprintf("%q", ownerA), `in_folder(static_paths("folder-other"), deep=true)`, ""),
				ExpectError: regexp.MustCompile(`(?s)ABORTED.*-refresh-only`),
			},
		},
	})
	if n := len(writes(fake)); n != 2 {
		t.Errorf("writes = %d, want the create and one failed update", n)
	}
}

func TestOwnershipGone(t *testing.T) {
	fake, c := fakeapi.Start(t)
	putOwner(fake, ownerA, common.Namespace)
	cfg := queryConfig(fmt.Sprintf("%q", ownerA), `in_folder(static_paths("folder-finance"), deep=true)`, "")
	deleteAll := func() {
		for _, r := range writes(fake) {
			_, _ = c.Owners().DeleteOwnership(context.Background(), &ownersv1.DeleteOwnershipRequest{
				Id: r.Id, ConfigNamespace: proto.String(common.Namespace),
			})
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				// A person deletes the ownership in the app. The plan creates it again.
				PreConfig: deleteAll,
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
			{
				// The delete of an ownership that is already gone succeeds.
				PreConfig: deleteAll,
				Config:    cfg,
				Destroy:   true,
			},
		},
	})
}

// TestAccOwnership runs against a real workspace. It needs TF_ACC=1,
// QUALITY_CLIENT_ID, QUALITY_CLIENT_SECRET and QUALITY_API_ENDPOINT or
// QUALITY_REGION.
func TestAccOwnership(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	name := "tf-acc-" + acctest.RandString(10)
	cfg := ownerBlock(name) + queryConfig("quality_owner.test.id", `with_type(  "table"  )`,
		`alert = { severities = ["SEVERITY_ERROR"] }`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
					resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
						// PLAN.md open question: does the read return resolver_ql?
						c, err := accClient()
						if err != nil {
							return err
						}
						defer func() { _ = c.Close() }()
						res, err := c.Owners().BatchGetOwnerships(context.Background(), &ownersv1.BatchGetOwnershipsRequest{Ids: []string{id}})
						if err != nil {
							return err
						}
						q := res.GetOwnerships()[id].GetSelection().GetQuery()
						t.Logf("read of the ownership: resolver_ql = %q, rendered_resolver_ql = %q", q.GetResolverQl(), q.GetRenderedResolverQl())
						return nil
					}),
				),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"selection.query.resolver_ql"},
			},
			{
				// An unknown owner_id. PLAN.md open question: which code?
				Config:      queryConfig(`"6b1c9274-8d0a-42b3-e4d5-f06172839405"`, `with_type("table")`, ""),
				ExpectError: regexp.MustCompile(`Cannot create the ownership`),
			},
		},
	})
}

func checkAccDestroyed(s *terraform.State) error {
	c, err := accClient()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "quality_ownership" {
			continue
		}
		res, err := c.Owners().BatchGetOwnerships(context.Background(), &ownersv1.BatchGetOwnershipsRequest{Ids: []string{rs.Primary.ID}})
		if err != nil {
			return err
		}
		if len(res.GetOwnerships()) > 0 {
			return fmt.Errorf("the ownership %q still exists", rs.Primary.ID)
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
