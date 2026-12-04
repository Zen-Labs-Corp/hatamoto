# deploy/demo/hotel/seed.sh - sample content for the hotel demo. Sourced by scripts/demo-seed-kit.sh hotel
# (contract in that script's header); it is not run on its own.
#
# The rooms are content entries; the stay-booking plugin keeps its own catalogue (units, rate plans,
# prices) behind its admin screen, which this hook fills through the same bridge the screen uses, as the
# owner. The bookings go in as a guest would make them: search, choose a rate, enter details, "Pay at
# hotel". One guest then completes online check-in from the link on the confirmation page, as a guest
# would. The hotel is fictional. Dates are relative to the day the template is built, so rebuild the
# template now and then to keep the sample bookings in the future.
#
# Not seeded, and why:
#  - Paid rate plans: they would charge through Stripe, and the demo allows no outbound request.

# Beyond what the kit grants itself, the popups plugin asks for site.scripts (the kit's dry run lists it).
KIT_GRANTS="popups:site.scripts"
VERIFY_PATHS=(/ /rooms /rooms/garden-room /rooms/harbour-room /rooms/family-suite /offers /book /my-booking /about /dining /location /gallery /faq /policies /contact /privacy)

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

# hotel_room SLUG NAME BEDS VIEW M2 ADULTS CHILDREN AMENITIES HIGHLIGHT: a published room. The plugin copies a room
# made by the command line into its catalogue on the next booking page view, so no second save is needed.
hotel_room() {
  local slug=$1 name=$2 beds=$3 view=$4 m2=$5 adults=$6 children=$7 amen=$8 high=$9 js
  js=$(printf '"%s"' "$amen" | sed 's/|/","/g')
  mk room "$slug" "$name" "{\"beds\":\"$beds\",\"view\":\"$view\",\"size_m2\":$m2,\"max_adults\":$adults,\"max_children\":$children,\"amenities\":[$js],\"highlights\":[\"$high\"]}"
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
  local rid=$1 name=$2 email=$3 from=$4 nights=$5 adults=$6 checkin=${7:-} ci co pg ft loc t g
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
  case "$loc" in
    *'/book/confirmed'*)
      echo "booking: $name, $ci to $co"; HOTEL_BOOKED=$((HOTEL_BOOKED + 1))
      [ -z "$checkin" ] || hotel_checkin "$g" "$loc" "$name" "$adults" ;;
    *) echo "note: the booking of $name was not confirmed ($loc)" >&2 ;;
  esac
  rm -f "$g"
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
  err=$("$BIN" plugin settings set stay-booking hotel_name="Harbour Rest" currency=EUR timezone=UTC allow_pay_at_hotel=true \
    checkin_preset=basic contact_email=front-desk@example.invalid phone="+00 000 0000" address="1 Example Quay, Exampleton" 2>&1) \
    || die "the stay-booking settings were not saved: $err"

  hotel_room garden-room "Garden room" "1 double bed" Garden 22 2 1 "Wi-Fi|Rain shower|Writing desk" "Opens onto the garden"
  hotel_room harbour-room "Harbour room" "1 king bed" Harbour 26 3 1 "Wi-Fi|Bathtub|Sea-facing balcony|Coffee machine" "Morning light over the water"
  hotel_room family-suite "Family suite" "1 double bed and 2 singles" Courtyard 38 4 2 "Wi-Fi|Two bathrooms|Kitchenette" "Room for the whole family"

  # The plugin copies the rooms into its catalogue on the next booking page view: view it, then wait for the three.
  for ((i = 0; ; i++)); do
    curl -s -o /dev/null "$BASE/book"
    [ "$(hotel_bridge GET /admin/status "" | grep -o 'room_types[^0-9]*[0-9]*' | grep -o '[0-9]*$')" = 3 ] && break
    [ "$i" -lt 30 ] || die "stay-booking did not list the 3 rooms within 30 s"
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
  HOTEL_BOOKED=0 HOTEL_CHECKED_IN=0
  hotel_book "$g" "Ada Visitor" ada@example.invalid 30 2 2 checkin
  hotel_book "$g" "Margaret Visitor" margaret@example.invalid 30 2 2
  hotel_book "$h" "Grace Visitor" grace@example.invalid 45 3 2
  hotel_book "$f" "Linus Visitor" linus@example.invalid 20 3 3
  echo "rooms 3 (synced, no re-save), bookings $HOTEL_BOOKED, online check-in $HOTEL_CHECKED_IN"
  [ "$HOTEL_BOOKED" = 4 ] && [ "$HOTEL_CHECKED_IN" = 1 ] \
    || die "seeded $HOTEL_BOOKED of 4 bookings and $HOTEL_CHECKED_IN of 1 online check-ins (see the notes above)"
}
