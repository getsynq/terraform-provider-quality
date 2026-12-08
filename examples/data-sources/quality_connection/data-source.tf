# Find an integration by its title, as the app shows it.
data "quality_connection" "dbt" {
  title = "dbt analytics"
}

resource "quality_owner" "analytics" {
  title = "Analytics engineering"
  contacts = [
    { slack = { channel = "#analytics-engineering" } },
  ]
}

# All the assets of the integration belong to the owner.
resource "quality_ownership" "dbt" {
  owner_id = quality_owner.analytics.id
  selection = {
    query = {
      name        = "dbt project"
      resolver_ql = data.quality_connection.dbt.resolver_ql
    }
  }
}

# Give the id of the integration to a lookup by SQL name.
data "quality_connection" "warehouse" {
  title = "snowflake-prod"
}

data "quality_entity" "orders" {
  sql_fqn       = "analytics.finance.orders"
  connection_id = data.quality_connection.warehouse.id
}

# Show a warning if the integration is not the data platform that the
# configuration expects.
check "warehouse_platform" {
  assert {
    condition     = data.quality_connection.warehouse.platform == "DATA_PLATFORM_TYPE_SNOWFLAKE"
    error_message = "The integration snowflake-prod has the platform ${data.quality_connection.warehouse.platform}."
  }
}
