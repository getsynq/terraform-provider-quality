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
      # Any 0.x release from 0.1 onward. To use 1.0, change this constraint.
      version = "~> 0.1"
    }
  }
}
```

| Constraint | Allows |
|---|---|
| `~> 0.1` | Any release from 0.1 up to, but not including, 1.0. |
| `~> 0.1.0` | Patch releases of 0.1 only. |
| `0.1.2` | Release 0.1.2 only. |

`tofu init` records the selected version in the dependency lock file `.terraform.lock.hcl`. Commit this
file so that everyone on your team and every pipeline uses the same version, even after a new release
comes out.

Before 1.0, a minor release such as 0.2 can change attributes. Read the release notes before you allow
a new minor release.

## Upgrade

1. Read the release notes for every release between your current version and the new one.
2. If the new version is outside your constraint, update the constraint in `required_providers`.
3. Run `tofu init -upgrade`. OpenTofu downloads the new version and updates `.terraform.lock.hcl`.
4. Run `tofu plan`. A new release should not change your objects. If the plan shows changes, check the
   release notes again before you apply.
5. Commit `.terraform.lock.hcl` and the configuration.

With Terraform, run `terraform init -upgrade`.

## The error "does not support ... any more"

An error like this one means that you need to upgrade the provider:

```text
The Coalesce Quality API does not support OwnersService/UpsertOwner any more.
Upgrade the provider to the latest version: change the version constraint in required_providers
and run `tofu init -upgrade` or `terraform init -upgrade`.
```

The provider calls the Coalesce Quality API, and the API removes an old call only after a provider
release that no longer uses it. If the API does not recognize a call from the provider, your provider
version is too old. Your configuration and your objects are not the cause.

To fix the error:

1. Change the version constraint so that it allows the latest release.
2. Run `tofu init -upgrade`.
3. Run the plan again.

## Older provider versions and new API rules

The API validates the values in your configuration, for example the length of a title or the allowed
values of an enum. The provider does not duplicate these rules, which means:

- If the API starts to accept a new value, an older provider sends it as is. For example, a new enum
  value works before the provider documentation lists it.
- If the API rejects a value, the plan or the apply shows the API error, which names the attribute and
  the rule.

You do not need to upgrade the provider when the API rules change. Upgrade it to get new resources, new
attributes and fixes.
