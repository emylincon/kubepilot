# 0003: Give Each Database Table a Single Owning Service

- **Status:** Accepted
- **Date:** 2026-12-24
- **Issue / PR:** [#3](https://github.com/emylincon/kubepilot/issues/3)

## Context

The Go and Python services share one PostgreSQL database. If both could write to the same tables,
validation rules would be duplicated and schema changes could break either service.

Remediation makes this a security concern. The AI service proposes changes but must never approve
them, so it must not be able to write approval state.

## Decision

Each table has exactly one owning service that writes to it. Other services use the owner's API.

| Owner                 | Tables                                                                                                                          |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Go Kubernetes service | `clusters`, `remediation_requests`                                                                                              |
| Python AI service     | `conversations`, `messages`, `investigations`, `investigation_evidence`, `incidents`, `knowledge_documents`, `knowledge_chunks` |

Ownership of `users` is deferred to a separate ADR before authentication is implemented in Phase 7.

The Go service owns `remediation_requests` so that validation, approval state and execution are
enforced outside the AI service. The AI service submits proposals through the Go API.

All schema changes are made through `database/migrations/`, regardless of the owner.

## Alternatives Considered

- **Shared write access:** simpler at first, but couples both services to the schema and allows the
  AI service to alter approval state.
- **A separate database per service:** stronger isolation, but more to operate than the first
  release justifies. Single ownership keeps this option open.
- **AI service owns all tables:** keeps the Go service free of database access, but places approval
  records under the control of the service that creates the proposals.

## Consequences

### Positive

- Each table has one place where its rules are enforced.
- The AI service has no write path to approval state.
- Tables can be moved to separate databases later with less rework.

### Negative / Trade-offs

- The Go service needs its own database access.
- Reading another service's data requires an API call instead of a join.
- Remediation spans both services: Go owns the request, while the AI service owns the related
  incident. Keeping their statuses consistent must be designed before Phase 6.
- Ownership is only a convention until each service has its own database role with write access
  limited to its tables. These roles should be created with the first migrations.
