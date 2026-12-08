package entity_test

import (
	"regexp"
	"testing"

	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

const resolveMethod = "/synq.entities.resolve.v1.IdentifierResolveService/BatchResolveIdentifiers"

func TestMain(m *testing.M) { acctest.Main(m) }

func TestEntityDataSourceByPath(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutEntity("snowflake::acme.analytics.public.orders")

	const name = "data.quality_entity.orders"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "orders" {
  path = "snowflake::acme.analytics.public.orders"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "snowflake::acme.analytics.public.orders"),
				resource.TestCheckResourceAttr(name, "path", "snowflake::acme.analytics.public.orders"),
				resource.TestCheckResourceAttr(name, "resolved_path", "snowflake::acme.analytics.public.orders"),
				resource.TestCheckResourceAttr(name, "identity_paths.#", "1"),
				resource.TestCheckNoResourceAttr(name, "snowflake_table"),
			),
		}},
	})

	reqs := fake.Requests(resolveMethod)
	if len(reqs) == 0 {
		t.Fatal("the data source sent no BatchResolveIdentifiers")
	}
	req := reqs[0].(*resolvev1.BatchResolveIdentifiersRequest)
	want := &resolvev1.BatchResolveIdentifiersRequest{
		Ids: []*entitiesv1.Identifier{{Id: &entitiesv1.Identifier_SynqPath{
			SynqPath: &entitiesv1.SynqPathIdentifier{Path: "snowflake::acme.analytics.public.orders"},
		}}},
		CheckExistence: true,
	}
	if !proto.Equal(req, want) {
		t.Errorf("request = %v, want %v", req, want)
	}
}

func TestEntityDataSourceByTable(t *testing.T) {
	fake, c := fakeapi.Start(t)
	table := &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SnowflakeTable{SnowflakeTable: &entitiesv1.SnowflakeTableIdentifier{
		Account: "acme", Database: "analytics", Schema: "public", Table: "orders",
	}}}
	fake.PutEntity("snowflake-table-orders", table)

	const name = "data.quality_entity.orders"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "orders" {
  snowflake_table = {
    account  = "acme"
    database = "analytics"
    schema   = "public"
    table    = "orders"
  }
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "snowflake-table-orders"),
				resource.TestCheckResourceAttr(name, "resolved_path", "snowflake-table-orders"),
				resource.TestCheckResourceAttr(name, "snowflake_table.table", "orders"),
				resource.TestCheckNoResourceAttr(name, "path"),
			),
		}},
	})

	req := fake.Requests(resolveMethod)[0].(*resolvev1.BatchResolveIdentifiersRequest)
	if len(req.GetIds()) != 1 || !proto.Equal(req.GetIds()[0], table) || !req.GetCheckExistence() {
		t.Errorf("request = %v, want the table with check_existence", req)
	}
}

func TestEntityDataSourceNotFound(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_entity" "missing" {
  path = "snowflake::acme.analytics.public.missing"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Asset not found.*the path\s+"snowflake::acme.analytics.public.missing"`),
			},
			{
				Config: `
data "quality_entity" "missing" {
  bigquery_table = {
    project = "acme"
    dataset = "analytics"
    table   = "missing"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Asset not found.*bigquery_table`),
			},
		},
	})
}

func TestEntityDataSourceIdentifierCount(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config:      `data "quality_entity" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing identifier of the asset`),
			},
			{
				Config: `
data "quality_entity" "two" {
  path = "snowflake::acme.analytics.public.orders"
  dbt_core_node = {
    integration_id = "shop"
    node_id        = "model.shop.orders"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Too many identifiers of the asset.*path and dbt_core_node`),
			},
		},
	})
}

func TestEntityDataSourceAPIError(t *testing.T) {
	fake, c := fakeapi.Start(t)
	st, err := status.New(codes.InvalidArgument, "invalid identifier").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{
			Field:       "ids[0].redshift_table.cluster",
			Description: "must be the host of the endpoint",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		fake.FailNext(resolveMethod, st.Err())
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "orders" {
  redshift_table = {
    cluster  = "my-cluster"
    database = "dev"
    schema   = "public"
    table    = "orders"
  }
}
`,
			ExpectError: regexp.MustCompile(`(?s)Cannot find the asset redshift_table.*must be the\s+host of the endpoint.*ids\[0\]\.redshift_table\.cluster`),
		}},
	})
}

// TestAccEntityDataSource reads a real asset. It needs TF_ACC=1, the
// credentials of a test workspace and QUALITY_TEST_ENTITY_PATH.
func TestAccEntityDataSource(t *testing.T) {
	p := acctest.PreCheckAcc(t, "QUALITY_TEST_ENTITY_PATH")[0]
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "test" {
  path = "` + p + `"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "id"),
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "resolved_path"),
			),
		}},
	})
}
