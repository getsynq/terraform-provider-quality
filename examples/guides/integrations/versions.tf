terraform {
  required_providers {
    quality   = { source = "getsynq/quality" }
    snowflake = { source = "snowflakedb/snowflake" }
    google    = { source = "hashicorp/google" }
  }
}
