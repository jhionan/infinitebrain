# Infinite Brain v2 — Software Factory Workflow & Swarm Scheduling

This document defines the exact state machine, human review gates, stage-aware rejection routing, and anti-collision mechanics that govern every Initiative and Task.

---

## 1. Two Execution Tracks

Every piece of work enters Infinite Brain as an **Initiative** belonging to a Project and optional Milestone.

| Track | Intended Work | Lifecycle |
|---|---|---|
| **`factory`** | Features, multi-repo changes (`daas` BE + FE), architectural changes | `intake` → `spec_drafting` → **`awaiting_spec_review`** (Gate 1) → `planning` → **`awaiting_plan_review`** (Gate 2) → `executing` → `verifying` → **`awaiting_evidence_review`** (Gate 3) → `integrating` → `done` |
| **`fast`** | Bugs, hotfixes, chores, non-code Design/Ops work | `intake` → `executing` → `verifying` → **`awaiting_evidence_review`** (optional Gate 3) → `done` |

Any non-terminal state can transition to `paused` (budget/breaker/human hold) or `cancelled`.

Pausing records the stage in `initiatives.paused_from_status`. A resume returns to that stage, or rewinds to an earlier work stage (`spec_drafting`, `planning`, `executing`, `verifying`). It never moves past a gate that was still pending.

---

## 2. State Machine Diagram (`factory` Track)

```mermaid
stateDiagram-v2
    [*] --> intake
    intake --> spec_drafting : StartSpec / River job
    spec_drafting --> awaiting_spec_review : SpecRevision submitted

    awaiting_spec_review --> planning : Gate 1 Approved (PM / Owner)
    awaiting_spec_review --> spec_drafting : Gate 1 Rejected (target=spec)

    planning --> awaiting_plan_review : PlanRevision + Design submitted
    awaiting_plan_review --> executing : Gate 2 Approved (Designer + Tech Lead)
    awaiting_plan_review --> planning : Gate 2 Rejected (target=design|plan)
    awaiting_plan_review --> spec_drafting : Gate 2 Rejected (target=spec)

    executing --> verifying : All implementation tasks merged to integration
    executing --> paused : Circuit breaker / budget cap / rule conflict

    verifying --> awaiting_evidence_review : Independent QA + Review PASS
    verifying --> executing : QA / Review FAIL (auto fix task, <= max retries)
    verifying --> paused : Retries exhausted (human escalation)

    awaiting_evidence_review --> integrating : Gate 3 Approved (PM / QA / Requestor)
    awaiting_evidence_review --> executing : Gate 3 Rejected (target=implementation)
    awaiting_evidence_review --> planning : Gate 3 Rejected (target=design|plan)
    awaiting_evidence_review --> spec_drafting : Gate 3 Rejected (target=spec)

    integrating --> done : Merge Queue landed all repo PRs
    paused --> executing : Human resumes (paused in executing or later)
    paused --> planning : Human re-plans (paused in planning or later)
```

---

## 3. Role-Targeted Human Gates

Humans sit ONLY at judgment gates—never polling terminal logs or reading unverified diffs first.

| Gate | Trigger State | Default Approvers | What the Human Sees |
|---|---|---|---|
| **Gate 1 — Requirements & Rules** | `awaiting_spec_review` | Product Owner / Stakeholder | Business rules matched/conflicted, Spec Revision, Given/When/Then ACs, explicit **Open Questions** |
| **Gate 2 — Design & Plan DAG** | `awaiting_plan_review` | Designer (2a) + Tech Lead (2b) | UI mockups/Figma specs, Wave 0 API/schema contracts across repos, Task DAG, `write_scope` boundaries, QA Test Plan, estimated cost budget |
| **Gate 3 — QA Evidence Packet** | `awaiting_evidence_review` | PM / QA / Requestor | Design vs. real screenshots/screen recordings, AC-by-AC verification matrix (`AC-1 ✅ [video]`), independent Reviewer notes, diff/PR links |

### Stage-Aware Rejection Matrix (Non-Negotiable)

Retrying coding 3 times cannot fix a wrong requirement or bad UX. Every Gate rejection carries an explicit `rejection_target`:

| `rejection_target` | Meaning | Exact Action Taken by `Orchestrator` |
|---|---|---|
| `spec` | Misunderstood business rule, missing edge case, or changed scope | Moves initiative to `spec_drafting`, creates `SpecRevision v(N+1)` preloaded with review comments, marks downstream plans stale |
| `design` | Visual/UX flaw, missing state, wrong API shape | Moves initiative to `planning`, routes to Design/Architect Agent with pinned screenshot/comment |
| `plan` | Task boundaries collided, missing repo/dependency, wrong test plan | Moves initiative to `planning`, regenerates affected DAG subgraph while preserving already-verified tasks |
| `implementation` | Code defect, missing AC assertion, minor UI misalignment | Moves initiative to `executing`, creates targeted `fix` Task(s) pinned to failing AC + review comment + evidence link, skips re-approving unaffected tasks |

Each gate accepts only the targets its reviewer can judge, so a rejection never moves work forward:

| Gate | Decided in | Allowed `rejection_target` |
|---|---|---|
| `spec` | `awaiting_spec_review` | `spec` |
| `design`, `plan` | `awaiting_plan_review` | `spec`, `design`, `plan` |
| `evidence` | `awaiting_evidence_review` | all (`fast` track: `implementation` only) |
| `code_review` | `verifying` | `implementation` |

A decision for a gate the initiative is not waiting on fails with `FailedPrecondition`. Gate 2 moves to `executing` only when both `design` and `plan` are approved for the same plan revision.

Every approval or rejection is pinned to the exact immutable `spec_revision_id`, `plan_revision_id`, and `submission_id` reviewed.

---

## 4. Swarm Scheduler & Anti-Collision Rules (100+ Agents)

### 4.1 Dependency Graph & Wave 0 Contract-First Rule
- Task dependencies distinguish **`blocks`** (hard scheduling prerequisite) from **`relates`** (informational context only)—avoiding false cycles.
- Planners MUST place shared cross-task/cross-repo foundations in **Wave 0**:
  - OpenAPI / Protobuf API contracts between `daas-be` and `daas-fe`
  - Shared DB schema migrations
  - Shared interface definitions and route stubs
- Wave `k` tasks only become `ready` when all `blocks` predecessors reach `verified` or `merged`.

### 4.2 Atomic Task Claiming (`FOR UPDATE SKIP LOCKED`)
An eligible agent requests work with its `agent_id`, `capabilities` (e.g., `["go", "postgres"]`), and optional `project_ids`. Inside a single PostgreSQL transaction that starts with `LockTaskClaims` (claims run one at a time, so each sees the locks taken by the previous one):
1. Select highest-priority `ready` task where:
   - `assignee_kind = 'agent'`
   - The initiative is `executing` or `verifying`, and the project is not archived
   - All `required_capabilities` are a subset of the agent's `capabilities`
   - Zero active `resource_locks` overlap the task's `write_scope` globs or `exclusive_locks`
   - New `factory` Wave 0 work is below the project's `max_pending_human_reviews` limit
   - Initiative spend is below `budget_usd`
2. Lock the task row with `FOR UPDATE SKIP LOCKED`.
3. Increment monotonic `fencing_token`, insert `task_leases` (TTL = 5 min), insert `resource_locks` rows for every declared `write_scope` and `exclusive_locks` entry, transition `tasks.status = 'claimed'`, and record `activity_events`.

Write scopes use repository-relative paths separated by `/`. Repeated separators and `.` components are normalized. Blank scopes, absolute paths, backslashes and `..` components grant no files. A single `*` matches within one component. A whole `**` component matches zero or more components, so `internal/**/invoice.go` covers both `internal/invoice.go` and `internal/billing/invoice.go`. The scheduler conservatively reserves overlapping literal prefixes. The broker checks each file against the full pattern.

### 4.3 Heartbeats, Expiry, & Fencing Protection
- Active agents call `RenewLease` every 30–60 seconds. A renewal must match the owning agent and fencing token, extend the deadline and reach the locked row before expiry according to PostgreSQL's clock.
- A periodic River job (`ReapExpiredLeases`, every 30s) expires leases where `expires_at <= statement_timestamp()`, releases their `resource_locks`, and returns tasks to `ready` (up to `max_attempts`, after which it escalates to `paused`).
- Every write (`SubmitTask`, `UploadEvidence`, `BrokerAction`) must present the current `fencing_token`. Stale tokens from zombie/reconnected agents are deterministically rejected with `FailedPrecondition`.

### 4.4 Independent Verification & Evidence Rule
- A Coder agent **cannot** approve or QA its own task.
- The scheduler enforces `qa_agent_id != coder_agent_id` (and prefers a different model/session when configured).
- Pre-submit verification checks `git diff --name-only` against declared `write_scope`; out-of-scope edits fail submission unless escalated and lock-approved.

### 4.5 Wave Circuit Breakers & Backpressure
- **Wave Circuit Breaker:** If ≥ 30% of tasks in a wave (minimum 3) fail with matching build/contract errors, IB transitions the initiative to `paused` and notifies the Tech Lead in MS Teams instead of letting dozens of agents burn tokens against a broken base.
- **Human Review Backpressure:** Each project defines `max_pending_human_reviews` (default `10`). Once hit, the scheduler pauses claiming new `factory` Wave 0 work until humans clear existing gates.

---

## 5. Orchestrator Seam (`internal/orchestrator`)

All workflow transitions run behind the `Orchestrator` interface:

```go
type Orchestrator interface {
    StartInitiative(ctx context.Context, params StartInitiativeParams) error
    SubmitReviewDecision(ctx context.Context, params *ReviewDecisionParams) (InitiativeStatus, error)
    SubmitTaskResult(ctx context.Context, params *TaskResultParams) error
    HandleLeaseExpired(ctx context.Context, params LeaseExpiredParams) error
}
```

- **Default Implementation (v2):** PostgreSQL transactional state machine + **River** (`InsertTx`), guaranteeing every state transition and async job enqueue commit atomically.
- **Future Plug-in Path:** If Phase 3 ever demands multi-step AWS preview-environment provisioning sagas, a Temporal implementation can sit behind this exact interface without changing domain models, Protobuf APIs, or the Review Studio UI.

---

## 6. Retrospective Learning Loop (Human-Gated)

When humans reject work at Gate 1–3 or agents exceed retry thresholds:
1. IB logs structured failure signals (`rejection_target`, violated rule IDs, missing context, retry count).
2. A periodic River job clusters recurring rejection comments within a project (e.g., ≥ 3 similar comments over 30 days).
3. IB drafts a **Candidate Guideline / Business Rule** update referencing the exact review comments and routes it to the Tech Lead / PM for 1-click approval—preventing silent self-modification while continuously tightening company standards.
