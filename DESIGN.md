# DESIGN.md

This file is the design of the Coalesce Quality provider. It tells what the provider does and why.
`PLAN.md` holds the state of the work. `PLAN.md` § Decisions adds to this design and changes it.
`AGENTS.md` holds the rules for each change.

## Purpose

Some customers keep their platform in OpenTofu: Slack, the warehouse, the cloud accounts. They want
to manage Coalesce Quality owners and alert routing in the same code. The provider does this through
the public gRPC API. The provider generates its schema from the public protos.

## Vocabulary

The terms are in `AGENTS.md` § Vocabulary. This file uses them with the same meaning.

## Who uses the provider and who uses synqcli

The provider and `synqcli` manage the same kinds of objects through the same API. One object has one
tool. If two tools write one owner, each apply undoes the changes of the other tool.

- A platform team that keeps its platform in OpenTofu uses the provider.
- A data team that keeps checks next to dbt uses `synqcli`.
- The provider does not manage monitors, SQL tests or deployment rules. `synqcli` manages them.

The provider and `synqcli` each refuse an object of the other tool:

- The provider sends the config namespace `opentofu` on every write of an owner, an ownership, a data
  product, a domain and an alert. A delete also sends it.
- `opentofu` is reserved. `synqcli` refuses it, so a `synqcli` deploy cannot adopt an object of the provider.
- If a stored object has another config namespace, the provider refuses to update or delete it. The
  error names the namespace. An import passes, so that the plan can show the take over or the error.
- An import of an object with no config namespace adopts the object. Each resource has a computed
  `config_namespace` attribute. Its plan value is always `opentofu`. The plan after the import shows an
  update of `config_namespace`, and the apply stores it. The import itself writes nothing.
- Until that apply, a `synqcli` configuration can adopt the object. Run the apply right after the import.
- If a stored owner, data product or domain comes from an integration (its `source` is not
  `common.SourceDefault`), the provider refuses to import or update it. An alert has no `source` field.

An ownership has no config namespace. The namespace of its owner applies to it:

- `UpsertOwnershipRequest` and `DeleteOwnershipRequest` have `config_namespace`. The server compares it
  with the namespace of the owner. A move to another `owner_id` checks both owners.
- The provider reads the namespace of the owner from `Ownership.owner_config_namespace`. It refuses an
  ownership whose owner has another namespace.

To take over an object of another tool, the configuration sets `expected_config_namespace` to the stored
namespace. The attribute is the proto field, so its name is the same in the API docs.

- The update sends `expected_config_namespace`, and the server moves the object to `opentofu`. The
  server compares it with the stored namespace, so two take overs of one object cannot both succeed.
- The provider sends it only while another namespace is stored. After the take over the configuration
  can keep it, and the plan converges.
- If it does not equal the stored namespace, the plan fails and names the stored namespace.
- A delete never takes over. To delete an object of another tool, take it over first.
- An ownership has no take over of its own. The take over of its owner moves it. The provider reads the
  namespace of the owner at plan time and refuses an ownership of a foreign owner, so the user takes
  the owner over in one apply and imports the ownerships in the next one.
- `synqcli` deletes only objects that store its own namespace. So after the take over, the user removes
  the object from the `synqcli` file and `synqcli` does not delete it. The other order deletes it.

## Where the provider lives

The provider is a public Go module in the repository `getsynq/terraform-provider-quality`. The
registries read this repository. The provider uses only public code, so a customer can read the code
and report a bug.

| Artefact | Source | Published to |
|---|---|---|
| Release binaries, `SHA256SUMS` and its GPG signature | GoReleaser, on a `v*` tag | the releases of this repository |
| Registry pages | `tfplugindocs` writes `docs/` from the schema, `templates/` and `examples/` | this repository |
| Registry entry | this repository | the OpenTofu registry and the Terraform registry |

The Go client is the Buf Go SDK `buf.build/gen/go/getsynq/api/...`. `github.com/getsynq/api` is not a
Go module.

## Authentication and region

The provider block holds the connection. The examples put no secret in it.

```hcl
provider "quality" {
  region = "eu"          # eu | us | au, or QUALITY_REGION
  # endpoint = "..."     # replaces region, or QUALITY_API_ENDPOINT
  # client_id and client_secret come from QUALITY_CLIENT_ID and QUALITY_CLIENT_SECRET
}
```

- The provider supports only client credentials. A browser login does not work in CI, and OpenTofu
  runs in CI.
- The provider reads the environment variables with `github.com/getsynq/quality-oauth-go`. If the
  credential code has a bug, fix it in that module and update the version. Do not copy the code.
- If the API client has no scope for a call, the call fails and the error names the scope.

## Resources and data sources

`PLAN.md` § Resources and data sources lists each resource and data source, its RPCs and its release.

- Each resource maps to one public service.
- An ownership is a separate resource with an `owner_id` attribute. It is not a nested block of the
  owner. So an ownership can be in a different module than its owner.
- A data source gives a value that a person cannot write by hand: a user, an entity id, a folder or a
  connection.

## Asset selection

An ownership and a data product select assets. This section gives the one way to select assets in the
provider. `synqcli` uses the same rules, so a team can move a selection from one tool to the other.

### Rules

1. **A selection is a `resolver_ql` text.** The server evaluates it on each read. A new table in a
   selected folder is in the selection, and the configuration does not change. The provider has no
   structured query attribute: a structured folder reference reads back as an opaque path, and the
   plan does not converge.
2. **Use a folder rule before pinned assets.** The order is: a folder with `deep = true`, then a folder
   with a type, then pinned assets. A pinned list gets smaller when a table gets a new name.
3. **A user never writes an opaque id.** An entity id, a folder id, a data product id and a domain id
   come from a resource attribute or a data source. The provider never builds or parses an id.
4. **A lookup gives one result or an error.** A singular data source fails on zero results and on more
   than one result. The error lists the candidates and the attribute that selects one of them.
5. **A plural data source gives a set.** A change of the order on the server does not show as a change.
6. **A plan shows an empty selection.** The API gives no error for a selection that matches nothing.
   So the plan sends `ResolveQuery` with a page size of 1 for each `resolver_ql`. If nothing matches,
   the plan shows a warning.

### Use cases

| Use case | The configuration |
|---|---|
| A database, a schema or a dbt folder | `data.quality_folder.x.resolver_ql` |
| The models of a dbt or SQLMesh project | `format("and(%s, with_type(\"model\"))", data.quality_folder.x.resolver_ql)` |
| The assets with a tag, a label or dbt meta | `with_annotation("tier", values=["gold"])` |
| Certified assets, or all assets except deprecated ones | `with_mark("certified")`, `except(<input>, with_mark("deprecated"))` |
| One platform or one connection | `with_platform("snowflake")`, or `data.quality_connection.x.resolver_ql` |
| A type or a trait | `with_type("table")`, `with_type(traits="is_monitorable")` |
| Assets with a column | `with_columns("email")` |
| Upstream or downstream of an asset | `format("upstream_of(%s)", data.quality_entity.x.resolver_ql)` |
| Some pinned tables in a data product | `entity_id = data.quality_entity.x.id` on a definition part |
| Many pinned tables | `data.quality_entities.x.resolver_ql` |
| All assets of a data product (ownership) | `selection = { dataproduct_id = quality_data_product.x.id }` |
| All assets of a domain (ownership) | `format("in_domain(%q)", quality_domain.x.id)` |
| The warehouse tables that dbt does not model | `except(<warehouse folder>, identities_of(<dbt folder>))` |

`with_name` is a substring search. The examples do not use it to select assets.

### Lookup data sources

Each lookup gives `resolver_ql`, a ResolverQL text that selects its result. The user then never writes
an opaque id into a query and never escapes a quote. To combine two selections, the user puts `and`,
`or` or `except` around them.

| Data source | Input | API |
|---|---|---|
| `quality_entity` | `sql_fqn`, or one identifier attribute, for example `snowflake_table` or `dbt_core_node`. `connection_id` and `data_platform_type` narrow an `sql_fqn`. | `BatchIdsByCoordinates`, `BatchResolveIdentifiers` with `check_existence` |
| `quality_entities` | `sql_fqns`, with the same narrowing attributes. Each name must give one table. | the same RPCs, in one call |
| `quality_folder` | `full_name` (the names from the root, as the catalog shows them), or `folder_of` (an `sql_fqn` and `up`, the number of levels above the table) | `Browse` one level at a time, `GetFolderOf` |
| `quality_connection` | `title` | `ListIntegrations` |

These are not in the provider:

- A text search data source. `SearchEntities` is a fuzzy search, so its result changes between plans.
- Provider functions that build ResolverQL. A function must work with no network, so it cannot check
  the text. Each new ResolverQL function would also need a provider release.
- A data source that gives a full warehouse tree. It makes each plan slow.
- List resources (`terraform query`). OpenTofu does not support them. `import` blocks work in both.

### API gaps

| Gap | Effect | Workaround |
|---|---|---|
| `BatchIdsByCoordinates` accepts only the name of a table or view. | `quality_folder` cannot take `db.schema`. | `folder_of` with a table of the schema, or `full_name`. |
| `BatchIdsByCoordinates` has no connection filter. | Two connections with the same `db.schema.table` give two candidates. | The provider filters the candidates by `connection_id` or `data_platform_type`. |
| ResolverQL has no folder form with names. | A structured folder selection does not converge. | `quality_folder` gives the id for the names. |
| `quality_connection` needs the scope of `ListIntegrations`. | A client that only reads entities cannot use it. | The README lists the scope. |

## Integrations

`quality_integration` manages a connection to a warehouse or a tool. Customers rotate warehouse keys in
OpenTofu. If a rotation does not update the integration, the integration stops working.

### Shape

- One resource for all types. Each arm of the `config` oneof of `IntegrationConfig` is one nested
  attribute, for example `snowflake` or `bigquery`. Exactly one is set.
- A change of the type replaces the integration. The API refuses the change with `FAILED_PRECONDITION`.
- `disabled` is Optional and Computed. A change calls `EnableIntegration` or `DisableIntegration`.
- The outputs of `IntegrationOutputs` are computed attributes, for example the Snowflake `public_key`.
  A configuration gives them to the warehouse provider in the same apply.

### Secrets

The API gives no secret on a read. On an update, it keeps a secret that the request does not send.
The provider keeps no secret in the state:

1. Each secret field becomes a write-only attribute `<field>_wo` and a number `<field>_wo_version`.
   A write-only attribute needs OpenTofu 1.11 or Terraform 1.11.
2. On create, the provider sends each `<field>_wo` that the configuration sets.
3. On update, the provider sends a `<field>_wo` only if its `<field>_wo_version` changed. Otherwise it
   does not send the field, and the API keeps the stored secret.
4. An empty `<field>_wo` with a new version clears an `optional` secret.

`tfschema.yaml` lists the secret fields in `write_only`. The proto comments also mark them, but a
comment is not a stable signal.

The provider cannot see a secret that a person changes in the app. To send the configured secret
again, increase its `<field>_wo_version`.

### Identity and writes

- The server makes the `id`. A create with a transport error can make a second integration. So on
  such an error the provider lists the integrations, finds the title, and fails with the id to import.
- `UpdateIntegration` replaces the full `config`. The provider sends the full configured `config`,
  without the secrets that § Secrets leaves out.
- Each update and delete sends the `etag`.
- An integration has no `config_namespace`. `synqcli` does not manage integrations.

### API gaps

| Gap | Effect |
|---|---|
| No `validate_only` on `CreateIntegrationRequest` and `UpdateIntegrationRequest` | An API rule error shows at apply, not at plan. |
| No check of the connection before the write | A wrong host or key shows only after the apply, in the integration health. |
| The server makes the `id` | A create that is sent again can make a second integration. |

## Identity and import

The `id` of a resource is the UUID of its object in the API.

- On create, `Create` makes a random UUID and sends it in the upsert. A UUID from `ModifyPlan` changes
  when OpenTofu plans again at apply, and the apply then fails. The plan check sends its own UUID.
- The server makes the UUID of an alert, so the `id` of `quality_alert` is its `fqn`.
- A create of `quality_alert` reads its `fqn` first. If an alert with that `fqn` exists, the create
  fails and tells the user to import it. Otherwise the write adopts an alert of the app by accident.
- `tofu import` takes the `id`. Some resources take another value. Each `import.sh` example shows it.
- After an import, the next plan must show no change, except the adoption of `config_namespace`. If
  it shows another change, the read and the write of that attribute disagree. That is a bug.

Rejected: an `id` made from a name, as in `synqcli`. OpenTofu keeps the `id` in the state, so a name
gives nothing more.

## Attribute behaviour

The attribute names are the proto field names. The registry docs and the API docs then use the same
word for the same field. These rules stop a plan that never converges:

- **ResolverQL.** The server stores the compiled query and gives back `rendered_resolver_ql`. A
  `resolver_ql` attribute is a custom type with semantic equality. It compares the queries that
  `TranslateResolverQl` compiles.
- **Data product definition.** The provider compares the query parts in any order, each in its
  canonical form. It compares the pinned parts as a set of entity ids. It does not compare part ids.
- **Values that a person changes in the app.** Each field of an ownership `alert`, and the
  `is_disabled` of an alert, is Optional and Computed. If the configuration does not set it, the
  provider sends the stored value. A person can pause an alert in the app, and the next apply keeps it.
- **Concurrent edits.** Each update and delete sends the `etag` of the last read. If the API gives a
  conflict, the apply fails. The next refresh reads the new `etag`.

## Schema generation from the protos

The generator writes the schema, the model structs, `ToProto` and `FromProto` of each resource from
the public protos. A person writes the CRUD code and the plan code of a resource, because that code
holds the rules of § Attribute behaviour.

The generator reads the protos of `buf.build/getsynq/api` at the commit that `go.mod` pins for the Go
SDK. A CI check makes sure that the two commits are the same.

| From the proto | To the schema |
|---|---|
| A scalar, a repeated field, a message | An attribute of the matching type, a list, a nested attribute |
| A field whose zero value an API rule refuses | `Required` |
| A required oneof | One nested attribute for each arm, with `ExactlyOneOf` |
| A field comment | The attribute description, which `tfplugindocs` puts on the registry page |

The generator writes nothing from these API rules: `min_len`, `max_len`, `pattern`, `min_items`,
`max_items`, `unique`, `defined_only` and CEL. § The server checks the API rules gives the reason.

## The server checks the API rules

The provider copies no API rule. Only the server checks them. A user pins the provider version in
`.terraform.lock.hcl`, so an old provider can run for months. The server can relax an API rule or add
an enum value. A copy of the old rule in the provider then refuses a configuration that the server
accepts, and the user cannot apply until they upgrade the provider.

To show an API rule error at plan time, the upsert requests have `validate_only`. With it, the server
does the same checks as for a write and writes nothing. `ModifyPlan` sends the check:

1. If an attribute that the configuration sets is unknown, skip the check. An unknown computed
   attribute, such as `id` or `etag`, does not skip it.
2. On create, send a UUID of the plan check. `Create` makes its own UUID.
3. If the request refers to another object, read that object first. If it does not exist, or its
   namespace is not `opentofu` yet, skip the check. The same plan creates or adopts it.
4. Make the upsert request from the planned values. Leave out each computed value that is unknown.
5. Set `validate_only` to true and send the request.
6. If the server gives `INVALID_ARGUMENT` or `FAILED_PRECONDITION`, add an error to the plan.
7. If the server gives `ABORTED`, add an error to the plan. The object changed after the last read,
   and the user must refresh.
8. If the server gives `UNAVAILABLE`, `DEADLINE_EXCEEDED` or `UNIMPLEMENTED`, add a warning and
   continue. The apply shows the error.
9. Map the field path of each violation to its attribute path.

A server that does not know `validate_only` ignores it and writes the object. So `internal/client/features.go`
enables `validate_only` for an RPC only in the provider release after the server change runs in every region.

## Rejected

| Option | Reason |
|---|---|
| A private module with a copy to a public repository | The generator needs only public input. A public source lets a customer read the code, and there is no copy step. |
| Generate from the OpenAPI document | gRPC is the source of the API. The OpenAPI document is a copy. |
| HashiCorp `terraform-plugin-codegen-*` | It is a tech preview, and its last release was in 2024. |
| Speakeasy | It is commercial, it makes an HTTP client, and it still needs custom code for § Attribute behaviour. |
| `gravitational/protoc-gen-terraform` | It does not read `buf.validate`, and few projects use it. We would maintain it alone. |
| A copy of the API rules as provider validators | An old provider refuses a valid configuration. See § The server checks the API rules. |
| Monitors, SQL tests and deployment rules in the provider | `synqcli` manages them. Two tools for one check undo the changes of each other. |
| Browser login in the provider | OpenTofu runs in CI, and a browser login does not work there. |
