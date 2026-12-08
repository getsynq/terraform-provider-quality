terraform {
  required_providers {
    quality = {
      source  = "getsynq/quality"
      version = "~> 0.1"
    }
  }
}

# The client credentials come from QUALITY_CLIENT_ID and QUALITY_CLIENT_SECRET.
provider "quality" {
  region = "eu"
}

# A user of the workspace. The data source fails if the email has no user.
data "quality_user" "alice" {
  email = "alice@example.com"
}

# An owner with two contacts. An alert about the assets of the owner goes to
# each contact.
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = [data.quality_user.alice.email] } },
  ]
}

# The assets with the annotation "team" and the value "finance" belong to the
# owner. Alerts of the severity error or fatal go to the contacts of the owner.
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
