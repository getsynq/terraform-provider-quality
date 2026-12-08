---
page_title: "Getting started"
description: |-
  Create an API client, configure the provider, and create a first owner and ownership.
---

# Getting started

This guide shows how to manage a first owner and its assets with OpenTofu. An owner is a team or a
person. An ownership gives a set of assets to an owner. The alerts about these assets go to the
contacts of the owner.

## Create an API client

The provider uses the client credentials of a Coalesce Quality API client.

1. In the Coalesce Quality app, create an API client. The
   [API documentation](https://docs.synq.io/api-reference/getting-started) tells how.
2. Give the client the scopes of the resources and data sources that you use. The section "Scopes" of
   the provider page lists them. For this guide, give these scopes: `SCOPE_OWNERS_READ`,
   `SCOPE_OWNERS_EDIT`, `SCOPE_OWNERSHIP_READ`, `SCOPE_OWNERSHIP_EDIT`, `SCOPE_ENTITY_READ` and
   `SCOPE_USER_READ`.
3. Copy the client ID and the client secret.

## Set the credentials

Set the credentials in the environment of the shell that runs OpenTofu:

```sh
export QUALITY_CLIENT_ID=...
export QUALITY_CLIENT_SECRET=...
```

Do not write the client secret in the configuration. If your secrets are in a secret store, read the
secret with a data source of that store, and set the `client_secret` attribute of the provider block.

The provider connects to the region of your workspace: `eu`, `us` or `au`. The default is `eu`. Set the
region in the `region` attribute of the provider block, or in the `QUALITY_REGION` environment variable:

```sh
export QUALITY_REGION=us
```

If the provider block and the environment variable both set a region, the provider block wins.

## Write the configuration

Create a directory with a file `main.tf`:

```terraform
terraform {
  required_providers {
    quality = {
      source  = "getsynq/quality"
      version = "~> 0.1"
    }
  }
}

# The client credentials come from QUALITY_CLIENT_ID and QUALITY_CLIENT_SECRET.
provider "quality" {
  region = "eu"
}

# A user of the workspace. The data source fails if the email has no user.
data "quality_user" "alice" {
  email = "alice@example.com"
}

# An owner with two contacts. An alert about the assets of the owner goes to
# each contact.
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = [data.quality_user.alice.email] } },
  ]
}

# The assets with the annotation "team" and the value "finance" belong to the
# owner. Alerts of the severity error or fatal go to the contacts of the owner.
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

The configuration has these parts:

- The `required_providers` block tells OpenTofu to install the provider `getsynq/quality`. The
  constraint `~> 0.1` allows each release from 0.1 up to 1.0, and not 1.0. The
  [upgrading guide](upgrading) tells how to change it.
- The `provider` block selects the region.
- The `quality_user` data source finds a user of the workspace by email. Change the email to the email
  of a user of your workspace.
- The `quality_owner` resource is the owner. Change the Slack channel to a channel of your workspace.
- The `quality_ownership` resource gives to the owner the assets with the annotation `team` and the
  value `finance`. The `resolver_ql` attribute selects the assets. The
  [asset selection guide](asset-selection) tells how to write a selection.

## Apply the configuration

1. Run `tofu init`. OpenTofu downloads the provider.
2. Run `tofu plan`. The plan shows one owner and one ownership to create.
3. Run `tofu apply`. Type `yes` to confirm.
4. Open the owner in the Coalesce Quality app. The app shows the owner, its contacts and its assets.
5. Run `tofu plan` again. The plan shows no changes.

With Terraform, use `terraform` in place of `tofu` in each command.

If the API refuses a value, the plan or the apply shows an error. The error names the attribute and
gives the message of the API. Fix the value, then run the plan again.

## Next steps

- To manage objects that you created in the app, read [Importing objects](importing).
- If people also edit the objects in the app, or another tool writes them, read
  [Working with other tools](working-with-other-tools).
- To select assets by folder, connection, annotation or lineage, read [Asset selection](asset-selection).
