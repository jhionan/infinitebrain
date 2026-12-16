# AGENTS.md — Infinite Brain v2

Instructions for every AI coding agent (Claude Code, Codex, Gemini, Cursor, T3 Code, Herdr, and headless swarm workers) working in this repository.

**Infinite Brain v2** is an Autonomous Software Factory and Multi-Agent Control Plane in Go, designed for internal company deployment (starting with a 4–5 engineer pilot squad → ~40 employees + 100+ agents, replacing legacy PM trackers like ClickUp within 6 months). Legacy v0 code lives strictly in git tag `v0-archive`.

---

## Read Before Architectural Changes

| Document | Read when |
|---|---|
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Adding services, tables, AWS/OIDC/GitHub/Teams/ClickUp integrations |
| [docs/WORKFLOW.md](docs/WORKFLOW.md) | Touching initiative states, Human Gates 1–3, rejection loops, or task leasing |
| [docs/SECURITY_AND_MESH.md](docs/SECURITY_AND_MESH.md) | Touching the Capability Broker, secrets, tokens, channels, or `ib-bridge` |
| [docs/MILESTONES.md](docs/MILESTONES.md) | Picking next work or checking milestone scope |

---

## Repository Map

```text
cmd/
  server/          Control plane (Connect-Go v2 + Vanguard REST + probes + /metrics)
  ib/              CLI for engineers, agents, and embedded Goose migrations
  ib-bridge/       Machine bridge daemon (--mode t3 | herdr | headless)
internal/
  orchestrator/    Software Factory state machine + Orchestrator seam (Postgres + River)
  broker/          Secretless CapabilityBroker + SecretStore + fencing/scope policy
  health/          Connect HealthService + /health/live & /health/ready
pkg/
  config/          Fail-fast typed env configuration (zero unused required vars)
  database/        pgxpool (DefaultPoolConfig + BootstrapPoolConfig) + embedded Goose runner
  apperr/          Typed DomainError sentinels mapped to Connect/HTTP codes
api/
  proto/ib/v1/     Source-of-truth Protobuf contracts with google.api.http annotations
  gen/ib/v1/       Buf-generated Go + Connect-Go v2 code (COMMITTED — never edit by hand)
db/
  migrations/      Embedded Goose SQL migrations (YYYYMMDDHHMMSS_<name>.sql)
  queries/         sqlc SQL query definitions
  sqlc/            sqlc-generated Go code (COMMITTED — never edit by hand)
```

---

## Non-Negotiable Architecture Rules

1. **Normalized relational tables — never a polymorphic God Table.**
   - Every operational entity (`projects`, `repositories`, `business_rules`, `guidelines`, `specs`, `plans`, `tasks`, `task_leases`, `resource_locks`, `submissions`, `evidences`, `reviews`, `channels`, `messages`) has explicit tables, foreign keys, and typed `CHECK` states.
   - Unified hybrid retrieval (`tsvector` + `pgvector` HNSW) lives only in `search_documents`.

2. **One API contract: Protobuf + Buf + Connect-Go v2 + Vanguard.**
   - Define every RPC and `/api/v1/*` REST mapping in `api/proto/ib/v1/*.proto` using `google.api.http`.
   - Mount services via `connecthttp.Mount` + `vanguard.Mount` on the shared `http.ServeMux`.
   - Never add hand-rolled REST handlers that duplicate Protobuf services.
   - Plain HTTP routes are allowed *only* for `/health/live`, `/health/ready`, `/metrics`, `/mcp`, inbound webhooks (GitHub/ClickUp/Teams), and presigned S3 transfers.
   - Never pass large QA binaries (videos, screenshots, logs) through Protobuf/JSON—issue short-lived S3 presigned URLs instead.

3. **One migration history: Embedded Goose SQL with timestamp prefixes.**
   - Add migrations as `db/migrations/YYYYMMDDHHMMSS_<name>.sql` with both `-- +goose Up` and `-- +goose Down`.
   - Never use sequential prefixes (`001_`, `002_`) — timestamps prevent parallel-agent merge collisions.
   - Always run migrations with `database.BootstrapPoolConfig` (before `pgvector` exists on fresh DBs) and application queries with `database.DefaultPoolConfig`.
   - Always commit regenerated `db/sqlc/*.go` and `api/gen/**/*.go` so a clean clone builds immediately.

4. **Workflow orchestration behind `internal/orchestrator.Orchestrator`.**
   - Default implementation is the PostgreSQL state machine + River transactional jobs (`InsertTx`), keeping state updates, `activity_events`, and job enqueues inside **one database transaction**.
   - Every gate rejection must specify an explicit `rejection_target` (`spec` | `design` | `plan` | `implementation`). Never retry implementation to fix a bad spec or design.

5. **Secretless Agent Boundary (`internal/broker`).**
   - Coding agents must never receive raw GitHub tokens, AWS keys, or environment database credentials in env vars, prompts, logs, or chat messages.
   - All privileged external actions execute server-side through `CapabilityBroker`, validated against active `(task_id, fencing_token, allowed_caps, write_scope)` and recorded in append-only `broker_audit_log` (`ON DELETE RESTRICT`).

6. **Strict layering.**
   - `Transport (Connect/MCP/CLI)` → `Service` → `Repository (sqlc)` → `PostgreSQL`.
   - No SQL in services or transport handlers. No HTTP/Connect types in domain services.

---

## Go & Coding Standards

- **Logger:** Go stdlib `log/slog` only. Never introduce `zerolog`, `zap`, or `logrus`.
- **Named parameter structs:** Use typed parameter/config structs (`CreateProjectParams`, `PoolConfig`, `ReviewRoutingParams`) instead of long positional parameter lists. Pass heavy structs (`>= 64` bytes) by pointer to satisfy `gocritic: hugeParam`.
- **Explicit types:** Avoid `any` / `interface{}` outside JSON/serialization boundaries.
- **Constructor DI:** Inject dependencies via `NewX(params)` constructors. No `init()` side effects, no package-level mutable state.
- **Context first:** Every I/O function takes `ctx context.Context` as its first argument. For graceful shutdown after signal cancellation, derive timeout contexts from `context.WithoutCancel(ctx)`.
- **Error handling:** Always wrap errors with context (`fmt.Errorf("claiming task %s: %w", taskID, err)`). Use `pkg/apperr` sentinel errors for domain failures. Never silently drop DB or audit errors.
- **Native HTTP/2:** Use Go stdlib `http.Protocols` (`SetHTTP1(true)`, `SetUnencryptedHTTP2(true)`) — never deprecated `golang.org/x/net/http2/h2c`.
- **Tooling & scripts:** Write all helper scripts and tooling in **Go**, not Python.
- **DRY & cleanliness:** Reuse helpers, keep functions focused (`<= 80` lines), zero dead code, zero unused dependencies in `go.mod` or `docker-compose.yml`.

---

## Agent Workflow & Required Verification

### When changing database schema or queries
1. Add a timestamped migration in `db/migrations/YYYYMMDDHHMMSS_<name>.sql` with `Up` and `Down`.
2. Update SQL queries in `db/queries/*.sql`.
3. Run `make db-generate` (`sqlc generate`) and commit updated `db/sqlc/*.go`.
4. Verify `Up` → idempotent `Up` → `Down` → `Up` with `make test-integration` (real `pgvector/pgvector:pg18`).

### When changing Protobuf contracts
1. Edit `api/proto/ib/v1/*.proto` (include `google.api.http` options for REST routes).
2. Run `make proto` (`buf lint && buf generate`) and commit updated `api/gen/**/*.go`.

### Required checks before finishing any task
Run and ensure **all pass with 0 issues**:

```bash
make fmt
make vet
make test          # go test -race -count=1 ./...
make build         # builds ib-server, ib, and ib-bridge
make lint          # golangci-lint run ./... (if host Go > golangci-lint Go, prefix GOTOOLCHAIN=go1.26.1)
```

For database/repository changes, also run:
```bash
make test-integration
```

### Multi-agent & swarm discipline
- Work in an isolated branch/worktree; never commit directly to `main`.
- Stay strictly within your task's declared `write_scope`; if a shared file outside scope must change, escalate instead of silently editing it.
- Never self-approve your own code or QA tasks—verification must run under an independent reviewer/QA agent or human gate.
- Never commit `.env`, private keys, tokens, or raw customer/company secrets.

---

## Out of Scope — Do Not Reintroduce from `v0-archive`

- Personal ADHD timers, chunk planners, spaced repetition ladders, Apple Watch notifications, or personal note-taking flows.
- Multi-tenant public SaaS billing tiers, seat-limit enforcement, PostgreSQL RLS footguns, honeypot endpoints, or HIPAA/EU AI Act no-op compliance stubs.
- Hand-rolled email/password signup, login, or argon2 pepper flows (use standard OIDC for humans and scoped tokens for agents).
- Atlas HCL schemas (`atlas.hcl`, `db/schema/*.hcl`) or unwired local containers (Valkey, OpenBao, Jaeger) in `docker-compose.yml`.
