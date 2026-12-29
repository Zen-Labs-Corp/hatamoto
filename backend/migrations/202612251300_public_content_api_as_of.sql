-- +goose Up
-- Public content API: the separate switch for ?as_of (reading published content as it was
-- on a past date). Off by default. Expand-only: the previous binary ignores the column.
ALTER TABLE hatamoto_site_config ADD COLUMN IF NOT EXISTS public_content_api_as_of boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE hatamoto_site_config DROP COLUMN IF EXISTS public_content_api_as_of;
