variable "postgres_password" {
  type      = string
  sensitive = true
}

# A Postgres integration. The password is write-only, so it is not stored in
# state. To send a new password, change both the password and
# password_wo_version.
resource "quality_integration" "orders_db" {
  title = "orders-db"
  config = {
    postgres = {
      host                = "orders-db.example.com"
      port                = 5432
      database            = "orders"
      user                = "quality"
      password_wo         = var.postgres_password
      password_wo_version = 1
    }
  }
}
