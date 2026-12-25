# Contributing

Bug reports, ideas and pull requests are welcome. Please open an issue before a large change.

## Set up

You need Go and [golangci-lint](https://golangci-lint.run).

| Command | Checks |
|---|---|
| `make test` | Go tests |
| `make lint` | Go lint |
| `make validate` | Operator catalog and schemas |

## Add an operator

Add `catalog/operators/<name>.yaml` in the format of [operator.schema.json](schemas/operator.schema.json), using [cert-manager](catalog/operators/cert-manager.yaml) as a model. Pin an exact chart version, and put only the settings most people change in `schema`. Then run `make validate`.

## Pull requests

1. Follow [AGENTS.md](AGENTS.md); it applies to people too.
2. Give the pull request a [Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/) title. It becomes the changelog entry, so describe what users will notice.
3. Add a test for the behavior you change.
