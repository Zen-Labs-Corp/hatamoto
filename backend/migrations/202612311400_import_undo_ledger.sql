-- +goose Up
-- Undo for WordPress imports: an append-only per-run ledger of what a run created or
-- changed (hatamoto_import_map is overwritten on a re-sync, so it cannot serve), and the
-- run-level undo state (none, ready, broken, undoing, partial, undone; validated in
-- Go, importundo.State, so the existing table gains no constraint). Runs that started before this migration stay at 'none'.

ALTER TABLE hatamoto_import_runs
    ADD COLUMN undo_state text NOT NULL DEFAULT 'none',
    -- Instant before the first ledgered write: the history time to restore to.
    ADD COLUMN undo_since timestamptz,
    -- Set while an undo runs; a claim older than 15 minutes counts as stale.
    ADD COLUMN undo_claimed_at timestamptz,
    ADD COLUMN undone_at timestamptz,
    ADD COLUMN undone_by uuid;

CREATE TABLE hatamoto_import_ledger (
    run_id         uuid NOT NULL REFERENCES hatamoto_import_runs (id) ON DELETE CASCADE,
    seq            bigserial,
    kind           text NOT NULL
                   CHECK (kind IN ('entity', 'media', 'term', 'menu', 'redirect', 'site_setting', 'theme_settings', 'theme_active')),
    -- A uuid as text, a setting key or a theme name, depending on kind.
    target         text NOT NULL,
    action         text NOT NULL CHECK (action IN ('created', 'changed', 'reused')),
    label          text NOT NULL DEFAULT '',
    -- Entities: the version before the import's write and the version it left.
    before_version int,
    after_version  int,
    -- theme_active keeps {"theme": "<previous>"}.
    before         jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- History instant to restore: the run's undo_since, or when Pick your look started.
    before_at      timestamptz NOT NULL,
    after_at       timestamptz NOT NULL DEFAULT now(),
    outcome        text NOT NULL DEFAULT '' CHECK (outcome IN ('', 'undone', 'kept', 'blocked', 'failed')),
    PRIMARY KEY (run_id, kind, target)
);

CREATE INDEX idx_import_ledger_run_seq ON hatamoto_import_ledger (run_id, seq);

-- +goose Down
DROP TABLE hatamoto_import_ledger;
ALTER TABLE hatamoto_import_runs
    DROP COLUMN undone_by,
    DROP COLUMN undone_at,
    DROP COLUMN undo_claimed_at,
    DROP COLUMN undo_since,
    DROP COLUMN undo_state;
