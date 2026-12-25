-- History timeline: the admin History page lists changes of every kind newest
-- first and the past view steps to the previous/next change. Both order by
-- valid_from across kinds, which the (kind, object_id, valid_from) index cannot
-- serve. Ends use hatamoto_history_closed_idx. Expand-only: the previous binary
-- never reads it.

-- +goose Up
CREATE INDEX IF NOT EXISTS hatamoto_history_from_idx ON hatamoto_history (valid_from DESC, id DESC);

-- +goose Down
DROP INDEX IF EXISTS hatamoto_history_from_idx;
