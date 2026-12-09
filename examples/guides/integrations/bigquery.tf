# The service account in your project that holds the Coalesce Quality
# Monitoring role.
resource "google_service_account" "quality" {
  project      = "analytics-prod"
  account_id   = "coalesce-quality"
  display_name = "Coalesce Quality"
}

# No key is needed. The Coalesce Quality workspace service account
# impersonates your service account.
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

# Allow the workspace service account to create tokens for your service
# account.
resource "google_service_account_iam_member" "quality" {
  service_account_id = google_service_account.quality.name
  role               = "roles/iam.serviceAccountTokenCreator"
  member             = "serviceAccount:${quality_integration.bigquery.outputs.bigquery.service_account_email}"
}
