-- Media delete asks "does kept history still use this file?" by substring search
-- over the text of every history snapshot and entity version. These trigram GIN
-- indexes serve the LIKE prefilter of that query, so it stops scanning every row.
-- The exact match is still done by the query (the index is lossy).
--
-- Cost: the history index is built at boot (hatamoto_history is new, so small).
-- hatamoto_entity_versions comes from the baseline and can be huge; its index is
-- built at boot only when the table is estimated under 200000 rows (pg_class
-- reltuples, or a bounded count when the table was never analysed). A bigger
-- table gets a NOTICE and no index, so boot stays inside the supervisor's ready
-- gate; build it later, off-peak, as a privileged role (no write lock):
--   CREATE INDEX CONCURRENTLY IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) gin_trgm_ops);
-- The indexes take disk in proportion to the snapshot text; each history insert
-- and entity version save maintains them (GIN pending list batches this).
-- Expand-only: the previous binary never reads them, and the extension is never
-- dropped by Down.
--
-- When pg_trgm cannot be created (no contrib package, no privilege) or an index
-- cannot be built, this migration succeeds with a NOTICE and skips it; the query
-- stays correct, only as slow as before. An operator can add them later, as a
-- privileged role:
--   CREATE EXTENSION IF NOT EXISTS pg_trgm;
--   CREATE INDEX IF NOT EXISTS hatamoto_history_snapshot_trgm_idx ON hatamoto_history USING gin ((snapshot::text) gin_trgm_ops);
--   CREATE INDEX IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) gin_trgm_ops);

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE s text; est real; small boolean;
BEGIN
  BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;
  EXCEPTION WHEN insufficient_privilege OR undefined_file OR feature_not_supported OR duplicate_object THEN
    RAISE NOTICE 'pg_trgm unavailable (%), media reference indexes skipped', SQLSTATE;
    RETURN;
  END;
  SELECT n.nspname INTO s FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_trgm';
  BEGIN
    EXECUTE format('CREATE INDEX IF NOT EXISTS hatamoto_history_snapshot_trgm_idx ON hatamoto_history USING gin ((snapshot::text) %I.gin_trgm_ops)', s);
    SELECT reltuples INTO est FROM pg_class WHERE oid = 'hatamoto_entity_versions'::regclass;
    IF est > 0 THEN
      small := est < 200000;
    ELSE -- never analysed (-1, or 0 before PG14): bounded count
      SELECT count(*) < 200000 INTO small FROM (SELECT 1 FROM hatamoto_entity_versions LIMIT 200000) c;
    END IF;
    IF small THEN
      EXECUTE format('CREATE INDEX IF NOT EXISTS hatamoto_entity_versions_attributes_trgm_idx ON hatamoto_entity_versions USING gin ((attributes::text) %I.gin_trgm_ops)', s);
    ELSE
      RAISE NOTICE 'hatamoto_entity_versions is large, trigram index skipped; create it with CREATE INDEX CONCURRENTLY (see the migration header)';
    END IF;
  EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'media reference index build failed (%), skipped', SQLSTATE;
  END;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX IF EXISTS hatamoto_entity_versions_attributes_trgm_idx;
DROP INDEX IF EXISTS hatamoto_history_snapshot_trgm_idx;
