-- Ledger of static theme demo builds (hatamoto gallery): one row per build attempt.
-- Expand only: a new table the previous release never reads. Rollback floor: unchanged.

-- +goose Up
CREATE TABLE IF NOT EXISTS hatamoto_gallery_builds (
    id           bigserial PRIMARY KEY,
    theme        text NOT NULL CHECK (theme ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    version      text NOT NULL CHECK (version <> '' AND length(version) <= 64),
    status       text NOT NULL CHECK (status IN ('queued', 'built', 'failed', 'published')),
    reasons      jsonb NOT NULL DEFAULT '[]'::jsonb,
    log          text NOT NULL DEFAULT '' CHECK (length(log) <= 65536),
    files        integer NOT NULL DEFAULT 0,
    bytes        bigint NOT NULL DEFAULT 0,
    duration_ms  integer NOT NULL DEFAULT 0,
    core_version text NOT NULL DEFAULT '',
    started_at   timestamptz NOT NULL DEFAULT now(),
    finished_at  timestamptz,
    published_at timestamptz
);
CREATE INDEX IF NOT EXISTS hatamoto_gallery_builds_theme_idx ON hatamoto_gallery_builds (theme, version, started_at DESC);
CREATE INDEX IF NOT EXISTS hatamoto_gallery_builds_failed_idx ON hatamoto_gallery_builds (started_at DESC) WHERE status = 'failed';

-- +goose Down
DROP TABLE IF EXISTS hatamoto_gallery_builds;
