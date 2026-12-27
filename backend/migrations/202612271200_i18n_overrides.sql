-- +goose Up
-- Owner overrides of public core strings (ADR 0018 phase 1): one row per
-- locale tag and string key. string_id is an i18n key: a string ID, or
-- ID:category for one plural form. The server caches the rows and drops
-- any row the catalog does not know.
-- Expand-only: a new table; the previous binary ignores it.
CREATE TABLE IF NOT EXISTS hatamoto_i18n_overrides (
    locale     text NOT NULL CHECK (char_length(locale) BETWEEN 1 AND 35),
    string_id  text NOT NULL CHECK (char_length(string_id) BETWEEN 1 AND 140),
    text       text NOT NULL CHECK (char_length(text) BETWEEN 1 AND 1000),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (locale, string_id)
);

-- +goose Down
DROP TABLE IF EXISTS hatamoto_i18n_overrides;
