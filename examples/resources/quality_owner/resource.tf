# An owner with a Slack channel and one user as contacts. Alerts about the
# owner's assets go to both contacts.
data "quality_user" "alice" {
  email = "alice@example.com"
}

resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = [data.quality_user.alice.email] } },
  ]
}
