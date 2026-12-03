# deploy/demo/hotel/seed.sh - sample content for the hotel demo. Sourced by scripts/demo-seed-kit.sh hotel
# (contract in that script's header); it is not run on its own.
#
# The rooms are content entries; the stay-booking plugin keeps its own catalogue (units, rate plans,
# prices) behind its admin screen, which this hook fills through the same bridge the screen uses, as the
# owner. The bookings go in as a guest would make them: search, choose a rate, enter details, "Pay at
# hotel". The hotel is fictional. Dates are relative to the day the template is built, so rebuild the
# template now and then to keep the sample bookings in the future.
#
# Not seeded, and why:
#  - Online check-in: the guest's link exists only inside the pre-arrival email, and a demo sends no email.
#  - Paid rate plans: they would charge through Stripe, and the demo allows no outbound request.

# Beyond what the kit grants itself, the popups plugin asks for site.scripts (the kit's dry run lists it).
KIT_GRANTS="popups:site.scripts"
VERIFY_PATHS=(/ /rooms /rooms/garden-room /rooms/harbour-room /rooms/family-suite /offers /book /my-booking /about /dining /location /gallery /faq /policies /contact /privacy)

# The same-origin headers the public forms need from a script (a browser sends them itself).
HOTEL_H=(-H "Origin: $BASE" -H 'Sec-Fetch-Site: same-origin')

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

# hotel_room SLUG NAME BEDS VIEW M2 ADULTS CHILDREN AMENITIES HIGHLIGHT: a published room. The plugin mirrors a room
# into its catalogue when the room is saved by the running server (the command line does not tell it), so
# the room is saved once more through the admin form, as an owner pressing Save.
hotel_room() {
  local slug=$1 name=$2 beds=$3 view=$4 m2=$5 adults=$6 children=$7 amen=$8 high=$9 id js
  js=$(printf '"%s"' "$amen" | sed 's/|/","/g')
  mk room "$slug" "$name" "{\"beds\":\"$beds\",\"view\":\"$view\",\"size_m2\":$m2,\"max_adults\":$adults,\"max_children\":$children,\"amenities\":[$js],\"highlights\":[\"$high\"]}"
  id=$("$BIN" entity list --schema room 2>/dev/null | awk -v s="$slug" '$4 == s { print $1 }')
  [ -n "$id" ] || { echo "note: room $slug was not created" >&2; return 0; }
  form "/admin/entities/$id" "name=$name" "slug=$slug" "status=published" "attr.beds=$beds" "attr.view=$view" "attr.size_m2=$m2" \
    "attr.max_adults=$adults" "attr.max_children=$children" "_present.attr.amenities=1" "attr.amenities=${amen//|/$'\n'}" \
    "_present.attr.highlights=1" "attr.highlights=$high" "_present.attr.gallery=1" >/dev/null
}

# hotel_book ROOM_ID NAME EMAIL FROM_DAYS NIGHTS ADULTS: a guest books on the public pages and chooses "Pay at hotel".
# The pages carry a signed time stamp: a form sent within a few seconds of its render counts as a bot.
hotel_book() {
  local rid=$1 name=$2 email=$3 from=$4 nights=$5 adults=$6 ci co pg ft loc t g
  g=$(mktemp); ci=$(hotel_day "$from"); co=$(hotel_day $((from + nights)))
  pg=$(curl -s -c "$g" -b "$g" "$BASE/book?adults=$adults&checkin=$ci&checkout=$co&children=0&room=$rid")
  ft=$(printf '%s' "$pg" | grep -o 'name="ft" value="[^"]*"' | head -1 | cut -d'"' -f4)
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
  case "$loc" in *'/book/confirmed'*) echo "booking: $name, $ci to $co" ;; *) echo "note: the booking of $name was not confirmed ($loc)" >&2 ;; esac
  rm -f "$g"
}

seed_content() {
  local i
  # The plugin's admin route answers a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    hotel_bridge GET /admin/status "" | grep -q 'room_types' && break
    sleep 1
  done

  # The booking pages open only with payment keys saved; the keys are placeholders (a demo makes no outbound
  # request) and the one rate plan below is "Pay at hotel", so nothing is ever charged.
  "$BIN" plugin settings set stay-booking hotel_name="Harbour Rest" currency=EUR timezone=UTC allow_pay_at_hotel=true \
    contact_email=front-desk@example.invalid phone="+00 000 0000" address="1 Example Quay, Exampleton" \
    stripe_secret_key="$(printf 'sk_%s_%s' test DemoPlaceholderNotARealKey0)" stripe_webhook_secret="$(printf 'whsec_%s' DemoPlaceholder0000)" >/dev/null 2>&1 \
    || echo "note: the stay-booking settings were not saved" >&2
  echo "note: online check-in not seeded: the guest's link exists only in the pre-arrival email, and a demo sends no email" >&2
  echo "note: paid rate plans not seeded: they charge through Stripe, which a demo cannot reach" >&2

  hotel_room garden-room "Garden room" "1 double bed" Garden 22 2 1 "Wi-Fi|Rain shower|Writing desk" "Opens onto the garden"
  hotel_room harbour-room "Harbour room" "1 king bed" Harbour 26 3 1 "Wi-Fi|Bathtub|Sea-facing balcony|Coffee machine" "Morning light over the water"
  hotel_room family-suite "Family suite" "1 double bed and 2 singles" Courtyard 38 4 2 "Wi-Fi|Two bathrooms|Kitchenette" "Room for the whole family"

  # Wait until the plugin has mirrored the three rooms.
  for ((i = 0; i < 30; i++)); do
    [ "$(hotel_bridge GET /admin/status "" | grep -o 'room_types[^0-9]*[0-9]*' | grep -o '[0-9]*$')" = 3 ] && break
    sleep 1
  done

  mk offer long-stay "Stay four nights, pay three" "{\"summary\":\"Book four nights in any room and the fourth is on us.\",\"valid_from\":\"$(hotel_day 0)\",\"valid_to\":\"$(hotel_day 180)\",\"rate_code\":\"flex\"}"
  mk offer midweek "Midweek escape" "{\"summary\":\"Arrive on a Sunday, Monday or Tuesday and enjoy a late check-out.\",\"valid_from\":\"$(hotel_day 0)\",\"valid_to\":\"$(hotel_day 180)\",\"rate_code\":\"flex\"}"

  # The catalogue: rooms to sell, one flexible rate paid at the hotel, a price per night by number of adults.
  hotel_rates rate_plan '{"code":"flex","name":"Flexible rate","payment_mode":"pay_at_hotel","deposit_percent":0,"child_supplement_cents":0,"extra_adult_cents":0,"cancel_days_before":2,"active":true}'
  local g h f
  g=$("$BIN" entity list --schema room 2>/dev/null | awk '$4 == "garden-room" { print $1 }')
  h=$("$BIN" entity list --schema room 2>/dev/null | awk '$4 == "harbour-room" { print $1 }')
  f=$("$BIN" entity list --schema room 2>/dev/null | awk '$4 == "family-suite" { print $1 }')
  hotel_rates unit "{\"room_type_id\":\"$g\",\"label\":\"G1\",\"active\":true}"
  hotel_rates unit "{\"room_type_id\":\"$g\",\"label\":\"G2\",\"active\":true}"
  hotel_rates unit "{\"room_type_id\":\"$h\",\"label\":\"H1\",\"active\":true}"
  hotel_rates unit "{\"room_type_id\":\"$h\",\"label\":\"H2\",\"active\":true}"
  hotel_rates unit "{\"room_type_id\":\"$f\",\"label\":\"F1\",\"active\":true}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$g\",\"season_id\":null,\"adults\":1,\"cents\":11000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$g\",\"season_id\":null,\"adults\":2,\"cents\":13000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$h\",\"season_id\":null,\"adults\":1,\"cents\":14000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$h\",\"season_id\":null,\"adults\":2,\"cents\":16000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$h\",\"season_id\":null,\"adults\":3,\"cents\":19000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$f\",\"season_id\":null,\"adults\":2,\"cents\":21000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$f\",\"season_id\":null,\"adults\":3,\"cents\":24000}"
  hotel_rates price "{\"rate_plan_id\":1,\"room_type_id\":\"$f\",\"season_id\":null,\"adults\":4,\"cents\":27000}"

  # Four guests book on the public pages (one room type twice, so the second guest gets the second room).
  hotel_book "$g" "Ada Visitor" ada@example.invalid 30 2 2
  hotel_book "$g" "Margaret Visitor" margaret@example.invalid 30 2 2
  hotel_book "$h" "Grace Visitor" grace@example.invalid 45 3 2
  hotel_book "$f" "Linus Visitor" linus@example.invalid 20 3 3
}
