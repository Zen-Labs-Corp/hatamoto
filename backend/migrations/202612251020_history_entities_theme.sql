-- History for the published state of entities and for the active theme.
--
-- entity_published: a row holds an entity as it was while published. Saving
-- a published entity, publishing it, unpublishing, archiving or deleting it
-- records or closes that row. Draft and scheduled saves never fire the
-- trigger (WHEN clauses). Entity edit history stays in
-- hatamoto_entity_versions; nothing is read from or written to it here.
--
-- theme_active: {name, version, sha256} of the active theme under object
-- 'site'. It changes when a theme is activated and when the active theme's
-- package is upgraded; unrelated package changes (a plugin toggle) leave the
-- snapshot equal, which the record function ignores. Package bytes are not kept.
--
-- A future backfill that rewrites published entities writes one history row
-- per changed entity: those are real changes. One baseline row per published
-- entity and one for the active theme start both kinds at migration time.
--
-- hatamoto:contract unused-since v1.0
-- The linter files CREATE TRIGGER on an existing table under contract, though
-- here it only adds a side effect: no release reads the history, so the
-- previous binary keeps working on this schema (and writes through the triggers).

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION hatamoto_history_entity() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM public.hatamoto_history_record('entity_published', OLD.id::text, NULL);
    ELSIF NEW.status = 'published' THEN
        PERFORM public.hatamoto_history_record('entity_published', NEW.id::text,
            pg_catalog.to_jsonb(NEW) - '{updated_at,updated_by,version,search_vector}'::text[], NEW.updated_by);
    ELSE
        PERFORM public.hatamoto_history_record('entity_published', NEW.id::text, NULL, NEW.updated_by);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trg_history_ins_entities AFTER INSERT ON hatamoto_entities
    FOR EACH ROW WHEN (NEW.status = 'published')
    EXECUTE FUNCTION hatamoto_history_entity();
CREATE TRIGGER trg_history_upd_entities AFTER UPDATE ON hatamoto_entities
    FOR EACH ROW
    WHEN ((OLD.status = 'published' OR NEW.status = 'published')
        AND (to_jsonb(OLD) - '{updated_at,updated_by,version,search_vector}'::text[])
            IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at,updated_by,version,search_vector}'::text[]))
    EXECUTE FUNCTION hatamoto_history_entity();
CREATE TRIGGER trg_history_del_entities AFTER DELETE ON hatamoto_entities
    FOR EACH ROW WHEN (OLD.status = 'published')
    EXECUTE FUNCTION hatamoto_history_entity();

-- +goose StatementBegin
CREATE FUNCTION hatamoto_history_theme_active() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    snap jsonb;
BEGIN
    SELECT pg_catalog.jsonb_build_object('name', c.active_theme, 'version', p.version, 'sha256', p.sha256)
    INTO snap
    FROM public.hatamoto_package_config c
    LEFT JOIN public.hatamoto_packages p ON p.kind = 'theme' AND p.name = c.active_theme
    WHERE c.singleton;
    IF snap IS NOT NULL THEN
        PERFORM public.hatamoto_history_record('theme_active', 'site', snap);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trg_history_theme_active_cfg AFTER INSERT OR UPDATE ON hatamoto_package_config
    FOR EACH STATEMENT EXECUTE FUNCTION hatamoto_history_theme_active();
CREATE TRIGGER trg_history_theme_active_pkg AFTER INSERT OR UPDATE OR DELETE ON hatamoto_packages
    FOR EACH STATEMENT EXECUTE FUNCTION hatamoto_history_theme_active();

INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'entity_published', e.id::text,
       to_jsonb(e) - '{updated_at,updated_by,version,search_vector}'::text[], 'baseline', now()
FROM hatamoto_entities e
WHERE e.status = 'published';

INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'theme_active', 'site',
       jsonb_build_object('name', c.active_theme, 'version', p.version, 'sha256', p.sha256), 'baseline', now()
FROM hatamoto_package_config c
LEFT JOIN hatamoto_packages p ON p.kind = 'theme' AND p.name = c.active_theme
WHERE c.singleton;

REVOKE ALL ON FUNCTION hatamoto_history_entity(), hatamoto_history_theme_active() FROM PUBLIC;

-- +goose Down
DROP TRIGGER trg_history_theme_active_pkg ON hatamoto_packages;
DROP TRIGGER trg_history_theme_active_cfg ON hatamoto_package_config;
DROP TRIGGER trg_history_del_entities ON hatamoto_entities;
DROP TRIGGER trg_history_upd_entities ON hatamoto_entities;
DROP TRIGGER trg_history_ins_entities ON hatamoto_entities;
DROP FUNCTION hatamoto_history_theme_active();
DROP FUNCTION hatamoto_history_entity();
DELETE FROM hatamoto_history WHERE kind IN ('entity_published', 'theme_active');
