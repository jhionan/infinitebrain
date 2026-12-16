-- Knowledge & Truth Plane queries (Guidelines, Business Rules, Decisions).
-- pgx sends a nil Go slice as NULL, so array arguments are coalesced to '{}'.

-- name: CreateBusinessRule :one
INSERT INTO business_rules (project_id, rule_key, title, severity, domains, created_by)
VALUES (
    sqlc.arg(project_id),
    sqlc.arg(rule_key),
    sqlc.arg(title),
    sqlc.arg(severity),
    coalesce(sqlc.arg(domains)::text[], '{}'),
    sqlc.narg(created_by)
)
RETURNING *;

-- name: InsertBusinessRuleVersion :one
INSERT INTO business_rule_versions (
    business_rule_id, version, statement, rationale, source_ref, content_hash, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListActiveRulesForContext :many
SELECT
    br.id,
    br.project_id,
    br.rule_key,
    br.title,
    br.severity,
    br.domains,
    br.current_version,
    brv.statement,
    brv.rationale,
    brv.source_ref,
    brv.content_hash
FROM business_rules br
JOIN business_rule_versions brv
    ON brv.business_rule_id = br.id
   AND brv.version = br.current_version
WHERE br.project_id = $1
  AND br.active = true
  AND (
      br.severity = 'must'
      OR cardinality(coalesce(sqlc.arg(domains)::text[], '{}')) = 0
      OR br.domains && sqlc.arg(domains)::text[]
  )
ORDER BY br.severity ASC, br.rule_key ASC;

-- name: ListActiveGuidelinesForContext :many
SELECT
    g.id,
    g.project_id,
    g.slug,
    g.title,
    g.category,
    g.severity,
    g.domains,
    g.current_version,
    gv.body,
    gv.rationale,
    gv.content_hash
FROM guidelines g
JOIN guideline_versions gv
    ON gv.guideline_id = g.id
   AND gv.version = g.current_version
WHERE g.active = true
  AND (g.project_id IS NULL OR g.project_id = $1)
  AND (
      g.severity = 'must'
      OR cardinality(coalesce(sqlc.arg(domains)::text[], '{}')) = 0
      OR g.domains && sqlc.arg(domains)::text[]
  )
ORDER BY g.project_id NULLS FIRST, g.severity ASC, g.slug ASC;
