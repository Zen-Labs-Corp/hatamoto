-- Theme package versions: every theme archive ever installed, kept by (kind, name, sha256)
-- so a past date can render with the theme as it was. Fed by row triggers on hatamoto_packages
-- (every writer, raw SQL and the previous binary included); rows are never deleted here
-- (uninstall removes the live row only). No jsonb column: the manifest is read from the archive.
--
-- hatamoto:contract unused-since v1.0
-- The linter files CREATE TRIGGER on an existing table under contract; here it only adds a
-- side effect the previous binary never reads.

-- +goose Up
CREATE TABLE hatamoto_package_versions (
    kind          text NOT NULL CHECK (kind IN ('plugin', 'theme')),
    name          text NOT NULL,
    sha256        text NOT NULL,
    version       text NOT NULL,
    data          bytea NOT NULL,
    signature     bytea,
    signer_key_id text,
    source        text NOT NULL,
    developer     boolean NOT NULL DEFAULT false,
    developer_key text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, name, sha256)
);
-- +goose StatementBegin
CREATE FUNCTION hatamoto_package_version_keep() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    INSERT INTO public.hatamoto_package_versions (kind, name, sha256, version, data, signature, signer_key_id, source, developer, developer_key)
    VALUES (NEW.kind, NEW.name, NEW.sha256, NEW.version, NEW.data, NEW.signature, NEW.signer_key_id, NEW.source, NEW.developer, NEW.developer_key)
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER trg_package_version_ins AFTER INSERT ON hatamoto_packages
    FOR EACH ROW WHEN (NEW.kind = 'theme') EXECUTE FUNCTION hatamoto_package_version_keep();
CREATE TRIGGER trg_package_version_upd AFTER UPDATE ON hatamoto_packages
    FOR EACH ROW WHEN (NEW.kind = 'theme' AND OLD.sha256 IS DISTINCT FROM NEW.sha256)
    EXECUTE FUNCTION hatamoto_package_version_keep();
INSERT INTO hatamoto_package_versions (kind, name, sha256, version, data, signature, signer_key_id, source, developer, developer_key, created_at)
SELECT kind, name, sha256, version, data, signature, signer_key_id, source, developer, developer_key, updated_at
FROM hatamoto_packages WHERE kind = 'theme'
ON CONFLICT DO NOTHING;
REVOKE ALL ON FUNCTION hatamoto_package_version_keep() FROM PUBLIC;

-- +goose Down
DROP TRIGGER trg_package_version_upd ON hatamoto_packages;
DROP TRIGGER trg_package_version_ins ON hatamoto_packages;
DROP FUNCTION hatamoto_package_version_keep();
DROP TABLE hatamoto_package_versions;
