.PHONY: build ui test lint validate charts e2e isolation

build: ui
	CGO_ENABLED=0 go build -trimpath -o bin/k8s-essentials ./cmd/k8s-essentials

ui: web/node_modules
	npm --prefix web run build

web/node_modules: web/package-lock.json
	npm --prefix web ci
	touch $@

test: web/node_modules
	go test -race ./...
	npm --prefix web test

lint: web/node_modules
	golangci-lint run ./...
	npm --prefix web run lint

validate:
	go run ./cmd/k8s-essentials validate test/e2e/cluster test/e2e/isolation $(wildcard examples/*)

charts:
	helm lint --strict charts/platform
	helm lint --strict charts/tenant --values charts/tenant/tests/values.yaml
	helm unittest charts/*

e2e: build
	test/e2e/run.sh

# Set CLUSTER to calico or k3s.
isolation: build
	test/e2e/isolation.sh $(or $(CLUSTER),calico)
