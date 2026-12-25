#!/usr/bin/env bash
# Mirrors every image of every operator. The tool fails if a chart ends up with another image than expected.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -r examples/multitenant-paas "$work/all"
cat >>"$work/all/cluster.yaml" <<EOF
mirrors:
  - {from: docker.io, to: mirror.example.com}
  - {from: ghcr.io, to: mirror.example.com/ghcr}
  - {from: quay.io, to: mirror.example.com/quay}
  - {from: registry.k8s.io, to: mirror.example.com/k8s}
  - {from: registry.k8s.io/sig-storage, to: mirror.example.com/flat}
EOF
for file in catalog/operators/*.yaml; do
  name=$(basename "$file" .yaml)
  grep -q "^$name:" "$work/all/operators.yaml" || echo "$name: {enabled: true}" >>"$work/all/operators.yaml"
done
go run ./cmd/k8s-essentials --root . --clusters "$work" export all "$work/export" | tee "$work/output"
! grep "can't use the mirrors" "$work/output"
