# The ownerships in the examples of this guide belong to this owner.
resource "quality_owner" "data_platform" {
  title = "Data platform"
  contacts = [
    { slack = { channel = "#data-platform" } },
  ]
}
