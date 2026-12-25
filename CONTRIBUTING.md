# Contributing

Bug reports, ideas and pull requests are welcome. Please open an issue before a large change.

## Set up

You need Go and [golangci-lint](https://golangci-lint.run). Chart tests need Helm 4 with [helm-unittest](https://github.com/helm-unittest/helm-unittest#install). End-to-end tests also need [helm-diff](https://github.com/databus23/helm-diff#install), Docker or Podman, and [kind](https://kind.sigs.k8s.io).

| Command | Checks |
|---|---|
| `make test` | Go tests |
| `make lint` | Go lint |
| `make validate` | Operator catalog, schemas and examples |
| `make charts` | Chart lint and tests |
| `make isolation CLUSTER=calico` | Tenant isolation and credentials on a real network; also runs with `k3s` |
| `make e2e` | Installing operators, the platform and a tenant on a throwaway cluster |

With Podman, set `KIND_EXPERIMENTAL_PROVIDER=podman`.

## Add an operator

Add `catalog/operators/<name>.yaml` in the format of [operator.schema.json](schemas/operator.schema.json), using [cert-manager](catalog/operators/cert-manager.yaml) as a model. Pin an exact chart version, and put only the settings most people change in `schema`. Then run `make validate`.

## Pull requests

1. Follow [AGENTS.md](AGENTS.md); it applies to people too.
2. Give the pull request a [Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/) title. It becomes the changelog entry, so describe what users will notice.
3. Add a test for the behavior you change.
