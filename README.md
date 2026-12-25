# k8s-essentials

[![CI](https://github.com/ahmz1833/k8s-essentials/actions/workflows/ci.yml/badge.svg)](https://github.com/ahmz1833/k8s-essentials/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/ahmz1833/k8s-essentials)](LICENSE)

Bootstrap a Kubernetes cluster with the operators, monitoring and logging it needs, then share it safely between teams. Everything is plain Helm, managed from the command line or a local web UI.

> **Early development.** Operators can be installed. The platform, tenants and UI are still to come.

## How it fits together

| Layer | Installed | Contains |
|---|---|---|
| **Operators** | Once per cluster | Upstream charts you switch on from a catalog |
| **Platform** | Once per cluster | Certificate issuer, monitoring, logging and shared security rules |
| **Tenant** | Once per tenant | Namespaces, access, quotas, network isolation and optional dedicated monitoring |

A cluster used by one organization stops at the platform layer.

## Install operators

You need Go, `kubectl` 1.31 or newer, and Helm 4 with the [helm-diff](https://github.com/databus23/helm-diff#install) plugin. Encrypted secrets also need [sops](https://getsops.io).

1. Build the tool with `make build`.
2. Describe your cluster. Git ignores everything in `clusters/`.

   ```yaml
   # clusters/my-cluster/cluster.yaml
   context: my-kubeconfig-context
   ```

   ```yaml
   # clusters/my-cluster/operators.yaml
   cert-manager:
     enabled: true
   traefik:
     enabled: true
     values:
       deployment: {replicas: 3}
   ```

3. Preview, then install:

   ```sh
   bin/k8s-essentials diff my-cluster
   bin/k8s-essentials apply my-cluster
   ```

`apply` shows the changes and asks before touching the cluster. Add `--only traefik` to limit either command. Disabling an operator never uninstalls it; the tool prints the command to do so.

The [catalog](catalog/operators) lists every operator with its default values.

### Secrets

Put Kubernetes Secrets in `clusters/my-cluster/secrets.sops.yaml` and encrypt the file with sops. `apply` creates them before the operators that need them. Their values are never written to disk or printed.

## Roadmap

- [x] Catalog format and validation
- [x] Operator catalog with `diff` and `apply`
- [ ] Platform chart
- [ ] Tenant chart
- [ ] User and CI/CD credentials
- [ ] Local web UI
- [ ] First release

## Documentation

- [Design](docs/DESIGN.md)
- [Contributing](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

## License

[Apache-2.0](LICENSE)
