-- +goose Up
-- Records the stage a paused initiative stopped in, so resuming cannot skip a pending gate.
ALTER TABLE initiatives
    ADD COLUMN paused_from_status TEXT
        CHECK (paused_from_status IN (
            'intake',
            'spec_drafting',
            'awaiting_spec_review',
            'planning',
            'awaiting_plan_review',
            'executing',
            'verifying',
            'awaiting_evidence_review',
            'integrating'
        )),
    ADD CONSTRAINT initiatives_paused_iff_origin_check
        CHECK ((status = 'paused') = (paused_from_status IS NOT NULL));

-- One holder per logical lock, even when two claims run at the same time. Lock rows must be
-- deleted when their lease ends, or the resource stays taken.
CREATE UNIQUE INDEX resource_locks_logical_holder_key
    ON resource_locks (project_id, resource_key)
    WHERE lock_kind = 'logical';

-- Reports whether two write_scope patterns could match the same file, by comparing the literal
-- text before their first wildcard. It may report an overlap that is not there (the task then
-- waits), but never misses one.
-- +goose StatementBegin
CREATE FUNCTION write_scopes_overlap(scope_a TEXT, scope_b TEXT) RETURNS BOOLEAN
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $$
    SELECT starts_with(a.literal, b.literal) OR starts_with(b.literal, a.literal)
    FROM (SELECT regexp_replace(regexp_replace(btrim(scope_a), '^\./', ''), '[*?[\\].*$', '') AS literal) a,
         (SELECT regexp_replace(regexp_replace(btrim(scope_b), '^\./', ''), '[*?[\\].*$', '') AS literal) b
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS write_scopes_overlap(TEXT, TEXT);
DROP INDEX IF EXISTS resource_locks_logical_holder_key;
ALTER TABLE initiatives
    DROP CONSTRAINT IF EXISTS initiatives_paused_iff_origin_check,
    DROP COLUMN IF EXISTS paused_from_status;
