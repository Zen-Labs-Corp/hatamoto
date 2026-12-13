-- Overview marks gain two states: dismissed (hidden until `until`) and off (hidden for good, per user).
-- title keeps the item's name at mark time so the profile page can name items that are gone.
-- Widening the state check is a drop and add on an existing table, which the schema linter counts as
-- a contract change. No release before this one reads or writes hatamoto_overview_marks, and the
-- previous binary writes only 'done' and 'snoozed', which the wider check accepts.
-- Rollback floor: unchanged (an older binary shows dismissed and turned-off items again,
-- and may delete such marks once their item is gone).

-- hatamoto:contract unused-since v1.5

-- +goose Up
ALTER TABLE hatamoto_overview_marks ADD COLUMN IF NOT EXISTS until timestamptz;
ALTER TABLE hatamoto_overview_marks ADD COLUMN IF NOT EXISTS title text;
ALTER TABLE hatamoto_overview_marks DROP CONSTRAINT IF EXISTS hatamoto_overview_marks_state_check;
ALTER TABLE hatamoto_overview_marks ADD CONSTRAINT hatamoto_overview_marks_state_check
    CHECK (state IN ('done', 'snoozed', 'dismissed', 'off'));

-- +goose Down
DELETE FROM hatamoto_overview_marks WHERE state IN ('dismissed', 'off');
ALTER TABLE hatamoto_overview_marks DROP CONSTRAINT IF EXISTS hatamoto_overview_marks_state_check;
ALTER TABLE hatamoto_overview_marks ADD CONSTRAINT hatamoto_overview_marks_state_check
    CHECK (state IN ('done', 'snoozed'));
ALTER TABLE hatamoto_overview_marks DROP COLUMN IF EXISTS title;
ALTER TABLE hatamoto_overview_marks DROP COLUMN IF EXISTS until;
