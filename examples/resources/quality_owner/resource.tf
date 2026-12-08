# An owner with a Slack channel and one user as contacts. An alert about the
# assets of the owner goes to each contact.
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
