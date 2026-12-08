# Find a schema by its full name, as the catalog shows it. The first name is
# the root of the catalog, usually an integration.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

# Find the schema of a table.
data "quality_folder" "marketing" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
  }
}

# Find the database of a table: the folder two levels above the table.
data "quality_folder" "analytics" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
    up      = 2
  }
}

resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

# The assets in the schema and in its sub-folders belong to the owner. An
# asset that is added to the schema later belongs to the owner too.
resource "quality_ownership" "finance" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance schema"
      resolver_ql = data.quality_folder.finance.resolver_ql
    }
  }
}

# Select only the assets directly in the database, not in its schemas.
data "quality_folder" "analytics_top" {
  full_name = ["snowflake-prod", "ANALYTICS"]
  deep      = false
}

# Show a warning, not an error, if the schema of the table changes.
check "marketing_schema" {
  assert {
    condition     = data.quality_folder.marketing.full_name == tolist(["snowflake-prod", "ANALYTICS", "MARKETING"])
    error_message = "The table analytics.marketing.campaigns moved to ${jsonencode(data.quality_folder.marketing.full_name)}."
  }
}
