---
page_title: "Working with other tools"
description: |-
  How the provider shares objects with the app and with other tools: the config namespace, edits in the app, values that the app keeps, and concurrent edits.
---

# Working with other tools

People edit objects in the Coalesce Quality app. Other tools, for example `synqcli`, also write
objects through the API. This guide tells how the provider works together with them.

## One tool for each object

Each owner, data product, domain and alert has a config namespace. The config namespace tells which tool
manages the object. The provider uses the namespace `opentofu`.

- Each write of the provider sends `config_namespace = "opentofu"`. The first write stores it on the
  object.
- The API refuses a write of a tool that sends another namespace. So two tools do not overwrite the
  changes of each other.
- An ownership has no config namespace of its own. The namespace of its owner covers it.
- An alert can have the empty namespace `""`. A configuration-as-code deploy that declares no namespace
  stores it. The provider does not import, update or delete such an alert. Only an alert with no
  namespace is free.
- `quality_user` and `quality_domain_member` have no config namespace. The app and each tool can change
  them.

The `config_namespace` attribute of each resource shows the stored namespace. You cannot set it.

If another tool takes an object after OpenTofu created it, the namespace of the object changes. The
next update or delete of the object then fails with an error such as:

```text
Error: Cannot update the owner: another tool manages it
```

Decide which tool manages the object:

- To keep the object in the other tool, stop managing it with OpenTofu. Run `tofu state rm` with the
  address of the resource, and remove the `resource` block. Nothing is deleted.
- To manage the object with OpenTofu again, remove it from the other tool, so that its namespace is
  empty. Then import it again, as the [importing guide](importing) tells.

The namespace `app` is for an object that a person detached from its configuration in the app. The
provider does not update or delete such an object either.

## Edits in the app

A person can edit an object of OpenTofu in the app. The app keeps the namespace `opentofu`, so the
object stays under the management of OpenTofu.

1. A person changes an attribute in the app, for example the title of an owner.
2. The next `tofu plan` reads the object. It shows the change of the person as a change outside of
   OpenTofu, and an update that sets the value of the configuration again.
3. The next `tofu apply` writes the value of the configuration. The change of the person is gone.

If the change in the app is correct, copy it into the configuration before the next apply.

To see the changes outside of OpenTofu, with no changes to the objects, run `tofu plan -refresh-only`.

## Values that the app keeps

Some attributes are Optional and Computed. If the configuration does not set such an attribute, the
provider keeps the value that the app stores. A change in the app then shows no change in the plan.

| Resource | Attributes |
|---|---|
| `quality_ownership` | `alert` and each of its fields: `severities`, `notify_upstream`, `ongoing`, `allow_sql_test_audit_link`, `is_disabled` |
| `quality_data_product` | `definition`, `priority` |
| `quality_domain` | `definition` |
| `quality_alert` | `is_disabled` |

Use these attributes to share an object between a platform team and the people who use the app. For
example, the platform team sets the selection and the severities of an ownership. The owner turns the
alerts off for some time in the app, with `is_disabled`:

```terraform
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

# The configuration sets only "severities" in "alert". The other alert fields,
# for example "is_disabled", keep the value that a person sets in the app.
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

If the configuration sets an attribute, OpenTofu manages it, and the next apply reverts a change in the
app.

The `description` and the `folder` of a `quality_data_product` are different. If the configuration does
not set them, the provider clears them. The same is true for the `description` and the `parent_id` of a
`quality_domain`. A domain with no `parent_id` is a top-level domain.

The `roles` of a `quality_user` are the full set of roles. A role that a person adds in the app shows as
a change in the next plan, and the apply removes it.

## Concurrent edits

Each object has an `etag`. The `etag` changes on each write. The provider sends the `etag` of the last
read with each update and each delete. If the object changed after that read, the API refuses the write
with the code `ABORTED`, and the apply fails. The provider does not write over a change that it did not
read.

This occurs if a person or a tool changes the object between the plan and the apply. It also occurs if
you apply a saved plan file after the object changed.

To continue:

1. Run `tofu plan` again. The refresh reads the new `etag` and the change of the other person.
2. Read the plan. Make sure that the apply does not revert a change that you want to keep.
3. Run `tofu apply`.

Do not run the plan with `-refresh=false` after this error. The plan then uses the old `etag` again.
