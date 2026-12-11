-- Suggested edits: a plugin run suggests field edits on an entry it does not
-- own. The item is marked with the origin of the suggesting plugin; the
-- partial unique index keeps one open suggestion per plugin and entry.
--
-- Expand only: a nullable column the previous release's binary never reads or
-- writes (every existing item keeps working as an ordinary item), and an index
-- over it that existing rows never match.
--
-- hatamoto:contract unused-since v1.0
-- hatamoto:backfill idempotent

-- +goose Up
ALTER TABLE hatamoto_changeset_items ADD COLUMN IF NOT EXISTS suggested_by text; -- NULL | plugin:<name>

CREATE UNIQUE INDEX IF NOT EXISTS hatamoto_changeset_items_open_suggestion
    ON hatamoto_changeset_items (suggested_by, target_id)
    WHERE suggested_by IS NOT NULL AND result IS NULL;

-- +goose Down
DROP INDEX IF EXISTS hatamoto_changeset_items_open_suggestion;
ALTER TABLE hatamoto_changeset_items DROP COLUMN IF EXISTS suggested_by;
