# Look up a schema by its full name as shown in the catalog. The first name is
# the catalog root, usually an integration.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

# Look up the schema that contains a table.
data "quality_folder" "marketing" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
  }
}

# Look up the database of a table, which is the folder two levels above it.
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

# Assign the assets in the schema and its sub-folders to the owner. Assets
# added to the schema later are assigned to the owner too.
resource "quality_ownership" "finance" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance schema"
      resolver_ql = data.quality_folder.finance.resolver_ql
    }
  }
}

# Select only the assets directly in the database, without those in its schemas.
data "quality_folder" "analytics_top" {
  full_name = ["snowflake-prod", "ANALYTICS"]
  deep      = false
}

# Show a warning instead of an error if the table moves to another schema.
check "marketing_schema" {
  assert {
    condition     = data.quality_folder.marketing.full_name == tolist(["snowflake-prod", "ANALYTICS", "MARKETING"])
    error_message = "The table analytics.marketing.campaigns moved to ${jsonencode(data.quality_folder.marketing.full_name)}."
  }
}
