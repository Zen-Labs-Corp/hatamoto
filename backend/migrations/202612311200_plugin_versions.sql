-- Plugin package versions and data snapshots: the keep triggers of 202612251100 now also keep
-- every plugin archive, and hatamoto_plugin_snapshots records the plugin's own data before an
-- update or a rollback (schema copy in a role-owned hm_psnap_<id> schema, kv, settings, grants).
--
-- hatamoto:contract unused-since v1.0
-- The triggers are re-created on hatamoto_packages and the previous binary reads theme rows only,
-- but it does not know the role-owned hm_psnap_* schemas: its backups fail on them and its
-- "delete its data too" uninstall cannot drop the plugin role. This release is therefore a
-- rollback floor: before going back to a binary older than it, run the Down section or drop
-- each hm_psnap_* schema (docs/site/updates/backups-and-rollback.md).

-- +goose Up
DROP TRIGGER trg_package_version_upd ON hatamoto_packages;
DROP TRIGGER trg_package_version_ins ON hatamoto_packages;
CREATE TRIGGER trg_package_version_ins AFTER INSERT ON hatamoto_packages
    FOR EACH ROW WHEN (NEW.kind IN ('theme', 'plugin')) EXECUTE FUNCTION hatamoto_package_version_keep();
CREATE TRIGGER trg_package_version_upd AFTER UPDATE ON hatamoto_packages
    FOR EACH ROW WHEN (NEW.kind IN ('theme', 'plugin') AND OLD.sha256 IS DISTINCT FROM NEW.sha256)
    EXECUTE FUNCTION hatamoto_package_version_keep();
INSERT INTO hatamoto_package_versions (kind, name, sha256, version, data, signature, signer_key_id, source, developer, developer_key, created_at)
SELECT kind, name, sha256, version, data, signature, signer_key_id, source, developer, developer_key, updated_at
FROM hatamoto_packages WHERE kind = 'plugin'
ON CONFLICT DO NOTHING;
CREATE TABLE hatamoto_plugin_snapshots (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    plugin        text NOT NULL,
    sha256        text NOT NULL,
    next_sha256   text NOT NULL,
    reason        text NOT NULL CHECK (reason IN ('update', 'rollback', 'auto_rollback')),
    schema_name   text,
    schema_note   text NOT NULL DEFAULT '',
    kv            jsonb NOT NULL DEFAULT '[]',
    has_settings  boolean NOT NULL DEFAULT false,
    settings      jsonb,
    has_grants    boolean NOT NULL DEFAULT false,
    grants        text[],
    mail_per_hour integer,
    failure       text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);
COMMENT ON COLUMN hatamoto_plugin_snapshots.sha256 IS 'The version whose data this snapshot holds.';
COMMENT ON COLUMN hatamoto_plugin_snapshots.next_sha256 IS 'The version installed right after the snapshot was taken.';
COMMENT ON COLUMN hatamoto_plugin_snapshots.schema_name IS 'Role-owned hm_psnap_<id> schema holding the copy of the plugin schema; NULL when none was made.';
CREATE INDEX hatamoto_plugin_snapshots_lookup ON hatamoto_plugin_snapshots (plugin, sha256, created_at DESC);

-- +goose Down
-- The hm_psnap_* schemas are owned by the plugin roles. Drop each as its owner (the app role holds
-- the SET option of every plugin role) so the previous binary can back up and uninstall plugins.
-- +goose StatementBegin
DO $$
DECLARE
    snap record;
BEGIN
    FOR snap IN SELECT n.nspname AS name, pg_get_userbyid(n.nspowner) AS owner
        FROM pg_namespace n WHERE n.nspname ~ '^hm_psnap_[0-9]+$' LOOP
        EXECUTE format('SET LOCAL ROLE %I', snap.owner);
        EXECUTE format('DROP SCHEMA %I CASCADE', snap.name);
        RESET ROLE;
    END LOOP;
END $$;
-- +goose StatementEnd
DROP TABLE hatamoto_plugin_snapshots;
DELETE FROM hatamoto_package_versions WHERE kind = 'plugin';
DROP TRIGGER trg_package_version_upd ON hatamoto_packages;
DROP TRIGGER trg_package_version_ins ON hatamoto_packages;
CREATE TRIGGER trg_package_version_ins AFTER INSERT ON hatamoto_packages
    FOR EACH ROW WHEN (NEW.kind = 'theme') EXECUTE FUNCTION hatamoto_package_version_keep();
CREATE TRIGGER trg_package_version_upd AFTER UPDATE ON hatamoto_packages
    FOR EACH ROW WHEN (NEW.kind = 'theme' AND OLD.sha256 IS DISTINCT FROM NEW.sha256)
    EXECUTE FUNCTION hatamoto_package_version_keep();
