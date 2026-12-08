# Coalesce Quality provider for OpenTofu and Terraform

This provider manages Coalesce Quality owners, ownerships, data products, domains, alerts and
workspace users. It uses the Coalesce Quality public API.

The provider is in development. `PLAN.md` shows the state of each resource.

## Authentication

The provider uses the client credentials of an API client. Set these environment variables:

```sh
export QUALITY_CLIENT_ID=...
export QUALITY_CLIENT_SECRET=...
```

```hcl
provider "quality" {
  region = "eu" # eu, us or au
}
```

## Development

See `AGENTS.md`.
