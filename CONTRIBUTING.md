# Contributing

1. Before you start a large change, open an issue that describes the problem or the change.
2. Read `AGENTS.md`. It covers the design rules, the vocabulary and the code rules of this repository.
3. Make your change on a branch and open a pull request.
4. Run `make build vet test` before each commit.
5. If you change the generator, `tfschema.yaml`, a description or an example, run `make generate`
   and commit the result.

Don't edit the files in `internal/generated/` or `docs/`. They are generated.

Write commit messages as `<area>: <what changed>`, for example `owner: Add import`.

Don't put secrets, workspace identifiers or workspace data in issues, commits or tests. Use generic
examples such as `analytics` or `alice@example.com`.

To report a security problem, follow `SECURITY.md` instead of opening a public issue.
