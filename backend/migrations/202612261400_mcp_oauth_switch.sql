-- +goose Up
-- MCP sign-in switch (ADR 0020 Decision 10). Off by default. Expand-only: the previous binary
-- ignores the column.
ALTER TABLE hatamoto_site_config ADD COLUMN IF NOT EXISTS mcp_oauth_enabled boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE hatamoto_site_config DROP COLUMN IF EXISTS mcp_oauth_enabled;
