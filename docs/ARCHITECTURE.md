# Infinite Brain v2 — System Architecture Blueprint

> **Target deployment:** Single-company internal deployment (starting with a 4–5 engineer pilot on multi-repo `BE` + `FE` services, expanding to ~40 employees and replacing ClickUp within 6 months).

---

## 1. Core Architectural Thesis

Infinite Brain separates **what should be built and why** (Knowledge & Truth) from **how work moves and who owns it right now** (Operational Factory & Swarm State), while keeping **Git** authoritative for source code.

```text
┌──────────────────────────────────────────────────────────────────────────────┐
│                     HUMAN REVIEW STUDIO (TypeScript + React)                 │
│  My Gates │ Intake Inbox │ Project Board & List │ Milestones │ Knowledge Hub │
└──────────────────────────────────────┬───────────────────────────────────────┘
                                       │ Connect-Web (typed RPC)
┌──────────────────────────────────────▼───────────────────────────────────────┐
│                    INFINITE BRAIN CONTROL PLANE (Go Binary)                  │
│                                                                              │
│  1. KNOWLEDGE & TRUTH        2. SOFTWARE FACTORY         3. SWARM SCHEDULER  │
│  • Company Guidelines (vN)   • Multi-Repo Initiatives    • DAG Unblocker     │
│  • Business Rules (vN)       • Factory + Fast Tracks     • SKIP LOCKED Lease │
│  • Architecture ADRs         • Spec & Plan Revisions     • Fencing Tokens    │
│  • Context Pack Compiler     • 3 Role-Routed Gates       • Write-Scope &     │
│  • Hybrid Search (BM25+Vec)  • QA Evidence Matrix          Logical Locks     │
│                              • Stage-Aware Reject Loop   • Budgets/Breakers  │
│                                                                              │
│  4. LIVE MESH & CAPABILITY BROKER                                            │
│  • Durable Channels (#project, #plan, #task, human-inbox) + Decision Promote │
│  • Connect/gRPC Bi-Di Streams (`ib-bridge`) for T3, Herdr, & Headless Fleet  │
│  • Secretless Capability Broker (GitHub App, S3 Presign, Scoped QA Runners)  │
└──────────────┬───────────────────────────┬──────────────────────────┬────────┘
               │ MCP / CLI (`ib`)          │ Connect/gRPC Stream      │ AWS SDK
               ▼                           ▼                          ▼
     Direct Coding Agents           Machine Bridges (`ib-bridge`)   AWS Services
     (Claude Code, Codex,           • --mode t3 (macOS T3 Code)     • RDS PG 18
      Cursor, CI tools)             • --mode herdr (macOS Herdr)    • S3 Evidence
                                    • --mode headless (AWS ECS/EC2) • KMS/Secrets
                                                                    • Entra/Zitadel
```

---

## 2. The Four Planes

### Plane 1: Knowledge & Truth Plane
Replaces scattered `CLAUDE.md` files, ClickUp Docs, and tribal Slack/Teams decisions.
- **Scopes:** `company` (global standards, security, architecture, design system) → `project` (`daas`, `platform`, `ops`) → `initiative` (feature-local decisions).
- **Immutable Versioning:** `guidelines` and `business_rules` have immutable `*_versions` rows with RFC-2119 severity (`must`, `should`, `may`), domain tags (`auth`, `billing`, `backend`, `frontend`), and explicit semantic conflict checks.
- **Deterministic + Hybrid Context Pack Compiler:**
  - Agents never rely on fuzzy vector search alone for mandatory constraints.
  - `CompileContextPack(project_id, task_id)` returns a pinned bundle with a deterministic `context_hash`:
    1. **Mandatory (deterministic):** All active `must` company guidelines + project business rules matching the task's repository/domain tags + pinned `SpecRevision` + Wave 0 contracts + upstream sibling task outputs.
    2. **Advisory (hybrid RRF search):** Top-K related ADRs, prior solved tasks, and retrospective lessons via PostgreSQL `tsvector` (BM25/FTS) + `pgvector` (HNSW cosine) over `search_documents`.
  - **Context Staleness Detection:** Every active task records its injected `context_hash` and `spec_revision_id`. When a human edits a Business Rule mid-flight, IB identifies affected in-flight tasks immediately and notifies/flags them.

### Plane 2: Software Factory Engine
Owns the end-to-end delivery lifecycle across **0..N repositories per project** (supporting multi-repo engineering squads like `daas-be` + `daas-fe` AND 0-repo non-engineering projects like Design/Ops for the ClickUp exit).
- **Two Execution Tracks:**
  - `factory`: Input → Spec → Gate 1 → Design & Plan → Gate 2 → Swarm Execution → Independent QA & Evidence → Gate 3 → Merge Queue.
  - `fast`: Triage → Assign (Human or Agent) → Verify → Done (for bugs, hotfixes, chores, and company ops).
- **Unified Human + Agent Tasks:** Tasks in the same DAG can be assigned to a human (`assignee_kind = 'human'`) or an agent (`assignee_kind = 'agent'`).
- **Orchestration Seam (`internal/orchestrator`):**
  - Implemented first with **PostgreSQL State Machine + River** (`InsertTx` atomically updates domain state, appends `activity_events`, and enqueues background/notification jobs).
  - Waiting days for a human gate consumes zero worker memory or goroutines.
  - Isolated behind a clean `Orchestrator` interface so **Temporal** can be plugged in later only if Phase 3 cloud environment provisioning sagas ever justify operating a separate workflow server.

### Plane 3: Swarm Scheduler & Anti-Collision Engine
Prevents 10–100+ agents from stepping on each other:
- **Atomic Claiming:** `SELECT ... FROM tasks ... FOR UPDATE SKIP LOCKED` + capability matching (`go`, `typescript`, `playwright`, `ios-sim`, `reviewer`).
- **Expiring Leases + Fencing Tokens:** Short-TTL leases (default 5 min, renewed via 30s heartbeats) with monotonic `fencing_token`. Dead agents release work automatically; late submissions with stale tokens are rejected.
- **Contract-First Waves & Resource Locks:** Wave 0 lands shared contracts/migrations first. Tasks declare `write_scope` file globs and logical `exclusive_locks` (e.g., `env:daas-qa`, `repo:daas-be:migrations`, `file:go.mod`). The scheduler refuses overlapping leases.
- **Git Worktree Isolation + GitHub Merge Queue:** Each attempt runs on `ib/<initiative-key>/<task-key>-a<attempt>` in an isolated worktree. Agents never push directly to `main`; verified PRs enter GitHub Merge Queue.
- **Backpressure & Breakers:** Per-project token/USD budgets, wave failure circuit breakers (auto-pause if >30% of a wave fails on the same build error), and human-review WIP caps.

### Plane 4: Live Mesh (`ib-bridge`) & Capability Broker
Unifies real-time agent coordination (evolving `fast-chat`) with zero-secret-leak execution:
- **Durable Scoped Channels:** `#project/<slug>`, `#plan/<id>`, `#task/<id>`, `direct`, and `human:<user>` replace noisy flat LAN broadcasts. Any chat decision promotes to a durable ADR with one command.
- **Bridges (`cmd/ib-bridge`):** Connects existing developer agents (`--mode t3`, `--mode herdr`) and remote headless workers (`--mode headless`) over authenticated TLS Connect/gRPC streams with idle-aware message delivery.
- **Secretless Capability Broker (`internal/broker`):** Agents invoke scoped server-side capabilities (GitHub App PR/branch operations, S3 presigned evidence URLs, staging test runners) with short-lived task tokens—zero raw secrets ever enter agent env vars or chat.

---

## 3. Production Stack & Enterprise Integrations (AWS)

| Component | Local Development | Production (AWS) |
|---|---|---|
| **Control Plane** | `go run ./cmd/server` | ECS Fargate (or EC2) behind internal ALB + VPN/SSO |
| **Database** | Docker `pgvector/pgvector:pg18` | AWS RDS PostgreSQL 18 (`pgvector` enabled) |
| **Migrations** | Embedded Goose (`make db-migrate`) | Same embedded Goose runner on deploy / startup job |
| **Evidence Storage** | Docker MinIO | AWS S3 (private bucket, presigned URLs, lifecycle rules) |
| **Secrets (`SecretStore`)** | Local dev master key (env) | AWS KMS + Secrets Manager via ECS Task IAM Role *(OpenBao plug-in optional for dynamic staging DB roles)* |
| **Human Auth (SSO)** | Dev bypass header (`APP_ENV=local` only) | Standard OIDC (`go-oidc/v3`) → **Microsoft Entra ID** directly OR **Zitadel** federating Microsoft Entra ID |
| **Agent Auth** | Scoped bearer tokens (`ib_agent_...`) | Short-lived HMAC/DB-backed scoped tokens bound to `(owner_user_id or service_account, project_ids, task_id, capabilities)` |
| **Git Integration** | GitHub App (dev org) | Organization **GitHub App** (1h installation tokens minted strictly inside Capability Broker) + GitHub Merge Queue |
| **Notifications** | Stdout / webhook log | **Microsoft Teams** Adaptive Cards (gate alerts, review links, 1-click actions) |
| **ClickUp Transition** | CLI / API importer | Disposable 1-way ClickUp importer + outbound status/link mirror (retired at Month 6) |

---

## 4. API & Client Surface

One `.proto` contract in [api/proto/ib/v1/](../api/proto/ib/v1/) drives every client:

- **Connect-Web (TypeScript):** Human Review Studio calls Connect endpoints directly with end-to-end type safety.
- **gRPC / Connect Streaming:** `ib-bridge` maintains persistent bidirectional streams for presence, heartbeats, task dispatch, and durable channel delivery.
- **REST (`/api/v1/*`):** Automatically transcoded from `google.api.http` Protobuf annotations via **Vanguard**—zero hand-written REST handlers.
- **MCP (`/mcp`, Streamable HTTP + `ib mcp` stdio):** Exposes curated agent tools (`ib_get_context`, `ib_claim_task`, `ib_submit_task`, `ib_request_evidence_upload`, `ib_post_message`, `ib_promote_decision`).
- **Binary Transfers:** Large QA videos, screenshots, and logs never flow through Protobuf/JSON; RPCs issue short-lived S3 presigned URLs.

---

## 5. Rollout Roadmap (4–5 Devs → 40 Employees, 6-Month ClickUp Exit)

1. **Months 1–2 — Pilot Squad (`daas` `BE` + `FE`, 4–5 engineers):**
   - Deploy IB v2 on AWS + OIDC + GitHub App + S3.
   - Load company engineering guidelines and pilot project business rules.
   - Run `ib` CLI, MCP, and `ib-bridge` (`--mode t3`, `--mode herdr`) across the pilot squad.
   - Ship disposable ClickUp importer + status mirror; run first cross-repo `daas` initiatives end-to-end.
2. **Months 3–4 — Product, Design, QA & Next Squads (15–20 employees):**
   - Launch **Human Review Studio UI** (My Gates, Intake Inbox, Board & List, Milestones, Knowledge Hub) + MS Teams Adaptive Cards.
   - Enable automated QA Evidence Runner + stage-aware rejection loops + Fast Track (`bug`/`chore`/`ops`).
   - All new migrated squad work originates natively in IB.
3. **Months 5–6 — Whole Company & ClickUp Sunset (40 employees + 50–100+ agents):**
   - Launch `ib-bridge --headless` worker fleet on AWS ECS/EC2 + GitHub Merge Queue + project token budgets + retrospective guideline proposals.
   - Onboard remaining non-engineering teams onto 0-repo `fast`-track projects.
   - Run one-time ClickUp historical archive import into `search_documents` → cancel ClickUp.
