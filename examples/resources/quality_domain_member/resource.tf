# Add a workspace member to a domain. The user_id is the id of the
# quality_user data source.
variable "finance_domain_id" {
  type        = string
  description = "The UUID of the domain. Copy it from the domain page in the app."
}

data "quality_user" "alice" {
  email = "alice@example.com"
}

resource "quality_domain_member" "alice_finance" {
  domain_id = var.finance_domain_id
  user_id   = data.quality_user.alice.id
}
