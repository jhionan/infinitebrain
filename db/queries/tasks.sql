-- Swarm Scheduler & Anti-Collision Task Leasing queries.
-- pgx sends a nil Go slice as NULL, so array arguments are coalesced to '{}'.

-- name: LockTaskClaims :exec
-- Serializes claims until the transaction ends. Must be the first statement of every claim
-- transaction: a claim can only see the resource_locks of claims that already committed.
SELECT pg_advisory_xact_lock(hashtextextended('ib.claim_task', 0));

-- name: PickNextClaimableTask :one
-- Atomically locks the highest-priority ready agent task whose capabilities
-- match the caller, whose initiative is in an execution stage, and whose exclusive
-- locks and write_scope do not collide with any active lease.
SELECT t.*
FROM tasks t
JOIN projects p ON p.id = t.project_id AND p.archived_at IS NULL
JOIN initiatives i ON i.id = t.initiative_id AND i.status IN ('executing', 'verifying')
WHERE t.status = 'ready'
  AND t.assignee_kind = 'agent'
  AND t.attempts < t.max_attempts
  AND t.required_capabilities <@ coalesce(sqlc.arg(agent_capabilities)::text[], '{}')
  AND (
      cardinality(coalesce(sqlc.arg(project_ids)::uuid[], '{}')) = 0
      OR t.project_id = ANY(sqlc.arg(project_ids)::uuid[])
  )
  AND NOT EXISTS (
      SELECT 1
      FROM resource_locks rl
      JOIN task_leases tl ON tl.id = rl.lease_id AND tl.status = 'active'
      WHERE rl.project_id = t.project_id
        AND (
            (rl.lock_kind = 'logical' AND rl.resource_key = ANY(t.exclusive_locks))
            OR (
                rl.lock_kind = 'write_scope'
                AND (
                    rl.repository_id = t.repository_id
                    OR rl.repository_id IS NULL
                    OR t.repository_id IS NULL
                )
                AND EXISTS (
                    SELECT 1
                    FROM unnest(t.write_scope) AS wanted(scope)
                    WHERE write_scopes_overlap(rl.resource_key, wanted.scope)
                )
            )
        )
  )
ORDER BY t.wave ASC, t.priority DESC, t.created_at ASC
FOR UPDATE OF t SKIP LOCKED
LIMIT 1;

-- name: MarkTaskClaimed :one
UPDATE tasks
SET status        = 'claimed',
    fencing_token = fencing_token + 1,
    attempts      = attempts + 1,
    updated_at    = now()
WHERE id = $1
  AND status = 'ready'
RETURNING *;

-- name: CreateTaskLease :one
INSERT INTO task_leases (
    task_id, agent_id, fencing_token, attempt_number, branch_name, expires_at
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: RenewTaskLease :one
-- Check the database clock after taking the row lock. A heartbeat may have waited
-- beyond its deadline, even when the transaction started while the lease was live.
WITH held AS (
    SELECT l.id, l.expires_at
    FROM task_leases l
    WHERE l.id = sqlc.arg(id)
      AND l.agent_id = sqlc.arg(agent_id)
      AND l.fencing_token = sqlc.arg(fencing_token)
      AND l.status = 'active'
    FOR UPDATE
)
UPDATE task_leases
SET last_heartbeat = clock_timestamp(),
    expires_at     = sqlc.arg(expires_at)
WHERE task_leases.id = (
    SELECT held.id FROM held
    WHERE held.expires_at > clock_timestamp() AND held.expires_at < sqlc.arg(expires_at)
)
RETURNING *;

-- name: ExpireStaleLeases :many
-- Expires overdue leases and releases their resource locks in the same statement.
WITH expired AS (
    UPDATE task_leases
    SET status   = 'expired',
        ended_at = statement_timestamp()
    WHERE status = 'active'
      AND expires_at <= statement_timestamp()
    RETURNING id, task_id, agent_id, fencing_token
), released AS (
    DELETE FROM resource_locks rl
    USING expired
    WHERE rl.lease_id = expired.id
)
SELECT id, task_id, agent_id, fencing_token
FROM expired;

-- name: ListActiveWriteScopeLocks :many
SELECT rl.resource_key, rl.repository_id, rl.lease_id
FROM resource_locks rl
JOIN task_leases tl ON tl.id = rl.lease_id
WHERE rl.project_id = $1
  AND rl.lock_kind = 'write_scope'
  AND tl.status = 'active';

-- name: InsertResourceLock :one
INSERT INTO resource_locks (project_id, repository_id, lease_id, lock_kind, resource_key)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ReleaseResourceLocksByLease :exec
-- Must run in the transaction that ends a lease; a leftover logical lock blocks later claims.
DELETE FROM resource_locks
WHERE lease_id = $1;
