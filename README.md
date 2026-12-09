# Coalesce Quality provider for OpenTofu and Terraform

Use this provider to manage Coalesce Quality owners, ownerships, data products, domains, alerts,
integrations and workspace users as code. It talks to the Coalesce Quality public API.

The provider is still in development. See `PLAN.md` for the state of each resource.

The documentation is published on the
[OpenTofu registry](https://search.opentofu.org/provider/getsynq/quality/latest) and the
[Terraform registry](https://registry.terraform.io/providers/getsynq/quality/latest/docs).

## Guides

- [Getting started](docs/guides/getting-started.md): create an API client and your first owner.
- [Importing objects](docs/guides/importing.md): bring objects that already exist in the app under management.
- [Working with other tools](docs/guides/working-with-other-tools.md): changes made in the app, the config namespace and concurrent changes.
- [Asset selection](docs/guides/asset-selection.md): choose which assets an ownership or a data product covers.
- [Integrations and their secrets](docs/guides/integrations.md): manage a warehouse connection and rotate its secrets.
- [Upgrading the provider](docs/guides/upgrading.md): version constraints and how to upgrade.

## Installation

Add the provider to `required_providers` and run `tofu init` or `terraform init`.

```hcl
terraform {
  required_providers {
    quality = {
      source  = "getsynq/quality"
      version = "~> 0.1"
    }
  }
}

provider "quality" {
  region = "eu" # eu, us or au
}
```

## Authentication

The provider authenticates with the client credentials of a Coalesce Quality API client. Create an
API client in the Coalesce Quality app and give it the scopes listed in [Scopes](#scopes). The
[API documentation](https://docs.synq.io/api-reference/getting-started) explains how to create an API client. Then set these environment variables:

```sh
export QUALITY_CLIENT_ID=...
export QUALITY_CLIENT_SECRET=...
```

All provider block arguments are optional:

| Attribute | Environment variable | Meaning |
|---|---|---|
| `client_id` | `QUALITY_CLIENT_ID` | The client ID of the API client. |
| `client_secret` | `QUALITY_CLIENT_SECRET` | The client secret of the API client. This value is sensitive. |
| `region` | `QUALITY_REGION` | The region: `eu`, `us` or `au`. Defaults to `eu`. |
| `endpoint` | `QUALITY_API_ENDPOINT` | The API endpoint as `host:port`. Overrides `region`. |

Don't put `client_secret` in your configuration. Set the environment variable instead, or read the
secret from a secret store data source.

The provider picks the API endpoint in this order:

1. The `endpoint` or `region` argument in the provider block.
2. The `QUALITY_API_ENDPOINT` or `QUALITY_REGION` environment variable.
3. The `eu` region.

## Scopes

The API client needs the scopes of every resource and data source in your configuration. An `_EDIT`
scope includes the matching `_READ` scope, so for resources that write, the table lists only the
`_EDIT` scope.

| Resource or data source | Scopes |
|---|---|
| `quality_owner` | `SCOPE_OWNERS_EDIT` |
| `quality_ownership` | `SCOPE_OWNERSHIP_EDIT`, `SCOPE_OWNERS_READ`, `SCOPE_ENTITY_READ`. If an ownership sets `dataproduct_id`, also `SCOPE_DATAPRODUCT_READ`. |
| `quality_data_product` | `SCOPE_DATAPRODUCT_EDIT`, `SCOPE_ENTITY_READ` |
| `quality_domain` | `SCOPE_DOMAIN_EDIT`, `SCOPE_ENTITY_READ` |
| `quality_alert` | `SCOPE_ALERTS_EDIT`, `SCOPE_ENTITY_READ` |
| `quality_user` (resource) | `SCOPE_USER_EDIT` |
| `quality_user` (data source) | `SCOPE_USER_READ` |
| `quality_domain_member` | `SCOPE_USER_ASSIGN`, `SCOPE_USER_READ` |
| `quality_integration` | `SCOPE_INTEGRATION_EDIT` |
| `quality_entity` (data source) | `SCOPE_ENTITY_READ` |
| `quality_entities` (data source) | `SCOPE_ENTITY_READ` |
| `quality_folder` (data source) | `SCOPE_ENTITY_READ` |
| `quality_connection` (data source) | `SCOPE_INTEGRATION_READ` |

`quality_ownership`, `quality_data_product`, `quality_domain` and `quality_alert` need
`SCOPE_ENTITY_READ` because the provider uses the API to compare two `resolver_ql` queries. During
plan, the provider also sends each `resolver_ql` to the API and shows a warning if the query selects
no assets. Without `SCOPE_ENTITY_READ`, the plan skips this check.

## Development

The provider is written in Go. `AGENTS.md` describes the design rules and `PLAN.md` holds the work plan.

| Command | Action |
|---|---|
| `make build` | Builds the provider. |
| `make vet` | Runs `go vet`. |
| `make test` | Runs the unit tests against an in-process fake of the API. Some tests need `tofu` or `terraform` in `PATH`. |
| `make generate` | Generates the resource schemas from the pinned public protos, then the docs. |
| `make docs` | Generates only the registry docs in `docs/`. |
| `make testacc` | Runs the acceptance tests against a real workspace. |

`make testacc` creates real objects in the workspace and deletes them when it finishes. It needs
these environment variables:

- `QUALITY_CLIENT_ID` and `QUALITY_CLIENT_SECRET` for an API client in a test workspace.
- `QUALITY_REGION` or `QUALITY_API_ENDPOINT`.
- `QUALITY_TEST_USER_EMAIL`, `QUALITY_TEST_SQL_FQN`, `QUALITY_TEST_FOLDER_FULL_NAME` and
  `QUALITY_TEST_CONNECTION_TITLE`. Tests that need a variable that is not set are skipped.
  `QUALITY_TEST_FOLDER_FULL_NAME` is a JSON list of folder names, for example `["snowflake-prod", "ANALYTICS", "FINANCE"]`. The folder and the integration must contain assets.

To use a local build with OpenTofu, add a `dev_overrides` block to your CLI configuration:

```hcl
provider_installation {
  dev_overrides {
    "getsynq/quality" = "/path/to/your/go/bin"
  }
  direct {}
}
```

Then run `go install .`. See `CONTRIBUTING.md` for how to submit a change.
