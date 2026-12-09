variable "dbt_cloud_token" {
  type      = string
  sensitive = true
}

# To rotate the token, set the new token in the variable and increase
# token_wo_version. The plan shows only the version change.
resource "quality_integration" "dbt_cloud" {
  title = "dbt-cloud"
  config = {
    dbt_cloud = {
      account_id       = "12345"
      job_ids          = ["67890"]
      token_wo         = var.dbt_cloud_token
      token_wo_version = 2
    }
  }
}
