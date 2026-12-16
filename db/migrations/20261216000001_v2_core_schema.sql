-- +goose Up
-- Infinite Brain v2 — Core Software Factory & Multi-Agent Control Plane Schema.
-- Designed for single-company deployment (4–5 dev pilot -> 40+ employees + 100+ agents).

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS vector;

-- ============================================================================
-- 1. IDENTITY, TEAMS, PROJECTS & REPOSITORIES
-- ============================================================================

CREATE TABLE users (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    oidc_issuer  TEXT        NOT NULL,
    oidc_subject TEXT        NOT NULL,
    email        TEXT        NOT NULL UNIQUE,
    display_name TEXT        NOT NULL,
    avatar_url   TEXT        NOT NULL DEFAULT '',
    company_role TEXT        NOT NULL DEFAULT 'member'
                             CHECK (company_role IN ('admin', 'member', 'viewer')),
    active       BOOLEAN     NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (oidc_issuer, oidc_subject)
);

CREATE TABLE teams (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug        TEXT        NOT NULL UNIQUE,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE team_members (
    team_id    UUID        NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role       TEXT        NOT NULL DEFAULT 'member'
                           CHECK (role IN ('lead', 'member')),
    joined_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (team_id, user_id)
);

CREATE INDEX team_members_user_id_idx ON team_members (user_id);

-- Projects support both multi-repo software projects ('software') and
-- 0-repo non-engineering teams ('general') for company-wide ClickUp exit.
CREATE TABLE projects (
    id                        UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                      TEXT        NOT NULL UNIQUE,
    name                      TEXT        NOT NULL,
    description               TEXT        NOT NULL DEFAULT '',
    kind                      TEXT        NOT NULL DEFAULT 'software'
                                          CHECK (kind IN ('software', 'general')),
    team_id                   UUID        REFERENCES teams(id) ON DELETE SET NULL,
    max_pending_human_reviews INT         NOT NULL DEFAULT 10 CHECK (max_pending_human_reviews > 0),
    monthly_budget_usd        NUMERIC(10, 2),
    settings                  JSONB       NOT NULL DEFAULT '{}',
    archived_at               TIMESTAMPTZ,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX projects_team_id_idx ON projects (team_id);

CREATE TABLE project_members (
    project_id UUID        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role       TEXT        NOT NULL
                           CHECK (role IN ('lead', 'pm', 'designer', 'engineer', 'qa', 'viewer')),
    joined_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (project_id, user_id)
);

CREATE INDEX project_members_user_id_idx ON project_members (user_id);

CREATE TABLE repositories (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      UUID        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT        NOT NULL,
    provider        TEXT        NOT NULL DEFAULT 'github'
                                CHECK (provider IN ('github', 'gitlab', 'bitbucket')),
    remote_url      TEXT        NOT NULL,
    default_branch  TEXT        NOT NULL DEFAULT 'main',
    installation_id BIGINT,
    settings        JSONB       NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (project_id, name)
);

CREATE INDEX repositories_project_id_idx ON repositories (project_id);

CREATE TABLE milestones (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title       TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    status      TEXT        NOT NULL DEFAULT 'open'
                            CHECK (status IN ('open', 'closed')),
    target_date DATE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX milestones_project_id_idx ON milestones (project_id);

-- Registered agents: local developer bridges (T3, Herdr), MCP clients, or headless cloud workers.
CREATE TABLE agent_identities (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT        NOT NULL,
    kind          TEXT        NOT NULL
                              CHECK (kind IN ('t3', 'herdr', 'headless', 'mcp', 'cli')),
    owner_user_id UUID        REFERENCES users(id) ON DELETE SET NULL,
    machine_name  TEXT        NOT NULL DEFAULT '',
    model         TEXT        NOT NULL DEFAULT '',
    capabilities  TEXT[]      NOT NULL DEFAULT '{}',
    allowed_caps  TEXT[]      NOT NULL DEFAULT '{}',
    token_hash    TEXT        NOT NULL UNIQUE,
    status        TEXT        NOT NULL DEFAULT 'offline'
                              CHECK (status IN ('online', 'busy', 'waiting_approval', 'offline')),
    last_seen_at  TIMESTAMPTZ,
    revoked_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX agent_identities_owner_idx ON agent_identities (owner_user_id);
CREATE INDEX agent_identities_status_idx ON agent_identities (status) WHERE revoked_at IS NULL;
CREATE INDEX agent_identities_caps_gin_idx ON agent_identities USING gin (capabilities);

-- ============================================================================
-- 2. KNOWLEDGE & TRUTH PLANE
-- ============================================================================

-- Guidelines cover company-wide (project_id IS NULL) and project-specific engineering/design standards.
CREATE TABLE guidelines (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      UUID        REFERENCES projects(id) ON DELETE CASCADE,
    slug            TEXT        NOT NULL,
    title           TEXT        NOT NULL,
    category        TEXT        NOT NULL
                                CHECK (category IN ('architecture', 'coding', 'security', 'design', 'qa', 'process')),
    severity        TEXT        NOT NULL DEFAULT 'must'
                                CHECK (severity IN ('must', 'should', 'may')),
    domains         TEXT[]      NOT NULL DEFAULT '{}',
    active          BOOLEAN     NOT NULL DEFAULT true,
    current_version INT         NOT NULL DEFAULT 1,
    created_by      UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX guidelines_scope_slug_key
    ON guidelines (coalesce(project_id, '00000000-0000-0000-0000-000000000000'::uuid), slug);
CREATE INDEX guidelines_project_active_idx ON guidelines (project_id, active);
CREATE INDEX guidelines_domains_gin_idx ON guidelines USING gin (domains);

CREATE TABLE guideline_versions (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    guideline_id UUID        NOT NULL REFERENCES guidelines(id) ON DELETE CASCADE,
    version      INT         NOT NULL,
    body         TEXT        NOT NULL,
    rationale    TEXT        NOT NULL DEFAULT '',
    content_hash TEXT        NOT NULL,
    created_by   UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (guideline_id, version)
);

-- Business rules define explicit, versioned product/domain invariants per project.
CREATE TABLE business_rules (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      UUID        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    rule_key        TEXT        NOT NULL,
    title           TEXT        NOT NULL,
    severity        TEXT        NOT NULL DEFAULT 'must'
                                CHECK (severity IN ('must', 'should', 'may')),
    domains         TEXT[]      NOT NULL DEFAULT '{}',
    active          BOOLEAN     NOT NULL DEFAULT true,
    current_version INT         NOT NULL DEFAULT 1,
    created_by      UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (project_id, rule_key)
);

CREATE INDEX business_rules_project_active_idx ON business_rules (project_id, active);
CREATE INDEX business_rules_domains_gin_idx ON business_rules USING gin (domains);

CREATE TABLE business_rule_versions (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_rule_id UUID        NOT NULL REFERENCES business_rules(id) ON DELETE CASCADE,
    version          INT         NOT NULL,
    statement        TEXT        NOT NULL,
    rationale        TEXT        NOT NULL DEFAULT '',
    source_ref       TEXT        NOT NULL DEFAULT '',
    content_hash     TEXT        NOT NULL,
    created_by       UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (business_rule_id, version)
);

-- Architecture and product decisions (ADRs), including decisions promoted from agent chat.
CREATE TABLE decisions (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id            UUID        REFERENCES projects(id) ON DELETE CASCADE,
    decision_key          TEXT        NOT NULL,
    title                 TEXT        NOT NULL,
    context               TEXT        NOT NULL,
    decision              TEXT        NOT NULL,
    consequences          TEXT        NOT NULL DEFAULT '',
    status                TEXT        NOT NULL DEFAULT 'accepted'
                                      CHECK (status IN ('proposed', 'accepted', 'superseded', 'rejected')),
    superseded_by_id      UUID        REFERENCES decisions(id) ON DELETE SET NULL,
    domains               TEXT[]      NOT NULL DEFAULT '{}',
    decided_by_user_id    UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX decisions_scope_key
    ON decisions (coalesce(project_id, '00000000-0000-0000-0000-000000000000'::uuid), decision_key);
CREATE INDEX decisions_project_status_idx ON decisions (project_id, status);

-- Unified hybrid search projection (BM25/tsvector + pgvector HNSW) across all knowledge & archive docs.
CREATE TABLE search_documents (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID        REFERENCES projects(id) ON DELETE CASCADE,
    entity_type   TEXT        NOT NULL
                              CHECK (entity_type IN (
                                  'guideline', 'business_rule', 'decision', 'spec',
                                  'initiative', 'task', 'retrospective', 'clickup_archive'
                              )),
    entity_id     UUID        NOT NULL,
    title         TEXT        NOT NULL,
    chunk_index   INT         NOT NULL DEFAULT 0,
    chunk_text    TEXT        NOT NULL,
    domains       TEXT[]      NOT NULL DEFAULT '{}',
    embedding     VECTOR(1536),
    search_vector TSVECTOR    GENERATED ALWAYS AS (
                      to_tsvector('english', coalesce(title, '') || ' ' || coalesce(chunk_text, ''))
                  ) STORED,
    metadata      JSONB       NOT NULL DEFAULT '{}',
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (entity_type, entity_id, chunk_index)
);

CREATE INDEX search_documents_project_type_idx ON search_documents (project_id, entity_type);
CREATE INDEX search_documents_vector_gin_idx ON search_documents USING gin (search_vector);
CREATE INDEX search_documents_domains_gin_idx ON search_documents USING gin (domains);
CREATE INDEX search_documents_embedding_hnsw_idx ON search_documents
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- ============================================================================
-- 3. SOFTWARE FACTORY WORKFLOW PLANE
-- ============================================================================

CREATE TABLE initiatives (
    id                       UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id               UUID           NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    milestone_id             UUID           REFERENCES milestones(id) ON DELETE SET NULL,
    initiative_key           TEXT           NOT NULL,
    title                    TEXT           NOT NULL,
    raw_input                TEXT           NOT NULL,
    track                    TEXT           NOT NULL DEFAULT 'factory'
                                            CHECK (track IN ('factory', 'fast')),
    kind                     TEXT           NOT NULL DEFAULT 'feature'
                                            CHECK (kind IN ('feature', 'bug', 'chore', 'spike', 'ops')),
    priority                 SMALLINT       NOT NULL DEFAULT 2 CHECK (priority BETWEEN 0 AND 4),
    status                   TEXT           NOT NULL DEFAULT 'intake'
                                            CHECK (status IN (
                                                'intake',
                                                'spec_drafting',
                                                'awaiting_spec_review',
                                                'planning',
                                                'awaiting_plan_review',
                                                'executing',
                                                'verifying',
                                                'awaiting_evidence_review',
                                                'integrating',
                                                'done',
                                                'paused',
                                                'cancelled'
                                            )),
    owner_user_id            UUID           REFERENCES users(id) ON DELETE SET NULL,
    budget_usd               NUMERIC(10, 2),
    spent_usd                NUMERIC(10, 4) NOT NULL DEFAULT 0,
    active_spec_revision_id  UUID,
    active_plan_revision_id  UUID,
    -- Disposable ClickUp transition fields (nullable; retired post-Month 6).
    external_source          TEXT,
    external_id              TEXT,
    external_url             TEXT,
    created_by               UUID           REFERENCES users(id) ON DELETE SET NULL,
    created_at               TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ    NOT NULL DEFAULT now(),

    UNIQUE (project_id, initiative_key)
);

CREATE INDEX initiatives_project_status_idx ON initiatives (project_id, status);
CREATE INDEX initiatives_milestone_idx ON initiatives (milestone_id);
CREATE UNIQUE INDEX initiatives_external_ref_key
    ON initiatives (external_source, external_id)
    WHERE external_source IS NOT NULL AND external_id IS NOT NULL;

CREATE TABLE spec_revisions (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    initiative_id    UUID        NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    version          INT         NOT NULL,
    summary          TEXT        NOT NULL,
    body_markdown    TEXT        NOT NULL,
    open_questions   JSONB       NOT NULL DEFAULT '[]',
    rule_versions    JSONB       NOT NULL DEFAULT '[]',
    content_hash     TEXT        NOT NULL,
    status           TEXT        NOT NULL DEFAULT 'draft'
                                 CHECK (status IN ('draft', 'submitted', 'approved', 'rejected', 'superseded')),
    authored_by_user UUID        REFERENCES users(id) ON DELETE SET NULL,
    authored_by_agent UUID       REFERENCES agent_identities(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (initiative_id, version)
);

CREATE INDEX spec_revisions_initiative_idx ON spec_revisions (initiative_id, version DESC);

CREATE TABLE acceptance_criteria (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    spec_revision_id  UUID        NOT NULL REFERENCES spec_revisions(id) ON DELETE CASCADE,
    criterion_key     TEXT        NOT NULL,
    given_clause      TEXT        NOT NULL,
    when_clause       TEXT        NOT NULL,
    then_clause       TEXT        NOT NULL,
    verification_kind TEXT        NOT NULL DEFAULT 'automated'
                                  CHECK (verification_kind IN ('automated', 'visual', 'manual')),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (spec_revision_id, criterion_key)
);

CREATE TABLE design_artifacts (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    initiative_id     UUID        NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    spec_revision_id  UUID        REFERENCES spec_revisions(id) ON DELETE SET NULL,
    kind              TEXT        NOT NULL
                                  CHECK (kind IN ('figma', 'ui_spec', 'api_contract', 'schema_diff', 'diagram')),
    title             TEXT        NOT NULL,
    external_url      TEXT        NOT NULL DEFAULT '',
    s3_key            TEXT        NOT NULL DEFAULT '',
    content_markdown  TEXT        NOT NULL DEFAULT '',
    content_hash      TEXT        NOT NULL DEFAULT '',
    created_by_user   UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_by_agent  UUID        REFERENCES agent_identities(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX design_artifacts_initiative_idx ON design_artifacts (initiative_id);

CREATE TABLE plan_revisions (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    initiative_id     UUID        NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    spec_revision_id  UUID        NOT NULL REFERENCES spec_revisions(id) ON DELETE RESTRICT,
    version           INT         NOT NULL,
    summary           TEXT        NOT NULL,
    test_strategy     TEXT        NOT NULL DEFAULT '',
    content_hash      TEXT        NOT NULL,
    status            TEXT        NOT NULL DEFAULT 'draft'
                                  CHECK (status IN ('draft', 'submitted', 'approved', 'rejected', 'superseded')),
    authored_by_user  UUID        REFERENCES users(id) ON DELETE SET NULL,
    authored_by_agent UUID        REFERENCES agent_identities(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (initiative_id, version)
);

CREATE INDEX plan_revisions_initiative_idx ON plan_revisions (initiative_id, version DESC);

ALTER TABLE initiatives
    ADD CONSTRAINT initiatives_active_spec_fk
        FOREIGN KEY (active_spec_revision_id) REFERENCES spec_revisions(id) ON DELETE SET NULL,
    ADD CONSTRAINT initiatives_active_plan_fk
        FOREIGN KEY (active_plan_revision_id) REFERENCES plan_revisions(id) ON DELETE SET NULL;

-- Atomic executable units in the DAG (supports both human tasks and swarm agent tasks).
CREATE TABLE tasks (
    id                    UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id            UUID           NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    initiative_id         UUID           NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    plan_revision_id      UUID           REFERENCES plan_revisions(id) ON DELETE SET NULL,
    repository_id         UUID           REFERENCES repositories(id) ON DELETE SET NULL,
    task_key              TEXT           NOT NULL,
    title                 TEXT           NOT NULL,
    instructions          TEXT           NOT NULL DEFAULT '',
    role_kind             TEXT           NOT NULL DEFAULT 'implement'
                                         CHECK (role_kind IN ('contract', 'implement', 'review', 'qa', 'fix', 'human_action')),
    assignee_kind         TEXT           NOT NULL DEFAULT 'agent'
                                         CHECK (assignee_kind IN ('agent', 'human')),
    assigned_user_id      UUID           REFERENCES users(id) ON DELETE SET NULL,
    wave                  INT            NOT NULL DEFAULT 1 CHECK (wave >= 0),
    priority              SMALLINT       NOT NULL DEFAULT 2 CHECK (priority BETWEEN 0 AND 4),
    status                TEXT           NOT NULL DEFAULT 'pending'
                                         CHECK (status IN (
                                             'pending',
                                             'ready',
                                             'claimed',
                                             'submitted',
                                             'verifying',
                                             'verified',
                                             'merged',
                                             'failed',
                                             'blocked',
                                             'cancelled'
                                         )),
    write_scope           TEXT[]         NOT NULL DEFAULT '{}',
    exclusive_locks       TEXT[]         NOT NULL DEFAULT '{}',
    required_capabilities TEXT[]         NOT NULL DEFAULT '{}',
    acceptance_ids        UUID[]         NOT NULL DEFAULT '{}',
    context_hash          TEXT           NOT NULL DEFAULT '',
    context_stale         BOOLEAN        NOT NULL DEFAULT false,
    fencing_token         BIGINT         NOT NULL DEFAULT 0,
    attempts              INT            NOT NULL DEFAULT 0,
    max_attempts          INT            NOT NULL DEFAULT 3 CHECK (max_attempts > 0),
    budget_usd            NUMERIC(10, 2),
    spent_usd             NUMERIC(10, 4) NOT NULL DEFAULT 0,
    due_at                TIMESTAMPTZ,
    created_at            TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ    NOT NULL DEFAULT now(),

    UNIQUE (initiative_id, task_key)
);

CREATE INDEX tasks_ready_scheduler_idx
    ON tasks (project_id, status, wave, priority DESC, created_at ASC)
    WHERE status = 'ready';
CREATE INDEX tasks_initiative_status_idx ON tasks (initiative_id, status);
CREATE INDEX tasks_assigned_user_idx ON tasks (assigned_user_id) WHERE assigned_user_id IS NOT NULL;
CREATE INDEX tasks_caps_gin_idx ON tasks USING gin (required_capabilities);

-- Distinguishes hard scheduling blockers ('blocks') from informational links ('relates').
CREATE TABLE task_dependencies (
    task_id            UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    depends_on_task_id UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    kind               TEXT        NOT NULL DEFAULT 'blocks'
                                   CHECK (kind IN ('blocks', 'relates')),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (task_id, depends_on_task_id),
    CHECK (task_id != depends_on_task_id)
);

CREATE INDEX task_dependencies_depends_on_idx ON task_dependencies (depends_on_task_id);

-- ============================================================================
-- 4. SWARM LEASING, ANTI-COLLISION LOCKS, SUBMISSIONS, EVIDENCE & REVIEWS
-- ============================================================================

CREATE TABLE task_leases (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id         UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_id        UUID        NOT NULL REFERENCES agent_identities(id) ON DELETE RESTRICT,
    fencing_token   BIGINT      NOT NULL,
    attempt_number  INT         NOT NULL,
    branch_name     TEXT        NOT NULL DEFAULT '',
    worktree_ref    TEXT        NOT NULL DEFAULT '',
    status          TEXT        NOT NULL DEFAULT 'active'
                                CHECK (status IN ('active', 'completed', 'expired', 'released', 'failed')),
    leased_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_heartbeat  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL,
    ended_at        TIMESTAMPTZ,

    UNIQUE (task_id, fencing_token)
);

CREATE UNIQUE INDEX task_leases_one_active_per_task_key
    ON task_leases (task_id)
    WHERE status = 'active';
CREATE INDEX task_leases_active_expiry_idx
    ON task_leases (expires_at)
    WHERE status = 'active';
CREATE INDEX task_leases_agent_active_idx
    ON task_leases (agent_id)
    WHERE status = 'active';

-- Active file-scope and logical-resource reservations tied to an active lease.
CREATE TABLE resource_locks (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    repository_id UUID        REFERENCES repositories(id) ON DELETE CASCADE,
    lease_id      UUID        NOT NULL REFERENCES task_leases(id) ON DELETE CASCADE,
    lock_kind     TEXT        NOT NULL CHECK (lock_kind IN ('write_scope', 'logical')),
    resource_key  TEXT        NOT NULL,
    acquired_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX resource_locks_project_repo_idx ON resource_locks (project_id, repository_id, lock_kind);
CREATE INDEX resource_locks_lease_idx ON resource_locks (lease_id);

CREATE TABLE submissions (
    id                 UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id            UUID           NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    lease_id           UUID           REFERENCES task_leases(id) ON DELETE SET NULL,
    submitted_by_agent UUID           REFERENCES agent_identities(id) ON DELETE SET NULL,
    submitted_by_user  UUID           REFERENCES users(id) ON DELETE SET NULL,
    fencing_token      BIGINT         NOT NULL DEFAULT 0,
    branch_name        TEXT           NOT NULL DEFAULT '',
    commit_sha         TEXT           NOT NULL DEFAULT '',
    pr_url             TEXT           NOT NULL DEFAULT '',
    pr_number          INT,
    summary            TEXT           NOT NULL DEFAULT '',
    changed_files      TEXT[]         NOT NULL DEFAULT '{}',
    token_input        BIGINT         NOT NULL DEFAULT 0,
    token_output       BIGINT         NOT NULL DEFAULT 0,
    cost_usd           NUMERIC(10, 4) NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ    NOT NULL DEFAULT now()
);

CREATE INDEX submissions_task_idx ON submissions (task_id, created_at DESC);

CREATE TABLE evidences (
    id                     UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id             UUID        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    initiative_id          UUID        NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    task_id                UUID        REFERENCES tasks(id) ON DELETE SET NULL,
    submission_id          UUID        REFERENCES submissions(id) ON DELETE SET NULL,
    acceptance_criterion_id UUID       REFERENCES acceptance_criteria(id) ON DELETE SET NULL,
    kind                   TEXT        NOT NULL
                                       CHECK (kind IN (
                                           'screenshot', 'video', 'test_report',
                                           'log', 'api_trace', 'diff_summary', 'design_compare'
                                       )),
    verdict                TEXT        NOT NULL DEFAULT 'info'
                                       CHECK (verdict IN ('pass', 'fail', 'info')),
    title                  TEXT        NOT NULL,
    s3_bucket              TEXT        NOT NULL DEFAULT '',
    s3_key                 TEXT        NOT NULL DEFAULT '',
    mime_type              TEXT        NOT NULL DEFAULT 'application/octet-stream',
    size_bytes             BIGINT      NOT NULL DEFAULT 0,
    sha256                 TEXT        NOT NULL DEFAULT '',
    metadata               JSONB       NOT NULL DEFAULT '{}',
    created_by_agent       UUID        REFERENCES agent_identities(id) ON DELETE SET NULL,
    created_by_user        UUID        REFERENCES users(id) ON DELETE SET NULL,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX evidences_initiative_idx ON evidences (initiative_id, created_at DESC);
CREATE INDEX evidences_submission_idx ON evidences (submission_id);

CREATE TABLE reviews (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    initiative_id     UUID        NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    gate              TEXT        NOT NULL
                                  CHECK (gate IN ('spec', 'design', 'plan', 'evidence', 'code_review')),
    spec_revision_id  UUID        REFERENCES spec_revisions(id) ON DELETE SET NULL,
    plan_revision_id  UUID        REFERENCES plan_revisions(id) ON DELETE SET NULL,
    submission_id     UUID        REFERENCES submissions(id) ON DELETE SET NULL,
    reviewer_user_id  UUID        REFERENCES users(id) ON DELETE SET NULL,
    reviewer_agent_id UUID        REFERENCES agent_identities(id) ON DELETE SET NULL,
    decision          TEXT        NOT NULL DEFAULT 'pending'
                                  CHECK (decision IN ('pending', 'approved', 'changes_requested')),
    rejection_target  TEXT        CHECK (rejection_target IN ('spec', 'design', 'plan', 'implementation')),
    summary           TEXT        NOT NULL DEFAULT '',
    decided_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),

    CHECK (
        decision != 'changes_requested' OR rejection_target IS NOT NULL
    )
);

CREATE INDEX reviews_initiative_gate_idx ON reviews (initiative_id, gate, created_at DESC);
CREATE INDEX reviews_pending_user_idx ON reviews (reviewer_user_id) WHERE decision = 'pending';

CREATE TABLE review_comments (
    id                      UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    review_id               UUID        NOT NULL REFERENCES reviews(id) ON DELETE CASCADE,
    author_user_id          UUID        REFERENCES users(id) ON DELETE SET NULL,
    author_agent_id         UUID        REFERENCES agent_identities(id) ON DELETE SET NULL,
    acceptance_criterion_id UUID        REFERENCES acceptance_criteria(id) ON DELETE SET NULL,
    evidence_id             UUID        REFERENCES evidences(id) ON DELETE SET NULL,
    file_path               TEXT        NOT NULL DEFAULT '',
    body                    TEXT        NOT NULL,
    resolved_at             TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX review_comments_review_idx ON review_comments (review_id, created_at ASC);

-- ============================================================================
-- 5. LIVE AGENT MESH CHANNELS & IMMUTABLE AUDIT LOGS
-- ============================================================================

CREATE TABLE channels (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID        REFERENCES projects(id) ON DELETE CASCADE,
    initiative_id UUID        REFERENCES initiatives(id) ON DELETE CASCADE,
    task_id       UUID        REFERENCES tasks(id) ON DELETE CASCADE,
    kind          TEXT        NOT NULL
                              CHECK (kind IN ('project', 'initiative', 'plan', 'task', 'direct', 'human_inbox')),
    slug          TEXT        NOT NULL UNIQUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX channels_project_idx ON channels (project_id);
CREATE INDEX channels_task_idx ON channels (task_id);

CREATE TABLE messages (
    id                   UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id           UUID        NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    sender_user_id       UUID        REFERENCES users(id) ON DELETE SET NULL,
    sender_agent_id      UUID        REFERENCES agent_identities(id) ON DELETE SET NULL,
    body                 TEXT        NOT NULL,
    attachment_s3_keys   TEXT[]      NOT NULL DEFAULT '{}',
    promoted_decision_id UUID        REFERENCES decisions(id) ON DELETE SET NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),

    CHECK (sender_user_id IS NOT NULL OR sender_agent_id IS NOT NULL)
);

CREATE INDEX messages_channel_created_idx ON messages (channel_id, created_at ASC);

-- Append-only operational activity & workflow timeline (never cascade-deleted by user removal).
CREATE TABLE activity_events (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID        REFERENCES projects(id) ON DELETE RESTRICT,
    initiative_id UUID        REFERENCES initiatives(id) ON DELETE RESTRICT,
    task_id       UUID        REFERENCES tasks(id) ON DELETE RESTRICT,
    actor_user_id UUID        REFERENCES users(id) ON DELETE RESTRICT,
    actor_agent_id UUID       REFERENCES agent_identities(id) ON DELETE RESTRICT,
    event_type    TEXT        NOT NULL,
    payload       JSONB       NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX activity_events_project_created_idx ON activity_events (project_id, created_at DESC);
CREATE INDEX activity_events_initiative_created_idx ON activity_events (initiative_id, created_at DESC);

-- Append-only Capability Broker audit trail (ON DELETE RESTRICT guarantees audit preservation).
CREATE TABLE broker_audit_log (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID        REFERENCES projects(id) ON DELETE RESTRICT,
    task_id       UUID        REFERENCES tasks(id) ON DELETE RESTRICT,
    agent_id      UUID        REFERENCES agent_identities(id) ON DELETE RESTRICT,
    user_id       UUID        REFERENCES users(id) ON DELETE RESTRICT,
    capability    TEXT        NOT NULL,
    resource      TEXT        NOT NULL,
    outcome       TEXT        NOT NULL CHECK (outcome IN ('allowed', 'denied', 'failed')),
    fencing_token BIGINT      NOT NULL DEFAULT 0,
    metadata      JSONB       NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX broker_audit_log_project_created_idx ON broker_audit_log (project_id, created_at DESC);
CREATE INDEX broker_audit_log_agent_created_idx ON broker_audit_log (agent_id, created_at DESC);

-- +goose Down

DROP TABLE IF EXISTS broker_audit_log;
DROP TABLE IF EXISTS activity_events;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS channels;
DROP TABLE IF EXISTS review_comments;
DROP TABLE IF EXISTS reviews;
DROP TABLE IF EXISTS evidences;
DROP TABLE IF EXISTS submissions;
DROP TABLE IF EXISTS resource_locks;
DROP TABLE IF EXISTS task_leases;
DROP TABLE IF EXISTS task_dependencies;
DROP TABLE IF EXISTS tasks;
ALTER TABLE IF EXISTS initiatives
    DROP CONSTRAINT IF EXISTS initiatives_active_spec_fk,
    DROP CONSTRAINT IF EXISTS initiatives_active_plan_fk;
DROP TABLE IF EXISTS plan_revisions;
DROP TABLE IF EXISTS design_artifacts;
DROP TABLE IF EXISTS acceptance_criteria;
DROP TABLE IF EXISTS spec_revisions;
DROP TABLE IF EXISTS initiatives;
DROP TABLE IF EXISTS search_documents;
DROP TABLE IF EXISTS decisions;
DROP TABLE IF EXISTS business_rule_versions;
DROP TABLE IF EXISTS business_rules;
DROP TABLE IF EXISTS guideline_versions;
DROP TABLE IF EXISTS guidelines;
DROP TABLE IF EXISTS agent_identities;
DROP TABLE IF EXISTS milestones;
DROP TABLE IF EXISTS repositories;
DROP TABLE IF EXISTS project_members;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS team_members;
DROP TABLE IF EXISTS teams;
DROP TABLE IF EXISTS users;
