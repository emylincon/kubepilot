.PHONY: help lint test build clean dev-k8s contracts-validate

K8S_SERVICE_DIR := services/kubernetes-service

help: ## Show available Make targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-20s %s\n", $$1, $$2}'

lint: contracts-validate ## Run linters across implemented services and contracts
	$(MAKE) -C $(K8S_SERVICE_DIR) lint

test: ## Run unit tests across implemented services
	$(MAKE) -C $(K8S_SERVICE_DIR) test

build: ## Build implemented services
	$(MAKE) -C $(K8S_SERVICE_DIR) build

clean: ## Remove build artifacts
	$(MAKE) -C $(K8S_SERVICE_DIR) clean

dev-k8s: ## Run the Go Kubernetes service locally
	$(MAKE) -C $(K8S_SERVICE_DIR) run

contracts-validate: ## Validate OpenAPI specifications
	uvx openapi-spec-validator==0.9.0 contracts/openapi/*.yaml
