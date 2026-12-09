# Look up a table by its SQL name. The id is the opaque entity id of the table.
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}

# If tables in more than one integration have the same name, narrow the lookup
# by integration or data platform.
data "quality_entity" "orders_prod" {
  sql_fqn            = "analytics.finance.orders"
  data_platform_type = "DATA_PLATFORM_TYPE_SNOWFLAKE"
}

# Look up a table by its database coordinates.
data "quality_entity" "customers" {
  snowflake_table = {
    account  = "acme"
    database = "analytics"
    schema   = "finance"
    table    = "customers"
  }
}

# Look up a dbt model by its node.
data "quality_entity" "orders_model" {
  dbt_core_node = {
    integration_id = "shop"
    node_id        = "model.shop.orders"
  }
}

# Pin the tables to a data product by their entity ids.
resource "quality_data_product" "finance" {
  title = "Finance reporting"
  definition = {
    parts = [
      { entity_id = data.quality_entity.orders.id },
      { entity_id = data.quality_entity.customers.id },
    ]
  }
}

# Assign the asset to an owner. If a folder holds the same assets, use the
# folder instead (see quality_folder).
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
