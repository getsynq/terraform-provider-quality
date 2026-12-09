# The models of one dbt project, selected by the project folder and the type
# "model".
data "quality_folder" "shop" {
  full_name = ["shop"]
  deep      = true
}

resource "quality_ownership" "shop_models" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Shop dbt models"
      resolver_ql = format("and(%s, with_type(\"model\"))", data.quality_folder.shop.resolver_ql)
    }
  }
}
