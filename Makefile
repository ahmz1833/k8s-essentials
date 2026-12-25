.PHONY: build test lint validate

build:
	CGO_ENABLED=0 go build -trimpath -o bin/k8s-essentials ./cmd/k8s-essentials

test:
	go test -race ./...

lint:
	golangci-lint run ./...

validate:
	go run ./cmd/k8s-essentials validate
