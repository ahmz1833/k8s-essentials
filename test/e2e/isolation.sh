#!/usr/bin/env bash
# Usage: isolation.sh calico|k3s
set -euo pipefail
cd "$(dirname "$0")/../.."

CALICO_VERSION=v3.33.1
K3S_IMAGE=docker.io/rancher/k3s:v1.36.8-k3s1

kind=${1:?calico or k3s}
# Unique, so that cleaning up can never delete a cluster of another run.
name=k8s-essentials-isolation-$$
context=k8s-essentials-isolation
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
  kubectl config rename-context "kind-$name" "$context"
  kubectl apply --server-side -f "https://raw.githubusercontent.com/projectcalico/calico/$CALICO_VERSION/manifests/calico.yaml" >/dev/null
}

create_k3s() {
  "$engine" run -d --name "$name" --privileged --tmpfs /run --tmpfs /var/run -v /var/lib/rancher -p 127.0.0.1:16443:6443 \
    "$K3S_IMAGE" server --cluster-init --tls-san 127.0.0.1 --kubelet-arg=feature-gates=KubeletInUserNamespace=true >/dev/null
  # Rootless engines often lack the cpuset cgroup that k3s needs.
  retry "$engine" exec "$name" test -s /etc/rancher/k3s/k3s.yaml 2>/dev/null || { "$engine" logs "$name" 2>&1 | tail; return 1; }
  "$engine" exec "$name" cat /etc/rancher/k3s/k3s.yaml | sed 's/:6443/:16443/' >"$KUBECONFIG"
  kubectl config rename-context default "$context"
}

"create_$kind"
retry kubectl get serviceaccount default >/dev/null
kubectl wait --for=condition=Ready node --all --timeout=180s
cp -r test/e2e/isolation "$work/config"
certificates=""
if [ "$kind" = k3s ]; then
  tls=/var/lib/rancher/k3s/server/tls/etcd
  certificates=", caCertPath: $tls/server-ca.crt, clientCertPath: $tls/client.crt, clientKeyPath: $tls/client.key"
fi
# The rule always matches, because a new etcd has nothing to give back.
echo "etcd-defrag: {enabled: true, values: {defragRule: dbSize > 0$certificates}}" >>"$work/config/operators.yaml"
bin/k8s-essentials apply "$work/config" --yes
kubectl apply -f test/e2e/isolation/pods.yaml
for namespace in red-one red-two blue green-one green-two default; do kubectl wait -n "$namespace" --for=condition=Ready pod/web --timeout=180s; done
retry kubectl wait -A --for=condition=Ready pod -l app.kubernetes.io/name=traefik --timeout=120s

echo "== Etcd"
kubectl create job -n etcd-defrag now --from=cronjob/etcd-defrag
kubectl wait -n etcd-defrag --for=condition=Complete job/now --timeout=120s
kubectl logs -n etcd-defrag job/now | grep "Finished defragmenting"

address() { kubectl get pod -n "$1" "${3:-web}" ${2:+-l "$2"} -o jsonpath='{.status.podIP}'; }
connect() { kubectl exec -n "$1" web -- /agnhost connect --timeout=3s "$2" 2>"$work/connect"; }
allowed() { echo "allowed: $1 -> $3"; retry connect "$1" "$2"; }
denied() { echo "denied: $1 -> $3"; if connect "$1" "$2"; then echo "It connected" >&2; return 1; fi; grep -qE "TIMEOUT|REFUSED" "$work/connect" || { cat "$work/connect" >&2; return 1; }; }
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

echo "== Default deny"
denied green-one "$(address green-two):8080" "its other namespace"
denied green-one 1.1.1.1:443 "the internet"
denied green-one "$traefik:8000" "the ingress controller"
denied default "$(address green-one):8080" "an isolated tenant"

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

echo "== Credentials"
access() { bin/k8s-essentials access "$@"; }
login() { local file=$1; shift; kubectl --kubeconfig "$work/$file" "$@"; }
identity() { access list "$work/config" | awk -v name="$1" '$2 ~ "^" name "-" { print $2 }'; }
rejected_soon() { ! "$@" >/dev/null 2>&1; }

access add-user "$work/config" red carol@example.com --yes --out "$work/carol" >/dev/null
retry login carol get pods
login carol auth can-i --quiet create deployments
rejected "new editor in another tenant" login carol get pods -n blue
access add-pipeline "$work/config" red gitlab --yes --out "$work/gitlab" >/dev/null
retry login gitlab get pods
rejected "pipeline in another tenant" login gitlab get pods -n blue
rejected "pipeline entering a pod" login gitlab exec web -- true
access list "$work/config"

access rotate "$work/config" red "$(identity carol@example.com)" --keep-old --yes --out "$work/carol-new" >/dev/null
retry login carol-new get pods
login carol get pods >/dev/null
old=$(identity carol@example.com | head -1)
access revoke "$work/config" red "$old" --yes >/dev/null
echo "revoked: one of two certificates"
retry rejected_soon login carol get pods
login carol-new get pods >/dev/null

access rotate "$work/config" red "$(identity gitlab)" --yes --out "$work/gitlab-new" >/dev/null
echo "rotated: the pipeline's old token"
retry rejected_soon login gitlab get pods
login gitlab-new get pods >/dev/null
access kubeconfig "$work/config" red "$(identity gitlab)" --out - | diff - "$work/gitlab-new"
access revoke "$work/config" red "$(identity gitlab)" --yes >/dev/null
retry rejected_soon login gitlab-new get pods
test -z "$(kubectl get certificatesigningrequest -o name | grep k8s-essentials || true)"

echo "== Removing a tenant"
helm uninstall tenant-red -n k8s-essentials
kubectl get pod web -n red-one
# From a namespace with no policy of its own, so only the retained one can block this.
denied default "$(address red-one):8080" "a removed tenant's pods"
rejected "editor of a removed tenant" as ann@example.com-aaaaaa get pods -n red-one
echo "Isolation holds on $kind."
