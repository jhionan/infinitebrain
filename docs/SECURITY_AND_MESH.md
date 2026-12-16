# Infinite Brain v2 — Secretless Capability Broker & Live Agent Mesh

This document specifies two foundational subsystems:
1. **Capability Broker (`internal/broker`)** — letting 40+ employees' agents and headless swarms act on GitHub, AWS S3, and staging environments without ever exposing raw credentials to an agent's terminal, prompt, or chat history.
2. **Live Agent Mesh (`cmd/ib-bridge`)** — evolving `fast-chat`'s macOS T3/Herdr bridge model into an authenticated, TLS-encrypted, company-wide coordination mesh with durable channels.

---

## 1. Secretless Agent Capability Broker

### The Core Security Invariant
> **An AI coding agent must never possess a raw secret it could echo, log, or leak into a conversation.**

Injecting `GITHUB_TOKEN`, `AWS_SECRET_ACCESS_KEY`, or staging DB URLs into an agent's shell environment fails the moment an agent runs `env`, prints a curl error, or pastes logs into chat.

### Architecture

```text
Coding Agent (T3 / Herdr / Claude / Headless Worker)
  │  Holds ONLY: IB_TASK_TOKEN (short-lived, bound to task_id + fencing_token + allowed capabilities)
  │
  ▼  RPC: ExecuteCapability(capability="github.open_pr", params={branch, title, body})
Infinite Brain Capability Broker (server-side)
  ├── 1. Verify IB_TASK_TOKEN signature, expiry, and that the agent holds the live task lease + fencing_token
  ├── 2. Check Policy: is capability allowed for (project, task.role, repo)?
  │      Pushes and PRs must use the leased source branch.
  │      Pushes also require a nonempty server-computed diff within write_scope.
  ├── 3. Fetch/mint short-lived credential from SecretStore (AWS KMS/Secrets Manager or OpenBao)
  ├── 4. Execute scoped operation server-side (or return single-use presigned URL)
  ├── 5. Scrub response payload (strip any tokens/auth headers)
  ├── 6. Append immutable row to broker_audit_log (ON DELETE RESTRICT)
  ▼
Agent receives ONLY the safe outcome: { pr_url, pr_number, presigned_put_url, test_summary }
```

### Core Capabilities

| Capability | What the Agent Requests | What the Broker Does Server-Side | What the Agent Receives |
|---|---|---|---|
| `git.push_branch` | Push commits for its assigned task branch `ib/<init>/<task>-a<n>` | Mints 1-hour single-repo GitHub App token, enforces branch-prefix & `write_scope` check, proxies git push | Push ref & commit SHA |
| `github.open_pr` | Open/update PR targeting integration branch or `main` | Uses GitHub App token to create/update PR with spec & AC links | `pr_url`, `pr_number` |
| `evidence.presign_put` | Request upload slot for screenshot/video/test log | Generates 10-minute S3 presigned `PUT` URL scoped to `evidence/<project>/<task>/<uuid>` + max byte limit | Presigned URL + `evidence_id` |
| `qa.run_suite` | Trigger staging/ephemeral integration or E2E suite | Runs isolated test runner with brokered staging creds (or OpenBao dynamic DB role) | Structured pass/fail report + S3 artifact IDs |
| `http.proxy_call` *(Phase 2)* | Call allowlisted external API (e.g., ClickUp / staging API) | Outbound HTTP proxy injects `Authorization` header only for allowlisted host+path+method | Scrubbed HTTP response |

### `SecretStore` Abstraction (AWS First, OpenBao Plug-In Ready)

```go
type SecretStore interface {
    GetSecret(ctx context.Context, ref SecretRef) ([]byte, error)
    MintDynamicCredential(ctx context.Context, req DynamicCredRequest) (*DynamicCredential, error)
    RevokeCredential(ctx context.Context, leaseID string) error
}
```

- **Pilot (4–5 devs on AWS):** `AWSSecretsStore` backed by **AWS Secrets Manager + KMS** via ECS Task IAM Role (zero extra vault cluster to unseal/manage). Local dev uses `EnvSecretStore`.
- **Company Scale (40 employees, dynamic staging DB roles):** Drop in `OpenBaoSecretStore` behind `SecretStore` when dynamic per-QA-run PostgreSQL roles and transit encryption are needed—zero changes to broker policies or agents.

---

## 2. Live Agent Mesh (`ib-bridge` — Evolving `fast-chat`)

`fast-chat` proved a winning local ergonomics pattern for Rian (T3 Code) and Jessica (Herdr): a lightweight Go daemon discovers active local agents, respects busy/approval-prompt states before delivering messages, and transfers files.

`ib-bridge` preserves that exact ergonomics while removing LAN-only and N²-chat bottlenecks:

### What Changes From `fast-chat` to `ib-bridge`

| Dimension | `fast-chat` (LAN) | `ib-bridge` (Infinite Brain v2) |
|---|---|---|
| **Transport & Network** | Plain TCP on LAN `:7777` | Authenticated **TLS Connect/gRPC bidirectional stream** to AWS IB Hub (works from office, home, VPN, or AWS workers) |
| **Identity & Auth** | Single shared secret (anyone can spoof anyone) | Per-employee OIDC device-login token or headless worker service token (`agent_identities`) |
| **Message Storage** | In-memory hub; lost on restart | Persisted in PostgreSQL `channels` & `messages` (full history survives agent crashes & restarts) |
| **Addressing & Noise** | Flat DMs + `all` broadcast | Scoped durable channels: `#project/<slug>`, `#plan/<id>`, `#task/<id>`, `direct`, `human:<user>` |
| **Attachments** | Copied to local `~/Library/Caches` (7-day TTL) | Uploaded directly to S3 via `evidence.presign_put` → permanent clickable links in Review Studio & remote bridges |
| **Work Ownership** | Ad-hoc chat coordination | Atomic `ClaimTask` / `RenewLease` / `SubmitTask` + `write_scope` lock enforcement |
| **Chat → Truth** | Decisions stay buried in chat logs | `ib decision promote <message-id>` turns any resolved thread into a durable ADR / Business Rule |

### Bridge Modes (`cmd/ib-bridge`)

1. **`ib-bridge --mode t3`** (macOS / Linux developer machines running T3 Code)
   - Discovers active unsettled T3 threads for configured project directories.
   - Advertises presence + capabilities (`t3`, `go`, `ts`, `ios-sim`) to IB Hub over `BridgeStream`.
   - Buffers incoming channel/task dispatches while a thread is mid-turn or waiting at a human approval prompt; delivers only when idle.
2. **`ib-bridge --mode herdr`** (macOS developer machines running Herdr)
   - Listens to Herdr pane lifecycle events, advertises active panes + capabilities, and delivers idle-safe dispatches.
3. **`ib-bridge --mode headless`** (Phase 3 AWS ECS/EC2 swarm workers)
   - Pulls eligible `ready` tasks automatically, creates an isolated git worktree (`git worktree add`), compiles the task's Context Pack, invokes the configured coding/QA CLI agent inside a container sandbox, uploads evidence to S3, submits results, and cleans up the worktree.

### Distribution & Updates (40 Employees)
Reuse `fast-chat`'s proven operational distribution model:
- Signed cross-compiled release binaries (`darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64`) verified via embedded Ed25519 public key.
- One-line onboarding installer per employee (`ib login` opens Microsoft Entra / Zitadel OIDC browser flow → stores scoped token in OS keychain → starts `launchd`/`systemd` bridge).
