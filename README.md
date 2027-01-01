# kubepilot

AI-Powered Kubernetes Troubleshooting and Operations Platform

KubePilot is in early development. The Go Kubernetes service connects to one cluster, reports its
metadata and readiness, and lists its namespaces, nodes, pods, deployments and services. It assesses
node, pod and deployment health, including failures such as `CrashLoopBackOff` and `OOMKilled`, and
reports deployment rollout history, service endpoints and a workload health summary. It retrieves
bounded container logs on demand, including those of a previous container instance, and lists recent
Kubernetes events with filters for the affected object and event type. The Python AI service is a
scaffold that provides health endpoints only. The React frontend has routed navigation, cluster and
namespace selectors, a connection status, an overview dashboard showing cluster details, workload
health and recent events, and a clusters view listing clusters, nodes and namespaces; its other
views are still placeholders. Docker Compose defines all three with PostgreSQL behind a reverse
proxy. See the [project plan](plans/project.md).

## Architecture

Solid boxes and connections are implemented. Dashed boxes and connections are planned.

```mermaid
flowchart LR
  browser["Browser"]
  proxy["Reverse proxy<br/>Nginx, single origin"]
  ui["Frontend<br/>React, TypeScript"]
  k8s["Kubernetes service<br/>Go"]
  ai["AI service<br/>Python"]
  db[("PostgreSQL<br/>pgvector")]
  cluster["Kubernetes API"]
  obs["Prometheus, Loki"]
  llm["LLM provider"]

  browser -->|HTTP| proxy
  proxy -->|"/"| ui
  proxy -->|"other /api/v1/* (REST)"| k8s
  proxy -->|"AI health and readiness (REST)"| ai
  proxy -.->|"investigations, conversations, chat (REST, SSE)"| ai
  ai -.->|"typed tools over REST"| k8s
  ai -.->|SQL| db
  k8s -.->|SQL| db
  k8s -->|"client-go (version check, on-demand reads, informers)"| cluster
  k8s -.-> obs
  ai -.-> llm

  classDef planned stroke-dasharray: 5 5
  class obs,llm planned
```

The proxy routes for investigations, conversations and chat are configured, but the AI service does
not implement those endpoints yet. PostgreSQL runs in the local stack, but no service connects to it
yet.

Only the Kubernetes service accesses the cluster; the AI service holds no Kubernetes credentials.
See [ADR 0001](docs/decisions/0001-service-boundaries.md),
[ADR 0002](docs/decisions/0002-thin-reverse-proxy-and-sse.md) and
[ADR 0004](docs/decisions/0004-nginx-reverse-proxy-and-routing.md) for the reasoning.

## Quick start

With Docker running, and Docker Compose v2 and [Kind](https://kind.sigs.k8s.io/) installed, create a
local cluster and start the full stack from the repository root:

```bash
make cluster-create && make dev
```

Open `http://localhost:3000`, or check the cluster connection through the proxy from another
terminal:

```bash
curl http://localhost:3000/api/v1/cluster
curl http://localhost:3000/api/v1/k8s/ready
```

To browse the API contracts, open the development-only viewer at `http://localhost:3000/docs`. See
[API contract viewer](docs/development/local-stack.md#api-contract-viewer).

Every Compose setting has a local default, so no `.env` file is needed. Press `Ctrl+C` to stop the
stack, and run `make cluster-delete` to delete the cluster.

> **Existing Kind clusters:** if you created the cluster before Compose supported cluster access,
> run `make cluster-delete && make cluster-create` once. This deletes everything in the cluster. See
> [Kubernetes access](docs/development/local-stack.md#kubernetes-access), which also covers Docker
> Engine on Linux.

To run the Kubernetes service on the host instead, with Go installed and the cluster running:

```bash
KUBERNETES_CONTEXT=kind-kubepilot make dev-k8s
```

Then check it directly, because the proxy does not route to it:

```bash
curl http://localhost:8080/api/v1/cluster
```

See [local stack development](docs/development/local-stack.md) for configuration, routing and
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
