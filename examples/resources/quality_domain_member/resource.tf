# Add a workspace member to a domain. The user_id is the UUID of the user.
data "quality_user" "alice" {
  email = "alice@example.com"
}

resource "quality_domain_member" "alice_finance" {
  domain_id = "8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01"
  user_id   = data.quality_user.alice.id
}
