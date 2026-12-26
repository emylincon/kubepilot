# Kubernetes Service Development

The Go service in `services/kubernetes-service/` will own all Kubernetes, Prometheus and Loki access
(see [ADR 0001](../decisions/0001-service-boundaries.md)). It is currently a scaffold: it serves
health endpoints only and does not connect to a cluster yet.

## Prerequisites

- Go 1.26 or later
- [`golangci-lint`](https://golangci-lint.run/) 2.16.0, the version used in CI, only to lint
- [`uv`](https://docs.astral.sh/uv/), only to validate the OpenAPI specification

## Run locally

Every variable has a default, so no configuration is needed:

```bash
cd services/kubernetes-service
go run ./cmd/server
```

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
```

To run the service in a container with the rest of the stack, see
[local stack development](local-stack.md). There, its port is not published to the host; use
`/api/v1/k8s/health` and `/api/v1/k8s/ready` through the reverse proxy instead.

## Configuration

| Variable                            | Default   | Accepted values                                  |
| ----------------------------------- | --------- | ------------------------------------------------ |
| `K8S_SERVICE_HOST`                  | `0.0.0.0` | Listen host                                      |
| `K8S_SERVICE_PORT`                  | `8080`    | 1 to 65535                                       |
| `LOG_LEVEL`                         | `info`    | `debug`, `info`, `warn` (or `warning`), `error`  |
| `CLUSTER_ID`                        | `local`   | Any non-blank identifier                         |
| `HTTP_READ_HEADER_TIMEOUT_SECONDS`  | `5`       | 1 to 3600, at most `HTTP_READ_TIMEOUT_SECONDS`   |
| `HTTP_READ_TIMEOUT_SECONDS`         | `15`      | 1 to 3600                                        |
| `HTTP_WRITE_TIMEOUT_SECONDS`        | `20`      | 1 to 3600                                        |
| `HTTP_IDLE_TIMEOUT_SECONDS`         | `60`      | 1 to 3600                                        |
| `HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS` | `5`       | 0 to 3600                                        |
| `HTTP_SHUTDOWN_TIMEOUT_SECONDS`     | `20`      | 1 to 3600, at least `HTTP_WRITE_TIMEOUT_SECONDS` |

Invalid configuration stops the service at startup. A variable that is set but blank is an error;
unset it to use the default.

`.env.example` also defines `KUBERNETES_MODE`, `PROMETHEUS_URL` and `LOKI_URL` for planned features.
The service does not read them yet.

## HTTP behaviour

The [OpenAPI specification](../../contracts/openapi/kubernetes-service.yaml) is the source of truth
for endpoints and response formats.

- `/api/v1/health` returns 200 while the process can serve HTTP. Use it for liveness probes.
- `/api/v1/ready` returns 503 while the service is starting or draining. Use it for readiness
  probes. It does not check any upstream dependency yet.
- Send `X-Request-ID` to correlate a request with its logs. The service returns the ID it used, and
  replaces a missing or invalid value with a generated UUID.

Logs are JSON on standard output. Successful health and readiness requests are logged at `debug`, so
they do not appear at the default level.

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
