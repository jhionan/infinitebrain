-- Project & Repository queries.

-- name: CreateProject :one
INSERT INTO projects (slug, name, description, kind, team_id, max_pending_human_reviews)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetProjectBySlug :one
SELECT * FROM projects
WHERE slug = $1 AND archived_at IS NULL;

-- name: ListProjects :many
SELECT * FROM projects
WHERE archived_at IS NULL
ORDER BY created_at DESC;

-- name: AddRepository :one
INSERT INTO repositories (project_id, name, provider, remote_url, default_branch, installation_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListRepositoriesByProject :many
SELECT * FROM repositories
WHERE project_id = $1
ORDER BY name ASC;
