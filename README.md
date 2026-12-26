# kubepilot

AI-Powered Kubernetes Troubleshooting and Operations Platform

KubePilot is in early development. The Go Kubernetes service and the Python AI service are scaffolds
that currently provide health endpoints only. The React frontend is a layout shell that makes no API
calls yet. Docker Compose runs all three with PostgreSQL behind a reverse proxy. See the
[project plan](plans/project.md).

## Architecture

Solid boxes and connections exist in the local stack. Dashed boxes and connections are planned.

```mermaid
flowchart LR
  browser["Browser"]
  proxy["Reverse proxy<br/>Nginx, single origin"]
  ui["Frontend<br/>React, TypeScript"]
  k8s["Kubernetes service<br/>Go"]
  ai["AI service<br/>Python"]
  db[("PostgreSQL<br/>pgvector")]
  cluster["Kubernetes, Prometheus, Loki"]
  llm["LLM provider"]

  browser -->|HTTP| proxy
  proxy -->|"/"| ui
  proxy -->|"other /api/v1/* (REST)"| k8s
  proxy -->|"AI health and readiness (REST)"| ai
  proxy -.->|"investigations, conversations, chat (REST, SSE)"| ai
  ai -.->|"typed tools over REST"| k8s
  ai -.->|SQL| db
  k8s -.->|SQL| db
  k8s -.-> cluster
  ai -.-> llm

  classDef planned stroke-dasharray: 5 5
  class cluster,llm planned
```

The proxy routes for investigations, conversations and chat are configured, but the AI service does
not implement those endpoints yet. PostgreSQL runs in the local stack, but no service connects to it
yet.

Only the Kubernetes service accesses the cluster; the AI service holds no Kubernetes credentials.
See [ADR 0001](docs/decisions/0001-service-boundaries.md),
[ADR 0002](docs/decisions/0002-thin-reverse-proxy-and-sse.md) and
[ADR 0004](docs/decisions/0004-nginx-reverse-proxy-and-routing.md) for the reasoning.

## Quick start

With Docker and Docker Compose v2 installed and running, start the full stack from the repository
root:

```bash
make dev
```

Open `http://localhost:3000`, or check both backend services through the proxy from another
terminal:

```bash
curl http://localhost:3000/api/v1/k8s/health
curl http://localhost:3000/api/v1/ai/health
```

Every setting has a local default, so no `.env` file is needed. Press `Ctrl+C` to stop the stack.

With [Kind](https://kind.sigs.k8s.io/) also installed, manage a local Kubernetes cluster:

```bash
make cluster-create
make cluster-status
make cluster-delete
```

The stack does not connect to this cluster yet. See
[local stack development](docs/development/local-stack.md) for configuration, routing and
troubleshooting. To run one component without Docker, use its development guide below. Run
`make help` to list every target.

## Documentation

- [Architecture overview](docs/architecture/README.md)
- [Service boundaries](docs/architecture/service-boundaries.md)
- [Data flows](docs/architecture/data-flows.md)
- [Local stack development](docs/development/local-stack.md)
- [Kubernetes service development](docs/development/kubernetes-service.md)
- [AI service development](docs/development/ai-service.md)
- [Frontend development](docs/development/frontend.md)
- [Kubernetes service OpenAPI specification](contracts/openapi/kubernetes-service.yaml)
- [AI service OpenAPI specification](contracts/openapi/ai-service.yaml)
- [Architecture decision records](docs/decisions/README.md)
- [Cursor configuration](docs/development/cursor-configuration.md)
