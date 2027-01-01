# Design

How k8s-essentials works and why. The [README](../README.md) shows how to use it.

## Principles

- **Plain Helm.** Each operator, the platform and each tenant is its own release, so a change affects only what it names. The tool prints every `helm` command it runs, and `export` writes the same steps as a script.
- **Schemas drive everything.** The same JSON Schema validates values in Helm and builds the form in the UI. Adding an operator or chart field needs no frontend change.
- **Your settings stay yours.** The tool carries its catalog, charts and examples. Everything about a cluster lives in a repository of your choice, so using the tool never means changing it.
- **Local only.** The tool uses your kubeconfig contexts and installs no controller of its own.
- **Any conformant cluster.** Only standard Kubernetes APIs are used. The reference setups are vanilla Kubernetes with Calico and k3s with Flannel, both on Kubernetes 1.30 or newer.

## Order and dependencies

Releases install in this order, each waiting until the one before is ready: storage operators, other operators, the platform, then tenants. If one fails, nothing after it is touched.

- A catalog entry names the operators it `requires`; they are installed first.
- Each chart has a `requires.yaml` that maps its features to the operators and platform features they need.
- Everything missing is reported together, before the cluster is changed. `external: true` marks an operator that was installed by other means.
- `--only` refuses a release whose dependencies are neither selected nor installed. It also limits namespaces and Secrets to the selected releases.
- A tenant can't take over a namespace that exists already or belongs to another tenant, because its people would get access to what runs there.
- Secrets are created before the releases that read them, including those in tenant namespaces.

JuiceFS is the one exception. Its driver is installed with the other storage, but its volumes mount only once the platform has started the metadata database. Kubernetes keeps retrying until then.

## Decisions

| Topic | Decision | Reason |
|---|---|---|
| Helm engine | `helm` with `helm-diff` | Commands stay easy to audit and repeat by hand |
| Release records | Platform and tenant releases share the admin-only `k8s-essentials` namespace; operators use their own | Helm stores values in Secrets, which tenants can read in their own namespaces |
| Secrets | `sops` and age files holding Kubernetes Secrets | Charts refer to Secrets by name, so values stay out of release records and diffs |
| Metrics storage | Always `VMCluster` | `VMSingle` has caused bugs in practice, and one storage model serves the platform and tenants |
| Log aggregator | Fluentd | It works with the `Flow` and `Output` resources |
| Ingress controller | Traefik | `ingress-nginx` was retired in March 2026 |
| Domain ownership | `ValidatingAdmissionPolicy` | It is built into Kubernetes 1.30 and newer, so there is no webhook to keep running |
| Default StorageClass | One, named in `cluster.yaml` | Longhorn and k3s both mark their own class as default |
| JuiceFS metadata | PostgreSQL through CloudNativePG | Losing metadata makes the files in S3 unreadable, and Redis can lose recent writes |
| Dedicated tenant monitoring | `<tenant>-ops` namespace | Tenants can't change or delete it |

## Topologies

| Example | Layers | For |
|---|---|---|
| `org-centralized` | Operators, platform | One organization, with no tenancy overhead |
| `multitenant-paas` | Operators, platform, tenants | Teams sharing a cluster of three or more nodes, mixing central and dedicated services and all three storage classes |

## Layer 1: operators

Every operator can be switched on or off per cluster.

| Group | Operators |
|---|---|
| Networking | `traefik`, `external-dns` |
| TLS and secrets | `cert-manager`, its `arvancloud` and `cdnir` DNS webhooks, `reflector`, `external-secrets` |
| Metrics | `victoria-metrics-operator`, `prometheus-node-exporter`, `kube-state-metrics`, `kube-netcheck` |
| Logging | `logging-operator`, `victoria-logs` |
| Storage | `longhorn`, `juicefs-csi`, `csi-driver-nfs`, `local-path-provisioner` |
| Databases | `cloudnative-pg`, `plugin-barman-cloud` |
| Core | `metrics-server`, `etcd-defrag` |
| Backup and security | `velero`, `kyverno`, `trivy-operator` |

- k3s ships Traefik, `metrics-server` and `local-path-provisioner`. The catalog says how to detect them, so they aren't installed twice.
- `logging-operator` must be 6.6.0 or newer. Older versions let anyone who can edit a `Flow` or `Output` run code in Fluentd ([CVE-2026-54680](https://github.com/kube-logging/logging-operator/security/advisories/GHSA-mjqf-28ph-426h)).
- On-call scheduling and notification routing has no operator in v1. The slot is reserved for one open-source tool that does both.
- `metallb` and `reloader` are out of scope for v1.

### Storage

A cluster can combine several classes, so each workload gets the storage it needs:

| Class | Survives node loss | Volume size enforced | For |
|---|---|---|---|
| `longhorn` | Yes | Yes | StatefulSets that keep a single copy of their data |
| `longhorn-local` | No, one copy on the pod's node | Yes | Databases that replicate themselves, such as PostgreSQL |
| `juicefs` | Yes | Yes | Large or shared volumes in S3 |
| NFS | Depends on the server | No | Clusters with an existing NAS |
| `local-path` | No | No | Workloads that replicate their data, or can lose it |

- JuiceFS checks usage every few seconds, so a volume written from several nodes can briefly exceed its quota.
- JuiceFS keeps its metadata in a PostgreSQL cluster built as described under [PostgreSQL](#postgresql). It also saves a copy to its bucket about every hour, so losing the whole database loses about an hour of changes. The interval is 61 minutes, because at 60 or less JuiceFS stops above one million files.
- Data is replicated once, by the application or by Longhorn, never by both. The platform chart creates `longhorn-local` for the first case. Operators can't use it: they are installed before the platform and keep a single copy.
- `vmstorage` can use `local-path` when `replicationFactor` is 2 or more, because VictoriaMetrics keeps the copies.
- The tool makes `defaultStorageClass` the only default. k3s may restore its own default when it restarts, so the overview warns when a cluster has two.

### PostgreSQL

Clusters run on CloudNativePG and recover from a lost node without manual steps:

- Three instances run on different nodes, and each keeps one copy of the data on `longhorn-local`. Without Longhorn, `local-path` works the same way but doesn't enforce sizes.
- A commit waits for one standby, so a failover doesn't lose committed data.
- `nodeMaintenanceWindow` stays on with `reusePVC: false`. By default CloudNativePG waits for a lost volume forever; with this setting it clones a new copy on another node.
- The copy is rebuilt once the failed node returns or is removed from the cluster. Until then the database runs on the remaining two.
- `nodeSelector` and `tolerations` keep the instances on chosen nodes, for example those of one site. Each of these nodes needs the StorageClass.
- Rebuilding needs a spare node, so three nodes keep the database available and four also restore the third copy while one is gone.

Backups go to S3 through the [Barman Cloud plugin](https://cloudnative-pg.io/plugin-barman-cloud/), because CloudNativePG drops its built-in support in 1.32. A full backup runs every night and changes are archived continuously, so a restore can reach any point in time. Each database writes to its own folder, and a restored one always starts a new folder, so it can't damage the backup it came from.

Moving an instance copies the whole database again, so draining a node takes longer with a large one.

## Layer 2: platform

One chart with the resources shared by the whole cluster:

- A `ClusterIssuer`.
- `VMCluster`, `VMAgent`, `VMAlert`, `VMAlertmanager` and Grafana.
- `Logging`, `ClusterFlow` and `ClusterOutput`, sending to `victoria-logs` or another backend.
- The `tenant-editor` and `tenant-deployer` ClusterRoles, a `tenant-low` PriorityClass and the admin-only `ci-identities` namespace.
- An optional PostgreSQL cluster for JuiceFS metadata.
- The optional domain ownership policy, and policies for tenant priority, annotations and `externalIPs`.

Every persistent workload in this chart and the tenant chart has a `storageClassName` setting. Left empty, it uses the cluster default.

## Layer 3: tenant

One chart, installed once per tenant, for one or more namespaces. The tool rejects two tenants that claim the same namespace or overlapping domains. Each service is either central or dedicated:

| Service | Central | Dedicated |
|---|---|---|
| Certificates | Platform `ClusterIssuer` | `Issuer` in a tenant namespace, with the tenant's own DNS API key |
| Metrics, alerts and Grafana | Platform instances | Own `VMAgent`, `VMCluster`, `VMAlert`, `VMAlertmanager` and Grafana |
| Logs | Platform `ClusterFlow` | `Flow` and `Output` in each tenant namespace |

Dedicated monitoring runs in `<tenant>-ops`, which exists only when needed. It is a single switch, because a tenant's Grafana or alerts reading central metrics would see every tenant. It also collects the container metrics of its own namespaces, and lets the tenant write its own alert rules. `Issuer`, `Flow` and `Output` work only in their own namespace, so they stay with the workloads. Tenants can therefore read the DNS token of a dedicated `Issuer`.

### Tenant PostgreSQL

A tenant can have one PostgreSQL cluster in its first namespace. The admin sets instances, disk and version in the tenant file. The tenant manages databases, users, poolers and backups through their own resources, and can't edit the cluster itself, so their changes never conflict with the next apply.

No backup is configured by default, because replication and backup are separate choices. The UI warns about a cluster without one.

A distant copy is optional, for example in another region. It is a separate cluster that follows the main one:

- Commits never wait for it. As a normal instance, it would slow down every commit while a nearby one is missing.
- It never takes over by itself, because it can lack the latest commits and the application may be far away. An admin promotes it.

### Isolation

- **Default network:** namespaces of one tenant share the `k8s-essentials.io/tenant` label and can reach each other. Traffic from other namespaces is denied, apart from the ingress controller, monitoring and operators.
- **Default egress:** any address outside the cluster is allowed. A `NetworkPolicy` can't tell the internet from other namespaces, so the cluster's pod CIDRs are excluded. More ranges, such as cloud metadata, can be blocked.
- **Pods:** namespaces enforce the `baseline` Pod Security level and warn on `restricted`, so common charts still run.
- **Quotas:** for each namespace, by default 4 CPU and 8 GiB requested, 8 CPU and 16 GiB limits, 50 pods and 50 GiB of storage. `NodePort` and `LoadBalancer` Services are blocked.
- **Storage quotas:** the total applies across all classes, and each class can have its own limit. `local-path` is set to 0 until a tenant is allowed to use it. Monitoring in `<tenant>-ops` isn't affected.
- **Domains:** tenants may use only their own domains in `Ingress` and `Certificate` resources.
- **Priority:** tenant pods can't use a priority above 0, so they never evict platform services.
- **Annotations:** tenants can't make ExternalDNS create other records or Reflector copy objects into other namespaces.
- **Deletion:** namespaces, their network policy and the database survive `helm uninstall`, so a mistake can't delete a tenant's workloads.

With `network.defaultDeny: true`, the retained `tenant` policy selects all pods for both directions and grants no traffic. The chart skips its usual network rules and the unrestricted egress policy for dedicated monitoring's `VMAgent`. The other network settings have no effect in this mode.

Use a network plugin that enforces NetworkPolicy. Each additional policy can grant traffic, so review existing policies before switching modes. When both endpoints are isolated, allow egress at the source and ingress at the destination. Use namespace and pod selectors together and limit ports. Include DNS, ingress, metrics collection, operator access, database replication and backups as needed. The tenant roles cannot manage these policies.

For a new tenant, first apply the tenant with `network.defaultDeny: true` and dependent services disabled. Let the tool create the namespaces. It rejects existing namespaces that the tenant release doesn't own. Install the allow policies as an admin, then enable the services and apply again. Dedicated monitoring creates `<tenant>-ops` when you enable it, so apply its policies as soon as that namespace exists.

### Known limits

Tenants are expected to be teams you know, not hostile strangers:

- A tenant's scrape config can point the shared `VMAgent` at other addresses or report false metrics. Set `tenancy.scrapeConfigs: false` to prevent this.
- Traefik keeps all certificates in one store, so a tenant can break HTTPS for another tenant's domain by uploading a certificate for it. Traffic still reaches the right tenant.
- On Cilium, an address range never matches nodes or the Kubernetes API, so tenant pods that call the API need an extra `CiliumNetworkPolicy`.
- Central logs share one buffer. During a long outage of the log storage, a very noisy tenant can push out the logs of others.

### Access

- `tenant-editor` manages workloads, Services, Ingresses, Secrets, ServiceAccounts, disruption budgets and autoscalers. Scrape configs, and `Certificate` and `Issuer` resources, can be switched on.
- It can't manage DaemonSets, roles, bindings, quotas, limit ranges, network policies, `Flow` or `Output`. Alert rules need dedicated monitoring.
- Viewers get the built-in `view` role, which hides Secrets.
- `tenant-deployer` is for pipelines and has no `exec` or `port-forward`.

## Credentials

- **People** get a client certificate for `<email>-<6 hex characters>`, such as `alice@example.com-8f2a9c`, valid for 365 days or as long as the cluster allows. The tool creates the key and has the cluster sign it through a `CertificateSigningRequest`. The tenant file records the identity, role and expiry; the key is written only to the kubeconfig handed out.
- **Pipelines** get one ServiceAccount each in `ci-identities`, such as `team-alpha-gitlab-3d91e4`. Its token doesn't expire, so its age is shown.
- **Rotating** creates an identity with a new hash and removes the old one, at once or after an overlap.
- Every change edits the tenant file and applies it, so the file always lists who has access. If the change is refused or fails before it starts, the file is restored.
- `tenant-defaults.yaml` can't list people or pipelines, because a tenant's own list would silently replace them.
- **Revoking** removes the identity from every binding. Kubernetes still accepts the certificate until it expires, but it grants nothing beyond what every authenticated user has. For this reason nothing may be bound to the `tenants` group.

## Local UI

The UI is a React app served by the same Go binary, with no database. It listens only on `127.0.0.1` and requires a session token, because it acts with your cluster credentials. The page sends it in a header: a cookie would reach every server on `127.0.0.1`, whatever its port.

- **Discovery:** operators come from `catalog/operators/`, starter templates from `examples/` and clusters from `clusters/`.
- **Editing:** every config opens as a form or as YAML in Monaco, kept in sync. Form edits preserve comments.
- **Applying:** a `helm diff` is shown for confirmation, then `helm upgrade --install` runs with live logs.
- **Overview:** connection, releases, node health, quota use, failing pods and certificate expiry. Metric graphs stay in Grafana.
- **Credentials:** issue, inspect, download, rotate and revoke access for people and pipelines.

Schemas use JSON Schema draft-07. A field shows once it has a `title`, in the order it is written, and `x-ui-widget` picks a special input. A field the form can't display is edited as YAML.

One change runs per cluster at a time, and files can't be saved while it does. A change nobody confirms within 15 minutes is dropped.

## Cluster files

A folder given with `--clusters` holds one folder per cluster:

| File | Contains |
|---|---|
| `cluster.yaml` | Kubeconfig context, version of k8s-essentials, public API address, pod CIDRs, default StorageClass and image mirrors |
| `operators.yaml` | Enabled operators, their versions and values |
| `platform.yaml` | Platform chart values |
| `dashboards/*.json`, `rules/*.yaml` | Your own Grafana dashboards and alert rules |
| `tenant-defaults.yaml` | Values shared by every tenant |
| `tenants/<name>.yaml` | Values of one tenant |
| `tenants/<name>/dashboards`, `tenants/<name>/rules` | The same for a tenant with dedicated monitoring |
| `secrets.sops.yaml` | Encrypted Kubernetes Secrets |

A `catalog/` folder next to the clusters adds operators, or replaces built-in ones of the same name.

### Mirrors

- `mirrors` in `cluster.yaml` rewrites the images in each chart's values, so the diff and the exported script show them. Rewriting pods in the cluster instead would make CloudNativePG restart its databases forever, because it compares their images with its own settings.
- Charts put image names together in different ways, so each one is rendered before and after. The tool stops unless every image is the expected one.

### Versions

- Nothing installed uses a floating version. The catalog pins every chart, and the platform images follow the operator versions unless `platform.yaml` or a tenant file pins them.
- `version` in `cluster.yaml` pins the tool itself, and with it every default. Another version refuses to touch the cluster, so colleagues can't undo each other's upgrades.
- `version` in `operators.yaml` moves one operator ahead or holds it back. `minVersion` in the catalog rules out versions with known security holes.
