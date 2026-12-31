# 0006: Redact and Truncate Pod Container Messages in the Kubernetes Service

- **Status:** Accepted
- **Date:** 2026-12-31
- **Issue / PR:** [#43](https://github.com/emylincon/kubepilot/issues/43)

## Context

`GET /api/v1/pods` and `GET /api/v1/pods/{namespace}/{name}` return normalised `Pod` objects
containing container `state_message` and `termination.message` fields for both regular and init
containers.

In Kubernetes, `termination.message` is workload-controlled and can be populated from the tail of a
container log (`terminationMessagePolicy: FallbackToLogsOnError`). Container `state_message` values
can similarly include connection strings, authorization headers, or error output emitted by
workloads or container runtimes. Because KubePilot's Kubernetes service has no authentication until
Phase 7 and its pod endpoints will be consumed by AI investigation tools in Phase 3, returning these
messages unredacted risks exposing secrets to callers and forwarding them to external LLM providers.

## Decision

Pattern-redact and truncate container `state_message` and `termination.message` during pod
normalisation in `services/kubernetes-service/internal/resources/`, applied consistently to both
`GET /api/v1/pods` and `GET /api/v1/pods/{namespace}/{name}` for regular and init containers:

> **Extended (2026-12-31, [#44](https://github.com/emylincon/kubepilot/issues/44)):** The same
> redaction and truncation pipeline applies to the pod-level `message` field populated from
> Kubernetes pod status (`status.message`) or the `PodScheduled` condition (`status=False`) on
> `Pending` pods.

1. **Pattern redaction first:** Replace secret-like values with `[REDACTED]` before truncating so
   secrets near the length boundary are not split and missed. Patterns cover PEM/PGP private key
   blocks (closed, unclosed, and headless), HTTP `Authorization` / `Bearer` / `Basic` credentials,
   JWTs, URL-embedded userinfo, well-known provider token prefixes, and sensitive key-value pairs
   (in assignments, quoted/escaped JSON, and command-line flags), with a small allowlist of
   diagnostic words so standard Kubernetes and registry errors stay readable. See
   [Container message redaction](../development/kubernetes-service.md#container-message-redaction)
   for the full pattern table.
2. **UTF-8 safe truncation:** Cap each message at 512 bytes, trimming on a valid UTF-8 rune boundary
   and appending `... [truncated]` when shortened.
3. **Layered defence:** This does not replace outbound redaction in `services/ai-service/` before
   external LLM calls in Phase 3, which will still cover all untrusted inputs including container
   logs and Kubernetes events.

## Alternatives Considered

- **Omit messages from the list endpoint and redact on the detail endpoint only:** Reduces payload
  size on bulk lists, but creates an asymmetric `Pod` schema between list and detail responses while
  still requiring the same redaction logic in `kubernetes-service`.
- **Keep `kubernetes-service` unchanged and redact only in `ai-service`:** Consistent with how
  container logs and events are currently returned unredacted, but leaves secret-like termination
  messages exposed on the unauthenticated Phase 1 API and delays enforcement until Phase 3.
- **Remove `state_message` and `termination.message` from both endpoints:** Eliminates leak risk
  entirely, but removes valuable crash and scheduling diagnostics for both human operators and AI
  investigations.

## Consequences

### Positive

- Secret-like strings in container state and termination messages are masked at the cluster boundary
  before reaching any API caller, browser UI, or AI tool.
- Bounding message length to 512 bytes prevents oversized workload termination messages from
  inflating pod list responses or LLM context windows.
- Diagnostic context (key names, header prefixes, and standard Kubernetes status messages) is
  preserved.

### Negative / Trade-offs

- Pattern-based redaction is best-effort and cannot guarantee detection of arbitrary or custom
  secret formats; operators and `ai-service` must still treat container messages as untrusted input.
- Legitimate messages exceeding 512 bytes are truncated, and values matching sensitive key-value
  patterns may occasionally be over-redacted.
