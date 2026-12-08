resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

# The configuration sets only "severities" in "alert". The other alert fields,
# for example "is_disabled", keep the value that a person sets in the app.
resource "quality_ownership" "finance" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance team assets"
      resolver_ql = "with_annotation(\"team\", values=[\"finance\"])"
    }
  }
  alert = {
    severities = ["SEVERITY_ERROR", "SEVERITY_FATAL"]
  }
}
