# The assets in the analytics database that no dbt model in the "shop" project
# builds. identities_of returns the tables of the dbt models, because a dbt
# model and its table are the same asset.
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
