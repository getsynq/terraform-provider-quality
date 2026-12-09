---
page_title: "Importing objects"
description: |-
  Bring owners, ownerships, data products, users, domain members and integrations that exist in Coalesce Quality under the management of OpenTofu.
---

# Importing objects

An import adds an object that exists in Coalesce Quality to the state. After the import, OpenTofu
manages the object. Use an import for objects that people created in the app, or that an API client
created.

An import does not change the object. The first apply after the import writes the configuration to it.

## The import id of each resource

| Resource | Import id | Example |
|---|---|---|
| `quality_owner` | The UUID of the owner. | `5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11` |
| `quality_ownership` | The UUID of the ownership. | `3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172` |
| `quality_data_product` | The UUID of the data product. | `9d1e2f30-4b5c-4d6e-8f70-81a2b3c4d5e6` |
| `quality_domain` | The UUID of the domain. | `8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01` |
| `quality_alert` | The `fqn` of the alert. | `finance.issues` |
| `quality_user` | The email of the user. | `alice@example.com` |
| `quality_domain_member` | The UUID of the domain and the UUID of the user, as `<domain_id>/<user_id>`. | `8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01/1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed` |
| `quality_integration` | The UUID of the integration. The first apply after the import sends each configured secret. | `2c4e6a80-1b3d-4f5a-8c7e-9d0f1a2b3c4d` |

Copy the UUID of an object from the app, or read it with the API. After the import of a `quality_user`, the `id` attribute is the UUID of the user, not the email.

## Import with import blocks

Use `import` blocks with OpenTofu 1.6 or later, or with Terraform 1.5 or later. An `import` block is
part of the configuration, so a review of the code shows it.

```terraform
# Each import block names the address in the configuration and the id of the
# object in Coalesce Quality.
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

# A workspace user takes the email.
import {
  to = quality_user.alice
  id = "alice@example.com"
}

# A domain member takes the domain UUID and the user UUID, with a slash
# between them.
import {
  to = quality_domain_member.alice_finance
  id = "8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01/1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed"
}
```

1. Write an `import` block for each object.
2. Write the `resource` block of each object. To let OpenTofu write the resource blocks, see the next
   section.
3. Run `tofu plan`. The plan shows each import, and the changes that the apply makes after the import.
4. Make the configuration match the object, until the plan shows only the expected changes.
5. Run `tofu apply`.
6. Remove the `import` blocks. They have no effect after the import.

## Generate the configuration

OpenTofu and Terraform can write the `resource` blocks of the import targets:

```sh
tofu plan -generate-config-out=generated.tf
```

1. Write the `import` blocks, with no `resource` blocks for them.
2. Run the command. It writes `generated.tf` with one `resource` block for each import target.
3. Read `generated.tf`. Move the blocks to the files where you keep them, and replace fixed ids with
   references, for example `owner_id = quality_owner.finance.id`.
4. Run `tofu plan`, then `tofu apply`.

The generated blocks set each attribute that the object has. Remove an attribute that you do not want
to manage. For the attributes that are Optional and Computed, for example the fields of the `alert` of
an ownership, the provider then keeps the value that the app stores. The
[guide about other tools](working-with-other-tools) tells more about these attributes.

## Import with the import command

The `tofu import` command imports one object. It does not need an `import` block:

```sh
tofu import quality_owner.finance 5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11
```

Write the `resource` block first. The command writes the object to the state immediately, with no plan.

## The plan after the import

The plan after an import of an owner, an ownership or a data product shows one update:

```text
  + config_namespace = "opentofu"
```

This is the adoption of the object. The config namespace tells which tool manages an object. The
provider writes `opentofu` on each write, so that other tools and the app know that OpenTofu manages
the object. The apply writes the namespace together with the configuration. The plan after that apply
shows no changes. If the object has the namespace `opentofu` already, for example after a
`tofu state rm`, the plan shows no adoption.

`quality_user` and `quality_domain_member` have no config namespace, so their plan shows no adoption.

If a `resolver_ql` is not in the form that the API stores, the first plan can also show a change of
`resolver_ql`. The plan then shows the warning "The resolver_ql has another form than the stored text",
with the stored text. The apply writes the same selection, and the next plan shows no changes. To
remove the change from the first plan, put the stored text in the configuration. A configuration from
§ Generate the configuration has the stored text already.

If the plan shows other changes, the configuration does not match the object. The apply changes the
object to match the configuration. If that is not what you want, change the configuration first.

## Objects that the provider does not import

### An object that another tool manages

If the config namespace of an object is not empty and not `opentofu`, another tool manages the object.
For example, `synqcli` manages objects with its own namespace. The provider does not import such an
object. The plan fails with an error such as:

```text
Error: Cannot import the owner: another tool manages it
```

The error names the namespace of the other tool. One object has one tool. To move the object to
OpenTofu, do one of these:

- Remove the object from the tool that the error names, so that its config namespace is empty. Then
  import it again.
- Create a new object with OpenTofu. Then delete the old object with the other tool.

If OpenTofu must not manage the object, remove the `import` block and the `resource` block.

### An object that comes from an integration

An integration syncs some objects into Coalesce Quality, for example the owners and the data products of a data
catalog. Their source is that integration, not the app or the API. The provider does not import or update them. Change such an
object in the system that it comes from.

### An ownership of an owner of another tool

An ownership has no config namespace of its own. The namespace of its owner covers it. The provider
does not import an ownership whose owner another tool manages. Import the owner first, or move it to
OpenTofu as the section above tells.

## Stop managing an object

To stop managing an object with OpenTofu and keep it in Coalesce Quality:

1. Run `tofu state rm` with the address of the resource, for example `tofu state rm quality_owner.finance`.
2. Remove the `resource` block from the configuration.

The object stays in the workspace with the config namespace `opentofu`. The app can still edit it.
