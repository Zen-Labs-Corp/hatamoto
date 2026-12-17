# deploy/demo/directory/seed.sh - sample content for the directory demo. Sourced by scripts/demo-seed-kit.sh directory
# (contract in that script's header); it is not run on its own.
#
# Meridian Bay is an invented coastal town: 4 areas, 6 categories and 12 businesses, made with `hatamoto entity create`
# (areas and categories first, since a business links to them by id). Every name, address and number is invented, and
# no photos are added. The kit brings its own pages, menus and forms and its theme settings.
#
# Not seeded, and why:
#  - Reviews, claims and featured spots: claims and paid spots need an email or Stripe, and the demo allows neither.
#  - Photos: none are licensed for the demo; the cards show the theme's placeholder.
#  - Map tiles load from a third-party server, which the demo's content policy blocks.
KIT_GRANTS=""
VERIFY_PATHS=(/ /search /categories /areas /about /contact /places/saltwick-bakery /category/cafes-bakeries /area/old-harbour)
SITE="Meridian Bay Directory"
command -v python3 >/dev/null 2>&1 || die "the directory seed needs python3"

# dir_make SCHEMA NAME JSON: create and publish one entry; print its id.
dir_make() {
  local out id
  out=$("$BIN" entity create --schema "$1" --name "$2" --publish --attributes "$3" 2>&1) || { echo "could not create $1 '$2': $(printf '%s' "$out" | tail -1 | cut -c1-300)" >&2; return 1; }
  id=$(printf '%s' "$out" | python3 -c 'import json, sys; print(json.load(sys.stdin)["id"])') || { echo "no id for $1 '$2'" >&2; return 1; }
  printf '%s' "$id"
}

seed_content() {
  local -A area cat
  local n t i
  # name|intro|latitude|longitude
  while IFS='|' read -r n t la lo; do
    area[$n]=$(dir_make area "$n" "$(python3 -c 'import json, sys; print(json.dumps({"intro": sys.argv[1], "latitude": float(sys.argv[2]), "longitude": float(sys.argv[3])}))' "$t" "$la" "$lo")") || die "area failed"
  done <<'LIST'
Old Harbour|Fish market, chandlers and the oldest pubs in Meridian Bay.|50.1010|-4.9510
Station Quarter|Shops and offices around the railway station.|50.1060|-4.9400
Northgate|Family streets with a small high street.|50.1150|-4.9470
Lantern Hill|Galleries, cafes and the view over the bay.|50.1090|-4.9570
LIST
  # name|intro|schema_type
  while IFS='|' read -r n t st; do
    cat[$n]=$(dir_make category "$n" "$(python3 -c 'import json, sys; print(json.dumps({"intro": sys.argv[1], "schema_type": sys.argv[2]}))' "$t" "$st")") || die "category failed"
  done <<'LIST'
Cafes & bakeries|Coffee, bread and cake.|CafeOrCoffeeShop
Restaurants|Sit-down meals, from chip shops to tasting menus.|Restaurant
Shops|Independent shops for everyday and for presents.|Store
Trades & repairs|Plumbers, electricians and people who fix things.|Plumber
Health & beauty|Hairdressers, physios and wellbeing.|HairSalon
Arts & leisure|Galleries, studios and things to do on a wet day.|LocalBusiness
LIST
  # name|area|category|town summary|phone|price|featured|postcode|address
  local i=0
  while IFS='|' read -r n a c s ph pr ft pc ad; do
    i=$((i + 1))
    dir_make listing "$n" "$(python3 - "$n" "${area[$a]}" "${cat[$c]}" "$s" "$ph" "$pr" "$ft" "$pc" "$ad" "$i" <<'PY'
import json, sys
n, a, c, s, ph, pr, ft, pc, ad, i = sys.argv[1:]
hours = [{"day": d, "opens": "09:00", "closes": "17:30"} for d in ("mon", "tue", "wed", "thu", "fri")]
hours += [{"day": "sat", "opens": "09:00", "closes": "16:00"}, {"day": "sun", "closed": True}]
print(json.dumps({
    "area": [a], "categories": [c], "town": "Meridian Bay", "country": "GB", "postcode": pc, "address_line": ad,
    "summary": s, "body": "<p>%s</p><p>%s is an invented business in an invented town, made for this demo.</p>" % (s, n),
    "phone": ph, "price_range": pr, "featured": ft == "yes", "hours": hours, "trading_status": "open",
    "latitude": 50.10 + int(i) * 0.002, "longitude": -4.95 + int(i) * 0.002,
}))
PY
)" >/dev/null || die "listing '$n' failed"
  done <<'LIST'
Saltwick Bakery|Old Harbour|Cafes & bakeries|Sourdough, buns and a good flat white from a two-person bakery on the quay.|01632 960101|£|yes|MB1 1AA|3 Quay Street
Lantern Coffee|Lantern Hill|Cafes & bakeries|Single-origin coffee and toasties with a window onto the bay.|01632 960102|££|no|MB2 4HL|12 Hill Road
The Brine Room|Old Harbour|Restaurants|Seafood landed that morning, cooked simply.|01632 960103|£££|yes|MB1 1AB|1 Fish Wharf
Northgate Chippy|Northgate|Restaurants|Fish and chips since 1974, with mushy peas on request.|01632 960104|£|no|MB3 2NG|44 High Street
Pennywhistle Books|Station Quarter|Shops|New and second-hand books, with a corner for local writers.|01632 960105|££|no|MB4 3ST|7 Platform Lane
Tide & Thread|Lantern Hill|Shops|Knitwear and haberdashery for people who still mend things.|01632 960106|££|no|MB2 4HM|18 Hill Road
Harbour Plumbing Co|Station Quarter|Trades & repairs|Boilers, leaks and bathrooms; callouts the same day.|01632 960107|££|no|MB4 3SU|Unit 2, Depot Yard
Bright Spark Electrical|Northgate|Trades & repairs|Rewires, fuse boards and test certificates for landlords.|01632 960108|££|no|MB3 2NH|9 Mill Close
Salt & Stone Hair|Old Harbour|Health & beauty|Cuts, colour and beard trims in a former net loft.|01632 960109|££|yes|MB1 1AC|5 Net Loft Row
Bayside Physio|Northgate|Health & beauty|Sports injuries and back pain, with evening appointments.|01632 960110|£££|no|MB3 2NJ|21 Chapel Street
Kestrel Gallery|Lantern Hill|Arts & leisure|Changing shows of local painters, prints and ceramics.|01632 960111|£|no|MB2 4HN|2 Observatory Walk
Clay & Kiln Studio|Station Quarter|Arts & leisure|Drop-in pottery sessions and a shop of glazed pieces.|01632 960112|££|no|MB4 3SV|Arch 6, Viaduct Road
LIST
  # The listings plugin indexes command-line entries about a minute later: wait until the search page lists them.
  local t0=$SECONDS
  until curl -fsS "$BASE/search" 2>/dev/null | grep -q "Saltwick Bakery"; do
    [ $((SECONDS - t0)) -lt 240 ] || die "the search page does not list the places after 240 s"
    sleep 5
  done
  echo "search lists the places after $((SECONDS - t0)) s"
  echo "note: directory: no photos, reviews, claims or featured-spot payments are seeded; map tiles are blocked in demo mode"
}
