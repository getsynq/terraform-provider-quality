# Contributing

1. Open an issue that tells the problem or the change before you start a large change.
2. Read `AGENTS.md`. It has the design rules, the vocabulary and the code rules of this repository.
3. Make the change on a branch and open a pull request.
4. Run `make build vet test` before each commit.
5. If you change the generator, `tfschema.yaml`, a description or an example, run `make generate`
   and commit the result.

Do not edit the files in `internal/generated/` and `docs/`. The generators write them.

Write commit messages as `<area>: <what changed>`, for example `owner: Add import`.

Do not write a secret, a workspace identifier or data of a workspace in an issue, a commit or a test.
Use generic examples, for example `analytics` or `alice@example.com`.

To report a security problem, read `SECURITY.md`. Do not open a public issue for it.
