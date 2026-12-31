# Architecture Decision Records

This directory stores Architecture Decision Records (ADRs) for KubePilot.

## When to Write an ADR

Add or update an ADR whenever a change affects:

- Service boundaries or inter-service communication
- Major dependencies, frameworks, or datastores
- Database table ownership or schema strategy
- Security model, RBAC, or remediation approval rules

## How to Add an ADR

1. Copy [`0000-template.md`](0000-template.md) to `NNNN-short-title.md` using the next sequential
   number.
2. Fill in every section, and remove the backticks around the template's placeholder links.
3. Add the new ADR to the index table below in the same pull request.

## Index

| ID   | Title                                                                                                           | Status   | Date       |
| ---- | --------------------------------------------------------------------------------------------------------------- | -------- | ---------- |
| 0000 | [ADR Template](0000-template.md)                                                                                | Template | 2026-12-24 |
| 0001 | [Separate Frontend, Kubernetes and AI Services](0001-service-boundaries.md)                                     | Accepted | 2026-12-24 |
| 0002 | [Use a Thin Reverse Proxy and Server-Sent Events](0002-thin-reverse-proxy-and-sse.md)                           | Accepted | 2026-12-24 |
| 0003 | [Give Each Database Table a Single Owning Service](0003-single-owner-database-tables.md)                        | Accepted | 2026-12-24 |
| 0004 | [Use Nginx as the Thin Reverse Proxy with Resource-Based Routing](0004-nginx-reverse-proxy-and-routing.md)      | Accepted | 2026-12-26 |
| 0005 | [Resource Pagination Envelope and Opaque Offset Cursor](0005-resource-pagination-and-filtering.md)              | Accepted | 2026-12-27 |
| 0006 | [Redact and Truncate Pod Container Messages in the Kubernetes Service](0006-pod-container-message-redaction.md) | Accepted | 2026-12-31 |
