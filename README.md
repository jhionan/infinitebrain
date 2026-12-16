# Infinite Brain

> Entropy is the default. Infinite Brain is the energy you inject to keep software, teams, and autonomous agents in balance.

**infinitebrain.io** — AGPL-3.0 — Go · PostgreSQL 18 · pgvector · Goose · sqlc · Protobuf · Connect-Go · Vanguard · River

---

## What It Is

**Current status — Milestone 0.** The server exposes health checks and metrics. This branch also provides the database schema, generated API contracts, workflow rules, leasing queries and broker policy. The [rollout plan](docs/MILESTONES.md) tracks the services and integrations needed to run the full workflow below.

Teams forget why business rules exist. Specs drift from code. AI coding agents hallucinate context, step on each other's branches, and claim "done" without proof. Meanwhile, humans drown in raw diffs, scattered tickets, and copy-pasted guidelines across ten tools.

This is not a people problem. It is a systems problem.
The natural state of every software organization—and every multi-agent swarm—is entropy.

**Infinite Brain is the control plane that turns company truth into verified software.**

One source of truth for business rules, company guidelines, specs, designs, plans, tasks, and QA evidence.
Agents pull compiled context, coordinate without collisions, execute in parallel across repositories, and prove their work with real evidence.
Humans stop babysitting terminals and sit at the high-leverage gates that actually require judgment: **business rules, design & plans, and real QA evidence.**

> Previous v0 exploration is preserved in git tag `v0-archive`.
> v2 is purpose-built as an **Autonomous Software Factory & Multi-Agent Control Plane**—designed to roll out from a 4–5 engineer pilot squad to an entire company, replacing fragmented PM trackers and ad-hoc agent chat with one coherent loop.

---

## How the Software Factory Works

```text
1. INPUT & BUSINESS RULES   Human adds problem statement, business rules, or imports a ticket
           │
           ▼
2. SPEC & REQUIREMENTS      Spec Agent checks rules for conflicts → produces Spec + Given/When/Then ACs
           │
════ HUMAN GATE 1 ════      PM / Stakeholder resolves open questions & approves business behavior
           │
           ▼
3. DESIGN & TASK PLAN       Architect + Design + QA Agents produce contracts, UI specs, & a multi-repo Task DAG
                            (Wave 0 shared contracts → Wave 1..N disjoint parallel slices)
           │
════ HUMAN GATE 2 ════      Designer & Tech Lead approve architecture, design, & task boundaries
           │
           ▼
4. SWARM EXECUTION          10–100+ agents (T3 Code, Herdr, Claude Code, Codex, headless workers)
                            claim tasks via atomic leases + write-scope locks in isolated git worktrees
           │
           ▼
5. INDEPENDENT QA           Separate Reviewer + QA Agent tests integrated behavior & uploads
                            Evidence Bundle to S3 (screenshots, recordings, logs, AC pass matrix)
           │
════ HUMAN GATE 3 ════      Human inspects Evidence Packet (design vs. reality)
           │                ├── Approve → GitHub Merge Queue lands PRs → Capture lessons
           │                └── Request Changes → Stage-aware loop back to Spec, Design, or Implementation
           ▼
   SHIPPED & LEARNED        Recurring review feedback proposes guideline updates for human approval
```

Not every piece of work needs three gates. Infinite Brain runs **two execution tracks** on the same board:
- **`factory` track** — full 3-gate loop for features and multi-repo changes.
- **`fast` track** — lightweight triage → assign (human or agent) → verify → done for bugs, hotfixes, chores, and non-engineering company operations.

---

## Why It Scales to Hundreds of Agents Without Chaos

Throwing 50 agents at a codebase without a control plane produces merge hell, duplicate work, leaked secrets, and unreviewed slop. Infinite Brain enforces five mechanical guarantees:

1. **Compiled Context Packs (Not Fuzzy RAG Alone)** — Every task receives a deterministic bundle of mandatory company guidelines, matching project business rules, pinned spec revision, and upstream contracts—plus hybrid BM25 + `pgvector` recall of relevant ADRs and past review lessons.
2. **Atomic Leases & Fencing Tokens** — Agents claim eligible DAG tasks via PostgreSQL `SELECT ... FOR UPDATE SKIP LOCKED` with expiring TTL leases and monotonic fencing tokens. Crashed agents recover automatically; stale results are rejected.
3. **Contract-First Waves & Scope Reservations** — Wave 0 lands shared API/schema contracts first. Subsequent tasks declare `write_scope` globs and logical `resource_locks` (shared QA env, migrations, route registries). The scheduler never leases colliding tasks concurrently.
4. **Secretless Capability Broker** — Agents never receive raw GitHub tokens, cloud keys, or staging database passwords in environment variables or chat. They hold a short-lived, task-scoped IB token and invoke authorized capabilities (`pr.create`, `evidence.presign`, `qa.run`) while IB brokers credentials server-side with full audit logging.
5. **Live Agent Mesh (`ib-bridge`) + Durable Channels** — Local developer agents (T3 Code, Herdr, Claude Code, Codex) and remote headless workers connect over Connect/gRPC streams to durable `#project`, `#plan`, and `#task` channels. Idle-aware delivery respects approval prompts, and chat agreements promote to durable ADRs with one command.

---

## Architecture at a Glance

```text
cmd/
  server/             → Infinite Brain Control Plane (Connect-Go + Vanguard REST + River + MCP)
  ib/                 → CLI for engineers and coding agents (`ib context`, `ib task claim`, `ib chat`)
  ib-bridge/          → Machine bridge daemon (`--mode t3 | herdr | headless`) for live agent dispatch
internal/
  orchestrator/       → Software Factory state machine + Orchestrator seam (Postgres + River)
  broker/             → Secretless Capability Broker + SecretStore interface (AWS KMS / OpenBao plug-in)
  health/             → Liveness & readiness probes (Connect + REST via Vanguard)
pkg/
  config/             → Fail-fast typed environment configuration
  database/           → pgxpool + pgvector registration + embedded Goose migration runner
  apperr/             → Typed domain errors mapped cleanly to Connect/HTTP codes
api/
  proto/ib/v1/        → Protobuf service contracts with google.api.http REST mappings
  gen/                → Generated Go messages and Connect-Go handlers (Buf)
db/
  migrations/         → Embedded versioned SQL migrations (Goose, timestamp-prefixed)
  queries/            → sqlc SQL queries (including atomic SKIP LOCKED task claiming)
  sqlc/               → Generated type-safe Go query code (committed for clean builds)
docs/
  ARCHITECTURE.md     → System architecture, AWS stack, OIDC, GitHub/Teams/ClickUp integration
  WORKFLOW.md         → State machine, 3 Human Gates, stage-aware rejection matrix, swarm scheduling
  SECURITY_AND_MESH.md→ Secretless Capability Broker & `ib-bridge` streaming mesh protocol
  MILESTONES.md       → Pragmatic 6-month rollout from 4–5 dev pilot to 40-person company
```

---

## Tech Stack

| Layer | Technology | Why |
|---|---|---|
| **Backend, CLI & Bridge** | Go 1.26+ | Single static binaries for server, CLI, and cross-platform bridges; strong concurrency for 100s of agent streams |
| **Database** | PostgreSQL 18 + `pgvector` | ACID transactions, `FOR UPDATE SKIP LOCKED` leasing, DAG CTEs, full-text + vector hybrid search in one DB |
| **Migrations** | Goose (embedded SQL) | Single SQL history shared across production, CLI, `sqlc`, and tests; timestamp prefixes prevent parallel agent collisions |
| **Query Layer** | `sqlc` + `pgx/v5` | Type-safe generated Go from explicit SQL; zero ORM magic |
| **API Contracts** | Protobuf + Buf + Connect-Go + Vanguard | One `.proto` contract serves Connect-Web (UI), gRPC streams (`ib-bridge`), CLI, and auto-mapped REST (`/api/v1/*`) |
| **Agent Interfaces** | MCP (Streamable HTTP) + `ib` CLI + `ib-bridge` | Works identically across T3 Code, Herdr, Claude Code, Codex, Cursor, and headless swarm workers |
| **Workflow & Jobs** | Postgres State Machine + River | Transactional state transitions + job enqueue in one DB tx; isolated behind an `Orchestrator` interface |
| **Auth** | Standard OIDC (Microsoft Entra ID / Zitadel) + scoped agent tokens | Zero password management for employees; short-lived task-scoped credentials for agents |
| **Secrets Broker** | Capability Broker + `SecretStore` (AWS KMS / Secrets Manager; OpenBao plug-in) | Keeps credentials out of agent context, terminals, and chat history from Day 1 |
| **Evidence Storage** | AWS S3 (MinIO locally) | Presigned direct uploads for screenshots, Playwright/simulator recordings, logs, and test reports |
| **Human Review Studio** | TypeScript + React + Connect-Web *(planned M3)* | Dedicated UI for PMs, Designers, QA, and Tech Leads to clear Gates 1–3 and replace ClickUp |

---

## Quick Start

```bash
# 1. Start local infrastructure (PostgreSQL 18 + pgvector, MinIO)
make docker-up

# 2. Configure environment (make run and make db-* load .env; exported variables win over it)
cp configs/example.env .env

# 3. Apply embedded Goose migrations
make db-migrate

# 4. Run the server
make run
```

Server: `http://localhost:8080` · Liveness: `GET /health/live` · Readiness: `GET /health/ready` · REST API: `/api/v1/*`

---

## Developer Commands

CI uses Buf 1.71.0 and sqlc 1.30.0. Buf runs the Protobuf and Connect-Go plugins locally using the versions in `go.mod`. Run `make check-generated` to compare a fresh generation with the files in your checkout without modifying them.

```bash
make build              # Build ib-server, ib, and ib-bridge binaries
make test               # Run unit tests with race detector
make test-integration   # Run PostgreSQL + Goose migration tests (requires Docker)
make lint               # Run golangci-lint
make db-generate        # Regenerate sqlc code from db/migrations + db/queries
make db-migrate         # Apply Goose migrations to DATABASE_URL
make proto              # Regenerate Connect-Go + Protobuf code via Buf
make check-generated    # Detect missing, stale or unexpected generated files
make docker-up          # Start local Postgres 18 + MinIO
make docker-down        # Stop local services
make help               # List all targets
```

---

## Documentation

| Document | Purpose |
|---|---|
| [AGENTS.md](AGENTS.md) | Canonical engineering standards, architecture rules, and agent workflow (`CLAUDE.md` imports this) |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Complete v2 architecture, AWS topology, and integrations |
| [docs/WORKFLOW.md](docs/WORKFLOW.md) | Software factory state machine, gates, rejection routing, and swarm leasing |
| [docs/SECURITY_AND_MESH.md](docs/SECURITY_AND_MESH.md) | Secretless Capability Broker and `ib-bridge` live mesh protocol |
| [docs/MILESTONES.md](docs/MILESTONES.md) | Phased delivery plan from pilot squad to whole-company ClickUp exit |

---

## License

[AGPL-3.0](LICENSE) — open source, self-hostable.
