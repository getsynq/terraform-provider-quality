# A schema by its folder names (connection, database and schema) as shown in
# the catalog in the app. deep = true also selects the assets in subfolders.
data "quality_folder" "finance" {
  full_name = ["Snowflake production", "ANALYTICS", "FINANCE"]
  deep      = true
}

resource "quality_ownership" "finance_schema" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Finance schema"
      resolver_ql = data.quality_folder.finance.resolver_ql
    }
  }
}

# The schema of a table, found from the table's SQL name.
data "quality_folder" "marketing" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
    up      = 1 # 1 is the schema of the table, 2 is the database
  }
  deep = true
}

resource "quality_ownership" "marketing_schema" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Marketing schema"
      resolver_ql = data.quality_folder.marketing.resolver_ql
    }
  }
}
