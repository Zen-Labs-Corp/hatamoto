# deploy/demo/hn/seed.sh - sample content for the hn demo. Sourced by scripts/demo-seed-kit.sh hn
# (contract in that script's header); it is not run on its own.
#
# The hn plugin owns the Stories type and the community pages, so the content goes in as a visitor
# would add it, through the plugin's public routes: accounts (/p/hn/signup), stories (/p/hn/submit),
# votes (/p/hn/vote/...) and threaded comments (core comments, /-/comments/<entity>). Nothing here
# needs a payment or an outbound request; links point at the first-party site or at example.invalid.
#
# The plugin limits what one network address may do (three sign-ups, eight votes an hour, a burst of
# submissions), so the sample content is sized to that: three visitors, eight stories, a few votes and
# three threads.

# Every permission the hn plugin asks for beyond db, settings and comments.read (the kit's dry run
# lists them as "not granted").
KIT_GRANTS="hn:site.scripts,hn:entities.write.own,hn:comments.moderate,hn:client.key,hn:comments.identity"
VERIFY_PATHS=(/ /newest /ask /show /submit /login /guidelines /faq /item/1 /user?id=ada)

# The same-origin headers the public forms need from a script (a browser sends them itself).
HN_H=(-H "Origin: $BASE" -H 'Sec-Fetch-Site: same-origin')
HN_USERS=(ada grace linus)
HN_DIR=""
HN_CID=""

hn_jar() { printf '%s/%s.jar' "$HN_DIR" "$1"; }

# hn_post USER PATH FIELD=VALUE...: a form POST by a signed-in visitor; prints where it redirects to
# (the plugin answers every form with a redirect; a refusal redirects back with a message).
hn_post() {
  local u=$1 p=$2; shift 2
  local a=() kv loc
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

# hn_story N USER TITLE URL TEXT: stories get the numbers 1, 2, ... in the order they are submitted. A burst
# of submissions from one address is refused for a minute: the answer is then a redirect back to the
# form, so wait and try again.
hn_story() {
  local loc try
  for try in 1 2 3 4; do
    loc=$(hn_post "$2" /p/hn/submit "title=$3" "url=$4" "text=$5")
    case "$loc" in
      /newest) echo "story $1: $3"; return 0 ;;
      *story-dup*) break ;;
    esac
    sleep 20
  done
  echo "note: story $1 was not accepted (answer: $loc)" >&2
}

seed_content() {
  local u v c c1 c2 c4 c5 votes=0 i
  # The plugin's routes appear a few seconds after the kit is applied: wait for its public feed.
  curl -fs -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused --retry-all-errors "$BASE/p/hn/rss" \
    || { echo "demo-seed-kit: the hn plugin did not come up" >&2; return 1; }
  HN_DIR=$(mktemp -d) || exit 1
  [ -n "$HN_DIR" ] && [ -d "$HN_DIR" ] || exit 1
  # Visitors: each signs up and stays signed in on its own cookie jar.
  for u in "${HN_USERS[@]}"; do
    : >"$(hn_jar "$u")"
    c=$(hn_post "$u" /p/hn/signup "username=$u" "password=demo-pass-$u-1")
    case "$c" in /user*) ;; *) echo "demo-seed-kit: signup of $u went to $c" >&2 ;; esac
  done

  hn_story 1 ada "Show HN: A CMS whose demo resets every hour" https://hatamoto.dev ""
  hn_story 2 grace "Ask HN: What would you build from a kit?" "" "I am curious what people start from: a blog, a community, a small hotel? What did you want a kit to bring that you had to build yourself?"
  hn_story 3 linus "One program and PostgreSQL is enough" https://example.invalid/one-program ""
  hn_story 4 ada "Show HN: A hotel booking site from a kit" https://example.invalid/hotel-kit ""
  hn_story 5 grace "Why plugins run in a sandbox" https://example.invalid/sandboxed-plugins ""
  hn_story 6 linus "Ask HN: How do you moderate a small community?" "" "Flags, a queue, a few trusted members? What worked for you once the first spam arrived?"
  hn_story 7 ada "Notes on resetting a database every hour" https://example.invalid/hourly-reset ""
  hn_story 8 grace "Show HN: Threaded comments without a line of JavaScript" https://example.invalid/threads ""

  # Votes: six on stories (a story starts with its author's point) and two on comments below.
  for v in ada:2 ada:3 grace:1 grace:3 linus:1 linus:2; do
    c=$(hn_post "${v%%:*}" "/p/hn/vote/story/${v##*:}" "how=up" "next=/")
    case "$c" in /) votes=$((votes + 1)) ;; *) echo "note: vote $v was refused (answer: $c)" >&2 ;; esac
  done
  echo "story votes cast: $votes"

  # The comment form appears on the item pages once the kit's comment settings have reached the page
  # cache (some seconds after the apply): wait for it on the first story, for up to two minutes.
  for ((i = 0; i < 120; i++)); do
    curl -s "$BASE/item/1" | grep -q 'name="hm_ct"' && break
    sleep 1
  done

  # Threads. One person may post once per story every two minutes (slow mode), so each level of a
  # thread is another visitor: a question with answers three levels deep, and two shorter threads.
  hn_comment linus 2 "" "A small community site, to start with. The kit gave me the pages and the ranking, so I only had to write the rules."
  c1=$HN_CID
  hn_comment grace 2 "$c1" "Did you change the front page ranking, or keep the default?"
  c2=$HN_CID
  hn_comment ada 2 "$c2" "Not the author, but we kept it: newer stories rise fast enough for a small group."
  hn_comment grace 1 "" "Nice demo. Does the reset also restore the uploaded files?"
  c4=$HN_CID
  hn_comment ada 1 "$c4" "Yes: files and database both come back from the template at every reset."
  c5=$HN_CID
  hn_comment linus 1 "$c5" "Good to know, thanks."
  hn_comment ada 6 "" "A short list of rules in the guidelines, and flag the rest. It scales further than I expected."

  # Votes on comments (the plugin mirrors them for ranking about a minute after they are posted).
  votes=0
  for v in "ada:$c1" "grace:$c5"; do
    [ -n "${v##*:}" ] || continue
    c=$(hn_post "${v%%:*}" "/p/hn/vote/comment/${v##*:}" "how=up" "next=/")
    case "$c" in /) votes=$((votes + 1)) ;; *) echo "note: comment vote $v was refused (answer: $c)" >&2 ;; esac
  done
  echo "comment votes cast: $votes"
  rm -rf "$HN_DIR"
}
