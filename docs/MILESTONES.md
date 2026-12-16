# Infinite Brain v2 — Execution Milestones (6-Month Rollout Plan)

> Replaces the 178-task v0 backlog with four focused, shippable milestones targeting the `daas` (`BE` + `FE`) pilot first and full company ClickUp exit within 6 months.

---

## Milestone 0 — Clean v2 Foundation (Current)

- [x] Tag v0 codebase as `v0-archive` on `main`
- [x] Write v2 Architecture, Workflow, Security/Mesh, and Milestone specs (`docs/`)
- [x] Author initial embedded Goose SQL schema (`db/migrations/`) + `sqlc` codegen
- [x] Define single-source Protobuf contracts (`api/proto/ib/v1/`) + Buf Connect-Go codegen
- [x] Scaffold compiling Go server (Connect-Go + Vanguard REST), `ib` CLI, `ib-bridge`, `Orchestrator` state machine + tests, and `CapabilityBroker` interfaces
- [x] Lean local `docker-compose.yml` (Postgres 18 + pgvector, MinIO) + CI workflow verifying codegen, tests (`-race`), and lint

---

## Milestone 1 — Source of Truth, Context Compiler & `daas` Pilot Core (Weeks 1–2)

*Goal: 4–5 engineers on `daas` (`BE` + `FE`) pull live company guidelines, business rules, and compiled Context Packs via `ib` CLI and MCP.*

- [ ] **M1.1 — OIDC + Scoped Agent Auth:** Standard `go-oidc/v3` middleware (Microsoft Entra ID / Zitadel) + `agent_identities` hashed bearer tokens + local dev auth mode
- [ ] **M1.2 — Projects, Repos & Milestones API:** Connect/Vanguard CRUD for `projects` (`software` | `general`), `repositories` (`daas-be`, `daas-fe`), `teams`, `milestones`
- [ ] **M1.3 — Knowledge & Rules Plane:** Versioned `guidelines`, `business_rules` (+ semantic conflict check), `decisions` (ADRs), and `search_documents` hybrid search (BM25 `tsvector` + `pgvector` HNSW RRF)
- [ ] **M1.4 — Deterministic Context Pack Compiler:** `CompileContextPack` RPC + `context_hash` staleness detection when a Business Rule changes mid-flight
- [ ] **M1.5 — MCP Server & `ib` CLI v1:** Mount Streamable HTTP `/mcp` on `ib-server` + `ib context`, `ib rules`, `ib decisions`, `ib project` commands
- [ ] **M1.6 — Disposable ClickUp Importer:** `ib import clickup <id-or-list>` populating `initiatives` with `external_source = 'clickup'`

---

## Milestone 2 — Software Factory Engine, Swarm Scheduler & `ib-bridge` (Weeks 3–4)

*Goal: Replace LAN `fast-chat` with TLS durable channels + collision-free multi-agent task execution across `daas-be` and `daas-fe`.*

- [ ] **M2.1 — Initiatives, Specs, Plans & Task DAG API:** Multi-repo `spec_revisions`, `acceptance_criteria`, `design_artifacts`, `plan_revisions`, `tasks` (`human` | `agent`), `task_dependencies` (`blocks` | `relates`)
- [ ] **M2.2 — Postgres State Machine + River Wiring:** Wire `Orchestrator` transitions + River `InsertTx` jobs (`ReapExpiredLeases`, `NotifyGatePending`, `SyncClickUpMirror`, `IndexSearchDocument`)
- [ ] **M2.3 — Swarm Leasing & Anti-Collision Engine:** Atomic `FOR UPDATE SKIP LOCKED` `ClaimTask`, `RenewLease` heartbeats, `fencing_token` enforcement, `write_scope` glob & logical `resource_locks` overlap checker
- [ ] **M2.4 — Durable Channels & `ib-bridge`:** Connect bidirectional `BridgeStream`, `#project`/`#plan`/`#task` channels, `ib decision promote`, and port `fast-chat`'s `--mode t3` and `--mode herdr` adapters
- [ ] **M2.5 — Capability Broker v1 (GitHub App + S3 Presign):** `AWSSecretsStore` / `EnvSecretStore`, GitHub App short-lived repo token broker (`git.push_branch`, `github.open_pr`), S3/MinIO presigned `evidence.presign_put`, immutable `broker_audit_log`

---

## Milestone 3 — Human Review Studio UI, QA Evidence & MS Teams (Months 2–4)

*Goal: PMs, Designers, QA, and Tech Leads (15–20 employees) run all 3 Human Gates natively in IB and start originating new work outside ClickUp.*

- [ ] **M3.1 — Review Studio Web App (TypeScript + React + Connect-Web):** OIDC login + **My Gates ("Waiting on Me")** + **Intake Inbox** + **Project Board & List** (`factory` + `fast` tracks) + **Milestones** + **Knowledge Hub**
- [ ] **M3.2 — QA Evidence Packet Viewer:** Side-by-side design vs. live screenshot/video player, AC verification matrix, inline comments anchored to AC/screenshot/spec with explicit `rejection_target` (`spec` | `design` | `plan` | `implementation`)
- [ ] **M3.3 — Independent Reviewer + QA Agent Loop:** Enforce `qa_agent_id != coder_agent_id`, Playwright/API evidence uploader, automatic fix-task routing up to `max_attempts`
- [ ] **M3.4 — MS Teams Adaptive Cards & ClickUp Status Mirror:** Gate notifications + direct Review Studio links in Teams; outbound status mirror to ClickUp for transition visibility

---

## Milestone 4 — 40-Person Rollout, Headless Swarms & ClickUp Sunset (Months 5–6)

*Goal: Whole company on IB, overnight autonomous swarms executing approved plans, ClickUp cancelled.*

- [ ] **M4.1 — Headless Swarm Bridge (`ib-bridge --mode headless`):** Isolated git worktrees + sandboxed containers on AWS ECS/EC2 pulling tasks autonomously overnight
- [ ] **M4.2 — GitHub Merge Queue + Wave Circuit Breakers + Cost Budgets:** Automatic PR queueing, wave pause on systemic build failure, per-project LLM token/USD caps and cost dashboard
- [ ] **M4.3 — Retrospective Learning Loop:** Cluster recurring human rejection comments → propose candidate guideline/rule updates for Tech Lead 1-click approval
- [ ] **M4.4 — Optional OpenBao Plug-In (`OpenBaoSecretStore`):** Dynamic per-QA-run staging PostgreSQL credentials if required by staging security policy
- [ ] **M4.5 — Company Migration & ClickUp Archive Sunset:** Onboard non-engineering squads onto 0-repo `fast`-track projects, run bulk read-only ClickUp archive import into `search_documents`, cancel ClickUp billing
