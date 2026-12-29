-- +goose Up
-- MCP sign-in (ADR 0020): registered public clients, pending authorization requests,
-- single-use codes, one live grant per person and client, and hashed access/refresh tokens.
-- Expand-only: new tables and a nullable audit column; the previous binary ignores them.
CREATE TABLE IF NOT EXISTS hatamoto_mcp_oauth_clients (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    redirect_uris   text[] NOT NULL CHECK (cardinality(redirect_uris) BETWEEN 1 AND 10),
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_granted_at timestamptz,
    last_active_at  timestamptz
);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_clients_ungranted
    ON hatamoto_mcp_oauth_clients (created_at) WHERE last_granted_at IS NULL;

CREATE TABLE IF NOT EXISTS hatamoto_mcp_oauth_pending (
    id_hash        bytea PRIMARY KEY,
    client_id      uuid NOT NULL REFERENCES hatamoto_mcp_oauth_clients(id) ON DELETE CASCADE,
    redirect_uri   text NOT NULL,
    state          text NOT NULL,
    code_challenge text NOT NULL,
    resource       text NOT NULL,
    scope          text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_pending_created ON hatamoto_mcp_oauth_pending (created_at);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_pending_expires ON hatamoto_mcp_oauth_pending (expires_at);

CREATE TABLE IF NOT EXISTS hatamoto_mcp_oauth_codes (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code_hash      bytea NOT NULL UNIQUE,
    client_id      uuid NOT NULL REFERENCES hatamoto_mcp_oauth_clients(id) ON DELETE CASCADE,
    user_id        uuid NOT NULL REFERENCES hatamoto_users(id) ON DELETE CASCADE,
    redirect_uri   text NOT NULL,
    code_challenge text NOT NULL,
    resource       text NOT NULL,
    scopes         text[] NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,
    used_at        timestamptz
);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_codes_expires ON hatamoto_mcp_oauth_codes (expires_at);

CREATE TABLE IF NOT EXISTS hatamoto_mcp_oauth_grants (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES hatamoto_users(id) ON DELETE CASCADE,
    client_id    uuid NOT NULL REFERENCES hatamoto_mcp_oauth_clients(id) ON DELETE CASCADE,
    scopes       text[] NOT NULL,
    resource     text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz,
    revoked_by   uuid -- no FK: outlives the revoker
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_hatamoto_mcp_oauth_grants_live
    ON hatamoto_mcp_oauth_grants (user_id, client_id) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_grants_client ON hatamoto_mcp_oauth_grants (client_id);

CREATE TABLE IF NOT EXISTS hatamoto_mcp_oauth_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    grant_id   uuid NOT NULL REFERENCES hatamoto_mcp_oauth_grants(id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('access', 'refresh')),
    token_hash bytea NOT NULL UNIQUE,
    family_id  uuid NOT NULL, -- the code that started the chain; no FK (codes are purged first)
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    spent_at   timestamptz,
    revoked_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_tokens_grant ON hatamoto_mcp_oauth_tokens (grant_id);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_tokens_family ON hatamoto_mcp_oauth_tokens (family_id);
CREATE INDEX IF NOT EXISTS idx_hatamoto_mcp_oauth_tokens_access_expires
    ON hatamoto_mcp_oauth_tokens (expires_at) WHERE kind = 'access';

-- Calls made through a grant: nullable, no FK, like api_key_id.
ALTER TABLE hatamoto_mcp_audit ADD COLUMN IF NOT EXISTS grant_id uuid;

-- +goose Down
ALTER TABLE hatamoto_mcp_audit DROP COLUMN IF EXISTS grant_id;
DROP TABLE IF EXISTS hatamoto_mcp_oauth_tokens;
DROP TABLE IF EXISTS hatamoto_mcp_oauth_grants;
DROP TABLE IF EXISTS hatamoto_mcp_oauth_codes;
DROP TABLE IF EXISTS hatamoto_mcp_oauth_pending;
DROP TABLE IF EXISTS hatamoto_mcp_oauth_clients;
