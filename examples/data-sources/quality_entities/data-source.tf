# Find tables by their names as SQL writes them, in one call. If a name gives
# no table or more than one, the read fails and lists each problem.
data "quality_entities" "finance_reports" {
  sql_fqns = [
    "analytics.finance.orders",
    "analytics.finance.invoices",
    "analytics.finance.payments",
  ]
}

# If tables of more than one integration have the same names, select the
# integration.
data "quality_connection" "prod" {
  title = "snowflake-prod"
}

data "quality_entities" "finance_reports_prod" {
  sql_fqns      = ["analytics.finance.orders", "analytics.finance.invoices"]
  connection_id = data.quality_connection.prod.id
}

resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

# The tables belong to the owner. Prefer a folder if the tables are all the
# tables of a schema: see quality_folder.
resource "quality_ownership" "finance_reports" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance reports"
      resolver_ql = data.quality_entities.finance_reports.resolver_ql
    }
  }
}

# Pin each table in a data product.
resource "quality_data_product" "finance" {
  title = "Finance reporting"
  definition = {
    parts = [for id in data.quality_entities.finance_reports.ids : { entity_id = id }]
  }
}

# A data source in a check block shows a warning, not an error, if a table
# is missing.
check "finance_tables" {
  data "quality_entities" "required" {
    sql_fqns = ["analytics.finance.orders", "analytics.finance.invoices"]
  }

  assert {
    condition     = length(data.quality_entities.required.ids) == 2
    error_message = "The finance tables are not in the Coalesce Quality workspace."
  }
}
