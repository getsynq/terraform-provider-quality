# Assign every asset of a data product to the owner. If the data product
# definition changes, the ownership follows it.
resource "quality_ownership" "finance_product" {
  owner_id = quality_owner.data_platform.id
  selection = {
    dataproduct_id = quality_data_product.finance.id
  }
}
