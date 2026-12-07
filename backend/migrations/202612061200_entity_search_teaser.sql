-- Site search indexes only what a reader without access can see.
--
-- An entry can require access (attributes.access). Its body past the cut marker
-- must not be findable through site search, or a search for a word in the paid
-- part would reveal that the word is in the entry. The content term of the
-- search vector is now:
--   * the whole content when access is absent, null, "public" or an object
--     whose level is "public" (every public entry keeps its vector unchanged);
--   * the content before the first cut marker when the entry is gated and has
--     one (the marker is `<hr class="hm-cut">`, the same pattern as
--     entity.AccessOf's cut, a test keeps both equal);
--   * nothing when the entry is gated and has no cut. The word-budget teaser
--     shown for such an entry is display only and is not indexed; the excerpt
--     keeps its own term.
-- Any other access value is gated, like entity.AccessOf reads it.
--
-- The column is dropped and added again with the same name, type and index, in
-- this one transaction, as the previous search migration did. All entity rows
-- and the index are rebuilt: the cost grows with the table.
--
-- hatamoto:contract unused-since v1.4
-- search_vector keeps its name, type and index. The previous release's binary
-- only reads it with websearch_to_tsquery('simple', ...), which keeps working;
-- it never writes the column (generated).

-- +goose Up
ALTER TABLE hatamoto_entities DROP COLUMN search_vector;

ALTER TABLE hatamoto_entities
    ADD COLUMN search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', public.hatamoto_search_text(left(coalesce(name, ''), 1000), false)), 'A') ||
        setweight(to_tsvector('simple', public.hatamoto_search_text(left(coalesce(attributes->>'excerpt', ''), 5000), false)), 'B') ||
        setweight(to_tsvector('simple', public.hatamoto_search_text(left(
            CASE
                WHEN attributes->'access' IS NULL
                  OR attributes->'access' = 'null'::jsonb
                  OR attributes->'access' = '"public"'::jsonb
                  OR (jsonb_typeof(attributes->'access') = 'object' AND attributes->'access'->'level' = '"public"'::jsonb)
                    THEN coalesce(attributes->>'content', '')
                WHEN coalesce(attributes->>'content', '') ~ '<hr class="hm-cut"\s*/?>'
                    THEN coalesce(substring(attributes->>'content' from '^(.*?)<hr class="hm-cut"\s*/?>'), '')
                ELSE ''
            END, 200000), true)), 'C')
    ) STORED;

CREATE INDEX idx_hatamoto_entities_search ON hatamoto_entities USING gin (search_vector);

-- +goose Down
ALTER TABLE hatamoto_entities DROP COLUMN IF EXISTS search_vector;
ALTER TABLE hatamoto_entities
    ADD COLUMN search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', public.hatamoto_search_text(left(coalesce(name, ''), 1000), false)), 'A') ||
        setweight(to_tsvector('simple', public.hatamoto_search_text(left(coalesce(attributes->>'excerpt', ''), 5000), false)), 'B') ||
        setweight(to_tsvector('simple', public.hatamoto_search_text(left(coalesce(attributes->>'content', ''), 200000), true)), 'C')
    ) STORED;
CREATE INDEX idx_hatamoto_entities_search ON hatamoto_entities USING gin (search_vector);
