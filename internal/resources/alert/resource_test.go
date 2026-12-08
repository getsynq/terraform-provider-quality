package alert_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/alerts/services/v2/servicesv2grpc"
	servicesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/services/v2"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	incidentsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/incidents/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/protobuf/proto"

	qacctest "github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

func TestMain(m *testing.M) { qacctest.Main(m) }

const (
	addr      = "quality_alert.test"
	upsertRPC = servicesv2grpc.AlertsService_Upsert_FullMethodName
	deleteRPC = servicesv2grpc.AlertsService_Delete_FullMethodName

	fqn = "finance.issues"
	// The query of the tests is not in the canonical form of the fake.
	query = `in_folder( static_paths("folder-finance"),  deep=true )`
)

// issueAlert is an issue alert with a structured template. Its blocks have no
// name, so the server names them.
func issueAlert(name string, extra string) string {
	return fmt.Sprintf(`
resource "quality_alert" "test" {
  fqn  = %q
  name = %q
  template = {
    title = "Finance issue"
    structured = {
      summary       = [{ content = "{{ issue.title }}" }]
      issue_details = [{ content = "{{ issue.summary }}" }, { name = "owner", content = "{{ owner }}" }]
    }
  }
  issue_lifecycle = {
    trigger = { resolver_ql = %q }
    targets = [
      { slack = { channel = "#finance-alerts" } },
      { email = { recipient_emails = ["alice@example.com"] } },
    ]
    settings = {
      severities = ["SEVERITY_ERROR", "SEVERITY_FATAL"]
      ongoing    = { schedule = { cron = "0 9 * * MON" } }
    }
  }
  %s
}
`, fqn, name, query, extra)
}

// incidentAlert is an incident alert with the fqn of issueAlert.
func incidentAlert(name string) string {
	return fmt.Sprintf(`
resource "quality_alert" "test" {
  fqn  = %q
  name = %q
  incident_lifecycle = {
    targets  = [{ email = { recipient_emails = ["alice@example.com"] } }]
    settings = { states = ["STATE_OPEN", "STATE_CLOSED"] }
  }
}
`, fqn, name)
}

func importBlock(id string) string {
	return fmt.Sprintf(`
import {
  to = quality_alert.test
  id = %q
}
`, id)
}

func writes(fake *fakeapi.Server) []*servicesv2.UpsertRequest {
	var out []*servicesv2.UpsertRequest
	for _, r := range fake.Requests(upsertRPC) {
		out = append(out, r.(*servicesv2.UpsertRequest))
	}
	return out
}

// storedIncident is an incident alert of the app, the same as incidentAlert.
func storedIncident(name string, namespace *string) *alertsv2.Alert {
	email := &alertsv2.AlertingTarget{}
	email.SetEmail(&alertsv2.EmailTarget{RecipientEmails: []string{"alice@example.com"}})
	a := &alertsv2.Alert{Name: name, Fqn: proto.String(fqn), ConfigNamespace: namespace}
	a.SetIncidentLifecycle(&alertsv2.IncidentLifecycleAlert{
		Targets: []*alertsv2.AlertingTarget{email},
		Settings: &alertsv2.IncidentLifecycleAlertSettings{
			States: []incidentsv1.Incident_State{incidentsv1.Incident_STATE_OPEN, incidentsv1.Incident_STATE_CLOSED},
		},
	})
	return a
}

func TestAlertCRUD(t *testing.T) {
	fake, c := fakeapi.Start(t)
	var etag string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		CheckDestroy: func(*terraform.State) error {
			if _, ok := fake.Alert(fqn); ok {
				return fmt.Errorf("the alert %q still exists", fqn)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: issueAlert("Finance issues", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", fqn),
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
					resource.TestCheckResourceAttr(addr, "is_disabled", "false"),
					// The state keeps the configured text and no block name.
					resource.TestCheckResourceAttr(addr, "issue_lifecycle.trigger.resolver_ql", query),
					resource.TestCheckNoResourceAttr(addr, "template.structured.summary.0.name"),
					resource.TestCheckResourceAttr(addr, "template.structured.issue_details.1.name", "owner"),
					resource.TestCheckResourceAttrWith(addr, "etag", func(v string) error {
						etag = v
						return nil
					}),
					func(*terraform.State) error {
						w := writes(fake)
						if len(w) != 1 || w[0].Etag != nil || w[0].GetConfigNamespace() != common.Namespace || w[0].IsDisabled != nil {
							return fmt.Errorf("create requests = %v", w)
						}
						a, _ := fake.Alert(fqn)
						if a.GetTemplate().GetStructured().GetSummary()[0].GetName() == "" {
							return fmt.Errorf("the fake did not name the block: %v", a.GetTemplate())
						}
						return nil
					},
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
				// The import reads the canonical form and the names that the
				// server gave.
				ImportStateVerifyIgnore: []string{
					"issue_lifecycle.trigger.resolver_ql",
					"template.structured.summary.0.name",
					"template.structured.issue_details.0.name",
				},
			},
			{
				// A person pauses the alert in the app. The plan shows no
				// change, and the update keeps it paused.
				PreConfig: func() {
					a, _ := fake.Alert(fqn)
					a.IsDisabled = true
					a.Etag = ""
					fake.PutAlert(a)
				},
				Config: issueAlert("Finance issues", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(addr, "is_disabled", "true"),
			},
			{
				Config: issueAlert("Finance issues renamed", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "name", "Finance issues renamed"),
					resource.TestCheckResourceAttr(addr, "is_disabled", "true"),
					func(*terraform.State) error {
						w := writes(fake)
						last := w[len(w)-1]
						if last.GetEtag() == "" || last.GetEtag() == etag || last.GetConfigNamespace() != common.Namespace {
							return fmt.Errorf("update request = %v, want the etag of the last read", last)
						}
						return nil
					},
				),
			},
			{
				// The configuration owns the paused state.
				Config: issueAlert("Finance issues renamed", "is_disabled = false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(addr, "is_disabled", "false"),
			},
		},
	})
	dels := fake.Requests(deleteRPC)
	if len(dels) != 1 {
		t.Fatalf("Delete calls = %d, want 1", len(dels))
	}
	if d := dels[0].(*servicesv2.DeleteRequest); d.Etag == nil || d.GetIdentifier().GetFqn() != fqn {
		t.Errorf("delete request = %v, want the fqn and the etag", d)
	}
}

// A create of an fqn that exists fails. Otherwise the upsert writes over an
// alert of the app.
func TestAlertCreateRefusesExistingFqn(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutAlert(storedIncident("Incidents", nil))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      incidentAlert("Incidents"),
			ExpectError: regexp.MustCompile(`(?s)the fqn exists.*import it`),
		}},
	})
	if w := writes(fake); len(w) != 0 {
		t.Errorf("writes = %d, want none", len(w))
	}
}

func TestAlertImportAdopts(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutAlert(storedIncident("Incidents", nil))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// The import writes nothing. The plan shows only the
				// adoption of the config namespace.
				Config:             importBlock(fqn) + incidentAlert("Incidents"),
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
				Config: importBlock(fqn) + incidentAlert("Incidents"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
					func(*terraform.State) error {
						if a, _ := fake.Alert(fqn); a.GetConfigNamespace() != common.Namespace {
							return fmt.Errorf("stored config namespace = %q, want it adopted", a.GetConfigNamespace())
						}
						return nil
					},
				),
			},
		},
	})
}

// The provider refuses an alert of another tool. A deploy that declares no
// namespace stores "", which is not free.
func TestAlertRefusesOtherTool(t *testing.T) {
	for _, ns := range []string{"synqcli", ""} {
		t.Run(fmt.Sprintf("namespace=%q", ns), func(t *testing.T) {
			fake, c := fakeapi.Start(t)
			fake.PutAlert(storedIncident("Incidents", proto.String(ns)))
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: qacctest.Factories(c),
				Steps: []resource.TestStep{{
					Config:      importBlock(fqn) + incidentAlert("Incidents"),
					ExpectError: regexp.MustCompile(`Cannot import the alert: another tool manages it`),
				}},
			})
			if w := writes(fake); len(w) != 0 {
				t.Errorf("writes = %d, want none", len(w))
			}
		})
	}
}

// Another tool takes the alert after the provider made it. The update and
// the delete fail and write nothing.
func TestAlertTakenByOtherTool(t *testing.T) {
	fake, c := fakeapi.Start(t)
	take := func() {
		a, _ := fake.Alert(fqn)
		a.ConfigNamespace = proto.String("synqcli")
		a.Etag = ""
		fake.PutAlert(a)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: incidentAlert("Incidents")},
			{
				PreConfig:   take,
				Config:      incidentAlert("Incidents renamed"),
				ExpectError: regexp.MustCompile(`Cannot update the alert: another tool manages it`),
			},
			{
				Config:      incidentAlert("Incidents renamed"),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Cannot delete the alert: another tool manages it`),
			},
			{
				// Give the alert back, so that the test can destroy it.
				PreConfig: func() {
					a, _ := fake.Alert(fqn)
					a.ConfigNamespace = proto.String(common.Namespace)
					a.Etag = ""
					fake.PutAlert(a)
				},
				Config: incidentAlert("Incidents renamed"),
			},
		},
	})
	if n := len(fake.Requests(deleteRPC)); n != 1 {
		t.Errorf("Delete calls = %d, want only the last one", n)
	}
}

func TestAlertKindChangeReplaces(t *testing.T) {
	fake, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: issueAlert("Finance", "")},
			{
				Config: incidentAlert("Finance"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
	if n := len(fake.Requests(deleteRPC)); n != 2 {
		t.Errorf("Delete calls = %d, want 2: the replace and the destroy", n)
	}
}

// An alert that someone deleted is created again. A delete of an alert that
// is gone succeeds.
func TestAlertDeletedOutside(t *testing.T) {
	fake, c := fakeapi.Start(t)
	remove := func() {
		id := &servicesv2.AlertIdentifier{}
		id.SetFqn(fqn)
		if _, err := c.Alerts().Delete(context.Background(), &servicesv2.DeleteRequest{Identifier: id}); err != nil {
			t.Fatal(err)
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: incidentAlert("Incidents")},
			{
				PreConfig: remove,
				Config:    incidentAlert("Incidents"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
			{
				PreConfig: remove,
				Config:    incidentAlert("Incidents"),
				Destroy:   true,
			},
		},
	})
	if _, ok := fake.Alert(fqn); ok {
		t.Error("the alert exists after the destroy")
	}
}

func TestAccAlert(t *testing.T) {
	env := qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET", "QUALITY_TEST_USER_EMAIL")
	id := "tf-acc-" + acctest.RandString(10)
	cfg := func(name string) string {
		return fmt.Sprintf(`
resource "quality_alert" "test" {
  fqn  = %[1]q
  name = %[2]q
  template = {
    title = "Acceptance test"
    structured = {
      summary = [{ content = "{{ issue.title }}" }]
    }
  }
  schema_change = {
    trigger = { resolver_ql = "with_type(  \"table\"  )" }
    targets = [{ email = { recipient_emails = [%[3]q] } }]
    settings = {}
  }
}
`, id, name, env[2])
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg(id),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", id),
					resource.TestCheckResourceAttr(addr, "config_namespace", common.Namespace),
				),
			},
			{
				Config: cfg(id + "-renamed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"schema_change.trigger.resolver_ql",
					"template.structured.summary.0.name",
				},
			},
		},
	})
}

func checkAccDestroyed(s *terraform.State) error {
	c, err := client.New(context.Background(), client.Config{
		ClientID:     os.Getenv("QUALITY_CLIENT_ID"),
		ClientSecret: os.Getenv("QUALITY_CLIENT_SECRET"),
		Endpoint:     os.Getenv("QUALITY_API_ENDPOINT"),
		Region:       os.Getenv("QUALITY_REGION"),
	})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "quality_alert" {
			continue
		}
		id := &servicesv2.AlertIdentifier{}
		id.SetFqn(rs.Primary.ID)
		res, err := c.Alerts().BatchGet(context.Background(), &servicesv2.BatchGetRequest{Identifiers: []*servicesv2.AlertIdentifier{id}})
		if err != nil {
			return err
		}
		if len(res.GetAlerts()) > 0 {
			return fmt.Errorf("the alert %q still exists", rs.Primary.ID)
		}
	}
	return nil
}
