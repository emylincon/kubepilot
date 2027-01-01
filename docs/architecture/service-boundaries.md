# Service Boundaries

KubePilot enforces strict separation between presentation, cluster integration, and AI reasoning so
that privileged Kubernetes access stays isolated from untrusted inputs and LLM output. See
[ADR 0001](../decisions/0001-service-boundaries.md) and
[ADR 0003](../decisions/0003-single-owner-database-tables.md) for the underlying decisions.

## Component responsibilities and prohibitions

| Component               | Owns                                                                                       | Must never                                                                     |
| ----------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------ |
| Frontend (`frontend/`)  | Presentation, user interaction, cluster/namespace selection, approval UI                   | Call Kubernetes, Prometheus, Loki, an LLM, or PostgreSQL directly              |
| Reverse proxy (`proxy`) | Single browser origin, path-based routing, SSE passthrough                                 | Contain business logic, aggregate responses, or mutate payloads                |
| Kubernetes service (Go) | All Kubernetes, Prometheus, and Loki access; normalisation; approved remediation execution | Contain AI logic, depend on `ai-service`, or expose Secret values              |
| AI service (Python)     | LangGraph workflow, LLM providers, RAG, investigations, conversations, incident summaries  | Hold Kubernetes credentials, import a Kubernetes client, or run shell commands |

Cross-cutting rules:

- Services communicate only through documented HTTP/JSON APIs (and SSE for server-to-browser
  streaming). Never import code across services.
- Cluster-scoped APIs and data carry `cluster_id` even while only one local cluster is supported.
- No message broker or additional datastore is introduced without an ADR.

## Trust boundaries

The diagram below shows where trust changes across the system. Solid boxes and arrows are
implemented (while the responsibilities listed inside the boxes describe the target design); dashed
boxes and arrows are planned.

```mermaid
flowchart TB
  subgraph untrusted_client["Browser (Untrusted Client Input)"]
    ui["Frontend SPA"]
  end

  subgraph edge["Single Origin Edge"]
    proxy["Nginx Reverse Proxy<br/>(routing only)"]
  end

  subgraph ai_zone["AI Trust Zone (No Cluster Credentials)"]
    ai["AI Service (Python)<br/>Validates HTTP input, tool args,<br/>and structured LLM output"]
  end

  subgraph k8s_zone["Cluster Trust Zone (Least-Privilege RBAC)"]
    k8s["Kubernetes Service (Go)<br/>Validates requests, enforces RBAC,<br/>revalidates and executes remediations"]
  end

  subgraph data_zone["Persistence (Running, Not Yet Connected)"]
    db[("PostgreSQL + pgvector<br/>Single-owner tables")]
  end

  subgraph ext_untrusted["External / Untrusted Data Sources"]
    cluster["Kubernetes API<br/>(logs, events, annotations are untrusted)"]
    obs["Prometheus, Loki<br/>(metrics and logs are untrusted)"]
    llm["LLM Provider (OpenAI / Ollama)<br/>(redacted outbound; untrusted output)"]
  end

  ui -->|"HTTP (static SPA; scope, overview,<br/>and clusters view reads today)"| proxy
  ui -.->|"Other API calls and SSE"| proxy
  proxy -->|"REST (health, readiness, cluster metadata,<br/>namespaces, nodes, pods, container logs, deployments,<br/>services, workload health, events today)"| k8s
  proxy -->|"REST (health and readiness today)"| ai

  ai -.->|"Narrow typed tools (REST)"| k8s
  ai -.->|"Redacted prompts / untrusted output"| llm
  ai -.->|"Owned tables only"| db

  k8s -->|"GET /version; list Namespaces, Services, ReplicaSets;<br/>get Endpoints, Pod logs; list/watch Pods, Deployments,<br/>Nodes, Events (kubeconfig or service account)"| cluster
  k8s -.->|"Read-only RBAC (Phases 1–5)<br/>Scoped writes (Phase 6+)"| cluster
  k8s -.->|"Bounded queries"| obs
  k8s -.->|"Owned tables only"| db

  classDef planned stroke-dasharray: 5 5
  class obs,llm planned
```

The Kubernetes service is the only component that loads cluster credentials, from a kubeconfig or a
mounted service account. It returns fixed messages for Kubernetes API errors and logs only the
mapped error code and status, so upstream error text does not reach clients or request logs.

Its informers need only cluster-wide `list` and `watch` on Pods, Deployments, Nodes, and Events.
On-demand requests need `list` on Namespaces, Services, and ReplicaSets, and `get` on Endpoints and
the `pods/log` subresource (see
[Kubernetes authentication](../development/kubernetes-service.md#kubernetes-authentication)). None
of them reads Secrets. `infrastructure/local/manifests/rbac.yaml` grants a dedicated service account
exactly these permissions (see
[RBAC manifests](../development/kubernetes-service.md#rbac-manifests)).

Pod responses include container state and termination messages, and a pod-level message from the pod
status or `PodScheduled` condition. A workload can write its own termination message, and Kubernetes
can fill it from the end of the container log. The Kubernetes service therefore replaces secret-like
values in these messages with `[REDACTED]`, then limits each message to 512 bytes, before returning
them from the pod list and detail endpoints
([ADR 0006](../decisions/0006-pod-container-message-redaction.md)). Pattern matching cannot detect
every secret, so still treat these fields as untrusted and potentially sensitive. Pod responses do
not include environment variables, volumes, or annotations.

Container log responses return what the workload wrote, limited in size but without redaction. An
application can log credentials or personal data, and an attacker who can influence its output can
place prompt-injection text there. Treat the content as untrusted and potentially sensitive, and
redact it before sending it to an external LLM. The Kubernetes service never writes log content to
its own logs. The API has no authentication yet, so any client that can reach it can read the logs
of any pod that the service's credentials can access.

Deployment responses include condition messages as Kubernetes reports them, so treat those as
untrusted too. Deployment and rollout history responses include container images but not the rest of
the pod template. Service and endpoint responses expose internal IP addresses and node names.

Event responses include `reason`, `message`, and source fields as Kubernetes reports them, without
redaction. Any client that can create events in the cluster controls that text, and messages can
quote workload output such as failed probe responses. Treat events as untrusted and potentially
sensitive, and redact them before sending them to an external LLM.

In Docker Compose, only the `kubernetes-service` container mounts the kubeconfig, read-only. That
file holds Kind's administrator credentials for the local cluster, so the read-only RBAC manifests
are not enforced there. See [Kubernetes access](../development/local-stack.md#kubernetes-access).

These invariants must hold as the planned connections are implemented. Most have no code to enforce
them yet:

- **Input validation everywhere:** HTTP requests, AI tool arguments, LLM outputs, and upstream
  responses are validated at each boundary. Raw `client-go`, ORM, or LLM SDK types are never exposed
  through an API.
- **Prompt-injection containment:** Container logs, Kubernetes events, annotations, runbooks, and
  LLM outputs are treated as untrusted input. Permissions are enforced in Go code, never through
  prompts alone.
- **No Secret values:** The Kubernetes service must not retrieve or expose Secret values through
  APIs, logs, or AI tools.
- **External LLM redaction:** Sensitive infrastructure data must be redacted before being sent to an
  external LLM provider (such as OpenAI). From Phase 3, `ai-service` must apply this to all
  untrusted input, including container logs, events, and pod and container messages that the
  Kubernetes service has already redacted.
- **Approval separation:** The AI service proposes remediations through the Go API, but cannot write
  approval state or execute cluster changes.

## Database table ownership

All schema changes live in `database/migrations/` (not yet created). Each table has exactly one
owning service that writes to it; other services must use the owner's HTTP API
([ADR 0003](../decisions/0003-single-owner-database-tables.md)).

| Owning service         | Planned tables                                                                                                                  | Rationale                                                                        |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Kubernetes service     | `clusters`, `remediation_requests`                                                                                              | Keeps cluster metadata and remediation validation, approval, and audit in Go     |
| AI service             | `conversations`, `messages`, `investigations`, `investigation_evidence`, `incidents`, `knowledge_documents`, `knowledge_chunks` | Keeps investigation state, chat history, incidents, and `pgvector` RAG in Python |
| Deferred (Phase 7 ADR) | `users`                                                                                                                         | Ownership will be decided by ADR before authentication is implemented in Phase 7 |

Per [ADR 0003](../decisions/0003-single-owner-database-tables.md), table ownership should be
enforced with separate per-service PostgreSQL roles when the first migrations are introduced.

> **Current status:** `docker-compose.yml` passes `DATABASE_URL` and LLM environment variables to
> `ai-service` and waits for `postgres` to be healthy, but
> `services/ai-service/app/config/settings.py` currently reads only `AI_SERVICE_HOST`,
> `AI_SERVICE_PORT`, `APP_ENV`, and `LOG_LEVEL`. Neither backend service opens a database connection
> yet.
