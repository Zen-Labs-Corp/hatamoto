-- +goose Up
-- Private media folders: files of a private folder live outside what /media
-- serves; plugins with media.private mint signed links. Expand-only: the
-- previous binary ignores the column and tables (its /media 404s private files).
ALTER TABLE hatamoto_media ADD COLUMN IF NOT EXISTS private boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS hatamoto_media_folders (
  name       varchar(255) PRIMARY KEY,           -- stored form "/Name"
  private    boolean      NOT NULL DEFAULT false,
  updated_at timestamptz  NOT NULL DEFAULT now(),
  updated_by uuid         NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS hatamoto_media_folders_lower_name ON hatamoto_media_folders (lower(name));
CREATE TABLE IF NOT EXISTS hatamoto_media_bundles (
  id         uuid         PRIMARY KEY,
  plugin     varchar(255) NOT NULL,
  size       varchar(16)  NOT NULL,
  name       varchar(800) NOT NULL,
  parts      jsonb        NOT NULL,
  expires_at timestamptz  NOT NULL,
  created_at timestamptz  NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS hatamoto_media_bundles_expires ON hatamoto_media_bundles (expires_at);

-- +goose Down
DROP TABLE IF EXISTS hatamoto_media_bundles;
DROP TABLE IF EXISTS hatamoto_media_folders;
ALTER TABLE hatamoto_media DROP COLUMN IF EXISTS private;
