# Warn in the plan if a name in the list has no asset.
check "finance_tables_exist" {
  assert {
    condition     = length(data.quality_entities.finance.ids) == length(local.finance_tables)
    error_message = "Some names in local.finance_tables have no asset in Coalesce Quality."
  }
}
