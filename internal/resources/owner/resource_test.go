package owner_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	"github.com/hashicorp/terraform-plugin-framework/path"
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
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
	"github.com/getsynq/terraform-provider-quality/internal/resources/owner"
)

func TestMain(m *testing.M) { qacctest.Main(m) }

const (
	addr      = "quality_owner.test"
	upsertRPC = ownersv1grpc.OwnersService_UpsertOwner_FullMethodName
	deleteRPC = ownersv1grpc.OwnersService_DeleteOwner_FullMethodName
)

func config(title, channel string) string {
	return fmt.Sprintf(`
resource "quality_owner" "test" {
  title = %q
  contacts = [
    { slack = { channel = %q } },
    { users = { user_emails = ["alice@example.com"] } },
  ]
}
`, title, channel)
}

func importBlock(id string) string {
	return fmt.Sprintf(`
import {
  to = quality_owner.test
  id = %q
}
`, id)
}

// writes returns the UpsertOwner requests that wrote, without the plan checks.
func writes(fake *fakeapi.Server) []*ownersv1.UpsertOwnerRequest {
	var out []*ownersv1.UpsertOwnerRequest
	for _, r := range fake.Requests(upsertRPC) {
		if rq := r.(*ownersv1.UpsertOwnerRequest); !rq.ValidateOnly {
			out = append(out, rq)
		}
	}
	return out
}

func checkStored(fake *fakeapi.Server, legacy bool, title string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
		o, ok := fake.Owner(id)
		if !ok {
			return fmt.Errorf("the fake has no owner %q", id)
		}
		if o.Title != title {
			return fmt.Errorf("stored title = %q, want %q", o.Title, title)
		}
		if want := !legacy; (o.GetConfigNamespace() == common.Namespace) != want {
			return fmt.Errorf("stored config namespace = %q, legacy = %v", o.GetConfigNamespace(), legacy)
		}
		return nil
	})
}

func TestOwnerCRUD(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			owner.SetValidateOnly(t, !legacy)
			var id, etag string
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				CheckDestroy: func(*terraform.State) error {
					if _, ok := fake.Owner(id); ok {
						return fmt.Errorf("the owner %q still exists", id)
					}
					return nil
				},
				Steps: []resource.TestStep{
					{
						Config: config("Finance analytics", "#finance-data"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "title", "Finance analytics"),
							resource.TestCheckResourceAttr(addr, "contacts.#", "2"),
							resource.TestCheckResourceAttr(addr, "contacts.0.slack.channel", "#finance-data"),
							resource.TestCheckResourceAttr(addr, "contacts.1.users.user_emails.0", "alice@example.com"),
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
							checkStored(fake, legacy, "Finance analytics"),
							func(*terraform.State) error {
								w := writes(fake)
								if len(w) != 1 {
									return fmt.Errorf("writes = %d, want 1", len(w))
								}
								if w[0].Etag != nil || w[0].GetConfigNamespace() != common.Namespace || w[0].Id != id {
									return fmt.Errorf("create request = %v", w[0])
								}
								return nil
							},
						),
					},
					{
						Config: config("Finance", "#finance-alerts"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "title", "Finance"),
							resource.TestCheckResourceAttr(addr, "contacts.0.slack.channel", "#finance-alerts"),
							checkStored(fake, legacy, "Finance"),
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
						// A server without namespaces returns none, so the
						// import shows the adoption.
						ImportStateVerifyIgnore: ignoreIf(legacy, "config_namespace"),
					},
				},
			})
			dels := fake.Requests(deleteRPC)
			if len(dels) != 1 {
				t.Fatalf("DeleteOwner calls = %d, want 1", len(dels))
			}
			d := dels[0].(*ownersv1.DeleteOwnerRequest)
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

func TestOwnerImportAdopts(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.SetLegacy(legacy)
			// An old server ignores validate_only and writes the object.
			owner.SetValidateOnly(t, !legacy)
			const id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11"
			fake.PutOwner(&ownersv1.Owner{
				Id:    id,
				Title: "Finance",
				Contacts: []*ownersv1.Contact{
					{ContactMethod: &ownersv1.Contact_Slack{Slack: &ownersv1.SlackChannelContact{Channel: "#finance-data"}}},
					{ContactMethod: &ownersv1.Contact_Users{Users: &ownersv1.UserContact{UserEmails: []string{"alice@example.com"}}}},
				},
			})
			cfg := config("Finance", "#finance-data")
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				Steps: []resource.TestStep{
					{
						// The import writes nothing. The plan shows only the
						// adoption of the config namespace.
						Config:             importBlock(id) + cfg,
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
						Config: importBlock(id) + cfg,
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(addr, "id", id),
							resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
							checkStored(fake, legacy, "Finance"),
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

func TestOwnerRefusesOtherNamespace(t *testing.T) {
	fake, c := fakeapi.Start(t)
	const foreign = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b12"
	fake.PutOwner(&ownersv1.Owner{Id: foreign, Title: "Finance", ConfigNamespace: proto.String("synqcli")})
	var id string
	setNamespace := func(ns string) func() {
		return func() {
			o, _ := fake.Owner(id)
			o.ConfigNamespace = proto.String(ns)
			fake.PutOwner(o)
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// The import passes. The plan refuses the update and tells how
				// to take the owner over.
				Config:      importBlock(foreign) + config("Finance", "#finance-data"),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the owner: another tool manages it.*expected_config_namespace = "synqcli"`),
			},
			{
				Config: config("Finance", "#finance-data"),
				Check: resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
					id = v
					return nil
				}),
			},
			{
				PreConfig:   setNamespace("synqcli"),
				Config:      config("Finance analytics", "#finance-data"),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the owner: another tool manages it.*tofu\s+state\s+rm`),
			},
			{
				Config: config("Finance", "#finance-data"),
				// OpenTofu plans the configuration before a destroy, so the guard of
				// the update can stop it first. Both errors say what to do.
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Cannot (update|delete) the owner: another tool manages it`),
			},
			{
				PreConfig: setNamespace(common.Namespace),
				Config:    config("Finance", "#finance-data"),
			},
		},
	})
	if o, ok := fake.Owner(foreign); !ok || o.Title != "Finance" || o.GetConfigNamespace() != "synqcli" {
		t.Errorf("the owner of the other namespace changed: %v", o)
	}
}

// takeOverConfig is config with expected_config_namespace.
func takeOverConfig(title, expected string) string {
	return fmt.Sprintf(`
resource "quality_owner" "test" {
  title                     = %q
  expected_config_namespace = %q
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = ["alice@example.com"] } },
  ]
}
`, title, expected)
}

func TestOwnerTakeOver(t *testing.T) {
	fake, c := fakeapi.Start(t)
	const id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b15"
	fake.PutOwner(&ownersv1.Owner{Id: id, Title: "Finance", ConfigNamespace: proto.String("synqcli")})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// Another namespace than the stored one fails at plan time.
				Config:      importBlock(id) + takeOverConfig("Finance", "team-b"),
				ExpectError: regexp.MustCompile(`(?s)Cannot update the owner.*stored\s+namespace is "synqcli"`),
			},
			{
				Config: importBlock(id) + takeOverConfig("Finance analytics", "synqcli"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("config_namespace"), knownvalue.StringExact(common.Namespace)),
					},
					// The configuration keeps expected_config_namespace, and
					// the next plan is empty.
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
					func(*terraform.State) error {
						o, _ := fake.Owner(id)
						if o.GetConfigNamespace() != common.Namespace || o.Title != "Finance analytics" {
							return fmt.Errorf("stored owner = %v, want the take over", o)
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
				// After the take over, an update does not send
				// expected_config_namespace.
				Config: takeOverConfig("Finance", "synqcli"),
				Check: func(*terraform.State) error {
					w := writes(fake)
					if len(w) != 2 || w[1].ExpectedConfigNamespace != nil {
						return fmt.Errorf("writes = %v, want an update without expected_config_namespace", w)
					}
					return nil
				},
			},
			{
				Config: config("Finance", "#finance-data"),
			},
		},
	})
}

func TestOwnerRefusesIntegrationSource(t *testing.T) {
	fake, c := fakeapi.Start(t)
	const id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b13"
	fake.PutOwner(&ownersv1.Owner{Id: id, Title: "Finance", Source: ownersv1.Owner_SOURCE_ATLAN})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock(id) + config("Finance", "#finance-data"),
			ExpectError: regexp.MustCompile(`(?s)comes from an integration.*SOURCE_ATLAN`),
		}},
	})
}

func TestOwnerImportUnknownID(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock("5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b14") + config("Finance", "#finance-data"),
			ExpectError: regexp.MustCompile(`does not exist`),
		}},
	})
}

func TestOwnerPlanCheck(t *testing.T) {
	fake, c := fakeapi.Start(t)
	owner.SetValidateOnly(t, true)
	st, err := status.New(codes.InvalidArgument, "invalid request").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{Field: "contacts.contacts[0].slack.channel", Description: "the channel name is not valid"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNext(upsertRPC, st.Err())
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      config("Finance", "finance data"),
				ExpectError: regexp.MustCompile(`(?s)refused the value of this attribute:\s+the\s+channel\s+name\s+is\s+not\s+valid.*INVALID_ARGUMENT.*contacts.contacts\[0\].slack.channel`),
			},
			{
				// The check passes: the plan sends validate_only, then the
				// apply writes.
				Config: config("Finance", "#finance-data"),
			},
		},
	})
	reqs := fake.Requests(upsertRPC)
	if len(reqs) < 3 {
		t.Fatalf("UpsertOwner calls = %d, want the failed check, the check and the create", len(reqs))
	}
	if !reqs[0].(*ownersv1.UpsertOwnerRequest).ValidateOnly {
		t.Error("the first request is not a plan check")
	}
	w := writes(fake)
	if len(w) != 1 {
		t.Fatalf("writes = %d, want 1", len(w))
	}
	checked := reqs[len(reqs)-2].(*ownersv1.UpsertOwnerRequest)
	if !checked.ValidateOnly || checked.GetConfigNamespace() != common.Namespace || checked.Id == "" {
		t.Errorf("plan check request = %v", checked)
	}
}

func TestOwnerPathMapper(t *testing.T) {
	cases := map[string]path.Path{
		"contacts.contacts[1].slack.channel": path.Root("contacts").AtListIndex(1).AtName("slack").AtName("channel"),
		"title":                              path.Root("title"),
	}
	for field, want := range cases {
		got, ok := owner.PathMapper(field)
		if !ok || !got.Equal(want) {
			t.Errorf("PathMapper(%q) = %v, %v, want %v", field, got, ok, want)
		}
	}
}

func TestOwnerAborted(t *testing.T) {
	fake, c := fakeapi.Start(t)
	// The test checks the apply. The plan check would get the ABORTED first.
	owner.SetValidateOnly(t, false)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: config("Finance", "#finance-data")},
			{
				PreConfig: func() {
					fake.FailNext(upsertRPC, status.Error(codes.Aborted, "conflict: the object changed"))
				},
				Config:      config("Finance analytics", "#finance-data"),
				ExpectError: regexp.MustCompile(`(?s)ABORTED.*-refresh-only`),
			},
		},
	})
	// The provider does not retry a write that sent an etag.
	if n := len(writes(fake)); n != 2 {
		t.Errorf("writes = %d, want the create and one failed update", n)
	}
}

func TestOwnerGone(t *testing.T) {
	fake, c := fakeapi.Start(t)
	cfg := config("Finance", "#finance-data")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				// A person deletes the owner in the app. The plan creates it again.
				PreConfig: func() {
					for _, r := range writes(fake) {
						if _, err := c.Owners().DeleteOwner(context.Background(), &ownersv1.DeleteOwnerRequest{
							Id: r.Id, ConfigNamespace: proto.String(common.Namespace),
						}); err != nil {
							t.Fatal(err)
						}
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
			{
				// The delete of an owner that is already gone succeeds.
				PreConfig: func() {
					for _, r := range writes(fake) {
						_, _ = c.Owners().DeleteOwner(context.Background(), &ownersv1.DeleteOwnerRequest{
							Id: r.Id, ConfigNamespace: proto.String(common.Namespace),
						})
					}
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
}

// TestAccOwner runs against a real workspace. It needs TF_ACC=1,
// QUALITY_CLIENT_ID, QUALITY_CLIENT_SECRET and QUALITY_API_ENDPOINT or
// QUALITY_REGION.
func TestAccOwner(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	title := "tf-acc-" + acctest.RandString(10)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config(title, "#tf-acc"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "title", title),
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
				),
			},
			{
				Config: config(title+"-renamed", "#tf-acc"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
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
		if rs.Type != "quality_owner" {
			continue
		}
		res, err := c.Owners().BatchGetOwners(context.Background(), &ownersv1.BatchGetOwnersRequest{Ids: []string{rs.Primary.ID}})
		if err != nil {
			return err
		}
		if len(res.GetOwners()) > 0 {
			return fmt.Errorf("the owner %q still exists", rs.Primary.ID)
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
