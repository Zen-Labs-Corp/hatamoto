# deploy/demo/studio/seed.sh - sample content for the studio demo. Sourced by scripts/demo-seed-kit.sh studio
# (contract in that script's header); it is not run on its own.
#
# The studio is Fernhill Studio, an invented reformer pilates and yoga studio: 7 classes, 4 teachers, 2 rooms, a
# weekly timetable, 4 products, one customer who bought the intro offer at the desk and one booking made with that
# credit, so the timetable shows a space taken. The text is in content.json and the images are drawn by seed.py
# (no files to license). Needs python3 and curl.
#
# How it writes, by what each step needs:
#  - the studio's settings (name, currency, time zone, how far ahead people can book): `hatamoto plugin settings set`;
#  - teachers and classes: `hatamoto entity create`;
#  - the text of the kit's pages: the REST API with a short-lived key that is revoked at the end, also when a write
#    failed. Only the placeholder text is replaced; every plugin block of the kit stays;
#  - rooms, weekly classes, products, the customer, the desk sale and the booking: the class-booking plugin's own
#    admin routes, through the admin's plugin bridge (the plugin has no admin forms), as its desk screen calls them.
#
# Not seeded, and why:
#  - Card payment: it needs Stripe keys and an outbound request, and the demo allows none. Stripe stays
#    unconfigured; the pricing page says "Buy at the studio desk." and shows no checkout.
#  - Sign-in and booking mail: the plugin signs customers in by an email link and no email leaves the demo, so a
#    visitor cannot book online or open /account. The front desk (the admin) is what shows bookings.
#  - Memberships: only a card payment starts one, so the Unlimited product is listed and nobody holds it.
#
# Beyond what the kit grants itself, the appointments and popups plugins ask for site.scripts.
KIT_GRANTS="appointments:site.scripts,popups:site.scripts"
VERIFY_PATHS=(/ /schedule /classes /pricing /team /new-here /book /signin /account /classes/reformer-foundations /team/maya-brandt)

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
# DEMO_SITE_NAME is ignored for this kit: the hook sets the studio name.
SITE="Fernhill Studio"
STUDIO_TAGLINE="Reformer pilates and yoga in two calm rooms"
STUDIO_TZ=Europe/Berlin
# The plugin's bridge path, and a fixed desk-sale key (the sale is repeated safely under the same key).
STUDIO_BRIDGE=/admin/plugins/class-booking/bridge
STUDIO_DESK_KEY=seed-intro-fernhill-0001

STUDIO_DIR=$(dirname "${BASH_SOURCE[0]}")
STUDIO_CONTENT=${STUDIO_CONTENT:-$STUDIO_DIR/content.json}
STUDIO_PY=$STUDIO_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the studio seed needs python3"
[ -r "$STUDIO_CONTENT" ] || die "no $STUDIO_CONTENT"
[ -r "$STUDIO_PY" ] || die "no $STUDIO_PY"

# std_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
std_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# std_upload FILE: upload one image through the admin as the owner and print its /media/... URL (nothing on failure).
std_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=image/png" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# std_images DIR MAPFILE: draw the images, upload them and write "name<TAB>URL" lines. A template without
# images must not ship, so a failed upload stops the seed.
std_images() {
  local f b u t n=0 want
  python3 "$STUDIO_PY" images "$1" "$STUDIO_CONTENT" >/dev/null || die "could not draw the images"
  want=$(python3 -c 'import json, sys; print(len(json.load(open(sys.argv[1]))["media"]))' "$STUDIO_CONTENT")
  : >"$2"
  for f in "$1"/*.png; do
    b=$(basename "$f"); u=""
    # A busy machine can take longer than the server allows for an upload: try an image up to three times.
    for ((t = 0; t < 3; t++)); do
      u=$(std_upload "$f")
      case "$u" in /media/*|http*) break ;; esac
    done
    case "$u" in /media/*|http*) printf '%s\t%s\n' "$b" "$u" >>"$2"; n=$((n + 1)) ;; *) die "the image $b was not uploaded" ;; esac
  done
  [ "$n" -eq "$want" ] || die "uploaded $n images, expected $want"
  echo "images uploaded: $n"
}

# std_bridge METHOD PATH [JSON [QUERY-JSON]]: one call to a class-booking admin route, as its desk screen makes it.
# The envelope always answers 200; the plugin's own answer is inside it. A rate-limited call is made once more.
std_bridge() {
  local env out i
  env=$(python3 "$STUDIO_PY" bridge "$1" "$2" "${3:-}" "${4:-}") || return 1
  for ((i = 0; i < 2; i++)); do
    out=$(curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -H 'Content-Type: application/json' \
      --data "$env" "$BASE$STUDIO_BRIDGE")
    case "$out" in *'"status":429'*) sleep 1 ;; *) break ;; esac
  done
  printf '%s' "$out"
}

# std_call METHOD PATH JSON FIELD [QUERY-JSON]: a bridge call that must answer 200 with ok; prints FIELD of its body.
std_call() {
  local out
  out=$(std_bridge "$1" "$2" "$3" "${5:-}") || die "class-booking $1 $2: no request"
  printf '%s' "$out" | python3 "$STUDIO_PY" reply "$4" 2>"${STUDIO_ERR:?}" || die "class-booking $1 $2 failed: $(head -c 300 "$STUDIO_ERR")"
}

# std_revoke_key ID: revoke the API key the writes used, so the template keeps none that works. The key list
# must show the key as revoked afterwards; if it does not, this fails and the seed stops (a failed seed keeps the old
# template, a template with a live owner key must never be copied).
std_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}

# std_entities FILE: the owner's view of every entity the seed touches (id, status, schema, slug, name per line).
std_entities() {
  local s
  : >"$1"
  for s in class instructor page class-booking-page; do "$BIN" entity list --schema "$s" --limit 200 2>/dev/null >>"$1"; done
}

# std_write MAP ENTITIES: the kit's page text, through the REST API with a short-lived key, revoked at the end
# whatever happened.
std_write() {
  local kf made kid out
  kf=$(mktemp -u)
  # The key id comes from the success line, or from the error that says the key was created but the file was not
  # written. No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported: check Settings, API keys for a demo-seed key (${made:0:200})"
    std_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(STUDIO_KEY_FILE=$kf python3 "$STUDIO_PY" apply "$STUDIO_CONTENT" "$1" "$2" "$BASE" 2>&1)
  rm -f "$kf"
  std_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in "11 pages written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
}

# std_check CID SID CAP WEEKFILE...: stop the seed when the studio does not look right, so a broken template is
# never copied. The customer holds the two credits left of the intro offer, the session shows one booking, and a
# visitor sees every class, the space taken and the four products.
std_check() {
  local cid=$1 sid=$2 cap=$3 h p n; shift 3
  n=$(std_call GET "/admin/customers/$cid" "" customer.credits)
  [ "$n" = 2 ] || die "the customer has $n credits, expected 2"
  n=$(std_call GET "/admin/customers/$cid" "" bookings | python3 -c 'import json, sys; print(sum(1 for b in json.load(sys.stdin) if b.get("status") == "booked"))')
  [ "$n" = 1 ] || die "the customer has $n booked classes, expected 1"
  n=$(for p in "$@"; do std_call GET /admin/timetable "" sessions "{\"week\":\"$p\"}"; done \
    | python3 -c 'import json, sys
sid = int(sys.argv[1]); n = -1
for line in sys.stdin:
    for s in json.loads(line):
        if s["id"] == sid: n = s["booked"]
print(n)' "$sid")
  [ "$n" = 1 ] || die "the session shows $n booked, expected 1"
  h=$(curl -s "$BASE/schedule")
  for p in "Reformer Foundations" "Reformer Strength" "Mat Pilates" "Slow Flow Yoga" "Vinyasa" "Barre" "Yin"; do
    printf '%s' "$h" | grep -qF "$p" || die "/schedule does not list $p"
  done
  printf '%s' "$h" | grep -qF "$((cap - 1)) left" || die "/schedule does not show \"$((cap - 1)) left\" for the booked class"
  h=$(curl -s "$BASE/pricing")
  for p in "Drop-in" "10-class pack" "Intro offer" "Unlimited"; do
    printf '%s' "$h" | grep -qF "$p" || die "/pricing does not list $p"
  done
  for p in "${VERIFY_PATHS[@]}"; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! printf '%s' "$h" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
  done
  echo "checked: 2 credits left, $((cap - 1)) left on the booked class, all classes and products shown, page copy clean"
}

seed_content() {
  local work map ents slug json id i n cid intro sid cap bdate bstart sidline today mon this next
  work=$(mktemp -d); map=$work/media.tsv; ents=$work/entities.tsv; STUDIO_ERR=$work/err.txt

  std_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=$STUDIO_TZ" "tagline=$STUDIO_TAGLINE"

  # The plugin's routes answer a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    std_bridge GET /admin/status "" | grep -q 'role' && break
    sleep 1
  done
  [ "$i" -lt 60 ] || die "class-booking did not answer within 60 s"
  # Set before any room, class or product: the weekly classes read the time zone and the products take the currency.
  "$BIN" plugin settings set class-booking studio_name="$SITE" currency=EUR timezone="$STUDIO_TZ" booking_opens_days=28 >/dev/null \
    || die "could not set the class-booking settings"

  std_images "$work" "$map"
  # Teachers first, then classes. mk reports a failure and goes on: the check below stops the seed.
  for slug in maya-brandt tom-ruiz ines-okafor kai-lindqvist; do
    json=$(python3 "$STUDIO_PY" entry "$STUDIO_CONTENT" "$map" instructor "$slug") || die "no instructor $slug in $STUDIO_CONTENT"
    mk instructor "$slug" "$(python3 -c 'import sys; print(sys.argv[1].replace("-", " ").title())' "$slug")" "$json" >/dev/null
  done
  for slug in reformer-foundations reformer-strength mat-pilates slow-flow-yoga vinyasa barre yin; do
    json=$(python3 "$STUDIO_PY" entry "$STUDIO_CONTENT" "$map" class "$slug") || die "no class $slug in $STUDIO_CONTENT"
    mk class "$slug" "$(python3 -c 'import json, sys; print([e["name"] for e in json.load(open(sys.argv[1]))["entries"]["class"] if e["slug"] == sys.argv[2]][0])' "$STUDIO_CONTENT" "$slug")" "$json" >/dev/null
  done
  std_entities "$ents"
  for slug in maya-brandt tom-ruiz ines-okafor kai-lindqvist reformer-foundations reformer-strength mat-pilates slow-flow-yoga vinyasa barre yin home about location faq contact private-sessions schedule pricing new-here classes team; do
    awk -F'\t' -v g="$slug" '$4 == g { f = 1 } END { exit !f }' "$ents" || die "$slug was not created"
  done

  std_write "$map" "$ents"

  # Rooms: ids are the plugin's own, so each one is read back.
  : >"$work/rooms.tsv"
  while IFS= read -r json; do
    id=$(std_call POST /admin/rooms "$json" id)
    printf '%s\t%s\n' "$(printf '%s' "$json" | python3 -c 'import json, sys; print(json.load(sys.stdin)["name"])')" "$id" >>"$work/rooms.tsv"
  done < <(python3 "$STUDIO_PY" rooms "$STUDIO_CONTENT")
  n=0
  while IFS= read -r json; do
    std_call POST /admin/rules "$json" id >/dev/null
    n=$((n + 1))
  done < <(python3 "$STUDIO_PY" rules "$STUDIO_CONTENT" "$ents" "$work/rooms.tsv")
  # Products (the currency is the plugin's setting, not part of a product).
  while IFS= read -r json; do
    id=$(std_call POST /admin/products "$json" product.id)
    case "$json" in *'"kind": "intro"'*) intro=$id ;; esac
  done < <(python3 "$STUDIO_PY" products "$STUDIO_CONTENT")
  [ -n "${intro:-}" ] || die "no intro product was made"

  # One customer; the intro offer is paid in person at the desk.
  cid=$(std_call POST /admin/customers "$(python3 - "$STUDIO_CONTENT" <<'PY'
import json, sys
print(json.dumps(json.load(open(sys.argv[1]))["customer"]))
PY
)" id)
  std_call POST "/admin/customers/$cid/purchases" "$(python3 "$STUDIO_PY" body product_id:="$intro" method=cash desk_key="$STUDIO_DESK_KEY")" purchase_id >/dev/null

  # A Reformer Foundations class two to six days ahead (the timetable shows a week): the customer's first booking.
  today=$(TZ=$STUDIO_TZ date +%F)
  mon=$(TZ=$STUDIO_TZ date -d "$today -$(( $(TZ=$STUDIO_TZ date -d "$today" +%u) - 1 )) days" +%F)
  this=$mon; next=$(TZ=$STUDIO_TZ date -d "$mon +7 days" +%F)
  std_call GET /admin/timetable "" "" "{\"week\":\"$this\"}" >"$work/w1.json"
  std_call GET /admin/timetable "" "" "{\"week\":\"$next\"}" >"$work/w2.json"
  sidline=$(python3 "$STUDIO_PY" pick "$today" 2 6 "Reformer Foundations" "$work/w1.json" "$work/w2.json") || die "no Reformer Foundations class two to six days ahead"
  read -r sid cap _ bdate bstart <<<"$sidline"
  std_call POST "/admin/sessions/$sid/walkin" "$(python3 "$STUDIO_PY" body customer_id:="$cid")" booking_id >/dev/null

  # The timetable is read as the checks need it: this week and next.
  std_check "$cid" "$sid" "$cap" "$this" "$next"
  echo "note: no Stripe keys on the demo (outbound blocked): card checkout shows \"not set up\"; desk sales only" >&2
  echo "note: emails do not leave the demo, so visitors cannot finish the email sign-in; the front desk shows the booking" >&2
  echo "seeded: 7 classes, 4 instructors, 2 rooms, $n weekly slots, 4 products, 1 customer, 1 desk sale, 1 booking (session $sid, $bdate $bstart)"
  rm -rf "$work"
}
