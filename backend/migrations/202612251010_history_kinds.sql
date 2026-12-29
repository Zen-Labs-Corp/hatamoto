-- History triggers for eight kinds of rows: menus, menu items, terms,
-- redirects, site config, theme settings, entity schemas and media metadata.
-- Every INSERT, UPDATE and DELETE reaches hatamoto_history through
-- hatamoto_history_row(), whichever writer ran it, including raw SQL.
-- An UPDATE that changes only excluded keys (updated_at, redirect hit_count)
-- never enters plpgsql: the trigger's WHEN clause compares the snapshots.
-- Site config snapshots leave out the access password hash and the admin
-- path columns. One baseline row per existing object starts every kind at
-- migration time. Triggers and baselines share one transaction, so no write
-- falls between them.
--
-- hatamoto:contract unused-since v1.0
-- The linter files CREATE TRIGGER on an existing table under contract, though
-- here it only adds a side effect: no release reads the history, so the
-- previous binary keeps working on this schema (and writes through the triggers).

-- +goose Up

CREATE TRIGGER trg_history_ins_menus AFTER INSERT ON hatamoto_menus
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('menu', 'id', 'updated_at');
CREATE TRIGGER trg_history_upd_menus AFTER UPDATE ON hatamoto_menus
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('menu', 'id', 'updated_at');
CREATE TRIGGER trg_history_del_menus AFTER DELETE ON hatamoto_menus
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('menu', 'id');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'menu', r.id::text, to_jsonb(r) - '{updated_at}'::text[], 'baseline', now()
FROM hatamoto_menus r;

CREATE TRIGGER trg_history_ins_menu_items AFTER INSERT ON hatamoto_menu_items
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('menu_item', 'id', 'updated_at');
CREATE TRIGGER trg_history_upd_menu_items AFTER UPDATE ON hatamoto_menu_items
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('menu_item', 'id', 'updated_at');
CREATE TRIGGER trg_history_del_menu_items AFTER DELETE ON hatamoto_menu_items
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('menu_item', 'id');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'menu_item', r.id::text, to_jsonb(r) - '{updated_at}'::text[], 'baseline', now()
FROM hatamoto_menu_items r;

CREATE TRIGGER trg_history_ins_terms AFTER INSERT ON hatamoto_terms
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('term', 'id', 'updated_at');
CREATE TRIGGER trg_history_upd_terms AFTER UPDATE ON hatamoto_terms
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('term', 'id', 'updated_at');
CREATE TRIGGER trg_history_del_terms AFTER DELETE ON hatamoto_terms
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('term', 'id');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'term', r.id::text, to_jsonb(r) - '{updated_at}'::text[], 'baseline', now()
FROM hatamoto_terms r;

CREATE TRIGGER trg_history_ins_redirects AFTER INSERT ON hatamoto_redirects
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('redirect', 'id', 'updated_at', 'hit_count');
CREATE TRIGGER trg_history_upd_redirects AFTER UPDATE ON hatamoto_redirects
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at,hit_count}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at,hit_count}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('redirect', 'id', 'updated_at', 'hit_count');
CREATE TRIGGER trg_history_del_redirects AFTER DELETE ON hatamoto_redirects
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('redirect', 'id');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'redirect', r.id::text, to_jsonb(r) - '{updated_at,hit_count}'::text[], 'baseline', now()
FROM hatamoto_redirects r;

CREATE TRIGGER trg_history_ins_site_config AFTER INSERT ON hatamoto_site_config
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('site_config', '=site', 'updated_at', 'site_access_password_hash', 'admin_path', 'admin_path_ack_at', 'admin_path_ack_by', 'admin_path_set_at', 'admin_path_set_by');
CREATE TRIGGER trg_history_upd_site_config AFTER UPDATE ON hatamoto_site_config
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at,site_access_password_hash,admin_path,admin_path_ack_at,admin_path_ack_by,admin_path_set_at,admin_path_set_by}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at,site_access_password_hash,admin_path,admin_path_ack_at,admin_path_ack_by,admin_path_set_at,admin_path_set_by}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('site_config', '=site', 'updated_at', 'site_access_password_hash', 'admin_path', 'admin_path_ack_at', 'admin_path_ack_by', 'admin_path_set_at', 'admin_path_set_by');
CREATE TRIGGER trg_history_del_site_config AFTER DELETE ON hatamoto_site_config
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('site_config', '=site');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'site_config', 'site', to_jsonb(r) - '{updated_at,site_access_password_hash,admin_path,admin_path_ack_at,admin_path_ack_by,admin_path_set_at,admin_path_set_by}'::text[], 'baseline', now()
FROM hatamoto_site_config r;

CREATE TRIGGER trg_history_ins_theme_settings AFTER INSERT ON hatamoto_theme_settings
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('theme_settings', 'theme', 'updated_at');
CREATE TRIGGER trg_history_upd_theme_settings AFTER UPDATE ON hatamoto_theme_settings
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('theme_settings', 'theme', 'updated_at');
CREATE TRIGGER trg_history_del_theme_settings AFTER DELETE ON hatamoto_theme_settings
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('theme_settings', 'theme');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'theme_settings', r.theme::text, to_jsonb(r) - '{updated_at}'::text[], 'baseline', now()
FROM hatamoto_theme_settings r;

CREATE TRIGGER trg_history_ins_entity_schemas AFTER INSERT ON hatamoto_entity_schemas
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('entity_schema', 'id', 'updated_at');
CREATE TRIGGER trg_history_upd_entity_schemas AFTER UPDATE ON hatamoto_entity_schemas
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('entity_schema', 'id', 'updated_at');
CREATE TRIGGER trg_history_del_entity_schemas AFTER DELETE ON hatamoto_entity_schemas
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('entity_schema', 'id');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'entity_schema', r.id::text, to_jsonb(r) - '{updated_at}'::text[], 'baseline', now()
FROM hatamoto_entity_schemas r;

CREATE TRIGGER trg_history_ins_media AFTER INSERT ON hatamoto_media
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('media_meta', 'id', 'updated_at');
CREATE TRIGGER trg_history_upd_media AFTER UPDATE ON hatamoto_media
    FOR EACH ROW
    WHEN ((to_jsonb(OLD) - '{updated_at}'::text[]) IS DISTINCT FROM (to_jsonb(NEW) - '{updated_at}'::text[]))
    EXECUTE FUNCTION hatamoto_history_row('media_meta', 'id', 'updated_at');
CREATE TRIGGER trg_history_del_media AFTER DELETE ON hatamoto_media
    FOR EACH ROW EXECUTE FUNCTION hatamoto_history_row('media_meta', 'id');
INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
SELECT 'media_meta', r.id::text, to_jsonb(r) - '{updated_at}'::text[], 'baseline', now()
FROM hatamoto_media r;

-- +goose Down
DROP TRIGGER trg_history_ins_menus ON hatamoto_menus;
DROP TRIGGER trg_history_upd_menus ON hatamoto_menus;
DROP TRIGGER trg_history_del_menus ON hatamoto_menus;
DROP TRIGGER trg_history_ins_menu_items ON hatamoto_menu_items;
DROP TRIGGER trg_history_upd_menu_items ON hatamoto_menu_items;
DROP TRIGGER trg_history_del_menu_items ON hatamoto_menu_items;
DROP TRIGGER trg_history_ins_terms ON hatamoto_terms;
DROP TRIGGER trg_history_upd_terms ON hatamoto_terms;
DROP TRIGGER trg_history_del_terms ON hatamoto_terms;
DROP TRIGGER trg_history_ins_redirects ON hatamoto_redirects;
DROP TRIGGER trg_history_upd_redirects ON hatamoto_redirects;
DROP TRIGGER trg_history_del_redirects ON hatamoto_redirects;
DROP TRIGGER trg_history_ins_site_config ON hatamoto_site_config;
DROP TRIGGER trg_history_upd_site_config ON hatamoto_site_config;
DROP TRIGGER trg_history_del_site_config ON hatamoto_site_config;
DROP TRIGGER trg_history_ins_theme_settings ON hatamoto_theme_settings;
DROP TRIGGER trg_history_upd_theme_settings ON hatamoto_theme_settings;
DROP TRIGGER trg_history_del_theme_settings ON hatamoto_theme_settings;
DROP TRIGGER trg_history_ins_entity_schemas ON hatamoto_entity_schemas;
DROP TRIGGER trg_history_upd_entity_schemas ON hatamoto_entity_schemas;
DROP TRIGGER trg_history_del_entity_schemas ON hatamoto_entity_schemas;
DROP TRIGGER trg_history_ins_media ON hatamoto_media;
DROP TRIGGER trg_history_upd_media ON hatamoto_media;
DROP TRIGGER trg_history_del_media ON hatamoto_media;
DELETE FROM hatamoto_history WHERE kind IN ('menu', 'menu_item', 'term', 'redirect', 'site_config', 'theme_settings', 'entity_schema', 'media_meta');
