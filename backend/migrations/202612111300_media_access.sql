-- +goose Up
-- Access level of a media item (members, paid or tiers). A row exists only for an item that is not
-- public; deleting the item deletes the row. Expand-only: the previous binary ignores the table
-- (and so serves gated files publicly; the release record sets rollback_floor).
CREATE TABLE IF NOT EXISTS hatamoto_media_access (
    media_id   uuid PRIMARY KEY REFERENCES hatamoto_media(id) ON DELETE CASCADE,
    access     jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS hatamoto_media_access;
