-- hatamoto:contract unused-since v1.0
-- Only widens hatamoto_packages_kind_check to add 'language-pack'. No binary of
-- v1.x writes such a row, and every reader filters by kind, so the previous
-- binary keeps working and ignores a language-pack row. The rollback floor is
-- unchanged.

-- +goose Up
ALTER TABLE public.hatamoto_packages DROP CONSTRAINT IF EXISTS hatamoto_packages_kind_check;
ALTER TABLE public.hatamoto_packages ADD CONSTRAINT hatamoto_packages_kind_check
    CHECK (kind IN ('plugin', 'theme', 'language-pack'));
-- +goose Down
DELETE FROM public.hatamoto_packages WHERE kind = 'language-pack';
ALTER TABLE public.hatamoto_packages DROP CONSTRAINT IF EXISTS hatamoto_packages_kind_check;
ALTER TABLE public.hatamoto_packages ADD CONSTRAINT hatamoto_packages_kind_check
    CHECK (kind IN ('plugin', 'theme'));
