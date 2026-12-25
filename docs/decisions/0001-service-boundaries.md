# 0001: Separate Frontend, Kubernetes and AI Services

- **Status:** Accepted
- **Date:** 2026-12-24
- **Issue / PR:** [#3](https://github.com/emylincon/kubepilot/issues/3)

## Context

KubePilot combines a web interface, privileged access to Kubernetes, and LLM-driven investigation.
These have different security needs and different ecosystems: `client-go` is the official Kubernetes
Go client, while LangGraph and most LLM tooling are strongest in Python.

The AI service processes untrusted input such as logs, annotations and model output. If it also held
cluster credentials, a successful prompt injection could act directly on the cluster.

## Decision

Build three independently deployable components in one monorepo:

- **Frontend (`frontend/`, React and TypeScript):** presentation, user interaction and approval UI.
- **Kubernetes service (`services/kubernetes-service/`, Go):** all Kubernetes, Prometheus and Loki
  access, and execution of approved operations. It contains no AI logic and does not depend on the
  AI service.
- **AI service (`services/ai-service/`, Python):** agent workflow, LLM providers, RAG,
  investigations and conversations. It holds no Kubernetes credentials and reaches the cluster only
  through the Go service's API.

Services communicate through documented REST/JSON APIs and never import each other's code.

## Alternatives Considered

- **Single Python backend:** fewer moving parts, but puts cluster credentials in the same process as
  LLM output and gives up `client-go` informers and shared caches.
- **Single Go backend:** one backend language, but gives up LangGraph and the wider Python AI
  ecosystem.
- **Message broker between services:** decouples services, but adds infrastructure that the first
  release does not need.

## Consequences

### Positive

- Cluster access is enforced in one service, outside the AI's control.
- The Kubernetes service is useful and testable without any AI component.
- Each service can use the best-suited ecosystem and be deployed separately.

### Negative / Trade-offs

- Three toolchains must be maintained in development and CI.
- API contracts must be kept in sync, which requires OpenAPI specifications and contract tests.
- Investigations incur extra network calls and must handle the Go service being unavailable.
- The boundary limits, but does not remove, prompt injection risk. The Go API must still validate
  and authorise every request.
