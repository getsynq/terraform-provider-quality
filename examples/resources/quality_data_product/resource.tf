# The folder of the FINANCE schema, as shown in the catalog.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

# Look up the entity id of a table to pin.
data "quality_entity" "orders" {
  sql_fqn = "analytics.reporting.orders"
}

# A data product with the assets in the FINANCE schema and one pinned table.
# An asset is a member if it matches any part.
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

# The owner of the data product receives alerts about its assets.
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
