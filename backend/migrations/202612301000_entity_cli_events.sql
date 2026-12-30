-- Entity events queued by processes that have no plugin host (the CLI). The
-- writer adds one row in the same transaction as the change; a running server
-- claims each row once (consumed_at), loads the entity and emits the event
-- through its own sink, so plugins and webhooks see a CLI change like an admin
-- change. No foreign key: an entity deleted before the claim is skipped.

-- +goose Up
CREATE TABLE hatamoto_entity_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    entity_id   uuid NOT NULL,
    kind        text NOT NULL,
    prev_status text NOT NULL DEFAULT '',
    actor       text NOT NULL DEFAULT '',
    at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    consumed_at timestamptz
);
-- The claim scan: unconsumed rows in id order.
CREATE INDEX hatamoto_entity_events_pending_idx ON hatamoto_entity_events (id) WHERE consumed_at IS NULL;
-- Pruning.
CREATE INDEX hatamoto_entity_events_at_idx ON hatamoto_entity_events (at);

-- +goose Down
DROP TABLE hatamoto_entity_events;
