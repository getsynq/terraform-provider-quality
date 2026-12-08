# Warn in the plan if the table moved to another schema, so that the folder
# that folder_of finds is not the one that you expect.
check "marketing_schema_is_expected" {
  assert {
    condition     = element(data.quality_folder.marketing.full_name, length(data.quality_folder.marketing.full_name) - 1) == "MARKETING"
    error_message = "The folder of analytics.marketing.campaigns is not the MARKETING schema."
  }
}
