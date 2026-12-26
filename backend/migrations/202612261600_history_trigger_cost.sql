-- History triggers cost less on busy sites.
--
-- theme_active: every statement on hatamoto_packages or hatamoto_package_config
-- called hatamoto_history_record(), which locks the open theme_active row until
-- commit even when nothing changed (a plugin toggle, a zero-row UPDATE), so
-- unrelated package writers queued on one row. The function now reads the open
-- row without a lock first and returns when the snapshot is equal; only a real
-- change takes the lock. An equal snapshot was already a no-op.
--
-- entity_published: the UPDATE trigger's WHEN built to_jsonb(OLD) and
-- to_jsonb(NEW) (attributes and the generated search_vector included) for every
-- published row. It now compares the snapshot columns directly: every column but
-- updated_at, updated_by, version and search_vector, the keys the snapshot leaves
-- out. A column added to hatamoto_entities must be added here too; the migrations
-- integration test TestHistoryEntityTriggerListsEveryColumn fails until it is.
-- numeric compares by value, so 1.0 -> 1.00 alone records nothing.
-- The function and the snapshots are unchanged.
--
-- The linter counts a function replace and a trigger re-create as contract. No
-- release has these triggers (they came after v1.5.10), the previous binary
-- never depends on their shape, and they record the same history.
-- Rollback floor: unchanged.

-- hatamoto:contract unused-since v1.0

-- +goose Up
-- SECURITY DEFINER: search_path is pinned and every name qualified.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hatamoto_history_theme_active() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    snap jsonb;
    cur  jsonb;
BEGIN
    SELECT pg_catalog.jsonb_build_object('name', c.active_theme, 'version', p.version, 'sha256', p.sha256)
    INTO snap
    FROM public.hatamoto_package_config c
    LEFT JOIN public.hatamoto_packages p ON p.kind = 'theme' AND p.name = c.active_theme
    WHERE c.singleton;
    IF snap IS NULL THEN
        RETURN NULL;
    END IF;
    -- No lock: an unchanged theme must not queue package writers on this row.
    SELECT h.snapshot INTO cur FROM public.hatamoto_history h
    WHERE h.kind = 'theme_active' AND h.object_id = 'site' AND h.valid_to IS NULL;
    IF FOUND AND cur = snap THEN
        RETURN NULL;
    END IF;
    PERFORM public.hatamoto_history_record('theme_active', 'site', snap);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION hatamoto_history_theme_active() FROM PUBLIC;

DROP TRIGGER IF EXISTS trg_history_upd_entities ON hatamoto_entities;
CREATE TRIGGER trg_history_upd_entities AFTER UPDATE ON hatamoto_entities
    FOR EACH ROW
    WHEN ((OLD.status = 'published' OR NEW.status = 'published')
        AND (OLD.id, OLD.schema_id, OLD.name, OLD.slug, OLD.status, OLD.attributes,
            OLD.metadata, OLD.created_by, OLD.created_at, OLD.published_at, OLD.editorial,
            OLD.parent_id, OLD.variant_key, OLD.slug_nested, OLD.author_id,
            OLD.byline_person_id, OLD.byline_org, OLD.locale, OLD.translation_group,
            OLD.translation_original, OLD.origin, OLD.sort_order)
            IS DISTINCT FROM (NEW.id, NEW.schema_id, NEW.name, NEW.slug, NEW.status, NEW.attributes,
            NEW.metadata, NEW.created_by, NEW.created_at, NEW.published_at, NEW.editorial,
            NEW.parent_id, NEW.variant_key, NEW.slug_nested, NEW.author_id,
            NEW.byline_person_id, NEW.byline_org, NEW.locale, NEW.translation_group,
            NEW.translation_original, NEW.origin, NEW.sort_order))
    EXECUTE FUNCTION hatamoto_history_entity();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hatamoto_history_theme_active() RETURNS trigger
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

REVOKE ALL ON FUNCTION hatamoto_history_theme_active() FROM PUBLIC;

DROP TRIGGER IF EXISTS trg_history_upd_entities ON hatamoto_entities;
CREATE TRIGGER trg_history_upd_entities AFTER UPDATE ON hatamoto_entities
    FOR EACH ROW
    WHEN ((OLD.status = 'published' OR NEW.status = 'published')
        AND (to_jsonb(OLD) - '{updated_at,updated_by,version,search_vector}'::text[])
            IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at,updated_by,version,search_vector}'::text[]))
    EXECUTE FUNCTION hatamoto_history_entity();
