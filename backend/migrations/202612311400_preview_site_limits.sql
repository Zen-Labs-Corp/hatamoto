-- +goose Up
-- Expand-only: older binaries ignore the counter columns and lock table.
ALTER TABLE hatamoto_preview_sites
    ADD COLUMN IF NOT EXISTS password_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS password_window_start timestamptz;

-- One permanent row serializes preview-link creation across processes.
CREATE TABLE IF NOT EXISTS hatamoto_preview_site_limits (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton)
);
INSERT INTO hatamoto_preview_site_limits (singleton) VALUES (true) ON CONFLICT DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS hatamoto_preview_site_limits;
ALTER TABLE hatamoto_preview_sites
    DROP COLUMN IF EXISTS password_attempts,
    DROP COLUMN IF EXISTS password_window_start;
