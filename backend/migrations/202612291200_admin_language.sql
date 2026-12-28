-- +goose Up
-- Admin language (ADR 0018 phase 3): a user's own admin language and the site's
-- admin default, both BCP 47 tags. NULL means not chosen: the user follows the
-- site default, the site default is English. Expand-only: the previous binary
-- ignores both columns.
ALTER TABLE hatamoto_users ADD COLUMN IF NOT EXISTS language text;
ALTER TABLE hatamoto_site_config ADD COLUMN IF NOT EXISTS admin_language text;

-- +goose Down
ALTER TABLE hatamoto_site_config DROP COLUMN IF EXISTS admin_language;
ALTER TABLE hatamoto_users DROP COLUMN IF EXISTS language;
