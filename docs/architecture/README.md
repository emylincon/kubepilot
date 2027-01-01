# KubePilot Architecture

KubePilot is a polyglot Kubernetes troubleshooting and operations platform built from three
independently deployable application components behind a thin Nginx reverse proxy.

> **Current status (Phase 1 in progress):** The Go Kubernetes service connects to one Kubernetes
> cluster and implements `GET /api/v1/health`, `GET /api/v1/ready`, `GET /api/v1/cluster`,
> `GET /api/v1/clusters`, `GET /api/v1/namespaces`, `GET /api/v1/nodes`, `GET /api/v1/pods`,
> `GET /api/v1/pods/{namespace}/{name}`, `GET /api/v1/pods/{namespace}/{name}/logs`,
> `GET /api/v1/deployments`, `GET /api/v1/deployments/{namespace}/{name}`,
> `GET /api/v1/deployments/{namespace}/{name}/history`, `GET /api/v1/services`,
> `GET /api/v1/services/{namespace}/{name}/endpoints`, `GET /api/v1/workloads/health`, and
> `GET /api/v1/events`. It caches Pods, Deployments, Nodes, and Events through informers. The Python
> AI service is a scaffold that implements health and readiness only. The React frontend uses
> client-side routing. It calls `GET /api/v1/clusters` and `GET /api/v1/namespaces` for its scope
> selectors and clusters view, `GET /api/v1/nodes` for its overview dashboard and clusters view, and
> `GET /api/v1/workloads/health` and `GET /api/v1/events` for its overview dashboard. Its other
> views are still placeholders. PostgreSQL (`pgvector`) runs in Docker Compose, but
> `database/migrations/` does not exist yet and no service connects to PostgreSQL, Prometheus, Loki,
> or an LLM provider.

## Documents in this section

- [Service Boundaries](service-boundaries.md): component responsibilities, prohibitions, trust
  boundaries, and database table ownership.
- [Data Flows](data-flows.md): request and streaming flows for cluster metadata, readiness, informer
  caches, resource discovery, frontend scope selection, the overview dashboard, the clusters view,
  container logs, workload health and events, planned resource queries, AI investigations, and
  human-approved remediation.

Related references:

- [Architecture Decision Records](../decisions/README.md) (especially
  [ADR 0001](../decisions/0001-service-boundaries.md),
  [ADR 0002](../decisions/0002-thin-reverse-proxy-and-sse.md),
  [ADR 0003](../decisions/0003-single-owner-database-tables.md),
  [ADR 0004](../decisions/0004-nginx-reverse-proxy-and-routing.md),
  [ADR 0005](../decisions/0005-resource-pagination-and-filtering.md), and
  [ADR 0006](../decisions/0006-pod-container-message-redaction.md))
- [Kubernetes service OpenAPI specification](../../contracts/openapi/kubernetes-service.yaml)
- [AI service OpenAPI specification](../../contracts/openapi/ai-service.yaml)
- [Local stack development](../development/local-stack.md)

## System components

Solid boxes and arrows represent implemented components and connections. In Docker Compose, the
Kubernetes service reaches the local Kind cluster with a kubeconfig mounted read-only (see
[local stack development](../development/local-stack.md#kubernetes-access)). Dashed boxes and arrows
represent planned components and connections from [`plans/project.md`](../../plans/project.md).

```mermaid
flowchart LR
  browser["Browser"]

  subgraph stack["Local Docker Compose Stack"]
    proxy["Reverse Proxy<br/>Nginx (unprivileged)<br/>:8080 (host :3000)"]
    ui["Frontend<br/>React + TypeScript<br/>Nginx SPA :8080"]
    k8s["Kubernetes Service<br/>Go (net/http)<br/>:8080"]
    ai["AI Service<br/>Python (FastAPI)<br/>:8082"]
    db[("PostgreSQL + pgvector<br/>:5432")]
  end

  subgraph external["External / Target Infrastructure"]
    cluster["Kubernetes API<br/>(Kind / EKS / GKE)"]
    prom["Prometheus"]
    loki["Loki"]
    llm["LLM Provider<br/>(OpenAI / Ollama)"]
  end

  browser -->|"HTTP (single origin)"| proxy
  proxy -->|"/"| ui
  proxy -->|"/api/v1/k8s/health, /ready"| k8s
  proxy -->|"/api/v1/ai/health, /ready"| ai
  proxy -->|"other /api/v1/* (REST)"| k8s
  proxy -.->|"/api/v1/investigations, /conversations, /chat (REST, SSE)"| ai

  ai -.->|"Typed tools (REST)"| k8s
  ai -.->|"SQL (owned tables)"| db
  k8s -.->|"SQL (owned tables)"| db

  k8s -->|"client-go: GET /version, on-demand reads,<br/>informer list/watch<br/>(mounted kubeconfig, TLS)"| cluster
  k8s -.->|"HTTP API"| prom
  k8s -.->|"HTTP API"| loki
  ai -.->|"HTTPS / HTTP"| llm

  classDef planned stroke-dasharray: 5 5
  class prom,loki,llm planned
```

| Component          | Path                           | Runtime                                             | Primary role                                                                                             |
| ------------------ | ------------------------------ | --------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| Reverse proxy      | `infrastructure/local/proxy/`  | `nginxinc/nginx-unprivileged:1.27.4-alpine`         | Single browser origin; path routing and SSE passthrough; dev-only API contract viewer; no business logic |
| Frontend           | `frontend/`                    | React, TypeScript, Vite, Nginx SPA container        | Operations dashboard, AI assistant UI, incident views, and remediation approval UI                       |
| Kubernetes service | `services/kubernetes-service/` | Go `net/http` (`ServeMux`), `log/slog`, `client-go` | Authoritative gateway to Kubernetes, Prometheus, and Loki; executes approved operations                  |
| AI service         | `services/ai-service/`         | Python, FastAPI, Uvicorn                            | LangGraph investigation workflow, LLM provider abstraction, RAG, and conversations                       |
| PostgreSQL         | `docker-compose.yml`           | `pgvector/pgvector:0.8.0-pg17`                      | Relational persistence and `pgvector` semantic search (no active connections yet)                        |

## Reverse proxy routing

The browser communicates with a single origin (`http://localhost:3000` locally, configurable via
`PROXY_PORT`). Routing is defined in
[`infrastructure/local/proxy/nginx.conf`](../../infrastructure/local/proxy/nginx.conf) and governed
by [ADR 0002](../decisions/0002-thin-reverse-proxy-and-sse.md) and
[ADR 0004](../decisions/0004-nginx-reverse-proxy-and-routing.md).

The proxy forwards `Host`, `X-Real-IP`, `X-Forwarded-For`, `X-Forwarded-Proto`, and `X-Request-ID`
to upstreams. Both backend services validate `X-Request-ID` (or generate a UUID when absent or
invalid) and echo it in response headers and structured logs.

| Nginx `location`            | Upstream target                                | Proxy behaviour                                                                         | Backend status                                                                                                                                                                              |
| --------------------------- | ---------------------------------------------- | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `= /api/v1/ai/health`       | `http://ai-service:8082/api/v1/health`         | Exact match; rewrites path                                                              | Implemented                                                                                                                                                                                 |
| `= /api/v1/ai/ready`        | `http://ai-service:8082/api/v1/ready`          | Exact match; rewrites path                                                              | Implemented                                                                                                                                                                                 |
| `= /api/v1/k8s/health`      | `http://kubernetes-service:8080/api/v1/health` | Exact match; rewrites path                                                              | Implemented                                                                                                                                                                                 |
| `= /api/v1/k8s/ready`       | `http://kubernetes-service:8080/api/v1/ready`  | Exact match; rewrites path                                                              | Implemented                                                                                                                                                                                 |
| `^~ /api/v1/investigations` | `http://ai-service:8082`                       | HTTP/1.1, `Connection ""`, `proxy_buffering off`, `proxy_cache off`, 3600s read timeout | Planned (Phase 3+)                                                                                                                                                                          |
| `^~ /api/v1/chat`           | `http://ai-service:8082`                       | HTTP/1.1, `Connection ""`, `proxy_buffering off`, `proxy_cache off`, 3600s read timeout | Planned (Phase 3+)                                                                                                                                                                          |
| `^~ /api/v1/conversations`  | `http://ai-service:8082`                       | HTTP/1.1, `Connection ""`, `proxy_buffering off`, `proxy_cache off`, 3600s read timeout | Planned (Phase 3+)                                                                                                                                                                          |
| `/api/v1/`                  | `http://kubernetes-service:8080`               | Default API fallback; HTTP/1.1                                                          | `/health`, `/ready`, `/cluster`, `/clusters`, `/namespaces`, `/nodes`, `/pods`, `/deployments`, `/services`, `/workloads/health`, `/events` implemented; other resources planned (Phase 1+) |
| `= /docs`                   | None (redirect)                                | 301 to `/docs/`                                                                         | Dev-only                                                                                                                                                                                    |
| `^~ /docs/openapi/`         | None (static files)                            | Serves `contracts/openapi/` with `Cache-Control: no-store`                              | Dev-only                                                                                                                                                                                    |
| `^~ /docs/`                 | None (static files)                            | Serves the Swagger UI page from `infrastructure/local/proxy/docs/`                      | Dev-only                                                                                                                                                                                    |
| `/`                         | `http://frontend:8080`                         | HTTP/1.1; frontend Nginx serves SPA with `try_files $uri $uri/ /index.html`             | Implemented                                                                                                                                                                                 |

The proxy resolves `kubernetes-service` at request time through Docker's DNS, so it starts even when
that service is down. Kubernetes routes then return 502, while the frontend and AI routes keep
working.

Because `/api/v1/` falls back to `kubernetes-service`, any new top-level resource prefix added to
`ai-service` must also get a matching `location` block in `infrastructure/local/proxy/nginx.conf`.

The `/docs` routes exist only in the local proxy and must not be exposed in production manifests.
The proxy serves these files itself, without an additional application service. See
[API contract viewer](../development/local-stack.md#api-contract-viewer) for usage and limitations.
