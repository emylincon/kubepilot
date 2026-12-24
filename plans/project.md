# KubePilot

## AI-Powered Kubernetes Troubleshooting and Operations Platform

**Document type:** Technical Project Specification and Agent Implementation Blueprint **Project
status:** Approved for development **Version:** 1.1 **Engineering standards:** See `AGENTS.md` in
the repository root **Project type:** Personal engineering / portfolio project **Architecture:**
Polyglot microservices (Go + Python + TypeScript) **Initial deployment:** Local Kubernetes using
Kind **Future deployment:** AWS EKS and Google GKE

---

## 1. Project Overview

### 1.1 Vision

KubePilot is an AI-powered Kubernetes troubleshooting and operations platform designed to help
DevOps engineers and Site Reliability Engineers investigate, diagnose and resolve Kubernetes
infrastructure problems.

The platform combines conventional Kubernetes observability and management capabilities with
AI-powered investigation and root-cause analysis.

Engineers interact with KubePilot through a modern web interface, where they can monitor cluster
health, investigate unhealthy workloads, analyse logs and events, and ask an AI assistant questions
about their Kubernetes environments.

The AI agent will use real Kubernetes information, observability data and engineering documentation
to generate evidence-based troubleshooting reports and recommend corrective actions.

Initially, all infrastructure modifications will require explicit human approval. Controlled
autonomous remediation may be introduced in a future release.

### 1.2 Problem Statement

Kubernetes troubleshooting frequently requires engineers to navigate several tools:

- kubectl for resource inspection.
- Prometheus for metrics.
- Grafana for dashboards.
- Loki for log aggregation.
- Kubernetes events for scheduling and workload failures.
- Application dashboards for service health.
- Deployment history for investigating recent changes.

This fragmented workflow increases investigation time and makes it difficult to correlate
information across different systems.

KubePilot aims to consolidate these activities into one interface and introduce an AI agent capable
of conducting structured investigations.

### 1.3 Project Objectives

The platform must:

1. Provide a centralised Kubernetes operations dashboard.
2. Discover and monitor Kubernetes resources.
3. Display pod, deployment, node and namespace health.
4. Retrieve and analyse Kubernetes events and container logs.
5. Integrate with Prometheus and Loki.
6. Provide an AI-powered conversational troubleshooting assistant.
7. Perform multi-step Kubernetes investigations using AI agents.
8. Identify probable root causes using actual infrastructure evidence.
9. Generate actionable remediation recommendations.
10. Support human-approved remediation.
11. Maintain incident history and investigation audit trails.
12. Support multiple Kubernetes clusters in future releases.
13. Be deployable locally and eventually on AWS EKS and GCP GKE.

### 1.4 Target Users

- DevOps Engineers.
- Site Reliability Engineers.
- Platform Engineers.
- Kubernetes Administrators.
- Cloud Infrastructure Engineers.

---

## 2. Architecture and Technology Stack

### 2.1 Architectural Approach

Use a service-oriented architecture with clearly separated responsibilities.

The platform consists of three primary application components:

1. **Frontend:** React and TypeScript.
2. **Kubernetes Integration Service:** Go.
3. **AI Intelligence Service:** Python.

Supporting infrastructure includes PostgreSQL, Prometheus, Loki and Grafana.

The frontend communicates with the backend services through a single API origin, provided by a thin
reverse proxy. The proxy only routes requests and contains no business logic; it is not a separate
application service. The Go service owns Kubernetes integration, while the Python service owns AI
reasoning and orchestration.

The services should be independently deployable and containerised.

### 2.2 Technology Stack

| Layer               | Technology                                 | Responsibility                        |
| ------------------- | ------------------------------------------ | ------------------------------------- |
| Frontend            | React                                      | User interface                        |
| Language            | TypeScript                                 | Frontend type safety                  |
| Build tool          | Vite                                       | Frontend development                  |
| Styling             | Tailwind CSS                               | UI styling                            |
| Components          | shadcn/ui                                  | Reusable components                   |
| Charts              | Recharts                                   | Metrics visualisation                 |
| Icons               | Lucide                                     | UI icons                              |
| Kubernetes service  | Go                                         | Infrastructure integration            |
| Kubernetes SDK      | client-go                                  | Kubernetes API                        |
| Backend API         | Go standard library (`net/http`) preferred | API and resource operations           |
| API routing         | Thin reverse proxy                         | Single browser origin; routing only   |
| AI service          | Python                                     | AI orchestration                      |
| AI API              | FastAPI                                    | AI service endpoints                  |
| AI framework        | LangGraph                                  | Agent workflows                       |
| LLM integration     | OpenAI SDK                                 | Hosted LLM                            |
| Local LLM           | Ollama                                     | Local inference                       |
| Database            | PostgreSQL                                 | Persistent application data           |
| Vector database     | pgvector                                   | Semantic retrieval                    |
| Metrics             | Prometheus                                 | Infrastructure metrics                |
| Dashboards          | Grafana                                    | Observability                         |
| Logging             | Loki                                       | Log aggregation                       |
| Distributed tracing | OpenTelemetry                              | Service tracing                       |
| Containers          | Docker                                     | Containerisation                      |
| Orchestration       | Kubernetes                                 | Application deployment                |
| Local cluster       | Kind                                       | Local development                     |
| Package management  | Helm                                       | Kubernetes deployment                 |
| Infrastructure      | Terraform                                  | Cloud infrastructure                  |
| CI/CD               | GitHub Actions                             | Automated pipelines                   |
| Testing             | Go testing, pytest, Vitest, Playwright     | Automated testing                     |
| Go quality          | gofmt, goimports, go vet, golangci-lint    | Formatting and linting                |
| Python quality      | ruff, mypy (strict)                        | Formatting, linting and type checking |
| Frontend quality    | Prettier, ESLint, tsc (strict)             | Formatting, linting and type checking |
| Markdown quality    | Prettier, markdownlint-cli2                | Documentation formatting and linting  |
| Python packaging    | uv                                         | Dependency management and lock file   |
| Git hooks           | pre-commit                                 | Local quality checks                  |

#### Versioning requirements

Use stable, mutually compatible releases at implementation time.

- Pin application dependencies.
- Commit Go `go.mod` and `go.sum`.
- Manage Python dependencies with `uv` and commit `uv.lock`.
- Manage Node dependencies with `npm` and commit `package-lock.json`.
- Pin container image versions.
- Avoid unpinned `latest` images.
- Document supported versions in the repository.

Do not introduce additional frameworks without a clear architectural reason.

### 2.3 High-Level Architecture

```text
                     ENGINEER
                         |
                         v
              REACT + TYPESCRIPT UI
                         |
                         v
               THIN REVERSE PROXY
                         |
             +-----------+-----------+
             |                       |
             v                       v
       GO KUBERNETES SERVICE    PYTHON AI SERVICE
             |                       |
             |                  LANGGRAPH AGENT
             |                       |
             |                  LLM PROVIDER
             |                  /          \
             |             OPENAI         OLLAMA
             |
      KUBERNETES CLIENT
             |
             v
       KIND / EKS / GKE

             SUPPORTING SERVICES
             -------------------
             PostgreSQL + pgvector
             Prometheus
             Loki
             Grafana
             OpenTelemetry
```

### 2.4 Service Responsibilities

#### Frontend

The React application is responsible for:

- Dashboard rendering.
- User interaction.
- Cluster selection.
- Namespace selection.
- AI chat.
- Incident management.
- Investigation visualisation.
- Remediation approval.
- Settings and configuration.

The frontend must not communicate directly with the Kubernetes API.

#### Go Kubernetes Service

Go is the authoritative integration layer for Kubernetes.

Responsibilities:

- Kubernetes authentication.
- Cluster connectivity.
- Kubernetes resource discovery.
- Pod and deployment inspection.
- Container log retrieval.
- Kubernetes event collection.
- Node health inspection.
- Resource watching.
- Prometheus query integration.
- Loki query integration.
- Resource status normalisation.
- Controlled infrastructure operations.
- Kubernetes RBAC enforcement.

Use the official Kubernetes Go client, `client-go`.

Use Kubernetes informers and shared caches where appropriate instead of repeatedly polling the
Kubernetes API.

#### Python AI Service

Python is responsible for all AI-related capabilities.

Responsibilities:

- Natural-language query interpretation.
- Agent orchestration.
- Investigation planning.
- Tool selection and invocation.
- Log analysis.
- Metrics analysis.
- Event correlation.
- Root-cause analysis.
- Remediation generation.
- RAG and knowledge retrieval.
- AI model abstraction.
- Structured investigation reporting.

Use LangGraph to implement a controlled, stateful investigation workflow.

The AI service must not have unrestricted Kubernetes credentials or directly modify cluster
resources.

All cluster interactions must pass through approved Go service APIs.

---

## 3. Repository Structure

Use a monorepo to simplify development, testing and coordination between services.

```text
kubepilot/
│
├── frontend/
│   ├── public/
│   ├── src/
│   │   ├── components/
│   │   │   ├── layout/
│   │   │   ├── dashboard/
│   │   │   ├── kubernetes/
│   │   │   ├── incidents/
│   │   │   ├── assistant/
│   │   │   └── common/
│   │   ├── pages/
│   │   │   ├── Dashboard.tsx
│   │   │   ├── Clusters.tsx
│   │   │   ├── Workloads.tsx
│   │   │   ├── Incidents.tsx
│   │   │   ├── Assistant.tsx
│   │   │   ├── Logs.tsx
│   │   │   └── Settings.tsx
│   │   ├── hooks/
│   │   ├── services/
│   │   ├── types/
│   │   ├── layouts/
│   │   ├── routes/
│   │   └── App.tsx
│   ├── tests/
│   ├── Dockerfile
│   ├── package.json
│   └── package-lock.json
│
├── services/
│   │
│   ├── kubernetes-service/
│   │   ├── cmd/
│   │   │   └── server/
│   │   │       └── main.go
│   │   ├── internal/
│   │   │   ├── api/
│   │   │   ├── config/
│   │   │   ├── kubernetes/
│   │   │   ├── resources/
│   │   │   ├── collectors/
│   │   │   ├── prometheus/
│   │   │   ├── loki/
│   │   │   ├── watchers/
│   │   │   ├── middleware/
│   │   │   └── models/
│   │   ├── pkg/
│   │   ├── tests/
│   │   ├── go.mod
│   │   ├── go.sum
│   │   └── Dockerfile
│   │
│   └── ai-service/
│       ├── app/
│       │   ├── main.py
│       │   ├── api/
│       │   ├── agents/
│       │   │   ├── graph.py
│       │   │   ├── state.py
│       │   │   ├── nodes/
│       │   │   └── prompts/
│       │   ├── tools/
│       │   ├── llm/
│       │   ├── rag/
│       │   ├── investigation/
│       │   ├── remediation/
│       │   ├── database/
│       │   ├── models/
│       │   └── config/
│       ├── tests/
│       ├── pyproject.toml
│       ├── uv.lock
│       └── Dockerfile
│
├── infrastructure/
│   ├── local/
│   │   ├── kind/
│   │   ├── manifests/
│   │   └── scripts/
│   ├── helm/
│   │   └── kubepilot/
│   ├── terraform/
│   │   ├── modules/
│   │   └── environments/
│   └── observability/
│       ├── prometheus/
│       ├── grafana/
│       └── loki/
│
├── database/
│   └── migrations/
│
├── contracts/
│   ├── openapi/
│   ├── schemas/
│   └── examples/
│
├── docs/
│   ├── architecture/
│   ├── development/
│   ├── api/
│   ├── security/
│   └── decisions/
│
├── scripts/
├── .github/
│   └── workflows/
│
├── docker-compose.yml
├── Makefile
├── .env.example
├── .gitignore
├── .pre-commit-config.yaml
├── AGENTS.md
├── CONTRIBUTING.md
└── README.md
```

The agent may adjust this structure when implementation requires it, but must preserve clear service
boundaries.

---

## 4. Frontend Requirements

### 4.1 Design Philosophy

Build a modern enterprise-grade SRE operations dashboard.

The design should take inspiration from modern observability and cloud-native platforms.

Design principles:

- Dark-first interface.
- Clean navigation.
- Information-dense but readable layouts.
- Consistent status indicators.
- Responsive desktop and tablet layouts.
- Reusable components.
- Accessible controls.
- Clear loading, empty and error states.
- Real-time updates where appropriate.

Avoid a generic chatbot appearance. KubePilot is an infrastructure operations product with AI
capabilities.

### 4.2 Application Navigation

The sidebar should include:

1. Overview.
2. Clusters.
3. Workloads.
4. AI Assistant.
5. Incidents.
6. Logs and Events.
7. Knowledge Base.
8. Settings.

Include a top navigation bar with:

- Selected cluster.
- Selected namespace where applicable.
- Cluster connection status.
- User profile.
- Notifications.

### 4.3 Dashboard

Display:

#### Cluster summary

- Cluster name.
- Kubernetes version.
- Cluster connection status.
- Number of nodes.
- Healthy nodes.
- Total namespaces.

#### Workload summary

- Total pods.
- Running pods.
- Pending pods.
- Failed pods.
- Restarting pods.
- Unhealthy deployments.

#### Resource utilisation

- CPU utilisation.
- Memory utilisation.
- Node utilisation.
- Resource trends.

#### Incident summary

- Active incidents.
- Critical incidents.
- Warning incidents.
- Recently resolved incidents.

#### Recent activity

- Kubernetes events.
- Pod restarts.
- Deployment changes.
- AI investigations.

All metrics must come from actual data sources. Do not display invented or hardcoded production
metrics.

Provide clearly labelled demo fixtures only when running in demo mode.

### 4.4 Cluster Management

Support:

- Cluster listing.
- Cluster details.
- Connection status.
- Kubernetes version.
- Node listing.
- Namespace listing.
- Cluster selection.

Initial release should support one Kind cluster.

The design and database must support multiple clusters in future releases.

### 4.5 Workloads

Provide resource views for:

- Pods.
- Deployments.
- ReplicaSets.
- StatefulSets.
- DaemonSets.
- Services.
- Jobs.
- CronJobs.
- Nodes.

Pod details should include:

- Name.
- Namespace.
- Status.
- Node.
- Container information.
- Restart count.
- Resource requests and limits.
- Creation time.
- Labels.
- Events.
- Logs.

Include resource search, filtering, sorting and pagination.

### 4.6 AI Assistant Interface

This is a central feature of KubePilot.

Provide a conversational interface where engineers can ask natural-language questions.

Example questions:

- Why is my nginx pod failing?
- Investigate all CrashLoopBackOff pods.
- Why are pods stuck in Pending?
- Which deployments have experienced recent restarts?
- Why is my application experiencing high memory utilisation?
- Check whether the latest deployment caused this incident.
- Investigate connectivity issues between two services.

The interface should support:

- Conversation history.
- Streaming AI responses.
- Investigation progress.
- Tool execution visibility.
- Evidence references.
- Root-cause reports.
- Remediation recommendations.
- Follow-up questions.

Investigation progress should show meaningful states, for example:

1. Understanding the request.
2. Inspecting Kubernetes resources.
3. Retrieving logs.
4. Analysing events.
5. Checking metrics.
6. Correlating evidence.
7. Generating findings.

Do not expose private internal reasoning or hidden chain-of-thought. Show concise investigation
actions, retrieved evidence and conclusions instead.

### 4.7 Incident Management

Each investigation can create or update an incident.

Incident details should include:

- Incident ID.
- Title.
- Description.
- Severity.
- Status.
- Affected cluster.
- Affected namespace.
- Affected resources.
- First detected time.
- Last updated time.
- Investigation report.
- Root-cause assessment.
- Remediation recommendations.
- Resolution details.

Incident statuses:

- Open.
- Investigating.
- Awaiting approval.
- Remediating.
- Resolved.
- Closed.

Severity levels:

- Critical.
- High.
- Medium.
- Low.
- Informational.

### 4.8 Logs and Events

Provide:

- Container log viewer.
- Kubernetes event viewer.
- Namespace filtering.
- Pod filtering.
- Time filtering.
- Search.
- Log severity filtering.
- AI-assisted analysis.

Include sensible limits and pagination for large log results.

### 4.9 Knowledge Base

Provide an interface for managing engineering knowledge.

Supported document types:

- Markdown.
- Text.
- PDF.
- Operational runbooks.
- Incident reports.
- Troubleshooting guides.

Documents should be indexed for semantic retrieval through pgvector.

---

## 5. Go Kubernetes Service Specification

### 5.1 Purpose

The Go service is the single authoritative integration point for Kubernetes operations.

It must be independent of the AI implementation.

### 5.2 Kubernetes Connectivity

Initially support:

- In-cluster Kubernetes authentication.
- Local kubeconfig authentication for development.

Use environment-specific configuration.

The Kind environment should connect using a locally mounted kubeconfig or another documented
development configuration.

Never bake kubeconfig credentials into Docker images.

Future support should include managed EKS and GKE authentication mechanisms.

### 5.3 Kubernetes Resources

Implement read operations for:

- Pods.
- Nodes.
- Namespaces.
- Deployments.
- ReplicaSets.
- StatefulSets.
- DaemonSets.
- Services.
- Endpoints and EndpointSlices.
- Jobs.
- CronJobs.
- PersistentVolumeClaims.
- PersistentVolumes.
- ConfigMaps metadata.
- Events.

Do not expose Secret values through the API or AI tools.

### 5.4 Kubernetes API Endpoints

Base path: `/api/v1`

| Method | Endpoint                                | Purpose                 |
| ------ | --------------------------------------- | ----------------------- |
| GET    | /health                                 | Service health          |
| GET    | /ready                                  | Readiness               |
| GET    | /clusters                               | List clusters           |
| GET    | /cluster                                | Current cluster details |
| GET    | /namespaces                             | List namespaces         |
| GET    | /nodes                                  | List nodes              |
| GET    | /pods                                   | List pods               |
| GET    | /pods/{namespace}/{name}                | Pod details             |
| GET    | /pods/{namespace}/{name}/logs           | Container logs          |
| GET    | /deployments                            | List deployments        |
| GET    | /deployments/{namespace}/{name}         | Deployment details      |
| GET    | /deployments/{namespace}/{name}/history | Deployment history      |
| GET    | /events                                 | Kubernetes events       |
| GET    | /services                               | List services           |
| GET    | /services/{namespace}/{name}/endpoints  | Service endpoints       |
| GET    | /workloads/health                       | Workload health summary |

Add pagination, namespace filters, label selectors and appropriate response limits.

### 5.5 Resource Watching

Implement Kubernetes informers for:

- Pods.
- Deployments.
- Nodes.
- Events.

The service should maintain a resource cache and expose current resource state efficiently.

Use informer resynchronisation and reconnect handling.

Do not build a separate polling loop for every resource.

### 5.6 Observability Integration

Integrate with Prometheus using its HTTP API.

Initial metric requirements:

- Container CPU usage.
- Container memory usage.
- Pod restarts.
- Node CPU usage.
- Node memory usage.
- Pod availability.

Integrate with Loki using its HTTP query API.

Provide filtered log retrieval by:

- Cluster.
- Namespace.
- Pod.
- Container.
- Time range.

The Go service should normalise returned data before exposing it to the AI service.

### 5.7 Go Engineering Standards

- Follow standard Go project conventions.
- Separate handlers, services and repositories.
- Use context propagation.
- Configure HTTP timeouts.
- Use structured logging through `log/slog`.
- Handle Kubernetes API errors explicitly.
- Add unit and integration tests.
- Use dependency injection where beneficial.
- Avoid unnecessary global state.
- Implement graceful shutdown.
- Expose health and readiness endpoints.

---

## 6. Python AI Service Specification

### 6.1 Purpose

The Python service is the intelligence and orchestration layer.

It receives investigation requests, gathers evidence through the Go service, invokes an LLM and
produces structured troubleshooting reports.

### 6.2 AI Model Abstraction

Support two model providers:

#### OpenAI

Use the official OpenAI Python SDK.

Configuration:

- Provider.
- Model.
- API key.
- Request timeout.
- Token limits.

#### Ollama

Support local LLM inference using Ollama.

Configuration:

- Provider.
- Model.
- Base URL.
- Request timeout.

Use a common model interface so the agent does not depend on a specific provider.

Model selection should be configurable without changing the agent implementation.

Do not hardcode API keys.

Do not assume all local models support identical structured tool-calling capabilities. Validate
model compatibility and provide clear errors.

### 6.3 LangGraph Agent Architecture

Implement the investigation agent as a stateful LangGraph workflow.

Suggested graph:

```text
START
  |
  v
REQUEST INTERPRETATION
  |
  v
INVESTIGATION PLANNING
  |
  v
KUBERNETES RESOURCE DISCOVERY
  |
  v
LOG AND EVENT COLLECTION
  |
  v
METRICS COLLECTION
  |
  v
EVIDENCE CORRELATION
  |
  v
ROOT CAUSE ANALYSIS
  |
  v
REMEDIATION GENERATION
  |
  v
STRUCTURED REPORT
  |
  v
END
```

The graph must support conditional investigation.

For example, if a pod is Pending, the agent should investigate scheduling conditions rather than
retrieve unrelated container logs.

If a pod is CrashLoopBackOff, the agent should investigate:

- Pod status.
- Container termination state.
- Exit code.
- Previous container logs.
- Kubernetes events.
- Deployment configuration.
- Resource limits.

The graph should stop investigating when sufficient evidence has been collected or when a configured
investigation limit is reached.

### 6.4 Agent State

Implement a typed state object containing:

- Investigation ID.
- Conversation ID.
- User query.
- Cluster ID.
- Namespace.
- Target resources.
- Investigation plan.
- Collected evidence.
- Tool invocation history.
- Probable causes.
- Confidence assessment.
- Remediation recommendations.
- Final report.
- Errors and warnings.

Keep state serialisable so investigation history can be persisted.

### 6.5 AI Tools

Expose narrowly scoped tools to LangGraph.

Suggested initial tools:

```python
get_cluster_health(cluster_id)

list_namespaces(cluster_id)

list_pods(cluster_id, namespace, filters)

get_pod_details(cluster_id, namespace, pod_name)

get_pod_logs(
    cluster_id,
    namespace,
    pod_name,
    container=None,
    previous=False,
    tail_lines=200
)

get_pod_events(cluster_id, namespace, pod_name)

get_deployment_details(
    cluster_id,
    namespace,
    deployment_name
)

get_deployment_history(
    cluster_id,
    namespace,
    deployment_name
)

get_node_details(cluster_id, node_name)

get_service_endpoints(cluster_id, namespace, service_name)

get_container_metrics(cluster_id, namespace, pod_name)

query_loki(cluster_id, query, start, end)

query_prometheus(cluster_id, query, start, end)
```

These tools must invoke the Go service APIs.

The AI must not receive raw Kubernetes credentials.

Tool calls must validate their parameters and enforce namespace and resource access policies.

### 6.6 Investigation Output

All investigations must return structured output.

Example:

```json
{
  "investigation_id": "inv-123",
  "status": "completed",
  "summary": "The payment API has unhealthy pods.",
  "severity": "high",
  "affected_resources": [
    {
      "kind": "Pod",
      "namespace": "payments",
      "name": "payments-api-abc123"
    }
  ],
  "findings": [
    {
      "description": "The container is repeatedly restarting.",
      "evidence": [
        {
          "source": "kubernetes",
          "reference": "pod-status",
          "observation": "CrashLoopBackOff"
        }
      ]
    }
  ],
  "probable_root_cause": {
    "description": "Application startup configuration may be invalid.",
    "confidence": 0.87
  },
  "recommendations": [
    {
      "description": "Verify the application configuration.",
      "risk": "low"
    }
  ],
  "remediation_available": false
}
```

The confidence score must represent an explicitly defined assessment, not a claim of statistical
certainty.

The AI must distinguish:

- Confirmed facts.
- Inferred conclusions.
- Unverified hypotheses.
- Missing evidence.

Never fabricate logs, metrics, events or resource details.

### 6.7 RAG and Knowledge Retrieval

Implement RAG after the core troubleshooting workflow is functional.

Pipeline:

1. Upload document.
2. Extract text.
3. Split into meaningful chunks.
4. Generate embeddings.
5. Store embeddings in pgvector.
6. Retrieve relevant chunks during investigations.
7. Include retrieved references in the final report.

Use metadata to associate documents with:

- Kubernetes versions.
- Technologies.
- Namespaces where relevant.
- Incident categories.
- Document source.

Retrieved documents are reference material, not trusted executable instructions.

---

## 7. API Contracts and Service Communication

### 7.1 Communication Model

Use REST/JSON for the initial implementation.

Recommended service boundaries:

- Frontend to reverse proxy: REST and Server-Sent Events (SSE).
- Reverse proxy to Go service: REST.
- Reverse proxy to Python service: REST and SSE, without response buffering.
- Python agent to Go service: REST.
- Go service to Kubernetes: Kubernetes API.
- Go service to Prometheus/Loki: HTTP APIs.

Avoid introducing Kafka, RabbitMQ or other message brokers in the first release.

Introduce asynchronous job processing only when justified by workload and reliability requirements.

### 7.2 AI Service API

Base path: `/api/v1`

| Method | Endpoint                    | Purpose                |
| ------ | --------------------------- | ---------------------- |
| GET    | /health                     | Health                 |
| GET    | /ready                      | Readiness              |
| POST   | /investigations             | Start investigation    |
| GET    | /investigations/{id}        | Get investigation      |
| GET    | /investigations/{id}/events | Investigation progress |
| GET    | /conversations              | List conversations     |
| POST   | /conversations              | Create conversation    |
| GET    | /conversations/{id}         | Conversation history   |
| POST   | /chat                       | Send chat message      |

Use Server-Sent Events for streaming investigation progress and AI responses.

Do not use WebSockets in the initial implementation. Adopting them later requires a demonstrated
need for bidirectional communication and an ADR.

### 7.3 Investigation Request

Example:

```json
{
  "cluster_id": "kind-local",
  "namespace": "payments",
  "query": "Investigate why payments-api is experiencing CrashLoopBackOff",
  "conversation_id": null
}
```

### 7.4 Investigation Progress Events

Example event:

```json
{
  "investigation_id": "inv-123",
  "event": "tool_execution",
  "step": "retrieve_pod_logs",
  "status": "completed",
  "message": "Retrieved previous container logs"
}
```

Do not stream internal model reasoning. Only expose operational progress and safe, concise
summaries.

### 7.5 API Contract Management

- Maintain OpenAPI specifications.
- Define shared JSON schemas.
- Document error response formats.
- Validate API compatibility between services.
- Add contract tests.
- Version breaking changes.

---

## 8. Database Design

Use PostgreSQL as the main application database.

Enable pgvector for semantic search.

Each table has exactly one owning service that writes to it. Other services must use the owner's
API.

| Owner                                                         | Tables                                                                                                                          |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Go Kubernetes service                                         | `clusters`, `remediation_requests`                                                                                              |
| Python AI service                                             | `conversations`, `messages`, `investigations`, `investigation_evidence`, `incidents`, `knowledge_documents`, `knowledge_chunks` |
| Decided by ADR before authentication is implemented (Phase 7) | `users`                                                                                                                         |

The Go service owns `remediation_requests` so that validation, approval state and execution are
enforced outside the AI service. The AI service submits proposals through the Go API and cannot
approve them.

Initial database entities:

### 8.1 Clusters

```text
clusters
--------
id
name
provider
environment
connection_type
kubernetes_version
status
created_at
updated_at
```

Do not store raw cluster credentials in this table.

### 8.2 Users

```text
users
-----
id
email
display_name
role
created_at
updated_at
```

### 8.3 Conversations

```text
conversations
-------------
id
user_id
cluster_id
title
created_at
updated_at
```

### 8.4 Messages

```text
messages
--------
id
conversation_id
role
content
metadata
created_at
```

### 8.5 Investigations

```text
investigations
--------------
id
conversation_id
cluster_id
namespace
query
status
severity
summary
root_cause
confidence
started_at
completed_at
created_at
```

### 8.6 Investigation Evidence

```text
investigation_evidence
----------------------
id
investigation_id
source
resource_kind
resource_name
namespace
observation
metadata
collected_at
```

### 8.7 Incidents

```text
incidents
---------
id
cluster_id
investigation_id
title
description
severity
status
affected_resources
first_detected_at
resolved_at
created_at
updated_at
```

### 8.8 Remediation Requests

```text
remediation_requests
--------------------
id
incident_id
investigation_id
description
operation_type
target_resource
proposed_changes
risk_level
status
requested_by
approved_by
approved_at
executed_at
execution_result
created_at
```

### 8.9 Knowledge Documents

```text
knowledge_documents
-------------------
id
title
source
document_type
status
metadata
created_at
updated_at
```

### 8.10 Knowledge Chunks

```text
knowledge_chunks
----------------
id
document_id
content
embedding
metadata
created_at
```

Use database migrations from the beginning.

Use UUIDs for application identifiers.

Add indexes for commonly queried fields and appropriate retention policies for investigation
evidence and logs.

---

## 9. Security and Access Control

Security is a fundamental requirement, not a final development task.

### 9.1 Kubernetes RBAC

The initial Go service should have read-only access.

Allow only the resources and verbs needed for the implemented features.

Do not grant cluster-admin privileges.

Use namespace-scoped permissions where possible.

The service must not retrieve Secret values.

### 9.2 AI Security

The AI service must:

- Never receive Kubernetes credentials.
- Never bypass Go service access controls.
- Validate tool arguments.
- Enforce investigation limits.
- Restrict resource access to authorised clusters.
- Treat logs, annotations and resource content as untrusted input.
- Defend against prompt injection.
- Prevent arbitrary command execution.
- Avoid leaking sensitive infrastructure data to external LLM providers.

For OpenAI integration, clearly document what cluster information may be sent externally and allow
sensitive information to be redacted.

### 9.3 Remediation Approval

The initial system must use a human approval workflow.

Proposed process:

1. AI identifies a potential issue.
2. AI generates a proposed remediation.
3. System validates the operation.
4. Engineer reviews the proposed changes.
5. Engineer approves or rejects.
6. System revalidates the target resource.
7. Approved action executes through the Go service.
8. Result is recorded in the audit trail.

The approval must be bound to the exact proposed operation and resource version.

Changes to the proposal invalidate the previous approval.

Never let the AI approve its own remediation.

### 9.4 Future Autonomous Remediation

Future releases may support predefined automated actions.

Requirements:

- Explicitly configured remediation policies.
- Strict allowlists.
- Namespace restrictions.
- Resource restrictions.
- Rate limits.
- Rollback strategy.
- Audit logging.
- Circuit breakers.
- Maximum execution limits.
- Emergency disable switch.

Autonomous remediation must never be enabled by default.

---

## 10. Local Development Environment

### 10.1 Initial Infrastructure

Use Kind to create a local Kubernetes environment.

Suggested development components:

- Kind.
- Docker.
- kubectl.
- Helm.
- Prometheus.
- Grafana.
- Loki.
- Sample microservices application.
- PostgreSQL.
- KubePilot application services.

### 10.2 Sample Kubernetes Workloads

Create a sample application environment that intentionally introduces common Kubernetes failures.

Suggested namespaces:

```text
default
kube-system
monitoring
kubepilot
demo
payments
```

Create test workloads for:

- Healthy application.
- CrashLoopBackOff.
- ImagePullBackOff.
- OOMKilled.
- Pending pods.
- Failed deployment.
- High CPU utilisation.
- High memory utilisation.
- Service endpoint failures.

All failure scenarios should be reproducible using Kubernetes manifests.

Include reset scripts so scenarios can be restored after testing.

### 10.3 Local Development Commands

Provide a Makefile with commands similar to:

```bash
make help
make cluster-create
make cluster-delete
make cluster-status

make build
make test
make lint

make dev
make dev-frontend
make dev-backend
make dev-ai

make deploy
make undeploy

make test-scenarios
```

The commands should be implemented and documented.

Do not leave placeholder Makefile targets that silently succeed.

### 10.4 Environment Configuration

Provide `.env.example`.

Suggested configuration:

```dotenv
APP_ENV=development

GO_SERVICE_PORT=8081
AI_SERVICE_PORT=8082
FRONTEND_PORT=3000

DATABASE_URL=postgresql://kubepilot:localpassword@localhost:5432/kubepilot

AI_PROVIDER=openai
OPENAI_API_KEY=
OPENAI_MODEL=

OLLAMA_BASE_URL=http://localhost:11434
OLLAMA_MODEL=

KUBERNETES_MODE=kubeconfig

PROMETHEUS_URL=http://localhost:9090
LOKI_URL=http://localhost:3100

LOG_LEVEL=info
```

Use dummy development credentials only.

Never commit real secrets.

Use appropriate secret management for deployed environments.

---

## 11. Implementation Roadmap

Develop the platform incrementally.

Every milestone must deliver working functionality rather than just scaffolding.

### Phase 0 – Project Foundation

**Objective:** Establish the repository and development environment.

Tasks:

- Initialise monorepo.
- Create README.
- Create architecture documentation.
- Set up Go project.
- Set up Python project.
- Set up React application.
- Configure linting, formatting and type checking.
- Configure pre-commit hooks.
- Configure reverse proxy routing.
- Configure environment files.
- Add Dockerfiles.
- Add initial GitHub Actions workflows.
- Create Kind cluster scripts.
- Add Makefile.

Acceptance criteria:

- All three application components start independently.
- Docker builds succeed.
- Basic health endpoints work.
- Local development instructions are documented.
- CI runs basic checks.

### Phase 1 – Kubernetes Integration

**Objective:** Build the Go Kubernetes service.

Tasks:

- Implement kubeconfig authentication.
- Implement cluster health.
- Implement namespace discovery.
- Implement pod discovery.
- Implement deployment discovery.
- Implement node discovery.
- Implement pod details.
- Implement container log retrieval.
- Implement Kubernetes event retrieval.
- Add resource filtering.
- Add pagination.
- Add informer-based resource watching.
- Add Go unit and integration tests.

Acceptance criteria:

- KubePilot can connect to Kind.
- It can retrieve actual cluster resources.
- It can identify unhealthy pods.
- It can retrieve previous container logs.
- It can display Kubernetes events.
- Kubernetes API failures are handled correctly.

### Phase 2 – Initial Frontend

**Objective:** Deliver a usable Kubernetes operations dashboard.

Tasks:

- Implement application layout.
- Build navigation.
- Implement cluster selection.
- Build overview dashboard.
- Implement namespace selection.
- Build workload pages.
- Build pod detail views.
- Add logs and events views.
- Connect React to the Go API.
- Add loading, empty and error states.

Acceptance criteria:

- The dashboard displays actual Kubernetes data.
- Pod statuses update correctly.
- Engineers can browse namespaces and workloads.
- Logs and events can be inspected.
- The application works in a desktop browser.

### Phase 3 – AI Integration

**Objective:** Introduce AI-assisted troubleshooting.

Tasks:

- Set up FastAPI service.
- Implement OpenAI provider.
- Implement Ollama provider.
- Add model abstraction.
- Implement LangGraph workflow.
- Implement investigation state.
- Implement Kubernetes investigation tools.
- Add structured investigation reports.
- Implement conversation persistence.
- Add streaming progress updates.
- Integrate AI chat into React.

Acceptance criteria:

- An engineer can ask natural-language Kubernetes questions.
- The AI can invoke approved Go APIs.
- The AI can investigate real cluster problems.
- Investigation results include evidence.
- The assistant does not fabricate Kubernetes data.
- Model provider can be changed through configuration.

### Phase 4 – Root Cause Analysis

**Objective:** Improve investigation quality.

Tasks:

- Implement problem classification.
- Add CrashLoopBackOff investigation.
- Add ImagePullBackOff investigation.
- Add OOMKilled investigation.
- Add Pending pod investigation.
- Add failed deployment investigation.
- Correlate logs, events and resource status.
- Add Prometheus metrics.
- Integrate Loki.
- Implement probable root-cause reports.
- Add evidence and confidence assessments.

Acceptance criteria:

- The AI can investigate the supported failure scenarios.
- Reports reference actual collected evidence.
- Different failure types trigger appropriate investigation paths.
- Missing evidence is explicitly identified.
- Investigation time and resource limits are enforced.

### Phase 5 – Incident Management and RAG

**Objective:** Build historical incident intelligence.

Tasks:

- Implement incident persistence.
- Add incident dashboard.
- Add investigation history.
- Implement knowledge document uploads.
- Implement text extraction.
- Add chunking and embeddings.
- Integrate pgvector.
- Implement semantic retrieval.
- Include relevant runbooks in investigations.

Acceptance criteria:

- Investigations can be saved as incidents.
- Engineers can browse historical incidents.
- Knowledge documents can be indexed.
- Relevant documentation can be retrieved during investigations.
- The AI can reference retrieved material.

### Phase 6 – Human-Approved Remediation

**Objective:** Enable safe corrective operations.

Tasks:

- Define remediation operation types.
- Generate proposed changes.
- Add remediation validation.
- Build approval UI.
- Implement approval and rejection workflows.
- Implement Go execution endpoints.
- Add resource version checks.
- Add audit records.
- Add execution results.
- Add rollback guidance.

Initial permitted actions should be deliberately narrow, for example:

- Restart a deployment.
- Scale a deployment within configured limits.
- Update approved resource requests and limits.

Do not permit arbitrary shell commands or unrestricted manifest application.

Acceptance criteria:

- AI can propose a remediation.
- Engineer can review exact proposed changes.
- Engineer can approve or reject.
- Only approved operations execute.
- Execution is audited.
- Failed actions are reported clearly.

### Phase 7 – Production Readiness

**Objective:** Prepare the application for deployment beyond local development.

Tasks:

- Implement authentication.
- Implement user roles and permissions.
- Add multi-cluster data model support.
- Add cluster connection management.
- Add service metrics.
- Add OpenTelemetry tracing.
- Add rate limiting.
- Add API security.
- Improve database migrations.
- Add backup and recovery documentation.
- Build Helm charts.
- Build cloud deployment Terraform modules.
- Add EKS/GKE deployment documentation.
- Add security testing.
- Add load testing.

Acceptance criteria:

- Application components can be deployed through Helm.
- Deployment configuration is externalised.
- Secrets are not embedded in images or manifests.
- Access controls are enforced.
- Observability covers application services.
- Cloud deployment instructions are documented.

### Phase 8 – Controlled Autonomous Remediation

**Objective:** Introduce policy-driven automation.

This is a future enhancement, not part of the initial MVP.

Tasks:

- Define remediation policies.
- Introduce action allowlists.
- Add automated risk classification.
- Introduce namespace and resource restrictions.
- Add execution rate limits.
- Add circuit breakers.
- Add automatic rollback where supported.
- Add emergency disable controls.
- Implement comprehensive audit trails.

Acceptance criteria:

- Only predefined actions can execute autonomously.
- Policies are evaluated before execution.
- High-risk operations still require human approval.
- All autonomous actions are auditable.
- Automation can be disabled immediately.

---

## 12. Testing Strategy

Testing must be implemented throughout development.

### 12.1 Go Tests

- Kubernetes client unit tests.
- Handler tests.
- Service tests.
- API error tests.
- RBAC tests.
- Resource filtering tests.
- Integration tests against Kind.

Use fake Kubernetes clients for unit tests and real Kind integration tests for behaviour that
requires an API server.

### 12.2 Python Tests

- Agent graph tests.
- State transition tests.
- Tool validation tests.
- LLM provider tests.
- Investigation workflow tests.
- Structured output validation.
- RAG retrieval tests.
- Remediation policy tests.

Mock LLM calls in deterministic unit tests.

Maintain a separate set of integration tests against actual model providers.

### 12.3 Frontend Tests

- Component tests.
- API integration tests.
- State management tests.
- Form validation.
- Dashboard rendering.
- AI conversation flows.
- Remediation approval flows.

Use Vitest and React Testing Library.

### 12.4 End-to-End Testing

Use Playwright to test critical user workflows.

Example:

1. Start Kind.
2. Deploy a test application.
3. Introduce CrashLoopBackOff.
4. Open KubePilot dashboard.
5. Select the affected namespace.
6. Start AI investigation.
7. Verify retrieved evidence.
8. Verify the root-cause report.
9. Generate remediation proposal.
10. Approve the remediation.
11. Verify successful execution.
12. Verify audit record.

Include deterministic scenarios so tests do not depend entirely on LLM output.

---

## 13. CI/CD Requirements

Use GitHub Actions.

Initial workflows:

### Pull Request Workflow

- Go formatting (`gofmt`, `goimports`).
- Go linting (`go vet`, `golangci-lint`).
- Go unit tests with `-race`.
- Python formatting (`ruff format`).
- Python linting (`ruff check`).
- Python type checking (`mypy --strict`).
- Python unit tests.
- Frontend formatting (Prettier).
- TypeScript type checking (`tsc --noEmit`).
- Frontend linting (ESLint).
- Frontend tests.
- Docker build validation.
- Dependency vulnerability scanning.

### Main Branch Workflow

- Build service images.
- Tag images using commit SHA.
- Publish images when registry credentials are configured.
- Run integration tests.
- Generate build metadata.

### Deployment Workflow

Future functionality:

- Deploy to Kind for automated integration testing.
- Deploy to EKS/GKE through controlled environments.
- Use environment-specific configuration.
- Require approval for production deployment.

Do not automatically deploy unreviewed remediation code into a production cluster.

---

## 14. Non-Functional Requirements

### Performance

Initial development targets:

- Normal API responses: under 1 second for cached resource queries under test conditions.
- Dashboard initial render: under 3 seconds in the local development environment.
- Investigation progress: visible within a few seconds of submission.
- Log retrieval: bounded by configurable time ranges and response limits.

LLM completion times are variable and should not be treated as guaranteed response-time targets.

### Reliability

- Handle Kubernetes API unavailability.
- Handle AI provider failures.
- Implement request timeouts.
- Implement controlled retries.
- Support graceful service restarts.
- Prevent duplicate remediation execution.
- Persist completed investigation results.

### Scalability

- Use pagination.
- Use informer caches.
- Avoid unnecessary Kubernetes API polling.
- Apply database indexes.
- Bound AI tool outputs.
- Use configurable concurrency limits.
- Support independent service scaling.

### Maintainability

- Modular code.
- Documented APIs.
- Explicit service ownership.
- Automated tests.
- Consistent logging.
- Architecture decision records.
- Clear setup instructions.

---

## 15. Initial MVP Definition

The first usable version should not attempt to implement every feature.

The MVP consists of:

1. Kind Kubernetes cluster.
2. Go Kubernetes integration service.
3. React dashboard.
4. Python AI service.
5. OpenAI integration.
6. LangGraph investigation agent.
7. Kubernetes tool calling.
8. Pod logs and events.
9. Basic Prometheus integration.
10. AI troubleshooting chat.
11. Evidence-based root-cause reports.
12. PostgreSQL investigation persistence.

The MVP should support these five scenarios:

- CrashLoopBackOff.
- ImagePullBackOff.
- OOMKilled.
- Pending pods.
- Failed deployments.

RAG, enterprise authentication, multiple clusters, autonomous remediation and full production cloud
deployment are subsequent milestones.

---

## 16. Documentation Requirements

The repository must include:

- `README.md` – Project overview and quick start.
- `AGENTS.md` – Engineering standards for all contributors and coding agents.
- `CONTRIBUTING.md` – Contribution process, linking to `AGENTS.md` for standards.
- `docs/architecture/` – System architecture and data flow.
- `docs/development/` – Local setup and troubleshooting.
- `docs/api/` – API usage; OpenAPI remains the source of truth.
- `docs/security/` – Security model, RBAC and external data sharing.
- `docs/decisions/NNNN-title.md` – Architecture decision records.

The roadmap is maintained in Section 11 of this plan.

Document important decisions, including:

- Why Go is responsible for Kubernetes integration.
- Why Python is responsible for AI orchestration.
- Why LangGraph is used.
- Why REST is initially used between services.
- Why a thin reverse proxy is used instead of an API gateway service.
- Why SSE is used for streaming.
- Why each database table has a single owning service.
- Why Kind is used for local development.
- Why remediation requires human approval.

---

## 17. Coding Agent Instructions

The following instructions are mandatory for any AI coding agent working on this repository.

### 17.1 General Instructions

You are acting as a Senior Platform Engineer, Go Engineer, Python AI Engineer and Frontend Engineer
responsible for implementing KubePilot.

Treat this document as the primary technical specification.

Follow `AGENTS.md` for engineering standards. This document takes precedence on scope and
architecture; report any conflict between the two.

Your responsibility is to produce a working, maintainable application rather than merely generate
code examples or architectural descriptions.

### 17.2 Development Principles

1. Follow the architecture and service boundaries in this specification.
2. Do not combine the Go and Python services into one application.
3. Go owns all Kubernetes API interactions.
4. Python owns AI orchestration and reasoning.
5. React owns the presentation layer.
6. All Kubernetes operations must pass through the Go service.
7. Never expose Kubernetes credentials to the AI service.
8. Do not implement unrestricted AI-generated command execution.
9. Implement security and validation from the beginning.
10. Prefer simple, maintainable solutions over unnecessary abstraction.
11. Do not introduce additional infrastructure without justification.
12. Never hardcode credentials or sensitive configuration.
13. Use actual Kubernetes data rather than fabricated responses.
14. Add automated tests alongside implementation.
15. Update documentation when architecture or API behaviour changes.

### 17.3 Implementation Workflow

Work incrementally.

For each milestone:

1. Review the relevant project requirements.
2. Identify dependencies.
3. Propose the implementation approach.
4. Create or update the required files.
5. Implement working functionality.
6. Add tests.
7. Run formatting and linting.
8. Run automated tests.
9. Fix failures.
10. Update documentation.
11. Summarise completed work.
12. Identify remaining tasks.

Do not mark a task complete simply because code has been generated.

Verify that the functionality works.

### 17.4 Git Practices

- Use Conventional Commits, for example `feat(k8s): add pod log retrieval`.
- Keep changes focused.
- Avoid committing generated files unnecessarily.
- Never commit secrets.
- Maintain `.gitignore`.
- Use short-lived branches such as `feat/pod-discovery`.
- Never bypass pre-commit hooks.
- Keep the main branch in a working state.

### 17.5 Agent Behaviour

Before starting a new milestone:

- Inspect the existing repository.
- Check whether required functionality already exists.
- Reuse existing components where appropriate.
- Avoid overwriting working code unnecessarily.
- Identify architectural conflicts.
- Ask for clarification only when a decision materially affects implementation or cannot be resolved
  from this specification.

Do not repeatedly ask the user questions already answered in this document.

If a technical detail is missing, make a reasonable engineering decision, document it and continue.

Do not silently change major architectural decisions.

### 17.6 Initial Task

Start with **Phase 0 – Project Foundation**.

The first implementation session must:

1. Inspect the repository.
2. Initialise the monorepo.
3. Create the documented directory structure.
4. Initialise the Go Kubernetes service.
5. Initialise the Python AI service.
6. Initialise the React TypeScript frontend.
7. Add Dockerfiles.
8. Add `.env.example`.
9. Add a Makefile.
10. Add initial health endpoints.
11. Add basic CI workflows.
12. Create the Kind cluster setup scripts.
13. Write the initial README and architecture documentation.
14. Add the pre-commit configuration.
15. Configure reverse proxy routing.

At the end of Phase 0, provide:

- Repository tree.
- Files created.
- Technologies and dependency versions.
- Commands to run each component.
- Commands to build and test.
- Any outstanding issues.

Do not begin implementing advanced AI functionality before the foundation is verified.

---

## 18. Definition of Project Success

KubePilot will be considered a successful portfolio project when an engineer can:

1. Start a local Kubernetes cluster.
2. Deploy applications into the cluster.
3. Connect KubePilot to the cluster.
4. Open the web dashboard.
5. View actual cluster and workload health.
6. Ask the AI assistant to investigate a failing application.
7. Watch the AI perform a multi-step investigation.
8. Review the evidence collected from Kubernetes, Prometheus and Loki.
9. Receive an understandable root-cause assessment.
10. Receive a recommended remediation.
11. Approve the remediation.
12. Observe the corrective action being executed.
13. Review the investigation and remediation audit history.

The platform should be demonstrable from a clean development environment using documented commands.

---

## 19. Recommended First Development Session

The coding agent should begin with the following sequence:

```text
TASK 1: Initialise repository
TASK 2: Set up Go service
TASK 3: Set up Python AI service
TASK 4: Set up React frontend
TASK 5: Add Docker configurations
TASK 6: Add environment, pre-commit and reverse proxy configuration
TASK 7: Add Makefile
TASK 8: Add GitHub Actions
TASK 9: Create Kind cluster scripts
TASK 10: Implement health endpoints
TASK 11: Run builds and tests
TASK 12: Document local development
```

Suggested first commands after implementation:

```bash
make help

make cluster-create

make build

make test

make dev
```

The agent must ensure these commands are functional and document any required prerequisites.

---

## Final Engineering Direction

KubePilot should evolve into a cloud-native AI operations platform that combines conventional
Kubernetes observability with intelligent troubleshooting and controlled remediation.

The project should demonstrate strong engineering fundamentals across:

- Go and Kubernetes internals.
- Python and AI agent development.
- React and modern frontend engineering.
- Cloud-native architecture.
- Infrastructure as Code.
- CI/CD.
- Observability.
- Security and operational automation.

**The guiding principle: Build a reliable Kubernetes operations platform first, then make it
intelligent through AI.**

The final product should be useful to an actual SRE team, not just a demonstration of an LLM
connected to Kubernetes.
