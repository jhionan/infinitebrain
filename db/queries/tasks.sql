-- Swarm Scheduler & Anti-Collision Task Leasing queries.

-- name: PickNextClaimableTask :one
-- Atomically locks the highest-priority ready agent task whose capabilities
-- match the caller and whose logical locks do not collide with any active lease.
SELECT t.*
FROM tasks t
JOIN projects p ON p.id = t.project_id
WHERE t.status = 'ready'
  AND t.assignee_kind = 'agent'
  AND t.attempts < t.max_attempts
  AND t.required_capabilities <@ sqlc.arg(agent_capabilities)::text[]
  AND (
      cardinality(sqlc.arg(project_ids)::uuid[]) = 0
      OR t.project_id = ANY(sqlc.arg(project_ids)::uuid[])
  )
  AND NOT EXISTS (
      SELECT 1
      FROM resource_locks rl
      JOIN task_leases tl ON tl.id = rl.lease_id AND tl.status = 'active'
      WHERE rl.project_id = t.project_id
        AND rl.lock_kind = 'logical'
        AND rl.resource_key = ANY(t.exclusive_locks)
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
UPDATE task_leases
SET last_heartbeat = now(),
    expires_at     = $3
WHERE id = $1
  AND fencing_token = $2
  AND status = 'active'
RETURNING *;

-- name: ExpireStaleLeases :many
UPDATE task_leases
SET status   = 'expired',
    ended_at = now()
WHERE status = 'active'
  AND expires_at < now()
RETURNING id, task_id, agent_id, fencing_token;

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
DELETE FROM resource_locks
WHERE lease_id = $1;
