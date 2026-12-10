---
page_title: "Importing objects"
description: |-
  Bring existing owners, ownerships, data products, users, domain members and integrations in Coalesce Quality under OpenTofu management.
---

# Importing objects

Importing adds an object that already exists in Coalesce Quality to your state, so that OpenTofu
manages it from then on. Use it for objects that people created in the app or that an API client
created.

The import itself does not change the object. The first apply after the import writes your
configuration to it.

## Import ids

| Resource | Import id | Example |
|---|---|---|
| `quality_owner` | The UUID of the owner. | `5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11` |
| `quality_ownership` | The UUID of the ownership. | `3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172` |
| `quality_data_product` | The UUID of the data product. | `9d1e2f30-4b5c-4d6e-8f70-81a2b3c4d5e6` |
| `quality_domain` | The UUID of the domain. | `8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01` |
| `quality_alert` | The `fqn` of the alert. | `finance.issues` |
| `quality_user` | The email of the user. | `alice@example.com` |
| `quality_domain_member` | The domain UUID and the user UUID, as `<domain_id>/<user_id>`. | `8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01/1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed` |
| `quality_integration` | The UUID of the integration. The first apply after the import sends each configured secret. | `2c4e6a80-1b3d-4f5a-8c7e-9d0f1a2b3c4d` |

You can copy the UUID of an object from the app or read it through the API. After you import a
`quality_user` by email, its `id` attribute holds the user's UUID, not the email.

## Import with `import` blocks

`import` blocks need OpenTofu 1.6 or later, or Terraform 1.5 or later. Because an `import` block is part
of the configuration, it shows up in code review.

```terraform
# Each import block maps a resource address in your configuration to the id
# of an object in Coalesce Quality.
import {
  to = quality_owner.finance
  id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11"
}

import {
  to = quality_ownership.finance_marts
  id = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172"
}

import {
  to = quality_data_product.finance
  id = "9d1e2f30-4b5c-4d6e-8f70-81a2b3c4d5e6"
}

# A workspace user is imported by email.
import {
  to = quality_user.alice
  id = "alice@example.com"
}

# A domain member is imported by the domain UUID and the user UUID, separated
# by a slash.
import {
  to = quality_domain_member.alice_finance
  id = "8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01/1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed"
}
```

1. Write an `import` block for each object.
2. Write the `resource` block for each object. To have OpenTofu write the resource blocks for you, see
   the next section.
3. Run `tofu plan`. The plan shows each import and the changes that the apply will make after it.
4. Adjust the configuration to match the object until the plan shows only the changes you expect.
5. Run `tofu apply`.
6. Remove the `import` blocks. They have no effect once the import is done.

## Generate the configuration

OpenTofu and Terraform can write the `resource` blocks for your import targets:

```sh
tofu plan -generate-config-out=generated.tf
```

1. Write the `import` blocks without matching `resource` blocks.
2. Run the command. It writes `generated.tf` with one `resource` block for each import target.
3. Review `generated.tf`. Move the blocks into the files where you keep them, and replace hard-coded ids
   with references, for example `owner_id = quality_owner.finance.id`.
4. Run `tofu plan`, then `tofu apply`.

The generated blocks set every attribute that the object has. Remove the attributes you do not want to
manage. For Optional and Computed attributes, such as the fields of the `alert` block of an ownership,
the provider then keeps the value stored in the app. See
[Working with other tools](working-with-other-tools) for more about these attributes.

## Import with the `tofu import` command

The `tofu import` command imports a single object without an `import` block:

```sh
tofu import quality_owner.finance 5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11
```

Write the `resource` block first. The command writes the object to the state right away, without a plan.

## The first plan after an import

After you import an owner, an ownership or a data product, the next plan shows one in-place update:

```text
  + config_namespace = "opentofu"
```

This is OpenTofu adopting the object. The config namespace records which tool manages an object. The
provider sends `opentofu` with every create and update, so the app and other tools know that OpenTofu
manages the object. The first apply stores the namespace along with the rest of your configuration, and
the plan after that shows no changes. If the object already has the namespace `opentofu`, for example
after a `tofu state rm`, the plan does not show this update.

`quality_user` and `quality_domain_member` have no config namespace, so their plans never show it.

If a `resolver_ql` in your configuration is written differently from the text that the API stores, the
first plan can also show a change to `resolver_ql`. In that case the plan also shows the warning "The
resolver_ql has another form than the stored text", together with the stored text. The apply writes the
same selection, and the next plan shows no changes. To keep the change out of the first plan, copy the
stored text into your configuration. Configuration written by `-generate-config-out` (see
[Generate the configuration](#generate-the-configuration)) already uses the stored text.

If the plan shows any other changes, your configuration does not match the object, and the apply will
change the object to match the configuration. If that is not what you want, update the configuration
first.

## Objects that the provider does not import

### Objects managed by another tool

If an object has a config namespace that is neither empty nor `opentofu`, another tool manages it. For
example, `synqcli` manages objects under its own namespace. The import works, but the plan fails with an
error like this:

```text
Error: Cannot update the owner: another tool manages it
```

The error names the namespace of the other tool. Only one tool can manage an object. To move the object
to OpenTofu, take it over: set `expected_config_namespace` to that namespace in the `resource` block.

```terraform
import {
  to = quality_owner.finance
  id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11"
}

resource "quality_owner" "finance" {
  title                     = "Finance"
  expected_config_namespace = "team-finance"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}
```

1. Run `tofu plan`. The plan shows an update that sets `config_namespace` to `opentofu`.
2. Run `tofu apply`. The object moves to OpenTofu. It keeps its `id`, its history and its links.
3. Remove the object from the configuration of the other tool. For `synqcli`, remove it from the file.
   The next `synqcli deploy` does not delete it, because the object is no longer in its namespace.

Do the steps in this order. If you remove the object from a `synqcli` file before the take over, the next
`synqcli deploy` deletes the object.

The apply fails if the stored namespace is not the one in `expected_config_namespace`, for example if a
third tool took the object in the meantime. The take over also works for the namespace `app`, which
marks an object that someone detached from its configuration in the app. An alert of a
configuration-as-code deploy with no namespace has the empty namespace: set
`expected_config_namespace = ""`.

The provider sends `expected_config_namespace` only while another namespace is stored. You can keep it
in the configuration after the take over, or remove it. If you remove it, the next plan shows an update of
that attribute only.

If OpenTofu should not manage the object, remove the `import` block and the `resource` block.

### Objects synced from an integration

Some integrations sync objects into Coalesce Quality, for example the owners and data products of a
data catalog. The source of these objects is the integration rather than the app or the API, so the
provider does not import or update them. Change such objects in the system they come from.

### Ownerships whose owner another tool manages

An ownership has no config namespace of its own and falls under the namespace of its owner. The provider
does not import an ownership whose owner is managed by another tool. Take the owner over first, as
described in [Objects managed by another tool](#objects-managed-by-another-tool). The take over of the
owner also moves its ownerships. Then import the ownerships.

To take over an owner and its ownerships, use two applies:

1. Take over the owner. Do not add the `import` blocks of its ownerships yet. If the state already holds
   ownerships of this owner, apply only the owner, with `tofu apply -target=quality_owner.finance`.
2. Add the `import` blocks and the `resource` blocks of the ownerships, and apply again.

## Stop managing an object

To stop managing an object with OpenTofu but keep it in Coalesce Quality:

1. Run `tofu state rm` with the resource address, for example `tofu state rm quality_owner.finance`.
2. Remove the `resource` block from the configuration.

The object stays in the workspace with the config namespace `opentofu`, and people can still edit it in
the app.
