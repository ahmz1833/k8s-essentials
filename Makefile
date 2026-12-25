.PHONY: build test lint validate charts e2e

build:
	CGO_ENABLED=0 go build -trimpath -o bin/k8s-essentials ./cmd/k8s-essentials

test:
	go test -race ./...

lint:
	golangci-lint run ./...

validate:
	go run ./cmd/k8s-essentials validate test/e2e/cluster $(wildcard examples/*)

charts:
	helm lint --strict charts/*
	helm unittest charts/*

e2e: build
	test/e2e/run.sh
