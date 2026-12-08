# The folder of the schema FINANCE, as the catalog shows it.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

# The entity id of a pinned table comes from a lookup.
data "quality_entity" "orders" {
  sql_fqn = "analytics.reporting.orders"
}

# A data product with the assets in the schema FINANCE and one pinned table.
# An asset is a member if it matches one part.
resource "quality_data_product" "finance" {
  title       = "Finance reporting"
  description = "The tables and models of the monthly finance report."
  folder      = "Finance"
  priority    = "PRIORITY_P1"
  definition = {
    parts = [
      { query = { resolver_ql = data.quality_folder.finance.resolver_ql } },
      { entity_id = data.quality_entity.orders.id },
    ]
  }
}

# The owner of the data product gets the alerts about its assets.
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

resource "quality_ownership" "finance" {
  owner_id = quality_owner.finance.id
  selection = {
    dataproduct_id = quality_data_product.finance.id
  }
}
