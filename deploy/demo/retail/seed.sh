# deploy/demo/retail/seed.sh - sample content for the retail demo. Sourced by scripts/demo-seed-kit.sh retail
# (contract in that script's header); it is not run on its own.
#
# The shop is Harrow Lane Goods, an invented homeware and larder shop with one street shop: 16 products in 4
# categories (variants, a collection-only product, an age-confirm product, a no-withdrawal product), the kit's pages
# with the shop's copy, delivery zones, one collection point and stock counted for every variant. The text is in
# content.json and the images are drawn by seed.py (no files to license). Needs python3 and curl.
#
# How it writes, by what each step needs:
#  - products: `hatamoto entity create` (price, variants and the rest of the contract's fields inside the attributes);
#  - the kit's pages (home, about, delivery, ...): the REST API with a short-lived key that is revoked at the end,
#    also when a write failed. The cart, checkout and order pages are left as the kit made them: the cart plugin
#    replaces their text;
#  - categories and the link from a product to its category: the admin forms, as the owner;
#  - stock, delivery zones and the collection point: the cart plugin's own admin routes, as its screens make them.
#    The plugin sells nothing until a variant is counted, so every variant gets a count (a few low, one sold out);
#  - the plugin's settings: `hatamoto plugin settings set`.
#
# Stripe is in test mode only. The two Stripe settings hold placeholder values in test format, made at run time
# (never a literal key in a file): they switch on the test-mode notice and the on-site pay step. The demo mode
# turns plugins' http.fetch off, so "Pay" ends in the plugin's own "could not start the payment" message: no charge,
# no call to Stripe.
#
# Not seeded, and why:
#  - Publication dates: no way to set one without database access, so every product is dated the day the template is
#    built. They are created oldest first, so "New in" keeps the order of content.json.
#  - Menus: the kit's own header and footer menus already hold the same links, and the kit's wins.
#  - Payment, order emails, reviews, the newsletter and social feeds: they need Stripe, an email provider or another
#    outside service, and the demo allows no outbound request.
KIT_GRANTS=""
VERIFY_PATHS=(/ /shop /products/waffle-tea-towel /products/cast-iron-casserole /products/hedgerow-sloe-gin /category/kitchen /cart /checkout /visit /delivery-and-returns /about /faq /terms-of-sale)

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
# DEMO_SITE_NAME is ignored for this kit: the hook sets the shop name.
SITE="Harrow Lane Goods"
SHOP_TAGLINE="Homeware and larder, made well."
SHOP_PRODUCTS=16

SHOP_DIR=$(dirname "${BASH_SOURCE[0]}")
SHOP_CONTENT=${SHOP_CONTENT:-$SHOP_DIR/content.json}
SHOP_PY=$SHOP_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the retail seed needs python3"
[ -r "$SHOP_CONTENT" ] || die "no $SHOP_CONTENT"
[ -r "$SHOP_PY" ] || die "no $SHOP_PY"

# shop_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
shop_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# shop_upload FILE: upload one image through the admin as the owner and print its /media/... URL (nothing on failure).
shop_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=image/png" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# shop_images DIR MAPFILE: draw the images, upload them and write "name<TAB>URL" lines. A template without
# images must not ship, so a failed upload stops the seed.
shop_images() {
  local f b u t n=0
  python3 "$SHOP_PY" images "$1" "$SHOP_CONTENT" >/dev/null || die "could not draw the images"
  : >"$2"
  for f in "$1"/*.png; do
    b=$(basename "$f"); u=""
    # A busy machine can take longer than the server allows for an upload: try an image up to three times.
    for ((t = 0; t < 3; t++)); do
      u=$(shop_upload "$f")
      case "$u" in /media/*|http*) break ;; esac
    done
    case "$u" in /media/*|http*) printf '%s\t%s\n' "$b" "$u" >>"$2"; n=$((n + 1)) ;; *) die "the image $b was not uploaded" ;; esac
  done
  [ "$n" -eq 21 ] || die "uploaded $n images, expected 21"
  echo "images uploaded: $n"
}

# shop_bridge METHOD PATH JSON: one call to the cart plugin's own admin route, as its admin screen makes it.
shop_bridge() {
  local body=${3//\"/\\\"}
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -H 'Content-Type: application/json' \
    --data "{\"op\":\"route\",\"method\":\"$1\",\"path\":\"$2\",\"body\":\"$body\"}" "$BASE/admin/plugins/cart/bridge"
}

# shop_post PATH JSON: a bridge POST that must answer ok.
shop_post() {
  local out; out=$(shop_bridge POST "$1" "$2")
  case "$out" in *'ok\":true'*) ;; *) die "the cart's $1 refused $2: ${out:0:200}" ;; esac
}

# shop_revoke_key ID: revoke the API key the writes used, so the template keeps none that works. The key list
# must show the key as revoked afterwards; if it does not, this fails and the seed stops (a failed seed keeps the old
# template, a template with a live owner key must never be copied).
shop_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}

# shop_entities FILE: the owner's view of every entity the seed touches (id, status, schema, slug, name per line).
shop_entities() {
  local s
  : >"$1"
  for s in product page; do "$BIN" entity list --schema "$s" --limit 200 2>/dev/null >>"$1"; done
}

# shop_term_id NAME: the id of a category, from the taxonomy screen.
shop_term_id() {
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/taxonomies" | grep -oE "terms/[0-9a-f-]{36}\">$1<" | head -1 | grep -oE '[0-9a-f-]{36}'
}

# shop_rand N: N random letters and digits.
shop_rand() { python3 -c 'import secrets, string, sys; print("".join(secrets.choice(string.ascii_letters + string.digits) for _ in range(int(sys.argv[1]))))' "$1"; }

# shop_write PLAN MAP ENTITIES: the kit's pages, through the REST API with a short-lived key, revoked at the end
# whatever happened.
shop_write() {
  local kf made kid out
  kf=$(mktemp -u)
  # The key id comes from the success line, or from the error that says the key was created but the file was not
  # written. No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported: check Settings, API keys for a demo-seed key (${made:0:200})"
    shop_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(RETAIL_KEY_FILE=$kf python3 "$SHOP_PY" apply "$SHOP_CONTENT" "$2" "$3" "$BASE" 2>&1)
  rm -f "$kf"
  shop_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in "10 entities written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
}

# shop_check: stop the seed when the shop does not look right, so a broken template is never copied.
shop_check() {
  local h p n slug cj code
  # The shop lists every product, and each product page has its buy box.
  # The archive pages by 12, so the second page counts too.
  n=$(curl -s "$BASE/shop" "$BASE/shop?page=2" | grep -oE 'href="/products/[a-z0-9-]+"' | sort -u | wc -l)
  [ "$n" -ge "$SHOP_PRODUCTS" ] || die "/shop lists $n products, expected $SHOP_PRODUCTS"
  while IFS= read -r slug; do
    h=$(curl -s "$BASE/products/$slug")
    printf '%s' "$h" | grep -q 'action="/p/cart/add"' || die "/products/$slug has no buy box"
  done < <(python3 -c 'import json, sys; [print(p["slug"]) for p in json.load(open(sys.argv[1]))["products"]]' "$SHOP_CONTENT")
  # No page keeps placeholder text or a section the theme cannot draw.
  for p in / /about /visit /contact /trade /faq /delivery-and-returns /terms-of-sale /privacy /withdrawal /cart /checkout /shop; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! printf '%s' "$h" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
  done
  # A visitor's cart: with a line in it the checkout offers delivery and collection.
  cj=$(mktemp)
  code=$(curl -s -o /dev/null -w '%{http_code}' -c "$cj" -b "$cj" -H "Origin: $BASE" -H 'Sec-Fetch-Site: same-origin' \
    --data-urlencode "entry=$SHOP_CHECK_ID" --data-urlencode "variant=" --data-urlencode "qty=1" "$BASE/p/cart/add")
  case "$code" in 200|302|303) ;; *) rm -f "$cj"; die "adding to the cart answered $code" ;; esac
  h=$(curl -s -b "$cj" -c "$cj" "$BASE/checkout")
  rm -f "$cj"
  printf '%s' "$h" | grep -q 'name="method" value="rate:' || die "the checkout has no delivery choice"
  printf '%s' "$h" | grep -q 'name="method" value="pickup:' || die "the checkout has no collection choice"
  printf '%s' "$h" | grep -qF 'Test mode: no real payments.' || die "the checkout does not say it is in test mode"
  echo "shop checked: $n products listed, buy boxes, no placeholder text, checkout offers delivery and collection in test mode"
}

seed_content() {
  local work plan map ents kind sch slug name extra id tid n i line sk wh err
  work=$(mktemp -d); plan=$work/plan.tsv; map=$work/media.tsv; ents=$work/entities.tsv

  shop_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=UTC" "tagline=$SHOP_TAGLINE"

  shop_images "$work" "$map"
  python3 "$SHOP_PY" plan "$SHOP_CONTENT" "$map" >"$plan" || die "could not read $SHOP_CONTENT"

  # Products, oldest first. mk reports a failure and goes on: the check below stops the seed.
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    mk "$sch" "$slug" "$name" "$extra" >/dev/null
  done <"$plan"
  shop_entities "$ents"
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    awk -F'\t' -v s="$sch" -v g="$slug" '$3 == s && $4 == g { f = 1 } END { exit !f }' "$ents" || die "$sch $slug was not created"
  done <"$plan"

  # Categories, then each product into its own. The entity form is the one an editor saves, so only the terms change.
  while IFS=$'\t' read -r slug name; do
    shop_form /admin/settings/taxonomies/terms "kind=category" "name=$name" "slug=$slug"
  done < <(python3 -c 'import json, sys; [print(c["slug"] + "\t" + c["name"]) for c in json.load(open(sys.argv[1]))["categories"]]' "$SHOP_CONTENT")
  n=0
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = T ] || continue
    id=$(awk -F'\t' -v g="$slug" '$3 == "product" && $4 == g { print $1 }' "$ents")
    tid=$(shop_term_id "${extra^}")
    [ -n "$id" ] && [ -n "$tid" ] || die "no id for product $slug or category $extra"
    shop_form "/admin/entities/$id" "name=$name" "slug=$slug" "status=published" "_terms=1" "term=$tid"
    n=$((n + 1))
  done <"$plan"
  [ "$n" -eq "$SHOP_PRODUCTS" ] || die "put $n products into a category, expected $SHOP_PRODUCTS"
  # A form that answers 200 may have saved nothing: each product must be listed on its category page.
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = T ] || continue
    curl -s "$BASE/category/$extra" | grep -qF "/products/$slug" || die "product $slug is not listed in category $extra"
  done <"$plan"
  SHOP_CHECK_ID=$(awk -F'\t' '$3 == "product" && $4 == "wildflower-honey" { print $1 }' "$ents")

  shop_write "$plan" "$map" "$ents"

  # The cart plugin's routes answer a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    shop_bridge GET /admin/stock "" | grep -q 'rows' && break
    sleep 1
  done

  # The shop's settings. The Stripe values are placeholders in test format, made now: test mode only, never a real key.
  sk="sk_test_$(shop_rand 24)"; wh="whsec_$(shop_rand 32)"
  eval "$(python3 - "$SHOP_CONTENT" <<'PY'
import json, shlex, sys
s = json.load(open(sys.argv[1]))["shop"]
print("SHOP_SETTINGS=(%s)" % " ".join(shlex.quote(a) for a in (
    "shop_country=" + s["country"], "currency=" + s["currency"], "order_prefix=" + s["order_prefix"],
    "terms_path=" + s["terms_path"], "return_days=%d" % s["return_days"], "return_address=" + s["return_address"],
    "low_stock_threshold=%d" % s["low_stock_threshold"])))
PY
)"
  settings_set cart "${SHOP_SETTINGS[@]}" shop_name="$SITE" sender_name="$SITE" owner_email="$EMAIL" \
    stripe_secret_key="$sk" stripe_webhook_secret="$wh" \
    || { err=${SETTINGS_ERR//$sk/***}; die "the cart settings were not saved: ${err//$wh/***}"; }

  # Delivery zones and the collection point, then the count of every variant.
  while IFS= read -r line; do shop_post /admin/zones "$line"; done < <(python3 "$SHOP_PY" zones "$SHOP_CONTENT")
  while IFS= read -r line; do shop_post /admin/pickups "$line"; done < <(python3 "$SHOP_PY" pickups "$SHOP_CONTENT")
  n=0
  while IFS= read -r line; do shop_post /admin/stock "$line"; n=$((n + 1)); done < <(python3 "$SHOP_PY" stock "$SHOP_CONTENT" "$ents")
  shop_bridge GET /admin/stock "" | python3 -c 'import json, sys; r = json.loads(json.load(sys.stdin)["body"])["rows"]; sys.exit(0 if r and all(x["on_hand"] is not None for x in r) else 1)' \
    || die "a variant has no stock count"
  echo "stock counted: $n variants; delivery zones, collection point and test-mode Stripe settings saved"
  echo "note: publication dates are the day of the build; the kit's menus are kept as they are; payment does not start (no outbound request), no order mail, no reviews or social feeds" >&2

  shop_check
  rm -rf "$work"
}
