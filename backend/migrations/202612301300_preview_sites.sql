-- +goose Up
-- Preview sites: shared links to the whole site including drafts. Expand-only:
-- the previous binary ignores the table. branch_id is unused until branches
-- reuse the links, so it has no foreign key; created_by has none either, so
-- deleting a user neither blocks nor cascades (the name is denormalised).
CREATE TABLE IF NOT EXISTS hatamoto_preview_sites (
    id              uuid PRIMARY KEY,
    name            text        NOT NULL,
    token_hash      bytea       NOT NULL UNIQUE,
    token_tail      text        NOT NULL DEFAULT '',
    created_by      uuid,
    created_by_name text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    expires_at      timestamptz NOT NULL,
    revoked_at      timestamptz,
    password_hash   text,
    include_drafts  boolean     NOT NULL DEFAULT true,
    opens           integer     NOT NULL DEFAULT 0,
    first_opened_at timestamptz,
    branch_id       uuid
);
CREATE INDEX IF NOT EXISTS idx_preview_sites_expires ON hatamoto_preview_sites (expires_at);

-- +goose Down
DROP TABLE IF EXISTS hatamoto_preview_sites;
