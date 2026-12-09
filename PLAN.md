# PLAN.md

This file is the plan for the first releases of the Coalesce Quality provider. It lists the work
packages, their order, what blocks them and their state. Read `AGENTS.md` first for the rules.

Until the repository is public, commit straight to `main` with no PR. The audit before the first public
release reviews all of it. Update this file in the same commit as the work: set the state of the package and add each decision to § Decisions.

## Goal

A platform team that keeps its platform in OpenTofu manages Coalesce Quality in the same code:
owners and alert routing first, then data products, domains, alerts and workspace users.

```hcl
provider "quality" {
  region = "eu"
}

data "quality_user" "alice" {
  email = "alice@example.com"
}

resource "quality_owner" "finance" {
  title = "Finance analytics"
  contacts = [
    { slack = { channel = "#finance-data" } },
    { users = { user_emails = [data.quality_user.alice.email] } },
  ]
}

data "quality_folder" "finance" {
  full_name = ["snowflake-prod", "ANALYTICS", "FINANCE"]
}

resource "quality_ownership" "finance_marts" {
  owner_id = quality_owner.finance.id
  selection = {
    query = {
      name        = "Finance marts"
      resolver_ql = data.quality_folder.finance.resolver_ql
    }
  }
}
```

The attribute nesting follows the proto messages (`OwnershipSelection.query`). `tfschema.yaml` flattens
`contacts`, because `ContactList` has one field with the same name.

## Resources and data sources

| Name | Kind | API | Release |
|---|---|---|---|
| `quality_owner` | resource | `synq.owners.v1.OwnersService`: `UpsertOwner`, `BatchGetOwners`, `DeleteOwner` | 0.1 |
| `quality_ownership` | resource | `synq.owners.v1.OwnersService`: `UpsertOwnership`, `BatchGetOwnerships`, `DeleteOwnership` | 0.1 |
| `quality_user` | data source | `synq.users.v1.UsersService`: `GetByEmail` | 0.1 |
| `quality_entity` | data source | `synq.entities.resolve.v1.IdentifierResolveService`: `BatchResolveIdentifiers`, `synq.entities.coordinates.v1.DatabaseCoordinatesService`: `BatchIdsByCoordinates`, `BatchDatabaseCoordinates`, `synq.entities.entities.v1.EntitiesService`: `BatchGetEntities` | 0.1 |
| `quality_entities` | data source | `synq.entities.coordinates.v1.DatabaseCoordinatesService`: `BatchIdsByCoordinates`, `synq.entities.resolve.v1.IdentifierResolveService`: `BatchResolveIdentifiers` | 0.1 |
| `quality_folder` | data source | `synq.entities.folders.v1.FoldersService`: `Browse`, `GetFolderOf` | 0.1 |
| `quality_connection` | data source | `synq.integrations.v1.IntegrationsService`: `ListIntegrations` | 0.1 |
| `quality_data_product` | resource | `synq.dataproducts.v2.DataproductsService`: `Upsert`, `BatchGet`, `Delete` | 0.2 |
| `quality_domain` | resource | `synq.domains.v2.DomainsService`: `Upsert`, `BatchGet`, `Delete` | 0.2 |
| `quality_alert` | resource | `synq.alerts.services.v2.AlertsService`: `Upsert`, `BatchGet`, `Delete` | 0.3 |
| `quality_user` | resource | `synq.users.v1.UsersService`: `BatchSetUserRoles`, `GetByEmail`, `RemoveUserRole` | 0.3 |
| `quality_domain_member` | resource | `synq.domains.members.v1.DomainMembersService`: `AddDomainMembers`, `ListDomainMembers`, `RemoveDomainMembers` | 0.3 |
| `quality_integration` | resource | `synq.integrations.v1.IntegrationsService`: `CreateIntegration`, `GetIntegration`, `UpdateIntegration`, `DeleteIntegration`, `EnableIntegration`, `DisableIntegration` | 0.4 |

Not in these releases: monitors, SQL tests and deployment rules (`synqcli` manages them), certification,
saved views and context entries.

## API prerequisites

The provider needs these API changes. The work packages name the change that blocks them.

| Id | Change | Blocks |
|---|---|---|
| A1 | `config_namespace`, `expected_config_namespace` and `validate_only` on owners and data products | WP4 refusal, WP7, release 0.1 |
| A2 | `validate_only` on `UpsertOwnershipRequest` | WP4 plan check |
| A3 | Ownership writes checked against the owner's config namespace | WP4 refusal of ownerships, release 0.1 |
| A4 | `config_namespace`, `expected_config_namespace` and `validate_only` on domains | WP8 |
| A5 | Alert adoption of an alert with no namespace, `expected_config_namespace`, `validate_only` | WP9 |

A1, A2, A3, A4 and A5 run in every region since 2026-12-09. `internal/client/features.go` enables `validate_only` for their RPCs. What the provider must know from the change:

- A public API client gets the full write rules, so the provider sends `config_namespace = "opentofu"` on every write, also on a delete.
- `DeleteOwner`, the data product `Delete`, `SetDefinition`, `UpsertDefinitionPart` and `RemoveDefinitionPart` also take `config_namespace`.
- The take over field is `expected_config_namespace`: a compare and set against the stored namespace.
- An edit in the app keeps the stored namespace, so an object of the provider stays adopted after an app edit.

All other RPCs exist and work. The users resource needs no API change: `BatchSetUserRoles` has `dry_run`.

When an API change ships, a new commit of `buf.build/getsynq/api` has it. Update the pin as in WP1 step 6.

## Work packages

States: `todo`, `in progress`, `blocked (<id>)`, `done`.

### WP0 Bootstrap: done

- Go module `github.com/getsynq/terraform-provider-quality`, `main.go`, the provider block.
- `internal/client`: TLS, client credentials through `quality-oauth-go`, the gRPC authority, the user agent, the `UNIMPLEMENTED` interceptor.
- `Makefile`, `.goreleaser.yml`, `terraform-registry-manifest.json`, `LICENSE` (Apache-2.0).

### WP1 Generator: done

Write the generator that makes the resource schemas from the protos.

1. Write `internal/protoschema`. It reads `protoreflect` descriptors with their `buf.validate` options:
   - A field is required if it has `required: true`, or if a rule rejects its zero value (`min_len`, `len`, `min_items`, `min_pairs`, a string format, `const`, `in`, enum `not_in: [0]`, a numeric `gt`/`gte` above zero). `pattern` with a regexp that rejects the empty string also counts. Check it with Go `regexp`, as both use RE2.
   - A field with `ignore: IGNORE_IF_ZERO_VALUE` is never required.
   - A oneof is required if it has `(buf.validate.oneof).required`. Read also the message-level form `(buf.validate.message).oneof`.
   - Read the leading and the trailing comment of a field. Remove the comment markers and the `buf:lint` lines.
2. Write `cmd/protoc-gen-quality-tfschema`. It reads `tfschema.yaml` and writes, for each resource, `internal/generated/<name>/schema.go`: the `schema.Schema`, the model struct with `tfsdk` tags, and `AttrTypes()` for nested objects.
3. Map the types:
   - scalar to the matching attribute, `bytes` to a base64 string;
   - repeated scalar to a list, repeated message to `ListNestedAttribute`, map to `MapAttribute` or `MapNestedAttribute`;
   - message to `SingleNestedAttribute`;
   - enum to a string, with the known values in the description;
   - `Timestamp` to `timetypes.RFC3339`, `Duration` to a string with a custom type, `Struct` and `Value` to `jsontypes.Normalized`.
   - A cycle in the message graph is an error. `tfschema.yaml` must exclude the field that closes it.
4. `tfschema.yaml` gives for each resource: the upsert message, the read message, the excluded fields, the computed fields (`id`, `etag`), the fields that are Required for the provider only, the fields that force a replace, and the Optional and Computed fields that the app keeps. The generator fails on a path that does not exist and on a type it cannot map.
5. Add `buf.gen.yaml` with `strategy: all` and the input `buf.build/getsynq/api:<full commit>`. Run `buf` as a Go tool (`go tool buf`). Add `//go:generate` in `internal/generated/gen.go`.
6. Add `scripts/check-api-pin.sh`. It fails if the commit in `buf.gen.yaml` and the commit of the Go SDK version in `go.mod` differ. The SDK version holds the first 12 characters of the commit.
7. Test the generator with golden files from a small test proto in `cmd/protoc-gen-quality-tfschema/testdata`.

Done when `make generate` writes the schema of `quality_owner` and `quality_ownership` and the golden tests pass.

### WP2 Fake API: done

Write `internal/fakeapi`, an in-memory gRPC server on `bufconn` for unit tests. It implements the RPCs of
§ Resources and data sources and `synq.queries.v1.QueriesService.TranslateResolverQl`. It copies the API
behaviour that the provider depends on, and nothing else:

- `etag` on every read and write, a conflict returns `ABORTED`;
- owner, data product and domain upserts merge partially, an ownership upsert replaces `alert`;
- a delete of an unknown owner, data product or domain succeeds, of an unknown alert returns `NOT_FOUND`;
- `GetByEmail` of an unknown email returns an empty response;
- `BatchResolveIdentifiers` reports `exists` only with `check_existence`;
- `config_namespace` and `validate_only` behave as § API prerequisites says, behind a switch, so tests run before and after the API change;
- the server returns `rendered_resolver_ql` in a canonical form different from the input.

The client package gets an option to use a `bufconn` dialer. Done when a test can start the provider against the fake.

### WP3 Shared resource code: done

Write `internal/resources/common`:

1. `Diagnose(err)`: a diagnostic from a gRPC error, with the code, the server message and the violations of `google.rpc.BadRequest`, each mapped to its attribute path.
2. The namespace guard of `AGENTS.md` § One tool for each object, with the `source` check.
3. The plan check with `validate_only`:
   - Skip the check only if an attribute that the configuration sets is unknown. A computed attribute that is unknown does not skip it.
   - On create, the plan check sends its own random UUID, and `Create` makes the UUID that it writes. A UUID made in `ModifyPlan` changes when OpenTofu plans again at apply, and the apply fails.
   - If the request refers to another object (the `owner_id` or `dataproduct_id` of an ownership), read that object first. If it does not exist, or its stored namespace is not `opentofu` yet, skip the check: the same plan creates or adopts it, and the server would refuse the reference.
   - `INVALID_ARGUMENT` and `FAILED_PRECONDITION` become an error on the plan. `ABORTED` becomes an error that tells the user to refresh. `UNAVAILABLE`, `DEADLINE_EXCEEDED` and `UNIMPLEMENTED` of the field become a warning, and the plan continues.
   - If the request message has no `validate_only` field, skip the check.
   - A server that does not know `validate_only` ignores it and writes the object. So send it only if `internal/client` enables it for that RPC. Enable it in the provider release after the server change runs in every region.
4. A `resolverql` custom string type with semantic equality through `TranslateResolverQl`.
5. A `NotFound` helper: a read of an object that is gone removes it from the state.

### WP4 `quality_owner` and `quality_ownership`: done

The CRUD, import and plan code of the two resources, with the tests of `AGENTS.md` § Code rules.

- `quality_ownership.owner_id` forces a replace.
- Send the stored value of each ownership `alert` field that the configuration does not set.
- The refusal for an owner needs A1. The refusal for an ownership needs A3: until then, the ownership resource reads its owner and refuses if the owner has another namespace.
- Examples in `examples/resources/quality_owner/` and `examples/resources/quality_ownership/`, with an import example.
- A read of an ownership gives the `config_namespace` of its owner, from `owner_config_namespace`. After
  another tool takes the owner, the next plan refuses the ownership.

### WP5 Data sources `quality_user` and `quality_entity`: done

- `quality_user`: by `email`. If the response has no user, fail with an error that names the email.
- `quality_entity`: by `sql_fqn`, or by the coordinates of one identifier arm. Send `check_existence = true`. If the asset does not exist, fail. The `id` is the opaque entity id.

### WP6 Release 0.1: in progress

The CI, acceptance and release workflows, Dependabot, README, CONTRIBUTING and SECURITY are done. They have not run, as the repository has no GitHub remote yet. Before the first release:

- Create the repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`.
- Create the environment `acceptance` with the secrets `QUALITY_CLIENT_ID` and `QUALITY_CLIENT_SECRET`, and the vars `QUALITY_REGION` or `QUALITY_API_ENDPOINT`, `QUALITY_TEST_USER_EMAIL`, `QUALITY_TEST_SQL_FQN`, `QUALITY_TEST_FOLDER_FULL_NAME` and `QUALITY_TEST_CONNECTION_TITLE`.
- Turn on private vulnerability reporting.
- To run the acceptance tests against a local API server, set `QUALITY_API_ENDPOINT=127.0.0.1:<port>` and the
  credentials of an API client of that server. The provider then uses no TLS. A test that needs assets skips.

The steps:

1. GitHub Actions: build, vet, unit tests, `make generate` with no diff, the pin check. Acceptance tests on a schedule against a test workspace.
2. Release workflow on a `v*` tag: GoReleaser, signed `SHA256SUMS`. The GPG key and its fingerprint are repository secrets.
3. Publish to the OpenTofu registry and the Terraform registry as `getsynq/quality`.
4. README with install, authentication, the scopes of each resource, and the link to the API client docs.
5. Registry guides in `templates/guides/`, with their HCL in `examples/guides/`: getting started, importing, working with other tools, asset selection, upgrading. Done.

### WP7 `quality_data_product`: done

- The query parts of the definition compare as a list in any order, each in its canonical form. The pinned parts compare as a set of entity ids. Part ids are not compared.
- If the configuration changes the order of its own parts, the plan shows one update.

### WP8 `quality_domain`: done

- The resource follows `quality_data_product`. A delete is a soft delete. The API refuses to delete a domain that has sub-domains.
- If the configuration does not set `description` or `parent_id`, the provider clears it.
- The server reads a query that is only `in_domain("<id>")` back as a `domain_id` part. The definition comparison treats a `domain_id` part as that query.
- The acceptance tests passed against a local API server on 2026-12-08.

### WP9 `quality_alert`: done

- The `id` is the `fqn`. A change of `fqn`, of the alert kind or of the `owner` replaces the alert. The framework does not give `ModifyPlan` the replace paths of the attribute plan modifiers, so `ModifyPlan` compares these attributes itself and skips the plan check of a replace.
- A create reads the `fqn` first. If an alert with that `fqn` exists, the plan or the create fails and tells the user to import it. The plan of a replace also plans the create while the old alert exists, so the plan refuses only an alert with another namespace.
- An alert can have the namespace `""`: a configuration-as-code deploy with no namespace. Only an unset namespace is free.
- `is_disabled` is Optional and Computed. A delete that returns `NOT_FOUND` succeeds. Each delete sends the namespace.
- The server stores the severities and the incident states in their enum order, names a template block that has no name, and ignores the template of a kind other than `issue_lifecycle`. The read keeps the configured value in each case.
- `take_over_from` is not done. See § Open questions.
- The plan check is on since A5 runs in every region.
- The acceptance tests passed against a local API server on 2026-12-08.

### WP10 `quality_user` resource: done

- Attributes: `email`, `roles` (a set of role names), `first_name`, `last_name`. The `id` is the user UUID.
- Create and update send `BatchSetUserRoles` with one entry. The plan check sends it with `dry_run`.
- Delete removes each role with `RemoveUserRole`. The last role removes the user from the workspace.
- The API refuses a change of the caller's own roles. Show that error as it is.
- A user that the call adds has the status `USER_STATUS_SETUP_PENDING` for some minutes. The read does not wait for it.

### WP11 `quality_domain_member`: done

- One resource for each pair of domain and user. Check that the read can find one pair without a full list.
- The API has no read of one pair. Each read sends `ListDomainMembers` for the domain and scans the full list. If a large domain makes plans slow, read with `ListUserDomains`, or keep the list of each domain for one plan.

### WP12 Asset selection: done

The design is in `DESIGN.md` § Asset selection. The acceptance tests of the new data sources have not run against a real workspace yet.

1. `quality_entity`: add `resolver_ql` and the outputs `name`, `type`, `connection_id`.
2. `quality_entities`: `sql_fqns` in one call, outputs `ids` (a set) and `resolver_ql`. Start from the branch `wip-quality-entities`, and remove its `search` mode.
3. `quality_folder`: by `full_name` (`Browse` one level at a time) or by `folder_of` (`GetFolderOf`). Outputs `id`, `full_name`, `type`, `resolver_ql`.
4. `quality_connection`: by `title` (`ListIntegrations`). Outputs `id`, `platform`, `resolver_ql`.
5. The plan warning for a `resolver_ql` that matches nothing: `ResolveQuery` with a page size of 1.
6. Replace each `in_folder("...")` in the examples and docs. ResolverQL refuses a bare string in `in_folder`.
7. The guide `templates/guides/asset-selection.md.tmpl` and its examples in `examples/guides/asset-selection/` use the attributes of steps 1 to 5. Nothing checks these examples against the schema yet. When the data sources exist, run `tofu validate` on them and fix the guide.

### WP13 `quality_integration`: done

The design is in `DESIGN.md` § Integrations. `TestAccIntegration` and `TestAccIntegrationSnowflakeKeyPair`
passed against a test workspace on 2026-12-08. Their API client needs `SCOPE_INTEGRATION_EDIT`.

1. Generator: a `write_only` list in `tfschema.yaml`. Each listed field becomes `<field>_wo` (write-only, sensitive) and `<field>_wo_version` (a number). Golden tests.
2. `tfschema.yaml`: the resource from `IntegrationConfig`, one nested attribute for each `config` arm, the secret fields of each `*Conf` in `write_only`, the `IntegrationOutputs` arms as computed attributes.
3. The resource: create sends every set secret. An update sends a secret only if its version changed, and sends the full `config`. A change of the `config` arm forces a replace. `disabled` calls `EnableIntegration` or `DisableIntegration`. Each update and delete sends the `etag`.
4. On a transport error of `CreateIntegration`, list the integrations, look for the title, and fail with the id to import. Do not retry the create.
5. Fake API: the integration RPCs, secrets masked on reads.
6. Tests per AGENTS.md § Code rules. Also: a secret is never in the plan or state, a version change sends the secret, an unchanged version omits it. An acceptance test with a test integration that has no real warehouse, if the API allows it.
7. A guide: a Snowflake key pair and a BigQuery service account, wired to the warehouse provider in one apply.

## Decisions

These decisions change or add to `DESIGN.md`.

| Decision | Reason |
|---|---|
| The provider source is public. It does not use private code. | The registries read a public repository, and customers can read and report bugs. |
| The Go client is the Buf SDK `buf.build/gen/go/getsynq/api/...`. | `github.com/getsynq/api` is not a Go module. |
| The generator is written again in this repository, not copied. | The original is private and has LLM-specific parts. |
| The target comes from the block, else from `QUALITY_API_ENDPOINT` or `QUALITY_REGION`, else `eu`. The provider never reads the credential store of a browser login. | A plan on a laptop must not go to the region of the last login. |
| `QUALITY_TOKEN` alone is refused. | The provider supports only client credentials. |
| `client_id` and `client_secret` are optional block attributes, `client_secret` is sensitive. The examples do not use them. | Some users read secrets from a vault data source. |
| The `id` of an alert is its `fqn`. | The server makes the alert UUID. |
| The `source` check does not apply to alerts. | `Alert` has no `source` field. |
| Workspace users and domain members are in scope. | The public API can write them, and platform teams manage access in OpenTofu. |
| An `UNIMPLEMENTED` error tells the user to upgrade the provider. | The API removes a deprecated RPC only after a provider release that no longer calls it. |
| The `resolver_ql` semantic equality gets its client from a package-level hook that `Configure` sets. | The framework gives the equality check no provider data. OpenTofu starts one provider process for each provider configuration. |
| If `TranslateResolverQl` fails, the equality check compares the plain texts and logs at debug level. | A plan must not fail or warn because of a lookup for a diff. |
| The plan check makes an error of every gRPC code that § WP3 does not name. | The apply fails with the same code. |
| `quality_entity` has one nested attribute for each identifier arm, except `monitor`, `dataproduct`, `saved_view`, `sql_mesh_audit` and `synq_path`. | The left out arms are not assets. The `synq_path` arm carries an opaque entity id, and a user who has one needs no lookup. |
| An entity id is opaque. The provider never builds or parses one. A user gets it from a lookup (`quality_entity`) and passes it as it is. | The API can change the form of an entity id. |
| No attribute takes or gives a Coalesce Quality path. `quality_entity` has no `path`, `resolved_path` or `identity_paths`. | A path invites a user to construct it. |
| The `id` of `quality_entity` is the `entity_id` of the resolve response. If the response has none, the read fails. `identity_entity_ids` gives the entity ids of the identity group. | The provider gives no path in its place. |
| `quality_entity` takes `sql_fqn`, with the optional `connection_id` and `data_platform_type`. It calls `BatchIdsByCoordinates`, then `BatchResolveIdentifiers` with the entity id in the `synq_path` arm. | Users know the SQL name of a table. The second call checks that the asset exists and gives its identity group. |
| If more than one table has the `sql_fqn`, the read fails and lists the `connection_id`, `data_platform_type` and `instance_name` of each one. If a table has more than one identifier, the entity id of its `*_table` identifier wins, else the first. | The provider does not select a table at random. The warehouse table is the asset that the SQL name names. |
| The `entity_id` of a data product part stays. Its description tells the user to get it from `quality_entity`. | A pinned asset needs an entity id, and the lookup gives it. |
| `tfschema.yaml` has `description`. It replaces the proto comment of an attribute. | Some proto comments tell the user to pass other id forms. The provider tells the user to pass the `id` of the resource. |
| `quality_user` leaves out `etag`, `membership_etag` and `last_login_at`. | They are not useful in HCL, and `last_login_at` changes on every sign-in. |
| `tofu import` of a `quality_user` takes the email. The `id` stays the user UUID. | `GetByEmail` is the only read that returns workspace members only. |
| The `first_name` and `last_name` of a `quality_user` are computed only. | `BatchSetUserRoles` ignores the names of a user that exists, so a configured name would show a change on every plan. |
| A create of a `quality_user` whose email is a member already fails and tells the user to import it. | Otherwise a destroy removes the roles of a member that OpenTofu did not add. |
| A delete of a `quality_user` removes every stored role, also the roles added in the app. | A destroy must take the user out of the workspace. |
| `quality_user` sends no `etag` and has no `config_namespace`. | The user RPCs have no such fields. |
| The unit tests run with OpenTofu or Terraform at the provider address `hashicorp/quality`, on `registry.opentofu.org` for OpenTofu. | A test configuration with no `required_providers` block, for example an `import` block, finds the provider there. |
| The generator also writes `ToProto` and `FromProto` for each model. Helpers are in `internal/tfproto`. | The resources then have no hand-written conversion. |
| `tfschema.yaml` can flatten a field only if its message has one field with the same name. | The attribute then has the same shape as the field of the read message, so one name stays one field. |
| A field with presence is required only with `required: true`. A field with no presence is required if a rule rejects its zero value. | protovalidate does not check an unset field with presence. |
| An optional field with no presence is Optional and Computed, with the zero value as the default. | This is the proto3 zero value, not an API rule. The plan after an import converges. |
| A required oneof has `ExactlyOneOf` on its first arm only. Another oneof has `ConflictsWith` on each arm. | Each error shows once. |
| `selection.query.public_query` is excluded. | `Query` contains itself. |
| `quality_domain_member` has `domain_id` and `user_id`, both force a replace. The `id` is `<domain_id>/<user_id>`. | The member RPCs take user ids and have no roles. |
| A create of a `quality_domain_member` for a user who is a member already fails and tells the user to import it. | Otherwise a destroy removes a membership that OpenTofu did not add. |
| `quality_domain_member` leaves out `is_default`. | A person changes it in the app. |
| `common.UpdatePlanned` compares the plan with the state without `etag`. If nothing else changed, the plan keeps the stored `etag`. Otherwise it plans `etag` unknown. | The framework does not mark `etag` unknown after a plan modifier, and OpenTofu changes an empty nested object in the proposed state. |
| If a read has no `config_namespace`, the attribute keeps its prior value. | The plan converges on a server that does not store namespaces, and on an ownership, whose read message has no `config_namespace`. |
| The namespace guard of an ownership checks the namespace of its owner. `ModifyPlan` refuses a create or update under an owner of another tool. | `Ownership` has no `config_namespace` and no `source`. The server checks ownership writes against the owner. |
| The plan check of an ownership with a `dataproduct_id` checks only that the data product exists. | The server does not check the namespace of the data product on an ownership write. |
| A read with no ownership `alert` gives the zero `AlertConfig`. | A null `alert` in the state planned null for its fields, and the apply failed. |
| An ownership keeps the entity form of an id (`owner-<uuid>`) in the state if the bare id is the same. | Otherwise a configuration with that form replaces the ownership on every plan. |
| An update or delete reads the object again for the guard, and sends the `etag` of the state. | The guard needs the stored namespace. The `etag` of the state detects a change since the last plan. |
| `tfschema.yaml` has `custom_type`. `selection.query.resolver_ql` uses the `resolverql` type. | Its semantic equality compares the rendered texts. |
| The semantic equality of `resolver_ql` compares the compiled `Query` of `TranslateResolverQl`, with nested AND and OR groups flattened and their parts sorted. With no compiled query, it compares `rendered_resolver_ql`. | A data product stores `with_type("table", filter=X)` and reads it back as `and(with_type("table"), X)`. The two texts have other canonical forms, but the same compiled query. |
| CI runs the unit tests with OpenTofu and with Terraform. The acceptance tests run with OpenTofu only, every day. | The unit tests check both binaries. One binary is enough for the real API. |
| Dependabot does not update `buf.build/gen/go/getsynq/api/*`. | The pin changes together with `buf.gen.yaml`. |
| A data product writes its `definition` with `Upsert`. It does not call `SetDefinition` or the part RPCs. | `Upsert` carries the definition, so the plan check covers it too. |
| `definition.parts.id` is excluded. | The server makes a new part id on each write. |
| The `definition` and the `priority` of a data product are Optional and Computed. | If the configuration does not set them, the provider keeps the stored value. The API has no value that clears `priority`. |
| If the configuration does not set the `description` or the `folder` of a data product, the provider sends `""`. | The API keeps an omitted field, and the result after apply would not match the plan. |
| A delete of a data product is a soft delete, with no `purge`. | The app can restore it. |
| Integrations are in scope from release 0.4, with write-only secrets. | The API masks secrets on reads and keeps an omitted secret, so the state holds no secret. Customers rotate warehouse keys in OpenTofu. |
| The secret fields come from a `write_only` list in `tfschema.yaml`, not from the proto comments. | A comment is not a stable signal. |
| The fake API refuses a write with no `config_namespace` to an object that has one. | The public API sets the via `api`, so the server gives it the full write rules. |
| A delete of an object with a `source` other than `SOURCE_SYNQ` is allowed. | The `source` check protects imports and updates only. |
| Each lookup data source gives `resolver_ql`. A user selects assets with that text and never writes an opaque id. | The provider never builds or parses an id. The text is the only part that the provider writes, in the canonical form of the server. |
| The `resolver_ql` of an asset list is `static_paths("<id>")`, or `static_paths(paths=["<id1>", "<id2>"])` with the ids in sort order. A folder is `in_folder(static_paths("<folder id>"), deep=true)`, an integration `with_integration_ids("<id>")`. A string literal is a Go string literal (`strconv.Quote`). | This is the canonical form that the server renders. `static_paths` takes one positional string or a list: a second positional string is an error. |
| `quality_entities` takes only `sql_fqns`, with one `connection_id` and `data_platform_type` for all names. It has no `search` and no ResolverQL mode. | A lookup gives a fixed set. A search or a query result changes when assets change, and every plan then shows a change. |
| If a name of `quality_entities` gives no table or more than one, the read fails with one error for each name. | The rule of a singular lookup applies to each name. The user sees all the problems in one plan. |
| `quality_entity` reads `name` and `type` with `BatchGetEntities`. A SQL name gives `connection_id` from its table. An identifier arm reads it with `BatchDatabaseCoordinates`. A value that the API does not give is null. | Two extra calls at most. `Entity` has no connection id. |
| `quality_entity.connection_id` is Optional and Computed. | It narrows a SQL name lookup, and it is an output for the other lookups. |
| `quality_folder.folder_of.up` is a number of levels above the table, default 1. It is not a `level = "schema"` name. | The public `EntityType` has no schema or database types, so a folder of a warehouse reports `ENTITY_TYPE_UNSPECIFIED`. A count of breadcrumb levels does not depend on a type. |
| `quality_folder` sends `collapse_single_child_folders = false` to `Browse` and `GetFolderOf`. | Every level then has its own name in `full_name`, and `up` counts real levels. |
| If a table is in more than one breadcrumb, `folder_of` fails and lists them. A breadcrumb whose last folder has the role `FOLDER_ROLE_HIDDEN` does not count. | The provider does not select one. A hidden folder is not shown when browsing. The error tells the user to set `full_name`. |
| `quality_folder.full_name` compares names exactly, case included. | A folder name is what the catalog shows. A case-insensitive match could select two folders. |
| `quality_connection` finds an integration by `title` among all integrations, also the disabled ones. | A disabled integration keeps its assets. |
| `tfschema.yaml` has `write_only`. Each listed field becomes `<field>_wo` (write-only, sensitive) and `<field>_wo_version`. The generated `WriteOnly()` lists the attribute paths and the proto fields. | The resource copies a secret from the configuration into the request with one generic helper, `tfproto.WriteOnly.SetString`. A write-only value is only in the configuration, not in the plan. |
| `tfschema.yaml` has `keep_stored_below`. Each attribute below the path is Optional and Computed, with the plan modifier `common.KeepStored`. An attribute in a oneof, a write-only attribute and an attribute in a list element are not changed. | `UpdateIntegration` merges the request into the stored config: an omitted field keeps its value, and an empty string or an empty list does not clear it. A removed attribute must then show no change. |
| `common.KeepStored` keeps the stored value, also null, if the object above the attribute is in the state. For a new object the plan stays unknown. | `UseStateForUnknown` plans a stored null for a new object, and the server fills the value. `UseNonNullStateForUnknown` plans a stored null as unknown on every plan. |
| `optional_computed` accepts a field that only the read message has. The generated `ToProto` does not set it. | `disabled` of an integration is in `Integration` only. The resource calls `EnableIntegration` or `DisableIntegration`. |
| `quality_integration` keeps `outputs` in the state. A plan makes them unknown only if it changes `snowflake.key_pair` or the BigQuery authentication. | The API gives `outputs` only in the response of a create, and of an update that makes new keys. A read gives none. A resource that reads an output then shows no change on each update. |
| `common.UpdatePlanned` takes the names of other computed attributes that a write changes. It treats them as the `etag`. | The framework plans `outputs` unknown also when nothing changes. |
| A create of an integration that fails with `UNAVAILABLE`, `DEADLINE_EXCEEDED`, `CANCELED` or `UNKNOWN` lists the integrations. If one has the title, the error gives its id to import. | The server makes the id, so the provider never retries the create. |
| `scripts/validate-examples.sh` runs `init` for an example that uses another provider. It installs the local build from a filesystem mirror with the version `0.0.1`. | `init` does not use `dev_overrides`, and OpenTofu ignores the version `0.0.0` in a mirror. The integrations guide uses the Snowflake and Google providers. |
| The plan warning for an empty selection runs only if the plan creates or changes the ownership or data product. Every error of `ResolveQuery` skips it with a debug log. | A plan with no change then sends no calls. `INVALID_ARGUMENT` is the job of the `validate_only` check, and a missing scope must not stop the plan. |
| `internal/client/features.go` enables `validate_only` for the owner, ownership, data product, domain and alert upserts. | The server change of A1 to A5 runs in every region since 2026-12-09. |
| `ModifyPlan` of an update refuses an object whose refreshed `config_namespace` is another tool's. | The `validate_only` check would get a `FAILED_PRECONDITION` that does not tell what to do. The error of the guard tells the user to run `tofu state rm`. OpenTofu plans the configuration also before a destroy, so a destroy of such an object stops at this error too. |
| If a planned `resolver_ql` is the same query as a stored text in another form, the plan shows a warning with the stored text. | After an import, the state has the stored text. OpenTofu does no semantic equality during a plan, and a plan value must be the configured value, so the provider cannot remove the change. The user can paste the stored text. |

## Open questions

- The proto comments mark `resolver_ql` as write only and `rendered_resolver_ql` as read only. `TestAccOwnership` logs both fields of a real read to confirm it.
- Which code does the real server return for an ownership with an unknown `owner_id`? The fake returns `NOT_FOUND`. A step of `TestAccOwnership` shows it.

- The registries need the GitHub repository name `terraform-provider-<name>`. Is the name `terraform-provider-quality`, with the registry address `getsynq/quality`?
- Does an API client with `SCOPE_USER_EDIT` count as an Admin for `BatchSetUserRoles`? Check it in the WP10 acceptance test.
- Does each resource need `take_over_from`, an attribute that sends `expected_config_namespace`? Without it, a user must remove the object from the other tool before the import.
