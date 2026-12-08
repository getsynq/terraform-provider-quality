# The folder of the schema FINANCE, as the catalog shows it.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

# A top-level domain.
resource "quality_domain" "finance" {
  name        = "Finance"
  description = "The data of the finance department."
}

# A data product of the finance reports.
resource "quality_data_product" "reporting" {
  title = "Finance reporting"
  definition = {
    parts = [
      { query = { resolver_ql = data.quality_folder.finance.resolver_ql } },
    ]
  }
}

# A sub-domain of Finance. An asset is a member if it matches one part.
# The parent domain includes all members of its sub-domains.
resource "quality_domain" "reporting" {
  name      = "Finance reporting"
  parent_id = quality_domain.finance.id
  definition = {
    parts = [
      { dataproduct_id = quality_data_product.reporting.id },
      { query = { resolver_ql = "with_type(\"dashboard\")" } },
    ]
  }
}
