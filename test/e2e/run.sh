#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

name=k8s-essentials-e2e
work=$(mktemp -d)
# A private kubeconfig keeps the test away from your real clusters.
export KUBECONFIG="$work/kubeconfig"
trap 'kind delete cluster --name "$name"; rm -rf "$work"' EXIT

kind create cluster --name "$name" --wait 60s
bin/k8s-essentials apply test/e2e/cluster --yes

echo "Checking that a second diff finds nothing"
bin/k8s-essentials diff test/e2e/cluster | tee "$work/diff"
grep -qx "No release changes." "$work/diff"

echo "Checking the default StorageClass"
default=$(kubectl get storageclass -o jsonpath='{range .items[?(@.metadata.annotations.storageclass\.kubernetes\.io/is-default-class=="true")]}{.metadata.name}{" "}{end}')
test "$default" = "nfs "
