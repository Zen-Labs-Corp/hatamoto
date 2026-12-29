-- History: a removal records the transaction that made it (ended_txid), so the past
-- view steps over a multi-row delete as one change, like the inserts of one save.
-- Adds one nullable column (old rows keep NULL and step as before) and replaces
-- hatamoto_history_record() so both closing UPDATEs also set ended_txid. The linter
-- counts a function replace as contract: no release has this function (it came after
-- v1.5.10) and the new body only also writes the new nullable column, so the rollback
-- floor is unchanged.
-- Rollback floor: unchanged.

-- The UPDATEs below sit in the function body (run by the triggers later), not on
-- existing rows; the backfill marker only answers the linter's keyword scan.

-- hatamoto:contract unused-since v1.0
-- hatamoto:backfill idempotent

-- +goose Up
ALTER TABLE hatamoto_history ADD COLUMN IF NOT EXISTS ended_txid bigint;

-- SECURITY DEFINER: search_path is pinned and every name qualified.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hatamoto_history_record(k text, o text, snap jsonb, fallback uuid DEFAULT NULL) RETURNS void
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
            SET valid_to = GREATEST(ts, cur.valid_from), ended_by = actor, ended_txid = me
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
        SET valid_to = GREATEST(ts, cur.valid_from), ended_by = actor, ended_txid = me
        WHERE id = cur.id;
    END IF;

    INSERT INTO public.hatamoto_history (kind, object_id, snapshot, op, valid_from, changed_by, txid)
    VALUES (k, o, snap, CASE WHEN found_open THEN 'update' ELSE 'insert' END, ts, actor, me)
    ON CONFLICT (kind, object_id) WHERE valid_to IS NULL DO NOTHING;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION hatamoto_history_record(text, text, jsonb, uuid) FROM PUBLIC;

-- +goose Down
-- Restore the function first: it must not reference the dropped column.
-- SECURITY DEFINER: search_path is pinned and every name qualified.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hatamoto_history_record(k text, o text, snap jsonb, fallback uuid DEFAULT NULL) RETURNS void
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

REVOKE ALL ON FUNCTION hatamoto_history_record(text, text, jsonb, uuid) FROM PUBLIC;

ALTER TABLE hatamoto_history DROP COLUMN IF EXISTS ended_txid;
