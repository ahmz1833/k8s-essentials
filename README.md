# k8s-essentials

[![CI](https://github.com/ahmz1833/k8s-essentials/actions/workflows/ci.yml/badge.svg)](https://github.com/ahmz1833/k8s-essentials/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/ahmz1833/k8s-essentials)](LICENSE)

Bootstrap a Kubernetes cluster with the operators, monitoring and logging it needs, then share it safely between teams. Everything is plain Helm, managed from the command line or a local web UI.

![The operators page of the web UI](docs/ui.png)

## How it fits together

| Layer | Installed | Contains |
|---|---|---|
| **Operators** | Once per cluster | Upstream charts you switch on from a catalog |
| **Platform** | Once per cluster | Certificate issuer, monitoring, logging and shared security rules |
| **Tenant** | Once per tenant | Namespaces, access, quotas, network isolation and optional dedicated monitoring |

A cluster used by one organization stops at the platform layer.

## Get started

You need `kubectl` 1.31 or newer, and Helm 4 with the [helm-diff](https://github.com/databus23/helm-diff#install) plugin. Encrypted secrets also need [sops](https://getsops.io).

1. Download the tool for Linux or macOS from the [releases](https://github.com/ahmz1833/k8s-essentials/releases) and put it on your `PATH`:

   ```sh
   curl -sL https://github.com/ahmz1833/k8s-essentials/releases/latest/download/k8s-essentials-linux-amd64.tar.gz | tar xz
   ```

   To check that a download was built by this repository, run `gh attestation verify <file> --repo ahmz1833/k8s-essentials`.

2. Pick a folder for your clusters, such as `clusters` in your own infrastructure repository. You never need to change or copy this one.

3. Make sure `kubectl` knows your cluster. The tool uses the same kubeconfig, and each cluster names one of its contexts:

   ```sh
   kubectl config get-contexts
   ```

   If the context is in a file of its own, first run `export KUBECONFIG=~/.kube/my-cluster.yaml` in the shell where you start the tool or its UI. Otherwise you get `context "..." does not exist`.

4. Open the UI, add a cluster and switch on what you need:

   ```sh
   k8s-essentials ui --clusters clusters
   ```

Everything the UI does works from the command line too, for example in CI. The settings are plain files:

```yaml
# clusters/my-cluster/cluster.yaml
context: my-kubeconfig-context
version: 0.1.0
```

```yaml
# clusters/my-cluster/operators.yaml
cert-manager:
  enabled: true
traefik:
  enabled: true
  version: 43.4.0 # optional; the catalog pins a tested one
  values:
    deployment: {replicas: 3}
```

```sh
k8s-essentials diff my-cluster
k8s-essentials apply my-cluster
```

`my-cluster` stands for the name of your cluster, which is the name of its folder. `--clusters` is the folder above it, not the cluster itself, and defaults to `clusters` in the current folder. For example, with the settings of a cluster called `production` in `infra/k8s/production/cluster.yaml`:

```sh
k8s-essentials diff production --clusters infra/k8s
```

### Versions

Every component has a pinned version. `version` in `cluster.yaml` fixes the version of k8s-essentials that may change the cluster, and with it all defaults. To upgrade, change it, run `diff` with the new release, and review. A single operator can have its own `version`, as above.

### Image mirrors

If your nodes can't reach a registry, or shouldn't, name a mirror in `cluster.yaml`. It applies to operators, the platform and tenants:

```yaml
mirrors:
  - {from: docker.io, to: mirror.example.com}
  # A mirror that leaves out part of the path
  - {from: registry.k8s.io/sig-storage, to: mirror.example.com/k8s}
```

The longest match wins. `diff` shows the new image names, and the tool stops if it can't mirror one. Images that operators choose themselves, such as those of PostgreSQL, VictoriaMetrics and Fluentd, keep their source; mirror those in the container runtime of the nodes, which covers every image.

Grafana downloads its logs plugin from grafana.com and doesn't start without it. If that is blocked, set `grafana.logsPluginUrl` in `platform.yaml` to another address of the zip file, such as the one on [GitHub](https://github.com/VictoriaMetrics/victorialogs-datasource/releases).

## Operators

`apply` shows the changes and asks before touching the cluster. Add `--only traefik` to limit either command. Disabling an operator never uninstalls it; the tool prints the command to do so.

The [catalog](catalog/operators) lists every operator with its default values.

The tool also checks what depends on what. It installs in the right order, waits for each release to be ready, and stops before changing anything if something is missing, such as cert-manager for a DNS webhook. If your cluster already has an operator from elsewhere, say so:

```yaml
cert-manager: {enabled: false, external: true}
```

To install a chart the catalog doesn't have, describe it in `clusters/catalog/<name>.yaml`, in the [format of the built-in ones](CONTRIBUTING.md#add-an-operator). A file with the name of a built-in operator replaces it.

## Platform

Add `clusters/my-cluster/platform.yaml` to install monitoring, logging and the shared security rules after the operators. An empty file uses the [defaults](charts/platform/values.yaml). The [examples](examples) show complete clusters.

```yaml
certificates: {enabled: true}
grafana: {host: grafana.example.com}
```

Fluent Bit runs on every node. To keep it off small or distant ones, limit it in `platform.yaml`; their logs are then not collected:

```yaml
logging:
  fluentbit:
    tolerations: [] # skips nodes with a taint
    nodeSelector: {topology.kubernetes.io/region: home}
    bufferLimit: 500M
```

Your own Grafana dashboards go in `clusters/my-cluster/dashboards/*.json`, and alert rules in `clusters/my-cluster/rules/*.yaml`, in the format of Prometheus rule files. Dashboards from grafana.com that read Prometheus data work unchanged. A tenant with dedicated monitoring has the same two folders under `tenants/<name>/`.

Grafana's generated password is in the `grafana-admin` Secret:

```sh
kubectl get secret grafana-admin -n k8s-essentials -o jsonpath='{.data.password}' | base64 -d
```

## Tenants

Add one file per tenant. Its name is the tenant's name. The tool creates the namespaces, and refuses to take over one that already exists:

```yaml
# clusters/my-cluster/tenants/alpha.yaml
namespaces:
  - name: alpha
domains: [alpha.example.com]
postgres: {enabled: true}
```

Tenants need the cluster's pod address ranges, so that internet access doesn't include other namespaces:

```yaml
# clusters/my-cluster/cluster.yaml
context: my-kubeconfig-context
podCIDRs: [10.42.0.0/16] # k3s default
```

Settings for every tenant go in `tenant-defaults.yaml`. See the [defaults](charts/tenant/values.yaml) and the [multi-tenant example](examples/multitenant-paas).

By default, pods can reach other namespaces of the same tenant and the internet. To manage all allowed traffic separately, put this in the tenant file.

```yaml
network:
  defaultDeny: true
```

This isolates every pod for ingress and egress, even within a namespace and in dedicated monitoring. An admin must supply separate NetworkPolicies for the required flows, including DNS. For an existing tenant, apply those policies first to avoid interrupting traffic. Check the [isolation guide](docs/DESIGN.md#isolation) before enabling this setting.

### Database backups

Enable `plugin-barman-cloud`, which needs cert-manager, and say where the backups go. This works for every S3-compatible store:

```yaml
# clusters/my-cluster/tenants/alpha.yaml
postgres:
  enabled: true
  backup:
    enabled: true
    destinationPath: s3://my-backups/databases
    endpointURL: https://s3.example.com # leave out for AWS
```

Add the keys to your [secrets](#secrets) as `postgres-backup`, in the tenant's first namespace. Tenants can read them, so give each tenant keys that open only its own bucket:

```sh
kubectl create secret generic postgres-backup -n alpha \
  --from-literal=ACCESS_KEY_ID=YOUR_ID --from-literal=ACCESS_SECRET_KEY=YOUR_KEY --dry-run=client -o yaml
```

The database is saved in full every night and its changes continuously, and backups are kept for 30 days. The JuiceFS database has the same settings under `juicefsDatabase.backup` in `platform.yaml`, with a Secret called `juicefs-database-backup` in `k8s-essentials`.

A new database gets its first full backup at once. After turning backups on for an existing one, or restoring one, start it yourself instead of waiting for the night. The overview in the UI shows when backups fail.

```sh
kubectl create -f - <<EOF
apiVersion: postgresql.cnpg.io/v1
kind: Backup
metadata: {generateName: manual-, namespace: alpha}
spec: {cluster: {name: postgres}, method: plugin, pluginConfiguration: {name: barman-cloud.cloudnative-pg.io}}
EOF
```

To restore, delete the database if it still exists, name its old folder and a new one, and apply. The old folder is the tenant's name unless you set another:

```sh
kubectl delete cluster.postgresql.cnpg.io postgres -n alpha # deletes its data
```

```yaml
    folder: alpha-2
    restore: {folder: alpha, time: "2026-01-31T12:00:00Z"} # without a time, restores everything
```

A backup can be restored once the changes made during it are archived, up to 5 minutes after it finishes. Until then, a restore fails because a WAL file is missing.

### Distant copy

A database can have one more copy, for example in another region. Commits never wait for it and it never takes over by itself:

```yaml
postgres:
  replica:
    enabled: true
    storageClassName: local-path # must exist on that node
    nodeSelector: {topology.kubernetes.io/region: abroad}
    tolerations: [{key: abroad, operator: Exists}]
```

Applications read from it at `postgres-replica-r`. If the main database is lost for good, make the copy writable. Then connect to `postgres-replica-rw` with the login in the `postgres-replica-app` Secret, and turn off `replica` in the file so that the next apply leaves the database alone:

```sh
kubectl patch cluster.postgresql.cnpg.io postgres-replica -n alpha --type merge -p '{"spec":{"replica":{"enabled":false}}}'
```

Without backups, delete and recreate the copy if it was disconnected for so long that the main database no longer has the changes it missed. Do the same after restoring the main database.

Uninstalling a tenant removes its access but keeps its namespaces, workloads, network isolation and database. Delete the namespaces yourself when you no longer need the data.

## Access

Give a person or a pipeline its own kubeconfig for a tenant. [Create the tenant](#tenants) and apply it first, then replace `my-cluster`, `alpha` and the names with your own:

```sh
k8s-essentials access add-user my-cluster alpha alice@example.com --role editor
k8s-essentials access add-pipeline my-cluster alpha gitlab
```

Each command records the new identity in the tenant's file, shows what changes in the cluster, and applies it after you confirm. Every identity ends in 6 random characters, such as `alice@example.com-8f2a9c`; the other commands need the full name.

The kubeconfig is saved in the current folder as `<identity>.kubeconfig`, or where `--out` says. It works like a password: keep it out of git, send it over a private channel, then delete it.

| Command | Does |
|---|---|
| `access list my-cluster` | Shows every identity, its role, and its expiry or age |
| `access rotate my-cluster alpha <identity>` | Issues a new kubeconfig and ends the old one. `--keep-old` keeps both until you revoke the old one |
| `access revoke my-cluster alpha <identity>` | Ends access at once |
| `access kubeconfig my-cluster alpha <pipeline>` | Creates a pipeline's kubeconfig again |

- **People** get a client certificate, valid for a year or for as long as the cluster allows. Its key is stored nowhere else, so rotate it if it's lost. Some managed clusters don't sign client certificates.
- **Pipelines** get a token that works until you revoke it. To store it straight in a CI secret, add `--out -` to `access kubeconfig` and pipe the output.
- If you reach the API through a tunnel or a local address, set the one others should use as `apiServer` in `cluster.yaml`.

## Use Helm directly

Everything the tool installs is an ordinary Helm release, and each command it prints can be run by hand. To install without the tool, export the charts, values and a script that needs only `helm`, `kubectl` and, for secrets, `sops`:

```sh
k8s-essentials export my-cluster my-export
my-export/install.sh
```

## DNS certificates

Wildcard certificates need a DNS solver. cert-manager supports [many providers](https://cert-manager.io/docs/configuration/acme/dns01/) itself; the catalog adds ArvanCloud and CDN.ir. Use one in `certificates.solvers` for the whole cluster, or in an `Issuer` that a tenant creates with its own API key:

```yaml
apiVersion: cert-manager.io/v1
kind: Issuer
metadata:
  name: letsencrypt-dns
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    privateKeySecretRef: {name: letsencrypt-dns-account}
    solvers:
      - dns01:
          webhook:
            groupName: acme.arvancloud.ir # acme.cdn.ir
            solverName: arvancloud # cdnir-solver
            config:
              apiKeySecretRef: {name: arvancloud, key: api-key} # apiTokenSecretRef
```

## Secrets

Passwords and API keys go in `clusters/my-cluster/secrets.sops.yaml` as ordinary Kubernetes Secrets, encrypted with [sops](https://getsops.io) and [age](https://github.com/FiloSottile/age).

1. Create a key once. Back it up: without it, nobody can decrypt the file.

   ```sh
   mkdir -p ~/.config/sops/age
   age-keygen -o ~/.config/sops/age/keys.txt
   ```

   On macOS, use `~/Library/Application Support/sops/age` instead.

2. Tell sops to encrypt this cluster's secrets with the public key that `age-keygen` printed:

   ```yaml
   # clusters/my-cluster/.sops.yaml
   creation_rules:
     - encrypted_regex: ^(data|stringData)$
       age: age1...
   ```

3. Create the file with its first Secret:

   ```sh
   cd clusters/my-cluster
   kubectl create secret generic arvancloud -n cert-manager \
     --from-literal=api-key=YOUR_KEY --dry-run=client -o yaml |
     sops encrypt --filename-override secrets.sops.yaml > secrets.sops.yaml
   ```

4. Change it, or add more Secrets separated by `---`:

   ```sh
   sops edit secrets.sops.yaml
   ```

`apply` creates these Secrets before the operators that need them. It decrypts them in memory and never prints their values.

## Documentation

- [Design](docs/DESIGN.md)
- [Contributing](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

## License

[Apache-2.0](LICENSE)
