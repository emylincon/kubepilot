# Kubernetes Service Development

The Go service in `services/kubernetes-service/` owns all Kubernetes, Prometheus and Loki access
(see [ADR 0001](../decisions/0001-service-boundaries.md)). It currently connects to one Kubernetes
cluster and serves health, readiness and cluster metadata. Prometheus and Loki access is planned.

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
cluster is unreachable, the service starts and reports not ready until the cluster responds.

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
| `HTTP_READ_HEADER_TIMEOUT_SECONDS`   | `5`          | 1 to 3600, at most `HTTP_READ_TIMEOUT_SECONDS`      |
| `HTTP_READ_TIMEOUT_SECONDS`          | `15`         | 1 to 3600                                           |
| `HTTP_WRITE_TIMEOUT_SECONDS`         | `20`         | 1 to 3600                                           |
| `HTTP_IDLE_TIMEOUT_SECONDS`          | `60`         | 1 to 3600                                           |
| `HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS`  | `5`          | 0 to 3600                                           |
| `HTTP_SHUTDOWN_TIMEOUT_SECONDS`      | `20`         | 1 to 3600, at least `HTTP_WRITE_TIMEOUT_SECONDS`    |

Invalid configuration stops the service at startup. A variable that is set but blank is an error;
unset it to use the default.

Keep `KUBERNETES_REQUEST_TIMEOUT_SECONDS` below `HTTP_WRITE_TIMEOUT_SECONDS`. Otherwise, the server
can close the connection before it returns a timeout error. The service does not check this.

`.env.example` also defines `PROMETHEUS_URL` and `LOKI_URL` for planned features. The service does
not read them yet.

### Kubernetes authentication

- **`kubeconfig`:** reads the file in `KUBECONFIG`, or `~/.kube/config` when it is unset.
  `KUBERNETES_CONTEXT` overrides the file's current context. `KUBECONFIG` must name one file;
  colon-separated lists are not supported.
- **`incluster`:** uses the Pod's mounted service account. It never falls back to a kubeconfig, and
  startup fails if `KUBECONFIG` or `KUBERNETES_CONTEXT` is set.

The service currently calls only the Kubernetes `/version` endpoint, which default Kubernetes RBAC
lets every client read. A successful check therefore does not prove access to other resources.

## HTTP behaviour

The [OpenAPI specification](../../contracts/openapi/kubernetes-service.yaml) is the source of truth
for endpoints and response formats.

- `/api/v1/health` returns 200 while the process can serve HTTP. Use it for liveness probes.
- `/api/v1/ready` returns 200 only when the service is serving and the Kubernetes API responds. It
  returns 503 while the service is starting or draining, or when the Kubernetes check fails. Use it
  for readiness probes, with a probe timeout longer than `KUBERNETES_REQUEST_TIMEOUT_SECONDS`.
- `/api/v1/cluster` returns the configured cluster's ID, name, Kubernetes version, status and the
  current time. `/api/v1/clusters` returns the same object in a `clusters` array.
- Send `X-Request-ID` to correlate a request with its logs. The service returns the ID it used, and
  replaces a missing or invalid value with a generated UUID.

Logs are JSON on standard output. Successful health and readiness requests are logged at `debug`, so
they do not appear at the default level.

### Kubernetes API errors

The cluster endpoints return the shared error format with one of these codes. `/api/v1/ready` always
uses `service_unavailable` instead.

| Status | Code                      | Cause                                            |
| ------ | ------------------------- | ------------------------------------------------ |
| 401    | `kubernetes_unauthorized` | Kubernetes rejected the service's credentials    |
| 403    | `kubernetes_forbidden`    | The credentials lack permission                  |
| 404    | `kubernetes_not_found`    | Kubernetes returned not found                    |
| 502    | `kubernetes_error`        | Any other Kubernetes API error                   |
| 503    | `kubernetes_unavailable`  | The Kubernetes API is unreachable or unavailable |
| 504    | `kubernetes_timeout`      | The request timed out                            |

A 401 or 403 refers to the service's own Kubernetes credentials, not the caller's. To diagnose a
failure, call `/api/v1/cluster` and find its `request_id` and `error_code` in the logs. Raw upstream
errors are not returned or logged.

## Graceful shutdown

On `SIGINT` or `SIGTERM`, the service:

1. Reports not ready, but keeps serving for `HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS` so that load
   balancers can stop sending traffic.
2. Stops accepting connections and waits up to `HTTP_SHUTDOWN_TIMEOUT_SECONDS` for in-flight
   requests.
3. Exits with code 0, or closes the remaining connections and exits with code 1 if the timeout
   expires.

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

Validate the OpenAPI specifications from the repository root:

```bash
uvx openapi-spec-validator==0.9.0 contracts/openapi/*.yaml
```

The `test` workflow in `.github/workflows/test.yml` runs all of these checks on pull requests and on
pushes to `main`. It also checks the [AI service](ai-service.md) and the [frontend](frontend.md),
and [builds every service image](local-stack.md#test-and-validate). The separate `pre-commit`
workflow repeats the formatting and lint checks.
