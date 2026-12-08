---
page_title: "Upgrading the provider"
description: |-
  Version constraints, how to upgrade the provider, and what the error "does not support ... any more" means.
---

# Upgrading the provider

## Version constraints

Set a version constraint for the provider in `required_providers`:

```terraform
terraform {
  required_providers {
    quality = {
      source = "getsynq/quality"
      # Any 0.x release from 0.1 on. A 1.0 release needs a change here.
      version = "~> 0.1"
    }
  }
}
```

| Constraint | Allows |
|---|---|
| `~> 0.1` | Each release from 0.1 up to 1.0, and not 1.0. |
| `~> 0.1.0` | The patch releases of 0.1 only. |
| `0.1.2` | Only the release 0.1.2. |

`tofu init` writes the selected version to the dependency lock file `.terraform.lock.hcl`. Commit this
file. Then each person and each pipeline uses the same version, also when a new release is available.

Before 1.0, a minor release, for example 0.2, can change an attribute. Read the release notes before you
allow a new minor release.

## Upgrade

1. Read the release notes of each release between your version and the new version.
2. If the new version is outside the constraint, change the constraint in `required_providers`.
3. Run `tofu init -upgrade`. OpenTofu downloads the new version and updates `.terraform.lock.hcl`.
4. Run `tofu plan`. A new release should not change your objects. If the plan shows changes, read the
   release notes again before you apply.
5. Commit `.terraform.lock.hcl` and the configuration.

With Terraform, run `terraform init -upgrade`.

## The error "does not support ... any more"

An error such as this one tells you to upgrade the provider:

```text
The Coalesce Quality API does not support /synq.owners.v1.OwnersService/UpsertOwner any more.
Upgrade the provider to the latest version: change the version constraint in required_providers
and run `tofu init -upgrade` or `terraform init -upgrade`.
```

The provider calls the API of Coalesce Quality. The API removes an old call only after a provider
release that does not use it. If the API does not know a call of the provider, the provider version is
too old. Your configuration and your objects are not the cause.

To fix the error:

1. Change the version constraint so that it allows the latest release.
2. Run `tofu init -upgrade`.
3. Run the plan again.

## An old provider and new API rules

The API checks the values of the configuration, for example the length of a title or the values of an
enum. The provider does not copy these rules. So:

- If the API allows a new value, an old provider sends it. For example, a new enum value works before
  the provider documentation lists it.
- If the API refuses a value, the plan or the apply shows the error of the API. The error names the
  attribute and the rule.

You do not have to upgrade the provider for a change of the rules. Upgrade it for new resources, new
attributes and fixes.
