#!/usr/bin/env bash
# Usage: isolation.sh calico|k3s
set -euo pipefail
cd "$(dirname "$0")/../.."

CALICO_VERSION=v3.33.1
K3S_IMAGE=docker.io/rancher/k3s:v1.36.8-k3s1

kind=${1:?calico or k3s}
name=k8s-essentials-isolation
engine=${KIND_EXPERIMENTAL_PROVIDER:-docker}
work=$(mktemp -d)
# A private kubeconfig keeps the test away from your real clusters.
export KUBECONFIG="$work/kubeconfig"
cleanup() {
  if [ "$kind" = k3s ]; then "$engine" rm -fv "$name" >/dev/null; else kind delete cluster --name "$name"; fi
  rm -rf "$work"
}
trap cleanup EXIT

retry() {
  for _ in $(seq 60); do "$@" && return; sleep 2; done
  echo "Gave up on: $*" >&2
  return 1
}

create_calico() {
  kind create cluster --name "$name" --config - <<EOF
apiVersion: kind.x-k8s.io/v1alpha4
kind: Cluster
networking: {disableDefaultCNI: true, podSubnet: 10.244.0.0/16}
nodes: [{role: control-plane}, {role: worker}]
EOF
  kubectl config rename-context "kind-$name" "$name"
  kubectl apply --server-side -f "https://raw.githubusercontent.com/projectcalico/calico/$CALICO_VERSION/manifests/calico.yaml" >/dev/null
}

create_k3s() {
  "$engine" run -d --name "$name" --privileged --tmpfs /run --tmpfs /var/run -v /var/lib/rancher -p 127.0.0.1:16443:6443 \
    "$K3S_IMAGE" server --tls-san 127.0.0.1 --kubelet-arg=feature-gates=KubeletInUserNamespace=true >/dev/null
  # Rootless engines often lack the cpuset cgroup that k3s needs.
  retry "$engine" exec "$name" test -s /etc/rancher/k3s/k3s.yaml 2>/dev/null || { "$engine" logs "$name" 2>&1 | tail; return 1; }
  "$engine" exec "$name" cat /etc/rancher/k3s/k3s.yaml | sed 's/:6443/:16443/' >"$KUBECONFIG"
  kubectl config rename-context default "$name"
}

"create_$kind"
retry kubectl get serviceaccount default >/dev/null
kubectl wait --for=condition=Ready node --all --timeout=180s
cp -r test/e2e/isolation "$work/config"
bin/k8s-essentials apply "$work/config" --yes
kubectl apply -f test/e2e/isolation/pods.yaml
for namespace in red-one red-two blue default; do kubectl wait -n "$namespace" --for=condition=Ready pod/web --timeout=180s; done
retry kubectl wait -A --for=condition=Ready pod -l app.kubernetes.io/name=traefik --timeout=120s

address() { kubectl get pod -n "$1" "${3:-web}" ${2:+-l "$2"} -o jsonpath='{.status.podIP}'; }
connect() { kubectl exec -n "$1" web -- /agnhost connect --timeout=3s "$2" 2>/dev/null; }
allowed() { echo "allowed: $1 -> $3"; retry connect "$1" "$2"; }
denied() { echo "denied: $1 -> $3"; if connect "$1" "$2"; then echo "It connected" >&2; return 1; fi; }
rejected() { echo "rejected: $1"; shift; if "$@" >"$work/output" 2>&1; then cat "$work/output" >&2; return 1; fi; }

echo "== Network"
traefik=$(kubectl get pod -A -l app.kubernetes.io/name=traefik -o jsonpath='{.items[0].status.podIP}')
allowed red-one "$(address red-two):8080" "its other namespace"
allowed red-one kubernetes.default.svc.cluster.local:443 "DNS and the Kubernetes API"
allowed red-one 1.1.1.1:443 "the internet"
denied red-one "$(address blue):8080" "another tenant"
denied blue "$(address red-one):8080" "another tenant"
denied default "$(address red-one):8080" "a tenant"
denied red-one "$(address default):8080" "an unprotected pod"
through_ingress() { kubectl exec -n "$1" web -- wget -qO- -T 3 --header "Host: app.red.example.com" "http://$traefik:8000/hostname" 2>/dev/null | grep -qx web; }
for client in default blue red-one; do echo "allowed: $client -> red-one through its Ingress"; retry through_ingress "$client"; done

echo "== Limits"
ingress() { kubectl create ingress test -n red-one --rule="$1/*=web:80" --dry-run=server; }
ingress new.red.example.com
rejected "another tenant's domain" ingress app.blue.example.com
rejected "NodePort Service" kubectl create service nodeport test -n red-one --tcp=80
rejected "privileged pod" kubectl run test -n red-one --image=x --privileged
test "$(kubectl get pod web -n red-one -o jsonpath='{.spec.containers[0].resources.limits.memory}')" = 512Mi

echo "== Access"
as() { kubectl auth can-i --quiet --as "$@"; }
as ann@example.com-aaaaaa create deployments -n red-two
as ann@example.com-aaaaaa create pods/exec -n red-one
as bob@example.com-bbbbbb get pods -n red-one
rejected "editor in another tenant" as ann@example.com-aaaaaa get pods -n blue
rejected "editor changing isolation" as ann@example.com-aaaaaa update networkpolicies -n red-one
rejected "editor relabelling a namespace" as ann@example.com-aaaaaa update namespaces
rejected "editor reading release records" as ann@example.com-aaaaaa get secrets -n k8s-essentials
rejected "viewer reading Secrets" as bob@example.com-bbbbbb get secrets -n red-one
rejected "viewer changing workloads" as bob@example.com-bbbbbb create deployments -n red-one

echo "== Pipelines"
token() { kubectl get secret -n ci-identities "red-$1" -o jsonpath='{.data.token}' | base64 -d; }
# Without a client certificate, or it would win over the token.
kubectl config view --raw --minify -o jsonpath='{.clusters[0].cluster.certificate-authority-data}' | base64 -d >"$work/ca.crt"
server=$(kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}')
pipeline() { local token=$1; shift; kubectl --kubeconfig /dev/null --server "$server" --certificate-authority "$work/ca.crt" --token "$token" "$@"; }
old=$(token old-111111)
new=$(token new-222222)
pipeline "$old" get pods -n red-one
rejected "pipeline in another tenant" pipeline "$old" get pods -n blue
rejected "pipeline entering a pod" pipeline "$old" exec -n red-one web -- true
sed -i 's/old-111111, //' "$work/config/tenants/red.yaml"
bin/k8s-essentials apply "$work/config" --only tenant-red --yes >/dev/null
pipeline_revoked() { ! pipeline "$old" get pods -n red-one 2>/dev/null; }
retry pipeline_revoked
pipeline "$new" get pods -n red-one

echo "== Removing a tenant"
helm uninstall tenant-red -n k8s-essentials
kubectl get pod web -n red-one
denied blue "$(address red-one):8080" "a removed tenant's pods"
rejected "editor of a removed tenant" as ann@example.com-aaaaaa get pods -n red-one
echo "Isolation holds on $kind."
