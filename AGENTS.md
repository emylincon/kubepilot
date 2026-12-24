# KubePilot Agent and Contributor Guidelines

These rules apply to everyone, human or AI, who changes this repository.

- `plans/project.md` defines **what** to build. This file defines **how** to build it.
- If the two conflict, the plan wins on scope and architecture. Point out the conflict instead of
  silently choosing.
- **Must** and **never** are hard rules. **Prefer** allows exceptions with a stated reason.
- Formatter, linter and type checker configs are the source of truth for mechanical style.

**Guiding principle:** build a reliable Kubernetes operations platform first, then make it
intelligent through AI.

## 1. Architecture

| Component               | Path                           | Owns                                                                                     | Must never                                                                    |
| ----------------------- | ------------------------------ | ---------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| Frontend                | `frontend/`                    | Presentation, user interaction, approval UI                                              | Call Kubernetes, Prometheus, Loki, an LLM or the database directly            |
| Kubernetes service (Go) | `services/kubernetes-service/` | All Kubernetes, Prometheus and Loki access; normalisation; executing approved operations | Contain AI logic or depend on the AI service                                  |
| AI service (Python)     | `services/ai-service/`         | Agent workflow, LLM providers, RAG, investigations, conversations                        | Hold Kubernetes credentials, import a Kubernetes client or run shell commands |

Supporting directories:

- `contracts/`: OpenAPI specifications, shared JSON schemas and examples
- `database/migrations/`: the only place schema changes are made
- `infrastructure/`: Kind, Helm, Terraform and observability configuration
- `docs/`: architecture, development, API, security and decision records

Rules:

- Services communicate only through documented HTTP APIs. Never import code across services.
- The browser uses one API origin. A reverse proxy routes requests; it contains no business logic.
- Each database table has exactly one owning service that writes to it. Other services use the
  owner's API.
- Do not add a service, framework, message broker or datastore without an ADR.
- Carry `cluster_id` through cluster-scoped APIs and data, even while only one cluster is supported.

## 2. Data flow

### Resource queries

```text
React -> proxy -> Go handler -> Go service -> informer cache / Kubernetes API
```

### Investigations

```text
React -> proxy -> AI service -> LangGraph -> typed tool -> Go API -> evidence
                      |
                      +-> SSE progress to React, results to PostgreSQL
```

### Remediation

```text
AI proposal -> validation -> human approval -> revalidation -> Go execution -> audit record
```

- Validate data at every trust boundary: HTTP input, tool arguments, LLM output and upstream
  responses.
- Convert external types to internal models at the boundary. Never expose raw `client-go`, ORM or
  LLM SDK types through an API.
- Prefer informer caches to polling. Fetch logs on demand.
- Bound every list, log query, tool result and agent loop with a limit and a timeout.
- Use SSE for streaming. Stream operational progress, never hidden model reasoning.

## 3. Separation of concerns

Dependencies point inward: transport -> service/domain logic -> interfaces implemented by adapters.

### Go

- `cmd/server/`: configuration loading, dependency wiring and lifecycle only
- `internal/api/`: decode, validate, call a service, encode; no business logic
- `internal/resources/`: domain logic and resource health assessment
- `internal/kubernetes/`, `internal/prometheus/`, `internal/loki/`: external adapters
- `internal/models/`: internal models and API response types
- Add to `pkg/` only when code is genuinely intended for external import

### Python

- `app/api/`: thin FastAPI routes
- `app/agents/`: graph, typed state, nodes and prompts
- `app/tools/`: narrow, validated wrappers around the Go API
- `app/llm/`: provider interface and implementations
- `app/database/`: persistence; no SQL elsewhere

### Frontend

- `src/pages/`: route-level composition
- `src/components/`: rendering and local interaction
- `src/hooks/`: data fetching and reusable stateful logic
- `src/services/`: the only place that makes HTTP or SSE calls
- `src/types/`: shared types, generated from OpenAPI where practical

## 4. Design patterns

Prefer:

- Constructor-based dependency injection
- Small interfaces defined by their consumer
- Adapters for external systems
- Strategy for LLM providers and failure-specific investigations
- Repositories for persistence
- Explicit state machines for incident and remediation status
- Composition over inheritance

Avoid:

- Global mutable state, service locators and import-time side effects
- Catch-all `utils`, `helpers` or `common` modules in backend services
- Interfaces with one implementation, unless needed for a boundary or test
- Abstractions built for hypothetical needs; wait for real duplication
- Boolean parameters that switch a function between behaviours

## 5. Code style and formatting

General:

- UTF-8, LF line endings, final newline and no trailing whitespace.
- Keep functions focused. Prefer early returns to deep nesting.
- Name constants instead of using unexplained literals.
- Delete dead code; do not comment it out.
- Suppress a lint or type error only on the narrowest line, with a reason.
- Do not mix unrelated reformatting with behaviour changes.

| Area       | Format                             | Lint and types                        | Indent   | Line length                                   |
| ---------- | ---------------------------------- | ------------------------------------- | -------- | --------------------------------------------- |
| Go         | `gofmt`, `goimports`               | `go vet`, `golangci-lint`             | Tabs     | No fixed limit                                |
| Python     | `ruff format`                      | `ruff check`, `mypy --strict`         | 4 spaces | 100                                           |
| TypeScript | Prettier                           | ESLint, `tsc --noEmit` in strict mode | 2 spaces | 100                                           |
| YAML, JSON | Prettier, excluding Helm templates | Schema validation where available     | 2 spaces | n/a                                           |
| Markdown   | Prettier                           | `markdownlint-cli2`                   | 2 spaces | 100 (excluding tables, links and code blocks) |

### Go style

- Pass `context.Context` as the first parameter for I/O; never store it in a struct.
- Wrap errors with `fmt.Errorf("list pods: %w", err)`. Inspect them with `errors.Is` or `errors.As`.
- Handle an error or return it. Do not log and return the same error.
- Do not use `panic` for expected failures.
- Every goroutine must have a clear owner and shutdown path.
- Use `log/slog`. Prefer the standard library when it is sufficient.

### Python style

- Type every function signature. Avoid `Any`; validate it immediately at boundaries.
- Use Pydantic for boundary data and typed state for LangGraph.
- Use async I/O in request paths; never block the event loop.
- Catch specific exceptions and preserve causes with `raise ... from err`.
- Use `uv`, and commit `uv.lock`.

### TypeScript and React

- Never use `any`; use `unknown` and narrow it.
- Use function components and named exports, except where tooling requires a default.
- Treat server data as server state; do not copy it into local state without a reason.
- Use effects to synchronise with external systems, not to derive values.
- Handle loading, empty, error and success states for every data view.
- Use semantic HTML, keyboard support and labels. Never convey status by colour alone.
- Use `npm`, and commit `package-lock.json`.

### Markdown

- Wrap prose at 100 characters; tables, links and fenced code blocks are exempt.
- Use one `#` heading per document and increment heading levels by one without skipping.
- Specify a language on every fenced code block; use `text` for plain output or ASCII diagrams.
- Use `-` for unordered lists and `1.` for ordered lists.
- Use blank lines between blocks (headings, lists, code fences, tables). Avoid trailing double-space
  line breaks.
- Use backticks for file paths, commands, endpoints and code identifiers, and keep relative links
  valid.

## 6. Naming

| Item                          | Convention                                                 | Example                  |
| ----------------------------- | ---------------------------------------------------------- | ------------------------ |
| Go packages                   | Short, lowercase                                           | `watchers`               |
| Go files                      | `snake_case.go`                                            | `pod_handler.go`         |
| Go identifiers                | `PascalCase` exported, `camelCase` private                 | `PodService`, `listPods` |
| Python modules, functions     | `snake_case`                                               | `get_pod_logs`           |
| Python classes                | `PascalCase`                                               | `InvestigationState`     |
| React components and files    | `PascalCase`                                               | `PodTable.tsx`           |
| Hooks                         | `useCamelCase`                                             | `usePods.ts`             |
| Other TypeScript files        | `camelCase`                                                | `podService.ts`          |
| Generated UI components       | Keep generator naming                                      | `dropdown-menu.tsx`      |
| Constants                     | Go: `MixedCaps`; Python and TypeScript: `UPPER_SNAKE_CASE` | `MAX_LOG_LINES`          |
| JSON fields, database columns | `snake_case`                                               | `cluster_id`             |
| Database tables               | Plural `snake_case`                                        | `remediation_requests`   |
| REST paths                    | Plural nouns, `kebab-case`                                 | `/api/v1/investigations` |
| Environment variables         | `UPPER_SNAKE_CASE`                                         | `PROMETHEUS_URL`         |
| Kubernetes resources          | `kebab-case`                                               | `payments-api`           |

- Name things by purpose. Avoid vague names such as `data`, `manager` and `process`.
- Prefix booleans with `is`, `has`, `can` or `should` where idiomatic.
- Include units in names when the type does not: `timeout_seconds`.
- Follow Go initialisms: `ID`, `URL`, `HTTP`.
- Use Kubernetes terms exactly: `Pod`, `CrashLoopBackOff`, `namespace`.

## 7. Docstrings and comments

Document the contract: purpose, constraints, side effects and failure behaviour that the signature
does not show.

- **Go:** every exported identifier and package has a doc comment beginning with its name.
- **Python:** public modules, classes and functions use Google-style docstrings. Do not repeat
  types.
- **TypeScript:** use TSDoc for exported hooks, services and non-obvious components.
- Agent tool docstrings are read by the model. State when to use the tool, its limits and what it
  returns.

```go
// ListPods returns pods in namespace from the informer cache.
// An empty namespace lists pods across all permitted namespaces.
func (s *PodService) ListPods(ctx context.Context, namespace string) ([]models.Pod, error)
```

```python
async def get_pod_logs(request: PodLogsRequest) -> PodLogs:
    """Retrieve a bounded log excerpt for one container.

    Use previous logs when a container has restarted.

    Raises:
        ToolAccessError: If the namespace is not permitted.
        UpstreamError: If the Kubernetes service cannot return the logs.
    """
```

Comments explain **why**: constraints, trade-offs, security reasoning or upstream quirks. Do not
narrate the code. Write `TODO(#123): ...` with a linked issue; do not leave untracked TODOs.

## 8. APIs and errors

- Update the OpenAPI contract in the same change as the API.
- Version APIs under `/api/v1`. Breaking changes require a new version or an ADR.
- Use UTC RFC 3339 timestamps and UUIDs for application identifiers.
- Paginate collections with `limit` and an opaque `cursor`.
- Use accurate HTTP status codes and one error format:

```json
{
  "error": {
    "code": "pod_not_found",
    "message": "Pod payments/payments-api was not found.",
    "request_id": "0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11"
  }
}
```

- Error codes are stable. Messages are safe to display and never contain stack traces or
  credentials.
- `/health` reports whether the process is alive. `/ready` reports whether it can serve traffic.
- Retry only transient, idempotent operations, with backoff and a limit.

## 9. Configuration, logging and database

- Read configuration from environment variables into one typed object. Validate it at startup and
  fail fast.
- Add every new variable to `.env.example` with a safe example value.
- Emit structured logs with `service`, `request_id` and, where relevant, `investigation_id` and
  `cluster_id`.
- Never log secrets, tokens, authorization headers, full prompts or raw container logs.
- Propagate request and trace context between services.
- Make every schema change through a migration. Never edit a migration that has been merged.
- Use parameterised queries, explicit constraints and indexes for known query patterns.

## 10. Security

- Kubernetes RBAC is least-privilege and read-only until Phase 6. Never grant `cluster-admin`.
- Never read or expose Secret values, including through APIs, logs or AI tools.
- Never commit credentials, kubeconfigs or `.env` files, or include them in images.
- Treat logs, annotations, events, documents and LLM output as untrusted input.
- Enforce permissions in code, never through prompts alone.
- Redact sensitive data before sending it to an external LLM.
- Never provide a tool that runs arbitrary shell commands or applies arbitrary manifests.
- Bind approval to the exact operation and resource version. Any change invalidates it.
- The AI must never approve its own proposal.
- Containers run as non-root with pinned image versions; never use `latest`.

## 11. AI behaviour

- Every finding cites collected evidence. Never invent logs, metrics, events or resources.
- Separate confirmed facts, inferences, hypotheses and missing evidence.
- Define how confidence is assessed; do not present it as statistical certainty.
- Validate structured model output. After bounded retries, fail explicitly.
- Keep provider-specific code inside `app/llm/`.
- Store prompts in `app/agents/prompts/` and review them like code.
- Keep graph nodes small and state serialisable. Put deterministic decisions in code, not prompts.

## 12. Testing

Ship tests with the behaviour they cover. A bug fix includes a test that fails without the fix.

| Area        | Tools                         | Focus                                      |
| ----------- | ----------------------------- | ------------------------------------------ |
| Go          | `testing`, fake clientset     | Table-driven logic, handlers, API failures |
| Python      | `pytest`                      | Nodes, routing, tools, output validation   |
| Frontend    | Vitest, React Testing Library | User-visible behaviour and view states     |
| Contracts   | OpenAPI and schema validation | Compatibility between services             |
| Integration | Kind                          | Real API server behaviour and RBAC         |
| End to end  | Playwright                    | Critical user workflows                    |

- Test behaviour, not implementation details.
- Cover success, failure and boundary cases, especially timeouts, denied access and empty results.
- Unit tests are deterministic: no real network, LLM, cluster or arbitrary sleeps.
- Mock at system boundaries, not between internal functions.
- Keep live LLM tests separate and opt-in.
- Go tests must pass with `-race`.
- Name tests for behaviour, such as `test_pending_pod_skips_log_collection`.
- Do not weaken, skip or delete a failing test just to make the build pass.
- Demo fixtures must be clearly labelled and used only in demo mode.

## 13. Documentation

Update documentation in the same change as the behaviour.

- `README.md`: overview and quick start
- `docs/development/`: setup and troubleshooting
- `docs/architecture/`: components and data flow
- `docs/api/`: API usage; OpenAPI remains the source of truth
- `docs/security/`: threat model, RBAC and external data sharing
- `docs/decisions/NNNN-title.md`: ADRs with context, decision, alternatives and consequences

Write an ADR for changes to service boundaries, major dependencies, data ownership or security.
Verify documented commands before committing them.

## 14. Dependencies and Git

- Prefer the standard library or an existing dependency. Justify additions by need, maintenance and
  licence.
- Pin dependencies and commit lock files.
- Work on short-lived branches such as `feat/pod-discovery` or `fix/log-timeout`.
- Use Conventional Commits: `feat(k8s): add pod log retrieval`. Scopes: `k8s`, `ai`, `ui`, `infra`,
  `contracts`, `db`, `docs`, `ci`.
- Keep each change focused and `main` working.
- Never bypass hooks with `--no-verify`.

## 15. Agent workflow

1. Read the relevant plan section and inspect existing code before editing.
2. Check open GitHub issues for the active milestone (`gh issue list --milestone "..."`) before
   starting work.
3. Stay within the requested task and current phase.
4. Reuse existing patterns. Do not overwrite unrelated work.
5. For missing minor details, make a reasonable choice and document it. Ask when a decision
   materially affects architecture, security or scope.
6. Implement working behaviour with tests, not placeholder code or commands that silently succeed.
7. Run the relevant format, lint, type, test and build checks.
8. Report what changed, what was verified and what remains. Never claim a check passed if it was not
   run.
9. Do not commit, push or change a non-local cluster unless asked.

### Project tracking

- GitHub Issues and Milestones are the single source of truth for task tracking.
- Milestones map 1:1 to phases in `plans/project.md` (e.g. `Phase 0 – Project Foundation`).
- Every task issue uses the matching scope label (`k8s`, `ai`, `ui`, `infra`, `contracts`, `db`,
  `docs`, `ci`) and includes acceptance criteria.
- Link PRs to issues with `Closes #<id>` so status updates automatically on merge.
- When handing off or discovering follow-up work, comment on the active issue or open a new issue in
  the appropriate milestone.

Use Makefile targets as the standard interface once they exist: `make lint`, `make test` and
`make build`.

## 16. Definition of done

- [ ] Requested behaviour works and has been exercised
- [ ] Tests cover success and failure paths
- [ ] Format, lint, type, test and build checks pass
- [ ] Service boundaries and security rules are respected
- [ ] Contracts, migrations, `.env.example` and docs are updated where relevant
- [ ] ADR added or updated in `docs/decisions/` if service boundaries, major dependencies, data
      ownership or security changed
- [ ] No secrets, dead code, placeholders or untracked TODOs remain
- [ ] Known limitations are reported
