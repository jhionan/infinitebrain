-- +goose Up
-- Match the repository-relative paths accepted by internal/broker. An empty
-- literal prefix is a wildcard, while NULL means the scope matches no files.
-- +goose StatementBegin
CREATE FUNCTION write_scope_prefix(scope TEXT) RETURNS TEXT
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
AS $$
    WITH trimmed AS (
        SELECT btrim(scope, E' \t\n\r\f\013') AS pattern
    ), components AS (
        SELECT array_remove(array_remove(string_to_array(pattern, '/'), ''), '.') AS parts
        FROM trimmed
        WHERE NOT starts_with(pattern, '/') AND strpos(pattern, E'\\') = 0
    )
    SELECT regexp_replace(array_to_string(parts, '/'), '[?*\[].*$', '')
    FROM components
    WHERE cardinality(parts) > 0 AND NOT ('..' = ANY(parts))
$$;
-- +goose StatementEnd

-- Prefixes intentionally overestimate overlap. Only the broker matches a
-- particular file against every glob segment.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION write_scopes_overlap(scope_a TEXT, scope_b TEXT) RETURNS BOOLEAN
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $$
    SELECT coalesce(starts_with(a, b) OR starts_with(b, a), false)
    FROM (SELECT write_scope_prefix(scope_a) AS a, write_scope_prefix(scope_b) AS b) AS prefixes
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION write_scopes_overlap(scope_a TEXT, scope_b TEXT) RETURNS BOOLEAN
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $$
    SELECT starts_with(a.literal, b.literal) OR starts_with(b.literal, a.literal)
    FROM (SELECT regexp_replace(regexp_replace(btrim(scope_a), '^\./', ''), '[*?[\\].*$', '') AS literal) a,
         (SELECT regexp_replace(regexp_replace(btrim(scope_b), '^\./', ''), '[*?[\\].*$', '') AS literal) b
$$;
-- +goose StatementEnd

DROP FUNCTION write_scope_prefix(TEXT);
