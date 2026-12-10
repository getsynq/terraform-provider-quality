---
page_title: "Working with other tools"
description: |-
  How the provider shares objects with the app and with other tools: the config namespace, edits in the app, values that the app keeps, and concurrent edits.
---

# Working with other tools

People edit objects in the Coalesce Quality app, and other tools, such as `synqcli`, also write objects
through the API. This guide explains how the provider works alongside them.

## One tool for each object

Each owner, data product, domain and alert has a config namespace, which records the tool that manages
the object. The provider uses the namespace `opentofu`.

- The provider sends `config_namespace = "opentofu"` with every write. The first write stores it on the
  object.
- The API rejects a write from a tool that sends a different namespace, so two tools cannot overwrite
  each other's changes.
- An ownership has no config namespace of its own and falls under the namespace of its owner.
- An alert can have the empty namespace `""`, which a configuration-as-code deploy that declares no
  namespace stores. The provider does not import, update or delete such an alert. The provider adopts only an
  alert that has no namespace at all.
- `quality_user` and `quality_domain_member` have no config namespace. The app and any tool can change
  them.

The read-only `config_namespace` attribute of each resource shows the stored namespace.

If another tool takes over an object after OpenTofu created it, the namespace of the object changes, and
the next update or delete of that object fails with an error like this:

```text
Error: Cannot update the owner: another tool manages it
```

Decide which tool should manage the object:

- To leave the object with the other tool, stop managing it with OpenTofu: run `tofu state rm` with the
  resource address and remove the `resource` block. This does not delete anything.
- To manage the object with OpenTofu again, take it over: set `expected_config_namespace` to the
  namespace in the error, and apply. Then remove the object from the configuration of the other tool.
  See [Objects managed by another tool](importing#objects-managed-by-another-tool).

Do not remove an object from a `synqcli` file to free it. The next `synqcli deploy` deletes the object.
Take it over with OpenTofu first. After the take over, the object is no longer in the `synqcli`
namespace, so `synqcli` does not delete it.

The namespace `app` marks an object that someone detached from its configuration in the app. The
provider does not update or delete such objects either, but it can take them over with
`expected_config_namespace = "app"`.

To move an object from OpenTofu to `synqcli`, add it to the `synqcli` file with its `id:` and
`take_over_from: opentofu`, and deploy. A deploy with `--auto-confirm` also needs `--allow-take-over`. Then run `tofu state rm` with the resource address and remove the `resource`
block.

## Edits in the app

People can edit an object that OpenTofu manages in the app. The app keeps the namespace `opentofu`, so
the object stays under OpenTofu management. This is what happens:

1. Someone changes an attribute in the app, for example the title of an owner.
2. The next `tofu plan` refreshes the object. It reports the edit as a change made outside of OpenTofu
   and plans an update that restores the configured value.
3. The next `tofu apply` writes the configured value, and the edit from the app is lost.

If the edit in the app is correct, copy it into your configuration before the next apply.

To see drift without planning any changes to your objects, run `tofu plan -refresh-only`.

## Values that the app keeps

Some attributes are Optional and Computed. If your configuration does not set one of them, the provider
keeps the value stored in the app, and a change in the app does not show up in the plan.

| Resource | Attributes |
|---|---|
| `quality_ownership` | `alert` and each of its fields: `severities`, `notify_upstream`, `ongoing`, `allow_sql_test_audit_link`, `is_disabled` |
| `quality_data_product` | `definition`, `priority` |
| `quality_domain` | `definition` |
| `quality_alert` | `is_disabled` |

These attributes let a platform team and the people who use the app share an object. For example, the
platform team sets the selection and the severities of an ownership, and the owner can temporarily turn
off the alerts in the app with `is_disabled`:

```terraform
resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
  ]
}

# The configuration sets only "severities" in "alert". Other alert fields,
# such as "is_disabled", keep whatever value someone sets in the app.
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

Once your configuration sets one of these attributes, OpenTofu manages it, and the next apply reverts
any change made in the app.

The `description` and `folder` of `quality_data_product` behave differently: if your configuration does
not set them, the provider clears them. The same applies to the `description` and `parent_id` of
`quality_domain`. A domain without a `parent_id` is a top-level domain.

The `roles` of `quality_user` is the complete set of roles. A role that someone adds in the app shows up
as a change in the next plan, and the apply removes it.

## Concurrent edits

Every object has an `etag` that changes with each write. The provider sends the `etag` from its last
read with every update and delete. If the object changed since that read, the API rejects the write with
the code `ABORTED` and the apply fails. This way the provider never overwrites a change that it has not
read.

This happens when a person or a tool changes the object between your plan and your apply. It also
happens when you apply a saved plan file after the object changed.

To continue:

1. Run `tofu plan` again. The refresh picks up the new `etag` and the other change.
2. Review the plan and make sure that the apply does not revert a change you want to keep.
3. Run `tofu apply`.

Do not run the plan with `-refresh=false` after this error, because the plan would use the old `etag`
again.
