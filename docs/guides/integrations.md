---
page_title: "Integrations and their secrets"
description: |-
  Manage the connection from Coalesce Quality to a warehouse with `quality_integration`, rotate its secrets, and pass its generated keys to the warehouse in the same apply.
---

# Integrations and their secrets

`quality_integration` manages the connection from Coalesce Quality to a warehouse, a database or dbt
Cloud. Set exactly one type in `config`, for example `snowflake`, `bigquery` or `postgres`. Changing
the type forces replacement of the integration.

The API does not connect to the warehouse when it saves an integration. A wrong host or key therefore
shows up only after the apply, in the integration's health in the app.

## Secrets

Each secret is a write-only argument named `<field>_wo`, for example `password_wo`, paired with a
`<field>_wo_version` number. Write-only arguments need OpenTofu 1.11 or later, or Terraform 1.11 or
later.

- OpenTofu does not store a write-only value in the state or the plan.
- When the provider creates the integration, it sends every secret that is set.
- On an update, the provider sends a secret only if its `<field>_wo_version` changed. Otherwise the API
  keeps the stored secret.
- The provider cannot see a secret that someone changes in the app. To send the configured secret
  again, change its `<field>_wo_version`.

To rotate a secret:

1. Set the new secret, for example from a variable or a vault data source.
2. Increase its `<field>_wo_version`.
3. Run `tofu apply`. The plan shows only the version change.

```terraform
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
```

## Attributes not set in the configuration

When an update does not send an attribute, the API keeps its stored value. The API also does not clear a
value when it receives an empty string or an empty list. As a result, if your configuration does not set
an attribute of `config`, the integration keeps the stored value and the plan shows no change. To clear
a value, change it in the app.

## A Snowflake key pair in one apply

If you set `key_pair` without any keys, Coalesce Quality generates the key pair and keeps the private
key. The public key is available in `config.snowflake.key_pair.public_key`. Assign it to the Snowflake
user that Coalesce Quality signs in as. The key is base64 without the PEM header and footer, which is
the format Snowflake expects.

```terraform
locals {
  # The integration and the Snowflake user share this name. Referencing one
  # from the other would create a dependency cycle.
  quality_user = "COALESCE_QUALITY"
  public_key   = quality_integration.snowflake.config.snowflake.key_pair.public_key
}

# An empty key_pair tells Coalesce Quality to generate the key pair. After
# create, the public key is available in config.snowflake.key_pair.public_key
# and in outputs.
resource "quality_integration" "snowflake" {
  title = "snowflake-prod"
  config = {
    snowflake = {
      account   = "xy12345.eu-central-1"
      user      = local.quality_user
      role      = "COALESCE_QUALITY_ROLE"
      warehouse = "COALESCE_QUALITY_WH"
      databases = ["ANALYTICS"]
      key_pair  = {}
    }
  }
}

# The public key is base64 without the PEM header and footer, which is the
# format Snowflake expects.
resource "snowflake_service_user" "quality" {
  name           = local.quality_user
  default_role   = "COALESCE_QUALITY_ROLE"
  rsa_public_key = local.public_key
}
```

## BigQuery without a key

With `BIGQUERY_AUTHENTICATION_IMPERSONATION`, the Coalesce Quality service account of your workspace
impersonates a service account in your project. After the create, its email is available in
`outputs.bigquery.service_account_email`. Grant it the `roles/iam.serviceAccountTokenCreator` role on
your service account.

```terraform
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
```

The API returns `outputs` only in the response to a create, or to an update that changes the
authentication. A read does not return them, so the provider keeps them in the state. After an import,
`outputs` stays empty until an apply changes the authentication.

## Import

Import an integration by its `id`. The import cannot read the secrets, so set each secret and its
`<field>_wo_version` in the configuration. The first apply after the import sends them.
