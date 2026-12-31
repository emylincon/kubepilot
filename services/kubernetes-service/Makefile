.PHONY: help fmt lint test test-integration build run clean

BINARY := bin/kubernetes-service

help: ## Show available Make targets for kubernetes-service
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

fmt: ## Format Go source files
	gofmt -l -w .

lint: ## Run go vet and golangci-lint
	go vet -tags=integration ./...
	golangci-lint run --build-tags=integration ./...

test: ## Run unit tests with race detector and coverage
	go test -race -v -cover ./...

test-integration: ## Run opt-in Kind integration tests (requires a local Kind cluster)
	go test -tags=integration -race -v -count=1 -timeout=10m ./tests/...

build: ## Build the server binary
	go build -o $(BINARY) ./cmd/server

run: ## Run the server locally
	go run ./cmd/server

clean: ## Remove build artifacts
	rm -rf bin
