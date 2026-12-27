# 0005: Resource Pagination Envelope and Opaque Offset Cursor

- **Status:** Accepted
- **Date:** 2026-12-27
- **Issue / PR:** [#26](https://github.com/emylincon/kubepilot/issues/26)

## Context

All Kubernetes service collection endpoints (`/api/v1/pods`, `/api/v1/deployments`, `/api/v1/nodes`,
`/api/v1/namespaces`, `/api/v1/events`, `/api/v1/services`) must share a consistent, bounded query
and pagination contract (`namespace`, `label_selector`, `limit`, opaque `cursor`) and carry
`cluster_id` through cluster-scoped responses. In Phase 1, most collection endpoints read from
in-memory informer caches (`internal/watchers/`), while `/api/v1/namespaces` queries the Kubernetes
API server directly with a bounded request timeout rather than maintaining a dedicated informer
cache.

## Decision

- **Response envelope:** Standardise on `models.ListResponse[T]` with JSON fields `items` (always
  serialised as `[]` when empty), `limit`, `next_cursor` (omitted on the final page), and
  `cluster_id`.
- **Limit bounds:** Default `limit` to `50` with a minimum of `1` and a hard maximum of `500`.
  Out-of-range or non-integer values return `400 Bad Request` with `ErrorResponse`
  (`invalid_limit`).
- **Opaque cursor:** Encode pagination state as a versioned raw URL-safe base64 JSON payload
  (`{"v":1,"offset":N}`) using `base64.RawURLEncoding`, served by a generic `models.Paginate[T]`
  helper. Reject malformed, unknown-field, unsupported-version, or negative-offset cursors with
  `400 Bad Request` (`invalid_cursor`).

## Alternatives Considered

- **Include `total` and `has_more` in the envelope:** Easy for in-memory informer caches, but
  couples the public contract to having full counts available. Omitting `total` keeps the envelope
  compatible with future endpoints backed by upstream APIs that do not return total counts.
- **Omit `cluster_id` from the envelope:** Placing `cluster_id` only on individual items leaves
  empty collection responses without cluster context and breaks consistency with `AGENTS.md`.
- **Keyset cursor (`{"v":1,"after":"<key>"}`):** More resilient to concurrent insertions/deletions
  between pages, but requires every caller to supply a key extractor and sort comparator. Because
  the cursor is versioned (`v: 1`) and opaque to clients, keyset pagination can be introduced in a
  later cursor version (`v: 2`) without breaking the public API.

## Consequences

### Positive

- One reusable generic envelope and pagination helper works across all Phase 1 collection endpoints.
- Clients treat `cursor` as an opaque token, allowing future evolution to keyset or upstream
  continue tokens without changing the HTTP contract.
- Every collection response is bounded and includes `cluster_id`, even when `items` is empty.

### Negative / Trade-offs

- Offset-based pagination over a live informer cache can occasionally duplicate or skip an item if
  resources are added or removed between page requests.
- Informer listers do not guarantee an order and `models.Paginate[T]` does not sort, so every
  endpoint must sort items by a stable, unique key before paginating.
- The cursor does not record the filters it was issued for, so clients must keep them unchanged
  between pages.
- Clients that want a total item count cannot read it from the pagination envelope.
- `/api/v1/namespaces` lists namespaces directly from the Kubernetes API server without an upstream
  `ListOptions.Limit` before sorting and paginating; the call is bounded by the per-request timeout
  and response page size, which is acceptable at typical cluster namespace counts. If a future
  deployment needs to support very large namespace counts or higher request volume, moving
  namespaces to an informer cache avoids changing the HTTP contract.
