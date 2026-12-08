package entity_test

import (
	"regexp"
	"testing"

	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

const (
	resolveMethod     = "/synq.entities.resolve.v1.IdentifierResolveService/BatchResolveIdentifiers"
	coordinatesMethod = "/synq.entities.coordinates.v1.DatabaseCoordinatesService/BatchIdsByCoordinates"

	databaseCoordinatesMethod = "/synq.entities.coordinates.v1.DatabaseCoordinatesService/BatchDatabaseCoordinates"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func snowflakeTable(table string) *entitiesv1.Identifier {
	return &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SnowflakeTable{SnowflakeTable: &entitiesv1.SnowflakeTableIdentifier{
		Account: "acme", Database: "analytics", Schema: "finance", Table: table,
	}}}
}

// candidate is a table that BatchIdsByCoordinates finds. The fake stores the
// entity id, so that the resolve call finds it.
func candidate(fake *fakeapi.Server, entityID, connectionID string, platform platformsv1.DataPlatformType) *coordinatesv1.DatabaseCoordinates {
	fake.PutEntity(entityID)
	id := snowflakeTable("orders")
	id.EntityId = entityID
	return &coordinatesv1.DatabaseCoordinates{
		Identifiers:      []*entitiesv1.Identifier{id},
		ConnectionId:     proto.String(connectionID),
		DataPlatformType: platform,
		InstanceName:     "acme",
		DatabaseName:     "analytics",
		SchemaName:       "finance",
		ObjectName:       "orders",
	}
}

func TestEntityDataSourceBySQLName(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutSQLTable("analytics.finance.orders",
		candidate(fake, "entity-orders", "snowflake-prod", platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_SNOWFLAKE))
	fake.PutEntityInfo("entity-orders", "ORDERS", entitiesv1.EntityType_ENTITY_TYPE_SNOWFLAKE_TABLE)

	const name = "data.quality_entity.orders"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "entity-orders"),
				resource.TestCheckResourceAttr(name, "identity_entity_ids.#", "1"),
				resource.TestCheckResourceAttr(name, "identity_entity_ids.0", "entity-orders"),
				resource.TestCheckResourceAttr(name, "sql_fqn", "analytics.finance.orders"),
				resource.TestCheckResourceAttr(name, "name", "ORDERS"),
				resource.TestCheckResourceAttr(name, "type", "ENTITY_TYPE_SNOWFLAKE_TABLE"),
				resource.TestCheckResourceAttr(name, "connection_id", "snowflake-prod"),
				resource.TestCheckResourceAttr(name, "resolver_ql", `static_paths("entity-orders")`),
			),
		}},
	})
	// The SQL name gives the connection_id, so the data source does not read the coordinates.
	if n := len(fake.Requests(databaseCoordinatesMethod)); n != 0 {
		t.Errorf("BatchDatabaseCoordinates calls = %d, want 0", n)
	}

	coords := fake.Requests(coordinatesMethod)[0].(*coordinatesv1.BatchIdsByCoordinatesRequest)
	if len(coords.GetSqlFqn()) != 1 || coords.GetSqlFqn()[0] != "analytics.finance.orders" {
		t.Errorf("coordinates request = %v", coords)
	}
	// The entity id goes to the resolve call in the synq_path arm.
	req := fake.Requests(resolveMethod)[0].(*resolvev1.BatchResolveIdentifiersRequest)
	want := &resolvev1.BatchResolveIdentifiersRequest{
		Ids: []*entitiesv1.Identifier{{Id: &entitiesv1.Identifier_SynqPath{
			SynqPath: &entitiesv1.SynqPathIdentifier{Path: "entity-orders"},
		}}},
		CheckExistence: true,
	}
	if !proto.Equal(req, want) {
		t.Errorf("resolve request = %v, want %v", req, want)
	}
}

func TestEntityDataSourceBySQLNameAmbiguous(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutSQLTable("analytics.finance.orders",
		candidate(fake, "entity-prod", "snowflake-prod", platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_SNOWFLAKE),
		candidate(fake, "entity-dev", "snowflake-dev", platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_SNOWFLAKE),
		candidate(fake, "entity-pg", "postgres", platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_POSTGRES),
	)

	const name = "data.quality_entity.orders"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}
`,
				ExpectError: regexp.MustCompile(`(?s)More than one table has the SQL name.*snowflake-prod.*snowflake-dev.*DATA_PLATFORM_TYPE_POSTGRES`),
			},
			{
				Config: `
data "quality_entity" "orders" {
  sql_fqn            = "analytics.finance.orders"
  data_platform_type = "DATA_PLATFORM_TYPE_SNOWFLAKE"
}
`,
				ExpectError: regexp.MustCompile(`More than one table has the SQL name`),
			},
			{
				Config: `
data "quality_entity" "orders" {
  sql_fqn       = "analytics.finance.orders"
  connection_id = "missing"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Asset not found.*These tables have the name`),
			},
			{
				Config: `
data "quality_entity" "orders" {
  sql_fqn       = "analytics.finance.orders"
  connection_id = "snowflake-dev"
}
`,
				Check: resource.TestCheckResourceAttr(name, "id", "entity-dev"),
			},
			{
				Config: `
data "quality_entity" "orders" {
  sql_fqn            = "analytics.finance.orders"
  data_platform_type = "DATA_PLATFORM_TYPE_POSTGRES"
}
`,
				Check: resource.TestCheckResourceAttr(name, "id", "entity-pg"),
			},
		},
	})
}

func TestEntityDataSourceByTable(t *testing.T) {
	fake, c := fakeapi.Start(t)
	table := snowflakeTable("orders")
	fake.PutEntity("snowflake-table-orders", table)
	fake.PutEntityInfo("snowflake-table-orders", "ORDERS", entitiesv1.EntityType_ENTITY_TYPE_SNOWFLAKE_TABLE)
	fake.PutSQLTable("analytics.finance.orders",
		candidate(fake, "snowflake-table-orders", "snowflake-prod", platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_SNOWFLAKE))

	const name = "data.quality_entity.orders"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "orders" {
  snowflake_table = {
    account  = "acme"
    database = "analytics"
    schema   = "finance"
    table    = "orders"
  }
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "snowflake-table-orders"),
				resource.TestCheckResourceAttr(name, "identity_entity_ids.0", "snowflake-table-orders"),
				resource.TestCheckResourceAttr(name, "snowflake_table.table", "orders"),
				resource.TestCheckNoResourceAttr(name, "sql_fqn"),
				resource.TestCheckResourceAttr(name, "name", "ORDERS"),
				resource.TestCheckResourceAttr(name, "type", "ENTITY_TYPE_SNOWFLAKE_TABLE"),
				resource.TestCheckResourceAttr(name, "connection_id", "snowflake-prod"),
				resource.TestCheckResourceAttr(name, "resolver_ql", `static_paths("snowflake-table-orders")`),
			),
		}},
	})

	req := fake.Requests(resolveMethod)[0].(*resolvev1.BatchResolveIdentifiersRequest)
	if len(req.GetIds()) != 1 || !proto.Equal(req.GetIds()[0], table) || !req.GetCheckExistence() {
		t.Errorf("request = %v, want the table with check_existence", req)
	}
	if n := len(fake.Requests(coordinatesMethod)); n != 0 {
		t.Errorf("the data source sent %d BatchIdsByCoordinates, want none", n)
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
  sql_fqn = "analytics.finance.missing"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Asset not found.*SQL name\s+"analytics.finance.missing"`),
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
  sql_fqn = "analytics.finance.orders"
  dbt_core_node = {
    integration_id = "shop"
    node_id        = "model.shop.orders"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Too many identifiers of the asset.*sql_fqn and dbt_core_node`),
			},
			{
				Config: `
data "quality_entity" "narrowing" {
  connection_id = "snowflake-prod"
  dbt_core_node = {
    integration_id = "shop"
    node_id        = "model.shop.orders"
  }
}
`,
				ExpectError: regexp.MustCompile(`Attribute needs sql_fqn`),
			},
		},
	})
}

func TestEntityDataSourceNoEntityID(t *testing.T) {
	fake, c := fakeapi.Start(t)
	// A response with no entity id fails. The data source never gives a path.
	fake.PutEntity("custom-orders", &entitiesv1.Identifier{Id: &entitiesv1.Identifier_Custom{
		Custom: &entitiesv1.CustomIdentifier{Id: "orders"},
	}})
	fake.SetNoEntityIDs(true)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "orders" {
  custom = {
    id = "orders"
  }
}
`,
			ExpectError: regexp.MustCompile(`No entity id`),
		}},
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
			ExpectError: regexp.MustCompile(`(?s)Cannot find the asset redshift_table.*must be the\s+host of the endpoint.*redshift_table\.cluster`),
		}},
	})
}

// TestAccEntityDataSource reads a real table by its SQL name. It needs
// TF_ACC=1, the credentials of a test workspace and QUALITY_TEST_SQL_FQN.
func TestAccEntityDataSource(t *testing.T) {
	fqn := acctest.PreCheckAcc(t, "QUALITY_TEST_SQL_FQN")[0]
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{{
			Config: `
data "quality_entity" "test" {
  sql_fqn = "` + fqn + `"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "id"),
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "identity_entity_ids.0"),
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "name"),
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "type"),
				resource.TestCheckResourceAttrSet("data.quality_entity.test", "connection_id"),
				acctest.CheckSelectsAssets("data.quality_entity.test", "resolver_ql"),
			),
		}},
	})
}
