terraform {
  required_providers {
    quality = {
      source  = "getsynq/quality"
      version = "~> 0.1"
    }
  }
}

# The provider reads the client credentials from QUALITY_CLIENT_ID and
# QUALITY_CLIENT_SECRET.
provider "quality" {
  region = "eu"
}

# A workspace user. The data source fails if no user has this email.
data "quality_user" "alice" {
  email = "alice@example.com"
}

# An owner with two contacts. Alerts about the owner's assets go to both
# contacts.
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = [data.quality_user.alice.email] } },
  ]
}

# Assign the assets annotated with "team" = "finance" to the owner. Alerts
# with severity error or fatal go to the owner's contacts.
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
