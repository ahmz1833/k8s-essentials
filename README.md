# k8s-essentials

[![CI](https://github.com/ahmz1833/k8s-essentials/actions/workflows/ci.yml/badge.svg)](https://github.com/ahmz1833/k8s-essentials/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/ahmz1833/k8s-essentials)](LICENSE)

Bootstrap a Kubernetes cluster with the operators, monitoring and logging it needs, then share it safely between teams. Everything is plain Helm, managed from the command line or a local web UI.

> **Early development.** Only the catalog format and its validation exist so far. Nothing can be installed yet.

## How it fits together

| Layer | Installed | Contains |
|---|---|---|
| **Operators** | Once per cluster | Upstream charts you switch on from a catalog |
| **Platform** | Once per cluster | Certificate issuer, monitoring, logging and shared security rules |
| **Tenant** | Once per tenant | Namespaces, access, quotas, network isolation and optional dedicated monitoring |

A cluster used by one organization stops at the platform layer.

## Roadmap

- [x] Catalog format and validation
- [ ] Operator catalog with `diff` and `apply`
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
