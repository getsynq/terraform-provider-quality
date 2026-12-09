---
page_title: "Getting started"
description: |-
  Create an API client, configure the provider, and create your first owner and ownership.
---

# Getting started

This guide walks you through managing your first owner and its assets with OpenTofu. An owner is a
team or a person. An ownership assigns a set of assets to an owner, and alerts about those assets go
to the owner's contacts.

## Create an API client

The provider authenticates with the client credentials of a Coalesce Quality API client.

1. Create an API client in the Coalesce Quality app. The
   [API documentation](https://docs.synq.io/api-reference/getting-started) explains how.
2. Give the client the scopes that the resources and data sources you use need. The "Scopes" section
   of the provider page lists them. For this guide, grant `SCOPE_OWNERS_EDIT`, `SCOPE_OWNERSHIP_EDIT`,
   `SCOPE_ENTITY_READ` and `SCOPE_USER_READ`. An `_EDIT` scope includes its `_READ` scope.
3. Copy the client ID and the client secret.

## Set the credentials

Set the credentials as environment variables in the shell that runs OpenTofu:

```sh
export QUALITY_CLIENT_ID=...
export QUALITY_CLIENT_SECRET=...
```

Do not put the client secret in your configuration. If you keep secrets in a secret store, read the
secret with that store's data source and pass it to the `client_secret` argument of the provider block.

The provider connects to the region of your workspace: `eu`, `us` or `au`. The default is `eu`. Set the
region with the `region` argument of the provider block or with the `QUALITY_REGION` environment
variable:

```sh
export QUALITY_REGION=us
```

If you set both, the provider block takes precedence.

## Write the configuration

Create a directory with a `main.tf` file:

```terraform
terraform {
  required_providers {
    quality = {
      source  = "getsynq/quality"
      version = "~> 0.1"
    }
  }
}

# The provider reads the client credentials from QUALITY_CLIENT_ID and
# QUALITY_CLIENT_SECRET.
provider "quality" {
  region = "eu"
}

# A workspace user. The data source fails if no user has this email.
data "quality_user" "alice" {
  email = "alice@example.com"
}

# An owner with two contacts. Alerts about the owner's assets go to both
# contacts.
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = [data.quality_user.alice.email] } },
  ]
}

# Assign the assets annotated with "team" = "finance" to the owner. Alerts
# with severity error or fatal go to the owner's contacts.
resource "quality_ownership" "finance" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance team assets"
      resolver_ql = "with_annotation(\"team\", values=[\"finance\"])"
    }
  }
  alert = {
    severities = ["SEVERITY_ERROR", "SEVERITY_FATAL"]
  }
}
```

The configuration contains:

- A `required_providers` block that tells OpenTofu to install the `getsynq/quality` provider. The
  version constraint `~> 0.1` allows any release from 0.1 up to, but not including, 1.0. The
  [upgrading guide](upgrading) explains how to change it.
- A `provider` block that selects the region.
- A `quality_user` data source that looks up a workspace user by email. Change the email to one of a
  user in your workspace.
- A `quality_owner` resource for the owner. Change the Slack channel to a channel in your workspace.
- A `quality_ownership` resource that assigns the owner every asset with the annotation `team` set to
  `finance`. The `resolver_ql` attribute holds the selection. The [asset selection guide](asset-selection)
  explains how to write one.

## Apply the configuration

1. Run `tofu init` to download the provider.
2. Run `tofu plan`. The plan shows one owner and one ownership to create.
3. Run `tofu apply` and type `yes` to confirm.
4. Open the owner in the Coalesce Quality app. You should see the owner, its contacts and its assets.
5. Run `tofu plan` again. It should report no changes.

With Terraform, replace `tofu` with `terraform` in each command.

If the API rejects a value, the plan or the apply fails with an error that names the attribute and
includes the API message. Fix the value and run the plan again.

## Next steps

- To manage objects that you created in the app, read [Importing objects](importing).
- If people also edit the objects in the app, or another tool writes to them, read
  [Working with other tools](working-with-other-tools).
- To select assets by folder, connection, annotation or lineage, read [Asset selection](asset-selection).
