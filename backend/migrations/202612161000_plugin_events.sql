-- Plugin events: a plugin declares events in its manifest and emits them; other plugins
-- subscribe and receive them through a durable queue. The owner can switch a single
-- emitter-to-subscriber link off, and a webhook subscription can ask for personal fields.
-- Everything here is new: the previous binary never reads these tables or the column.

-- +goose Up
CREATE TABLE hatamoto_plugin_events (
    id             uuid PRIMARY KEY,
    emitter        text NOT NULL,
    name           text NOT NULL,
    idem_key       text,
    payload        jsonb NOT NULL,
    payload_public jsonb,
    hop            int NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    -- NULL keys are distinct: an emit without a key is never deduplicated.
    CONSTRAINT hatamoto_plugin_events_key UNIQUE (emitter, name, idem_key)
);
CREATE INDEX hatamoto_plugin_events_created ON hatamoto_plugin_events (created_at);

CREATE TABLE hatamoto_plugin_event_deliveries (
    id              uuid PRIMARY KEY,
    event_id        uuid NOT NULL REFERENCES hatamoto_plugin_events(id) ON DELETE CASCADE,
    subscriber      text NOT NULL,
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'delivered', 'dead', 'skipped')),
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    leased_until    timestamptz,
    error           text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_attempt_at timestamptz,
    finished_at     timestamptz
);
CREATE INDEX hatamoto_plugin_event_deliveries_due
    ON hatamoto_plugin_event_deliveries (next_attempt_at) WHERE status = 'pending';
CREATE INDEX hatamoto_plugin_event_deliveries_sub
    ON hatamoto_plugin_event_deliveries (subscriber, status);
CREATE INDEX hatamoto_plugin_event_deliveries_event
    ON hatamoto_plugin_event_deliveries (event_id);

-- Only switched-off links are stored: a link is on by default and needs no row.
CREATE TABLE hatamoto_plugin_event_links_off (
    emitter    text NOT NULL,
    subscriber text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (emitter, subscriber)
);

ALTER TABLE hatamoto_webhooks ADD COLUMN include_personal boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE hatamoto_webhooks DROP COLUMN IF EXISTS include_personal;
DROP TABLE IF EXISTS hatamoto_plugin_event_links_off;
DROP TABLE IF EXISTS hatamoto_plugin_event_deliveries;
DROP TABLE IF EXISTS hatamoto_plugin_events;
