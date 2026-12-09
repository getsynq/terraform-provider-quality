# A workspace member with two roles. If no user has this email, create adds the
# user. No invitation email is sent.
resource "quality_user" "alice" {
  email = "alice@example.com"
  roles = ["USER_ROLE_DEVELOPER", "USER_ROLE_ANALYST"]
}
