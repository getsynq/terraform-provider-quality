# The folder of the schema FINANCE, as the catalog shows it.
data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

resource "quality_owner" "finance" {
  title = "Finance data team"
}

# An alert on the issues of the assets in the folder.
resource "quality_alert" "finance_issues" {
  fqn  = "finance.issues"
  name = "Finance issues"
  issue_lifecycle = {
    trigger = { resolver_ql = data.quality_folder.finance.resolver_ql }
    targets = [
      { slack = { channel = "#finance-alerts" } },
      { owner = { owner_path = quality_owner.finance.entity_id } },
    ]
    settings = {
      severities = ["SEVERITY_ERROR", "SEVERITY_FATAL"]
      ongoing    = { schedule = { cron = "0 9 * * MON" } }
      grouping   = { system_detected = {} }
    }
    owner = { owner_path = quality_owner.finance.entity_id }
  }
}

# An alert when an incident opens or closes.
resource "quality_alert" "incidents" {
  fqn  = "finance.incidents"
  name = "Finance incidents"
  incident_lifecycle = {
    targets  = [{ email = { recipient_emails = ["alice@example.com"] } }]
    settings = { states = ["STATE_OPEN", "STATE_CLOSED"] }
  }
}
