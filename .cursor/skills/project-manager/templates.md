# KubePilot Project Manager Templates

Use these templates to keep discovery artifacts, GitHub issues, and reports consistent.

## 1. Assumption Map (`grill-me`)

```markdown
## Assumption Map: <Feature or Initiative>

### Confirmed Facts

- <Fact grounded in plans/project.md, AGENTS.md, or codebase>

### Risky Assumptions (Validate First)

- **<Assumption>:** <Impact if wrong> — _How to validate:_ <Quick check or spike>

### Open Questions

- <Question needing user decision>
```

## 2. PRD / Feature Spec (`to-spec`)

```markdown
# <Feature Title>

- **Target Phase / Milestone:** <e.g., Phase 1 – Kubernetes Integration>
- **Status:** Draft | Approved
- **Related Issues:** <#id>

## 1. Problem & Goal

<Why this matters and what success looks like.>

## 2. Non-Goals

- <Explicitly out of scope for this phase>

## 3. User Stories

- As a <persona>, I want <capability>, so that <outcome>.

## 4. Requirements & Acceptance Criteria

- [ ] <Observable, testable requirement>

## 5. Architecture & Affected Components

- **Components:** `services/kubernetes-service/`, `contracts/`, etc.
- **Contracts / Migrations / ADRs:** <What needs updating>
- **Security & RBAC:** <Least-privilege and boundary notes>

## 6. Dependencies & Risks

- **Depends on:** <#id or phase deliverable>
- **Risks:** <Key risk and mitigation>
```

## 3. GitHub Issue Templates (`to-tickets`, `limitation`, `enhancement`)

### Task / Implementation Ticket

```markdown
## Goal

<One concise paragraph explaining the outcome.>

## Context

- **Phase:** <Phase N – Name>
- **Spec / Plan Reference:** `plans/project.md` (<section>)
- **Blocked by:** <#id or None>

## Acceptance Criteria

- [ ] <Testable criterion 1>
- [ ] <Testable criterion 2>
- [ ] Unit/integration tests cover success, failure, and boundary cases
- [ ] Docs, contracts, and ADRs updated if applicable

## Out of Scope

- <What not to include in this PR>
```

### Limitation / Bug Ticket

```markdown
## Limitation / Problem

<What is currently limited, missing, or broken, with file/line or command evidence.>

## Impact

<How this affects reliability, security, operability, or downstream phases.>

## Proposed Resolution

<Recommended fix or workaround.>

## Dependencies

- **Blocked by:** <#id or None>

## Acceptance Criteria

- [ ] <Regression test reproduces the limitation and passes with the fix>
- [ ] <Observable verification criteria>
```

### Enhancement Ticket

```markdown
## Motivation

<User or engineering value this enhancement unlocks.>

## Proposed Behaviour

<Clear description of the desired capability.>

## Target Phase & Fit

- **Recommended Milestone:** <Phase N – Name>
- **Architecture Fit:** <Confirms alignment with AGENTS.md service boundaries>
- **Blocked by:** <#id or None>

## Acceptance Criteria

- [ ] <Testable criterion>
```

## 4. Next-Ticket Recommendation (`next-ticket`)

```markdown
## Next Ticket Recommendation

### Recommended: #<id> — <Title>

- **Milestone:** <Phase N> | **Scope:** `<label>`
- **Why now:** <Unblocks #X, #Y / resolves critical path / establishes contract>
- **Dependencies:** <All satisfied, with #ids> (<recorded | inferred>)
- **Next step:** Run `/tackle-ticket <id>` to start implementation.

### Runner-Ups

1. **#<id> — <Title>** (`<label>`): <Brief reason>
2. **#<id> — <Title>** (`<label>`): <Brief reason>
```

## 5. Status Report (`status-report`)

```markdown
# KubePilot Status Update (<YYYY-MM-DD>)

- **Active Milestone:** <Phase N – Name> (<closed>/<total> issues, <pct>%)
- **Health:** On Track | At Risk | Blocked

## Completed Recently

- #<id> <Title> (PR #<pr>)

## In Flight

- PR #<pr> <Title> — <review/CI status>

## Next Up (Sequenced)

1. #<id> <Title>
2. #<id> <Title>

## Blockers, Risks & Variances

- <Blocker or variance against plans/project.md, with proposed mitigation>
```

## 6. Retrospective (`retro`)

```markdown
# Retrospective: <Milestone or Period>

## What Went Well

- <Concrete win backed by PRs/commits>

## Friction & Bottlenecks

- <Recurring blocker, rework, or approval bottleneck>

## Action Items

- [ ] <Specific improvement + owner/issue>
```

## 7. Executive Brief (`brief`)

```markdown
# KubePilot Executive Brief (<YYYY-MM-DD>)

**Summary:** <2–3 sentence overview of progress, health, and trajectory.>

- **Current Phase:** <Phase N – Name> (<pct>% complete)
- **Status:** On Track | At Risk | Blocked
- **Key Wins:** <1–2 highlights>
- **Top Risk:** <Single biggest slip risk and mitigation>
- **Decision Needed:** <Explicit sign-off needed from user, or "None">
```

## 8. Dependency Map (`prioritize`, `groom`)

Use solid arrows for recorded dependencies and dotted arrows for inferred ones.

````markdown
## Dependency Map: <Phase N – Name>

```mermaid
flowchart LR
  A["#<id> <Title>"] --> B["#<id> <Title>"]
  A -.->|inferred| C["#<id> <Title>"]
```

- **Critical path:** #<id> -> #<id> -> #<id>
- **Parallel tracks:** <Issues that can proceed independently>
- **Proposed order:** #<id>, #<id>, #<id>
- **Dependencies to record:** <Inferred links to add as `Blocked by`, or "None">
````

## 9. Risk & Hygiene Audit (`risks`, `hygiene`, `variance`)

```markdown
## Risk & Hygiene Audit: <Phase N – Name> (<YYYY-MM-DD>)

### Plan vs. Actuals

| Planned deliverable | Actual state | Variance | Evidence    |
| ------------------- | ------------ | -------- | ----------- |
| <Deliverable>       | <State>      | <Gap>    | <#id or PR> |

### Risks & Bottlenecks

- **<Risk>** (High | Medium | Low): <Impact and evidence> — _Mitigation:_ <Action>

### Hygiene Gaps

- #<id>: <Stale, missing label/milestone, vague criteria, or duplicate>

### Proposed Changes (Need Approval)

1. <Exact change to an issue, milestone, or plan>
```
