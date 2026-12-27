-- Media delete asks "does kept history still use this file?" by substring search
-- over the text of every history snapshot and entity version. These trigram GIN
-- indexes serve the LIKE prefilter of that query, so it stops scanning every row.
-- The exact match is still done by the query (the index is lossy).
--
-- Cost: the history index is built at boot (hatamoto_history is new, so small).
-- hatamoto_entity_versions comes from the baseline and can be huge; GIN build
-- time follows the bytes of attributes::text, so its index is built at boot only
-- when pg_total_relation_size (heap, TOAST and indexes; O(1), no ANALYZE needed)
-- is under 256 MB. A bigger table gets a NOTICE and no index, so boot stays
-- inside the supervisor's ready gate; build it later, off-peak, as a privileged
-- role (no write lock):
--   CREATE INDEX CONCURRENTLY IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) gin_trgm_ops);
-- The indexes take disk in proportion to the snapshot text; each history insert
-- and entity version save maintains them (GIN pending list batches this).
-- Expand-only: the previous binary never reads them, and the extension is never
-- dropped by Down.
--
-- When pg_trgm cannot be created or used (no contrib package, no privilege,
-- unsupported), this migration succeeds with a NOTICE and skips the indexes; the
-- query stays correct, only as slow as before. Errors that may succeed on a
-- retry (lock timeout, deadlock, out of memory, disk full) are not caught: the
-- migration fails and runs again on the next boot. An operator can add the
-- indexes later, as a privileged role:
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
  EXCEPTION WHEN insufficient_privilege OR undefined_file OR feature_not_supported OR duplicate_object THEN
    RAISE NOTICE 'pg_trgm unavailable (%), media reference indexes skipped', SQLSTATE;
    RETURN;
  END;
  SELECT n.nspname INTO s FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_trgm';
  -- Only errors that can never succeed are caught, one block per index.
  BEGIN
    EXECUTE format('CREATE INDEX IF NOT EXISTS hatamoto_history_snapshot_trgm_idx ON hatamoto_history USING gin ((snapshot::text) %I.gin_trgm_ops)', s);
  EXCEPTION WHEN insufficient_privilege OR undefined_object OR undefined_file OR feature_not_supported THEN
    RAISE NOTICE 'history media reference index skipped (%)', SQLSTATE;
  END;
  IF pg_total_relation_size('hatamoto_entity_versions') < 256 * 1024 * 1024 THEN
    BEGIN
      EXECUTE format('CREATE INDEX IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) %I.gin_trgm_ops)', s);
    EXCEPTION WHEN insufficient_privilege OR undefined_object OR undefined_file OR feature_not_supported THEN
      RAISE NOTICE 'entity versions media reference index skipped (%)', SQLSTATE;
    END;
  ELSE
    RAISE NOTICE 'hatamoto_entity_versions is large, trigram index skipped; create it with CREATE INDEX CONCURRENTLY (see the migration header)';
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX IF EXISTS hatamoto_entity_versions_attributes_trgm_idx;
DROP INDEX IF EXISTS hatamoto_history_snapshot_trgm_idx;
