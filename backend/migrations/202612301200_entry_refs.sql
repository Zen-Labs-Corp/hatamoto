-- +goose Up
-- Where each entry is used: reference attributes, menu items, theme settings fields.
-- Derived data, rebuilt by `hatamoto refs rebuild` and the entry_refs_rebuild job; never exported.
-- Expand-only: the previous binary ignores the table (it goes stale and the next rebuild repairs it).
-- No FK on target_entity_id: rows outlive a deleted target (purge, restore).
CREATE TABLE IF NOT EXISTS hatamoto_entry_refs (
  user_kind        text NOT NULL,
  user_id          text NOT NULL,
  field_path       text NOT NULL,
  locale           text NOT NULL DEFAULT '',
  target_entity_id uuid NOT NULL,
  user_entity_id   uuid NULL REFERENCES hatamoto_entities(id) ON DELETE CASCADE,
  created_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_kind, user_id, field_path, target_entity_id)
);
CREATE INDEX IF NOT EXISTS hatamoto_entry_refs_target_idx ON hatamoto_entry_refs (target_entity_id);
CREATE INDEX IF NOT EXISTS hatamoto_entry_refs_user_entity_idx ON hatamoto_entry_refs (user_entity_id) WHERE user_entity_id IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS hatamoto_entry_refs;
