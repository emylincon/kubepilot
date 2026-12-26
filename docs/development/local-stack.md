# Local Stack Development

Docker Compose defines the three KubePilot components with PostgreSQL behind an Nginx reverse proxy.
Separate scripts manage a local Kind cluster. No service connects to PostgreSQL yet, and the
Kubernetes service [cannot reach a cluster from Compose](#kubernetes-access).

## Prerequisites

- Docker, running, with Docker Compose v2
- [Kind](https://kind.sigs.k8s.io/), only for the `cluster-*` targets
- `kubectl`, optional; `make cluster-status` uses it to list nodes

## Run the stack

From the repository root, build the images and start every container in the foreground:

```bash
make dev
```

Open `http://localhost:3000`, or check the AI service from another terminal:

```bash
curl -i http://localhost:3000/api/v1/ai/ready
```

Press `Ctrl+C` to stop the containers. To remove them as well, run:

```bash
docker compose down
```

Database files are kept in the `postgres_data` volume. `docker compose down --volumes` also deletes
that volume and all data in it.

## Kubernetes access

The Kubernetes service needs cluster credentials to start. Compose does not mount a kubeconfig or
pass `KUBERNETES_MODE`, `KUBECONFIG`, `KUBERNETES_CONTEXT`, `KUBERNETES_REQUEST_TIMEOUT_SECONDS` or
`CLUSTER_NAME`, so the `kubernetes-service` container exits with a `load kubeconfig` error. The
proxy can then fail too, because Nginx must resolve every upstream name when it starts.

Until Compose supports cluster access, run the service on the host against the
[Kind cluster](#kind-cluster):

```bash
KUBERNETES_CONTEXT=kind-kubepilot make dev-k8s
```

It listens on `http://localhost:8080`. The Compose proxy does not route to it.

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

| Request path                                                      | Target               | Notes                                    |
| ----------------------------------------------------------------- | -------------------- | ---------------------------------------- |
| `/api/v1/investigations`, `/api/v1/conversations`, `/api/v1/chat` | `ai-service`         | Buffering off for SSE; planned endpoints |
| `/api/v1/ai/health`, `/api/v1/ai/ready`                           | `ai-service`         | Rewritten to `/api/v1/health`, `/ready`  |
| `/api/v1/k8s/health`, `/api/v1/k8s/ready`                         | `kubernetes-service` | Rewritten to `/api/v1/health`, `/ready`  |
| Other `/api/v1/*`                                                 | `kubernetes-service` | Path unchanged                           |
| `/`                                                               | `frontend`           | Unknown paths return the application     |

When the AI service gains a new top-level resource, add a matching `location` block. Otherwise its
requests go to the Kubernetes service.

## Configuration

Compose has a default for every variable it uses and reads `.env` from the repository root if the
file exists. To change a value, copy the example and edit it:

```bash
cp .env.example .env
```

Take care with these values:

- **Hostnames:** `.env.example` targets services run directly on the host. Inside a container,
  `localhost` is the container itself. When using `.env` with Compose, remove `DATABASE_URL` and
  `OLLAMA_BASE_URL` to use the Compose defaults, or set their hosts to `postgres` and
  `host.docker.internal`.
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
  `infrastructure/local/kind/cluster-config.yaml`. It does nothing if the cluster already exists.
- `cluster-status` lists the nodes when `kubectl` is installed. It fails if the cluster does not
  exist.
- `cluster-delete` deletes the cluster. It does nothing if the cluster does not exist.

To connect the Kubernetes service to this cluster, see [Kubernetes access](#kubernetes-access).

The cluster is named `kubepilot` and its `kubectl` context is `kind-kubepilot`. The scripts do not
load `.env`. To use another name, set the variable for each command:

```bash
KIND_CLUSTER_NAME=my-cluster make cluster-create
```

## Test and validate

The infrastructure tests check the Dockerfiles, Compose file, proxy routes, `.env.example`, Kind
scripts, Make targets and the `test` CI workflow. They need Python 3.10 or later but no Docker
daemon or cluster:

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

## Troubleshooting

- **Cannot connect to the Docker API:** start Docker. The Kind scripts also need it, and
  `cluster-status` reports the cluster as missing when Docker is stopped.
- **`kubernetes-service` exits, or the proxy reports `host not found in upstream`:** the service has
  no cluster credentials. See [Kubernetes access](#kubernetes-access).
- **Port 3000 is in use:** run `PROXY_PORT=3001 make dev` and open that port instead.
- **Port 5432 is in use:** stop the other PostgreSQL server. This port is not configurable.
- **The proxy returns 502:** the target service is not accepting connections. Check
  `docker compose ps` and `docker compose logs <service>`, and confirm that the service ports have
  their default values.
