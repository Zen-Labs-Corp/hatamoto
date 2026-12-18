# deploy/demo/restaurant/seed.sh - sample content for the restaurant demo. Sourced by scripts/demo-seed-kit.sh restaurant
# (contract in that script's header); it is not run on its own.
#
# The restaurant is Sumi Table, an invented charcoal-cooking restaurant: 3 menus (about 25 dishes with diets and
# allergens), 2 experiences, 2 private rooms, 14 tables in 5 areas, lunch and dinner sittings, a deposit rule for
# parties of six or more, one closed date, 6 phone bookings on the next open days, and one gift card. The text is in
# content.json and the images are drawn by seed.py (no files to license). Needs python3 and curl.
#
# How it writes, by what each step needs:
#  - the venue's settings: `hatamoto plugin settings set`;
#  - menus, experiences and private rooms: `hatamoto entity create`;
#  - the text of the kit's pages: the REST API with a short-lived key that is revoked at the end, also when a write
#    failed. Only the placeholder text is replaced; every plugin block of the kit stays;
#  - areas, tables, sittings, experiences, the payment rule, the closed date, bookings and the gift card: the
#    table-booking plugin's own admin routes, through the admin's plugin bridge, as its Setup and Today screens call them.
#
# Stripe is in test mode only. The two Stripe settings hold placeholder values in test format, made at run time (never
# a literal key in a file): they switch on the test-mode notice and the pay step. The demo mode turns the plugin's
# outbound requests off, so "Pay" ends in the plugin's own message: no charge. A table for fewer than six guests is
# free and books end to end.
#
# Not seeded, and why:
#  - Card payment, deposits and gift card purchases: they need Stripe, and the demo allows no outbound request.
#  - Booking, reminder and gift card mail: no email leaves the demo.
#  - Private dining enquiries: the public form needs a one-use token and sends mail; visitors can send one.
#
# The kit grants every permission of its own plugins itself.
KIT_GRANTS=""
VERIFY_PATHS=(/ /menu /reserve /experiences /private-dining /gift-cards /visit /allergens /menu/dinner /experiences/omakase-evening /private-dining/garden-room)

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
SITE="Sumi Table"
RESTAURANT_TAGLINE="Charcoal cooking and small plates"
RESTAURANT_TZ=Europe/Berlin
RESTAURANT_BRIDGE=/admin/plugins/table-booking/bridge

RESTAURANT_DIR=$(dirname "${BASH_SOURCE[0]}")
RESTAURANT_CONTENT=${RESTAURANT_CONTENT:-$RESTAURANT_DIR/content.json}
RESTAURANT_PY=$RESTAURANT_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the restaurant seed needs python3"
[ -r "$RESTAURANT_CONTENT" ] || die "no $RESTAURANT_CONTENT"
[ -r "$RESTAURANT_PY" ] || die "no $RESTAURANT_PY"

# rst_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
rst_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# rst_upload FILE: upload one image through the admin as the owner and print its /media/... URL (nothing on failure).
rst_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=image/png" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# rst_images DIR MAPFILE: draw the images, upload them and write "name<TAB>URL" lines. A template without
# images must not ship, so a failed upload stops the seed.
rst_images() {
  local f b u t n=0 want
  python3 "$RESTAURANT_PY" images "$1" "$RESTAURANT_CONTENT" >/dev/null || die "could not draw the images"
  want=$(python3 -c 'import json, sys; print(len(json.load(open(sys.argv[1]))["media"]))' "$RESTAURANT_CONTENT")
  : >"$2"
  for f in "$1"/*.png; do
    b=$(basename "$f"); u=""
    # A busy machine can take longer than the server allows for an upload: try an image up to three times.
    for ((t = 0; t < 3; t++)); do
      u=$(rst_upload "$f")
      case "$u" in /media/*|http*) break ;; esac
    done
    case "$u" in /media/*|http*) printf '%s\t%s\n' "$b" "$u" >>"$2"; n=$((n + 1)) ;; *) die "the image $b was not uploaded" ;; esac
  done
  [ "$n" -eq "$want" ] || die "uploaded $n images, expected $want"
  echo "images uploaded: $n"
}

# rst_bridge METHOD PATH [JSON [QUERY-JSON]]: one call to a class-booking admin route, as its desk screen makes it.
# The envelope always answers 200; the plugin's own answer is inside it. A rate-limited call is made once more.
rst_bridge() {
  local env out i
  env=$(python3 "$RESTAURANT_PY" bridge "$1" "$2" "${3:-}" "${4:-}") || return 1
  for ((i = 0; i < 2; i++)); do
    out=$(curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -H 'Content-Type: application/json' \
      --data "$env" "$BASE$RESTAURANT_BRIDGE")
    case "$out" in *'"status":429'*) sleep 1 ;; *) break ;; esac
  done
  printf '%s' "$out"
}

# rst_call METHOD PATH JSON FIELD [QUERY-JSON]: a bridge call that must answer 200 with ok; prints FIELD of its body.
rst_call() {
  local out
  out=$(rst_bridge "$1" "$2" "$3" "${5:-}") || die "class-booking $1 $2: no request"
  printf '%s' "$out" | python3 "$RESTAURANT_PY" reply "$4" 2>"${RESTAURANT_ERR:?}" || die "class-booking $1 $2 failed: $(head -c 300 "$RESTAURANT_ERR")"
}

# rst_revoke_key ID: revoke the API key the writes used, so the template keeps none that works. The key list
# must show the key as revoked afterwards; if it does not, this fails and the seed stops (a failed seed keeps the old
# template, a template with a live owner key must never be copied).
rst_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}


# rst_name GROUP SLUG: the display name of one entry of content.json.
rst_name() {
  python3 -c 'import json, sys; print([e["name"] for e in json.load(open(sys.argv[1]))[sys.argv[2]] if e["slug"] == sys.argv[3]][0])' "$RESTAURANT_CONTENT" "$1" "$2"
}

# rst_entities FILE: the owner's view of every entity the seed touches (id, status, schema, slug, name per line).
rst_entities() {
  local s
  : >"$1"
  for s in menu experience space page; do "$BIN" entity list --schema "$s" --limit 200 2>/dev/null >>"$1"; done
}

# rst_write MAP ENTITIES: the kit's page text, through the REST API with a short-lived key, revoked at the end
# whatever happened.
rst_write() {
  local kf made kid out
  kf=$(mktemp -u)
  # The key id comes from the success line, or from the error that says the key was created but the file was not
  # written. No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported: check Settings, API keys for a demo-seed key (${made:0:200})"
    rst_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(RESTAURANT_KEY_FILE=$kf python3 "$RESTAURANT_PY" apply "$RESTAURANT_CONTENT" "$1" "$2" "$BASE" 2>&1)
  rm -f "$kf"
  rst_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in "12 pages written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
}

# rst_check: stop the seed when the restaurant does not look right, so a broken template is never copied.
rst_check() {
  local h p n
  n=$(rst_call GET /admin/status "" counts.tables)
  [ "$n" = 14 ] || die "the restaurant has $n tables, expected 14"
  h=$(curl -s "$BASE/menu")
  for p in "Dinner" "Lunch" "Sweet and tea" "Chicken thigh yakitori" "Cold soba"; do
    printf '%s' "$h" | grep -qF "$p" || die "/menu does not list $p"
  done
  printf '%s' "$h" | grep -qF "Sold out" || die "/menu does not show the sold out dish"
  h=$(curl -s "$BASE/experiences")
  for p in "Omakase evening" "Chef&#39;s counter"; do
    printf '%s' "$h" | grep -qF "$p" || die "/experiences does not list $p"
  done
  h=$(curl -s "$BASE/private-dining")
  for p in "Garden room" "The loft"; do
    printf '%s' "$h" | grep -qF "$p" || die "/private-dining does not list $p"
  done
  h=$(curl -s "$BASE/reserve")
  ! printf '%s' "$h" | grep -q 'not available on this page' || die "/reserve still shows the booking fallback text"
  for p in "${VERIFY_PATHS[@]}"; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! printf '%s' "$h" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
  done
  echo "checked: 14 tables, three menus, experiences, rooms, the booking page and page copy clean"
}

seed_content() {
  local work map ents slug json id i n today sk wh amap err
  work=$(mktemp -d); map=$work/media.tsv; ents=$work/entities.tsv; RESTAURANT_ERR=$work/err.txt
  amap=$work/ids.tsv; : >"$amap"

  rst_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=$RESTAURANT_TZ" "tagline=$RESTAURANT_TAGLINE"

  # The plugin's routes answer a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    rst_bridge GET /admin/status "" | grep -q 'role' && break
    sleep 1
  done
  [ "$i" -lt 60 ] || die "table-booking did not answer within 60 s"
  today=$(TZ=$RESTAURANT_TZ date +%F)

  # Settings first: the currency and time zone are read by everything below. The Stripe values are placeholders in
  # test format, made now: test mode only, never a real key.
  sk="sk_test_$(LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 24)"; wh="whsec_$(LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32)"
  mapfile -t SETTINGS < <(python3 "$RESTAURANT_PY" settings "$RESTAURANT_CONTENT" "$today")
  settings_set table-booking "${SETTINGS[@]}" contact_email="$EMAIL" stripe_secret_key="$sk" stripe_webhook_secret="$wh" \
    || { err=${SETTINGS_ERR//$sk/***}; die "could not set the table-booking settings: ${err//$wh/***}"; }

  # Setup, in the order the plugin needs: areas, tables, sittings, experiences, the payment rule, a closed date.
  while IFS= read -r json; do
    id=$(rst_call POST /admin/setup/areas "$json" id)
    printf 'area:%s\t%s\n' "$(printf '%s' "$json" | python3 -c 'import json, sys; print(json.load(sys.stdin)["name"])')" "$id" >>"$amap"
  done < <(python3 "$RESTAURANT_PY" lines areas "$RESTAURANT_CONTENT" "$today")
  while IFS= read -r json; do rst_call POST /admin/setup/tables "$json" id >/dev/null; done \
    < <(python3 "$RESTAURANT_PY" lines tables "$RESTAURANT_CONTENT" "$today" "$amap")
  while IFS= read -r json; do
    id=$(rst_call POST /admin/setup/services "$json" id)
    printf 'service:%s\t%s\n' "$(printf '%s' "$json" | python3 -c 'import json, sys; print(json.load(sys.stdin)["name"])')" "$id" >>"$amap"
  done < <(python3 "$RESTAURANT_PY" lines services "$RESTAURANT_CONTENT" "$today")
  for slug in experiences rules closures; do
    while IFS= read -r json; do rst_call POST "/admin/setup/$slug" "$json" id >/dev/null; done \
      < <(python3 "$RESTAURANT_PY" lines "$slug" "$RESTAURANT_CONTENT" "$today" "$amap")
  done

  rst_images "$work" "$map"
  for slug in dinner lunch sweet; do
    json=$(python3 "$RESTAURANT_PY" entry "$RESTAURANT_CONTENT" "$map" menus "$slug") || die "no menu $slug in $RESTAURANT_CONTENT"
    mk menu "$slug" "$(rst_name menus "$slug")" "$json" >/dev/null
  done
  for slug in omakase-evening chefs-counter; do
    json=$(python3 "$RESTAURANT_PY" entry "$RESTAURANT_CONTENT" "$map" experiences "$slug") || die "no experience $slug"
    mk experience "$slug" "$(rst_name experiences "$slug")" "$json" >/dev/null
  done
  for slug in garden-room the-loft; do
    json=$(python3 "$RESTAURANT_PY" entry "$RESTAURANT_CONTENT" "$map" spaces "$slug") || die "no space $slug"
    mk space "$slug" "$(rst_name spaces "$slug")" "$json" >/dev/null
  done
  rst_entities "$ents"
  for slug in dinner lunch sweet omakase-evening chefs-counter garden-room the-loft home menu experiences private-dining visit about faq allergens policies careers contact privacy; do
    awk -F'\t' -v g="$slug" '$4 == g { f = 1 } END { exit !f }' "$ents" || die "$slug was not created"
  done

  rst_write "$map" "$ents"

  # Bookings the desk took by phone, on the next open days: Today shows a book for the evening.
  n=0
  while IFS= read -r json; do
    rst_call POST /admin/desk/bookings "$json" ref >/dev/null
    n=$((n + 1))
  done < <(python3 "$RESTAURANT_PY" lines bookings "$RESTAURANT_CONTENT" "$today" "$amap")
  # One gift card, issued by the owner at the desk.
  rst_call POST /admin/giftcards "$(python3 -c 'import json, sys; print(json.dumps(json.load(open(sys.argv[1]))["giftcard"]))' "$RESTAURANT_CONTENT")" "" >/dev/null

  rst_check
  echo "note: no Stripe keys that work on the demo (outbound blocked): deposits, experiences and gift cards stop at the pay step" >&2
  echo "note: emails do not leave the demo, so no confirmation, reminder or gift card mail is sent" >&2
  echo "seeded: 3 menus, 2 experiences, 2 private rooms, 5 areas, 14 tables, 2 sittings, $n phone bookings, 1 gift card"
  rm -rf "$work"
}
