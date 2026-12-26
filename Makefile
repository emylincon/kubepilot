.PHONY: help cluster-create cluster-delete cluster-status lint test build clean dev dev-k8s dev-ai dev-frontend contracts-validate

K8S_SERVICE_DIR := services/kubernetes-service
AI_SERVICE_DIR := services/ai-service
FRONTEND_DIR := frontend
KIND_DIR := infrastructure/local/kind

help: ## Show available Make targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-20s %s\n", $$1, $$2}'

cluster-create: ## Create the local Kind Kubernetes cluster
	$(KIND_DIR)/create.sh

cluster-delete: ## Delete the local Kind Kubernetes cluster
	$(KIND_DIR)/delete.sh

cluster-status: ## Show status of the local Kind Kubernetes cluster
	$(KIND_DIR)/status.sh

lint: contracts-validate ## Run linters across implemented services and contracts
	$(MAKE) -C $(K8S_SERVICE_DIR) lint
	uv run --directory $(AI_SERVICE_DIR) ruff check app tests
	uv run --directory $(AI_SERVICE_DIR) ruff format --check app tests
	uv run --directory $(AI_SERVICE_DIR) mypy --strict app tests
	npm --prefix $(FRONTEND_DIR) run lint
	npm --prefix $(FRONTEND_DIR) run typecheck

test: ## Run unit tests across implemented services and local infrastructure
	$(MAKE) -C $(K8S_SERVICE_DIR) test
	uv run --directory $(AI_SERVICE_DIR) pytest
	npm --prefix $(FRONTEND_DIR) run test
	python3 -m unittest discover -s infrastructure/tests -p "test_*.py"

build: ## Build implemented services
	$(MAKE) -C $(K8S_SERVICE_DIR) build
	npm --prefix $(FRONTEND_DIR) run build

clean: ## Remove build artifacts
	$(MAKE) -C $(K8S_SERVICE_DIR) clean
	rm -rf $(FRONTEND_DIR)/dist

dev: ## Start the full local stack with Docker Compose
	docker compose up --build

dev-k8s: ## Run the Go Kubernetes service locally
	$(MAKE) -C $(K8S_SERVICE_DIR) run

dev-ai: ## Run the Python AI service locally
	uv run --directory $(AI_SERVICE_DIR) python -m app.main

dev-frontend: ## Run the React frontend locally
	npm --prefix $(FRONTEND_DIR) run dev

contracts-validate: ## Validate OpenAPI specifications
	uvx openapi-spec-validator==0.9.0 contracts/openapi/*.yaml
