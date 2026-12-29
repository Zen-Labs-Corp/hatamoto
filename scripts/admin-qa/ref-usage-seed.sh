#!/usr/bin/env bash
# Seed the entry usage index screens: a "QA fact" type with one published entry ("QA Business hours"),
# a "QA facted page" type whose related field points at facts, two published pages and one draft that
# use the fact, and a menu item that links to it. The index is then filled by `hatamoto refs rebuild`
# (the CLI path), so the Used in card reads 4 places: 3 pages (one a draft) and the menu.
# Idempotent: fixed ids and ON CONFLICT DO NOTHING; the rebuild is idempotent too.
# Throwaway QA databases only. Opt-in: run-local.sh calls it when QA_SEED_REFS=1. Needs psql
# (in PG_BIN or on PATH) and HATAMOTO_BIN (the built hatamoto) with DATABASE_URL set.
# Usage: QA_USE_DATABASE_URL=1 DATABASE_URL=... HATAMOTO_BIN=... scripts/admin-qa/ref-usage-seed.sh
set -Eeuo pipefail
: "${DATABASE_URL:?set DATABASE_URL to the QA database}"
: "${HATAMOTO_BIN:?set HATAMOTO_BIN to the built hatamoto}"
. "$(dirname "${BASH_SOURCE[0]}")/qa-env.sh"
qa_guard_database_url
PSQL=psql
[ -n "${PG_BIN:-}" ] && [ -x "$PG_BIN/psql" ] && PSQL=$PG_BIN/psql
"$PSQL" "$DATABASE_URL" -v ON_ERROR_STOP=1 -q <<'SQL'
BEGIN;
INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings) VALUES
  ('a1000000-0000-4000-8000-000000000001', 'QA fact', 'qa-fact',
   '{"type":"object","properties":{"text":{"type":"string","title":"Text"}}}', '{"url_pattern":"/qa-facts/{slug}"}'),
  ('a1000000-0000-4000-8000-000000000002', 'QA facted page', 'qa-facted-page',
   '{"type":"object","properties":{"related":{"type":"array","title":"Related facts","items":{"type":"string"},"x-entity-schema":"qa-fact"}}}', '{"url_pattern":"/qa-facted/{slug}"}')
ON CONFLICT (id) DO NOTHING;

INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, attributes, published_at) VALUES
  ('a2000000-0000-4000-8000-000000000001', 'a1000000-0000-4000-8000-000000000001', 'QA Business hours', 'qa-business-hours', 'published', '{"text":"Mon-Fri 9-5"}', now()),
  ('a2000000-0000-4000-8000-000000000002', 'a1000000-0000-4000-8000-000000000002', 'QA Contact page', 'qa-contact', 'published', '{"related":["a2000000-0000-4000-8000-000000000001"]}', now()),
  ('a2000000-0000-4000-8000-000000000003', 'a1000000-0000-4000-8000-000000000002', 'QA Hours page', 'qa-hours', 'published', '{"related":["a2000000-0000-4000-8000-000000000001"]}', now()),
  ('a2000000-0000-4000-8000-000000000004', 'a1000000-0000-4000-8000-000000000002', 'QA Draft page', 'qa-draft', 'draft', '{"related":["a2000000-0000-4000-8000-000000000001"]}', NULL)
ON CONFLICT (id) DO NOTHING;

INSERT INTO hatamoto_menus (id, name, slug, location) VALUES
  ('a3000000-0000-4000-8000-000000000001', 'QA facts menu', 'qa-facts-menu', NULL)
ON CONFLICT (id) DO NOTHING;
INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, entity_id, "position") VALUES
  ('a4000000-0000-4000-8000-000000000001', 'a3000000-0000-4000-8000-000000000001', 'Opening hours', 'entity', 'a2000000-0000-4000-8000-000000000001', 0)
ON CONFLICT (id) DO NOTHING;
COMMIT;
SQL
"$HATAMOTO_BIN" refs rebuild
echo "ref-usage-seed: QA Business hours is used by 3 pages (one draft) and 1 menu item"
