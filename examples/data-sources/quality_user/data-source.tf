# Read a member of the workspace by email.
data "quality_user" "alice" {
  email = "alice@example.com"
}

output "alice_roles" {
  value = data.quality_user.alice.roles
}
