.PHONY: build ui dist test lint validate charts mirrors e2e isolation

build: ui
	CGO_ENABLED=0 go build -trimpath -o bin/k8s-essentials ./cmd/k8s-essentials

ui: web/node_modules
	npm --prefix web run build

web/node_modules: web/package-lock.json
	npm --prefix web ci
	touch $@

# Set VERSION to the release, such as v0.1.0.
dist: ui
	rm -rf dist && mkdir dist
	for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do \
	  os=$${platform%/*} arch=$${platform#*/}; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w -X main.release=$(VERSION)" -o dist/k8s-essentials ./cmd/k8s-essentials && \
	  tar -C dist -czf dist/k8s-essentials-$$os-$$arch.tar.gz k8s-essentials || exit 1; \
	done
	rm dist/k8s-essentials
	helm package charts/platform charts/tenant --destination dist
	cd dist && sha256sum * > checksums.txt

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

mirrors:
	test/mirrors.sh

e2e: build
	test/e2e/run.sh

# Set CLUSTER to calico or k3s.
isolation: build
	test/e2e/isolation.sh $(or $(CLUSTER),calico)
