# Coalesce Quality provider for OpenTofu and Terraform

This provider manages Coalesce Quality owners, ownerships, data products, domains, alerts and
workspace users. It uses the Coalesce Quality public API.

The provider is in development. `PLAN.md` shows the state of each resource.

The registry docs are on the
[OpenTofu registry](https://search.opentofu.org/provider/getsynq/quality/latest) and on the
[Terraform registry](https://registry.terraform.io/providers/getsynq/quality/latest/docs).

## Guides

- [Getting started](docs/guides/getting-started.md): create an API client and a first owner.
- [Importing objects](docs/guides/importing.md): manage objects that exist in the app.
- [Working with other tools](docs/guides/working-with-other-tools.md): edits in the app, the config namespace and concurrent edits.
- [Asset selection](docs/guides/asset-selection.md): select the assets of an ownership or a data product.
- [Integrations and their secrets](docs/guides/integrations.md): manage a warehouse connection and rotate its secrets.
- [Upgrading the provider](docs/guides/upgrading.md): version constraints and upgrades.

## Install

Add the provider to `required_providers`, then run `tofu init` or `terraform init`.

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

The provider uses the client credentials of a Coalesce Quality API client. Create an API client in
the Coalesce Quality app, and give it the scopes in the Scopes section. The
[API documentation](https://docs.synq.io/api-reference/getting-started) tells how to create an API client. Then set these environment variables:

```sh
export QUALITY_CLIENT_ID=...
export QUALITY_CLIENT_SECRET=...
```

The provider block has these attributes. All of them are optional.

| Attribute | Environment variable | Meaning |
|---|---|---|
| `client_id` | `QUALITY_CLIENT_ID` | The client ID of the API client. |
| `client_secret` | `QUALITY_CLIENT_SECRET` | The client secret of the API client. It is sensitive. |
| `region` | `QUALITY_REGION` | The region: `eu`, `us` or `au`. The default is `eu`. |
| `endpoint` | `QUALITY_API_ENDPOINT` | The API endpoint as `host:port`. It overrides `region`. |

Do not write `client_secret` in the configuration. Use the environment variable, or read the secret
from a secret store data source.

The provider selects the API in this order:

1. The `endpoint` or `region` attribute of the provider block.
2. The `QUALITY_API_ENDPOINT` or `QUALITY_REGION` environment variable.
3. The `eu` region.

## Scopes

The API client must have the scopes of each resource and data source that the configuration uses.
An `_EDIT` scope includes its `_READ` scope, so the table lists only the `_EDIT` scope where a resource writes.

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

`quality_ownership`, `quality_data_product`, `quality_domain` and `quality_alert` need `SCOPE_ENTITY_READ` because the provider compares
two `resolver_ql` texts through the API. The plan also sends each `resolver_ql` to the API and shows a
warning if it selects no asset. Without `SCOPE_ENTITY_READ`, the plan does not do this check.

## Development

The provider is written in Go. `AGENTS.md` has the design rules and `PLAN.md` has the work plan.

| Command | Action |
|---|---|
| `make build` | Builds the provider. |
| `make vet` | Runs `go vet`. |
| `make test` | Runs the unit tests against an in-process fake of the API. Some tests need `tofu` or `terraform` in `PATH`. |
| `make generate` | Generates the resource schemas from the pinned public protos, then the docs. |
| `make docs` | Generates the registry docs in `docs/` only. |
| `make testacc` | Runs the acceptance tests against a real workspace. |

`make testacc` creates real objects in the workspace and deletes them at the end. It needs these
environment variables:

- `QUALITY_CLIENT_ID` and `QUALITY_CLIENT_SECRET` of an API client of a test workspace.
- `QUALITY_REGION` or `QUALITY_API_ENDPOINT`.
- `QUALITY_TEST_USER_EMAIL`, `QUALITY_TEST_SQL_FQN`, `QUALITY_TEST_DOMAIN_ID`,
  `QUALITY_TEST_FOLDER_FULL_NAME` and `QUALITY_TEST_CONNECTION_TITLE`. If one of them is not set, the
  tests that need it are skipped. `QUALITY_TEST_FOLDER_FULL_NAME` is a JSON list of folder names, for
  example `["snowflake-prod", "ANALYTICS", "FINANCE"]`. The folder and the integration must have assets.

To use a local build in OpenTofu, add a `dev_overrides` block to the CLI configuration:

```hcl
provider_installation {
  dev_overrides {
    "getsynq/quality" = "/path/to/your/go/bin"
  }
  direct {}
}
```

Then run `go install .`. `CONTRIBUTING.md` tells how to send a change.
