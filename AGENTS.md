# Conventions

## Scope

- Stay generic: no default, test or doc may assume a particular cluster, CNI or provider.
- Always use `VMCluster`, never `VMSingle`.
- The UI hardcodes no operator, chart field or example. It reads them from `catalog/`, `values.schema.json` and `examples/`.
- Never bind a role to the `tenants` group: revoking a user relies on every binding naming one exact identity.

## Code

- Keep Helm templates flat: no `_helpers.tpl` abstractions and no nested loops.
- Prefer clear names and small functions over comments.
- Comments say why, never what. Keep them rare and short.
- Write code, comments, commits and docs in English, concise but complete.

## Commits

- Use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/); they drive the version and changelog.
- State the key change and its intent. Add a body only when the reason isn't obvious.
- Commit with the configured git identity and keep signing on. Add no AI signatures or co-author trailers to commits or pull requests.

## Layout

- `catalog/operators/`: one file per operator, in the format of `schemas/operator.schema.json`.
- `charts/`: the platform and tenant charts. `values.schema.json` also builds the UI form.
- `charts/*/requires.yaml`: the operators and platform features each chart feature needs.
- `examples/`: complete cluster configs; they must stay valid.
- `schemas/`: formats of files that are not chart values.
- `cmd/`, `internal/`: the command-line tool. Only `internal/deploy` and `internal/access` change a cluster.
- `test/e2e/`: installs everything on throwaway clusters and tests tenant isolation.
- `clusters/`: real cluster configs. Git ignores it; never commit its contents.
- The `Makefile` lists every check; run those that cover your change.
