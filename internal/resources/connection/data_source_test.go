package connection_test

import (
	"fmt"
	"regexp"
	"testing"

	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

const listMethod = "/synq.integrations.v1.IntegrationsService/ListIntegrations"

func TestMain(m *testing.M) { acctest.Main(m) }

func TestConnectionDataSource(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutIntegration(&integrationsv1.Integration{
		Id: "integration-prod", Title: "Snowflake prod", Platform: platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_SNOWFLAKE,
	})
	fake.PutIntegration(&integrationsv1.Integration{Id: "integration-dbt", Title: "dbt", Disabled: true})

	const name = "data.quality_connection.prod"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_connection" "prod" {
  title = "Snowflake prod"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "integration-prod"),
					resource.TestCheckResourceAttr(name, "platform", "DATA_PLATFORM_TYPE_SNOWFLAKE"),
					resource.TestCheckResourceAttr(name, "resolver_ql", `with_integration_ids("integration-prod")`),
				),
			},
			{
				// A disabled integration is found too.
				Config: `
data "quality_connection" "prod" {
  title = "dbt"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "integration-dbt"),
					resource.TestCheckResourceAttr(name, "platform", "DATA_PLATFORM_TYPE_UNSPECIFIED"),
				),
			},
		},
	})
	r := fake.Requests(listMethod)[0].(*integrationsv1.ListIntegrationsRequest)
	if r.Disabled != nil {
		t.Errorf("ListIntegrations = %v, want no disabled filter", r)
	}
	const text = `with_integration_ids("integration-prod")`
	if got, err := fakeapi.CanonicalResolverQl(text); err != nil || got != text {
		t.Errorf("canonical form of %s = %q, %v: the text is not canonical", text, got, err)
	}
}

func TestConnectionDataSourceErrors(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutIntegration(&integrationsv1.Integration{Id: "integration-a", Title: "Snowflake"})
	fake.PutIntegration(&integrationsv1.Integration{Id: "integration-b", Title: "Snowflake"})
	fake.PutIntegration(&integrationsv1.Integration{Id: "integration-c", Title: "Postgres"})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      `data "quality_connection" "x" { title = "BigQuery" }`,
				ExpectError: regexp.MustCompile(`(?s)Integration not found.*"BigQuery".*"Snowflake",\s+"Snowflake",\s+"Postgres"`),
			},
			{
				Config:      `data "quality_connection" "x" { title = "Snowflake" }`,
				ExpectError: regexp.MustCompile(`(?s)More than one integration has the title.*2 integrations`),
			},
			{
				Config: `data "quality_connection" "x" { title = "Postgres" }`,
				Check:  resource.TestCheckResourceAttr("data.quality_connection.x", "id", "integration-c"),
			},
		},
	})
}

func TestConnectionDataSourceAPIError(t *testing.T) {
	fake, c := fakeapi.Start(t)
	for range 3 {
		fake.FailNext(listMethod, status.Error(codes.PermissionDenied, "missing scope SCOPE_INTEGRATION_READ"))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      `data "quality_connection" "x" { title = "Postgres" }`,
			ExpectError: regexp.MustCompile(`(?s)Cannot list the integrations.*PERMISSION_DENIED`),
		}},
	})
}

// TestAccConnectionDataSource reads a real integration by its title. It needs
// TF_ACC=1, the credentials of a test workspace and QUALITY_TEST_CONNECTION_TITLE.
func TestAccConnectionDataSource(t *testing.T) {
	title := acctest.PreCheckAcc(t, "QUALITY_TEST_CONNECTION_TITLE")[0]
	const name = "data.quality_connection.test"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "quality_connection" "test" {
  title = %q
}
`, title),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet(name, "id"),
				resource.TestCheckResourceAttrSet(name, "platform"),
				acctest.CheckSelectsAssets(name, "resolver_ql"),
			),
		}},
	})
}
