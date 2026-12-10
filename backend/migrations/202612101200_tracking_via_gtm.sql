-- +goose Up
-- hatamoto:backfill idempotent
-- The Google Tag Manager row allows only its own host now. A site with it on
-- gets its Google Analytics 4 and Google Ads rows turned on Through Tag Manager
-- (hosts only, no script), so the tags its container runs stay allowed. A row
-- already on keeps loading its own script; a stored id is kept.
UPDATE public.hatamoto_tracking_settings t
SET settings = jsonb_set(t.settings, '{vendors}',
      COALESCE(t.settings->'vendors', '{}'::jsonb) || (
        SELECT COALESCE(jsonb_object_agg(k.key,
                 jsonb_build_object('id', '')
                 || COALESCE(t.settings->'vendors'->k.key, '{}'::jsonb)
                 || jsonb_build_object('enabled', true, 'via_gtm', true)), '{}'::jsonb)
        FROM (VALUES ('ga4'), ('gads')) AS k(key)
        WHERE COALESCE(t.settings #> ARRAY['vendors', k.key, 'enabled'], 'false'::jsonb) <> 'true'::jsonb)),
    updated_at = now()
WHERE t.settings #> '{vendors,gtm,enabled}' = 'true'::jsonb
  AND COALESCE(t.settings #>> '{vendors,gtm,id}', '') <> ''
  AND (COALESCE(t.settings #> '{vendors,ga4,enabled}', 'false'::jsonb) <> 'true'::jsonb
    OR COALESCE(t.settings #> '{vendors,gads,enabled}', 'false'::jsonb) <> 'true'::jsonb);

-- +goose Down
SELECT 1;
