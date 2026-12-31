# Local Stack Development

Docker Compose defines the three KubePilot components with PostgreSQL behind an Nginx reverse proxy.
Separate scripts manage a local Kind cluster, which the Kubernetes service
[connects to from Compose](#kubernetes-access). No service connects to PostgreSQL yet.

## Prerequisites

- Docker, running, with Docker Compose v2
- [Kind](https://kind.sigs.k8s.io/), for the local cluster
- `kubectl`, optional; `make cluster-status` uses it to list nodes, and you need it to
  [apply the RBAC manifests](#read-only-rbac)

## Run the stack

From the repository root, create the cluster, then build the images and start every container in the
foreground:

```bash
make cluster-create && make dev
```

Create the cluster first, because `make dev` needs the kubeconfig that `make cluster-create`
exports.

Open `http://localhost:3000`, or check the services from another terminal:

```bash
curl -i http://localhost:3000/api/v1/cluster
curl -i http://localhost:3000/api/v1/k8s/ready
curl -i http://localhost:3000/api/v1/ai/ready
```

To browse the API contracts, open the [API contract viewer](#api-contract-viewer) at
`http://localhost:3000/docs`.

Press `Ctrl+C` to stop the containers. To remove them as well, run:

```bash
docker compose down
```

Database files are kept in the `postgres_data` volume. `docker compose down --volumes` also deletes
that volume and all data in it.

## Kubernetes access

`make cluster-create` exports a kubeconfig for the [Kind cluster](#kind-cluster) to
`.kubepilot/kubeconfig`, and Compose mounts it into the `kubernetes-service` container:

```text
kind get kubeconfig
  -> .kubepilot/kubeconfig             server: https://host.docker.internal:<port>
  -> /var/run/kubepilot/kubeconfig     read-only mount in kubernetes-service
  -> Kind API server                   TLS verified
```

- **Address:** inside a container, `127.0.0.1` is the container itself, so the export replaces it
  with `host.docker.internal`. Your own `~/.kube/config` keeps the loopback address.
- **TLS:** `infrastructure/local/kind/cluster-config.yaml` adds `host.docker.internal` to the API
  server certificate (`certSANs`), so certificate verification stays on.
- **Permissions:** the directory is `0700`, which keeps other host users out. The file is `0644` so
  that the container's non-root user (UID `10001`) can read it.
- **Credentials:** the file holds Kind's administrator credentials for the local cluster. Git
  ignores `.kubepilot/`; never commit or share the file. `make cluster-delete` removes it. The
  [read-only RBAC manifests](#read-only-rbac) do not restrict these credentials.

### Existing Kind clusters

A cluster created before `host.docker.internal` was added to `certSANs` fails TLS verification from
Compose. Recreate it once, which deletes everything in the cluster:

```bash
make cluster-delete && make cluster-create
```

Running `make cluster-create` alone refreshes the kubeconfig but does not change the certificate.
Restart the stack after recreating a cluster, because the service reads the kubeconfig only at
startup.

### When the cluster is unavailable

The proxy, frontend and AI service keep working in each case.

| Condition                                              | `kubernetes-service`                            | Kubernetes routes through the proxy     |
| ------------------------------------------------------ | ----------------------------------------------- | --------------------------------------- |
| Kubeconfig missing or invalid, or context not in it    | Exits at startup with a `load kubeconfig` error | 502 from the proxy                      |
| Cluster stopped, unreachable or failing TLS validation | Starts, and recovers when the cluster responds  | 503 or 504 from the service; health 200 |

### Run the service on the host

To work without the container, or if it cannot reach the cluster, run the service on the host:

```bash
KUBERNETES_CONTEXT=kind-kubepilot make dev-k8s
```

It uses your default kubeconfig and listens on `http://localhost:8080`. The Compose proxy does not
route to it.

**Docker Engine on Linux:** Kind publishes the API server on the host's `127.0.0.1` by default,
while `host.docker.internal` resolves to the Docker bridge address. The container therefore cannot
normally reach the cluster. Use the host-run option. Docker Desktop forwards `host.docker.internal`
to the host's loopback address, so it is not affected.

## Containers

| Compose service      | Container port | Host port                    | Image source                             |
| -------------------- | -------------- | ---------------------------- | ---------------------------------------- |
| `proxy`              | 8080           | `PROXY_PORT`, default `3000` | `nginxinc/nginx-unprivileged`            |
| `frontend`           | 8080           | Not published                | `frontend/Dockerfile`                    |
| `kubernetes-service` | 8080           | Not published                | `services/kubernetes-service/Dockerfile` |
| `ai-service`         | 8082           | Not published                | `services/ai-service/Dockerfile`         |
| `postgres`           | 5432           | 5432                         | `pgvector/pgvector`                      |

The proxy and the three application images run as non-root users.

## Proxy routing

`infrastructure/local/proxy/nginx.conf` defines the routes.
[ADR 0004](../decisions/0004-nginx-reverse-proxy-and-routing.md) explains them.

| Request path                                                      | Target                 | Notes                                          |
| ----------------------------------------------------------------- | ---------------------- | ---------------------------------------------- |
| `/api/v1/investigations`, `/api/v1/conversations`, `/api/v1/chat` | `ai-service`           | Buffering off for SSE; planned endpoints       |
| `/api/v1/ai/health`, `/api/v1/ai/ready`                           | `ai-service`           | Rewritten to `/api/v1/health`, `/ready`        |
| `/api/v1/k8s/health`, `/api/v1/k8s/ready`                         | `kubernetes-service`   | Rewritten to `/api/v1/health`, `/ready`        |
| Other `/api/v1/*`                                                 | `kubernetes-service`   | Path unchanged                                 |
| `/docs`, `/docs/`                                                 | `proxy` (static files) | Contract viewer; `/docs` redirects to `/docs/` |
| `/docs/openapi/*.yaml`                                            | `proxy` (static files) | Specifications from `contracts/openapi/`       |
| `/`                                                               | `frontend`             | Unknown paths return the application           |

When the AI service gains a new top-level resource, add a matching `location` block. Otherwise its
requests go to the Kubernetes service.

The proxy looks up `kubernetes-service` through Docker's DNS at request time and caches the result
for 10 seconds. It can therefore start, and serve the other routes, while that service is down.

## API contract viewer

With the stack running, open `http://localhost:3000/docs` to browse the OpenAPI specifications in
Swagger UI. Use the selector in the top bar to switch between the two services. The proxy also
serves the raw files:

- `http://localhost:3000/docs/openapi/kubernetes-service.yaml`
- `http://localhost:3000/docs/openapi/ai-service.yaml`

Compose mounts `contracts/openapi/` and `infrastructure/local/proxy/docs/` read-only into the
`proxy` container. After editing a specification, reload the page to see the change.

**Try it out** sends real requests to `/api/v1/...` on the same origin, so they follow the
[proxy routes](#proxy-routing). Because both services define `/health` and `/ready` under `/api/v1`,
the viewer rewrites those probe paths to `/api/v1/k8s/*` or `/api/v1/ai/*` based on the selected
specification so each check reaches the right service.

The viewer is for local development only and must not be included in production manifests. The
browser loads the Swagger UI assets from `unpkg.com`, so the page needs internet access; the raw
files do not.

## Configuration

Compose has a default for every variable it uses and reads `.env` from the repository root if the
file exists. To change a value, copy the example and edit it:

```bash
cp .env.example .env
```

Take care with these values:

- **Hostnames:** `DATABASE_URL` and `OLLAMA_BASE_URL` apply only to services run directly on the
  host. Compose builds its own database URL from the `POSTGRES_*` values and reads
  `COMPOSE_OLLAMA_BASE_URL` for Ollama.
- **Kubernetes:** Compose passes `KUBERNETES_CONTEXT` (default `kind-kubepilot`), `CLUSTER_NAME`
  (default `Local Kind`) and `KUBERNETES_REQUEST_TIMEOUT_SECONDS` (default `5`). It always sets
  `KUBECONFIG` to the mounted file and ignores your own value, so keep `KUBERNETES_MODE` at
  `kubeconfig`. Compose does not pass `KUBERNETES_INFORMER_RESYNC_SECONDS`, so the container uses
  the default of `300`.
- **Kubeconfig path:** `COMPOSE_KUBECONFIG` changes the exported and mounted file. Relative paths
  start at the repository root. The Kind scripts do not load `.env`, so also set it in the shell
  when you run `make cluster-create` and `make cluster-delete`. Never point it at `~/.kube/config`:
  the scripts overwrite and delete the file, and set its directory to `0700`.
- **Service ports:** keep `K8S_SERVICE_PORT` at `8080` and `AI_SERVICE_PORT` at `8082`. The proxy
  configuration uses these ports directly.
- **Database credentials:** if you change a `POSTGRES_*` value, update `DATABASE_URL` to match.
  PostgreSQL applies these values only when it first creates the `postgres_data` volume.
- **HTTP timeouts:** Compose does not pass the `HTTP_*` variables to the Kubernetes service, so they
  affect only a service run directly on the host.

The database password in `.env.example` is for local development only. Never commit `.env`.

## Kind cluster

```bash
make cluster-create
make cluster-status
make cluster-delete
```

- `cluster-create` creates one control-plane node and one worker from
  `infrastructure/local/kind/cluster-config.yaml`, then exports the
  [kubeconfig for Compose](#kubernetes-access). If the cluster already exists, it only refreshes the
  kubeconfig.
- `cluster-status` lists the nodes when `kubectl` is installed. It fails if the cluster does not
  exist.
- `cluster-delete` deletes the cluster and the exported kubeconfig. It does nothing if the cluster
  does not exist.

The cluster is named `kubepilot` and its `kubectl` context is `kind-kubepilot`. The scripts do not
load `.env`. To use another name, set the variable for each command, and select the matching context
when you start the stack:

```bash
KIND_CLUSTER_NAME=my-cluster make cluster-create
KUBERNETES_CONTEXT=kind-my-cluster make dev
```

### Read-only RBAC

`infrastructure/local/manifests/rbac.yaml` defines a least-privilege service account for the
Kubernetes service. `make cluster-create` does not apply it, and the local stack does not need it.
To install it, run this from the repository root:

```bash
kubectl --context kind-kubepilot apply -f infrastructure/local/manifests/rbac.yaml
```

See [RBAC manifests](kubernetes-service.md#rbac-manifests) for the permissions it grants and how to
check them.

## Test and validate

The infrastructure tests check the Dockerfiles, Compose file, proxy routes, `.env.example`, Kind
scripts, RBAC manifests, Make targets and the `test` CI workflow. They need Python 3.10 or later but
no Docker daemon or cluster:

```bash
python3 -m unittest discover -s infrastructure/tests -p "test_*.py"
```

`make test` includes them. The `infrastructure` job in the `test` workflow
(`.github/workflows/test.yml`) also runs them on every pull request and push to `main`, and
validates the resolved Compose configuration. Check the resolved Compose configuration with:

```bash
docker compose config
```

The `docker` job in the same workflow builds the `kubernetes-service`, `ai-service` and `frontend`
images without publishing them. To build the same images locally, with Docker running:

```bash
docker compose build
```

To test the Kubernetes service and its RBAC permissions against a running Kind cluster, use the
opt-in [Kind integration tests](kubernetes-service.md#kind-integration-tests).

## Troubleshooting

- **Cannot connect to the Docker API:** start Docker. The Kind scripts also need it, and
  `cluster-status` reports the cluster as missing when Docker is stopped.
- **`kubernetes-service` exits with `load kubeconfig`:** run
  `docker compose logs kubernetes-service` to see the cause. If the context does not exist, set
  `KUBERNETES_CONTEXT` to match the cluster. If the kubeconfig is missing, run
  `make cluster-create`, then `make dev`.
- **`.kubepilot/kubeconfig` is a directory:** Docker can create an empty directory when `make dev`
  runs before the kubeconfig exists. `make cluster-create` replaces an empty directory
  automatically; manual removal is needed only if it is non-empty or owned by root (possible on
  Linux).

  ```bash
  docker compose down
  rm -rf .kubepilot/kubeconfig
  make cluster-create && make dev
  ```

- **`/api/v1/cluster` returns 503 or 504:** the service is running but cannot reach the cluster. Run
  `make cluster-status`. If the cluster is healthy, it may need to be
  [recreated once](#existing-kind-clusters). On Linux, see
  [Run the service on the host](#run-the-service-on-the-host).
- **`/api/v1/k8s/ready` returns 503 but `/api/v1/cluster` returns 200:** the informer caches have
  not synced, or the service is shutting down. While they are unsynced, the node, pod, container
  log, deployment and workload health endpoints also return 503. See
  [Informer caches](kubernetes-service.md#informer-caches).
- **Port 3000 is in use:** run `PROXY_PORT=3001 make dev` and open that port instead.
- **`/docs` is blank:** the browser cannot load Swagger UI from `unpkg.com`. Check your internet
  access and any content blocker.
- **Port 5432 is in use:** stop the other PostgreSQL server. This port is not configurable.
- **The proxy returns 502:** the target service is not accepting connections. Check
  `docker compose ps` and `docker compose logs <service>`, and confirm that the service ports have
  their default values.
