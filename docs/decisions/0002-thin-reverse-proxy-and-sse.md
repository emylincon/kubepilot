# 0002: Use a Thin Reverse Proxy and Server-Sent Events

- **Status:** Accepted
- **Date:** 2026-12-24
- **Issue / PR:** [#3](https://github.com/emylincon/kubepilot/issues/3)

## Context

The browser needs data from both the Go and Python services. The original plan described a "unified
API layer" without defining what provided it. It also listed WebSockets in one section and
Server-Sent Events (SSE) in another.

Investigation progress and AI responses flow from server to browser. User actions, such as starting
an investigation or approving a remediation, are ordinary HTTP requests.

## Decision

- Expose one API origin to the browser through a thin reverse proxy. The proxy only routes requests
  and contains no business logic.
- Use SSE for streaming investigation progress and AI responses. The proxy must not buffer these
  responses.
- Do not use WebSockets initially. Adopting them requires a demonstrated need for bidirectional
  communication and a new ADR.

This ADR does not select a proxy product. That choice belongs to
[#7](https://github.com/emylincon/kubepilot/issues/7).

## Alternatives Considered

- **Custom API gateway service:** could aggregate responses, but adds a fourth service to build and
  maintain and tends to attract business logic.
- **Browser calls each service directly:** needs no proxy, but requires CORS configuration and
  exposes the internal service layout to the frontend.
- **WebSockets:** support two-way messaging, but add connection and protocol handling that one-way
  streaming does not need.
- **Polling:** simple, but slower to show progress and generates unnecessary requests.

## Consequences

### Positive

- The frontend uses one origin and does not need to know where each service runs.
- Business logic stays in the services that own it.
- SSE works over standard HTTP and is straightforward to inspect and test.

### Negative / Trade-offs

- Views that need data from both services must combine it in the frontend.
- Proxy buffering and idle timeouts must be configured and tested for long-lived streams.
- The browser's native `EventSource` supports only GET requests and cannot set custom headers. This
  affects how `POST /chat` streams responses and how streams are authenticated in Phase 7.
- Clients must handle reconnection without losing or duplicating progress events.
