# A member of the workspace with two roles. If the email has no user, the
# create makes the user. No invitation email is sent.
resource "quality_user" "alice" {
  email = "alice@example.com"
  roles = ["USER_ROLE_DEVELOPER", "USER_ROLE_ANALYST"]
}
