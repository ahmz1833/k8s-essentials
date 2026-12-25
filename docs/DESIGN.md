# Design

This describes the design that v0.1.0 is being built to. The [roadmap](../README.md#roadmap) shows what exists.

## Principles

- **Plain Helm.** Each operator, the platform and each tenant is its own release, so a change affects only what it names. The tool prints every `helm` command it runs.
- **Schemas drive everything.** The same JSON Schema validates values in Helm and builds the form in the UI. Adding an operator or chart field needs no frontend change.
- **Local only.** The tool uses your kubeconfig contexts and installs no controller of its own.

## Decisions

| Topic | Decision | Reason |
|---|---|---|
| Helm engine | `helm` with `helm-diff` | Commands stay easy to audit and repeat by hand |
| Release records | One admin-only namespace | Helm stores values in Secrets, which tenants can read in their own namespaces |
| Secrets | `sops` and age files holding Kubernetes Secrets | Charts refer to Secrets by name, so values stay out of release records and diffs |
| Metrics storage | Always `VMCluster` | One storage model for the platform and tenants |
| Log aggregator | Fluentd | It works with the `Flow` and `Output` resources |
| Ingress controller | Traefik | `ingress-nginx` was retired in March 2026 |
| Domain ownership | `ValidatingAdmissionPolicy` | It is built into Kubernetes 1.30 and newer, so there is no webhook to keep running |
| Dedicated tenant monitoring | `<tenant>-ops` namespace | Tenants can't change or delete it |

## Tenant isolation

- Namespaces of one tenant share the `k8s-essentials.io/tenant` label and can reach each other. Traffic from other namespaces is denied, apart from ingress and monitoring.
- Egress to any address outside the cluster is allowed. A `NetworkPolicy` can't tell the internet from other namespaces, so the cluster's pod CIDRs are excluded.
- Namespaces survive `helm uninstall`, so a mistake can't delete a tenant's workloads.

## Credentials

- **People** get a client certificate for `<email>-<random hash>`, valid for 365 days. The private key is shown once and never stored.
- **Pipelines** get one ServiceAccount each, in a namespace tenants can't access. Its token doesn't expire.
- **Revoking** a person removes their identity from every binding. Kubernetes still accepts the certificate until it expires, but it grants nothing beyond what every authenticated user has. For this reason nothing may be bound to the `tenants` group.
