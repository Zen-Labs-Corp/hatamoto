#!/usr/bin/env bash
# demo-seed-kit.sh <kit> - seed a kit demo's TEMPLATE database that a Hatamoto server is serving: the
# owner, the profile, an empty site, `hatamoto kit apply <kit>`, then the kit's sample content from
# deploy/demo/<kit>/seed.sh (DEMO_SEED_HOOK overrides the path). Run it once to build the template the
# hourly reset copies (deploy/demo/reset.sh). The blog demo has its own script, demo-seed.sh.
#
# Needs a running `hatamoto serve` on the template database with HATAMOTO_DEMO off and
# HATAMOTO_ADMIN_PATH=/admin, the registry reachable (kit apply installs the kit's plugins from it),
# and PUBLIC_BASE_URL set to the demo's address (kits that turn comments on need it).
#
# Hook contract. The hook is sourced; before that this script sets KIT_GRANTS="" and VERIFY_PATHS=(/).
# The hook may set:
#   KIT_GRANTS     value of `kit apply --grant` (<plugin>:<permission>, comma separated)
#   VERIFY_PATHS   paths that must answer 200 when the seed is done; the first is polled while plugins load
#   seed_content   a function that adds the sample content
# Inside seed_content the hook may use BIN BASE EMAIL PASS jar NAV and the helpers mk form post token
# signin csrf settings_set (as in demo-seed.sh). It prints `note: ...` for anything it skips.
# settings_set PLUGIN key=value...: `hatamoto plugin settings set`, tried for up to 3 minutes because a plugin
# answers its first page before the settings call can see it (the plugins compile one after the other, and a busy
# machine is slower). Returns 1 with the last error in SETTINGS_ERR; the caller dies with it (it may hold a value).
#
# Environment: DATABASE_URL (local host only), HATAMOTO_DEMO_LOGIN_EMAIL, HATAMOTO_DEMO_LOGIN_PASSWORD
# (at least 12 characters), PUBLIC_BASE_URL, BASE (default http://127.0.0.1:8090), HATAMOTO_BIN
# (default "hatamoto"), DEMO_SITE_NAME (default "Hatamoto demo").
# Usage: DATABASE_URL=... HATAMOTO_DEMO_LOGIN_EMAIL=... HATAMOTO_DEMO_LOGIN_PASSWORD=... PUBLIC_BASE_URL=... scripts/demo-seed-kit.sh hn
set -u
BIN=${HATAMOTO_BIN:-hatamoto}
BASE=${BASE:-http://127.0.0.1:8090}
SITE=${DEMO_SITE_NAME:-Hatamoto demo}
die() { echo "demo-seed-kit: $*" >&2; exit 2; }
KIT=${1:-}
[ -n "$KIT" ] || die "usage: demo-seed-kit.sh <kit>"
[[ $KIT =~ ^[a-z][a-z0-9-]{0,40}$ ]] || die "bad kit name '$KIT'"
HOOK=${DEMO_SEED_HOOK:-$(cd "$(dirname "$0")/.." && pwd)/deploy/demo/$KIT/seed.sh}
[ -r "$HOOK" ] || die "no seed hook $HOOK"
[ "${HATAMOTO_REGISTRY_URL:-}" != off ] || die "kit apply needs the registry (HATAMOTO_REGISTRY_URL is off)"
[ -n "${PUBLIC_BASE_URL:-}" ] || die "set PUBLIC_BASE_URL to the demo's address"
: "${DATABASE_URL:?set DATABASE_URL to the template database}"
: "${HATAMOTO_DEMO_LOGIN_EMAIL:?set HATAMOTO_DEMO_LOGIN_EMAIL}"
: "${HATAMOTO_DEMO_LOGIN_PASSWORD:?set HATAMOTO_DEMO_LOGIN_PASSWORD}"
[ "${#HATAMOTO_DEMO_LOGIN_PASSWORD}" -ge 12 ] || die "HATAMOTO_DEMO_LOGIN_PASSWORD must be at least 12 characters"
EMAIL=$HATAMOTO_DEMO_LOGIN_EMAIL
PASS=$HATAMOTO_DEMO_LOGIN_PASSWORD

# The seed adds an owner with a public password: only ever to a database on this machine.
# This accepts one strict shape only and does not parse: user[:password]@host[:port]/database with an
# optional single ?sslmode=. The user is plain characters, the password has no @ / ? # or whitespace, so
# no URL parser can read another host out of it, and no query key (host, service, ...) is allowed.
re='^postgres(ql)?://[A-Za-z0-9_.-]+(:[^@/?#[:space:]]*)?@(127\.0\.0\.1|localhost|\[::1\])(:[0-9]{1,5})?/[A-Za-z0-9_]+(\?sslmode=(disable|allow|prefer|require))?$'
[[ $DATABASE_URL =~ $re ]] \
  || die "refusing to seed: DATABASE_URL must be postgres://USER[:PASSWORD]@127.0.0.1|localhost|[::1][:PORT]/DB[?sslmode=MODE] (percent-encode @ / ? # in the password)"
# An explicit host wins over these, but nothing may redirect the connection: the children never see them.
unset PGHOST PGHOSTADDR
[[ $BASE =~ ^http://(127\.0\.0\.1|localhost|\[::1\])(:[0-9]+)?(/|$) ]] \
  || die "BASE must be a local address (http://127.0.0.1:PORT), got $BASE"
command -v "$BIN" >/dev/null 2>&1 || [ -x "$BIN" ] || die "hatamoto binary not found ($BIN); set HATAMOTO_BIN"
curl -fsS -o /dev/null "$BASE/health" || die "no Hatamoto server answers at $BASE/health; start one on this database first"
# The admin serves documents only to what a browser navigation sends, and a token that lives in the page, not in a cookie.
NAV=(-H 'Sec-Fetch-Site: same-origin' -H 'Sec-Fetch-Mode: navigate' -H 'Sec-Fetch-Dest: document')
# A fresh site sends the sign-in page on to the setup wizard, hence -L.
[ "$(curl -sL -o /dev/null -w '%{http_code}' "${NAV[@]}" "$BASE/admin/login")" = 200 ] \
  || die "$BASE/admin/login is not 200: run the server with HATAMOTO_ADMIN_PATH=/admin and HATAMOTO_DEMO off"

KIT_GRANTS=""; VERIFY_PATHS=(/); seed_content() { :; }
# shellcheck source=/dev/null
. "$HOOK"

out=$(mktemp); jar=$(mktemp); png=$(mktemp --suffix=.png); trap 'rm -f "$out" "$jar" "$png"' EXIT
# An existing owner means this database was seeded already: stop, do not duplicate.
if printf '%s' "$PASS" | "$BIN" user create --email "$EMAIL" --name "Demo Owner" --role owner --password-stdin >/dev/null 2>"$out"; then
  echo "owner created: $EMAIL"
else
  cat "$out" >&2
  die "could not create the owner (is the database already seeded?)"
fi

# settings_set PLUGIN key=value...: see the header.
SETTINGS_ERR=""
settings_set() {
  local i
  for ((i = 0; i < ${SETTINGS_TRIES:-60}; i++)); do
    SETTINGS_ERR=$("$BIN" plugin settings set "$@" 2>&1 >/dev/null) && return 0
    sleep 3
  done
  return 1
}

# token PATH: GET a navigated admin page with the jar (it keeps hm_pre, then the session) and print its csrf meta token.
token() { curl -fsL "${NAV[@]}" -b "$jar" -c "$jar" "$BASE$1" | sed -n 's/.*<meta name="csrf-token" content="\([^"]*\)".*/\1/p' | head -1; }
# csrf: the token the next POST carries, read once per sign-in state (the sign-in screens are rate limited, so not per POST).
T=""
csrf() { printf '%s' "$T"; }
# signin EMAIL: a fresh browser signs in; the token comes from the sign-in page before, from the admin after (the session's).
signin() { : >"$jar"; T=$(token /admin/login); form /admin/login "email=$1" "password=$PASS" >/dev/null; T=$(token /admin); }
post() { local p=$1; shift; curl -s -o /dev/null -w "$p %{http_code}\n" -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" "$@" "$BASE$p"; }
form() { local p=$1; shift; local a=(); for kv in "$@"; do a+=(--data-urlencode "$kv"); done; curl -s -o /dev/null -w "$p %{http_code}\n" -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" --data-urlencode "_csrf=$(csrf)" "${a[@]}" "$BASE$p"; }
mk() { # mk SCHEMA SLUG NAME JSON
  "$BIN" entity create --schema "$1" --slug "$2" --name "$3" --attributes "$4" --publish --as "$EMAIL" >/dev/null 2>&1 \
    && echo "created $1 $2" || echo "demo-seed-kit: could not create $1 $2" >&2
}
printf 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==' | base64 -d > "$png"

# Sign in and complete the owner's profile: the admin sends anyone without a
# name and photo to "Complete your profile" and would hide every other screen.
signin "$EMAIL"
post /admin/media/upload -F "file=@$png;filename=demo-pixel.png;type=image/png" >/dev/null
photo=$(curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/media" | grep -oE '(src|href)="[^"]*demo-pixel[^"]*"' | head -1 | cut -d'"' -f2)
code=$(curl -s -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" --data-urlencode "_csrf=$(csrf)" \
  --data-urlencode "name=Demo Owner" --data-urlencode "photo=${photo:-/media/demo-pixel.png}" --data-urlencode "public=false" "$BASE/admin/profile/complete")
[ "$code" = 303 ] || die "completing the profile failed ($code): is HATAMOTO_DEMO_LOGIN_* the owner just created?"

# The wizard with no starter content: the kit brings its own.
form /admin/setup/site "name=$SITE" "url=" "language=en" "timezone=UTC"
form /admin/setup/content "content=empty"

# The kit. A dry run first: a --grant entry that matches nothing must fail the seed, not vanish.
args=(kit apply "$KIT" --accept-comment-warnings --activate-theme --homepage)
[ -n "$KIT_GRANTS" ] && args+=(--grant "$KIT_GRANTS")
"$BIN" "${args[@]}" --dry-run >"$out" 2>&1 || die "kit dry run failed: $(tail -n 8 "$out")"
if grep -q 'ignored' "$out"; then die "a KIT_GRANTS entry is unknown: $(grep 'ignored' "$out")"; fi
"$BIN" "${args[@]}" || die "kit apply failed"
# Plugins load within seconds of the apply: poll the first path for up to 30 s.
curl -fs -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused --retry-all-errors "$BASE${VERIFY_PATHS[0]}"

seed_content

# Verify the result: the pages answer.
for p in "${VERIFY_PATHS[@]}"; do
  s=$(curl -s -o /dev/null -w '%{http_code}' "$BASE$p"); echo "GET $p $s"
  [ "$s" = 200 ] || die "$p answered $s"
done
echo "verify: ${#VERIFY_PATHS[@]}/${#VERIFY_PATHS[@]} paths 200"
echo "demo-seed-kit: done. Sign in at $BASE/admin/login as $EMAIL"
