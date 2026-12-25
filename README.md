# kubepilot

AI-Powered Kubernetes Troubleshooting and Operations Platform

KubePilot is in early development. The Go Kubernetes service and the Python AI service are scaffolds
that currently provide health endpoints only. The React frontend is a layout shell that is not
connected to them yet. See the [project plan](plans/project.md).

## Architecture

Solid boxes exist as scaffolds. Dashed boxes and all connections are planned.

```mermaid
flowchart LR
  ui["Frontend<br/>React, TypeScript"]
  proxy["Reverse proxy<br/>single API origin"]
  k8s["Kubernetes service<br/>Go"]
  ai["AI service<br/>Python"]
  cluster["Kubernetes, Prometheus, Loki"]
  llm["LLM provider"]
  db[("PostgreSQL")]

  ui -.->|"REST, SSE"| proxy
  proxy -.->|REST| k8s
  proxy -.->|"REST, SSE"| ai
  ai -.->|"typed tools over REST"| k8s
  k8s -.-> cluster
  ai -.-> llm
  ai -.-> db

  classDef planned stroke-dasharray: 5 5
  class proxy,cluster,llm,db planned
```

Only the Kubernetes service accesses the cluster; the AI service holds no Kubernetes credentials.
See [ADR 0001](docs/decisions/0001-service-boundaries.md) and
[ADR 0002](docs/decisions/0002-thin-reverse-proxy-and-sse.md) for the reasoning.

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

With Node.js 22 installed, start the frontend from the repository root in another terminal, then
open `http://localhost:5173`:

```bash
npm --prefix frontend ci
make dev-frontend
```

## Documentation

- [Kubernetes service development](docs/development/kubernetes-service.md)
- [AI service development](docs/development/ai-service.md)
- [Frontend development](docs/development/frontend.md)
- [Kubernetes service OpenAPI specification](contracts/openapi/kubernetes-service.yaml)
- [AI service OpenAPI specification](contracts/openapi/ai-service.yaml)
- [Architecture decision records](docs/decisions/README.md)
- [Cursor configuration](docs/development/cursor-configuration.md)
