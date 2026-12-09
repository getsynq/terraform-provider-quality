# One pinned table, with the entity id from a lookup.
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}

# Several pinned tables from a single lookup.
locals {
  finance_tables = [
    "analytics.finance.invoices",
    "analytics.finance.payments",
    "analytics.finance.refunds",
  ]
}

data "quality_entities" "finance" {
  sql_fqns = local.finance_tables
}

resource "quality_data_product" "finance" {
  title = "Finance reporting"
  definition = {
    parts = [
      { entity_id = data.quality_entity.orders.id },
      { query = { resolver_ql = data.quality_entities.finance.resolver_ql } },
    ]
  }
}
