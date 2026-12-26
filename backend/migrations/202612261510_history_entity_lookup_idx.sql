-- History lookups: the past view reads an entity by slug or id through the as-of
-- relation, which used to scan every published-entity row of the history. The
-- relation now repeats slug and id as expressions on the history row, so these
-- indexes serve those lookups. Partial on entity_published: other kinds pay
-- nothing. Expand-only: the previous binary never reads them.

-- +goose Up
CREATE INDEX IF NOT EXISTS hatamoto_history_entity_slug_idx ON hatamoto_history ((snapshot ->> 'slug'), valid_from DESC)
    WHERE kind = 'entity_published';
CREATE INDEX IF NOT EXISTS hatamoto_history_entity_id_idx ON hatamoto_history ((CASE WHEN kind = 'entity_published' THEN object_id::uuid END), valid_from DESC)
    WHERE kind = 'entity_published';

-- +goose Down
DROP INDEX IF EXISTS hatamoto_history_entity_id_idx;
DROP INDEX IF EXISTS hatamoto_history_entity_slug_idx;
