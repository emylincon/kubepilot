# Data Flows

This document describes the implemented cluster metadata, readiness, informer cache, resource
discovery, frontend scope selection, overview dashboard, clusters view, container log, workload
health, and event flows, then KubePilot's planned core data flows.

> **Current status (Phase 1 in progress):** Only the flows in section 1, health requests, and static
> SPA delivery (`/`) are implemented. The sequence diagrams in sections 2 to 4 represent **planned**
> target flows defined in [`plans/project.md`](../../plans/project.md) and
> [`AGENTS.md`](../../AGENTS.md).

## 1. Cluster metadata, readiness, caches and discovery (Implemented)

### Metadata and readiness requests

The Go Kubernetes service calls the Kubernetes API `/version` endpoint for each cluster metadata
request, and for each readiness request once it is serving and its informer caches have synced.
Results are not cached. Each call is bounded by `KUBERNETES_REQUEST_TIMEOUT_SECONDS`. The frontend
calls only `/api/v1/clusters`, as described in
[Frontend cluster and namespace scope](#frontend-cluster-and-namespace-scope).

```mermaid
sequenceDiagram
  autonumber
  participant Client as API client or probe
  participant Go as Kubernetes Service (Go)
  participant K8s as Kubernetes API

  Note over Client,K8s: Cluster metadata
  Client->>Go: GET /api/v1/cluster or /api/v1/clusters
  Go->>K8s: GET /version (bounded by timeout)
  alt Kubernetes responds
    K8s-->>Go: Version information
    Go-->>Client: 200 normalised metadata, status "connected"
  else Error, timeout, or unreachable
    K8s--xGo: Error or no response
    Go->>Go: Map to a stable code and safe message
    Go-->>Client: 401, 403, 404, 502, 503, or 504 ErrorResponse
  end

  Note over Client,K8s: Readiness
  Client->>Go: GET /api/v1/ready
  alt Starting, draining, or informer caches not synced
    Go-->>Client: 503 service_unavailable (/version not called)
  else Serving and caches synced
    Go->>K8s: GET /version (bounded by timeout)
    alt Kubernetes responds
      K8s-->>Go: Version information
      Go-->>Client: 200 ready
    else Any failure
      K8s--xGo: Error or no response
      Go-->>Client: 503 service_unavailable
    end
  end
```

Requests can also arrive through the reverse proxy: `/api/v1/cluster` and `/api/v1/clusters` use the
`/api/v1/` fallback, and `/api/v1/k8s/ready` is rewritten to `/api/v1/ready`. See
[Kubernetes service development](../development/kubernetes-service.md#kubernetes-api-errors) for the
error codes.

### Informer cache lifecycle

`internal/watchers/` keeps in-memory caches of Pods, Deployments, Nodes and Events for all
namespaces. The informers run in the background, independently of HTTP requests.

```mermaid
sequenceDiagram
  autonumber
  participant Main as Service lifecycle (cmd/server)
  participant Inf as Informers and caches (internal/watchers)
  participant K8s as Kubernetes API

  Main->>Main: Bind HTTP listener
  Main->>Inf: Start(ctx)
  Main->>Main: Serve HTTP, /ready returns 503

  Note over Inf,K8s: Each of the four informers runs independently
  Inf->>K8s: Initial list (retried with backoff on failure)
  K8s-->>Inf: Current objects
  Note over Main,Inf: All four synced: /ready depends only on serving state and /version

  loop Until ctx is cancelled
    Inf->>K8s: Watch from last resource version
    K8s-->>Inf: Change events update the cache
    opt Watch ends or connection is lost
      Inf->>Inf: Keep last known objects, then reconnect
    end
  end

  Note over Main,K8s: SIGINT or SIGTERM
  Main->>Inf: Cancel ctx, watches stop
  Main->>Main: Drain and shut down HTTP
  Main->>Inf: Shutdown()
  Inf-->>Main: All informer goroutines exited
```

A disconnect does not reset the sync state. Readiness fails during an outage because the `/version`
check fails, not because the caches become unsynced. See
[Informer caches](../development/kubernetes-service.md#informer-caches) for configuration, required
permissions and troubleshooting.

### Namespace and node discovery

Handlers in `internal/api/` validate the query and call a service in `internal/resources/`.
Namespaces are listed from the Kubernetes API on every request, while nodes come from the informer
cache without a Kubernetes API call.

```mermaid
sequenceDiagram
  autonumber
  participant Client as API client
  participant API as Handlers (internal/api)
  participant Res as Services (internal/resources)
  participant Cache as Node cache (internal/watchers)
  participant K8s as Kubernetes API

  Note over Client,K8s: Both endpoints return 400 ErrorResponse if a query parameter is invalid

  Client->>API: GET /api/v1/namespaces
  API->>Res: ListNamespaces(query)
  Res->>K8s: List namespaces by label selector (bounded by timeout)
  alt Kubernetes responds
    K8s-->>Res: Matching namespaces
    Res->>Res: Normalise, sort by name, and paginate
    Res-->>API: Page of namespaces
    API-->>Client: 200 items, limit, next_cursor, cluster_id
  else Error, timeout, or unreachable
    K8s--xRes: Error or no response
    Res-->>API: Error
    API-->>Client: 401, 403, 404, 502, 503, or 504 ErrorResponse
  end

  Client->>API: GET /api/v1/nodes
  API->>Res: ListNodes(query)
  Res->>Cache: HasSynced()
  alt Any of the four caches not synced
    Cache-->>Res: false
    Res-->>API: ErrCacheNotSynced
    API-->>Client: 503 service_unavailable
  else All caches synced
    Cache-->>Res: true
    Res->>Cache: List nodes by label selector
    Cache-->>Res: Matching nodes
    Res->>Res: Normalise, assess health, sort by name, and paginate
    Res-->>API: Page of nodes
    API-->>Client: 200 items, limit, next_cursor, cluster_id
  end
```

Through the reverse proxy, both paths use the `/api/v1/` fallback. The frontend calls
`/api/v1/namespaces` for its namespace selector and [clusters view](#frontend-clusters-view), and
`/api/v1/nodes` for its [overview dashboard](#frontend-overview-dashboard) and clusters view. See
[Namespaces and nodes](../development/kubernetes-service.md#namespaces-and-nodes) for the health
rules and behaviour during an outage.

### Frontend cluster and namespace scope

`ClusterScopeProvider` wraps every route. It loads the selector options and derives the selected
scope from the `cluster` and `namespace` URL search parameters, so all views share one selection.

```mermaid
sequenceDiagram
  autonumber
  actor User as Engineer
  participant UI as ClusterScopeProvider (React)
  participant URL as URL search parameters
  participant Proxy as Nginx proxy
  participant Go as Kubernetes Service (Go)

  User->>UI: Open any route
  UI->>URL: Read cluster and namespace
  Note over UI: Status is Connecting
  UI->>Proxy: GET /api/v1/clusters
  Proxy->>Go: Forward request
  alt Success
    Go-->>UI: 200 clusters (via Proxy)
    UI->>UI: Select the URL cluster, or the first if absent or unknown
    Note over UI: Connected if the selected cluster reports "connected", otherwise Disconnected
    loop Up to 10 pages (limit=500, following next_cursor)
      UI->>Proxy: GET /api/v1/namespaces?limit=500[&cursor=...]
      Proxy->>Go: Forward request
      Go-->>UI: 200 page, or ErrorResponse (via Proxy)
    end
  else Failure
    Go-->>UI: ErrorResponse (via Proxy)
    Note over UI: Disconnected, with an error and Retry
  end

  loop Every 30s while tab is visible (no overlap)
    UI->>Proxy: GET /api/v1/clusters
    Proxy->>Go: Forward request
    Go-->>UI: 200 clusters or ErrorResponse (via Proxy)
    Note over UI: Updates Connected / Disconnected status, keeping last known clusters on failure
  end

  User->>UI: Change a selector, or pick a cluster or namespace in the clusters view
  UI->>URL: Replace cluster or namespace, keeping the other parameters
  URL-->>UI: Updated scope for every view
```

The frontend polls `/api/v1/clusters` every 30 seconds while the browser tab is visible (pausing
when hidden and avoiding overlapping requests) to keep the connection status live. The namespace
request carries no cluster identifier because the Kubernetes service supports one cluster. See
[Cluster and namespace scope](../development/frontend.md#cluster-and-namespace-scope) for the hook
and its limitations.

### Frontend overview dashboard

`OverviewPage` takes the cluster details, namespace count and connection status from
`ClusterScopeProvider`. Once a cluster is selected, it sends three independent groups of requests,
so a slow or failed request affects only its own section.

```mermaid
sequenceDiagram
  autonumber
  participant UI as OverviewPage (React)
  participant Scope as ClusterScopeProvider
  participant Proxy as Nginx proxy
  participant Go as Kubernetes Service (Go)

  UI->>Scope: Read cluster, namespaces, selected namespace and connection status
  Note over UI,Go: No requests below are sent until a cluster is selected

  par Cluster summary (whole cluster)
    loop Up to 10 pages (limit=500, following next_cursor)
      UI->>Proxy: GET /api/v1/nodes?limit=500[&cursor=...]
      Proxy->>Go: Forward request
      Go-->>UI: 200 page, or ErrorResponse (via Proxy)
    end
    UI->>UI: Count total and healthy nodes
  and Workload summary (selected namespace)
    UI->>Proxy: GET /api/v1/workloads/health[?namespace=...]
    Proxy->>Go: Forward request
    Go-->>UI: 200 health counts, or ErrorResponse (via Proxy)
  and Recent activity (selected namespace)
    UI->>Proxy: GET /api/v1/events?limit=20[&namespace=...]
    Proxy->>Go: Forward request
    Go-->>UI: 200 newest events, or ErrorResponse (via Proxy)
  end

  opt A section fails
    Note over UI: That section shows an error, and Retry repeats only its request
  end
```

Changing the namespace cancels and repeats only the workload and event requests. These three groups
are not polled. See [Overview dashboard](../development/frontend.md#overview-dashboard) for the
section states and limitations.

### Frontend clusters view

`ClustersPage`, at `/clusters`, takes its cluster and namespace lists from `ClusterScopeProvider`
and sends no requests of its own for them. It requests only nodes, one page at a time, through
`useNodesPage`.

```mermaid
sequenceDiagram
  autonumber
  actor User as Engineer
  participant UI as ClustersPage (React)
  participant Scope as ClusterScopeProvider
  participant Proxy as Nginx proxy
  participant Go as Kubernetes Service (Go)

  User->>UI: Open /clusters
  UI->>Scope: Read clusters, connection status, namespaces and selection
  Note over UI,Go: No node request is sent until a cluster is selected

  UI->>Proxy: GET /api/v1/nodes?limit=20
  Proxy->>Go: Forward request
  Go-->>UI: 200 items, next_cursor, or ErrorResponse (via Proxy)

  opt Next or Previous
    User->>UI: Change page
    Note over UI: Next adds next_cursor to the visited cursors, Previous removes the last one
    UI->>Proxy: GET /api/v1/nodes?limit=20[&cursor=...]
    Proxy->>Go: Forward request
    Go-->>UI: 200 page, or ErrorResponse (via Proxy)
  end

  opt Node request fails
    Note over UI: Only the Nodes section shows the error, and Retry repeats the same page
  end

  opt Switch cluster
    User->>UI: Switch to another cluster
    UI->>Scope: setSelectedClusterId(cluster_id)
    Scope-->>UI: Updated scope
    Note over UI: Cancels any pending node request and returns to page 1
    UI->>Proxy: GET /api/v1/nodes?limit=20
    Proxy->>Go: Forward request
    Go-->>UI: 200 first page, or ErrorResponse (via Proxy)
  end

  opt Select or clear a namespace
    User->>UI: Select a namespace, or All namespaces
    UI->>Scope: setSelectedNamespace(name or empty)
    Scope-->>UI: Updated scope (nodes are not requested again)
  end
```

Cursors are opaque and are never reused for another cluster
([ADR 0005](../decisions/0005-resource-pagination-and-filtering.md)). Node requests carry no cluster
identifier because the Kubernetes service supports one cluster, and they are not polled. See
[Clusters view](../development/frontend.md#clusters-view) for the section states and limitations.

### Pod discovery and details

The pod list and detail endpoints read the Pod informer cache without a Kubernetes API call. The
service classifies each pod's health before it applies the `status` filter, so the filter can match
the assessed health or failure reason as well as the Kubernetes phase.

```mermaid
sequenceDiagram
  autonumber
  participant Client as API client
  participant API as PodHandler (internal/api)
  participant Res as PodService (internal/resources)
  participant Cache as Pod cache (internal/watchers)

  Note over Client,Cache: Both endpoints return 400 ErrorResponse if a query or path parameter is invalid
  Note over Client,Cache: Both endpoints return 503 service_unavailable until all four caches have synced

  Client->>API: GET /api/v1/pods
  API->>Res: ListPods(query, status)
  Res->>Cache: List pods by namespace and label selector
  Cache-->>Res: Matching pods
  Res->>Res: Normalise, redact and truncate pod and container messages, and classify health
  Res->>Res: Filter by status, sort by namespace and name, and paginate
  Res-->>API: Page of pods
  API-->>Client: 200 items, limit, next_cursor, cluster_id

  Client->>API: GET /api/v1/pods/{namespace}/{name}
  API->>Res: GetPod(namespace, name)
  Res->>Cache: Get pod by namespace and name
  alt Pod is in the cache
    Cache-->>Res: Pod
    Res->>Res: Normalise, redact and truncate pod and container messages, and classify health
    Res-->>API: Pod
    API-->>Client: 200 pod
  else Pod is not in the cache
    Cache-->>Res: Not found
    Res-->>API: ErrPodNotFound
    API-->>Client: 404 pod_not_found
  end
```

Through the reverse proxy, both paths use the `/api/v1/` fallback. The frontend does not call them
yet. See [Pods](../development/kubernetes-service.md#pods) for the classification rules,
[Pod reason and message](../development/kubernetes-service.md#pod-reason-and-message) for the source
of the pod-level fields, and
[Container message redaction](../development/kubernetes-service.md#container-message-redaction) for
how pod and container messages are sanitised.

### Container log retrieval

Container logs are read from the Kubernetes API on demand and are never cached. The service first
checks the pod and container against the Pod informer cache, so a request for a target missing from
the cache does not reach the Kubernetes API. If Kubernetes rejects a log request, the service uses
the Kubernetes response to choose a specific error code.

```mermaid
sequenceDiagram
  autonumber
  participant Client as API client
  participant API as PodLogsHandler (internal/api)
  participant Res as PodLogsService (internal/resources)
  participant Cache as Pod cache (internal/watchers)
  participant K8s as Kubernetes API

  Note over Client,K8s: Returns 400 ErrorResponse if a query or path parameter is invalid
  Note over Client,K8s: Returns 503 service_unavailable until all four caches have synced

  Client->>API: GET /api/v1/pods/{namespace}/{name}/logs
  API->>Res: GetPodLogs(namespace, name, query)
  Res->>Cache: Get pod by namespace and name
  Cache-->>Res: Pod or not found
  Res->>Res: Resolve the container
  alt Pod or container cannot be resolved
    Res-->>API: ErrPodNotFound, ErrContainerNotFound, or ErrContainerRequired
    API-->>Client: 404 pod_not_found or container_not_found, or 400 container_required
  else Container resolved
    Res->>K8s: Get logs (tail lines, up to 4 MiB scan cap, bounded by timeout)
    alt Kubernetes returns logs
      K8s-->>Res: Log stream
      Res->>Res: Scan up to 4 MiB, keep newest 256 KiB on UTF-8 boundary
      Res-->>API: PodLogs
      API-->>Client: 200 logs, truncated, bytes_returned, cluster_id
    else Kubernetes returns the API server pod 404 (pod deleted after the cache lookup)
      K8s--xRes: 404
      Res-->>API: ErrPodNotFound
      API-->>Client: 404 pod_not_found
    else Kubernetes returns any other 404
      K8s--xRes: 404
      Res-->>API: Error
      API-->>Client: 404 kubernetes_not_found
    else previous=true and Kubernetes returns 400 "previous terminated container not found"
      K8s--xRes: 400
      Res-->>API: ErrPreviousLogsUnavailable
      API-->>Client: 404 previous_logs_unavailable
    else previous=false and Kubernetes returns 400 "is waiting to start"
      K8s--xRes: 400
      Res-->>API: ErrContainerNotStarted
      API-->>Client: 409 container_not_started
    else Any other 400
      K8s--xRes: 400
      Res-->>API: Error
      API-->>Client: 502 kubernetes_error
    else Any other error, timeout, or unreachable
      K8s--xRes: Error or no response
      Res-->>API: Error
      API-->>Client: 401, 403, 502, 503, or 504 ErrorResponse
    end
  end
```

When scanned output exceeds 256 KiB, `truncated` is `true` and `logs` keeps the newest 256 KiB
trimmed to a valid UTF-8 boundary. Log content is untrusted, is returned without redaction, and is
never written to service logs. Through the reverse proxy, the path uses the `/api/v1/` fallback. The
frontend and AI service do not call it yet. See
[Container logs](../development/kubernetes-service.md#container-logs) for parameters, limits, and
error codes.

### Deployments, services and workload health

These endpoints use two sources. Deployment lists, deployment details, and workload health read only
the informer caches. Services and Endpoints are read from the Kubernetes API on every request.
Rollout history uses both: it finds the deployment in the cache, then lists up to 500 ReplicaSets
matching the deployment's label selector from the Kubernetes API.

```mermaid
sequenceDiagram
  autonumber
  participant Client as API client
  participant API as Handlers (internal/api)
  participant Res as Services (internal/resources)
  participant Cache as Pod and Deployment caches (internal/watchers)
  participant K8s as Kubernetes API

  Note over Client,K8s: All endpoints return 400 ErrorResponse if a query or path parameter is invalid
  Note over Client,K8s: Deployment and workload health endpoints return 503 until all four caches have synced
  Note over Client,K8s: A failed Kubernetes API call returns 401, 403, 404, 502, 503, or 504 ErrorResponse

  Client->>API: GET /api/v1/deployments or /api/v1/deployments/{namespace}/{name}
  API->>Res: ListDeployments(query, status) or GetDeployment(namespace, name)
  Res->>Cache: List or get Deployments
  Cache-->>Res: Deployments
  Res->>Res: Normalise and classify health (lists: filter, sort, and paginate)
  Res-->>API: Page or deployment
  API-->>Client: 200, or 404 deployment_not_found for a missing deployment

  Client->>API: GET /api/v1/deployments/{namespace}/{name}/history
  API->>Res: GetDeploymentHistory(namespace, name)
  Res->>Cache: Get Deployment
  alt Deployment is in the cache
    Cache-->>Res: Deployment
    Res->>K8s: List ReplicaSets matching the selector (max 500, bounded by timeout)
    K8s-->>Res: ReplicaSets
    Res->>Res: Keep owned ReplicaSets, sort by revision descending
    Res-->>API: Rollout history
    API-->>Client: 200 current_revision, revisions
  else Deployment is not in the cache
    Cache-->>Res: Not found
    Res-->>API: ErrDeploymentNotFound
    API-->>Client: 404 deployment_not_found
  end

  Client->>API: GET /api/v1/services
  API->>Res: ListServices(query)
  Res->>K8s: List Services by namespace and label selector (bounded by timeout)
  K8s-->>Res: Matching Services
  Res->>Res: Normalise, sort by namespace and name, and paginate
  Res-->>API: Page of services
  API-->>Client: 200 items, limit, next_cursor, cluster_id

  Client->>API: GET /api/v1/services/{namespace}/{name}/endpoints
  API->>Res: GetServiceEndpoints(namespace, name)
  Res->>K8s: Get Endpoints (bounded by timeout)
  K8s-->>Res: Endpoints or not found
  Res-->>API: Normalised endpoints or ErrEndpointsNotFound
  API-->>Client: 200 endpoints, or 404 endpoints_not_found

  Client->>API: GET /api/v1/workloads/health
  API->>Res: GetWorkloadHealth(namespace)
  Res->>Cache: List Pods and Deployments
  Cache-->>Res: Pods and Deployments
  Res->>Res: Classify, count, and derive overall_health
  Res-->>API: Summary
  API-->>Client: 200 overall_health, pods, deployments
```

Through the reverse proxy, all of these paths use the `/api/v1/` fallback. The frontend calls only
`/api/v1/workloads/health`, for its [overview dashboard](#frontend-overview-dashboard). See
[Deployments](../development/kubernetes-service.md#deployments),
[Services and endpoints](../development/kubernetes-service.md#services-and-endpoints), and
[Workload health](../development/kubernetes-service.md#workload-health) for the rules and error
codes.

### Event retrieval

The event list endpoint reads the Event informer cache without a Kubernetes API call. The namespace
and label selector narrow the cache read; the service applies the other filters before it normalises
the remaining events.

```mermaid
sequenceDiagram
  autonumber
  participant Client as API client
  participant API as EventHandler (internal/api)
  participant Res as EventService (internal/resources)
  participant Cache as Event cache (internal/watchers)

  Client->>API: GET /api/v1/events
  API->>API: Validate collection parameters, involved_kind, involved_name, and type
  alt Invalid parameter
    API-->>Client: 400 ErrorResponse
  else Valid query
    API->>Res: ListEvents(query, filter)
    Res->>Cache: HasSynced()
    alt Any of the four caches not synced
      Cache-->>Res: false
      Res-->>API: ErrCacheNotSynced
      API-->>Client: 503 service_unavailable
    else All caches synced
      Cache-->>Res: true
      Res->>Cache: List events by namespace and label selector
      Cache-->>Res: Matching events
      Res->>Res: Filter by involved object and type
      Res->>Res: Normalise timestamps, count, and source
      Res->>Res: Sort most recent first, then by namespace and name, and paginate
      Res-->>API: Page of events
      API-->>Client: 200 items, limit, next_cursor, cluster_id
    end
  end
```

Through the reverse proxy, the path uses the `/api/v1/` fallback. The frontend calls it for the
recent activity on its [overview dashboard](#frontend-overview-dashboard); the AI service does not
call it yet. See [Events](../development/kubernetes-service.md#events) for the filters and
normalisation rules.

## 2. Resource queries (Planned — Phases 1, 2, and 4)

This section covers the frontend's use of the resource endpoints, and the Prometheus and Loki
queries. The namespace, node, pod, container log, deployment, service, workload health, and event
endpoints in [section 1](#1-cluster-metadata-readiness-caches-and-discovery-implemented) are already
implemented. The frontend calls only the cluster, namespace, node, workload health, and event
endpoints, for its [scope selectors](#frontend-cluster-and-namespace-scope),
[overview dashboard](#frontend-overview-dashboard), and [clusters view](#frontend-clusters-view).

The frontend queries Kubernetes resources, container logs, events, and observability metrics
exclusively through the reverse proxy and the Go Kubernetes service.

- The frontend will add filtered, paginated event views through the
  [implemented event endpoint](#event-retrieval), which reads the informer cache instead of polling
  the Kubernetes API.
- Listings share one filtering and pagination contract
  ([ADR 0005](../decisions/0005-resource-pagination-and-filtering.md)), which the implemented list
  endpoints already use. See
  [Collection queries](../development/kubernetes-service.md#collection-queries).
- The frontend will read container logs through the
  [implemented log endpoint](#container-log-retrieval), which bounds lines, bytes, and request time.
- Prometheus metrics and Loki logs are queried and normalised by the Go service before returning
  JSON to the browser.

```mermaid
sequenceDiagram
  autonumber
  participant UI as Frontend (React)
  participant Proxy as Nginx Proxy
  participant Go as Kubernetes Service (Go)
  participant Cache as Informer Cache
  participant K8s as Kubernetes API
  participant Obs as Prometheus / Loki [Planned]

  Note over UI,Obs: Planned flow (Phases 1–2 for K8s resources, Phase 4 for Prometheus/Loki)
  Note over Go,K8s: The event and container log endpoints are already implemented

  UI->>Proxy: GET /api/v1/events?namespace=...&involved_name=...&type=...&limit=...&cursor=...
  Proxy->>Go: Forward /api/v1/events (HTTP/1.1, X-Request-ID)
  Go->>Go: Parse and validate query parameters
  alt Invalid parameter
    Go-->>UI: 400 ErrorResponse with a stable code (via Proxy)
  else Valid query
    Go->>Cache: List Events by namespace and label selector
    Cache-->>Go: Matching Events (synced via informers)
    Go->>Go: Filter, normalise to API models, sort, and paginate
    Go-->>UI: 200 OK: items, limit, next_cursor, cluster_id (via Proxy)
  end

  opt On-demand logs or metrics
    UI->>Proxy: GET /api/v1/pods/{namespace}/{name}/logs
    Proxy->>Go: Forward request
    Go->>K8s: Fetch bounded container logs
    K8s-->>Go: Log excerpt
    Go-->>UI: 200 OK, bounded JSON excerpt (via Proxy)

    UI->>Proxy: Metrics / aggregated log query
    Proxy->>Go: Forward request
    Go->>Obs: Bounded HTTP query
    Obs-->>Go: Raw query result
    Go->>Go: Normalise and bound result
    Go-->>UI: 200 OK (via Proxy)
  end
```

## 3. Investigations with SSE (Planned — Phases 3, 4, and 5)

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

## 4. Remediation with approval and revalidation (Planned — Phase 6)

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
  participant K8s as Kubernetes API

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
