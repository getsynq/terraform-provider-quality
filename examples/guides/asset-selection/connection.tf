# All the assets of one connection, by the title of the connection.
data "quality_connection" "snowflake_prod" {
  title = "Snowflake production"
}

resource "quality_ownership" "snowflake_prod" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Snowflake production"
      resolver_ql = data.quality_connection.snowflake_prod.resolver_ql
    }
  }
}

# Only the views of the connection.
resource "quality_ownership" "snowflake_prod_views" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Snowflake production views"
      resolver_ql = format("and(%s, with_type(\"view\"))", data.quality_connection.snowflake_prod.resolver_ql)
    }
  }
}
