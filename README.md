# kubepilot

AI-Powered Kubernetes Troubleshooting and Operations Platform

KubePilot is in early development. The Go Kubernetes service and the Python AI service are scaffolds
that currently provide health endpoints only; the frontend is planned. See the
[project plan](plans/project.md).

## Quick start

With Go 1.26 or later installed, start the Kubernetes service:

```bash
cd services/kubernetes-service
go run ./cmd/server
```

With Python 3.13 or later and [`uv`](https://docs.astral.sh/uv/) installed, start the AI service in
another terminal:

```bash
cd services/ai-service
uv run python -m app.main
```

Then check both services:

```bash
curl http://localhost:8080/api/v1/health
curl http://localhost:8082/api/v1/health
```

## Documentation

- [Kubernetes service development](docs/development/kubernetes-service.md)
- [AI service development](docs/development/ai-service.md)
- [Kubernetes service OpenAPI specification](contracts/openapi/kubernetes-service.yaml)
- [AI service OpenAPI specification](contracts/openapi/ai-service.yaml)
- [Architecture decision records](docs/decisions/README.md)
- [Cursor configuration](docs/development/cursor-configuration.md)
