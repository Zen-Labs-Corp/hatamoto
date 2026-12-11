-- Suggested edits: a plugin run suggests field edits on an entry it does not
-- own. The item is marked with the origin of the suggesting plugin; the
-- partial unique index keeps one open suggestion per plugin and entry.
--
-- Expand only: a nullable column the previous release's binary never reads or
-- writes, and two indexes over it that existing rows never match. Items staged
-- before this release keep working as ordinary items.
--
-- An older binary does not know a suggested item: it would treat an open one
-- as a plugin upsert of the entry. Its ownership check skips an entry the
-- plugin does not own, but should the entry have become the plugin's, the
-- upsert would replace the entry's attributes with only the suggested keys.
-- Release notes: a rollback below this release should first discard the open
-- changesets that hold suggested edits.
--
-- hatamoto:contract unused-since v1.0
-- hatamoto:backfill idempotent

-- +goose Up
ALTER TABLE hatamoto_changeset_items ADD COLUMN IF NOT EXISTS suggested_by text; -- NULL | plugin:<name>

CREATE UNIQUE INDEX IF NOT EXISTS hatamoto_changeset_items_open_suggestion
    ON hatamoto_changeset_items (suggested_by, target_id)
    WHERE suggested_by IS NOT NULL AND result IS NULL;

-- Every suggestion, decided or not, by entry: the lookup of changeset.entity.suggestions.
CREATE INDEX IF NOT EXISTS hatamoto_changeset_items_suggestion_target
    ON hatamoto_changeset_items (suggested_by, target_id)
    WHERE suggested_by IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS hatamoto_changeset_items_suggestion_target;
DROP INDEX IF EXISTS hatamoto_changeset_items_open_suggestion;
ALTER TABLE hatamoto_changeset_items DROP COLUMN IF EXISTS suggested_by;
