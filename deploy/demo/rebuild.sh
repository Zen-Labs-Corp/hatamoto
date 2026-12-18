#!/usr/bin/env bash
# rebuild.sh - build a demo's template again from scratch (weekly, hatamoto-demo-rebuild@<name>.timer), as root:
#   reset.sh --dry-run first (every refusal of the reset applies), a new template database <template>_new seeded
#   by a server on DEMO_SEED_PORT, the names swapped only after the seed passed, one reset from the new template,
#   then the old template and its plugin roles are dropped. A failed seed leaves the old template serving.
#
# Usage: rebuild.sh --config FILE (--kit KIT | --blog)
#   --kit KIT  seed with scripts/demo-seed-kit.sh KIT (the hn, hotel and publisher demos)
#   --blog     seed with scripts/demo-seed.sh (the blog demo)
# Exit codes: 2 refused (nothing was created), 1 failed (the old template is intact when it failed before the
#   swap), 0 done.
# Config: the demo's reset.env (deploy/demo/reset.env.example; DEMO_DATA_TEMPLATE is required here), plus
#   optionally DEMO_SEED_PORT (default: the demo.env's API_PORT + 100, so the live demo keeps serving) and
#   DEMO_PG_SOCKET (default /run/hatamoto-demo-pg, the cluster's socket: the superuser connects through it).
# Overrides for tests: PSQL SYSTEMCTL CURL DEMO_LOCK (passed on to reset.sh); SU_PSQL (the superuser psql
#   command, word-split, default psql); DEMO_SEED_CMD (run with bash -c instead of the seed script);
#   DEMO_REBUILD_LOCK; DEMO_REBUILD_RETRY_SLEEP (seconds between reset retries, 20); HATAMOTO_BIN
#   (/opt/hatamoto-demo/bin/hatamoto); DEMO_SRC (the tree that holds deploy/ and scripts/, default the repo
#   root above this script, /opt/hatamoto-demo/src on the box).
# The seed server and the seed run as DEMO_USER (setpriv --reuid, --regid, --init-groups, --no-new-privs), not as
#   root: they own only the new data dir and the demo's database login; SETPRIV (setpriv) is the command. Only
#   the cluster work (the superuser socket, chown, mv, the hba file) stays root. A run that is not root (the
#   test) does not drop anything; REBUILD_EUID=0 (environment only, honoured only together with SETPRIV, like
#   reset.sh's DEMO_ALLOW_USER_MISMATCH with SYSTEMCTL) acts as root so a stand-in SETPRIV can be checked.
# Leftovers of a run that died: <template>_new is dropped at the next start (only when commented
# 'hatamoto-demo-template-new'); <template>_prev is refused, see docs/deploy/demo-mode.md.
set -Eeuo pipefail

say() { echo "rebuild: $*"; }
refuse() { echo "rebuild: REFUSED: $*" >&2; exit 2; }
die() { echo "rebuild: FAILED: $*" >&2; exit 1; }

# the test override comes from the environment only, never from the config sourced below
EUID_NOW=$EUID
[ -z "${SETPRIV:-}" ] || EUID_NOW=${REBUILD_EUID:-$EUID}
unset REBUILD_EUID

CONFIG=; KIT=; BLOG=0
while [ $# -gt 0 ]; do
  case "$1" in
    --config) CONFIG=${2:?--config needs a file}; shift ;;
    --kit) KIT=${2:?--kit needs a name}; shift ;;
    --blog) BLOG=1 ;;
    -h|--help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
    *) echo "rebuild: unknown argument $1" >&2; exit 64 ;;
  esac
  shift
done
[ -n "$CONFIG" ] || { echo "rebuild: --config FILE is required" >&2; exit 64; }
if { [ "$BLOG" = 1 ] && [ -n "$KIT" ]; } || { [ "$BLOG" = 0 ] && [ -z "$KIT" ]; }; then
  echo "rebuild: give exactly one of --kit KIT and --blog" >&2; exit 64
fi
[ -z "$KIT" ] || [[ $KIT =~ ^[a-z][a-z0-9-]{0,40}$ ]] || { echo "rebuild: bad kit name '$KIT'" >&2; exit 64; }

DEMO_SRC=${DEMO_SRC:-$(cd "$(dirname "$0")/../.." && pwd)}
HATAMOTO_BIN=${HATAMOTO_BIN:-/opt/hatamoto-demo/bin/hatamoto}
for f in deploy/demo/reset.sh deploy/demo/drop-stale-roles.sql deploy/sql/role-admin-bootstrap.sql scripts/demo-seed-kit.sh scripts/demo-seed.sh; do
  [ -r "$DEMO_SRC/$f" ] || refuse "missing $DEMO_SRC/$f"
done

tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

# 1. every refusal of the reset (config, names, paths, user/unit cross-check, the demo's cluster), read-only
bash "$DEMO_SRC/deploy/demo/reset.sh" --dry-run --config "$CONFIG" >"$tmp/dry.out" 2>&1 \
  || { cat "$tmp/dry.out" >&2; refuse "reset.sh --dry-run refused this config"; }

# 2. names, from the config that passed. The short name mirrors reset.sh (name, LOCK): empty for the blog demo.
# shellcheck disable=SC1090
. "$CONFIG"
DEMO_OWNER_ROLE=${DEMO_OWNER_ROLE:-hatamoto_demo}
DEMO_USER=${DEMO_USER:-hatamoto-demo}
DEMO_DATA_ROOT=${DEMO_DATA_ROOT:-/var/lib/hatamoto-demo}
name=${DEMO_DB#hatamoto_demo}; name=${name#_}
# the kit is the demo's name (hn for hatamoto_demo_hn); --blog is the blog demo (hatamoto_demo) only: a mistyped
# kit must not seed one demo's template with another's content
if [ "$BLOG" = 1 ]; then [ -z "$name" ] || refuse "--blog is for the blog demo, this config is the demo '$name'"
else [ "$KIT" = "$name" ] || refuse "--kit $KIT does not match this config's demo '${name:-<the blog demo>}'"; fi
[ -n "${DEMO_DATA_TEMPLATE:-}" ] || refuse "DEMO_DATA_TEMPLATE is required for a rebuild"
while [[ $DEMO_DATA_TEMPLATE == */ && $DEMO_DATA_TEMPLATE != / ]]; do DEMO_DATA_TEMPLATE=${DEMO_DATA_TEMPLATE%/}; done
tpl=$DEMO_TEMPLATE_DB; new=${tpl}_new; prev=${tpl}_prev
data_new=$DEMO_DATA_TEMPLATE.new; data_prev=$DEMO_DATA_TEMPLATE.prev
ident='^[a-z][a-z0-9_]{0,62}$'
[[ $new =~ $ident && $prev =~ $ident ]] || refuse "the names $new / $prev are not plain database names"

RLOCK=${DEMO_REBUILD_LOCK:-/run/hatamoto-demo-rebuild${name:+-$name}.lock}
exec 8>"$RLOCK"
flock -n 8 || refuse "another rebuild is running"
LOCK=${DEMO_LOCK:-/run/hatamoto-demo-reset${name:+-$name}.lock}

# the cluster's superuser, through its socket (SU_PSQL is split into words on purpose)
# shellcheck disable=SC2086
su_sql() { ${SU_PSQL:-psql} -h "${DEMO_PG_SOCKET:-/run/hatamoto-demo-pg}" -p "$DEMO_PG_PORT" -U postgres -X -At -v ON_ERROR_STOP=1 "$@"; }

# 3. the superuser connection must be the demo's own cluster
[ "$(su_sql -c "show cluster_name")" = hatamoto-demo ] || refuse "the superuser connection is not the cluster named hatamoto-demo"
[ "$(su_sql -c "show port")" = "$DEMO_PG_PORT" ] || refuse "the superuser connection is not on port $DEMO_PG_PORT"
[ "$(realpath -m -- "$(su_sql -c "show data_directory")")" = "$(realpath -m -- "$DEMO_PG_DATA")" ] || refuse "the superuser connection's data directory is not DEMO_PG_DATA"
hba=$(su_sql -c "show hba_file")
[[ $hba == "$DEMO_DATA_ROOT"/* ]] || refuse "hba_file $hba is not under $DEMO_DATA_ROOT"
# every temporary hba line ends in this marker, so the next run can remove what a killed run left (SIGKILL, power loss)
hba_mark="# demo-rebuild:$new"
drop_hba_line() {
  sed -i "/$hba_mark\$/d" "$hba"
  su_sql -c "select pg_reload_conf()" >/dev/null
}
dbcount() { su_sql -c "select count(*) from pg_database where datname='$1'"; }
[ "$(dbcount "$prev")" = 0 ] || refuse "$prev exists: a previous rebuild did not finish: see docs/deploy/demo-mode.md"
[ ! -e "$data_prev" ] || refuse "$data_prev exists: a previous rebuild did not finish: see docs/deploy/demo-mode.md"
if [ "$(dbcount "$new")" = 1 ]; then
  [ "$(su_sql -c "select coalesce(shobj_description(oid,'pg_database'),'') from pg_database where datname='$new'")" = hatamoto-demo-template-new ] \
    || refuse "$new exists and is not commented 'hatamoto-demo-template-new': not touching it"
fi
old8=$(su_sql -d "$tpl" -c "select left(id,8) from hatamoto_instance")
[[ $old8 =~ ^[0-9a-f]{8}$ ]] || refuse "cannot read the template's instance id"
# (nothing has been changed so far: the leftovers of a dead run are removed only now, the temporary hba lines first)
drop_hba_line
if [ "$(dbcount "$new")" = 1 ]; then
  say "dropping the leftover $new"
  su_sql -c "DROP DATABASE $new WITH (FORCE)" || die "cannot drop the leftover $new"
fi
rm -rf -- "$data_new"

# 4. until the swap, every way out undoes what was made: the server, the temporary hba line, $new and $data_new
made=0 swapped=0 spid=
hba_line="host  $new  $DEMO_OWNER_ROLE  127.0.0.1/32  scram-sha-256  $hba_mark"
# the plugins the kit installs connect as their own roles (hm_p_<id8>_<plugin>); they get CONNECT from the app at install
hba_plugin_line="host  $new  \"/^hm_p_[0-9a-f]{8}_\"  127.0.0.1/32  scram-sha-256  $hba_mark"
stop_server() {
  [ -z "$spid" ] || { kill "$spid" 2>/dev/null || true; wait "$spid" 2>/dev/null || true; spid=; }
}
cleanup() {
  stop_server
  if [ "$made" = 1 ]; then
    drop_hba_line || true
    if [ "$swapped" = 0 ]; then
      su_sql -c "DROP DATABASE IF EXISTS $new WITH (FORCE)" >/dev/null || true
      rm -rf -- "$data_new"
    fi
  fi
  rm -rf -- "$tmp"
}
trap cleanup EXIT

# 5. the new database (nobody but the owner and the superuser connects), the role admin, the new data dir
made=1
su_sql -c "CREATE DATABASE $new OWNER $DEMO_OWNER_ROLE" \
       -c "COMMENT ON DATABASE $new IS 'hatamoto-demo-template-new'" \
       -c "REVOKE CONNECT ON DATABASE $new FROM PUBLIC" >/dev/null
su_sql -d "$new" -q -v app_role="$DEMO_OWNER_ROLE" -f "$DEMO_SRC/deploy/sql/role-admin-bootstrap.sql" >/dev/null
mkdir -m 0750 -- "$data_new"
# the seed server and the seed run as the demo's user: it owns the new data dir and its own home and temp dir
# (a root-only $tmp would lock it out); a run that is not root runs them as itself
AS=()
if [ "$EUID_NOW" = 0 ]; then
  AS=("${SETPRIV:-setpriv}" "--reuid=$DEMO_USER" "--regid=$(id -g -- "$DEMO_USER")" --init-groups --no-new-privs --)
  chmod 0711 "$tmp"; mkdir -m 0700 -- "$tmp/home"
  chown -R -- "$DEMO_USER": "$data_new" "$tmp/home" || die "cannot give $data_new to $DEMO_USER"
else mkdir -m 0700 -- "$tmp/home"; fi

# 6. the demo's login may reach $new for now (a line at the top of the hba file); a server on its own port
#    runs on demo.env with the new database and data dir, and the seed talks to it. The plugins the seed installs
#    log in as hm_p_<id8>_* roles: a second line admits them to $new only (PUBLIC has no CONNECT there)
sed -i -e "1i $hba_plugin_line" -e "1i $hba_line" "$hba"
su_sql -c "select pg_reload_conf()" >/dev/null
senv() { # the demo's env, pointed at the new template; run inside a subshell
  set -a; . "$DEMO_APP_ENV"; set +a
  DATABASE_URL=$(sed -E "s#^([^/]*//[^/]*)/[^?]*#\1/$new#" <<<"$DATABASE_URL")
  export DATABASE_URL HATAMOTO_DATA=$data_new MEDIA_UPLOAD_DIR=$data_new/uploads
  export API_HOST=127.0.0.1 API_PORT=${DEMO_SEED_PORT:-$((API_PORT + 100))} HATAMOTO_ADMIN_PATH=/admin
  export HOME=$tmp/home TMPDIR=$tmp/home
  # the live units run in WorkingDirectory=<root>/<name>, where serve's default ./data/secrets is HATAMOTO_DATA/secrets;
  # here cwd is / (not writable), so name that same place: reset.sh copies it from the template into the live data dir
  export HATAMOTO_SECRETS_DIR=$data_new/secrets
  unset HATAMOTO_DEMO
}
seed_port=$(senv; echo "$API_PORT")
[[ $seed_port =~ ^[0-9]{2,5}$ ]] || die "the seed port '$seed_port' is not a port number"
live_port=$(sed -n 's/^[[:space:]]*API_PORT=//p' "$DEMO_APP_ENV" | tail -1 | tr -d "\"' ")
[ "$seed_port" != "$live_port" ] || die "the seed port $seed_port is the live demo's port"
say "building $new, seed server on 127.0.0.1:$seed_port"
( senv; exec "${AS[@]}" "$HATAMOTO_BIN" serve ) >"$tmp/serve.log" 2>&1 &
spid=$!
up=0
for _ in $(seq 1 60); do
  kill -0 "$spid" 2>/dev/null || break
  "${CURL:-curl}" -fsS -o /dev/null --max-time 3 "http://127.0.0.1:$seed_port/health" 2>/dev/null && { up=1; break; }
  sleep 1
done
# the log can quote a connection string or a secret: those never go to the journal
[ "$up" = 1 ] || { tail -n 20 "$tmp/serve.log" | sed -E -e 's#(://[^:/@ ]*:)[^@ ]*@#\1***@#g' -e 's/((password|passwd|secret|token|key)[a-z_]*[=:] *)[^ ,;"]+/\1***/Ig' >&2; die "the seed server did not come up on port $seed_port; the old template keeps serving"; }
if [ -n "${DEMO_SEED_CMD:-}" ]; then
  ( senv; export BASE=http://127.0.0.1:$seed_port HATAMOTO_BIN; "${AS[@]}" bash -c "$DEMO_SEED_CMD" ) || die "the seed failed; the old template keeps serving"
elif [ "$BLOG" = 1 ]; then
  ( senv; export BASE=http://127.0.0.1:$seed_port HATAMOTO_BIN; "${AS[@]}" bash "$DEMO_SRC/scripts/demo-seed.sh" ) || die "the seed failed; the old template keeps serving"
else
  # the output is kept: the FAILED line carries the seed's last lines, so the reason is in the journal
  seed_ok=1
  ( senv; export BASE=http://127.0.0.1:$seed_port HATAMOTO_BIN; "${AS[@]}" bash "$DEMO_SRC/scripts/demo-seed-kit.sh" "$KIT" ) 2>&1 | tee "$tmp/seed.log" || seed_ok=0
  if [ "$seed_ok" = 0 ]; then
    why=$(grep -v '^{"time"' "$tmp/seed.log" | tail -n 6 | sed -E -e 's#(://[^:/@ ]*:)[^@ ]*@#\1***@#g' -e 's/((password|passwd|secret|token|key)[a-z_]*[=:] *)[^ ,;"]+/\1***/Ig' | tr '\n' '|' | cut -c1-900)
    die "the seed failed (${why:-no output}); the old template keeps serving"
  fi
fi

# 7. the seed passed: the new instance must be a new one; stop the server, close the hba line, hand over the data
new8=$(su_sql -d "$new" -c "select left(id,8) from hatamoto_instance")
[[ $new8 =~ ^[0-9a-f]{8}$ ]] || die "cannot read the new template's instance id; the old template keeps serving"
[ "$new8" != "$old8" ] || die "the new template has the old instance id $old8; the old template keeps serving"
stop_server
drop_hba_line
chown -R root:"$DEMO_USER" "$data_new" 2>/dev/null || say "note: could not chown $data_new to root:$DEMO_USER (not root?)"
chmod -R o-rwx "$data_new"; chmod 0750 "$data_new"

# 8. the swap, under the reset lock (a reset must not copy half of it). Small and explicit: each step undoes the last.
exec 9>"$LOCK"
flock -w 600 9 || die "the reset lock stayed busy; the old template keeps serving"
su_sql -c "select pg_terminate_backend(pid) from pg_stat_activity where datname in ('$tpl','$new') and pid <> pg_backend_pid()" >/dev/null
su_sql -c "ALTER DATABASE $tpl RENAME TO $prev" || die "cannot rename $tpl; the old template keeps serving"
su_sql -c "ALTER DATABASE $new RENAME TO $tpl" || { su_sql -c "ALTER DATABASE $prev RENAME TO $tpl" || true; die "cannot rename $new; the old template keeps serving"; }
if ! mv -T -- "$DEMO_DATA_TEMPLATE" "$data_prev"; then
  su_sql -c "ALTER DATABASE $tpl RENAME TO $new" -c "ALTER DATABASE $prev RENAME TO $tpl" || true
  die "cannot move $DEMO_DATA_TEMPLATE; the old template keeps serving"
fi
if ! mv -T -- "$data_new" "$DEMO_DATA_TEMPLATE"; then
  mv -T -- "$data_prev" "$DEMO_DATA_TEMPLATE" || true
  su_sql -c "ALTER DATABASE $tpl RENAME TO $new" -c "ALTER DATABASE $prev RENAME TO $tpl" || true
  die "cannot move $data_new; the old template keeps serving"
fi
swapped=1
su_sql -c "COMMENT ON DATABASE $prev IS 'hatamoto-demo-template-prev'" -c "COMMENT ON DATABASE $tpl IS 'hatamoto-demo-template'" >/dev/null \
  || die "swapped, but cannot set the comments: set 'hatamoto-demo-template' on $tpl by hand (docs/deploy/demo-mode.md)"
exec 9>&-
say "swapped: $tpl is the new template (instance $new8), the old one is $prev (instance $old8)"

# 9. one reset from the new template; it takes the reset lock itself (retry only while an hourly reset holds it)
rc=1
for try in 1 2 3 4 5; do
  rc=0
  bash "$DEMO_SRC/deploy/demo/reset.sh" --config "$CONFIG" >"$tmp/reset.out" 2>&1 || rc=$?
  cat "$tmp/reset.out"
  [ "$rc" = 0 ] && break
  if [ "$rc" != 2 ] || ! grep -q 'another reset is running' "$tmp/reset.out"; then break; fi
  say "a reset is running (try $try of 5); waiting"
  sleep "${DEMO_REBUILD_RETRY_SLEEP:-20}"
done
[ "$rc" = 0 ] || die "reset.sh failed (exit $rc) after the swap; $prev and $data_prev are kept (docs/deploy/demo-mode.md)"

# 10. the old template and its plugin roles
su_sql -c "DROP DATABASE $prev WITH (FORCE)" || die "cannot drop $prev"
rm -rf -- "$data_prev"
su_sql -q -v ids="$old8" -f "$DEMO_SRC/deploy/demo/drop-stale-roles.sql" >/dev/null || die "drop-stale-roles.sql ids=$old8"
say "done: $tpl rebuilt (instance $old8 -> $new8), $DEMO_DB reset from it"
