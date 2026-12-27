-- Media delete asks "does kept history still use this file?" by substring search
-- over the text of every history snapshot and entity version. These trigram GIN
-- indexes serve the LIKE prefilter of that query, so it stops scanning every row.
-- The exact match is still done by the query (the index is lossy).
--
-- Cost: building the indexes holds a SHARE lock on both tables (content writes
-- wait) while the boot migration runs, on a big history that is noticeable; the
-- indexes take disk in proportion to the snapshot text; each history insert and
-- entity version save maintains them (GIN pending list batches this).
-- Expand-only: the previous binary never reads them, and the extension is never
-- dropped by Down.
--
-- When pg_trgm cannot be created (no contrib package, no privilege) this
-- migration succeeds with a NOTICE and creates no index; the query stays correct,
-- only as slow as before. An operator can add them later, as a privileged role:
--   CREATE EXTENSION IF NOT EXISTS pg_trgm;
--   CREATE INDEX IF NOT EXISTS hatamoto_history_snapshot_trgm_idx ON hatamoto_history USING gin ((snapshot::text) gin_trgm_ops);
--   CREATE INDEX IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) gin_trgm_ops);

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE s text;
BEGIN
  BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;
  EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'pg_trgm unavailable (%), media reference indexes skipped', SQLSTATE;
    RETURN;
  END;
  SELECT n.nspname INTO s FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_trgm';
  EXECUTE format('CREATE INDEX IF NOT EXISTS hatamoto_history_snapshot_trgm_idx ON hatamoto_history USING gin ((snapshot::text) %I.gin_trgm_ops)', s);
  EXECUTE format('CREATE INDEX IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) %I.gin_trgm_ops)', s);
END $$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX IF EXISTS hatamoto_entity_versions_attributes_trgm_idx;
DROP INDEX IF EXISTS hatamoto_history_snapshot_trgm_idx;
