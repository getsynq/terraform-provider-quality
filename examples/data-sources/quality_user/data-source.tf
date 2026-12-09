# Look up a workspace member by email.
data "quality_user" "alice" {
  email = "alice@example.com"
}

output "alice_roles" {
  value = data.quality_user.alice.roles
}
