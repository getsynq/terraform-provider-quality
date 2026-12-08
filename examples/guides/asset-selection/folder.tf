# A schema by its folder names: the connection, the database and the schema,
# as the catalog of the app shows them. deep = true also selects the assets in
# the subfolders.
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

# The schema of a table that you know by its SQL name.
data "quality_folder" "marketing" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
    up      = 1 # the schema of the table; 2 is the database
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
