package entity_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	foldersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/folders/v1"
	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

const (
	browseMethod      = "/synq.entities.folders.v1.FoldersService/Browse"
	getFolderOfMethod = "/synq.entities.folders.v1.FoldersService/GetFolderOf"
)

const snowflake = platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_SNOWFLAKE

func TestEntityDataSourceNoDetails(t *testing.T) {
	fake, c := fakeapi.Start(t)
	// An asset with no name in the API and no coordinates.
	fake.PutEntity("custom-orders", &entitiesv1.Identifier{Id: &entitiesv1.Identifier_Custom{
		Custom: &entitiesv1.CustomIdentifier{Id: "orders"},
	}})
	const name = "data.quality_entity.orders"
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
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "custom-orders"),
				resource.TestCheckNoResourceAttr(name, "name"),
				resource.TestCheckNoResourceAttr(name, "type"),
				resource.TestCheckNoResourceAttr(name, "connection_id"),
				resource.TestCheckResourceAttr(name, "resolver_ql", `static_paths("custom-orders")`),
			),
		}},
	})
}

func TestEntitiesDataSource(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutSQLTable("analytics.finance.orders", candidate(fake, "entity-orders", "snowflake-prod", snowflake))
	fake.PutSQLTable("analytics.finance.payments", candidate(fake, "entity-payments", "snowflake-prod", snowflake))
	// A name with a quote shows that the text escapes it.
	fake.PutSQLTable(`analytics.finance."odd"`, candidate(fake, `entity-"odd"`, "snowflake-prod", snowflake))

	const name = "data.quality_entities.finance"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_entities" "finance" {
  sql_fqns = ["analytics.finance.payments", "analytics.finance.orders"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "ids.#", "2"),
					resource.TestCheckTypeSetElemAttr(name, "ids.*", "entity-orders"),
					resource.TestCheckTypeSetElemAttr(name, "ids.*", "entity-payments"),
					resource.TestCheckResourceAttr(name, "resolver_ql",
						`static_paths(paths=["entity-orders", "entity-payments"])`),
				),
			},
			{
				Config: `
data "quality_entities" "finance" {
  sql_fqns = ["analytics.finance.orders"]
}
`,
				Check: resource.TestCheckResourceAttr(name, "resolver_ql", `static_paths("entity-orders")`),
			},
			{
				Config: `
data "quality_entities" "finance" {
  sql_fqns = ["analytics.finance.\"odd\""]
}
`,
				Check: resource.TestCheckResourceAttr(name, "resolver_ql", `static_paths("entity-\"odd\"")`),
			},
			{
				Config: `
data "quality_entities" "finance" {
  sql_fqns = []
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "ids.#", "0"),
					resource.TestCheckResourceAttr(name, "resolver_ql", `static_paths(paths=[])`),
				),
			},
		},
	})

	// Each read sends one BatchIdsByCoordinates with all the names, and one resolve call.
	for _, r := range fake.Requests(coordinatesMethod) {
		if n := len(r.(*coordinatesv1.BatchIdsByCoordinatesRequest).GetSqlFqn()); n == 0 {
			t.Errorf("BatchIdsByCoordinates with no names")
		}
	}
	first := fake.Requests(coordinatesMethod)[0].(*coordinatesv1.BatchIdsByCoordinatesRequest)
	if len(first.GetSqlFqn()) != 2 {
		t.Errorf("first BatchIdsByCoordinates = %v, want both names in one call", first)
	}
	res := fake.Requests(resolveMethod)[0].(*resolvev1.BatchResolveIdentifiersRequest)
	if len(res.GetIds()) != 2 || !res.GetCheckExistence() {
		t.Errorf("first resolve = %v, want both assets in one call", res)
	}
	for _, s := range []string{`static_paths(paths=["entity-orders", "entity-payments"])`, `static_paths("entity-\"odd\"")`} {
		if got, err := fakeapi.CanonicalResolverQl(s); err != nil || got != s {
			t.Errorf("canonical form of %s = %q, %v: the text is not canonical", s, got, err)
		}
	}
}

func TestEntitiesDataSourceProblems(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutSQLTable("analytics.finance.orders",
		candidate(fake, "entity-prod", "snowflake-prod", snowflake),
		candidate(fake, "entity-dev", "snowflake-dev", snowflake),
	)
	fake.PutSQLTable("analytics.finance.payments", candidate(fake, "entity-payments", "snowflake-prod", snowflake))

	const name = "data.quality_entities.finance"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				// The read lists each problem: one name has two tables, one has none.
				Config: `
data "quality_entities" "finance" {
  sql_fqns = ["analytics.finance.orders", "analytics.finance.missing", "analytics.finance.payments"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)(More than one table has the SQL name.*analytics.finance.orders.*Asset not found.*analytics.finance.missing|Asset not found.*analytics.finance.missing.*More than one table has the SQL name.*analytics.finance.orders)`),
			},
			{
				Config: `
data "quality_entities" "finance" {
  sql_fqns      = ["analytics.finance.orders", "analytics.finance.payments"]
  connection_id = "snowflake-prod"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(name, "ids.*", "entity-prod"),
					resource.TestCheckTypeSetElemAttr(name, "ids.*", "entity-payments"),
				),
			},
			{
				Config: `
data "quality_entities" "finance" {
  sql_fqns      = ["analytics.finance.orders", "analytics.finance.payments"]
  connection_id = "snowflake-dev"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Asset not found.*analytics.finance.payments.*These tables have the name`),
			},
		},
	})
}

// folderTree stores the folders snowflake-prod / ANALYTICS / FINANCE and
// snowflake-prod / ANALYTICS / MARKETING, and a table in FINANCE.
func folderTree(fake *fakeapi.Server) {
	folder := func(id, name string, typ entitiesv1.EntityType, fullName ...string) *foldersv1.Folder {
		return &foldersv1.Folder{
			FolderEntityId: id, Name: name, FullName: fullName, Type: typ, Platform: snowflake,
			Role: foldersv1.FolderRole_FOLDER_ROLE_PRIMARY,
		}
	}
	fake.PutFolder("", folder("folder-root", "snowflake-prod", entitiesv1.EntityType_ENTITY_TYPE_UNSPECIFIED, "snowflake-prod"))
	fake.PutFolder("", folder("folder-other", "postgres", entitiesv1.EntityType_ENTITY_TYPE_UNSPECIFIED, "postgres"))
	fake.PutFolder("folder-root", folder("folder-db", "ANALYTICS", entitiesv1.EntityType_ENTITY_TYPE_FABRIC_KQL_DATABASE,
		"snowflake-prod", "ANALYTICS"))
	fake.PutFolder("folder-db", folder("folder-finance", "FINANCE", entitiesv1.EntityType_ENTITY_TYPE_UNSPECIFIED,
		"snowflake-prod", "ANALYTICS", "FINANCE"))
	fake.PutFolder("folder-db", folder("folder-marketing", "MARKETING", entitiesv1.EntityType_ENTITY_TYPE_UNSPECIFIED,
		"snowflake-prod", "ANALYTICS", "MARKETING"))
	fake.PutSQLTable("analytics.finance.orders", candidate(fake, "entity-orders", "snowflake-prod", snowflake))
	fake.PutBreadcrumb("entity-orders", "folder-root", "folder-db", "folder-finance")
}

func TestFolderDataSourceByFullName(t *testing.T) {
	fake, c := fakeapi.Start(t)
	folderTree(fake)

	const name = "data.quality_folder.finance"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "folder-finance"),
					resource.TestCheckResourceAttr(name, "type", "ENTITY_TYPE_UNSPECIFIED"),
					resource.TestCheckResourceAttr(name, "full_name.#", "3"),
					resource.TestCheckResourceAttr(name, "resolver_ql", `in_folder(static_paths("folder-finance"), deep=true)`),
				),
			},
			{
				Config: `
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS"]
  deep      = false
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "folder-db"),
					resource.TestCheckResourceAttr(name, "resolver_ql", `in_folder(static_paths("folder-db"))`),
				),
			},
		},
	})

	// Each level is one Browse call, with no collapse.
	reqs := fake.Requests(browseMethod)
	if len(reqs) < 3 {
		t.Fatalf("Browse calls = %d, want at least 3", len(reqs))
	}
	for i, want := range []string{"", "folder-root", "folder-db"} {
		r := reqs[i].(*foldersv1.BrowseRequest)
		if r.GetParentFolderEntityId() != want || r.CollapseSingleChildFolders == nil || r.GetCollapseSingleChildFolders() {
			t.Errorf("Browse %d = %v, want parent %q and collapse_single_child_folders = false", i, r, want)
		}
	}
	for _, s := range []string{`in_folder(static_paths("folder-finance"), deep=true)`, `in_folder(static_paths("folder-db"))`} {
		if got, err := fakeapi.CanonicalResolverQl(s); err != nil || got != s {
			t.Errorf("canonical form of %s = %q, %v: the text is not canonical", s, got, err)
		}
	}
}

func TestFolderDataSourceByFullNameErrors(t *testing.T) {
	fake, c := fakeapi.Start(t)
	folderTree(fake)
	// A second folder with the same name at one level.
	fake.PutFolder("folder-db", &foldersv1.Folder{FolderEntityId: "folder-finance-2", Name: "FINANCE"})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_folder" "x" {
  full_name = ["snowflake-prod", "analytics"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)Folder not found.*"analytics".*"snowflake-prod".*These\s+folders\s+are\s+there:\s+"ANALYTICS"`),
			},
			{
				Config: `
data "quality_folder" "x" {
  full_name = ["bigquery"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)Folder not found.*at\s+the\s+root.*"snowflake-prod",\s+"postgres"`),
			},
			{
				Config: `
data "quality_folder" "x" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)More than one folder has the name.*folder_of`),
			},
			{
				Config:      `data "quality_folder" "x" {}`,
				ExpectError: regexp.MustCompile(`(?s)full_name.*folder_of`),
			},
			{
				Config: `
data "quality_folder" "x" {
  full_name = ["snowflake-prod"]
  folder_of = {
    sql_fqn = "analytics.finance.orders"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)full_name.*folder_of`),
			},
			{
				// The destroy at the end of the test needs a valid configuration.
				Config: `
data "quality_folder" "x" {
  full_name = ["snowflake-prod"]
}
`,
			},
		},
	})
}

func TestFolderDataSourceFolderOf(t *testing.T) {
	fake, c := fakeapi.Start(t)
	folderTree(fake)

	const name = "data.quality_folder.finance"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_folder" "finance" {
  folder_of = {
    sql_fqn = "analytics.finance.orders"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "folder-finance"),
					resource.TestCheckResourceAttr(name, "full_name.#", "3"),
					resource.TestCheckResourceAttr(name, "full_name.2", "FINANCE"),
					resource.TestCheckResourceAttr(name, "type", "ENTITY_TYPE_UNSPECIFIED"),
					resource.TestCheckResourceAttr(name, "resolver_ql", `in_folder(static_paths("folder-finance"), deep=true)`),
				),
			},
			{
				Config: `
data "quality_folder" "finance" {
  folder_of = {
    sql_fqn = "analytics.finance.orders"
    up      = 2
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "folder-db"),
					resource.TestCheckResourceAttr(name, "type", "ENTITY_TYPE_FABRIC_KQL_DATABASE"),
				),
			},
			{
				Config: `
data "quality_folder" "finance" {
  folder_of = {
    sql_fqn = "analytics.finance.orders"
    up      = 4
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Not enough folders.*Set\s+.up.\s+to\s+3\s+or\s+less`),
			},
			{
				Config: `
data "quality_folder" "finance" {
  folder_of = {
    sql_fqn = "analytics.finance.orders"
    up      = 0
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)up.*at least 1`),
			},
			{
				// The destroy at the end of the test needs a valid configuration.
				Config: `
data "quality_folder" "finance" {
  folder_of = {
    sql_fqn = "analytics.finance.orders"
  }
}
`,
			},
		},
	})
	r := fake.Requests(getFolderOfMethod)[0].(*foldersv1.GetFolderOfRequest)
	if len(r.GetEntityIds()) != 1 || r.GetEntityIds()[0] != "entity-orders" || r.CollapseSingleChildFolders == nil || r.GetCollapseSingleChildFolders() {
		t.Errorf("GetFolderOf = %v, want the table and collapse_single_child_folders = false", r)
	}
}

// TestFolderDataSourceFolderOfRoundTrip uses the full_name of a folder_of read
// as the full_name of a second read. The real server gives a folder that is an
// asset its own SQL name as full_name, for example a Postgres schema
// ["localhost", "warehouse", "analytics"], while the browse path uses the names
// of the folders, here ["tf-acc-warehouse", "analytics"].
func TestFolderDataSourceFolderOfRoundTrip(t *testing.T) {
	fake, c := fakeapi.Start(t)
	postgres := platformsv1.DataPlatformType_DATA_PLATFORM_TYPE_POSTGRES
	fake.PutFolder("", &foldersv1.Folder{FolderEntityId: "pg-db", Name: "tf-acc-warehouse", FullName: []string{"tf-acc-warehouse"},
		Type: entitiesv1.EntityType_ENTITY_TYPE_UNSPECIFIED, Platform: postgres, Role: foldersv1.FolderRole_FOLDER_ROLE_PRIMARY})
	fake.PutFolder("pg-db", &foldersv1.Folder{FolderEntityId: "pg-schema", Name: "analytics",
		FullName: []string{"localhost", "warehouse", "analytics"},
		Type:     entitiesv1.EntityType_ENTITY_TYPE_UNSPECIFIED, Platform: postgres, Role: foldersv1.FolderRole_FOLDER_ROLE_PRIMARY})
	fake.PutSQLTable("warehouse.analytics.orders", candidate(fake, "pg-orders", "localhost", postgres))
	fake.PutBreadcrumb("pg-orders", "pg-db", "pg-schema")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_folder" "of_table" {
  folder_of = {
    sql_fqn = "warehouse.analytics.orders"
  }
}

data "quality_folder" "by_name" {
  full_name = data.quality_folder.of_table.full_name
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.quality_folder.of_table", "full_name.#", "2"),
				resource.TestCheckResourceAttr("data.quality_folder.of_table", "full_name.0", "tf-acc-warehouse"),
				resource.TestCheckResourceAttr("data.quality_folder.of_table", "full_name.1", "analytics"),
				resource.TestCheckResourceAttr("data.quality_folder.by_name", "id", "pg-schema"),
			),
		}},
	})
}

func TestFolderDataSourceFolderOfErrors(t *testing.T) {
	fake, c := fakeapi.Start(t)
	folderTree(fake)
	// A second visible breadcrumb, and a hidden one that the data source ignores.
	fake.PutFolder("", &foldersv1.Folder{FolderEntityId: "folder-dbt", Name: "dbt", FullName: []string{"dbt"},
		Role: foldersv1.FolderRole_FOLDER_ROLE_VISIBLE})
	fake.PutFolder("", &foldersv1.Folder{FolderEntityId: "folder-legacy", Name: "legacy", FullName: []string{"legacy"},
		Role: foldersv1.FolderRole_FOLDER_ROLE_HIDDEN})
	fake.PutSQLTable("analytics.finance.payments", candidate(fake, "entity-payments", "snowflake-prod", snowflake))
	fake.PutBreadcrumb("entity-payments", "folder-root", "folder-db", "folder-finance")
	fake.PutBreadcrumb("entity-payments", "folder-dbt")
	fake.PutBreadcrumb("entity-orders", "folder-legacy")
	fake.PutSQLTable("analytics.finance.loose", candidate(fake, "entity-loose", "snowflake-prod", snowflake))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: `
data "quality_folder" "x" {
  folder_of = {
    sql_fqn = "analytics.finance.payments"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)More than one breadcrumb.*"snowflake-prod", "ANALYTICS", "FINANCE".*"dbt".*full_name`),
			},
			{
				Config: `
data "quality_folder" "x" {
  folder_of = {
    sql_fqn = "analytics.finance.orders"
  }
}
`,
				Check: resource.TestCheckResourceAttr("data.quality_folder.x", "id", "folder-finance"),
			},
			{
				Config: `
data "quality_folder" "x" {
  folder_of = {
    sql_fqn = "analytics.finance.loose"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Folder not found.*in no folder`),
			},
			{
				Config: `
data "quality_folder" "x" {
  folder_of = {
    sql_fqn = "analytics.finance.missing"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)Asset not found.*analytics.finance.missing`),
			},
		},
	})
}

func TestFolderDataSourceAPIError(t *testing.T) {
	fake, c := fakeapi.Start(t)
	for range 3 {
		fake.FailNext(browseMethod, status.Error(codes.PermissionDenied, "missing scope SCOPE_FOLDERS_READ"))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config: `
data "quality_folder" "x" {
  full_name = ["snowflake-prod"]
}
`,
			ExpectError: regexp.MustCompile(`(?s)Cannot browse the folders.*PERMISSION_DENIED`),
		}},
	})
}

// TestAccEntitiesDataSource reads a real table by its SQL name. It needs
// TF_ACC=1, the credentials of a test workspace and QUALITY_TEST_SQL_FQN.
func TestAccEntitiesDataSource(t *testing.T) {
	fqn := acctest.PreCheckAcc(t, "QUALITY_TEST_SQL_FQN")[0]
	const name = "data.quality_entities.test"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "quality_entities" "test" {
  sql_fqns = [%q]
}
`, fqn),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "ids.#", "1"),
				acctest.CheckSelectsAssets(name, "resolver_ql"),
			),
		}},
	})
}

// TestAccFolderDataSource reads a real folder by its full name and the
// folder of a real table. It then reads the folder of the table again by the
// full name that folder_of gives. It needs TF_ACC=1, the credentials of a test
// workspace, QUALITY_TEST_FOLDER_FULL_NAME (a JSON list of names) and
// QUALITY_TEST_SQL_FQN.
func TestAccFolderDataSource(t *testing.T) {
	env := acctest.PreCheckAcc(t, "QUALITY_TEST_FOLDER_FULL_NAME", "QUALITY_TEST_SQL_FQN")
	var names []string
	if err := json.Unmarshal([]byte(env[0]), &names); err != nil || len(names) == 0 {
		t.Fatalf("QUALITY_TEST_FOLDER_FULL_NAME must be a JSON list of names: %v", err)
	}
	fullName, err := json.Marshal(names)
	if err != nil {
		t.Fatal(err)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "quality_folder" "by_name" {
  full_name = %s
}

data "quality_folder" "of_table" {
  folder_of = {
    sql_fqn = %q
  }
}

data "quality_folder" "round_trip" {
  full_name = data.quality_folder.of_table.full_name
}
`, fullName, env[1]),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.quality_folder.by_name", "id"),
				resource.TestCheckResourceAttrSet("data.quality_folder.by_name", "type"),
				acctest.CheckSelectsAssets("data.quality_folder.by_name", "resolver_ql"),
				resource.TestCheckResourceAttrSet("data.quality_folder.of_table", "id"),
				resource.TestCheckResourceAttrSet("data.quality_folder.of_table", "full_name.0"),
				acctest.CheckSelectsAssets("data.quality_folder.of_table", "resolver_ql"),
				resource.TestCheckResourceAttrPair("data.quality_folder.round_trip", "id", "data.quality_folder.of_table", "id"),
			),
		}},
	})
}
