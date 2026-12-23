-- +goose Up
-- Owner limits for one uploaded file in MB, documents/images and audio/video.
-- NULL = the default. Bounded by MEDIA_MAX_SIZE_MB / MEDIA_MAX_AV_MB in Go.
-- Expand-only: nullable, no constraint; the previous binary ignores them.
ALTER TABLE hatamoto_site_config ADD COLUMN IF NOT EXISTS media_max_doc_mb int;
ALTER TABLE hatamoto_site_config ADD COLUMN IF NOT EXISTS media_max_av_mb int;

-- +goose Down
ALTER TABLE hatamoto_site_config DROP COLUMN IF EXISTS media_max_av_mb;
ALTER TABLE hatamoto_site_config DROP COLUMN IF EXISTS media_max_doc_mb;
