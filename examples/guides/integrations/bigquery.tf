# The service account in your project that has the Coalesce Quality
# Monitoring role.
resource "google_service_account" "quality" {
  project      = "analytics-prod"
  account_id   = "coalesce-quality"
  display_name = "Coalesce Quality"
}

# No key: the workspace service account of Coalesce Quality impersonates your
# service account.
resource "quality_integration" "bigquery" {
  title = "bigquery-prod"
  config = {
    bigquery = {
      project_id                   = "analytics-prod"
      region                       = "EU"
      authentication               = "BIGQUERY_AUTHENTICATION_IMPERSONATION"
      impersonated_service_account = google_service_account.quality.email
    }
  }
}

# The workspace service account can make tokens for your service account.
resource "google_service_account_iam_member" "quality" {
  service_account_id = google_service_account.quality.name
  role               = "roles/iam.serviceAccountTokenCreator"
  member             = "serviceAccount:${quality_integration.bigquery.outputs.bigquery.service_account_email}"
}
