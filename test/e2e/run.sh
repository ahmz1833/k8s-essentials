#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

# Unique, so that cleaning up can never delete a cluster of another run.
name=k8s-essentials-e2e-$$
work=$(mktemp -d)
# A private kubeconfig keeps the test away from your real clusters.
export KUBECONFIG="$work/kubeconfig"
trap 'kind delete cluster --name "$name"; rm -rf "$work"' EXIT

kind create cluster --name "$name" --wait 60s
kubectl config rename-context "kind-$name" k8s-essentials-e2e
bin/k8s-essentials --clusters test/e2e apply cluster --yes

echo "Checking that a second diff finds nothing"
bin/k8s-essentials diff test/e2e/cluster | tee "$work/diff"
grep -qx "No release changes." "$work/diff"

echo "Checking the default StorageClass"
default=$(kubectl get storageclass -o jsonpath='{range .items[?(@.metadata.annotations.storageclass\.kubernetes\.io/is-default-class=="true")]}{.metadata.name}{" "}{end}')
test "$default" = "nfs "

retry() {
  for _ in $(seq 30); do "$@" && return; sleep 5; done
  echo "Gave up on: $*" >&2
  return 1
}
from_grafana() { kubectl exec -n k8s-essentials deploy/grafana -- wget -qO- "$1"; }
has_metrics() { from_grafana "http://vmselect-central:8481/select/0/prometheus/api/v1/query?query=kube_node_info" | grep -q '"node"'; }
has_logs() { from_grafana "http://victoria-logs.victoria-logs.svc:9428/select/logsql/query?query=_time:1h&limit=1" | grep -q _msg; }

echo "Checking that metrics and logs reach what Grafana reads"
retry has_metrics
retry has_logs

echo "Checking that your own dashboards and rules are used"
has_rule() { from_grafana "http://vmalert-central:8080/api/v1/rules" | grep -q OwnRule; }
retry has_rule
kubectl exec -n k8s-essentials deploy/grafana -- grep -q '"uid": "metrics"' /etc/grafana/custom-dashboards/own.json

echo "Checking that a tenant's own monitoring sees its database and nobody else"
query_team() { kubectl exec -n team-ops deploy/grafana -- wget -qO- "http://vmselect-team:8481/select/0/prometheus/api/v1/query?query=$1"; }
has_database() { query_team cnpg_collector_up | grep -q '"namespace":"team"'; }
has_containers() { query_team "count(container_memory_working_set_bytes)by(namespace)" | grep -q '"namespace":"team"'; }
retry has_database
retry has_containers
query_team 'count({namespace!~"team|team-ops",namespace!=""})' | grep -q '"result":\[\]'
kubectl wait -n team --for=condition=Ready cluster.postgresql.cnpg.io/postgres --timeout=300s

echo "Checking that tenants are held to their own domains and priority"
ingress() { kubectl create ingress web -n team --rule="$1/*=web:80" --dry-run=server; }
pod() { kubectl run web -n team --image=web --overrides="{\"spec\":{\"priorityClassName\":\"$1\"}}" --dry-run=server; }
denied() { ! "$@" 2>"$work/error" && grep -q ValidatingAdmissionPolicy "$work/error"; }
# New policies take a few seconds to start applying.
retry denied ingress other.example.com
ingress app.team.example.com
denied pod system-cluster-critical
pod tenant-low

echo "Checking that the exported script installs the same releases"
bin/k8s-essentials export test/e2e/cluster "$work/export"
helm uninstall reflector -n reflector
helm uninstall tenant-team -n k8s-essentials
"$work/export/install.sh"
kubectl rollout status -n reflector deployment/reflector --timeout=60s
bin/k8s-essentials diff test/e2e/cluster | tee "$work/diff"
grep -qx "No release changes." "$work/diff"
