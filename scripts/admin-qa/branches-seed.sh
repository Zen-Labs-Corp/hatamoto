#!/usr/bin/env bash
# Seed for branches.mjs: a second editor with a complete profile, who approves what the first editor sends for
# review. The profile is a person entry linked to the user, as the admin's "Complete your profile" step makes it.
# Throwaway QA databases only. Run by run-local.sh when branches.mjs is in the list. Needs psql (in PG_BIN or on PATH).
# Usage: QA_USE_DATABASE_URL=1 DATABASE_URL=... HATAMOTO_BIN=... scripts/admin-qa/branches-seed.sh
set -Eeuo pipefail
: "${DATABASE_URL:?set DATABASE_URL to the QA database}"
. "$(dirname "${BASH_SOURCE[0]}")/qa-env.sh"
qa_guard_database_url
BIN=${HATAMOTO_BIN:-hatamoto}
PSQL=psql
[ -n "${PG_BIN:-}" ] && [ -x "$PG_BIN/psql" ] && PSQL=$PG_BIN/psql
PASS=${QA_PASSWORD:-qa-password-123}
EDITOR2=${QA_EDITOR2_EMAIL:-editor2@qa.test}

printf '%s' "$PASS" | "$BIN" user create --email "$EDITOR2" --name "QA Second Editor" --role editor --password-stdin 2>&1 | tail -1
"$PSQL" "$DATABASE_URL" -v ON_ERROR_STOP=1 -q -v email="$EDITOR2" <<'SQL'
WITH person AS (
  INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, published_at, attributes)
  SELECT gen_random_uuid(), s.id, 'QA Second Editor', 'qa-second-editor', 'published', now(), '{"public": false, "photo": "/media/qa-pixel.png"}'::jsonb
  FROM hatamoto_entity_schemas s WHERE s.slug = 'person'
  RETURNING id)
INSERT INTO hatamoto_user_people (user_id, entity_id)
SELECT u.id, p.id FROM hatamoto_users u, person p WHERE u.email = :'email';
SQL
echo "branches seed: $EDITOR2 is an editor with a complete profile"
