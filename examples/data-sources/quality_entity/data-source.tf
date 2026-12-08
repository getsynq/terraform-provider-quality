# Find a table by its name as SQL writes it. The id is the opaque entity id
# of the table.
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}

# If tables of more than one integration have the same name, select the
# integration or the data platform.
data "quality_entity" "orders_prod" {
  sql_fqn            = "analytics.finance.orders"
  data_platform_type = "DATA_PLATFORM_TYPE_SNOWFLAKE"
}

# Find a table by its database coordinates.
data "quality_entity" "customers" {
  snowflake_table = {
    account  = "acme"
    database = "analytics"
    schema   = "finance"
    table    = "customers"
  }
}

# Find a dbt model by its node.
data "quality_entity" "orders_model" {
  dbt_core_node = {
    integration_id = "shop"
    node_id        = "model.shop.orders"
  }
}

# Pin the tables in a data product with their entity ids.
resource "quality_data_product" "finance" {
  title = "Finance reporting"
  definition = {
    parts = [
      { entity_id = data.quality_entity.orders.id },
      { entity_id = data.quality_entity.customers.id },
    ]
  }
}

# The asset belongs to an owner. Prefer a folder if a folder holds the same
# assets: see quality_folder.
resource "quality_owner" "orders" {
  title = "Orders"
  contacts = [
    { slack = { channel = "#orders-data" } },
  ]
}

resource "quality_ownership" "orders" {
  owner_id = quality_owner.orders.id
  selection = {
    query = {
      name        = "Orders table"
      resolver_ql = data.quality_entity.orders.resolver_ql
    }
  }
}
