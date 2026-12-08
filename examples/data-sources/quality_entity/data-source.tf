# Find a table by its database coordinates.
data "quality_entity" "orders" {
  snowflake_table = {
    account  = "acme"
    database = "analytics"
    schema   = "finance"
    table    = "orders"
  }
}

# Find a dbt model by its node.
data "quality_entity" "orders_model" {
  dbt_core_node = {
    integration_id = "shop"
    node_id        = "model.shop.orders"
  }
}

# Find an asset by its Coalesce Quality path. Copy the path from the app.
variable "orders_path" {
  type = string
}

data "quality_entity" "by_path" {
  path = var.orders_path
}

output "orders_id" {
  value = data.quality_entity.orders.id
}
