# AI Service Development

The Python service in `services/ai-service/` will own the agent workflow, LLM providers, RAG,
investigations and conversations (see [ADR 0001](../decisions/0001-service-boundaries.md)). It is
currently a scaffold: it serves health endpoints only and does not call an LLM, a database or the
Kubernetes service yet. It must never hold Kubernetes credentials.

## Prerequisites

- Python 3.13 or later
- [`uv`](https://docs.astral.sh/uv/), which installs the locked dependencies on first run

## Run locally

Every variable has a default, so no configuration is needed. From the repository root:

```bash
make dev-ai
```

Or run the service directly:

```bash
cd services/ai-service
uv run python -m app.main
```

The service reads environment variables only; it does not load `.env` itself. To customise the
configuration, run this from the repository root and edit `.env` before starting the service:

```bash
cp .env.example .env
```

Then export the file and start the service:

```bash
set -a; source .env; set +a
make dev-ai
```

Check it from another terminal:

```bash
curl -i http://localhost:8082/api/v1/health
curl -i http://localhost:8082/api/v1/ready
```

To run the service in a container with the rest of the stack, see
[local stack development](local-stack.md). There, its port is not published to the host; use
`/api/v1/ai/health` and `/api/v1/ai/ready` through the reverse proxy instead.

## Configuration

| Variable          | Default       | Accepted values                                 |
| ----------------- | ------------- | ----------------------------------------------- |
| `AI_SERVICE_HOST` | `0.0.0.0`     | Any non-blank listen host                       |
| `AI_SERVICE_PORT` | `8082`        | 1 to 65535                                      |
| `APP_ENV`         | `development` | Any non-blank name; does not change behaviour   |
| `LOG_LEVEL`       | `info`        | `debug`, `info`, `warn` (or `warning`), `error` |

Invalid configuration stops the service at startup. A variable that is set but blank is an error;
unset it to use the default. `LOG_LEVEL` is shared with the Kubernetes service.

`.env.example` also defines `DATABASE_URL`, `AI_PROVIDER` and the `OPENAI_*` and `OLLAMA_*`
variables for planned features. The service does not read them yet.

## HTTP behaviour

The [OpenAPI specification](../../contracts/openapi/ai-service.yaml) is the source of truth for
endpoints and response formats.

- `/api/v1/health` returns 200 while the process can serve HTTP. Use it for liveness probes.
- `/api/v1/ready` returns 200 once application startup completes and 503 when the application is not
  ready. Use it for readiness probes. It does not check any upstream dependency yet.
- Both endpoints accept `GET` only. Other methods, including `HEAD`, return 405.
- Send `X-Request-ID` to correlate a request with its response. The service returns the ID it used,
  and replaces a missing or invalid value with a generated UUID. Error bodies include the same ID.

FastAPI also serves its generated documentation at `/docs`, `/redoc` and `/openapi.json` on the
service's own port. The specification in `contracts/` takes precedence if they differ. In the local
stack, `http://localhost:3000/docs` is a different page: the
[API contract viewer](local-stack.md#api-contract-viewer), which shows the files in `contracts/`.

## Logging

Logs are JSON on standard output with `service` and, for HTTP requests, `request_id`, `method`,
`path`, `status_code` and `duration_ms`. Successful health and readiness requests are logged at
`debug`, so they do not appear at the default level.

## Shutdown

On `SIGINT` or `SIGTERM`, Uvicorn stops accepting connections, waits up to 20 seconds for in-flight
requests, and then runs application shutdown. Unlike the Kubernetes service, there is no drain delay
before stopping the listener.

## Test and validate

Run the Python checks from `services/ai-service/`:

```bash
uv run pytest
uv run ruff check app tests
uv run ruff format --check app tests
uv run mypy --strict app tests
```

Validate the OpenAPI specifications from the repository root:

```bash
make contracts-validate
```

From the repository root, `make lint` and `make test` run the checks for every component. They also
need the [Kubernetes service](kubernetes-service.md) toolchain, `golangci-lint` and the installed
[frontend](frontend.md) dependencies. `make test` also runs the
[infrastructure tests](local-stack.md#test-and-validate).

The `test` workflow in `.github/workflows/test.yml` runs all of these checks on pull requests and on
pushes to `main`, and [builds the service image](local-stack.md#test-and-validate). The separate
`pre-commit` workflow also runs Ruff and mypy.
