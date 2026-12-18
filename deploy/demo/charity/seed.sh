# deploy/demo/charity/seed.sh - sample content for the charity demo. Sourced by scripts/demo-seed-kit.sh charity
# (contract in that script's header); it is not run on its own.
#
# Willowbank Community Trust is an invented charity: a food bank, a warm space, a repair cafe and a youth club. The seed
# makes 4 causes, 3 campaigns, 2 impact reports and 4 volunteer roles with `hatamoto entity create`, and replaces the
# kit's placeholder page text, the home page's hero line and its four numbers through the REST API with a short-lived key
# that is revoked at the end, also when a write failed. The text is in content.json. Needs python3.
#
# Not seeded, and why:
#  - Gifts and refunds: they need Stripe, and the demo allows no outbound request, so Donate ends in the plugin's own message.
#  - Receipts and form alerts: no email leaves the demo.
#  - Photos and report PDFs: none are licensed for the demo.
#
# The kit grants every permission of its own plugins itself.
KIT_GRANTS=""
VERIFY_PATHS=(/ /donate /about /get-involved /faq /contact /causes /causes/food-bank /campaigns /campaigns/winter-warmth /impact /impact/2025 /volunteer /volunteer/food-bank-sorter)

SITE="Willowbank Community Trust"
CH_DIR=$(dirname "${BASH_SOURCE[0]}")
CH_CONTENT=${CH_CONTENT:-$CH_DIR/content.json}
CH_PY=$CH_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the charity seed needs python3"
[ -r "$CH_CONTENT" ] || die "no $CH_CONTENT"

# ch_revoke_key ID: revoke the API key the writes used; fail unless the key list shows it revoked.
ch_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}

# ch_make GROUP SCHEMA: create and publish every entry of GROUP.
ch_make() {
  local name slug attrs
  while IFS=$'\t' read -r name slug attrs; do
    "$BIN" entity create --schema "$2" --name "$name" --slug "$slug" --publish --attributes "$attrs" >/dev/null 2>"$work/err" \
      || die "could not create $2 '$name': $(tail -1 "$work/err" | cut -c1-300)"
  done < <(python3 "$CH_PY" entities "$CH_CONTENT" "$1")
}

seed_content() {
  local work kf made kid out
  work=$(mktemp -d)
  ch_make causes cause
  ch_make campaigns campaign
  ch_make reports report
  ch_make roles role
  "$BIN" entity list --schema page --limit 200 >"$work/ents.tsv" 2>/dev/null
  "$BIN" entity list --schema charity-page --limit 200 >>"$work/ents.tsv" 2>/dev/null

  kf=$(mktemp -u)
  # No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported (${made:0:200})"
    ch_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(CHARITY_KEY_FILE=$kf python3 "$CH_PY" apply "$CH_CONTENT" "$work/ents.tsv" "$BASE" 2>&1)
  rm -f "$kf"
  ch_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in "14 pages written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
  rm -rf "$work"

  # The pages must read clean and the lists must show the entries, or the template is not copied.
  local p h
  for p in "${VERIFY_PATHS[@]}"; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
  done
  h=$(curl -s "$BASE/causes");    for p in "Food bank" "Warm space" "Repair cafe" "Youth club"; do printf '%s' "$h" | grep -qF "$p" || die "/causes does not list $p"; done
  h=$(curl -s "$BASE/campaigns"); printf '%s' "$h" | grep -qF "Winter warmth appeal" || die "/campaigns does not list the appeals"
  h=$(curl -s "$BASE/")
  printf '%s' "$h" | grep -qF "4820" || printf '%s' "$h" | grep -qF "4,820" || die "the home page does not show the numbers"
  echo "note: charity: gifts need Stripe (blocked) and mail is off; no photos or report PDFs are seeded"
}
