package integration_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/integrations/v1/integrationsv1grpc"
	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	qacctest "github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
	"github.com/getsynq/terraform-provider-quality/internal/resources/integration"
)

func TestMain(m *testing.M) { qacctest.Main(m) }

const (
	addr       = "quality_integration.test"
	createRPC  = integrationsv1grpc.IntegrationsService_CreateIntegration_FullMethodName
	updateRPC  = integrationsv1grpc.IntegrationsService_UpdateIntegration_FullMethodName
	deleteRPC  = integrationsv1grpc.IntegrationsService_DeleteIntegration_FullMethodName
	disableRPC = integrationsv1grpc.IntegrationsService_DisableIntegration_FullMethodName
	enableRPC  = integrationsv1grpc.IntegrationsService_EnableIntegration_FullMethodName
)

// snowflake is a configuration with a password. extra goes into the
// snowflake object.
func snowflake(password string, version int, extra string) string {
	return fmt.Sprintf(`
resource "quality_integration" "test" {
  title = "warehouse"
  config = {
    snowflake = {
      user                = "QUALITY"
      account             = "xy12345.eu-central-1"
      databases           = ["ANALYTICS"]
      password_wo         = %q
      password_wo_version = %d
      %s
    }
  }
}
`, password, version, extra)
}

func updates(fake *fakeapi.Server) []*integrationsv1.UpdateIntegrationRequest {
	var out []*integrationsv1.UpdateIntegrationRequest
	for _, r := range fake.Requests(updateRPC) {
		out = append(out, r.(*integrationsv1.UpdateIntegrationRequest))
	}
	return out
}

// storedPassword checks the stored secret of the integration in the state.
func storedPassword(fake *fakeapi.Server, want string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(addr, "id", func(id string) error {
		c := fake.IntegrationConfig(id)
		if c == nil {
			return fmt.Errorf("the fake has no integration %q", id)
		}
		if got := c.GetSnowflake().GetPassword(); got != want {
			return fmt.Errorf("stored password = %q, want %q", got, want)
		}
		return nil
	})
}

// noSecretInState fails if a value of the state contains secret.
func noSecretInState(secret string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			for k, v := range rs.Primary.Attributes {
				if regexp.MustCompile(regexp.QuoteMeta(secret)).MatchString(v) {
					return fmt.Errorf("the state attribute %s contains the secret", k)
				}
			}
		}
		return nil
	}
}

func TestIntegrationCRUD(t *testing.T) {
	fake, c := fakeapi.Start(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		CheckDestroy: func(*terraform.State) error {
			if fake.IntegrationConfig(id) != nil {
				return fmt.Errorf("the integration %q still exists", id)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: snowflake("secret-1", 1, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
						id = v
						return nil
					}),
					resource.TestCheckResourceAttr(addr, "title", "warehouse"),
					resource.TestCheckResourceAttr(addr, "disabled", "false"),
					resource.TestCheckResourceAttr(addr, "config.snowflake.user", "QUALITY"),
					resource.TestCheckResourceAttr(addr, "config.snowflake.password_wo_version", "1"),
					resource.TestCheckNoResourceAttr(addr, "config.snowflake.password_wo"),
					resource.TestCheckResourceAttr(addr, "config.snowflake.databases.#", "1"),
					// The configuration does not set the warehouse, and the
					// integration has none.
					resource.TestCheckNoResourceAttr(addr, "config.snowflake.warehouse"),
					storedPassword(fake, "secret-1"),
					noSecretInState("secret-1"),
					func(*terraform.State) error {
						rq := fake.Requests(createRPC)
						if len(rq) != 1 {
							return fmt.Errorf("creates = %d, want 1", len(rq))
						}
						return nil
					},
				),
			},
			{
				// A change with the same version does not send the password,
				// even if its value changed.
				Config: snowflake("secret-other", 1, `warehouse = "COMPUTE_WH"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "config.snowflake.warehouse", "COMPUTE_WH"),
					storedPassword(fake, "secret-1"),
					func(*terraform.State) error {
						u := updates(fake)
						if len(u) != 1 {
							return fmt.Errorf("updates = %d, want 1", len(u))
						}
						if u[0].GetConfig().GetSnowflake().HasPassword() {
							return fmt.Errorf("the update sent the password: %v", u[0])
						}
						if u[0].Etag == nil || u[0].GetIntegrationId() != id {
							return fmt.Errorf("update request = %v, want the etag and the id", u[0])
						}
						return nil
					},
				),
			},
			{
				// A new version sends the password.
				Config: snowflake("secret-2", 2, `warehouse = "COMPUTE_WH"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "config.snowflake.password_wo_version", "2"),
					storedPassword(fake, "secret-2"),
					noSecretInState("secret-2"),
				),
			},
			{
				// An attribute that the configuration no longer sets keeps
				// the stored value. The plan is empty.
				Config: snowflake("secret-2", 2, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(addr, "config.snowflake.warehouse", "COMPUTE_WH"),
			},
		},
	})
}

func TestIntegrationDisabled(t *testing.T) {
	fake, c := fakeapi.Start(t)
	disabled := func(on bool) string {
		return fmt.Sprintf(`
resource "quality_integration" "test" {
  title    = "warehouse"
  disabled = %v
  config = {
    postgres = {
      host        = "db.example.com"
      user        = "quality"
      password_wo = "secret"
    }
  }
}
`, on)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: disabled(true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "disabled", "true"),
					func(*terraform.State) error {
						if n := len(fake.Requests(disableRPC)); n != 1 {
							return fmt.Errorf("disables = %d, want 1", n)
						}
						return nil
					},
				),
			},
			{
				Config: disabled(false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "disabled", "false"),
					func(*terraform.State) error {
						if n := len(fake.Requests(enableRPC)); n != 1 {
							return fmt.Errorf("enables = %d, want 1", n)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestIntegrationTypeChangeReplaces(t *testing.T) {
	fake, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: snowflake("secret", 1, "")},
			{
				Config: `
resource "quality_integration" "test" {
  title = "warehouse"
  config = {
    bigquery = {
      project_id     = "analytics-prod"
      region         = "EU"
      authentication = "BIGQUERY_AUTHENTICATION_WORKSPACE_SERVICE_ACCOUNT"
    }
  }
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "outputs.bigquery.service_account_email", fakeapi.FakeServiceAccountEmail),
					func(*terraform.State) error {
						if n := len(fake.Requests(deleteRPC)); n != 1 {
							return fmt.Errorf("deletes = %d, want 1", n)
						}
						return nil
					},
				),
			},
		},
	})
}

const outputsConfig = `
resource "quality_integration" "test" {
  title = "warehouse"
  config = {
    snowflake = {
      user     = "QUALITY"
      account  = "xy12345.eu-central-1"
      key_pair = {}
    }
  }
}

resource "terraform_data" "user" {
  input = quality_integration.test.outputs.snowflake.public_key
}
`

func TestIntegrationOutputs(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			// The output goes to another resource in the same apply.
			Config: outputsConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "outputs.snowflake.public_key", fakeapi.FakePublicKey),
				resource.TestCheckResourceAttr(addr, "config.snowflake.key_pair.public_key", fakeapi.FakePublicKey),
				resource.TestCheckResourceAttr("terraform_data.user", "output", fakeapi.FakePublicKey),
			),
		}, {
			// An update has no outputs in its response. The state keeps them.
			Config: strings.Replace(outputsConfig, `account  = "xy12345.eu-central-1"`, `account  = "xy12345.eu-central-1"
      warehouse = "COMPUTE_WH"`, 1),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("terraform_data.user", plancheck.ResourceActionNoop)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.TestCheckResourceAttr(addr, "outputs.snowflake.public_key", fakeapi.FakePublicKey),
		}},
	})
}

func importBlock(id string) string {
	return fmt.Sprintf(`
import {
  to = quality_integration.test
  id = %q
}
`, id)
}

func TestIntegrationImport(t *testing.T) {
	fake, c := fakeapi.Start(t)
	const id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b21"
	fake.PutIntegration(integrationsv1.Integration_builder{
		Id:    id,
		Title: "warehouse",
		Etag:  "etag-stored",
		Config: integrationsv1.IntegrationConfig_builder{Snowflake: integrationsv1.SnowflakeCloudConf_builder{
			User:      proto.String("QUALITY"),
			Account:   proto.String("xy12345.eu-central-1"),
			Databases: []string{"ANALYTICS"},
			Password:  proto.String("stored"),
			Warehouse: proto.String("COMPUTE_WH"),
		}.Build()}.Build(),
	}.Build())
	cfg := snowflake("secret-1", 1, "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// The import cannot read the password, so the plan sends it.
				Config:             importBlock(id) + cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("config").AtMapKey("snowflake").AtMapKey("password_wo_version"), knownvalue.Int64Exact(1)),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("config").AtMapKey("snowflake").AtMapKey("warehouse"), knownvalue.StringExact("COMPUTE_WH")),
					},
				},
			},
			{
				Config: importBlock(id) + cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", id),
					storedPassword(fake, "secret-1"),
				),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config.snowflake.password_wo_version"},
			},
		},
	})
}

func TestIntegrationImportUnknownID(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock("5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b22") + snowflake("s", 1, ""),
			ExpectError: regexp.MustCompile(`does not exist`),
		}},
	})
}

// TestIntegrationCreateTransportError checks that the provider does not retry
// a create, and that it names the integration that the create can have made.
func TestIntegrationCreateTransportError(t *testing.T) {
	fake, c := fakeapi.Start(t)
	const id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b23"
	// The fake fails the request without a write. The integration of the
	// failed request is put in place by hand.
	fake.PutIntegration(integrationsv1.Integration_builder{Id: id, Title: "warehouse", Etag: "e",
		Config: integrationsv1.IntegrationConfig_builder{Snowflake: &integrationsv1.SnowflakeCloudConf{}}.Build()}.Build())
	fake.FailNext(createRPC, status.Error(codes.Unavailable, "connection reset"))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      snowflake("s", 1, ""),
			ExpectError: regexp.MustCompile(`(?s)transport error.*` + id + `.*Import it`),
		}},
	})
	if n := len(fake.Requests(createRPC)); n != 1 {
		t.Errorf("creates = %d, want 1", n)
	}
}

func TestIntegrationDeleteGone(t *testing.T) {
	fake, c := fakeapi.Start(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: snowflake("s", 1, ""),
				Check: resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
					id = v
					return nil
				}),
			},
			{
				// A person deletes the integration in the app. The plan
				// creates it again, and the destroy of the step succeeds.
				PreConfig: func() {
					_, err := c.Integrations().DeleteIntegration(context.Background(),
						integrationsv1.DeleteIntegrationRequest_builder{IntegrationId: id}.Build())
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:             snowflake("s", 1, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
	if fake.IntegrationConfig(id) != nil {
		t.Errorf("the integration %q exists", id)
	}
}

// TestAccIntegration makes a Postgres integration with a host that does not
// resolve. The API does not connect before a write, so the integration is
// made, and its health shows the failed connection.
func TestAccIntegration(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	title := "tf-acc-" + acctest.RandString(10)
	cfg := func(password string, version int, disabled bool) string {
		return fmt.Sprintf(`
resource "quality_integration" "test" {
  title    = %q
  disabled = %v
  config = {
    postgres = {
      host                = "tf-acc.example.invalid"
      port                = 5432
      database            = "analytics"
      user                = "quality"
      password_wo         = %q
      password_wo_version = %d
    }
  }
}
`, title, disabled, password, version)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg(acctest.RandString(20), 1, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "title", title),
					resource.TestCheckResourceAttr(addr, "disabled", "true"),
					resource.TestCheckResourceAttr(addr, "platform", "DATA_PLATFORM_TYPE_POSTGRES"),
					resource.TestCheckNoResourceAttr(addr, "config.postgres.password_wo"),
				),
			},
			{
				// A rotation of the password.
				Config: cfg(acctest.RandString(20), 2, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config.postgres.password_wo_version"},
			},
		},
	})
}

// TestAccIntegrationSnowflakeKeyPair checks the server behaviour that the
// resource depends on: the server makes a managed key pair and gives the public
// key on create, an update keeps the outputs, and an attribute that the
// configuration no longer sets keeps its stored value.
func TestAccIntegrationSnowflakeKeyPair(t *testing.T) {
	qacctest.PreCheckAcc(t, "QUALITY_CLIENT_ID", "QUALITY_CLIENT_SECRET")
	title := "tf-acc-" + acctest.RandString(10)
	cfg := func(extra string) string {
		return fmt.Sprintf(`
resource "quality_integration" "test" {
  title    = %q
  disabled = true
  config = {
    snowflake = {
      account  = "tf-acc.eu-central-1"
      user     = "TF_ACC"
      key_pair = {}
      %s
    }
  }
}

resource "terraform_data" "user" {
  input = quality_integration.test.outputs.snowflake.public_key
}
`, title, extra)
	}
	hasKey := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttrWith(addr, "outputs.snowflake.public_key", func(v string) error {
			if !strings.Contains(v, "BEGIN PUBLIC KEY") {
				return fmt.Errorf("outputs.snowflake.public_key is not a public key: %q", v)
			}
			return nil
		}),
		resource.TestCheckResourceAttrPair(addr, "outputs.snowflake.public_key", addr, "config.snowflake.key_pair.public_key"),
		resource.TestCheckResourceAttrPair(addr, "outputs.snowflake.public_key", "terraform_data.user", "output"),
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.AccFactories(),
		CheckDestroy:             checkAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg(`warehouse = "TF_ACC_WH"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: hasKey,
			},
			{
				// The API keeps a value that an update omits.
				Config: cfg(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(addr, "config.snowflake.warehouse", "TF_ACC_WH"),
			},
			{
				// An update has no outputs in its response, and makes no new key pair.
				Config: cfg(`databases = ["TF_ACC"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("terraform_data.user", plancheck.ResourceActionNoop),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: hasKey,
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
		if rs.Type != "quality_integration" {
			continue
		}
		_, err := c.Integrations().GetIntegration(context.Background(),
			integrationsv1.GetIntegrationRequest_builder{IntegrationId: rs.Primary.ID}.Build())
		if status.Code(err) == codes.NotFound {
			continue
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("the integration %s still exists", rs.Primary.ID)
	}
	return nil
}

func TestPathMapper(t *testing.T) {
	for field, want := range map[string]string{
		"config.snowflake.password":                    `config.snowflake.password_wo`,
		"config.snowflake.key_pair.private_key_secret": `config.snowflake.key_pair.private_key_secret_wo`,
		"config.snowflake.user":                        `config.snowflake.user`,
		"title":                                        `title`,
	} {
		p, ok := integration.PathMapper(field)
		if !ok || p.String() != want {
			t.Errorf("PathMapper(%q) = %v, %v, want %s", field, p, ok, want)
		}
	}
}

// TestIntegrationNewKeyPair switches from a password to a key pair that the
// server makes. The plan has the outputs unknown, and the apply gives the new
// public key.
func TestIntegrationNewKeyPair(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: snowflake("secret", 1, ""),
				Check:  resource.TestCheckNoResourceAttr(addr, "outputs.snowflake"),
			},
			{
				Config: strings.Replace(outputsConfig, `account  = "xy12345.eu-central-1"`, `account  = "xy12345.eu-central-1"
      databases = ["ANALYTICS"]`, 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(addr, tfjsonpath.New("outputs")),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(addr, "outputs.snowflake.public_key", fakeapi.FakePublicKey),
			},
		},
	})
}

// TestIntegrationOutputsDisabled creates a disabled integration with a managed
// key pair. The response of DisableIntegration has no outputs, so the state
// must keep the outputs of the create.
func TestIntegrationOutputsDisabled(t *testing.T) {
	t.Skip("reproducer: the state loses the outputs, fixed in the next commit")
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: qacctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: strings.Replace(outputsConfig, `title = "warehouse"`, `title    = "warehouse"
  disabled = true`, 1),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "disabled", "true"),
				resource.TestCheckResourceAttr(addr, "outputs.snowflake.public_key", fakeapi.FakePublicKey),
				resource.TestCheckResourceAttr("terraform_data.user", "output", fakeapi.FakePublicKey),
			),
		}},
	})
}
