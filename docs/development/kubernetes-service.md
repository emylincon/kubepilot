# Kubernetes Service Development

The Go service in `services/kubernetes-service/` owns all Kubernetes, Prometheus and Loki access
(see [ADR 0001](../decisions/0001-service-boundaries.md)). It currently connects to one Kubernetes
cluster, caches its Pods, Deployments, Nodes and Events in memory, and serves health, readiness,
cluster metadata, namespaces, nodes, pods, container logs, deployments, services, a workload health
summary and events. Prometheus and Loki access is planned.

## Prerequisites

- Go 1.26 or later
- A kubeconfig for a Kubernetes cluster, such as the local
  [Kind cluster](local-stack.md#kind-cluster)
- [`golangci-lint`](https://golangci-lint.run/) 2.16.0, the version used in CI, only to lint
- [`uv`](https://docs.astral.sh/uv/), only to validate the OpenAPI specification

## Run locally

By default, the service uses the current context of your default kubeconfig. To use the local Kind
cluster, create it and select its context from the repository root:

```bash
make cluster-create
KUBERNETES_CONTEXT=kind-kubepilot make dev-k8s
```

The service exits at startup if it cannot load a kubeconfig. If the configuration loads but the
cluster is unreachable, the service starts and reports not ready until the cluster responds and the
[informer caches](#informer-caches) sync.

The service reads environment variables only; it does not load `.env` itself. To customise the
configuration, run this from the repository root and edit `.env` before starting the service:

```bash
cp .env.example .env
```

Then export the file and start the service:

```bash
set -a; source .env; set +a
cd services/kubernetes-service
go run ./cmd/server
```

Check it from another terminal:

```bash
curl -i http://localhost:8080/api/v1/health
curl -i http://localhost:8080/api/v1/ready
curl -i http://localhost:8080/api/v1/cluster
curl -i http://localhost:8080/api/v1/clusters
curl -i http://localhost:8080/api/v1/namespaces
curl -i "http://localhost:8080/api/v1/nodes?limit=10"
curl -i "http://localhost:8080/api/v1/pods?namespace=kube-system&limit=10"
curl -i "http://localhost:8080/api/v1/pods?status=unhealthy"
curl -i "http://localhost:8080/api/v1/deployments?namespace=kube-system"
curl -i http://localhost:8080/api/v1/deployments/kube-system/coredns
curl -i http://localhost:8080/api/v1/deployments/kube-system/coredns/history
curl -i "http://localhost:8080/api/v1/services?namespace=kube-system"
curl -i http://localhost:8080/api/v1/services/kube-system/kube-dns/endpoints
curl -i http://localhost:8080/api/v1/workloads/health
curl -i "http://localhost:8080/api/v1/events?type=Warning&limit=10"
curl -i "http://localhost:8080/api/v1/events?namespace=kube-system&involved_kind=Pod"
```

To read container logs, replace `<pod-name>` with a name from the pod list:

```bash
curl -i "http://localhost:8080/api/v1/pods/kube-system/<pod-name>/logs?tail_lines=50"
```

`make dev` runs the service in Docker Compose instead, with a kubeconfig that `make cluster-create`
exports for the container. See [Kubernetes access](local-stack.md#kubernetes-access).

## Configuration

| Variable                             | Default      | Accepted values                                     |
| ------------------------------------ | ------------ | --------------------------------------------------- |
| `K8S_SERVICE_HOST`                   | `0.0.0.0`    | Listen host                                         |
| `K8S_SERVICE_PORT`                   | `8080`       | 1 to 65535                                          |
| `LOG_LEVEL`                          | `info`       | `debug`, `info`, `warn` (or `warning`), `error`     |
| `CLUSTER_ID`                         | `local`      | Any non-blank identifier                            |
| `CLUSTER_NAME`                       | `CLUSTER_ID` | Any non-blank display name                          |
| `KUBERNETES_MODE`                    | `kubeconfig` | `kubeconfig` or `incluster`                         |
| `KUBECONFIG`                         | Unset        | Path to one kubeconfig file; `kubeconfig` mode only |
| `KUBERNETES_CONTEXT`                 | Unset        | Context name; `kubeconfig` mode only                |
| `KUBERNETES_REQUEST_TIMEOUT_SECONDS` | `5`          | 1 to 60                                             |
| `KUBERNETES_INFORMER_RESYNC_SECONDS` | `300`        | 0 to 86400; `0` disables periodic resync            |
| `HTTP_READ_HEADER_TIMEOUT_SECONDS`   | `5`          | 1 to 3600, at most `HTTP_READ_TIMEOUT_SECONDS`      |
| `HTTP_READ_TIMEOUT_SECONDS`          | `15`         | 1 to 3600                                           |
| `HTTP_WRITE_TIMEOUT_SECONDS`         | `20`         | 1 to 3600                                           |
| `HTTP_IDLE_TIMEOUT_SECONDS`          | `60`         | 1 to 3600                                           |
| `HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS`  | `5`          | 0 to 3600                                           |
| `HTTP_SHUTDOWN_TIMEOUT_SECONDS`      | `20`         | 1 to 3600, at least `HTTP_WRITE_TIMEOUT_SECONDS`    |

Invalid configuration stops the service at startup. A variable that is set but blank is an error;
unset it to use the default.

`KUBERNETES_REQUEST_TIMEOUT_SECONDS` must be less than `HTTP_WRITE_TIMEOUT_SECONDS`, so that the
server can return a timeout error before it closes the connection. The service checks this at
startup.

`.env.example` also defines `PROMETHEUS_URL` and `LOKI_URL` for planned features. The service does
not read them yet.

### Kubernetes authentication

- **`kubeconfig`:** reads the file in `KUBECONFIG`, or `~/.kube/config` when it is unset.
  `KUBERNETES_CONTEXT` overrides the file's current context. `KUBECONFIG` must name one file;
  colon-separated lists are not supported.
- **`incluster`:** uses the Pod's mounted service account. It never falls back to a kubeconfig, and
  startup fails if `KUBECONFIG` or `KUBERNETES_CONTEXT` is set.

The credentials need these cluster-wide, read-only permissions:

| API group   | Resources                 | Verbs           |
| ----------- | ------------------------- | --------------- |
| Core (`""`) | `pods`, `nodes`, `events` | `list`, `watch` |
| Core (`""`) | `namespaces`, `services`  | `list`          |
| Core (`""`) | `endpoints`, `pods/log`   | `get`           |
| `apps`      | `deployments`             | `list`, `watch` |
| `apps`      | `replicasets`             | `list`          |

If access to Pods, Nodes, Events or Deployments is denied, that cache cannot sync and the service
stays not ready. Namespaces, Services, Endpoints, ReplicaSets and container logs are not cached, so
denied access to them does not affect readiness; the endpoints that read them return 403 instead.
`pods/log` is a separate permission: access to `pods` does not include it. Metadata and readiness
checks also call `/version`, which default Kubernetes RBAC lets every client read.

### RBAC manifests

`infrastructure/local/manifests/rbac.yaml` grants exactly the permissions in the table above. It has
no write verbs, no wildcards and no access to `secrets`.

| Kind                 | Name                                    | Purpose                                      |
| -------------------- | --------------------------------------- | -------------------------------------------- |
| `Namespace`          | `kubepilot`                             | Holds the service account                    |
| `ServiceAccount`     | `kubepilot-kubernetes-service`          | Identity for the service                     |
| `ClusterRole`        | `kubepilot-kubernetes-service-readonly` | Cluster-wide, read-only permissions          |
| `ClusterRoleBinding` | `kubepilot-kubernetes-service-readonly` | Grants the role to that service account only |

With `kubectl` installed and the [Kind cluster](local-stack.md#kind-cluster) running, apply the
manifest from the repository root:

```bash
kubectl --context kind-kubepilot apply -f infrastructure/local/manifests/rbac.yaml
```

Then check the permissions. The first command prints `yes`. The second prints `no` and exits with
code 1:

```bash
kubectl --context kind-kubepilot auth can-i list pods --all-namespaces \
  --as=system:serviceaccount:kubepilot:kubepilot-kubernetes-service
kubectl --context kind-kubepilot auth can-i get secrets --all-namespaces \
  --as=system:serviceaccount:kubepilot:kubepilot-kubernetes-service
```

Applying the manifest does not change the credentials of a service that is already configured.
`make dev` and `make dev-k8s` still use the kubeconfig, which holds administrator credentials for a
Kind cluster. The permissions apply only when the service authenticates as the service account, as
the [Kind integration tests](#kind-integration-tests) do. The repository does not include a
Deployment manifest for the service yet.

If the service needs a new permission, update the manifest, the permissions table and
`EXPECTED_PERMISSIONS` in `infrastructure/tests/test_rbac_manifests.py` together.

## Informer caches

`internal/watchers/` runs one shared informer each for Pods, Deployments, Nodes and Events, across
all namespaces. Each informer loads the existing objects, then watches for changes. Go code reads
the caches through the `Manager` listers: `Pods()`, `Deployments()`, `Nodes()` and `Events()`. Treat
the returned objects as read-only, because they are shared with the cache. `internal/resources/`
reads the Node cache for [nodes](#namespaces-and-nodes), the Pod cache for [pods](#pods) and to
check the target of [container log](#container-logs) requests, the Deployment cache for
[deployments](#deployments), both the Pod and Deployment caches for
[workload health](#workload-health), and the Event cache for [events](#events).

- **Startup:** informers start after the HTTP listener binds and sync in the background. The service
  does not wait for them before serving; `/api/v1/ready` returns 503 until all four have synced.
- **Reconnects:** `client-go` retries failed lists and watches with backoff. Once synced, the caches
  stay synced and keep their last known contents during a disconnect, so they can be stale.
  Readiness fails in that period because the `/version` check fails, and recovers when the API
  responds.
- **Resync:** `KUBERNETES_INFORMER_RESYNC_SECONDS` sets how often informers replay cached objects to
  their event handlers. It does not fetch from the Kubernetes API again. No handlers are registered
  yet, so the setting currently has no visible effect.
- **Watch streams:** informers use a dedicated watch clientset (`WatchClientset`) with no
  per-request HTTP timeout so long-lived watch streams are not cut off by
  `KUBERNETES_REQUEST_TIMEOUT_SECONDS`.
- **Shutdown:** see [Graceful shutdown](#graceful-shutdown).

If the service stays not ready, look for `kubernetes informer watch error` in the logs. Its
`resource` field names the affected informer, and `error_code` uses the
[codes below](#kubernetes-api-errors). For example, `kubernetes_forbidden` means that a permission
is missing. The readiness check itself does not log that caches are unsynced.

## HTTP behaviour

The [OpenAPI specification](../../contracts/openapi/kubernetes-service.yaml) is the source of truth
for endpoints and response formats. With the local stack running, you can browse it and send
requests from the [API contract viewer](local-stack.md#api-contract-viewer).

- `/api/v1/health` returns 200 while the process can serve HTTP. Use it for liveness probes.
- `/api/v1/ready` returns 200 only when the service is serving, all informer caches have completed
  their initial sync and the Kubernetes API responds. It returns 503 otherwise, including while the
  service is starting or draining. Use it for readiness probes, with a probe timeout longer than
  `KUBERNETES_REQUEST_TIMEOUT_SECONDS`.
- `/api/v1/cluster` returns the configured cluster's ID, name, Kubernetes version, status and the
  current time. `/api/v1/clusters` returns the same object in a `clusters` array.
- `/api/v1/namespaces` and `/api/v1/nodes` return paginated lists. See
  [Namespaces and nodes](#namespaces-and-nodes).
- `/api/v1/pods` returns a paginated list of pods, and `/api/v1/pods/{namespace}/{name}` returns one
  pod. See [Pods](#pods).
- `/api/v1/pods/{namespace}/{name}/logs` returns a bounded log excerpt for one container. See
  [Container logs](#container-logs).
- `/api/v1/deployments` returns a paginated list of deployments,
  `/api/v1/deployments/{namespace}/{name}` returns one deployment, and adding `/history` returns its
  rollout history. See [Deployments](#deployments).
- `/api/v1/services` returns a paginated list of services, and
  `/api/v1/services/{namespace}/{name}/endpoints` returns the addresses behind one service. See
  [Services and endpoints](#services-and-endpoints).
- `/api/v1/workloads/health` returns pod and deployment health counts. See
  [Workload health](#workload-health).
- `/api/v1/events` returns a paginated list of events, most recent first. See [Events](#events).
- Send `X-Request-ID` to correlate a request with its logs. The service returns the ID it used, and
  replaces a missing or invalid value with a generated UUID.

Logs are JSON on standard output. Successful health and readiness requests are logged at `debug`, so
they do not appear at the default level.

### Namespaces and nodes

`internal/resources/` lists these resources, converts them to API models and assesses node health.
Both endpoints sort by name and accept the `label_selector`, `limit` and `cursor`
[collection parameters](#collection-queries).

| Endpoint             | Source                                  | When the source is unavailable                                      |
| -------------------- | --------------------------------------- | ------------------------------------------------------------------- |
| `/api/v1/namespaces` | Kubernetes API, listed on every request | Returns a [Kubernetes API error](#kubernetes-api-errors)            |
| `/api/v1/nodes`      | Node [informer cache](#informer-caches) | Returns 503 `service_unavailable` until all four caches have synced |

After the initial sync, `/api/v1/nodes` keeps returning the last known nodes during a Kubernetes API
outage, so a 200 response can be stale. Check `/api/v1/ready` to detect an outage. Namespace
requests are bounded by `KUBERNETES_REQUEST_TIMEOUT_SECONDS`.

The first matching row determines a node's `health` and `status`:

| Node state                                                                                                      | `health`    | `status`   |
| --------------------------------------------------------------------------------------------------------------- | ----------- | ---------- |
| `Ready` condition is missing or `Unknown`                                                                       | `unknown`   | `Unknown`  |
| `Ready` is `False`                                                                                              | `unhealthy` | `NotReady` |
| `MemoryPressure`, `DiskPressure`, `PIDPressure` or `NetworkUnavailable` is `True`, or the node is unschedulable | `degraded`  | `Ready`    |
| Any other state                                                                                                 | `healthy`   | `Ready`    |

A cordoned node is therefore `degraded` even if it has no faults; check `schedulable` to tell the
cases apart. `roles` comes from `node-role.kubernetes.io/<role>` labels and the legacy
`kubernetes.io/role` label, and is `[]` when neither is set.

### Pods

`internal/resources/pod_service.go` reads the Pod [informer cache](#informer-caches), converts pods
to API models and classifies their health. The list and detail endpoints do not call the Kubernetes
API; [container logs](#container-logs) do. As with nodes, both return 503 `service_unavailable`
until all four caches have synced, then keep returning the last known pods during a Kubernetes API
outage.

- `/api/v1/pods` sorts by namespace, then name. It accepts every
  [collection parameter](#collection-queries), plus `status`.
- `/api/v1/pods/{namespace}/{name}` returns one pod in the same format as a list item. It returns
  404 `pod_not_found` if the pod is not in the cache, and 400 `invalid_namespace` or
  `invalid_pod_name` if a path segment is not a valid Kubernetes name.

`status` is a case-insensitive exact match against a pod's `health`, `phase` or `status` field. For
example, `status=unhealthy` finds every unhealthy pod and `status=CrashLoopBackOff` finds one kind
of failure. It does not match the pod-level `reason`, so `status=Evicted` finds nothing; use
`status=Failed` and check `reason`. An unrecognised value returns an empty list, not an error. A
blank or repeated `status` returns 400 `invalid_status`.

The first matching row determines a pod's `health` and `status`:

| Pod state                                                                             | `health`    | `status`             |
| ------------------------------------------------------------------------------------- | ----------- | -------------------- |
| A container is waiting with a failure reason or terminated with `OOMKilled`           | `unhealthy` | The container reason |
| Phase is `Succeeded`                                                                  | `healthy`   | `Succeeded`          |
| An active container's last termination was `OOMKilled`                                | `unhealthy` | `OOMKilled`          |
| Phase is `Running`, every container is ready and `PodReady` is `True` or not reported | `healthy`   | `Running`            |
| Phase is `Running` and a container or `PodReady` condition is not ready               | `degraded`  | `Running`            |
| Phase is `Pending`                                                                    | `unhealthy` | `Pending`            |
| Phase is `Failed`                                                                     | `unhealthy` | `Failed`             |
| Phase is `Unknown` or missing                                                         | `unknown`   | `Unknown`            |

The waiting reasons treated as failures are `CrashLoopBackOff`, `ImagePullBackOff`, `ErrImagePull`,
`CreateContainerConfigError`, `CreateContainerError`, `RunContainerError` and `InvalidImageName`.
Current container failures (init containers first, then regular containers) always take precedence
over a past `OOMKilled` termination.

Keep these cases in mind when you read the results:

- **Recovered `OOMKilled` containers:** an active container whose last termination was `OOMKilled`
  keeps its pod `unhealthy`, even after it restarts and becomes ready. Completed work (`Succeeded`
  pods and init containers that exited with code `0`) is not flagged as unhealthy for a past OOM
  retry. Check `ready` and `termination.finished_at` to tell a past failure from a current one.
- **Memory-related crash loops:** a container that is waiting in `CrashLoopBackOff` after running
  out of memory has the status `CrashLoopBackOff`. Its `termination.reason` is still `OOMKilled`.
- **Starting pods:** every `Pending` pod is `unhealthy`, including one that is still starting
  normally.

`restart_count` on a pod is the total for its containers and init containers. `node_name` is empty
until the pod is scheduled, and an unset CPU or memory request or limit is an empty string.

#### Pod reason and message

Both endpoints can return a pod-level `reason` and `message` that explain why a pod failed or cannot
be scheduled. The first matching row determines their source:

| Pod state                                                          | Source of `reason` and `message` | Example reasons                           |
| ------------------------------------------------------------------ | -------------------------------- | ----------------------------------------- |
| `status.reason` or `status.message` is set, in any phase           | Pod status                       | `Evicted`, `DeadlineExceeded`, `NodeLost` |
| Phase is `Pending` and the `PodScheduled` condition is `False`     | `PodScheduled` condition         | `Unschedulable`, `SchedulingGated`        |
| Any other state, including ordinary `Running` and `Succeeded` pods | None; both fields are omitted    | None                                      |

Both values always come from the same source, and each is omitted when it is empty there. A pod can
therefore have a `reason` without a `message`, or the reverse.

These fields do not affect `health` or `status`: an evicted pod still has the status `Failed`, and
an unschedulable pod `Pending`. Container failures are reported on each container instead, so a pod
in `CrashLoopBackOff` normally has no pod-level `reason`.

`message` is untrusted. It is sanitised as described below, and the service never writes it to its
own logs. `reason` is returned as Kubernetes reports it.

#### Container message redaction

Container `state_message` and `termination.message` can contain workload output, so the service
sanitises them for regular and init containers in both endpoints. The same rules apply to the
[pod-level `message`](#pod-reason-and-message). They are in
`internal/resources/pod_message_redaction.go`, and
[ADR 0006](../decisions/0006-pod-container-message-redaction.md) explains the decision.

1. **Redaction:** secret-like values are replaced with `[REDACTED]`. The surrounding text, such as a
   key name or URL host, is kept.
2. **Truncation:** a message that is still longer than 512 bytes is cut at a valid UTF-8 boundary
   and ends with `... [truncated]`. The 512-byte limit includes that suffix.

| Redacted value       | Matches                                                                                                                                                                                                   |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| PEM / PGP keys       | Closed private key blocks, unclosed blocks from `BEGIN` to end, and headless blocks from start to `END`                                                                                                   |
| HTTP credentials     | The word after `Authorization: Bearer`, `Basic` or `Token`, and any comma-separated parameters; the rest of the line for any other scheme; and standalone `Bearer`/`Basic` values of 8 characters or more |
| JWTs                 | Three-part tokens whose first two parts start with `eyJ`                                                                                                                                                  |
| URL credentials      | Userinfo (`user:password`, `:password`, or `token`) before the `@` in a URL                                                                                                                               |
| Provider tokens      | AWS access key IDs (`AKIA` and `ASIA`), GitHub and GitLab (`glpat-`) tokens, `sk-` API keys and Slack `xox` tokens                                                                                        |
| Sensitive key-values | Values of keys such as `password`, `secret`, `secret_key`, `secret_access_key`, `token`, `api_key`, `client_secret`, `private_key`, `passphrase` and `account_key`                                        |

Key names are case-insensitive and support prefixed, hyphenated and camelCase forms (such as
`db_password`, `PGPASSWORD`, `AWS_SECRET_ACCESS_KEY`, `x-api-key` and `dbPassword`). Values are
matched after `=`, `==`, `:`, `:=` or `=>`, in quoted and escaped JSON, and after command-line flags
such as `--password value`.

Some text is kept so that ordinary Kubernetes and registry errors stay readable:

- A small allowlist of diagnostic words, such as `authentication`, `context`, `denied` and `Get`,
  after standalone `Basic`/`Bearer`, or after `token:`, `invalid_token:`, `secret:` or `password:`.
- Words that describe a flag, such as `is`, `must` and `string`, after the flag's name.
- The text after `authorization: server message:`, which other rules still check.
- An `@sha256:` image digest at the end of a URL.

Redaction is best-effort: other key names and secret formats are not detected, so treat these
messages as untrusted. Known gaps include URL passwords that contain an unescaped double quote, flag
values that start with `--`, YAML lists and block scalars (`password: |`), unquoted pairs joined by
a comma without a space (`token: a,password: b`) and JSON that has been escaped more than once. To
see container text that was truncated, read the [container logs](#container-logs) if the workload
also logged it; for truncated pod-level messages, inspect the pod directly with
`kubectl describe pod` or check [events](#events) (which expire). Container logs and
[events](#events) are not redacted.

### Container logs

`/api/v1/pods/{namespace}/{name}/logs` returns a log excerpt for one container as JSON. It does not
stream or follow logs. `internal/resources/pod_logs_service.go` checks the pod and container against
the Pod [informer cache](#informer-caches), then reads the logs from the Kubernetes API on every
request.

| Parameter       | Default                          | Accepted values                                              | Error code (status 400) |
| --------------- | -------------------------------- | ------------------------------------------------------------ | ----------------------- |
| `container`     | The pod's only regular container | Name of a regular, init or ephemeral container               | `invalid_container`     |
| `previous`      | `false`                          | `true` or `false`; `true` reads the last terminated instance | `invalid_previous`      |
| `tail_lines`    | `200`                            | Integer from 1 to 1000                                       | `invalid_tail_lines`    |
| `since_seconds` | No time limit                    | Integer from 1 to 31536000 (one year)                        | `invalid_since_seconds` |

Unlike [collection parameters](#collection-queries), an empty value is an error, as is a repeated
parameter. If a pod has more than one regular container, `container` is required. Init and ephemeral
containers do not count towards that total, so name them explicitly to read their logs.

Each request is bounded by `tail_lines`, a 256 KiB (262,144-byte) limit on returned log content (up
to 4 MiB scanned from the Kubernetes log stream), and `KUBERNETES_REQUEST_TIMEOUT_SECONDS`. If the
scanned output exceeds 256 KiB, `truncated` is `true` and `logs` retains the **newest** (trailing)
256 KiB, trimmed to a valid UTF-8 boundary so the most recent crash output is preserved. `truncated`
does not report older lines excluded by `tail_lines` or `since_seconds`.

Besides invalid parameters and path segments, the endpoint returns these errors:

| Status | Code                        | Cause                                                                                 |
| ------ | --------------------------- | ------------------------------------------------------------------------------------- |
| 400    | `container_required`        | The pod has several regular containers and `container` is missing                     |
| 404    | `pod_not_found`             | The pod is not in the cache, or was deleted after the cache lookup                    |
| 404    | `container_not_found`       | The pod has no container with that name                                               |
| 404    | `previous_logs_unavailable` | `previous=true`, and Kubernetes reported that no previous terminated container exists |
| 404    | `kubernetes_not_found`      | Kubernetes returned not found for another reason, for example a missing node          |
| 409    | `container_not_started`     | Current logs were requested, and the container is still waiting to start              |
| 503    | `service_unavailable`       | The four caches have not all synced                                                   |

A pod deleted after the cache lookup returns `pod_not_found`, with or without `previous=true`. Other
Kubernetes 404 responses, such as a missing node, return 404 `kubernetes_not_found`.

`container_not_started` applies to regular, init and ephemeral containers, for example in
`ContainerCreating`, `ImagePullBackOff`, or `PodInitializing`. The service returns it when
Kubernetes rejects a current-logs request with status 400 reporting that the container is waiting to
start. Kubernetes has no structured reason for this case, so the service matches that message; if
the kubelet wording changes in a future version, these responses fall back to 502
`kubernetes_error`. Retry once the container has started; for an image pull failure, check the
[pod](#pods) and its [events](#events).

Other failures return a [Kubernetes API error](#kubernetes-api-errors). Any other Kubernetes 400
response, with or without `previous=true`, returns 502 `kubernetes_error`.

To investigate a container in `CrashLoopBackOff`, use `previous=true` to read the instance that
crashed.

Log content is returned without redaction and can contain sensitive data. The service never writes
it to its own logs.

### Deployments

`internal/resources/deployment_service.go` reads the Deployment [informer cache](#informer-caches).
All three endpoints return 503 `service_unavailable` until all four caches have synced. The list and
detail endpoints do not call the Kubernetes API, so they keep returning the last known deployments
during an outage.

- `/api/v1/deployments` sorts by namespace, then name. It accepts every
  [collection parameter](#collection-queries), plus `status`, a case-insensitive exact match against
  `health` only. An unrecognised value returns an empty list; a blank or repeated value returns 400
  `invalid_status`.
- `/api/v1/deployments/{namespace}/{name}` returns one deployment in the same format as a list item.
- `/api/v1/deployments/{namespace}/{name}/history` finds the deployment in the cache, then lists
  ReplicaSets matching the deployment's label selector from the Kubernetes API and keeps those the
  deployment owns. The API call is limited to 500 ReplicaSets, bounded by
  `KUBERNETES_REQUEST_TIMEOUT_SECONDS`, and can return a
  [Kubernetes API error](#kubernetes-api-errors).

The detail and history endpoints return 404 `deployment_not_found` if the deployment is not in the
cache, and 400 `invalid_namespace` or `invalid_deployment_name` if a path segment is not a valid
Kubernetes name.

The first matching row determines a deployment's `health`. An unset desired replica count is treated
as 1, the Kubernetes default.

| Deployment state                                                                                       | `health`    |
| ------------------------------------------------------------------------------------------------------ | ----------- |
| `ReplicaFailure` is `True` or `Progressing` is `False`                                                 | `unhealthy` |
| Desired replicas is 0                                                                                  | `healthy`   |
| No replicas are available                                                                              | `unhealthy` |
| Available, ready or updated replicas are below desired, any are unavailable, or `Available` is `False` | `degraded`  |
| Any other state                                                                                        | `healthy`   |

A deployment can therefore be `degraded` during a normal rolling update, and `unhealthy` while its
first replicas start.

Rollout history is sorted by revision, newest first, and is not paginated. Revision numbers come
from the `deployment.kubernetes.io/revision` annotation; a missing or invalid value is reported as
`0`. `is_current` marks the revision that matches the deployment's own annotation. Kubernetes
deletes old ReplicaSets beyond the deployment's `revisionHistoryLimit`, so the history can be
incomplete. If more than 500 ReplicaSets match the selector, the rest are omitted without any
indication in the response, and the omitted ones are not necessarily the oldest.

### Services and endpoints

`internal/resources/service_service.go` reads Services and Endpoints from the Kubernetes API on
every request, bounded by `KUBERNETES_REQUEST_TIMEOUT_SECONDS`. Neither endpoint uses the informer
caches, so both can respond before the caches sync, and both return a
[Kubernetes API error](#kubernetes-api-errors) during an outage.

- `/api/v1/services` sorts by namespace, then name, and accepts every
  [collection parameter](#collection-queries). It has no `status` filter.
- `/api/v1/services/{namespace}/{name}/endpoints` returns `subsets` of ready and not-ready addresses
  with their ports. `ready_addresses` and `not_ready_addresses` at the top level are totals across
  all subsets. It returns 400 `invalid_namespace` or `invalid_service_name` if a path segment is not
  a valid Kubernetes name.

A 404 `endpoints_not_found` means that no Endpoints object has that name. The service might not
exist, or it might exist without one, as with a service that has no selector. A service whose
selector matches no pods normally returns 200 with zero addresses.

The endpoint reads the core/v1 `Endpoints` API, which Kubernetes has deprecated in favour of
`EndpointSlice`.

### Workload health

`/api/v1/workloads/health` counts pods and deployments by health, using the [pod](#pods) and
[deployment](#deployments) rules above. It reads only the informer caches and returns 503
`service_unavailable` until all four have synced. The optional `namespace` parameter limits the
counts to one namespace; an invalid or repeated value returns 400 `invalid_namespace`.

The first matching row determines `overall_health`:

| Counts                                 | `overall_health` |
| -------------------------------------- | ---------------- |
| Any pod or deployment is `unhealthy`   | `unhealthy`      |
| Any pod or deployment is `degraded`    | `degraded`       |
| Any other case, including no workloads | `healthy`        |

Pods with `unknown` health are counted in `pods.unknown` but do not affect `overall_health`. A
namespace that does not exist returns zero counts and `healthy`, not 404.

### Events

`internal/resources/event_service.go` reads the Event [informer cache](#informer-caches) and
converts events to API models. `/api/v1/events` does not call the Kubernetes API. It returns 503
`service_unavailable` until all four caches have synced, then keeps returning the last known events
during a Kubernetes API outage.

The endpoint accepts every [collection parameter](#collection-queries), plus these filters. An event
must match all the filters you send.

| Parameter       | Match                                                    | Error code (status 400) |
| --------------- | -------------------------------------------------------- | ----------------------- |
| `involved_kind` | Case-insensitive match on `involved_object.kind`         | `invalid_involved_kind` |
| `involved_name` | Exact, case-sensitive match on `involved_object.name`    | `invalid_involved_name` |
| `type`          | `Normal` or `Warning`, case-insensitive; no other values | `invalid_event_type`    |

Unlike collection parameters, a blank value is an error, as is a repeated parameter. Whitespace
around a value is ignored. An `involved_kind` or `involved_name` that matches nothing returns an
empty list, not 404. `label_selector` matches labels on the event itself, not on the object it
describes. Most events have no labels, so use `involved_kind` and `involved_name` to find the events
for an object.

Events are sorted by `last_timestamp`, newest first, then by namespace and name. Events without any
timestamp come last.

The cursor is an offset into this live list, so events can be repeated or skipped while you are
paging:

- A new event is added at the start and pushes later events back, so the next page can repeat some.
- An unread event that recurs gets a newer `last_timestamp` and can move to a page you have already
  read, so you miss it.
- An event that expires from a page you have already read moves later events forward, so the next
  page can skip some.

When you need a complete result, use narrow filters and a high `limit` (up to 500) so that the
events fit on one page.

Kubernetes components fill in different event fields, so the service uses the first value that is
set:

| Response field     | Sources, in order                                                                                       |
| ------------------ | ------------------------------------------------------------------------------------------------------- |
| `first_timestamp`  | `firstTimestamp`, `eventTime`, `metadata.creationTimestamp`                                             |
| `last_timestamp`   | `lastTimestamp`, `series.lastObservedTime`, `firstTimestamp`, `eventTime`, `metadata.creationTimestamp` |
| `count`            | `count`, `series.count`, then `1`                                                                       |
| `source.component` | `source.component`, `reportingComponent`                                                                |
| `source.host`      | `source.host`, `reportingInstance`                                                                      |

Timestamps are UTC RFC 3339 with whole seconds, and are omitted when no source is set. Sorting uses
the full precision, so events that show the same time can still be in order.

Kubernetes deletes events after a retention period, one hour by default, and they then leave the
cache. An empty list therefore does not prove that nothing happened. Event messages are returned
without redaction; treat them as untrusted.

### Collection queries

The namespace, node, pod, deployment, service and event list endpoints share the query parameters,
errors and response envelope below, and later resource list endpoints will too. The [pod](#pods) and
[deployment](#deployments) lists also accept `status`, and the [event](#events) list accepts
`involved_kind`, `involved_name` and `type`. `/api/v1/clusters` is not paginated. See
[ADR 0005](../decisions/0005-resource-pagination-and-filtering.md) for the reasoning.

| Parameter        | Default        | Accepted values                                 | Error code (status 400)  |
| ---------------- | -------------- | ----------------------------------------------- | ------------------------ |
| `namespace`      | All namespaces | DNS-1123 label, at most 63 characters           | `invalid_namespace`      |
| `label_selector` | No filter      | Kubernetes equality-based or set-based selector | `invalid_label_selector` |
| `limit`          | `50`           | Integer from 1 to 500                           | `invalid_limit`          |
| `cursor`         | First page     | `next_cursor` from the previous page            | `invalid_cursor`         |

Namespaces and nodes are cluster-scoped, so their endpoints do not filter by `namespace`. The shared
parser still rejects an invalid value.

An empty parameter in the table counts as omitted. URL-encode selectors, for example
`label_selector=env%20in%20(prod,staging)`. If several parameters are invalid, the response reports
only the first, in the order of the table. Endpoint-specific filters are checked last, in the order
listed for that endpoint.

A page has this format, where the fields of each item depend on the endpoint:

```json
{
  "items": [{ "name": "payments-api" }],
  "limit": 1,
  "next_cursor": "eyJ2IjoxLCJvZmZzZXQiOjF9",
  "cluster_id": "local"
}
```

`items` is `[]` when nothing matches, and `next_cursor` is omitted on the last page. To read every
page, repeat the request with `cursor` set to `next_cursor` until it is absent. Keep every filter
unchanged: the cursor does not record them, so the service cannot detect a change. Clients must not
parse or build cursors.

To add a list endpoint:

1. Call `ParseListQueryOrWriteError` in the handler, and return if it reports `false`. It has
   already written the error response.
2. In an `internal/resources/` service, list with the query's `LabelSelector` and, for namespaced
   resources, its `Namespace`. `Paginate` does not filter. Prefer an informer cache, and return
   `ErrCacheNotSynced` until it has synced; the handler maps that error to 503
   `service_unavailable`.
3. Convert the objects to API models and sort them by a stable, unique key, such as namespace then
   name. Informer listers do not guarantee an order, and `Paginate` does not sort, so unsorted pages
   can repeat or skip items.
4. Return `models.Paginate(items, query, clusterID)`.
5. In the OpenAPI specification, reference the shared parameters and the `BadRequest` response, and
   extend `PaginatedListResponse` with a typed `items` array.

### Kubernetes API errors

The cluster, namespace, container log, service, service endpoints and deployment history endpoints
return the shared error format with one of these codes when a Kubernetes API call fails.
`/api/v1/ready` always uses `service_unavailable` instead, and the endpoints that read the informer
caches use it while the caches are unsynced. The container log endpoint returns `pod_not_found` only
when Kubernetes reports the pod itself as not found; other not-found responses keep
`kubernetes_not_found`. See [Container logs](#container-logs) for its other specific codes.

| Status | Code                      | Cause                                            |
| ------ | ------------------------- | ------------------------------------------------ |
| 401    | `kubernetes_unauthorized` | Kubernetes rejected the service's credentials    |
| 403    | `kubernetes_forbidden`    | The credentials lack permission                  |
| 404    | `kubernetes_not_found`    | Kubernetes returned not found                    |
| 499    | `request_cancelled`       | The client cancelled the request                 |
| 502    | `kubernetes_error`        | Any other Kubernetes API error                   |
| 503    | `kubernetes_unavailable`  | The Kubernetes API is unreachable or unavailable |
| 504    | `kubernetes_timeout`      | The request timed out                            |

499 is a non-standard status. The client has normally disconnected before it is sent, so expect to
see it in logs rather than in responses. It does not indicate a Kubernetes API problem.

These failures are logged at `warn`, except client cancellations, which are logged at `debug` with
the reason `cancelled`. The same applies to the Kubernetes check in `/api/v1/ready`. The separate
`http request completed` record for a cancelled request is still logged at `info`.

A 401 or 403 refers to the service's own Kubernetes credentials, not the caller's. To diagnose a
failure, repeat the failing request and find its `request_id` and `error_code` in the logs. Raw
upstream errors are not returned or logged.

## Graceful shutdown

On `SIGINT` or `SIGTERM`, the service:

1. Signals the informers to stop. Their caches stay readable but no longer update.
2. Reports not ready, but keeps serving for `HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS` so that load
   balancers can stop sending traffic.
3. Stops accepting connections and waits up to `HTTP_SHUTDOWN_TIMEOUT_SECONDS` for in-flight
   requests. If the timeout expires, it closes the remaining connections.
4. Waits for all informer goroutines to exit.
5. Exits with code 0, or with code 1 if the timeout expired.

A second signal stops the process immediately. In Kubernetes, the two settings must total less than
the Pod's `terminationGracePeriodSeconds`. Locally, set the drain delay to `0` for a faster stop.

## Test and validate

Run the Go checks from `services/kubernetes-service/`:

```bash
gofmt -l .
go vet ./...
golangci-lint run ./...
go test -race -cover ./...
go build -o /dev/null ./cmd/server
```

`gofmt -l .` lists unformatted files but still exits successfully; CI fails if it lists any. Run
`make fmt` to format them.

These checks do not need a cluster. They skip the [Kind integration tests](#kind-integration-tests),
which have the `integration` build tag.

Validate the OpenAPI specifications from the repository root:

```bash
uvx openapi-spec-validator==0.9.0 contracts/openapi/*.yaml
```

The `test` workflow in `.github/workflows/test.yml` runs all of these checks on pull requests and on
pushes to `main`. It also checks the [AI service](ai-service.md) and the [frontend](frontend.md),
and [builds every service image](local-stack.md#test-and-validate). The separate `pre-commit`
workflow repeats the formatting and lint checks.

### Kind integration tests

`services/kubernetes-service/tests/kind_integration_test.go` runs the API against a real Kind
cluster, authenticated with a short-lived token for the service account in the
[RBAC manifests](#rbac-manifests). The tests cover readiness, every resource endpoint, container
logs and events, and check that Kubernetes denies Secret reads and writes to workloads. They are
opt-in: neither `make test` nor CI runs them.

You need:

- Docker, running, and [Kind](https://kind.sigs.k8s.io/)
- A running Kind cluster whose context is in your kubeconfig, with administrator credentials;
  `make cluster-create` sets up both
- A cluster that can pull `busybox:1.36.1`, or already has it

From the repository root, create the cluster if necessary, then run the tests:

```bash
make cluster-create
KUBERNETES_CONTEXT=kind-kubepilot make -C services/kubernetes-service test-integration
```

To call Go directly, run this from `services/kubernetes-service/`:

```bash
KUBERNETES_CONTEXT=kind-kubepilot go test -tags=integration -race -v -count=1 -timeout=10m ./tests/...
```

`-count=1` disables Go's test cache so every run contacts the live cluster and reloads
`infrastructure/local/manifests/rbac.yaml`.

**Safety guard:** the tests use your own credentials to create cluster-scoped objects, so they stop
before changing anything unless both of these are true:

- The context name starts with `kind-`. The tests use `KUBERNETES_CONTEXT`, your current context
  when it is unset, or `kind-kubepilot` if neither is set.
- The API server address is `localhost` or a loopback IP address. The kubeconfig exported for
  Compose, `.kubepilot/kubeconfig`, uses `host.docker.internal` and is therefore refused.

**Changes to the cluster:** you do not need to apply the RBAC manifest first. The tests apply it,
replace any conflicting values and leave it installed. Workloads run in a temporary `kubepilot-it-*`
namespace, which is deleted when the tests finish. If a run is interrupted or reaches the ten-minute
timeout, that namespace can remain. Find it, then delete it by name:

```bash
kubectl --context kind-kubepilot get namespaces
kubectl --context kind-kubepilot delete namespace <namespace-name>
```

If the tests fail during setup:

| Message                     | Action                                                               |
| --------------------------- | -------------------------------------------------------------------- |
| `refusing to use context`   | Set `KUBERNETES_CONTEXT` to a local Kind context                     |
| `load context`              | Run `make cluster-create`, or correct the context name               |
| `from RBAC manifest`        | Check that Docker and the cluster are running: `make cluster-status` |
| `wait for healthy fixtures` | Check that the cluster can pull `busybox:1.36.1`                     |
| `sync informer caches`      | Check the `list` and `watch` rules in `rbac.yaml`                    |
