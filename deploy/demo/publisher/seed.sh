# deploy/demo/publisher/seed.sh - sample content for the publisher demo. Sourced by scripts/demo-seed-kit.sh publisher
# (contract in that script's header); it is not run on its own.
#
# The publication is The Roast Ledger, an invented coffee newsletter. The content is site/seed.json and site/media/,
# the publisher site type of the themes repository, vendored here (site.pin names the commit, check-site-sync.sh
# compares the copy with it). The hook applies the seed the way that repository's seed script does, but on top of the
# site the kit made: the kit's pages are updated in place and its plugin blocks stay. Needs python3, curl and psql.
#
# How it writes, by what each step needs:
#  - people (the seed's owner too, as an ordinary person), posts and episodes: `hatamoto entity create`, with the
#    access level and the cut inside the post body;
#  - the bylines, the kit's pages (merged with the seed's) and the photo credits on the About page: the REST API
#    with a short-lived key that is revoked at the end, also when a write failed;
#  - the site name and tagline, categories and the link from a post to its category: the admin forms, as the owner;
#  - the paid tier: the members plugin's own admin route. It needs no payment keys; the pricing page says
#    "Payments are not set up yet." and shows no checkout;
#  - what no route offers: publication dates, the header button, the theme's settings and the menus. One psql
#    transaction, run last (seed.py sql), with the statements of the themes repository's seed script.
#
# Not seeded, and why:
#  - Payments, member sign-in mail, the newsletter: they need Stripe or an email provider, and the demo allows no
#    outbound request. Stripe stays unconfigured.
#  - The brand colour: the setup wizard is done by then, and the theme's own default is the seed's colour.
#
# Beyond what the kit grants itself, the popups plugin asks for site.scripts.
KIT_GRANTS="popups:site.scripts"

PUB_DIR=$(dirname "${BASH_SOURCE[0]}")
PUB_SEED=${PUB_SEED:-$PUB_DIR/site/seed.json}
PUB_PY=$PUB_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the publisher seed needs python3"
command -v "${PSQL:-psql}" >/dev/null 2>&1 \
  || die "the publisher seed needs psql (the PostgreSQL client) to date the posts and write the menus, theme settings and header button: install it or set PSQL"
[ -r "$PUB_SEED" ] && [ -r "$PUB_PY" ] || die "no $PUB_SEED or $PUB_PY"

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
# DEMO_SITE_NAME is ignored for this kit: the hook sets the publication name.
SITE=$(python3 "$PUB_PY" get "$PUB_SEED" site.name) || die "cannot read $PUB_SEED"
PUB_TAGLINE=$(python3 "$PUB_PY" get "$PUB_SEED" site.tagline) || die "cannot read the tagline of $PUB_SEED"
mapfile -t VERIFY_PATHS < <(python3 "$PUB_PY" paths "$PUB_SEED")
[ "${VERIFY_PATHS[0]:-}" = / ] || die "no verify paths from $PUB_SEED"

# pub_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
pub_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# pub_upload FILE MIME: upload one image through the admin as the owner and print its /media/... URL (nothing on failure).
pub_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=$2" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# pub_images MAPFILE: upload the seed's images and write "name<TAB>URL" lines. A template without images must not
# ship, so a failed upload stops the seed.
pub_images() {
  local name file mime u t n=0 want
  want=$(python3 "$PUB_PY" get "$PUB_SEED" '#media') || die "cannot count the images of $PUB_SEED"
  python3 "$PUB_PY" media "$PUB_SEED" >"$1.list" || die "cannot list the images of $PUB_SEED"
  : >"$1"
  while IFS=$'\t' read -r name file mime; do
    u=""
    # A busy machine can take longer than the server allows for an upload: try an image up to three times.
    for ((t = 0; t < 3; t++)); do
      u=$(pub_upload "$file" "$mime")
      case "$u" in /media/*|http*) break ;; esac
    done
    case "$u" in /media/*|http*) printf '%s\t%s\n' "$name" "$u" >>"$1"; n=$((n + 1)) ;; *) die "the image $name was not uploaded" ;; esac
  done <"$1.list"
  [ "$n" -eq "$want" ] || die "uploaded $n images, expected $want"
  echo "images uploaded: $n"
}

# pub_bridge PLUGIN METHOD PATH JSON: one call to a plugin's own admin route, as its admin screen makes it.
pub_bridge() {
  local body=${4//\"/\\\"}
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -H 'Content-Type: application/json' \
    --data "{\"op\":\"route\",\"method\":\"$2\",\"path\":\"$3\",\"body\":\"$body\"}" "$BASE/admin/plugins/$1/bridge"
}

# pub_revoke_key ID: revoke the API key the writes used, so the template keeps none that works. The key list
# must show the key as revoked afterwards; if it does not, this fails and the seed stops (a failed seed keeps the old
# template, a template with a live owner key must never be copied).
pub_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}

# pub_entities FILE: the owner's view of every entity the seed touches (id, status, schema, slug, name per line).
pub_entities() {
  local s
  : >"$1"
  for s in person post episode page; do "$BIN" entity list --schema "$s" --limit 200 2>/dev/null >>"$1"; done
}

# pub_term_id NAME: the id of a category, from the taxonomy screen.
pub_term_id() {
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/taxonomies" | grep -oE "terms/[0-9a-f-]{36}\">$1<" | head -1 | grep -oE '[0-9a-f-]{36}'
}

# pub_write PLAN MAP ENTITIES: the bylines, the kit's pages and the photo credits, through the REST API with a
# short-lived key, revoked at the end whatever happened.
pub_write() {
  local kf made kid out
  kf=$(mktemp -u)
  # The key id comes from the success line, or from the error that says the key was created but the file was not
  # written. No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported: check Settings, API keys for a demo-seed key (${made:0:200})"
    pub_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(PUBLISHER_KEY_FILE=$kf python3 "$PUB_PY" apply "$PUB_SEED" "$2" "$3" "$BASE" 2>&1)
  rm -f "$kf"
  pub_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in *" entities written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
}

# pub_sql: seed.py sql on DATABASE_URL (the strict shape demo-seed-kit.sh checked), the password in the environment
# and not in the arguments, which any local user can read from the process list. One psql process, one transaction.
pub_sql() {
  local rest=${DATABASE_URL#*://} cred hostport db user pass port e
  cred=${rest%%@*}; rest=${rest#*@}; hostport=${rest%%/*}; db=${rest#*/}
  user=${cred%%:*}; pass=""; [ "$cred" = "$user" ] || pass=${cred#*:}
  pass=$(printf '%b' "${pass//%/\\x}")
  case "$hostport" in
    \[*\]*) port=${hostport##*]}; hostport=${hostport%"$port"}; hostport=${hostport#[}; hostport=${hostport%]}; port=${port#:} ;;
    *:*) port=${hostport##*:}; hostport=${hostport%:*} ;;
    *) port="" ;;
  esac
  e=(PGPASSWORD="$pass" PGHOST="$hostport" PGUSER="$user" PGDATABASE="${db%%\?*}" PSQL="${PSQL:-psql}")
  [ -z "$port" ] || e+=(PGPORT="$port")
  [[ $db != *sslmode=* ]] || e+=(PGSSLMODE="${db##*sslmode=}")
  env "${e[@]}" python3 "$PUB_PY" sql "$PUB_SEED" || die "the psql step failed (one transaction: none of its writes were kept)"
}

# pub_check: stop the seed when the publication does not look right, so a broken template is never copied.
pub_check() {
  local h p code path before after chk
  # Every gated post: the text before its cut shows to a visitor, the text after it does not.
  chk=$(python3 "$PUB_PY" check "$PUB_SEED") || die "cannot derive the gated-post checks from $PUB_SEED"
  [ -n "$chk" ] || die "no gated post to check in $PUB_SEED"
  while IFS=$'\t' read -r path before after; do
    h=$(curl -s "$BASE$path")
    printf '%s' "$h" | grep -qF "$before" || die "$path shows nothing before its cut"
    ! printf '%s' "$h" | grep -qF "$after" || die "$path shows what follows its cut to a visitor"
  done <<<"$chk"
  # The pricing page: reachable, says payments are not set up, and has nothing to check out with.
  h=$(curl -s "$BASE/subscribe")
  printf '%s' "$h" | grep -qF "Payments are not set up" || die "/subscribe has no \"not set up\" notice"
  ! printf '%s' "$h" | grep -qiE '<form[^>]*checkout|checkout\.stripe' || die "/subscribe offers a checkout"
  for p in "${VERIFY_PATHS[@]}"; do
    code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE$p")
    [ "$code" = 200 ] || die "$p answered $code"
  done
  # The photo credits are what the CC BY and BY-SA licences ask for: /about must show them all.
  chk=$(python3 "$PUB_PY" credits "$PUB_SEED") || die "cannot read the photo credits of $PUB_SEED"
  [ -n "$chk" ] || die "no photo credits in $PUB_SEED"
  h=$(curl -s "$BASE/about" | python3 -c 'import html, sys; sys.stdout.write(html.unescape(sys.stdin.read()))')
  printf '%s' "$h" | grep -qF "Photo credits" || die "/about shows no photo credits"
  while IFS= read -r before; do
    printf '%s' "$h" | grep -qF "$before" || die "/about does not credit $before"
  done <<<"$chk"
  for p in / /about /start-here /recommendations /authors "${VERIFY_PATHS[2]}"; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! printf '%s' "$h" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
    [ "$p" != / ] || ! printf '%s' "$h" | grep -q 'No posts yet' || die "the home page lists no posts"
  done
  echo "gated posts checked, pricing page without checkout, page copy checked"
}

seed_content() {
  local work plan map ents kind sch slug name extra id tid n i want
  declare -A cname=()
  work=$(mktemp -d); plan=$work/plan.tsv; map=$work/media.tsv; ents=$work/entities.tsv

  pub_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=UTC" "tagline=$PUB_TAGLINE"

  pub_images "$map"
  python3 "$PUB_PY" plan "$PUB_SEED" "$map" >"$plan" || die "could not read $PUB_SEED"

  # The kit made most pages: only a page it does not have is created. People, posts and episodes follow in the seed's
  # order. mk reports a failure and goes on: the check below stops the seed. A person is not published through its
  # status (it follows the person's Public field), so it is made without --publish.
  "$BIN" entity list --schema page --limit 200 2>/dev/null >"$work/pages.tsv"
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    case "$sch" in
      person)
        "$BIN" entity create --schema person --slug "$slug" --name "$name" --attributes "$extra" --as "$EMAIL" >/dev/null 2>&1 \
          || echo "demo-seed-kit: could not create person $slug" >&2 ;;
      page)
        awk -F'\t' -v g="$slug" '$4 == g { f = 1 } END { exit !f }' "$work/pages.tsv" || mk page "$slug" "$name" "$extra" >/dev/null ;;
      *) mk "$sch" "$slug" "$name" "$extra" >/dev/null ;;
    esac
  done <"$plan"
  pub_entities "$ents"
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    awk -F'\t' -v s="$sch" -v g="$slug" '$3 == s && $4 == g { f = 1 } END { exit !f }' "$ents" || die "$sch $slug was not created"
  done <"$plan"

  # Categories, then each post into its own. The entity form is the one an editor saves, so only the terms change.
  while IFS=$'\t' read -r kind slug name extra; do
    [ "$kind" = C ] || continue
    cname[$slug]=$name
    pub_form /admin/settings/taxonomies/terms "kind=category" "name=$name" "slug=$slug"
  done <"$plan"
  n=0; want=0
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = T ] || continue
    want=$((want + 1))
    id=$(awk -F'\t' -v g="$slug" '$3 == "post" && $4 == g { print $1 }' "$ents")
    tid=$(pub_term_id "${cname[$extra]}")
    [ -n "$id" ] && [ -n "$tid" ] || die "no id for post $slug or category $extra"
    pub_form "/admin/entities/$id" "name=$name" "slug=$slug" "status=published" "_terms=1" "term=$tid"
    n=$((n + 1))
  done <"$plan"
  [ "$n" -eq "$want" ] || die "put $n posts into a category, expected $want"
  # A form that answers 200 may have saved nothing: each post must be listed on its category page.
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = T ] || continue
    curl -s "$BASE/category/$extra" | grep -qF "/blog/$slug" || die "post $slug is not listed in category $extra"
  done <"$plan"

  pub_write "$plan" "$map" "$ents"
  # The psql step runs once, after every other client of the database is done (the role has few connections).
  pub_sql

  # The members plugin's routes answer a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    pub_bridge members GET /admin/tiers "" | grep -q 'tiers' && break
    sleep 1
  done
  # The free tier is the plugin's own. One paid tier: saving it needs no Stripe key (it is simply not synced).
  pub_bridge members POST /admin/tiers '{"slug":"supporter","name":"Supporter","currency":"USD","monthly":"6","annual":"60","benefits":"Every paid post, the full archive and the members letter."}' >/dev/null
  pub_bridge members GET /admin/tiers "" | grep -qi 'supporter' || die "the paid tier was not made"
  echo "paid tier made (not synced: payments are not set up)"
  echo "note: no payment keys, no mail; the brand colour is the theme's own default" >&2

  pub_check
  rm -rf "$work"
}
