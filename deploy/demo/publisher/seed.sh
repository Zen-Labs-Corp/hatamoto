# deploy/demo/publisher/seed.sh - sample content for the publisher demo. Sourced by scripts/demo-seed-kit.sh publisher
# (contract in that script's header); it is not run on its own.
#
# The publication is The Roast Ledger, an invented coffee newsletter: 12 posts (free, members-only and paid, each
# gated one with its cut), 3 podcast episodes and 3 authors. The text is in content.json and the images are drawn
# by seed.py (no files to license). Needs python3 and curl.
#
# How it writes, by what each step needs:
#  - people, posts and episodes: `hatamoto entity create` (with the access level and the cut inside the post body);
#  - bylines and the kit's pages (home, about, start here, recommendations): the REST API with a short-lived key
#    that is revoked at the end, also when a write failed;
#  - categories and the link from a post to its category: the admin forms, as the owner;
#  - the paid tier: the members plugin's own admin route. It needs no payment keys; the pricing page says
#    "Payments are not set up yet." and shows no checkout.
#
# Not seeded, and why:
#  - Publication dates: no way to set one without database access, so every item is dated the day the template is
#    built. They are created oldest first, so the archive keeps the order of content.json.
#  - Menus: the kit's own header and footer menus already hold the same links, and the kit's wins.
#  - Payments, member sign-in mail, the newsletter: they need Stripe or an email provider, and the demo allows no
#    outbound request. Stripe stays unconfigured.
#
# Beyond what the kit grants itself, the popups plugin asks for site.scripts.
KIT_GRANTS="popups:site.scripts"
VERIFY_PATHS=(/ /blog/why-green-coffee-prices-moved-again /blog/what-a-15-kg-roaster-really-costs-to-run /subscribe /podcast /podcast/the-price-of-a-pound /author/tomas-reyes)

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
# DEMO_SITE_NAME is ignored for this kit: the hook sets the publication name.
SITE="The Roast Ledger"
PUB_TAGLINE="Independent coffee roasting, by the numbers"

PUB_DIR=$(dirname "${BASH_SOURCE[0]}")
PUB_CONTENT=${PUB_CONTENT:-$PUB_DIR/content.json}
PUB_PY=$PUB_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the publisher seed needs python3"
[ -r "$PUB_CONTENT" ] || die "no $PUB_CONTENT"
[ -r "$PUB_PY" ] || die "no $PUB_PY"

# The paid post the checks read: a sentence before its cut must show to everyone, one after it must not.
PUB_PAID_PATH=/blog/what-a-15-kg-roaster-really-costs-to-run
PUB_BEFORE_CUT="We assume four roasting days a week"
PUB_AFTER_CUT="Energy comes to about 0.40 per kilo"

# pub_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
pub_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# pub_upload FILE: upload one image through the admin as the owner and print its /media/... URL (nothing on failure).
pub_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=image/png" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# pub_images DIR MAPFILE: draw the images, upload them and write "name<TAB>URL" lines. A template without
# images must not ship, so a failed upload stops the seed.
pub_images() {
  local f b u t n=0
  python3 "$PUB_PY" images "$1" "$PUB_CONTENT" >/dev/null || die "could not draw the images"
  : >"$2"
  for f in "$1"/*.png; do
    b=$(basename "$f"); u=""
    # A busy machine can take longer than the server allows for an upload: try an image up to three times.
    for ((t = 0; t < 3; t++)); do
      u=$(pub_upload "$f")
      case "$u" in /media/*|http*) break ;; esac
    done
    case "$u" in /media/*|http*) printf '%s\t%s\n' "$b" "$u" >>"$2"; n=$((n + 1)) ;; *) die "the image $b was not uploaded" ;; esac
  done
  [ "$n" -eq 19 ] || die "uploaded $n images, expected 19"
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

# pub_write PLAN MAP ENTITIES: the bylines and the kit's pages, through the REST API with a short-lived key,
# revoked at the end whatever happened.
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
  out=$(PUBLISHER_KEY_FILE=$kf python3 "$PUB_PY" apply "$PUB_CONTENT" "$2" "$3" "$BASE" 2>&1)
  rm -f "$kf"
  pub_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in "19 entities written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
}

# pub_check: stop the seed when the publication does not look right, so a broken template is never copied.
pub_check() {
  local h p code
  # The paid post: its start shows, what follows the cut does not.
  h=$(curl -s "$BASE$PUB_PAID_PATH")
  printf '%s' "$h" | grep -qF "$PUB_BEFORE_CUT" || die "the paid post shows nothing before its cut"
  ! printf '%s' "$h" | grep -qF "$PUB_AFTER_CUT" || die "the paid post shows what follows its cut to a visitor"
  # The pricing page: reachable, says payments are not set up, and has nothing to check out with.
  code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/subscribe")
  [ "$code" = 200 ] || die "/subscribe answered $code"
  h=$(curl -s "$BASE/subscribe")
  printf '%s' "$h" | grep -qF "Payments are not set up" || die "/subscribe has no \"not set up\" notice"
  ! printf '%s' "$h" | grep -qiE '<form[^>]*checkout|checkout\.stripe' || die "/subscribe offers a checkout"
  for p in / /blog/why-green-coffee-prices-moved-again /about /start-here /recommendations; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! printf '%s' "$h" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
  done
  echo "paid post gated, pricing page without checkout, page copy checked"
}

seed_content() {
  local work plan map ents kind sch slug name extra id tid n i
  work=$(mktemp -d); plan=$work/plan.tsv; map=$work/media.tsv; ents=$work/entities.tsv

  pub_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=UTC" "tagline=$PUB_TAGLINE"

  pub_images "$work" "$map"
  python3 "$PUB_PY" plan "$PUB_CONTENT" "$map" >"$plan" || die "could not read $PUB_CONTENT"

  # People, then posts and episodes, oldest first. mk reports a failure and goes on: the check below stops the seed.
  # A person is not published through its status (it follows the person's Public field), so it is made without --publish.
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    if [ "$sch" = person ]; then
      "$BIN" entity create --schema person --slug "$slug" --name "$name" --attributes "$extra" --as "$EMAIL" >/dev/null 2>&1 \
        || echo "demo-seed-kit: could not create person $slug" >&2
    else
      mk "$sch" "$slug" "$name" "$extra" >/dev/null
    fi
  done <"$plan"
  pub_entities "$ents"
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    awk -F'\t' -v s="$sch" -v g="$slug" '$3 == s && $4 == g { f = 1 } END { exit !f }' "$ents" || die "$sch $slug was not created"
  done <"$plan"

  # Categories, then each post into its own. The entity form is the one an editor saves, so only the terms change.
  while IFS=$'\t' read -r slug name; do
    pub_form /admin/settings/taxonomies/terms "kind=category" "name=$name" "slug=$slug"
  done <<'TERMS'
markets	Markets
roasting	Roasting
business	Business
TERMS
  n=0
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = T ] || continue
    id=$(awk -F'\t' -v g="$slug" '$3 == "post" && $4 == g { print $1 }' "$ents")
    tid=$(pub_term_id "${extra^}")
    [ -n "$id" ] && [ -n "$tid" ] || die "no id for post $slug or category $extra"
    pub_form "/admin/entities/$id" "name=$name" "slug=$slug" "status=published" "_terms=1" "term=$tid"
    n=$((n + 1))
  done <"$plan"
  [ "$n" -eq 12 ] || die "put $n posts into a category, expected 12"
  # A form that answers 200 may have saved nothing: each post must be listed on its category page.
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = T ] || continue
    curl -s "$BASE/category/$extra" | grep -qF "/blog/$slug" || die "post $slug is not listed in category $extra"
  done <"$plan"

  pub_write "$plan" "$map" "$ents"

  # The members plugin's routes answer a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    pub_bridge members GET /admin/tiers "" | grep -q 'tiers' && break
    sleep 1
  done
  # The free tier is the plugin's own. One paid tier: saving it needs no Stripe key (it is simply not synced).
  pub_bridge members POST /admin/tiers '{"slug":"supporter","name":"Supporter","currency":"USD","monthly":"6","annual":"60","benefits":"Every paid post, the full archive and the members letter."}' >/dev/null
  pub_bridge members GET /admin/tiers "" | grep -qi 'supporter' || die "the paid tier was not made"
  echo "paid tier made (not synced: payments are not set up)"
  echo "note: publication dates are the day of the build; the kit's menus are kept as they are; no payment keys, no mail" >&2

  pub_check
  rm -rf "$work"
}
