# AGENTS.md

This repository is the OpenTofu and Terraform provider for Coalesce Quality. It manages owners,
ownerships, data products, domains, alerts and workspace users through the public gRPC API.
Read `PLAN.md` and `DESIGN.md` before you start a task. `PLAN.md` holds the work packages, their order,
their state and the decisions. `DESIGN.md` holds the design and its reasons.

**This repository is public.** Every commit is permanent, also after a force push.

## Hard rules

- Write "Coalesce Quality" for the product. Never write the old product name in code, comments, docs,
  examples, test names, commit messages or PR text.
- A user never sees the old product name. This applies to the registry docs, the guides, the attribute
  descriptions, the examples and the diagnostics. Do not show a proto package (`synq.owners.v1`), a full
  gRPC method name or an enum value with the old name in them. Name the attribute, the data source or the
  RPC (`UpsertOwner`). If a proto comment names them, replace it with `description` in `tfschema.yaml`.
  `protoschema.EnumValues` leaves out the enum values with the old name. The two exceptions are the
  links to `docs.synq.io` and the name of the `synqcli` binary, because users type them.
- Code can use the identifiers that it cannot rename: the `getsynq` GitHub organization and Go module
  paths, the `synq.*` proto packages, the `synq.io` API hosts and the enum values. Do not mention the
  legacy `SYNQ_*` environment variables.
- Never write a customer name, a workspace identifier or a customer's data. Use generic examples
  (`analytics`, `finance`, `alice@example.com`).
- Never write internal paths, service names or URLs of the private monorepo. Name the public proto
  field or RPC instead.
- Never write a secret in an example. Examples read credentials from `QUALITY_CLIENT_ID` and
  `QUALITY_CLIENT_SECRET`.
- Do not copy an API rule into the provider. See § The server checks the API rules.
- Do not edit a generated file. Change the generator or `tfschema.yaml`, then run `make generate`.

## Commands

```bash
make build      # go build ./...
make test       # unit tests, with the in-process fake API
make vet
make generate   # regenerates the schemas from the pinned protos, then the docs
make docs       # tfplugindocs only
make validate-examples  # tofu validate on each directory under examples/
make testacc    # acceptance tests against a real workspace, needs TF_ACC=1 and credentials
```

Run `make build vet test` before every commit. Run `make generate` and commit the result if you changed
the generator, `tfschema.yaml`, a description or an example.

## Layout

| Path | Content |
|---|---|
| `main.go` | Starts the provider server. |
| `internal/provider/` | The provider block, and the registration of each resource and data source. |
| `internal/client/` | The gRPC connection, the token source and the error interceptors. |
| `internal/resources/<name>/` | One package for each resource or data source: hand-written CRUD and plan code. |
| `internal/generated/<name>/` | The generated schema, model structs and attribute types. Do not edit. |
| `internal/protoschema/` | Reads proto descriptors: required fields, oneofs, enums, comments. |
| `cmd/protoc-gen-quality-tfschema/` | The `protoc` plugin that writes `internal/generated/`. Its golden tests are in `testdata/` and `goldentest/`. |
| `internal/tfproto/` | The helpers that the generated `ToProto` and `FromProto` call. |
| `internal/acctest/` | The test setup: provider factories, the OpenTofu binary, the acceptance pre-checks. |
| `tfschema.yaml` | Maps each resource to its proto messages and lists the provider-only field behaviour. |
| `internal/fakeapi/` | An in-process fake of the public API for unit tests. |
| `examples/` | The HCL examples that `tfplugindocs` puts on the registry pages. |
| `docs/` | Generated registry docs. Do not edit. |

## Vocabulary

One word has one meaning in this repository.

| Term | Meaning |
|---|---|
| provider | The plugin that OpenTofu and Terraform load. One binary serves both. |
| resource | A type of object that the provider manages, for example `quality_owner`. |
| data source | A type of read-only lookup, for example `quality_entity`. |
| state | The file in which OpenTofu keeps the objects that it manages and their last read values. |
| plan | The result of `tofu plan`. |
| API rule | A `buf.validate` constraint on a public proto field or message, CEL included. |
| shape | The types, the nesting, the required fields and the oneof arms of a message. An API rule is not part of the shape. |
| schema error | A configuration that does not match the shape. OpenTofu shows it before any API call. |
| generator | `cmd/protoc-gen-quality-tfschema`. |
| config namespace | The `config_namespace` field of an object. It tells which tool owns the object. |
| scope | A permission of an API client, for example `SCOPE_OWNERS_EDIT`. An `_EDIT` scope includes its `_READ` scope, so a scope list names only the `_EDIT` scope of a resource that writes. |
| asset | A table, a model, a dashboard and so on. The API calls it an entity. It names an asset with an opaque entity id. A user gets the entity id from `quality_entity` and never constructs it. |

Write "OpenTofu". Add "Terraform" only where the two differ. Write "validation" only for a check of
the API rules, never for the shape.

## Design rules

These rules come from `DESIGN.md`. Each one has a reason. Do not change a rule without a change
to `PLAN.md` § Decisions.

### The protos are the source of the shape

- The generator reads the public protos of `buf.build/getsynq/api` at the commit that `go.mod` pins for
  the Go SDK `buf.build/gen/go/getsynq/api/...`. The two must be the same commit. A CI check compares them.
- An attribute name is the proto field name. The registry docs and the API docs then use one word for one field.
- An attribute description is the proto field comment.
- A field is Required only if an API rule rejects its zero value, or `tfschema.yaml` says so.
- A required oneof becomes one nested attribute for each arm, with `ExactlyOneOf`.
- An enum is a string attribute. Its description lists the known values. It has no `OneOf` validator.

### The server checks the API rules

The provider copies no API rule: no length, pattern, item count, uniqueness, enum list or CEL check.
A user pins the provider version, so an old provider can run for months. If the server relaxes a rule,
a copy in the provider refuses a configuration that the server accepts.

To show an API rule error at plan time, `ModifyPlan` sends the upsert with `validate_only` (or `dry_run`
where the RPC has it). If the RPC has neither field yet, skip the check. The error then shows at apply.

### UNIMPLEMENTED means "upgrade the provider"

The API removes a deprecated RPC only after a provider release that no longer calls it. The client
interceptor in `internal/client/errors.go` turns every `UNIMPLEMENTED` into an error that tells the
user to upgrade the provider. Do not catch `UNIMPLEMENTED` in a resource.

### One tool for each object

- Every write of an object with a config namespace sends `opentofu`.
- If a stored object has another config namespace, the provider refuses to update or delete it. The error names the namespace. An import of such an object passes, and the plan after it shows the error.
- If a stored object has no config namespace, an import adopts it. Each resource has a computed `config_namespace` attribute with the plan value `opentofu`, so the plan after the import shows that update. The import itself writes nothing.
- If a stored object comes from an integration (its `source` is not `common.SourceDefault`), the provider refuses to import or update it.
- An owner, a data product, a domain and an alert have the optional attribute `expected_config_namespace`. If it equals the stored namespace, the update passes the guard and sends it: a take over. The provider sends it only while another namespace is stored (`common.ExpectedNamespace`), so a configuration can keep it after the take over. A delete never takes over.
- An alert of a deploy with no namespace stores the empty namespace. Its take over needs `expected_config_namespace = ""`, not null.
- An ownership has no take over. The take over of its owner moves it. The provider refuses an ownership of an owner of another tool, and the error tells the user to take the owner over first.
- If you remove an object from a `synqcli` file, the next deploy deletes the object. So a doc or a diagnostic must not tell the user to free an object that way. Tell the user to take it over with OpenTofu first, then remove it from the `synqcli` file. After the take over, `synqcli` does not delete it, as it deletes only objects that store its own namespace.
- `synqcli` manages the same objects. It reserves the namespace `opentofu` and refuses to change an object of another namespace. If you change the namespace guard, adoption or take over here, make sure that `synqcli` still agrees. Update the docs of both tools in the same change.

### Plans must converge

After an import or an apply, the next plan must show no change, except the adoption of `config_namespace` after an import. If it shows one, the read and the write
of an attribute disagree. That is a bug in the provider. Each resource has a test for it.

- A `resolver_ql` attribute has semantic equality: it compares the queries that `TranslateResolverQl` compiles, in a normal form. The server can read a query back in another text.
- A value that a person can change in the app (an alert `is_disabled`, the fields of an ownership `alert`) is Optional and Computed. If the configuration does not set it, the provider sends the stored value.
- Each update and delete sends the `etag` of the last read. A conflict (`ABORTED`) fails the apply.
- A delete of an object that is already gone succeeds.

### Identity

- The `id` is the UUID of the object. On create the provider makes a random UUID and sends it.
- An alert has a server-made UUID, so its `id` is its `fqn`.
- `tofu import` takes the `id`.

## Code rules

- Go, `terraform-plugin-framework`, the Buf Go SDK and `github.com/getsynq/quality-oauth-go`. Add another dependency only if the standard library and these modules cannot do the task.
- A diagnostic tells the user what is wrong and what to do. It names the attribute and, for an API error, the gRPC code and the server message.
- Map each field path of a server violation to its attribute path.
- Retry only reads. Never retry a write that sent an `etag`.
- Every resource has: a unit test of each CRUD path against `internal/fakeapi`, an import test, a "no change after apply" test, and an acceptance test.
- Acceptance tests run only with `TF_ACC=1`. Their objects have the prefix `tf-acc-` and a random suffix, and the test deletes them.
- An acceptance test creates the objects that it needs with the provider. Add a `QUALITY_TEST_*` variable only for what the provider cannot create, such as assets and users, because every test environment must seed each variable. The private workflow that runs the acceptance tests every day sets each variable. If you add a variable, tell the maintainers to add it there.
- If the real server behaves differently from `internal/fakeapi`, change the fake to do the same first, and add a unit test that fails. Then fix the provider. An acceptance test alone does not run in `make test`.

## Add a resource

Do these steps for a new resource. For a data source, skip steps 1, 2, 10 and 11.

1. Make sure that the public API has the RPCs of the resource. If a server change is necessary, add it to `PLAN.md` § API prerequisites.
2. Add the resource to `tfschema.yaml`: the upsert message, the read message, the excluded fields and the computed fields.
3. Run `make generate`. The generator writes `internal/generated/<name>/`.
4. Add the RPCs to `internal/fakeapi`. Register the service in `Server.Register`. Copy only the API behaviour that the provider uses.
5. Write `internal/resources/<name>/resource.go`: CRUD, import and `ModifyPlan`. Use the helpers of `internal/resources/common`.
6. Register the resource in `Resources` or `DataSources` of `internal/provider/provider.go`.
7. Write the tests of § Code rules. Start from the tests of a resource that is similar.
8. Add `examples/resources/<name>/resource.tf` and `import.sh`. For a data source, add `examples/data-sources/<name>/data-source.tf`.
9. Add the scopes of the resource to the table in `README.md` § Scopes.
10. If the upsert request has `validate_only` or `dry_run`, add the RPC to `internal/client/features.go`. Set it to `true` only after the server change runs in every region.
11. Make sure that the resource sends the config namespace and has the namespace guard, if its object has a `config_namespace`.
12. Run `make generate validate-examples build vet test`.
13. Update `PLAN.md`: the table of § Resources and data sources, the state of the work package, and each new decision.

## Product docs

The public docs tell what each object does in the app. Read them before you write a description or an example.

- Owners and ownership: <https://docs.synq.io/ownership/ownership-overview>
- Data products: <https://docs.synq.io/data-products/data-products-overview>
- Domains: <https://docs.synq.io/ownership/domains>
- Alerts: <https://docs.synq.io/alerts/alert-overview>
- User roles: <https://docs.synq.io/admin/user_roles>
- API clients and scopes: <https://docs.synq.io/api-reference/getting-started>, <https://docs.synq.io/api-reference/scopes>
- `synqcli` manages the same objects from YAML: <https://docs.synq.io/ownership/governance-as-code>.

## Release

1. Push a tag `vX.Y.Z` on `main`. `release.yml` runs GoReleaser and signs `SHA256SUMS` with the GPG key in the secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`.
2. Check the signature with `gpg --verify` on the release assets.
3. The Terraform registry and the OpenTofu registry read new tags themselves. A new signing key must go to both registries before a release that uses it.
4. Submit a key or a provider to the OpenTofu registry only through the issue forms of `opentofu/registry` in the GitHub UI. The bot refuses issues made with the API or `gh`. The submitter must be a public member of `getsynq`.

## Writing

User docs (the README, the guides, the examples and the attribute descriptions) are for platform
engineers who know OpenTofu or Terraform. Write them in plain, natural technical English, as in good
provider docs:

- Address the reader as "you". Use active voice and normal sentences, not a list of short fragments.
- Use the words that OpenTofu users know: configuration, argument, attribute, read-only, state, plan,
  apply, `import` block, refresh, drift, forces replacement, write-only argument.
- Use one product term for one thing: owner, ownership, data product, domain, alert, integration,
  workspace, asset, ResolverQL, config namespace, API client, scope.
- Do not use em dashes, "not X but Y" contrasts, filler or sales words.

These instruction files (`AGENTS.md`, `PLAN.md`, `DESIGN.md`) use ASD-STE100 Simplified Technical
English: one word for one meaning, short sentences, active voice, the condition first ("If X, do Y"),
steps in a numbered list.

Commit messages: `<area>: <what changed>`, for example `owner: Add import`.
