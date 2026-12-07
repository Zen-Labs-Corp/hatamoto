# deploy/demo/hotel/seed.sh - sample content for the hotel demo. Sourced by scripts/demo-seed-kit.sh hotel
# (contract in that script's header); it is not run on its own.
#
# The hotel is Kumo Ryokan, a small fictional Japanese inn. Its photos live in media/ (credits and licences in
# media/NOTICE.md) and are uploaded through the admin; the page copy is in pages.json. Needs python3 and curl.
#
# The rooms are content entries; the stay-booking plugin keeps its own catalogue (units, rate plans,
# prices) behind its admin screen, which this hook fills through the same bridge the screen uses, as the
# owner. The bookings go in as a guest would make them: search, choose a rate, enter details, "Pay at
# hotel". One guest then completes online check-in from the link on the confirmation page, as a guest
# would. Dates are relative to the day the template is built, so rebuild the
# template now and then to keep the sample bookings in the future.
#
# Not seeded, and why:
#  - Paid rate plans: they would charge through Stripe, and the demo allows no outbound request.

# Beyond what the kit grants itself, the popups plugin asks for site.scripts (the kit's dry run lists it).
KIT_GRANTS="popups:site.scripts"
VERIFY_PATHS=(/ /rooms /rooms/garden-tatami-room /rooms/mountain-view-room /rooms/onsen-suite /offers /offers/kaiseki-dinner /offers/long-stay /book /my-booking /about /dining /location /gallery /faq /policies /book-direct /contact /privacy)

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
# DEMO_SITE_NAME is ignored for this kit: the hook sets the inn name.
SITE="Kumo Ryokan"
HOTEL_TAGLINE="A small inn above the hot springs"
# Fictional contact details: .example is a reserved domain and 020 7946 is a number range kept for fiction.
HOTEL_EMAIL="stay@kumo-ryokan.example"
HOTEL_PHONE="+44 20 7946 0321"

HOTEL_MEDIA_DIR=${HOTEL_MEDIA_DIR:-$(dirname "${BASH_SOURCE[0]}")/media}
HOTEL_PAGES=${HOTEL_PAGES:-$(dirname "${BASH_SOURCE[0]}")/pages.json}
command -v python3 >/dev/null 2>&1 || die "the hotel seed needs python3"
[ -r "$HOTEL_PAGES" ] || die "no $HOTEL_PAGES"

# The oldest stay-booking release that books "Pay at hotel" without payment keys, copies rooms made by the command
# line into its catalogue and links online check-in from the confirmation page. Adjust this one line to the
# release the hotel kit installs.
HOTEL_MIN_STAY_BOOKING=0.2.0

# The same-origin headers the public forms need from a script (a browser sends them itself). The plugin compares the
# Origin with the origin of the server's PUBLIC_BASE_URL, which is not the loopback BASE once that is a public address.
HOTEL_ORIGIN=$(printf '%s' "${PUBLIC_BASE_URL:-$BASE}" | grep -oE '^https?://[^/]+')
HOTEL_H=(-H "Origin: $HOTEL_ORIGIN" -H 'Sec-Fetch-Site: same-origin')

# hotel_day N: the date N days from today, UTC.
hotel_day() { date -u -d "+$1 days" +%F; }

# hotel_bridge METHOD PATH JSON: one call to the stay-booking plugin's own route, as its admin screen makes it.
hotel_bridge() {
  local body=${3//\"/\\\"}
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -H 'Content-Type: application/json' \
    --data "{\"op\":\"route\",\"method\":\"$1\",\"path\":\"$2\",\"body\":\"$body\"}" "$BASE/admin/plugins/stay-booking/bridge"
}

# hotel_rates KIND ROW_JSON: save one row of the plugin's rates screen (units, rate plans, prices).
hotel_rates() { hotel_bridge POST /admin/rates "{\"kind\":\"$1\",\"op\":\"save\",\"row\":$2}" >/dev/null; }

# hotel_need_plugin: stop unless the installed stay-booking is at least HOTEL_MIN_STAY_BOOKING.
hotel_need_plugin() {
  local v
  v=$("$BIN" package list 2>/dev/null | awk -F'\t' '$1 == "plugin" && $2 == "stay-booking" { print $3 }')
  [ -n "$v" ] || die "stay-booking is not installed (the hotel kit should have installed it)"
  [ "$(printf '%s\n%s\n' "$HOTEL_MIN_STAY_BOOKING" "$v" | sort -V | head -1)" = "$HOTEL_MIN_STAY_BOOKING" ] \
    || die "stay-booking $v is installed; this seed needs $HOTEL_MIN_STAY_BOOKING or later (update the hotel kit or the registry)"
}

# hotel_upload FILE: upload one photo through the admin as the owner and print its /media/... URL (nothing on failure).
hotel_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=image/jpeg" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# hotel_photos: upload every photo in media/ into HOTEL_IMG (file name -> URL). A template without photos must not ship,
# so a missing folder or a failed upload stops the seed.
declare -A HOTEL_IMG
hotel_photos() {
  local f b t n=0
  for f in "$HOTEL_MEDIA_DIR"/*.jpg; do
    [ -r "$f" ] || continue
    b=$(basename "$f")
    # A busy machine can take longer than the server allows for an upload: try a photo up to three times.
    for ((t = 0; t < 3; t++)); do
      HOTEL_IMG[$b]=$(hotel_upload "$f")
      case "${HOTEL_IMG[$b]}" in /media/*|http*) break ;; esac
    done
    case "${HOTEL_IMG[$b]}" in /media/*|http*) n=$((n + 1)) ;; *) die "the photo $b was not uploaded" ;; esac
  done
  [ "$n" -ge 10 ] || die "found $n photos in $HOTEL_MEDIA_DIR, expected 10 (does the source copy include the media folder?)"
  echo "photos uploaded: $n"
}

# hotel_urls A.jpg|B.jpg: the uploaded URLs of those photos as the inside of a JSON array.
hotel_urls() {
  local f out=""
  local IFS='|'
  for f in $1; do [ -n "${HOTEL_IMG[$f]:-}" ] || die "no uploaded photo $f"; out="$out${out:+,}\"${HOTEL_IMG[$f]}\""; done
  printf '%s' "$out"
}

# hotel_room_id SLUG: the entity id of a room.
hotel_room_id() { "$BIN" entity list --schema room 2>/dev/null | awk -v s="$1" '$4 == s { print $1 }'; }

# hotel_room SLUG NAME BEDS VIEW M2 ADULTS CHILDREN AMENITIES HIGHLIGHT FEATURED GALLERY: a published room. FEATURED is the
# photo the room card and the room page use (an attribute the card reads, not declared by the kit), GALLERY the thumbnails.
# The plugin copies a room made by the command line into its catalogue on the next booking page view, so no second save is needed.
hotel_room() {
  local slug=$1 name=$2 beds=$3 view=$4 m2=$5 adults=$6 children=$7 amen=$8 high=$9 feat=${10} gal=${11} js
  js=$(printf '"%s"' "$amen" | sed 's/|/","/g')
  mk room "$slug" "$name" "{\"featured_image\":\"${HOTEL_IMG[$feat]}\",\"gallery\":[$(hotel_urls "$gal")],\"beds\":\"$beds\",\"view\":\"$view\",\"size_m2\":$m2,\"max_adults\":$adults,\"max_children\":$children,\"amenities\":[$js],\"highlights\":[\"$high\"]}"
}

# hotel_post JAR TOKEN STEP FIELD...: one same-origin form post of the online check-in; prints the redirect it answers with.
hotel_post() {
  local g=$1 t=$2 path=$3; shift 3
  curl -s -o /dev/null -w '%{redirect_url}' -c "$g" -b "$g" "${HOTEL_H[@]}" --data-urlencode "t=$t" "$@" "$BASE/p/stay-booking/checkin/$path"
}

# hotel_die JAR MESSAGE: stop the seed and remove the guest's cookie jar first.
hotel_die() { rm -f "$1"; die "$2"; }

# hotel_checkin JAR CONFIRMED_URL NAME ADULTS: open the "Check in online" link on the guest's confirmation page and
# complete it: the arrival step, one card per adult, the signature. Stops the seed when any step fails.
hotel_checkin() {
  local g=$1 url=$2 name=$3 adults=$4 href t n loc
  case "$url" in http*) ;; *) url="$BASE$url" ;; esac
  href=$(curl -s -c "$g" -b "$g" "$url" | grep -o 'href="[^"]*check-in?t=[^"]*"' | head -1 | cut -d'"' -f2)
  [ -n "$href" ] || hotel_die "$g" "no check-in link on the confirmation page of $name"
  href=${href//&amp;/&}
  t=${href#*t=}; t=${t%%&*}; t=$(printf '%b' "${t//%/\\x}")   # the token as the guest's browser sends it
  [ "$(curl -s -o /dev/null -w '%{http_code}' -b "$g" "$BASE$href")" = 200 ] || hotel_die "$g" "the check-in page of $name did not open"
  loc=$(hotel_post "$g" "$t" step --data-urlencode step=arrival --data-urlencode arrival_time=15:00 --data-urlencode car_plate= --data-urlencode requests=)
  case "$loc" in *arrival_bad*) hotel_die "$g" "the check-in arrival of $name was refused ($loc)" ;; esac
  for ((n = 1; n <= adults; n++)); do
    loc=$(hotel_post "$g" "$t" step --data-urlencode step=guest --data-urlencode "guest=$n" --data-urlencode "first_name=${name%% *}" \
      --data-urlencode surname=Visitor --data-urlencode nationality=GB --data-urlencode "birth_date=198$n-04-1$n")
    case "$loc" in *guest_missing*|*guest_retype*) hotel_die "$g" "check-in guest $n of $name was refused ($loc)" ;; esac
  done
  loc=$(hotel_post "$g" "$t" sign --data-urlencode "signed_name=$name" --data-urlencode agree=1)
  case "$loc" in
    *'/check-in/done'*) echo "online check-in: $name"; HOTEL_CHECKED_IN=$((HOTEL_CHECKED_IN + 1)) ;;
    *) hotel_die "$g" "the online check-in of $name did not finish ($loc)" ;;
  esac
}

# hotel_book ROOM_ID NAME EMAIL FROM_DAYS NIGHTS ADULTS [CHECKIN]: a guest books on the public pages and chooses "Pay at
# hotel". With a 7th argument the guest also checks in online from the confirmation page.
# The pages carry a signed time stamp: a form sent within a few seconds of its render counts as a bot.
hotel_book() {
  local rid=$1 name=$2 email=$3 from=$4 nights=$5 adults=$6 checkin=${7:-} ci co pg ft loc t g tries
  g=$(mktemp); ci=$(hotel_day "$from"); co=$(hotel_day $((from + nights)))
  # The plugin may need a few seconds after the catalogue was saved before it offers the room: ask again.
  for ((tries = 0; tries < 10; tries++)); do
    pg=$(curl -s -c "$g" -b "$g" "$BASE/book?adults=$adults&checkin=$ci&checkout=$co&children=0&room=$rid")
    ft=$(printf '%s' "$pg" | grep -o 'name="ft" value="[^"]*"' | head -1 | cut -d'"' -f4)
    [ -z "$ft" ] || break
    sleep 2
  done
  if [ -z "$ft" ]; then echo "note: no booking form for $name" >&2; rm -f "$g"; return 0; fi
  sleep 4
  loc=$(curl -s -o /dev/null -w '%{redirect_url}' -c "$g" -b "$g" "${HOTEL_H[@]}" --data-urlencode rate=flex --data-urlencode "checkin=$ci" \
    --data-urlencode "checkout=$co" --data-urlencode "adults=$adults" --data-urlencode children=0 --data-urlencode "room=$rid" \
    --data-urlencode "ft=$ft" --data-urlencode website= "$BASE/p/stay-booking/book/hold")
  case "$loc" in *'/book/details?t='*) t=${loc#*t=} ;; *) echo "note: the room for $name could not be held ($loc)" >&2; rm -f "$g"; return 0 ;; esac
  sleep 4
  loc=$(curl -s -o /dev/null -w '%{redirect_url}' -c "$g" -b "$g" "${HOTEL_H[@]}" --data-urlencode "name=$name" --data-urlencode "email=$email" \
    --data-urlencode phone= --data-urlencode arrival=15:00 --data-urlencode terms=1 --data-urlencode "t=$t" --data-urlencode pay=hotel \
    "$BASE/p/stay-booking/book/details")
  case "$loc" in
    *'/book/confirmed'*)
      echo "booking: $name, $ci to $co"; HOTEL_BOOKED=$((HOTEL_BOOKED + 1))
      [ -z "$checkin" ] || hotel_checkin "$g" "$loc" "$name" "$adults" ;;
    *) echo "note: the booking of $name was not confirmed ($loc)" >&2 ;;
  esac
  rm -f "$g"
}

# hotel_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
hotel_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# hotel_identity: the tagline, and the business details the footer, the booking bar and the contact page read.
hotel_identity() {
  hotel_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=UTC" "tagline=$HOTEL_TAGLINE"
  hotel_form /admin/settings/locales/business/en "loc_en.name=$SITE" "loc_en.phone=$HOTEL_PHONE" "loc_en.email=$HOTEL_EMAIL" \
    "loc_en.hours_note=Reception 07:00 to 22:00" "loc_en.address.street=2-7 Kumoyama" "loc_en.address.city=Yunokawa Onsen" \
    "loc_en.address.country=JP"
}

# hotel_revoke_key ID: revoke the API key the page writes used, so the template keeps none that works. The key list
# must show the key as revoked afterwards; if it does not, this fails and the seed stops (a failed seed keeps the old
# template, a template with a live owner key must never be copied).
hotel_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}

# hotel_pages: replace the kit's placeholder pages with pages.json, each photo token (media:FILE.jpg) turned into the
# URL it was uploaded to. The pages are written through the REST API with a short-lived key (merge patch, so the
# page is validated and versioned like any edit) and the key is revoked at the end, also when a write failed.
hotel_pages() {
  local kf media ids out kid made k
  kf=$(mktemp -u); media=$(mktemp); ids=$(mktemp)
  for k in "${!HOTEL_IMG[@]}"; do printf '%s\t%s\n' "$k" "${HOTEL_IMG[$k]}"; done >"$media"
  "$BIN" entity list --schema page 2>/dev/null >"$ids"
  # The key id comes from the success line, or from the error that says the key was created but the file was not
  # written. No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$media" "$ids" "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported: check Settings, API keys for a demo-seed key (${made:0:200})"
    hotel_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(HOTEL_KEY_FILE=$kf python3 - "$HOTEL_PAGES" "$media" "$ids" "$BASE" <<'PY'
import json, os, re, sys, urllib.request

pages = json.load(open(sys.argv[1], encoding="utf-8"))
media = dict(l.rstrip("\n").split("\t", 1) for l in open(sys.argv[2]) if l.strip())
ids = {c[3]: c[0] for c in (l.rstrip("\n").split("\t") for l in open(sys.argv[3])) if len(c) > 3}  # id, status, schema, slug, name
base = sys.argv[4]
key = open(os.environ["HOTEL_KEY_FILE"]).read().strip()


def resolve(v):
    if isinstance(v, str):
        return re.sub(r"media:([a-z0-9-]+\.jpg)", lambda m: media[m.group(1)], v)  # a KeyError is a missing photo: fail loud
    if isinstance(v, list):
        return [resolve(x) for x in v]
    if isinstance(v, dict):
        return {k: resolve(x) for k, x in v.items()}
    return v


bad = []
for slug, sections in pages.items():
    if slug not in ids:
        bad.append(slug + ": no such page")
        continue
    # The shape of builder.FromSections: one container per section, the section inside it.
    nodes = []
    for i, sec in enumerate(sections, 1):
        cid = "%s-%d" % (sec["type"], i)
        nodes.append({"id": "c-" + cid, "t": "container", "p": {"tag": "section", "v1": True},
                      "c": [{"id": cid, "t": "component", "p": {"type": sec["type"], "content": resolve(sec.get("content", {}))}}]})
    req = urllib.request.Request("%s/api/v1/entities/%s" % (base, ids[slug]), method="PATCH",
                                 data=json.dumps({"attributes": {"page_doc": {"v": 2, "nodes": nodes}}}).encode(),
                                 headers={"X-API-Key": key, "Content-Type": "application/merge-patch+json"})
    try:
        urllib.request.urlopen(req).read()
    except Exception as e:
        bad.append("%s: %s %s" % (slug, e, getattr(e, "read", lambda: b"")()[:200]))
print("\n".join(bad) if bad else "pages rewritten: %d" % len(pages))
PY
)
  rm -f "$media" "$ids" "$kf"
  hotel_revoke_key "$kid" || die "the pages were written but the seed's API key could not be revoked"
  case "$out" in "pages rewritten: 12") echo "$out" ;; *) die "page rewrite failed: $out" ;; esac
}

# hotel_check_photos: stop the seed when a photo does not show, so a template without photos is never copied.
hotel_check_photos() {
  local r p
  curl -s "$BASE/" | grep -qF "${HOTEL_IMG[hero-entrance.jpg]}" || die "the home page shows no hero photo"
  for r in garden-tatami-room:garden-room.jpg mountain-view-room:mountain-room.jpg onsen-suite:onsen-suite.jpg; do
    curl -s "$BASE/rooms/${r%%:*}" | grep -qF "${HOTEL_IMG[${r#*:}]}" || die "the room ${r%%:*} shows no photo"
  done
  [ "$(curl -s "$BASE/rooms" | grep -c 'class="yg-card__img" src="/media/')" -ge 3 ] || die "the room cards show no photos"
  for p in / /rooms /offers /about /dining /location /gallery /faq /policies /book-direct /contact /privacy; do
    ! curl -s "$BASE$p" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! curl -s "$BASE$p" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
  done
  curl -s "$BASE/contact" | grep -qF "$HOTEL_EMAIL" || die "the contact page shows no email"
  echo "photos and page copy checked"
}

seed_content() {
  local i
  hotel_need_plugin
  # The plugin's admin route answers a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    hotel_bridge GET /admin/status "" | grep -q 'room_types' && break
    sleep 1
  done

  # Pay at hotel needs no payment keys: allow it here and the one rate plan below is "Pay at hotel".
  # checkin_preset=basic puts the online check-in link on the confirmation page (the default, off, shows none).
  local err
  err=$("$BIN" plugin settings set stay-booking hotel_name="$SITE" currency=EUR timezone=UTC allow_pay_at_hotel=true \
    checkin_preset=basic contact_email="$HOTEL_EMAIL" phone="$HOTEL_PHONE" address="2-7 Kumoyama, Yunokawa Onsen, Japan" 2>&1) \
    || die "the stay-booking settings were not saved: $err"
  hotel_identity

  hotel_photos

  hotel_room garden-tatami-room "Garden tatami room" "Futons on tatami for two" Garden 22 2 1 \
    "Wi-Fi|Yukata and slippers|Green tea set|Shared indoor and outdoor baths" "Shoji screens open towards the courtyard garden" \
    garden-room.jpg "garden-room.jpg|garden-view.jpg|onsen-bath.jpg"
  hotel_room mountain-view-room "Mountain view room" "Futons for up to three" Mountains 26 3 1 \
    "Wi-Fi|Yukata and slippers|Low table by the window|Shared indoor and outdoor baths" "A wide window over the valley" \
    mountain-room.jpg "mountain-room.jpg|mountain-view.jpg|corridor.jpg"
  hotel_room onsen-suite "Onsen suite" "Two tatami rooms, futons for four" "Garden and mountains" 38 4 2 \
    "Wi-Fi|Private cypress bath on the terrace|Yukata and slippers|Sitting room" "Your own hot spring bath" \
    onsen-suite.jpg "onsen-suite.jpg|onsen-bath.jpg|garden-view.jpg"

  # The plugin copies the rooms into its catalogue on the next booking page view: view it, then wait for the three.
  for ((i = 0; ; i++)); do
    curl -s -o /dev/null "$BASE/book"
    [ "$(hotel_bridge GET /admin/status "" | grep -o 'room_types[^0-9]*[0-9]*' | grep -o '[0-9]*$')" = 3 ] && break
    [ "$i" -lt 30 ] || die "stay-booking did not list the 3 rooms within 30 s"
    sleep 1
  done

  # The offers' savings are taken off the bill at the inn: the online price is the flexible rate.
  mk offer kaiseki-dinner "Kaiseki dinner included" "{\"image\":\"${HOTEL_IMG[kaiseki-dinner.jpg]}\",\"summary\":\"Dinner for every guest is included in your stay. The cost of the dinners is taken off your bill at the inn.\",\"valid_from\":\"$(hotel_day 0)\",\"valid_to\":\"$(hotel_day 180)\",\"rate_code\":\"flex\"}"
  mk offer long-stay "Stay four nights, pay three" "{\"image\":\"${HOTEL_IMG[onsen-bath.jpg]}\",\"summary\":\"Book four nights in any room and the cheapest night is taken off your bill at the inn.\",\"valid_from\":\"$(hotel_day 0)\",\"valid_to\":\"$(hotel_day 180)\",\"rate_code\":\"flex\"}"

  # The catalogue: rooms to sell, one flexible rate paid at the hotel, a price per night by number of adults.
  # One adult pays the room's price, as in many ryokan: every room type has a 1-adult row below, so a single guest
  # can book each of them (a price is only found at or below the number of adults).
  hotel_rates rate_plan '{"code":"flex","name":"Flexible rate","payment_mode":"pay_at_hotel","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancel_days_before":2,"active":true}'
  local gid mid oid p n
  gid=$(hotel_room_id garden-tatami-room); mid=$(hotel_room_id mountain-view-room); oid=$(hotel_room_id onsen-suite)
  [ -n "$gid" ] && [ -n "$mid" ] && [ -n "$oid" ] || die "a room id is missing (garden '$gid', mountain '$mid', onsen '$oid')"
  # Six rooms of each type, so a few abandoned holds never empty the demo.
  for p in G:$gid M:$mid O:$oid; do
    for n in 1 2 3 4 5 6; do hotel_rates unit "{\"room_type_id\":\"${p#*:}\",\"label\":\"${p%%:*}$n\",\"active\":true}"; done
  done
  n=$(hotel_bridge GET /admin/rates "" | grep -o 'label[^,]*' | grep -cE '"[GMO][1-6]')
  [ "$n" = 18 ] || die "the catalogue lists $n of 18 rooms"
  for p in "$gid 1 13000" "$gid 2 13000" "$mid 1 16000" "$mid 2 16000" "$mid 3 19000" "$oid 1 21000" "$oid 2 21000" "$oid 3 24000" "$oid 4 27000"; do
    set -- $p
    hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$1\",\"season_id\":null,\"adults\":$2,\"cents\":$3}"
  done

  # Five guests book on the public pages, one room type twice (the stays do not overlap, so both take room 1).
  HOTEL_BOOKED=0 HOTEL_CHECKED_IN=0
  hotel_book "$gid" "Ada Visitor" ada@guest.example 6 2 2 checkin
  hotel_book "$gid" "Margaret Visitor" margaret@guest.example 13 2 2
  hotel_book "$mid" "Grace Visitor" grace@guest.example 20 3 2
  hotel_book "$oid" "Linus Visitor" linus@guest.example 30 3 3
  hotel_book "$mid" "Hedy Visitor" hedy@guest.example 45 2 1
  echo "rooms 3 (synced, no re-save), bookings $HOTEL_BOOKED, online check-in $HOTEL_CHECKED_IN"
  [ "$HOTEL_BOOKED" = 5 ] && [ "$HOTEL_CHECKED_IN" = 1 ] \
    || die "seeded $HOTEL_BOOKED of 5 bookings and $HOTEL_CHECKED_IN of 1 online check-ins (see the notes above)"

  hotel_pages
  hotel_check_photos
}
