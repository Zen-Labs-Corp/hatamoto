# deploy/demo/hn/seed.sh - sample content for the hn demo. Sourced by scripts/demo-seed-kit.sh hn
# (contract in that script's header); it is not run on its own.
#
# The hn plugin owns the Stories type and the community pages, so the content goes in as a visitor
# would add it, through the plugin's public routes: accounts (/p/hn/signup), stories (/p/hn/submit,
# /p/hn/story/<n>/delete), votes (/p/hn/vote/...) and threaded comments (core comments,
# /-/comments/<entity>). Nothing here needs an outbound request.
#
# The content is the story list of stories.json (next to this file): a welcome item and the stories of
# the source community site, with the same item numbers. A number the source does not have is filled
# with a placeholder story that is submitted and deleted again, so the next real story gets the right
# number and /item/<n> of a placeholder answers 404 as on the source. Every number is checked after it
# is made (its title through the public JSON API), and any mismatch ends the seed with exit 1, so a
# rebuild keeps the old template. A refused submit is never retried, because that can burn a number.
#
# Limits of the plugin that shape this: three sign-ups an hour per address (hence three visitors, ada,
# grace and linus, who author the stories in turn) and the submit limit (submit_per_hour). The seed
# lifts submit_per_hour to 0 with the CLI for the run and puts the old value back on every way out,
# also when an assertion fails. The running server reads a CLI settings change at its next request.
# The seed pauses HN_SEED_PAUSE seconds (default 2) between writes, to stay under the host's write
# limit. The welcome item (item 1) is pinned with pinned_items=1 and stays pinned.
# Needs python3 (reads stories.json) and curl; psql is used when present to read the stored limit.

# Every permission the hn plugin asks for beyond db, settings and comments.read (the kit's dry run
# lists them as "not granted").
KIT_GRANTS="hn:site.scripts,hn:entities.write.own,hn:comments.moderate,hn:client.key,hn:comments.identity"

HN_STORIES=${HN_STORIES:-$(dirname "${BASH_SOURCE[0]}")/stories.json}
HN_PAUSE=${HN_SEED_PAUSE:-2}
command -v python3 >/dev/null 2>&1 || die "the hn seed needs python3 to read $HN_STORIES"
[ -r "$HN_STORIES" ] || die "no $HN_STORIES"

# hn_rows: one line per story, item<TAB>points<TAB>title<TAB>url<TAB>text, the last three in base64 ("-" when
# empty, so no field is empty). The items must be ascending, unique and start at 1.
hn_rows() {
  python3 - "$HN_STORIES" <<'PY'
import base64, json, sys
d = json.load(open(sys.argv[1], encoding="utf-8"))
n = [r["item"] for r in d]
assert n and n[0] == 1 and n == sorted(set(n)), "items must be ascending, unique, from 1"
b = lambda s: base64.b64encode(s.encode()).decode() if s else "-"
for r in d:
    print("\t".join([str(r["item"]), str(r.get("points", 1)), b(" ".join(r["title"].split())), b(r.get("url") or ""), b(r.get("text") or "")]))
PY
}
HN_ROWS=$(hn_rows) || die "cannot read $HN_STORIES"
HN_LAST=$(tail -n 1 <<<"$HN_ROWS" | cut -f1)
VERIFY_PATHS=(/ /newest "/news?p=2" /ask /show /submit /login /guidelines /faq /item/1 "/item/$HN_LAST" "/user?id=ada")

# The same-origin headers the public forms need from a script (a browser sends them itself).
HN_H=(-H "Origin: $BASE" -H 'Sec-Fetch-Site: same-origin')
HN_USERS=(ada grace linus)
HN_DIR=""
HN_CID=""
HN_SPH_OLD=""
HN_PREV_TRAP=""

hn_jar() { printf '%s/%s.jar' "$HN_DIR" "$1"; }
hn_fail() { echo "demo-seed-kit: $*" >&2; exit 1; }
hn_b64d() { [ "$1" = - ] || printf '%s' "$1" | base64 -d; }

# hn_post USER PATH FIELD=VALUE...: a form POST by a signed-in visitor; prints where it redirects to
# (the plugin answers every form with a redirect; a refusal redirects back with a message).
hn_post() {
  local u=$1 p=$2; shift 2
  local a=() kv loc
  [ $# -gt 0 ] || a=(-X POST)  # a form without fields is still a POST
  for kv in "$@"; do a+=(--data-urlencode "$kv"); done
  loc=$(curl -s -o /dev/null -w '%{redirect_url}' -c "$(hn_jar "$u")" -b "$(hn_jar "$u")" "${HN_H[@]}" "${a[@]}" "$BASE$p")
  printf '%s' "${loc#"$BASE"}"
}

# hn_comment USER ITEM PARENT TEXT: the item page's comment form, as a browser fills it. The form's
# field names change on every render, and a post within three seconds of the render counts as spam.
# A refused comment (the site holds back a burst of comments) is tried again after half a minute.
# Sets HN_CID to the new comment's id (empty when it was not posted).
hn_comment() {
  local u=$1 item=$2 parent=$3 text=$4
  local pg ent ct ta loc try
  HN_CID=""
  for try in 1 2 3 4; do
    pg=$(curl -s -b "$(hn_jar "$u")" "$BASE/item/$item")
    ent=$(printf '%s' "$pg" | grep -o 'action="/-/comments/[^"]*"' | head -1 | cut -d/ -f4 | tr -d '"')
    ct=$(printf '%s' "$pg" | grep -o 'name="hm_ct" value="[^"]*"' | head -1 | cut -d'"' -f4)
    ta=$(printf '%s' "$pg" | grep -o '<textarea[^>]*name="c_[^"]*"' | head -1 | grep -o 'name="[^"]*"' | cut -d'"' -f2)
    if [ -z "$ent" ] || [ -z "$ct" ] || [ -z "$ta" ]; then echo "note: no comment form on /item/$item for $u" >&2; return 0; fi
    sleep 4
    loc=$(curl -s -o /dev/null -w '%{redirect_url}' -c "$(hn_jar "$u")" -b "$(hn_jar "$u")" "${HN_H[@]}" \
      --data-urlencode "hm_ct=$ct" --data-urlencode "parent=$parent" --data-urlencode "$ta=$text" "$BASE/-/comments/$ent")
    case "$loc" in
      *'#comment-'*) HN_CID=${loc##*#comment-}; echo "comment by $u on /item/$item"; return 0 ;;
    esac
    sleep 30
  done
  echo "note: comment by $u on /item/$item was not posted" >&2
}

# The public JSON API of an item: the title (empty when there is none) and the status code.
hn_api_field() {
  local j
  j=$(curl -s "$BASE/p/hn/api/item/$1") || return
  printf '%s' "$j" | python3 -c 'import json,sys; print(json.load(sys.stdin).get(sys.argv[1], ""))' "$2" 2>/dev/null
}
hn_api_code() { curl -s -o /dev/null -w '%{http_code}' "$BASE/p/hn/api/item/$1"; }

# hn_submit N USER TITLE URL TEXT: the story is item N, or the seed ends. No retry: a refused submit can
# have burned a number, and then every later number is wrong.
hn_submit() {
  local loc
  sleep "$HN_PAUSE"
  loc=$(hn_post "$2" /p/hn/submit "title=$3" "url=$4" "text=$5")
  [ "$loc" = /newest ] || hn_fail "story $1 was refused (answer: $loc)"
  [ "$(hn_api_field "$1" title)" = "$3" ] || hn_fail "/item/$1 is not '$3': the numbers shifted"
  echo "story $1: $3"
}

# hn_gap N: a placeholder submitted as ada, checked to be item N, and deleted. The number stays used and
# /item/N answers 404, as on the source site.
hn_gap() {
  local loc
  hn_submit "$1" ada "placeholder $1" "" "placeholder"
  sleep "$HN_PAUSE"
  loc=$(hn_post ada "/p/hn/story/$1/delete")
  case "$loc" in /newest*) ;; *) hn_fail "placeholder $1 was not deleted (answer: $loc)" ;; esac
  [ "$(hn_api_code "$1")" = 404 ] || hn_fail "/item/$1 still answers after its delete"
}

# The stored value of one hn setting (empty when absent or when psql is not there).
hn_setting() {
  command -v psql >/dev/null 2>&1 || return 0
  hn_psql -c "select coalesce(settings->>'$1','') from hatamoto_plugin_settings where plugin='hn'" 2>/dev/null
}

# hn_psql ARGS...: psql on DATABASE_URL (the strict shape demo-seed-kit.sh checked), the password in the
# environment and not in the arguments, which any local user can read from the process list.
hn_psql() {
  local rest=${DATABASE_URL#*://} cred hostport db user pass port e
  cred=${rest%%@*}; rest=${rest#*@}; hostport=${rest%%/*}; db=${rest#*/}
  user=${cred%%:*}; pass=""; [ "$cred" = "$user" ] || pass=${cred#*:}
  pass=$(printf '%b' "${pass//%/\\x}")
  case "$hostport" in
    \[*\]*) port=${hostport##*]}; hostport=${hostport%"$port"}; hostport=${hostport#[}; hostport=${hostport%]}; port=${port#:} ;;
    *:*) port=${hostport##*:}; hostport=${hostport%:*} ;;
    *) port="" ;;
  esac
  e=(PGPASSWORD="$pass" PGHOST="$hostport" PGUSER="$user" PGDATABASE="${db%%\?*}")
  [ -z "$port" ] || e+=(PGPORT="$port")
  [[ $db != *sslmode=* ]] || e+=(PGSSLMODE="${db##*sslmode=}")
  env "${e[@]}" psql -X -A -t "$@"
}

# Puts submit_per_hour back (once); used by the EXIT trap and at the end of seed_content.
hn_restore() {
  [ -n "$HN_SPH_OLD" ] || return 0
  "$BIN" plugin settings set hn "submit_per_hour=$HN_SPH_OLD" >/dev/null || { echo "demo-seed-kit: cannot restore submit_per_hour=$HN_SPH_OLD" >&2; return 1; }
  HN_SPH_OLD=""
}

hn_exit() {
  hn_restore || true
  [ -z "$HN_DIR" ] || rm -rf "$HN_DIR"
  [ -z "$HN_PREV_TRAP" ] || eval "$HN_PREV_TRAP"
}

seed_content() {
  local u v c i n item pts tb ub xb t url text idx=0 sph_was cA cB cC cD cE votes=0 second
  # The plugin's routes appear a few seconds after the kit is applied: wait for its public feed.
  curl -fs -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused --retry-all-errors "$BASE/p/hn/rss" \
    || hn_fail "the hn plugin did not come up"
  HN_DIR=$(mktemp -d) || exit 1
  [ -n "$HN_DIR" ] && [ -d "$HN_DIR" ] || exit 1

  # The submit limit comes off for the run; the EXIT trap puts it back, whichever way the seed ends. The main
  # script's own EXIT trap is kept: its body runs after the restore.
  sph_was=$(hn_setting submit_per_hour); sph_was=${sph_was:-6}
  HN_SPH_OLD=$sph_was
  c=$(trap -p EXIT); c=${c#trap -- }; c=${c% EXIT}
  [ -z "$c" ] || eval "HN_PREV_TRAP=$c"
  trap hn_exit EXIT
  "$BIN" plugin settings set hn submit_per_hour=0 >/dev/null || hn_fail "cannot lift submit_per_hour"

  # Visitors: each signs up and stays signed in on its own cookie jar. Three sign-ups an hour per address
  # is all the plugin allows, so a refused one ends the seed.
  for u in "${HN_USERS[@]}"; do
    : >"$(hn_jar "$u")"
    c=$(hn_post "$u" /p/hn/signup "username=$u" "password=demo-pass-$u-1")
    case "$c" in /user*) ;; *) hn_fail "signup of $u went to $c" ;; esac
  done

  # The stories, item by item: placeholders for the numbers in between.
  n=1
  while IFS=$'\t' read -r -u 3 item pts tb ub xb; do
    while [ "$n" -lt "$item" ]; do hn_gap "$n"; n=$((n + 1)); done
    t=$(hn_b64d "$tb"); url=$(hn_b64d "$ub"); text=$(hn_b64d "$xb")
    hn_submit "$item" "${HN_USERS[$((idx % 3))]}" "$t" "$url" "$text"
    n=$((item + 1)); idx=$((idx + 1))
    if [ "$item" = 1 ]; then HN_WELCOME_POINTS=$pts; fi
    if [ "$idx" = 2 ]; then second=$item; fi
  done 3<<<"$HN_ROWS"

  # The welcome item has the points it has on the source, up to what real votes give: its author's point, and
  # one from each of the other two visitors (the plugin counts two votes per story and address).
  pts=${HN_WELCOME_POINTS:-1}
  if [ "$pts" -ge 2 ]; then sleep "$HN_PAUSE"; c=$(hn_post grace /p/hn/vote/story/1 "how=up" "next=/"); [ "$c" = / ] || hn_fail "grace's vote on item 1 was refused (answer: $c)"; fi
  if [ "$pts" -ge 3 ]; then sleep "$HN_PAUSE"; c=$(hn_post linus /p/hn/vote/story/1 "how=up" "next=/"); [ "$c" = / ] || hn_fail "linus's vote on item 1 was refused (answer: $c)"; fi
  v=$pts; [ "$v" -le 3 ] || v=3
  for ((i = 0; i < 30; i++)); do [ "$(hn_api_field 1 points)" = "$v" ] && break; sleep 1; done
  [ "$(hn_api_field 1 points)" = "$v" ] || hn_fail "item 1 has $(hn_api_field 1 points) points, expected $v"
  [ "$pts" -le 3 ] || echo "note: the welcome item has $pts points on the source; seeded with $v (counted votes)" >&2
  echo "item 1: $v points"

  "$BIN" plugin settings set hn pinned_items=1 >/dev/null || hn_fail "cannot pin item 1"

  # The comment form appears on the item pages once the kit's comment settings have reached the page
  # cache (some seconds after the apply): wait for it on the first story, for up to two minutes.
  for ((i = 0; i < 120; i++)); do
    curl -s "$BASE/item/1" | grep -q 'name="hm_ct"' && break
    sleep 1
  done

  # Threads (a failed comment is a note, not an error). One person may post once per story every two
  # minutes (slow mode), so each level of a thread is another visitor: a question with answers three levels
  # deep under the welcome item, and a short thread under the second story.
  hn_comment grace 1 "" "Nice demo. Does the reset also restore the uploaded files?"
  cA=$HN_CID
  hn_comment ada 1 "$cA" "Yes: files and database both come back from the template at every reset."
  cB=$HN_CID
  hn_comment linus 1 "$cB" "Good to know, thanks."
  cC=$HN_CID
  hn_comment linus "$second" "" "Thanks for sharing this one. Is there more to read on it?"
  cD=$HN_CID
  hn_comment grace "$second" "$cD" "Seconded, it is worth a look."
  cE=$HN_CID

  # Votes on comments (the plugin mirrors them for ranking about a minute after they are posted).
  for v in "ada:$cD" "grace:$cC"; do
    [ -n "${v##*:}" ] || continue
    sleep "$HN_PAUSE"
    c=$(hn_post "${v%%:*}" "/p/hn/vote/comment/${v##*:}" "how=up" "next=/")
    case "$c" in /) votes=$((votes + 1)) ;; *) echo "note: comment vote $v was refused (answer: $c)" >&2 ;; esac
  done
  echo "comment votes cast: $votes"

  # The limit goes back now and is read back; the trap still covers every earlier exit.
  hn_restore || exit 1
  if command -v psql >/dev/null 2>&1; then
    [ "$(hn_setting submit_per_hour)" = "$sph_was" ] || hn_fail "submit_per_hour is not back at $sph_was"
  fi
  echo "submit_per_hour is back at $sph_was"
  trap - EXIT
  if [ -n "$HN_PREV_TRAP" ]; then trap "$HN_PREV_TRAP" EXIT; fi
  rm -rf "$HN_DIR"; HN_DIR=""
}
