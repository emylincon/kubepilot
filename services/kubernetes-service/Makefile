.PHONY: help fmt lint test build run clean

BINARY := bin/kubernetes-service

help: ## Show available Make targets for kubernetes-service
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

fmt: ## Format Go source files
	gofmt -l -w .

lint: ## Run go vet and golangci-lint
	go vet ./...
	golangci-lint run ./...

test: ## Run unit tests with race detector and coverage
	go test -race -v -cover ./...

build: ## Build the server binary
	go build -o $(BINARY) ./cmd/server

run: ## Run the server locally
	go run ./cmd/server

clean: ## Remove build artifacts
	rm -rf bin
