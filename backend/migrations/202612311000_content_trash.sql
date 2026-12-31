-- Trash for entries and media. Entries get a 'trashed' status (public reads already filter
-- status = 'published') and the values a move to Trash frees (trash_state). Media rows move to
-- hatamoto_media_trash, so every reader sees them as gone and the files stay until purge.
-- Widening the status check is a contract change for the schema linter: the previous binary
-- never writes 'trashed'. Down purges the entries in Trash (what the previous binary would have
-- done with a delete), then drops the media trash table, the setting and the new columns.
-- Rollback floor: unchanged, because the previous binary runs on the new schema. It does not
-- tolerate trashed rows: it has no status <> 'trashed' guards, so it lists them in the admin under
-- mangled slugs and an editor could publish one. Empty Trash before a rollback or a rolling deploy
-- (see docs/UPGRADES.md, "Content trash and rollback").

-- hatamoto:contract unused-since v1.5

-- +goose Up
ALTER TABLE public.hatamoto_entities
  ADD COLUMN IF NOT EXISTS trashed_at timestamptz NULL,
  ADD COLUMN IF NOT EXISTS trashed_by uuid NULL,
  ADD COLUMN IF NOT EXISTS trash_state jsonb NULL;
ALTER TABLE public.hatamoto_entities DROP CONSTRAINT IF EXISTS hatamoto_entities_status_check;
ALTER TABLE public.hatamoto_entities ADD CONSTRAINT hatamoto_entities_status_check
  CHECK (status IN ('draft','scheduled','published','archived','redirected','trashed')) NOT VALID;
ALTER TABLE public.hatamoto_entities VALIDATE CONSTRAINT hatamoto_entities_status_check;
CREATE INDEX IF NOT EXISTS idx_entities_trashed_at ON public.hatamoto_entities (trashed_at) WHERE status = 'trashed';
CREATE INDEX IF NOT EXISTS idx_entities_trashed_slug ON public.hatamoto_entities ((trash_state->>'slug')) WHERE status = 'trashed';
CREATE TABLE IF NOT EXISTS public.hatamoto_media_trash (
  id             uuid PRIMARY KEY,           -- the media id
  row            jsonb NOT NULL,             -- to_jsonb(hatamoto_media row)
  access         jsonb NULL,                 -- to_jsonb(hatamoto_media_access row)
  avatar_authors uuid[] NOT NULL DEFAULT '{}',
  trashed_at     timestamptz NOT NULL DEFAULT now(),
  trashed_by     uuid NULL
);
CREATE INDEX IF NOT EXISTS idx_media_trash_trashed_at ON public.hatamoto_media_trash (trashed_at);
ALTER TABLE public.hatamoto_site_config ADD COLUMN IF NOT EXISTS trash_retention_days integer NOT NULL DEFAULT 30;
-- The history trigger compares every entity column; the trash columns join it.
DROP TRIGGER IF EXISTS trg_history_upd_entities ON hatamoto_entities;
CREATE TRIGGER trg_history_upd_entities AFTER UPDATE ON hatamoto_entities
    FOR EACH ROW
    WHEN ((OLD.status = 'published' OR NEW.status = 'published')
        AND (OLD.id, OLD.schema_id, OLD.name, OLD.slug, OLD.status, OLD.attributes,
            OLD.metadata, OLD.created_by, OLD.created_at, OLD.published_at, OLD.editorial,
            OLD.parent_id, OLD.variant_key, OLD.slug_nested, OLD.author_id,
            OLD.byline_person_id, OLD.byline_org, OLD.locale, OLD.translation_group,
            OLD.translation_original, OLD.origin, OLD.sort_order,
            OLD.trashed_at, OLD.trashed_by, OLD.trash_state)
            IS DISTINCT FROM (NEW.id, NEW.schema_id, NEW.name, NEW.slug, NEW.status, NEW.attributes,
            NEW.metadata, NEW.created_by, NEW.created_at, NEW.published_at, NEW.editorial,
            NEW.parent_id, NEW.variant_key, NEW.slug_nested, NEW.author_id,
            NEW.byline_person_id, NEW.byline_org, NEW.locale, NEW.translation_group,
            NEW.translation_original, NEW.origin, NEW.sort_order,
            NEW.trashed_at, NEW.trashed_by, NEW.trash_state))
    EXECUTE FUNCTION hatamoto_history_entity();

-- +goose Down
DROP TRIGGER IF EXISTS trg_history_upd_entities ON hatamoto_entities;
CREATE TRIGGER trg_history_upd_entities AFTER UPDATE ON hatamoto_entities
    FOR EACH ROW
    WHEN ((OLD.status = 'published' OR NEW.status = 'published')
        AND (OLD.id, OLD.schema_id, OLD.name, OLD.slug, OLD.status, OLD.attributes,
            OLD.metadata, OLD.created_by, OLD.created_at, OLD.published_at, OLD.editorial,
            OLD.parent_id, OLD.variant_key, OLD.slug_nested, OLD.author_id,
            OLD.byline_person_id, OLD.byline_org, OLD.locale, OLD.translation_group,
            OLD.translation_original, OLD.origin, OLD.sort_order)
            IS DISTINCT FROM (NEW.id, NEW.schema_id, NEW.name, NEW.slug, NEW.status, NEW.attributes,
            NEW.metadata, NEW.created_by, NEW.created_at, NEW.published_at, NEW.editorial,
            NEW.parent_id, NEW.variant_key, NEW.slug_nested, NEW.author_id,
            NEW.byline_person_id, NEW.byline_org, NEW.locale, NEW.translation_group,
            NEW.translation_original, NEW.origin, NEW.sort_order))
    EXECUTE FUNCTION hatamoto_history_entity();
DELETE FROM public.hatamoto_entities WHERE status = 'trashed';
DROP TABLE IF EXISTS public.hatamoto_media_trash;
ALTER TABLE public.hatamoto_site_config DROP COLUMN IF EXISTS trash_retention_days;
DROP INDEX IF EXISTS public.idx_entities_trashed_slug;
DROP INDEX IF EXISTS public.idx_entities_trashed_at;
ALTER TABLE public.hatamoto_entities DROP CONSTRAINT IF EXISTS hatamoto_entities_status_check;
ALTER TABLE public.hatamoto_entities ADD CONSTRAINT hatamoto_entities_status_check
  CHECK (status IN ('draft','scheduled','published','archived','redirected'));
ALTER TABLE public.hatamoto_entities DROP COLUMN IF EXISTS trash_state, DROP COLUMN IF EXISTS trashed_by, DROP COLUMN IF EXISTS trashed_at;
