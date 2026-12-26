# 0004: Use Nginx as the Thin Reverse Proxy with Resource-Based Routing

- **Status:** Accepted
- **Date:** 2026-12-26
- **Issue / PR:** [#7](https://github.com/emylincon/kubepilot/issues/7)

## Context

[ADR 0002](0002-thin-reverse-proxy-and-sse.md) established that KubePilot exposes a single API
origin through a thin reverse proxy with Server-Sent Events (SSE) support, and deferred the choice
of proxy product to [#7](https://github.com/emylincon/kubepilot/issues/7).

In addition, both `kubernetes-service` and `ai-service` expose endpoints under `/api/v1`, including
colliding `/api/v1/health` and `/api/v1/ready` paths. Local Docker Compose infrastructure needs both
a concrete proxy implementation and a deterministic routing convention.

## Decision

- Use **Nginx** via the pinned `nginxinc/nginx-unprivileged` image as the thin reverse proxy. It
  runs non-root by default, requires a small static configuration, and provides explicit SSE
  controls (`proxy_buffering off`, `proxy_cache off`, `proxy_http_version 1.1`,
  `proxy_set_header Connection ""`, and an extended `proxy_read_timeout`).
- Use **resource-based routing** that matches the endpoint paths in `plans/project.md`:
  - `/api/v1/investigations`, `/api/v1/conversations`, and `/api/v1/chat` route to `ai-service` with
    SSE buffering disabled.
  - `/api/v1/ai/health` and `/api/v1/ai/ready` rewrite to `ai-service` `/api/v1/health` and
    `/api/v1/ready`.
  - `/api/v1/k8s/health` and `/api/v1/k8s/ready` rewrite to `kubernetes-service` `/api/v1/health`
    and `/api/v1/ready`.
  - All other `/api/v1/*` paths route to `kubernetes-service`.
  - `/` routes to `frontend`.

## Alternatives Considered

- **Caddy:** Simpler syntax and automatic TLS, but Nginx is more widely understood in Kubernetes
  operations environments and is already used to serve the built frontend SPA container.
- **Traefik:** Strong dynamic discovery, but heavier than needed for a static local reverse proxy
  with three upstreams.
- **Service-prefixed routing (`/api/v1/k8s/*` and `/api/v1/ai/*`):** Avoids maintaining a per-route
  list in the proxy, but diverges from the `/api/v1/...` paths documented in `plans/project.md` and
  each service's OpenAPI specification.

## Consequences

### Positive

- Browser URLs match the documented OpenAPI paths for both backend services.
- The proxy container runs non-root out of the box with no custom image build required.
- SSE streaming endpoints explicitly disable buffering and caching.

### Negative / Trade-offs

- Adding a new top-level resource prefix to `ai-service` requires adding a matching `location` block
  in `infrastructure/local/proxy/nginx.conf`.
- Health and readiness probes require service-specific proxy aliases (`/api/v1/k8s/*` and
  `/api/v1/ai/*`) because both services expose `/api/v1/health` and `/api/v1/ready`.
