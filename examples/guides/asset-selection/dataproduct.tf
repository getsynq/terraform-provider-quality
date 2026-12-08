# All the assets of a data product belong to the owner. If the definition of
# the data product changes, the ownership follows it.
resource "quality_ownership" "finance_product" {
  owner_id = quality_owner.data_platform.id
  selection = {
    dataproduct_id = quality_data_product.finance.id
  }
}
