-- Per-user marks on Overview items: a tick (done) or a snooze, valid while the item's fingerprint is unchanged.
-- Expand only: a new table the previous release never reads. Rollback floor: unchanged.

-- +goose Up
CREATE TABLE IF NOT EXISTS hatamoto_overview_marks (
    user_id     uuid NOT NULL REFERENCES hatamoto_users(id) ON DELETE CASCADE,
    item_key    text NOT NULL CHECK (item_key <> '' AND length(item_key) <= 200),
    fingerprint text NOT NULL CHECK (length(fingerprint) <= 200),
    state       text NOT NULL CHECK (state IN ('done', 'snoozed')),
    marked_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, item_key)
);

-- +goose Down
DROP TABLE IF EXISTS hatamoto_overview_marks;
