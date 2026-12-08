resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

# The folder of the schema FINANCE, as the catalog shows it.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

# The assets in the schema belong to the owner. An alert of the severity
# error or fatal on these assets goes to the contacts of the owner.
resource "quality_ownership" "finance_marts" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance marts"
      resolver_ql = data.quality_folder.finance.resolver_ql
    }
  }
  alert = {
    severities      = ["SEVERITY_ERROR", "SEVERITY_FATAL"]
    notify_upstream = true
  }
}

# All assets of a data product belong to the owner. Set the id of the
# quality_data_product.
resource "quality_data_product" "finance" {
  title = "Finance reporting"
  definition = {
    parts = [
      { query = { resolver_ql = data.quality_folder.finance.resolver_ql } },
    ]
  }
}

resource "quality_ownership" "finance_product" {
  owner_id = quality_owner.finance.id
  selection = {
    dataproduct_id = quality_data_product.finance.id
  }
}
