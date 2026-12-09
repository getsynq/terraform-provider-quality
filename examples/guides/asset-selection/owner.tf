# The ownerships in this guide's examples all belong to this owner.
resource "quality_owner" "data_platform" {
  title = "Data platform"
  contacts = [
    { slack = { channel = "#data-platform" } },
  ]
}
