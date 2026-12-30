-- +goose Up
-- Preview pins: comments a visitor pins on a spot of a preview site page. They
-- are review feedback on a private link, not public comments, so they live in
-- their own table and go away with the preview site row (ON DELETE CASCADE).
-- Expand-only: the previous binary ignores the new table and columns.
ALTER TABLE hatamoto_preview_sites
    ADD COLUMN IF NOT EXISTS allow_comments   boolean     NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS last_notified_at timestamptz,
    ADD COLUMN IF NOT EXISTS notify_pending   boolean     NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS hatamoto_preview_pins (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id     uuid        NOT NULL REFERENCES hatamoto_preview_sites(id) ON DELETE CASCADE,
    seq         integer     NOT NULL CHECK (seq > 0),
    page_path   text        NOT NULL CHECK (char_length(page_path) BETWEEN 1 AND 2048),
    selector    text        NOT NULL DEFAULT '' CHECK (char_length(selector) <= 1024),
    offset_x    real        NOT NULL CHECK (offset_x >= 0 AND offset_x <= 1),
    offset_y    real        NOT NULL CHECK (offset_y >= 0 AND offset_y <= 1),
    viewport_w  integer     NOT NULL CHECK (viewport_w BETWEEN 0 AND 100000),
    name        text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    email       text        CHECK (email IS NULL OR char_length(email) <= 254),
    body        text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    created_at  timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    resolved_by uuid        REFERENCES hatamoto_users(id) ON DELETE SET NULL,
    UNIQUE (site_id, seq)
);
CREATE INDEX IF NOT EXISTS hatamoto_preview_pins_open_idx
    ON hatamoto_preview_pins (site_id, page_path) WHERE resolved_at IS NULL;
CREATE INDEX IF NOT EXISTS hatamoto_preview_sites_notify_idx
    ON hatamoto_preview_sites (last_notified_at) WHERE notify_pending;

-- +goose Down
DROP TABLE IF EXISTS hatamoto_preview_pins;
DROP INDEX IF EXISTS hatamoto_preview_sites_notify_idx;
ALTER TABLE hatamoto_preview_sites
    DROP COLUMN IF EXISTS notify_pending,
    DROP COLUMN IF EXISTS last_notified_at,
    DROP COLUMN IF EXISTS allow_comments;
