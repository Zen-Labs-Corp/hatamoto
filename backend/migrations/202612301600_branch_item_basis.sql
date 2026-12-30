-- +goose Up
-- Branch conflicts (#667): what a branch item was based on. schema_fp is the content type fingerprint
-- (entity.SchemaFingerprint) the item was saved against; based_at is when the item was first based on live.
-- Expand-only: two nullable columns the previous binary ignores.
ALTER TABLE public.hatamoto_changeset_items
  ADD COLUMN IF NOT EXISTS schema_fp text NULL,
  ADD COLUMN IF NOT EXISTS based_at timestamptz NULL;

-- +goose Down
ALTER TABLE public.hatamoto_changeset_items DROP COLUMN IF EXISTS based_at, DROP COLUMN IF EXISTS schema_fp;
