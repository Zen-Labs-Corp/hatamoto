-- History store: one table that keeps every version of the site's structural
-- objects (menus, items, terms, redirects, site config, theme settings, entity
-- schemas, media metadata, plus the published state of entities and the active
-- theme) with a validity range. Row triggers (later migrations) feed it through
-- hatamoto_history_record(), so every writer, including raw SQL, is covered.
--
-- This file adds the table, the helper functions and one nullable column. The
-- previous binary never reads any of it. No trigger is created here.
--
-- Rules of hatamoto_history_record(): at most one open row (valid_to IS NULL)
-- per (kind, object_id); an identical snapshot is a no-op; several writes by
-- one transaction leave one row; a NULL snapshot closes the open row.
-- Timestamps are clock_timestamp(): under the source row lock it is monotonic
-- per object, whereas now() (transaction start) could close a row before it
-- began. Nothing on the trigger path may raise for normal data: the actor
-- setting is parsed by pattern, never cast blindly, and a racing insert is
-- dropped by ON CONFLICT instead of failing the content write.
--
-- hatamoto_site_config.history_retention_years: NULL keeps history forever.
-- It carries no CHECK (a constraint on an existing table is a contract
-- change); the Go setter validates the range.

-- +goose Up
CREATE TABLE hatamoto_history (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind       text NOT NULL,
    object_id  text NOT NULL,
    snapshot   jsonb NOT NULL,
    op         text NOT NULL CHECK (op IN ('baseline', 'insert', 'update')),
    valid_from timestamptz NOT NULL,
    valid_to   timestamptz,
    changed_by uuid,
    ended_by   uuid,
    txid       bigint NOT NULL DEFAULT pg_catalog.txid_current()
);
CREATE INDEX hatamoto_history_object_idx ON hatamoto_history (kind, object_id, valid_from DESC);
CREATE UNIQUE INDEX hatamoto_history_open_idx ON hatamoto_history (kind, object_id) WHERE valid_to IS NULL;
CREATE INDEX hatamoto_history_closed_idx ON hatamoto_history (valid_to) WHERE valid_to IS NOT NULL;

ALTER TABLE hatamoto_site_config ADD COLUMN IF NOT EXISTS history_retention_years int;

-- The acting user, set per transaction with
-- set_config('hatamoto.actor', '<uuid>', true). Anything that is not a uuid is NULL.
-- +goose StatementBegin
CREATE FUNCTION hatamoto_history_actor() RETURNS uuid
LANGUAGE plpgsql
STABLE
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v text := pg_catalog.current_setting('hatamoto.actor', true);
BEGIN
    IF v IS NOT NULL AND v ~ '^[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$' THEN
        RETURN v::uuid;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- SECURITY DEFINER: a writer role that may touch content tables need not be
-- granted the history table. search_path is pinned and every name qualified.
-- +goose StatementBegin
CREATE FUNCTION hatamoto_history_record(k text, o text, snap jsonb, fallback uuid DEFAULT NULL) RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    ts    timestamptz := pg_catalog.clock_timestamp();
    me    bigint := pg_catalog.txid_current();
    actor uuid := COALESCE(public.hatamoto_history_actor(), fallback);
    cur   public.hatamoto_history%ROWTYPE;
    found_open boolean;
BEGIN
    SELECT * INTO cur FROM public.hatamoto_history
    WHERE kind = k AND object_id = o AND valid_to IS NULL
    FOR UPDATE;
    found_open := FOUND;

    IF snap IS NULL THEN
        IF found_open THEN
            UPDATE public.hatamoto_history
            SET valid_to = GREATEST(ts, cur.valid_from), ended_by = actor
            WHERE id = cur.id;
        END IF;
        RETURN;
    END IF;

    IF found_open THEN
        IF cur.snapshot = snap THEN
            RETURN;
        END IF;
        IF cur.txid = me AND cur.op <> 'baseline' THEN
            UPDATE public.hatamoto_history SET snapshot = snap WHERE id = cur.id;
            RETURN;
        END IF;
        UPDATE public.hatamoto_history
        SET valid_to = GREATEST(ts, cur.valid_from), ended_by = actor
        WHERE id = cur.id;
    END IF;

    INSERT INTO public.hatamoto_history (kind, object_id, snapshot, op, valid_from, changed_by, txid)
    VALUES (k, o, snap, CASE WHEN found_open THEN 'update' ELSE 'insert' END, ts, actor, me)
    ON CONFLICT (kind, object_id) WHERE valid_to IS NULL DO NOTHING;
END;
$$;
-- +goose StatementEnd

-- Generic row trigger. TG_ARGV: kind, id column (or '=literal' for a
-- singleton), then the keys left out of the snapshot.
-- +goose StatementBegin
CREATE FUNCTION hatamoto_history_row() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    r   jsonb;
    idc text := TG_ARGV[1];
    o   text;
    excl text[] := CASE WHEN TG_NARGS > 2 THEN TG_ARGV[2:TG_NARGS - 1] ELSE ARRAY[]::text[] END;
BEGIN
    IF TG_OP = 'DELETE' THEN
        r := pg_catalog.to_jsonb(OLD);
    ELSE
        r := pg_catalog.to_jsonb(NEW);
    END IF;
    IF pg_catalog.left(idc, 1) = '=' THEN
        o := pg_catalog.substr(idc, 2);
    ELSE
        o := r ->> idc;
    END IF;
    IF TG_OP = 'DELETE' THEN
        PERFORM public.hatamoto_history_record(TG_ARGV[0], o, NULL);
    ELSE
        PERFORM public.hatamoto_history_record(TG_ARGV[0], o, r - excl);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- Default privileges are not enough: they cover only functions created by the
-- role that set them. A definer function must never be callable by PUBLIC.
REVOKE ALL ON FUNCTION hatamoto_history_record(text, text, jsonb, uuid), hatamoto_history_row(), hatamoto_history_actor() FROM PUBLIC;

-- +goose Down
DROP FUNCTION hatamoto_history_row();
DROP FUNCTION hatamoto_history_record(text, text, jsonb, uuid);
DROP FUNCTION hatamoto_history_actor();
ALTER TABLE hatamoto_site_config DROP COLUMN IF EXISTS history_retention_years;
DROP TABLE hatamoto_history;
