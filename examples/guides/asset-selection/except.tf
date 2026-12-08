# The assets of the analytics database that no dbt model of the project "shop"
# builds. identities_of gives the tables of the dbt models, because a dbt
# model and its table are one asset.
data "quality_folder" "analytics" {
  full_name = ["Snowflake production", "ANALYTICS"]
  deep      = true
}

locals {
  shop_models = format("and(%s, with_type(\"model\"))", data.quality_folder.shop.resolver_ql)
}

resource "quality_ownership" "analytics_without_dbt" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Analytics, not built by dbt"
      resolver_ql = format("except(%s, identities_of(%s))", data.quality_folder.analytics.resolver_ql, local.shop_models)
    }
  }
}
