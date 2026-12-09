# Look up an integration by the title shown in the app.
data "quality_connection" "dbt" {
  title = "dbt analytics"
}

resource "quality_owner" "analytics" {
  title = "Analytics engineering"
  contacts = [
    { slack = { channel = "#analytics-engineering" } },
  ]
}

# Assign every asset of the integration to the owner.
resource "quality_ownership" "dbt" {
  owner_id = quality_owner.analytics.id
  selection = {
    query = {
      name        = "dbt project"
      resolver_ql = data.quality_connection.dbt.resolver_ql
    }
  }
}

# Pass the integration id to an asset lookup by SQL name.
data "quality_connection" "warehouse" {
  title = "snowflake-prod"
}

data "quality_entity" "orders" {
  sql_fqn       = "analytics.finance.orders"
  connection_id = data.quality_connection.warehouse.id
}

# Show a warning if the integration is on a different data platform than the
# configuration expects.
check "warehouse_platform" {
  assert {
    condition     = data.quality_connection.warehouse.platform == "DATA_PLATFORM_TYPE_SNOWFLAKE"
    error_message = "The integration snowflake-prod has the platform ${data.quality_connection.warehouse.platform}."
  }
}
