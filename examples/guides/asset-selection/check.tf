# Warn during plan if the table has moved to another schema, which means
# folder_of no longer finds the folder you expect.
check "marketing_schema_is_expected" {
  assert {
    condition     = element(data.quality_folder.marketing.full_name, length(data.quality_folder.marketing.full_name) - 1) == "MARKETING"
    error_message = "The folder of analytics.marketing.campaigns is not the MARKETING schema."
  }
}
