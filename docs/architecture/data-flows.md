# Data Flows

This document describes KubePilot's three core runtime data flows.

> **Current status (Phase 0):** None of the three application flows below are implemented yet.
> Today, only health and readiness requests (`/api/v1/k8s/health`, `/api/v1/k8s/ready`,
> `/api/v1/ai/health`, `/api/v1/ai/ready`, plus `/api/v1/health` and `/api/v1/ready` via the
> `/api/v1/` fallback) and static SPA delivery (`/`) are active. Every sequence diagram below
> represents the **planned** target flow defined in [`plans/project.md`](../../plans/project.md) and
> [`AGENTS.md`](../../AGENTS.md).

## 1. Resource queries (Planned — Phases 1, 2, and 4)

The frontend queries Kubernetes resources, container logs, events, and observability metrics
exclusively through the reverse proxy and the Go Kubernetes service.

- Resource listings (Pods, Deployments, Nodes, Events) prefer `client-go` informer caches over
  repeated polling.
- Container logs are fetched on demand with bounded line and time limits.
- Prometheus metrics and Loki logs are queried and normalised by the Go service before returning
  JSON to the browser.

```mermaid
sequenceDiagram
  autonumber
  participant UI as Frontend (React)
  participant Proxy as Nginx Proxy
  participant Go as Kubernetes Service (Go)
  participant Cache as Informer Cache [Planned]
  participant K8s as Kubernetes API [Planned]
  participant Obs as Prometheus / Loki [Planned]

  Note over UI,Obs: Planned flow (Phases 1–2 for K8s resources, Phase 4 for Prometheus/Loki)

  UI->>Proxy: GET /api/v1/pods?namespace=... (X-Request-ID)
  Proxy->>Go: Forward /api/v1/pods (HTTP/1.1)
  Go->>Cache: Read normalised resource state
  Cache-->>Go: Cached Pods (synced via informers)
  Go-->>Proxy: 200 OK (JSON, bounded list + cursor)
  Proxy-->>UI: 200 OK

  opt On-demand logs or metrics
    UI->>Proxy: GET /api/v1/pods/{namespace}/{name}/logs
    Proxy->>Go: Forward request
    Go->>K8s: Fetch bounded container logs
    K8s-->>Go: Log excerpt
    Go-->>UI: 200 OK (via Proxy)

    UI->>Proxy: Metrics / aggregated log query
    Proxy->>Go: Forward request
    Go->>Obs: Bounded HTTP query
    Obs-->>Go: Raw query result
    Go->>Go: Normalise and bound result
    Go-->>UI: 200 OK (via Proxy)
  end
```

## 2. Investigations with SSE (Planned — Phases 3, 4, and 5)

An engineer starts an investigation or chat from the frontend. The reverse proxy routes
`/api/v1/investigations`, `/api/v1/conversations`, and `/api/v1/chat` to the Python AI service with
`proxy_buffering off` and `proxy_cache off` so Server-Sent Events (SSE) stream immediately.

- The LangGraph agent gathers evidence exclusively through narrow, validated tools calling the Go
  service's REST API.
- Every tool call and agent loop is bounded by timeouts and step limits.
- SSE streams operational progress (such as `tool_execution` steps) and concise summaries—never
  hidden model reasoning.
- Sensitive cluster data is redacted before calling an external LLM provider.
- Results, evidence, and conversation history are persisted by `ai-service` in its owned PostgreSQL
  tables.

```mermaid
sequenceDiagram
  autonumber
  participant UI as Frontend (React)
  participant Proxy as Nginx Proxy (SSE)
  participant AI as AI Service (FastAPI + LangGraph)
  participant Go as Kubernetes Service (Go)
  participant LLM as LLM Provider [Planned]
  participant DB as PostgreSQL (AI tables) [Planned]

  Note over UI,DB: Planned flow (Phases 3–5), proxy SSE routes are already configured

  UI->>Proxy: POST /api/v1/investigations (cluster_id, namespace, query)
  Proxy->>AI: Forward request
  AI->>DB: Create investigation record
  AI-->>UI: investigation_id (via Proxy)

  UI->>Proxy: GET /api/v1/investigations/{id}/events (Accept: text/event-stream)
  Proxy->>AI: Forward (proxy_buffering off, 3600s read timeout)

  loop Bounded LangGraph steps
    AI-->>UI: SSE progress event (step, status, message)
    AI->>Go: Typed tool call over REST (e.g. pod details, logs, events)
    Go-->>AI: Normalised, bounded evidence
    AI->>DB: Persist investigation_evidence
    AI->>LLM: Redacted evidence + structured output prompt
    LLM-->>AI: Structured output (untrusted)
    AI->>AI: Validate output, with bounded retries
  end

  AI->>DB: Save final report, root cause, and confidence (incidents from Phase 5)
  AI-->>UI: SSE completion event (structured report)
```

> **Note on `POST /api/v1/chat`:** As noted in
> [ADR 0002](../decisions/0002-thin-reverse-proxy-and-sse.md), the browser's native `EventSource`
> API supports only `GET` requests and cannot set custom headers, which affects how `POST /chat`
> streaming and Phase 7 authentication are implemented.

## 3. Remediation with approval and revalidation (Planned — Phase 6)

The AI service may propose a remediation, but it can never approve or execute it. Ownership of
`remediation_requests` sits in the Go Kubernetes service
([ADR 0003](../decisions/0003-single-owner-database-tables.md)) so that validation, approval
binding, revalidation, execution, and audit logging happen outside the AI service.

- Initial permitted operations are deliberately narrow (for example: restart a deployment, scale
  within configured limits, or update approved resource requests/limits). Arbitrary shell commands
  and unrestricted manifest application are prohibited.
- Approval is bound to the exact proposed operation and Kubernetes `resourceVersion`. Any change to
  the proposal or target resource invalidates the approval.

```mermaid
sequenceDiagram
  autonumber
  participant AI as AI Service (Python)
  participant UI as Frontend (Approval UI)
  participant Proxy as Nginx Proxy
  participant Go as Kubernetes Service (Go)
  participant DB as PostgreSQL (Go tables) [Planned]
  participant K8s as Kubernetes API [Planned]

  Note over AI,K8s: Planned flow (Phase 6), no remediation endpoints exist yet

  AI->>Go: Submit proposed remediation (operation, target, resourceVersion)
  Go->>Go: Validate operation type, scope, and limits
  Go->>DB: Insert remediation_requests (awaiting approval)
  Go-->>AI: Proposal recorded

  Note over UI: Engineer reviews the exact proposed changes
  alt Engineer rejects
    UI->>Proxy: Submit rejection
    Proxy->>Go: Reject remediation
    Go->>DB: Record rejection (audit trail)
    Go-->>UI: Rejected, nothing executed (via Proxy)
  else Engineer approves
    UI->>Proxy: Submit approval
    Proxy->>Go: Approve remediation (bound to operation + resourceVersion)
    Go->>DB: Record approved_by, approved_at
    Go->>K8s: Read current target resource
    K8s-->>Go: Current state and resourceVersion
    Go->>Go: Revalidate operation and resourceVersion
    alt Target unchanged and operation still valid
      Go->>K8s: Execute approved operation (conditional on resourceVersion)
      K8s-->>Go: Success, conflict (409), or failure
      Go->>DB: Record executed_at, execution_result (audit trail)
      Go-->>UI: Execution result, or new approval required on conflict (via Proxy)
    else Target changed or revalidation failed
      Go->>DB: Record invalidated approval (audit trail)
      Go-->>UI: Not executed, new approval required (via Proxy)
    end
  end
```
