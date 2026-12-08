---
page_title: "Integrations and their secrets"
description: |-
  Manage the connection of Coalesce Quality to a warehouse with `quality_integration`, rotate its secrets, and give its generated keys to the warehouse in the same apply.
---

# Integrations and their secrets

`quality_integration` manages the connection of Coalesce Quality to a warehouse, a database or dbt
Cloud. Set exactly one type in `config`, for example `snowflake`, `bigquery` or `postgres`. A change of
the type replaces the integration.

The API does not connect to the warehouse when it writes an integration. A wrong host or key shows
after the apply, in the health of the integration in the app.

## Secrets

Each secret is a write-only attribute `<field>_wo`, for example `password_wo`, with a number
`<field>_wo_version`. Write-only attributes need OpenTofu 1.11 or later, or Terraform 1.11 or later.

- OpenTofu does not keep a write-only value in the state or in the plan.
- The provider sends each set secret when it creates the integration.
- On an update, the provider sends a secret only if its `<field>_wo_version` changed. Otherwise the API
  keeps the stored secret.
- The provider cannot see a secret that a person changes in the app. To send the configured secret
  again, change its `<field>_wo_version`.

To rotate a secret:

1. Set the new secret, for example in a variable or from a vault data source.
2. Increase its `<field>_wo_version`.
3. Run `tofu apply`. The plan shows only the change of the version.

```terraform
variable "dbt_cloud_token" {
  type      = string
  sensitive = true
}

# To rotate the token: set the new token in the variable, then increase
# token_wo_version. The plan shows only the change of the version.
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

## Attributes that the configuration does not set

The API keeps the stored value of an attribute that an update does not send. It does not clear a
value for an empty string or an empty list either. So if the configuration does not set an
attribute of `config`, the integration keeps the stored value, and the plan shows no change. To clear
a value, change it in the app.

## A Snowflake key pair in one apply

If `key_pair` is set with no keys, Coalesce Quality makes the key pair and keeps the private key. The
public key is in `config.snowflake.key_pair.public_key`. Give it to the Snowflake user that Coalesce
Quality signs in as. The Snowflake user takes the key without the PEM header and footer.

```terraform
locals {
  # The integration and the Snowflake user use the same name. A reference from
  # one to the other would make a cycle.
  quality_user = "COALESCE_QUALITY"
  public_key   = quality_integration.snowflake.config.snowflake.key_pair.public_key
}

# A key_pair with no keys: Coalesce Quality makes the key pair. The public key
# is in config.snowflake.key_pair.public_key, and in outputs after the create.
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

# The Snowflake user takes the public key without the PEM header and footer.
resource "snowflake_service_user" "quality" {
  name         = local.quality_user
  default_role = "COALESCE_QUALITY_ROLE"
  rsa_public_key = replace(replace(replace(local.public_key,
    "-----BEGIN PUBLIC KEY-----", ""),
    "-----END PUBLIC KEY-----", ""),
  "\n", "")
}
```

## BigQuery with no key

With `BIGQUERY_AUTHENTICATION_IMPERSONATION`, the workspace service account of Coalesce Quality
impersonates a service account in your project. Its email is in
`outputs.bigquery.service_account_email` after the create. Give it the role
`roles/iam.serviceAccountTokenCreator` on your service account.

```terraform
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
```

The API gives `outputs` only in the response of a create, and of an update that changes the
authentication. A read does not give them, so the state keeps them. After an import, `outputs` is empty
until an apply changes the authentication.

## Import

Import an integration with its `id`. The import cannot read the secrets. Set each secret and its
`<field>_wo_version` in the configuration. The first apply after the import sends them.
