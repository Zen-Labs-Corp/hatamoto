# deploy/demo/realty/seed.sh - sample content for the realty demo. Sourced by scripts/demo-seed-kit.sh realty
# (contract in that script's header); it is not run on its own.
#
# The agency is Harbour & Vale, an invented estate and letting agency: 3 agents, 3 areas and 14 homes for sale and to
# rent (available, under offer, sold subject to contract, let agreed, sold, let). The homes, agents, areas and photos are
# site/seed.json and site/media/, the realty site type of the themes repository, vendored here (site.pin names the
# commit, check-site-sync.sh compares the copy with it). The photos and floorplans are drawings made for that repository
# (site/media/CREDITS.md), so no licence applies. The text of the kit's pages is content.json. Needs python3, curl and psql.
#
# How it writes, by what each step needs:
#  - the agency's name and tagline: the admin form, as the owner;
#  - the settings of the listings plugin: `hatamoto plugin settings set`;
#  - agents, areas and homes: `hatamoto entity create` (homes after the agents and areas they link to);
#  - the text of the kit's pages: the REST API with a short-lived key that is revoked at the end, also when a write
#    failed. Only the placeholder text is replaced; every plugin block of the kit stays;
#  - publication dates: one psql transaction, right after the homes are made (seed.py sql).
#
# Not seeded, and why:
#  - The office map on the Contact page: it needs the office address turned into a point by an outbound request.
#  - Reviews, the CRM, the alert channel and the newsletter: they need keys or mail providers the demo does not have.
#
# Mail: demo mode switches all mail off, so an enquiry, a valuation request or an alert sign-up is stored (the listings
# plugin's Enquiries tab and Forms > submissions show it) and its mail is dropped, with a line in the server log.
#
# Beyond what the kit grants itself, listings and appointments ask for site.scripts and listings for client.key.
KIT_GRANTS="listings:site.scripts,appointments:site.scripts,listings:client.key"

RL_DIR=$(dirname "${BASH_SOURCE[0]}")
RL_SEED=${RL_SEED:-$RL_DIR/site/seed.json}
RL_CONTENT=${RL_CONTENT:-$RL_DIR/content.json}
RL_PY=$RL_DIR/seed.py
command -v python3 >/dev/null 2>&1 || die "the realty seed needs python3"
command -v "${PSQL:-psql}" >/dev/null 2>&1 \
  || die "the realty seed needs psql (the PostgreSQL client) to date the entries: install it or set PSQL"
[ -r "$RL_SEED" ] && [ -r "$RL_CONTENT" ] && [ -r "$RL_PY" ] || die "no $RL_SEED, $RL_CONTENT or $RL_PY"

# The demo-seed-kit.sh wizard reads SITE after this hook is sourced.
# DEMO_SITE_NAME is ignored for this kit: the hook sets the agency's name.
SITE=$(python3 "$RL_PY" get "$RL_SEED" site.name) || die "cannot read $RL_SEED"
RL_TAGLINE=$(python3 "$RL_PY" get "$RL_SEED" site.tagline) || die "cannot read the tagline of $RL_SEED"
mapfile -t VERIFY_PATHS < <(python3 "$RL_PY" paths "$RL_SEED")
[ "${VERIFY_PATHS[0]:-}" = / ] || die "no verify paths from $RL_SEED"

# rl_form PATH FIELD...: post one admin form and stop unless it answers with the redirect or the page.
rl_form() {
  local out; out=$(form "$@")
  case "$out" in *" 303"|*" 200") ;; *) die "the form $1 answered: $out" ;; esac
}

# rl_upload FILE MIME: upload one image through the admin as the owner and print its /media/... URL (nothing on failure).
rl_upload() {
  curl -s -c "$jar" -b "$jar" "${NAV[@]}" -H "Origin: $BASE" -H "X-CSRF-Token: $(csrf)" -F "file=@$1;type=$2" "$BASE/admin/media/upload?json=1" \
    | python3 -c 'import json, sys; f = json.load(sys.stdin).get("files") or []; print(f[0]["url"] if f else "")' 2>/dev/null
}

# rl_images MAPFILE: upload the seed's images and write "name<TAB>URL" lines. A template without images must not
# ship, so a failed upload stops the seed.
rl_images() {
  local name file mime u t n=0 want
  want=$(python3 -c 'import json, sys; print(len(json.load(open(sys.argv[1]))["media"]))' "$RL_SEED") || die "cannot count the images of $RL_SEED"
  python3 "$RL_PY" media "$RL_SEED" >"$1.list" || die "cannot list the images of $RL_SEED"
  : >"$1"
  while IFS=$'\t' read -r name file mime; do
    u=""
    # A busy machine can take longer than the server allows for an upload: try an image up to three times.
    for ((t = 0; t < 3; t++)); do
      u=$(rl_upload "$file" "$mime")
      case "$u" in /media/*|http*) break ;; esac
    done
    case "$u" in /media/*|http*) printf '%s\t%s\n' "$name" "$u" >>"$1"; n=$((n + 1)) ;; *) die "the image $name was not uploaded" ;; esac
  done <"$1.list"
  [ "$n" -eq "$want" ] || die "uploaded $n images, expected $want"
  echo "images uploaded: $n"
}

# rl_revoke_key ID: revoke the API key the writes used, so the template keeps none that works. The key list
# must show the key as revoked afterwards; if it does not, this fails and the seed stops (a failed seed keeps the old
# template, a template with a live owner key must never be copied).
rl_revoke_key() {
  [ -n "$1" ] || return 0
  form "/admin/settings/api-keys/$1/revoke" >/dev/null
  curl -s "${NAV[@]}" -b "$jar" "$BASE/admin/settings/api-keys" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'demo-seed.{0,120}' | grep -q Revoked \
    || { echo "the demo-seed API key $1 is still active: revoke it by hand (Settings, API keys)" >&2; return 1; }
}

# rl_entities FILE: the owner's view of every entity the seed touches (id, status, schema, slug, name per line).
rl_entities() {
  local s
  : >"$1"
  for s in agent area listing page; do "$BIN" entity list --schema "$s" --limit 200 2>/dev/null >>"$1"; done
}

# rl_create PLAN ENTITIES: create what PLAN lists (E lines) and stop unless every entry exists afterwards. mk reports
# a failure and goes on: the check stops the seed.
rl_create() {
  local kind sch slug name extra
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    mk "$sch" "$slug" "$name" "$extra" >/dev/null
  done <"$1"
  rl_entities "$2"
  while IFS=$'\t' read -r kind sch slug name extra; do
    [ "$kind" = E ] || continue
    awk -F'\t' -v s="$sch" -v g="$slug" '$3 == s && $4 == g { f = 1 } END { exit !f }' "$2" || die "$sch $slug was not created"
  done <"$1"
}

# rl_write MAP ENTITIES: the kit's page text, through the REST API with a short-lived key, revoked at the end
# whatever happened.
rl_write() {
  local kf made kid out
  kf=$(mktemp -u)
  # The key id comes from the success line, or from the error that says the key was created but the file was not
  # written. No trap here: the hook is sourced, the kit's own EXIT trap must stay.
  made=$("$BIN" apikey create --name demo-seed --scopes read:entities,write:entities --out "$kf" --as "$EMAIL" 2>&1)
  kid=$(printf '%s\n' "$made" | sed -nE 's/^created API key ([0-9a-f-]+) .*/\1/p; s/.*the key ([0-9a-f-]+) was created.*/\1/p' | head -1)
  if [ -z "$kid" ] || [ ! -s "$kf" ]; then
    rm -f "$kf"
    [ -n "$kid" ] || die "could not create the seed's API key, and none was reported: check Settings, API keys for a demo-seed key (${made:0:200})"
    rl_revoke_key "$kid" || die "could not write the seed's API key file, and its key $kid is still active"
    die "could not write the seed's API key file; its key $kid was revoked"
  fi
  out=$(REALTY_KEY_FILE=$kf python3 "$RL_PY" apply "$RL_CONTENT" "$RL_SEED" "$1" "$2" "$BASE" 2>&1)
  rm -f "$kf"
  rl_revoke_key "$kid" || die "the writes ran but the seed's API key could not be revoked"
  case "$out" in *" pages written") echo "$out" ;; *) die "the REST writes failed: $out" ;; esac
}

# rl_sql: seed.py sql on DATABASE_URL (the strict shape demo-seed-kit.sh checked), the password in the environment
# and not in the arguments, which any local user can read from the process list. One psql process, one transaction.
rl_sql() {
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
  env "${e[@]}" python3 "$RL_PY" sql "$RL_SEED" || die "the psql step failed (one transaction: none of its writes were kept)"
}

# rl_check: stop the seed when the agency does not look right, so a broken template is never copied.
rl_check() {
  local h p path text i
  # Homes made on the command line reach the plugin's index within about a minute (its catch-up check): wait for it.
  for ((i = 0; i < 240; i++)); do
    curl -s "$BASE/property-for-sale" | grep -qF "Harbour View Terrace" && break
    sleep 1
  done
  [ "$i" -lt 240 ] || die "the listings index holds no homes after 4 minutes"
  for p in "${VERIFY_PATHS[@]}"; do
    h=$(curl -s "$BASE$p")
    ! printf '%s' "$h" | grep -q 'Replace this text' || die "$p still has placeholder text"
    ! printf '%s' "$h" | grep -q 'section render failed' || die "$p has a section the theme cannot render"
  done
  # What a visitor must see: the home, each search, the team, the areas and the sold list show their entries.
  while IFS=$'\t' read -r path text; do
    h=$(curl -s "$BASE$path" | python3 -c 'import html, sys; sys.stdout.write(html.unescape(sys.stdin.read()))')
    printf '%s' "$h" | grep -qF "$text" || die "$path does not show \"$text\""
  done < <(python3 "$RL_PY" check "$RL_CONTENT")
  echo "checked: every page answers, no placeholder text, the search pages list the homes"
}

seed_content() {
  local work plan map ents code i
  work=$(mktemp -d); plan=$work/plan.tsv; map=$work/media.tsv; ents=$work/entities.tsv

  rl_form /admin/settings/general/identity "name=$SITE" "url=" "language=en" "timezone=Europe/London" "tagline=$RL_TAGLINE"

  # The plugin's routes answer a few seconds after the kit is applied.
  for ((i = 0; i < 60; i++)); do
    code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/property-for-sale")
    [ "$code" = 200 ] && break
    sleep 1
  done
  [ "$i" -lt 60 ] || die "the search page did not answer within 60 s"
  # Enquiries without a contact person, and a copy of every other one, go to the office.
  # The settings call needs the plugin loaded, which can be a little after its first page answers: try for 3 minutes (the plugins compile one after the other).
  for ((i = 0; i < 180; i++)); do
    "$BIN" plugin settings set listings currency=GBP owner_email=office@harbourandvale.example owner_copy=true >/dev/null 2>&1 && break
    sleep 1
  done
  [ "$i" -lt 180 ] || die "could not set the listings settings (the listings plugin did not load within 3 minutes)"

  rl_images "$map"
  rl_entities "$ents"
  # Agents and areas first: the homes link to them.
  python3 "$RL_PY" plan "$RL_SEED" "$map" agent,area "$ents" >"$plan" || die "could not read $RL_SEED"
  rl_create "$plan" "$ents"
  python3 "$RL_PY" plan "$RL_SEED" "$map" listing "$ents" >"$plan" || die "could not read $RL_SEED"
  rl_create "$plan" "$ents"

  # The dates go in before the listings plugin indexes the homes (its catch-up check runs every minute and reads the
  # publication date), and before the REST writes: one psql process at a time, the role has few connections.
  rl_sql
  rl_write "$map" "$ents"

  rl_check
  echo "note: no office map on Contact (it needs an outbound address lookup); enquiries are stored and their mail is dropped (demo mode)" >&2
  rm -rf "$work"
}
