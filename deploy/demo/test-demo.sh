#!/usr/bin/env bash
# test-demo.sh - proves the demo's deploy side on a throwaway PostgreSQL cluster and a local
# server, with nothing on this machine touched outside $TMPDIR:
#   setup.sql (roles, template database), the seeded template, reset.sh (dry run, a real run, a
#   second run, refusals), isolation of the demo roles from a stand-in main database, the unit
#   files, and the Caddy block (validate + live headers).
# Needs PG_BIN (initdb, pg_ctl, psql), Go (or HATAMOTO_BIN), caddy (REAL_CADDY) and python3.
# Before that, without PG_BIN, it also checks the demos' data files (JSON, pitch limits, the hotel photos' credits and size,
# the publisher seed's licensed photos and their CREDITS.md rows) and the publisher site sync check (same, drift, unknown commit, skip).
# Without PG_BIN it prints a note and exits 0. Env: PG_BIN, HATAMOTO_BIN, REAL_CADDY, PGPORT_T (55951), APP_PORT (18192).
set -Eeuo pipefail
cd "$(git rev-parse --show-toplevel)"
here=deploy/demo
for f in $here/reset.sh $here/rebuild.sh $here/test-demo.sh $here/hn/seed.sh $here/hotel/seed.sh $here/publisher/seed.sh $here/publisher/check-site-sync.sh $here/retail/seed.sh $here/studio/seed.sh $here/restaurant/seed.sh $here/realty/seed.sh $here/charity/seed.sh $here/directory/seed.sh $here/realty/check-site-sync.sh scripts/demo-seed.sh scripts/demo-seed-kit.sh; do bash -n "$f"; done
python3 - "$here" <<'PY' || { echo "FAIL demo data files"; exit 1; }
import json, os, sys
here = sys.argv[1]
for f in ("hn/pitch.json", "hn/stories.json", "hotel/pitch.json", "hotel/pages.json", "publisher/pitch.json", "publisher/site/seed.json", "retail/pitch.json", "retail/content.json", "studio/pitch.json", "studio/content.json", "restaurant/pitch.json", "restaurant/content.json", "realty/pitch.json", "realty/content.json", "realty/site/seed.json", "charity/pitch.json", "directory/pitch.json", "charity/content.json"):
    json.load(open(os.path.join(here, f), encoding="utf-8"))
for f in ("hn/pitch.json", "hotel/pitch.json", "publisher/pitch.json", "retail/pitch.json", "studio/pitch.json", "restaurant/pitch.json", "realty/pitch.json", "charity/pitch.json", "directory/pitch.json"):
    for k, v in json.load(open(os.path.join(here, f), encoding="utf-8")).items():
        assert len(v["body"]) <= 400 and len(v.get("title", "")) <= 80, (f, k)
m = os.path.join(here, "hotel/media")
notice = open(os.path.join(m, "NOTICE.md"), encoding="utf-8").read()
jpgs = sorted(x for x in os.listdir(m) if x.endswith(".jpg"))
assert jpgs and all("| %s |" % x in notice for x in jpgs), "a photo has no NOTICE.md row"
assert all(os.path.getsize(os.path.join(m, x)) <= 200_000 for x in jpgs), "a photo is over 200 KB"
assert sum(os.path.getsize(os.path.join(m, x)) for x in jpgs) < 2_000_000, "the photos exceed 2 MB"
import py_compile, tempfile
for f in ("publisher/seed.py", "retail/seed.py", "studio/seed.py", "restaurant/seed.py", "realty/seed.py", "charity/seed.py"):
    py_compile.compile(os.path.join(here, f), cfile=os.path.join(tempfile.mkdtemp(), "seed.pyc"), doraise=True)
ps = os.path.join(here, "publisher/site"); pc = json.load(open(os.path.join(ps, "seed.json"), encoding="utf-8"))
gated = [p for p in pc["posts"] if (p.get("attributes") or {}).get("access")]
assert len(pc["posts"]) == 12 and len(gated) == 5 and all(p["content"].count("hm-cut") == 1 for p in gated), "publisher posts or their cuts"
# Licensed photos are allowed for the publisher only in site/media, each with a CREDITS.md row that names its licence.
pm = os.path.join(ps, "media"); IMG = (".png", ".jpg", ".jpeg", ".webp")
head, rows = None, {}
for line in open(os.path.join(pm, "CREDITS.md"), encoding="utf-8"):
    if line.startswith("|") and set(line.strip()) - set("|-: "):
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if head is None: head = [c.lower() for c in cells]
        else: rows[cells[0]] = dict(zip(head, cells))
imgs = sorted(x for x in os.listdir(pm) if x.lower().endswith(IMG))
assert imgs and all(rows.get(x, {}).get("licence") for x in imgs), "a publisher photo has no CREDITS.md row with a licence"
assert all(os.path.getsize(os.path.join(pm, x)) <= 512_000 for x in imgs), "a publisher photo is over 512 KB"
assert sum(os.path.getsize(os.path.join(pm, x)) for x in imgs) <= 3_000_000, "the publisher photos exceed 3 MB"
assert sorted(os.path.basename(m["file"]) for m in pc["media"]) == imgs, "publisher seed media and committed photos differ"
stray = [os.path.join(d, x) for d, _, fs in os.walk(os.path.join(here, "publisher")) for x in fs if x.lower().endswith(IMG) and d != pm]
assert not stray, "publisher images belong in publisher/site/media with a CREDITS.md row: %s" % stray
rc = json.load(open(os.path.join(here, "retail/content.json"), encoding="utf-8"))
assert len(rc["products"]) == 16 and len(rc["categories"]) == 4, "retail products or categories"
for p in rc["products"]:
    keys = [v["key"] for v in p["attributes"].get("variants") or []] or [""]
    assert sorted(keys) == sorted(p["stock"]), "retail stock does not match the variants of " + p["slug"]
assert any(p["attributes"].get("pickup_only") for p in rc["products"]) and len(rc["zones"]) == 2 and len(rc["pickups"]) == 1, "retail delivery setup"
assert not [x for x in os.listdir(os.path.join(here, "retail")) if x.endswith((".png", ".jpg"))], "the retail images are drawn at seed time, not committed"
sc = json.load(open(os.path.join(here, "studio/content.json"), encoding="utf-8"))
assert len(sc["entries"]["class"]) == 7 and len(sc["entries"]["instructor"]) == 4 and 12 <= len(sc["rules"]) <= 16 and len(sc["products"]) == 4, "studio content"
assert not [x for x in os.listdir(os.path.join(here, "studio")) if x.endswith((".png", ".jpg"))], "the studio images are drawn at seed time, not committed"
rc = json.load(open(os.path.join(here, "restaurant/content.json"), encoding="utf-8"))
assert len(rc["menus"]) == 3 and len(rc["experiences"]) == 2 and len(rc["spaces"]) == 2 and len(rc["tables"]) == 14 and len(rc["services"]) == 2, "restaurant content"
assert not [x for x in os.listdir(os.path.join(here, "restaurant")) if x.endswith((".png", ".jpg"))], "the restaurant images are drawn at seed time, not committed"
rs = os.path.join(here, "realty/site"); rc = json.load(open(os.path.join(rs, "seed.json"), encoding="utf-8"))
assert len(rc["entries"]["listing"]) == 14 and len(rc["entries"]["agent"]) == 3 and len(rc["entries"]["area"]) == 3, "realty seed entries"
rm = os.path.join(rs, "media"); rnotice = open(os.path.join(rm, "CREDITS.md"), encoding="utf-8").read()
assert all(m["file"].startswith("media/") and os.path.isfile(os.path.join(rs, m["file"])) and ("| %s |" % os.path.basename(m["file"])) in rnotice for m in rc["media"]), "a realty photo is missing or has no CREDITS.md row"
rk = json.load(open(os.path.join(here, "realty/content.json"), encoding="utf-8"))
assert not [s for pg in rk["pages"].values() for p in pg for s in [json.dumps(p)] if "Replace this text" in s or "Add your own details" in s], "realty page text still has placeholders"
assert all(path == "/" or path.lstrip("/") in rk["pages"] for path in rk["check"]), "a realty check path is not a page"
print("ok   demo data files: JSON, pitch limits, hotel photos credited and within budget, publisher content and licensed photos credited, retail and studio content and realty content and seed.py")
PY
# pub_check must stop on the gated-post check itself when `seed.py check` fails or prints nothing (a process
# substitution would hide its exit status). The stub fakes only `check`; every other subcommand is the real seed.py.
pc=$(mktemp -d)
for stub in fail empty; do
  printf 'import os, sys\nif sys.argv[1] == "check":\n    sys.exit(%s)\nos.execvp("python3", ["python3", "%s/publisher/seed.py"] + sys.argv[1:])\n' "$([ $stub = fail ] && echo 1 || echo 0)" "$here" >"$pc/$stub.py"
done
for stub in fail empty; do
  want="cannot derive the gated-post checks"; [ $stub = empty ] && want="no gated post to check"
  out=$( ( die() { echo "$*" >&2; exit 2; }; curl() { case "$*" in *http_code*) echo 200 ;; *) echo 'Payments are not set up' ;; esac; }; PSQL=true; BASE=http://x; . $here/publisher/seed.sh; PUB_PY=$pc/$stub.py; pub_check ) 2>&1 >/dev/null || true)
  case $out in *"$want"*) ;; *) rm -rf "$pc"; echo "FAIL publisher pub_check does not stop on '$want' when seed.py check $stub (got: $out)"; exit 1 ;; esac
done
# The /about credit check compares unescaped text: a name with an apostrophe passes however the page escapes it.
mkdir -p "$pc/s/media"; : >"$pc/s/seed.json"
printf '| File | Title | Creator | Licence |\n|---|---|---|---|\n| a.jpg | A | Seán O'"'"'Brien | CC BY 4.0 |\n' >"$pc/s/media/CREDITS.md"
printf 'import sys\nif sys.argv[1] == "check":\n    print("/p\\tB\\tA")\nelse:\n    exec(open("%s/publisher/seed.py").read())\n' "$here" >"$pc/cred.py"
for about in 'Photo credits Seán O&#39;Brien' 'Photo credits Seán O&#x27;Brien' 'Photo credits Seán O&#34;Brien'; do
  want=0; [[ $about == *'#34'* ]] && want=2
  out=$( ( die() { echo "$*" >&2; exit 2; }; curl() { case "$*" in *http_code*) echo 200 ;; */p) echo B ;; */about) echo "$about" ;; *) echo 'Payments are not set up' ;; esac; }; PSQL=true; BASE=http://x; . $here/publisher/seed.sh; PUB_PY=$pc/cred.py; PUB_SEED=$pc/s/seed.json; pub_check ) 2>&1 >/dev/null; echo "rc=$?")
  case "$want:$out" in 0:rc=0|2:*"does not credit"*) ;; *) rm -rf "$pc"; echo "FAIL publisher /about credit check with an apostrophe in '$about' ($out)"; exit 1 ;; esac
done
rm -rf "$pc"; echo "ok   publisher pub_check stops when the gated-post check fails or is empty; credits compare unescaped"
# ---- realty: the vendored site seed is the one the pin names, and `seed.py plan` links every home to its agent and area ----
rp=$(mktemp -d); mkdir -p "$rp/th/site-types"; cp -r $here/realty/site "$rp/th/site-types/realty"
git -C "$rp/th" init -q && git -C "$rp/th" add -A && git -C "$rp/th" -c user.name=t -c user.email=t@example.test commit -qm seed
HATAMOTO_THEMES_DIR="$rp/th" HATAMOTO_THEMES_REF=HEAD bash $here/realty/check-site-sync.sh >/dev/null 2>&1 || { echo "FAIL realty site sync: an identical copy is reported as drift"; exit 1; }
HATAMOTO_THEMES_DIR= bash $here/realty/check-site-sync.sh | grep -q '^skip:' || { echo "FAIL realty site sync: no skip without a checkout"; exit 1; }
python3 - "$here/realty" "$rp" <<'PY' || { echo "FAIL realty seed.py plan"; exit 1; }
import json, os, subprocess, sys
d, tmp = sys.argv[1], sys.argv[2]
seed = os.path.join(d, "site/seed.json"); S = json.load(open(seed))
mp = os.path.join(tmp, "media.tsv"); ents = os.path.join(tmp, "ents.tsv")
open(mp, "w").write("".join("%s\t/media/x/%s\n" % (m["name"], m["name"]) for m in S["media"]))
open(ents, "w").write("".join("id-%s\tpublished\t%s\t%s\t%s\n" % (e["slug"], s, e["slug"], e["name"]) for s in ("agent", "area") for e in S["entries"][s]))
def run(*a): return subprocess.run(["python3", os.path.join(d, "seed.py"), *a], capture_output=True, text=True, check=True).stdout.splitlines()
assert len(run("plan", seed, mp, "agent,area", ents)) == 6
rows = [l.split("\t") for l in run("plan", seed, mp, "listing", ents)]
assert len(rows) == 14 and all("{{" not in r[4] for r in rows), "an unresolved reference"
a = {r[2]: json.loads(r[4]) for r in rows}
assert a["harbour-view-terrace"]["contact"] == ["id-sarah-hale"] and a["harbour-view-terrace"]["area"] == ["id-kingsbridge"]
assert "listing-enquiry" in a["harbour-view-terrace"]["content"] and "listing-enquiry" not in a["ropewalk-terrace"]["content"], "the enquiry form goes on open homes only"
paths = run("paths", seed); assert paths[0] == "/" and "/property/harbour-view-terrace" in paths
PY
rm -rf "$rp"; echo "ok   realty: site sync (same, skip), seed.py plan resolves agents, areas and the enquiry form"
# ---- the publisher site sync check, against a throwaway themes repository (no PG, no network) ------------
st=$(mktemp -d); mkdir -p "$st/th/site-types"; cp -r $here/publisher/site "$st/th/site-types/publisher"
git -C "$st/th" init -q && git -C "$st/th" add -A && git -C "$st/th" -c user.name=t -c user.email=t@example.test commit -qm seed
sync() { HATAMOTO_THEMES_DIR=$1 HATAMOTO_THEMES_REF=${2:-HEAD} bash $here/publisher/check-site-sync.sh >/dev/null 2>&1; }
sync "$st/th" || { echo "FAIL site sync: an identical copy is reported as drift"; exit 1; }
HATAMOTO_THEMES_DIR= bash $here/publisher/check-site-sync.sh | grep -q '^skip:' || { echo "FAIL site sync: no skip without a checkout"; exit 1; }
printf ' ' >>"$st/th/site-types/publisher/seed.json"; git -C "$st/th" -c user.name=t -c user.email=t@example.test commit -qam drift
rc=0; sync "$st/th" || rc=$?; [ "$rc" = 1 ] || { echo "FAIL site sync: drift not caught ($rc)"; exit 1; }
rc=0; sync "$st/th" 0000000000000000000000000000000000000000 || rc=$?; [ "$rc" = 2 ] || { echo "FAIL site sync: unknown commit ($rc)"; exit 1; }
rm -rf "$st"; echo "ok   publisher site sync check: same, drift, unknown commit, skip"
PG_BIN=${PG_BIN:-$(dirname "$(command -v initdb 2>/dev/null || echo /nonexistent/x)")}
if [ ! -x "$PG_BIN/initdb" ]; then echo "test-demo: no PostgreSQL (set PG_BIN); only the syntax was checked"; exit 0; fi
CADDY=${REAL_CADDY:-$(command -v caddy || true)}
export TMPDIR=${TMPDIR:-/tmp}
D=$(mktemp -d "$TMPDIR/demo-reset.XXXXXX")
PORT=${PGPORT_T:-55951}; APP=${APP_PORT:-18192}
cleanup() {
  [ -f "$D/svc.pid" ] && kill "$(cat "$D/svc.pid")" 2>/dev/null || true
  [ -f "$D/caddy.pid" ] && kill "$(cat "$D/caddy.pid")" 2>/dev/null || true
  [ -f "$D/up.pid" ] && kill "$(cat "$D/up.pid")" 2>/dev/null || true
  "$PG_BIN/pg_ctl" -D "$PGDEMO" -m immediate stop >/dev/null 2>&1 || true
  "$PG_BIN/pg_ctl" -D "$D/main-pg" -m immediate stop >/dev/null 2>&1 || true; rm -rf "$D"; }
trap cleanup EXIT
ok() { echo "ok   $*"; }
fail() { echo "FAIL $*"; for f in "$D"/*.log; do [ -f "$f" ] && { echo "--- $f"; tail -8 "$f"; }; done; exit 1; }
BIN=${HATAMOTO_BIN:-$D/hatamoto}
[ -x "$BIN" ] || (cd backend && go build -o "$BIN" ./cmd/hatamoto)

# ---- the demo's own cluster, built as the runbook does (docs/deploy/public-demo.md, step 3) ----------
# Two clusters: the demo's (PORT, the deploy/demo conf files) and a stand-in for the main site's (MPORT).
MPORT=$((PORT+1)); SOCK=$D/sock; mkdir -m 0700 "$SOCK"
PGDEMO=$D/var-lib/pg
"$PG_BIN/initdb" -D "$PGDEMO" -E UTF8 -U postgres --auth-local=trust --auth-host=scram-sha-256 >/dev/null
cp $here/postgresql.demo.conf "$PGDEMO/postgresql.demo.conf"; echo "include 'postgresql.demo.conf'" >> "$PGDEMO/postgresql.conf"
cp $here/pg_hba.demo.conf "$PGDEMO/pg_hba.conf"
HBA=$PGDEMO/pg_hba.conf
# seeding only (runbook step 6): the demo role may reach the template database; removed again after the seed
sed -i '1i host  hatamoto_demo_template  hatamoto_demo  127.0.0.1/32  scram-sha-256' "$HBA"
# the unit passes the port and the socket directory on the command line; so does this test
"$PG_BIN/pg_ctl" -D "$PGDEMO" -o "-p $PORT -k $SOCK" -l "$D/pg.log" -w start >/dev/null
can_connect() { SU -c "select has_database_privilege('$1','$2','CONNECT')"; } # can_connect ROLE DB -> t|f
SU() { "$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -At -v ON_ERROR_STOP=1 "$@"; }
AS() { # AS ROLE PASSWORD DB sql...
  local r=$1 p=$2 db=$3; shift 3; PGPASSWORD=$p "$PG_BIN/psql" -h 127.0.0.1 -p "$PORT" -U "$r" -d "$db" -X -At "$@"; }
[ "$(SU -c "show cluster_name")" = hatamoto-demo ] && [ "$(SU -c "show max_connections")" = 120 ] && [ "$(SU -c "show temp_file_limit")" = 32MB ] \
  && [ "$(SU -c "show max_parallel_workers_per_gather")" = 0 ] && [ "$(SU -c "show listen_addresses")" = 127.0.0.1 ] || fail "the demo cluster does not carry postgresql.demo.conf"
ok "own cluster: cluster_name hatamoto-demo, max_connections 120, temp_file_limit 32MB (per process; no parallel workers), loopback only"
"$PG_BIN/psql" -h 127.0.0.1 -p "$PORT" -U postgres -d postgres -X -At -c "select 1" >/dev/null 2>&1 && fail "the superuser connects over TCP"
ok "the cluster's superuser has no TCP login (socket only)"

# a stand-in for the main site's cluster: its own port, data dir, role and database, with a row that must survive everything
echo pw > "$D/pw"
"$PG_BIN/initdb" -D "$D/main-pg" -E UTF8 -A scram-sha-256 --pwfile="$D/pw" -U postgres >/dev/null
"$PG_BIN/pg_ctl" -D "$D/main-pg" -o "-p $MPORT -k $D -c listen_addresses=127.0.0.1" -l "$D/main-pg.log" -w start >/dev/null
MSU() { PGPASSWORD=pw "$PG_BIN/psql" -h 127.0.0.1 -p "$MPORT" -U postgres -X -At -v ON_ERROR_STOP=1 "$@"; }
MSU -c "create role mainapp login password 'mainpw'" >/dev/null
MSU -c "create database hatamoto_core_fake owner mainapp" >/dev/null
PGPASSWORD=mainpw "$PG_BIN/psql" -h 127.0.0.1 -p "$MPORT" -U mainapp -d hatamoto_core_fake -X -At -c "create table keep(x int); insert into keep values (42)" >/dev/null
main_oid=$(MSU -c "select oid from pg_database where datname='hatamoto_core_fake'")

# ---- setup.sql, twice (idempotent), with the passwords from the environment only -------------
export DEMO_APP_PASSWORD=$(head -c 24 /dev/urandom | base64 | tr -dc A-Za-z0-9)aaaaaaaa DEMO_RESET_PASSWORD=$(head -c 24 /dev/urandom | base64 | tr -dc A-Za-z0-9)bbbbbbbb
"$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -q -v ON_ERROR_STOP=1 -f $here/setup.sql >/dev/null
# a re-run needs no passwords and leaves the existing ones alone (the env files stay valid)
env -u DEMO_APP_PASSWORD -u DEMO_RESET_PASSWORD "$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -q -v ON_ERROR_STOP=1 -f $here/setup.sql >/dev/null || fail "setup.sql re-run without passwords"
PGPASSWORD=$DEMO_APP_PASSWORD "$PG_BIN/psql" -h 127.0.0.1 -p "$PORT" -U hatamoto_demo -d hatamoto_demo_template -X -At -c "select 1" >/dev/null 2>&1 || fail "the re-run changed the demo role's password"
PGPASSWORD=$DEMO_RESET_PASSWORD "$PG_BIN/psql" -h 127.0.0.1 -p "$PORT" -U hatamoto_demo_reset -d postgres -X -At -c "select 1" >/dev/null 2>&1 || fail "the re-run changed the reset role's password"
ok "setup.sql runs twice; the second run keeps the passwords"
SU -c "create role nopriv nologin" >/dev/null
[ "$(can_connect nopriv hatamoto_demo_template)" = f ] && [ "$(can_connect hatamoto_demo_reset hatamoto_demo_template)" = t ] || fail "setup.sql: CONNECT on the template is not revoked from PUBLIC"
SU -c "drop role nopriv" >/dev/null
ok "setup.sql revokes CONNECT on the template from PUBLIC; the reset role keeps it"
DEMO_ROTATE_PASSWORDS=1 DEMO_APP_PASSWORD= DEMO_RESET_PASSWORD= "$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -f $here/setup.sql 2>&1 | grep -q "set DEMO_APP_PASSWORD" && ok "setup.sql refuses empty passwords when it must set them"
attrs=$(SU -c "select rolname, rolsuper, rolcreaterole, rolcreatedb, rolreplication, rolbypassrls from pg_roles where rolname like 'hatamoto_demo%' order by 1")
[ "$attrs" = $'hatamoto_demo|f|f|f|f|f\nhatamoto_demo_reset|f|f|t|f|f' ] || fail "role attributes: $attrs"
ok "demo role: no superuser/createrole/createdb; reset role: createdb only"

# ---- layout: data dir, seeded template data dir, env files ------------------------------------
R=$D/var-lib; mkdir -p "$R/data" "$R/template-data"; touch "$R/data/.hatamoto-demo"
APP_URL="postgresql://hatamoto_demo:$DEMO_APP_PASSWORD@127.0.0.1:$PORT/hatamoto_demo?sslmode=disable"
cat > "$D/demo.env" <<ENV
ENVIRONMENT=development
API_HOST=127.0.0.1
API_PORT=$APP
PUBLIC_BASE_URL=http://127.0.0.1:$APP
DATABASE_URL=$APP_URL
HATAMOTO_DATA=$R/data
MEDIA_UPLOAD_DIR=$R/data/uploads
HATAMOTO_DEMO=1
CSP_ENFORCE=true
HATAMOTO_DEMO_LOGIN_EMAIL=demo@example.test
HATAMOTO_DEMO_LOGIN_PASSWORD=demo-password-123
HATAMOTO_REGISTRY_URL=off
WORKER_DISABLE_JOBS=agent_ranges_refresh,agent_verify,update_check,webhook_deliver,webhook_prune
HATAMOTO_AGENT_RANGES=off
ENV
echo "127.0.0.1:$PORT:*:hatamoto_demo_reset:$DEMO_RESET_PASSWORD" > "$D/pgpass"; chmod 600 "$D/pgpass"
cat > "$D/reset.env" <<ENV
DEMO_APP_ENV=$D/demo.env
DEMO_DB=hatamoto_demo
DEMO_TEMPLATE_DB=hatamoto_demo_template
DEMO_OWNER_ROLE=hatamoto_demo
DEMO_DATA_DIR=$R/data
DEMO_DATA_TEMPLATE=$R/template-data
DEMO_DATA_ROOT=$R
DEMO_PG_DATA=$(realpath "$PGDEMO")
DEMO_PG_PORT=$PORT
DEMO_ADMIN_URL=postgresql://hatamoto_demo_reset@127.0.0.1:$PORT/postgres?sslmode=disable
DEMO_PGPASSFILE=$D/pgpass
DEMO_UNIT=hatamoto-demo.service
DEMO_USER=$(id -un)
DEMO_HEALTH_URL=http://127.0.0.1:$APP/health
DEMO_BALLAST_MB=4
ENV

# ---- the template: roles' bootstrap, then boot + seed it (as the demo role) ---------------------
# the app's way of making plugin roles, on the empty template (it travels with every copy); then the seed
SU -d hatamoto_demo_template -q -v app_role=hatamoto_demo -f deploy/sql/role-admin-bootstrap.sql >/dev/null 2>&1 || fail "plugin role bootstrap on the template"
ok "plugin role bootstrap runs on the template"
TPL_URL="postgresql://hatamoto_demo:$DEMO_APP_PASSWORD@127.0.0.1:$PORT/hatamoto_demo_template?sslmode=disable"
( set -a; . "$D/demo.env"; set +a
  export DATABASE_URL=$TPL_URL HATAMOTO_DATA=$R/template-data MEDIA_UPLOAD_DIR=$R/template-data/uploads
  "$BIN" serve >"$D/tpl.log" 2>&1 & echo $! > "$D/tpl.pid"
  for _ in $(seq 1 60); do curl -fs -o /dev/null "http://127.0.0.1:$APP/health" && break; sleep 1; done
  curl -fs -o /dev/null "http://127.0.0.1:$APP/health" || exit 1
  DATABASE_URL=$TPL_URL HATAMOTO_BIN=$BIN BASE=http://127.0.0.1:$APP bash scripts/demo-seed.sh >"$D/seed.log" 2>&1; rc=$?
  kill "$(cat "$D/tpl.pid")"; wait "$(cat "$D/tpl.pid")" 2>/dev/null; exit $rc ) || fail "seeding the template"
ok "template database seeded by the demo role"
# seeding is over: the demo role no longer reaches the template database (runbook step 6)
sed -i '/^host  hatamoto_demo_template  hatamoto_demo  127/d' "$HBA"; "$PG_BIN/pg_ctl" -D "$PGDEMO" reload >/dev/null; sleep 1
AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo_template -c "select 1" >/dev/null 2>&1 && fail "the demo role still connects to the template database"
ok "after seeding, the demo role cannot connect to the template database"
[ "$(SU -d hatamoto_demo_template -c "select count(*) from hatamoto_entities")" -gt 3 ] || fail "template has no content"

# ---- a stand-in for systemctl that runs the real server --------------------------------------
cat > "$D/systemctl" <<STUB
#!/usr/bin/env bash
echo "systemctl \$*" >> "$D/systemctl.log"
u=\${2:-}
case "\$u" in
  hatamoto-demo@*.service) n=\${u#hatamoto-demo@}; n=\${n%.service}   # a further demo: record only, no server (CURL=true in its resets)
     mkdir -p "$D/\$n"
     case "\$1" in start) touch "$D/\$n/running" ;; stop) rm -f "$D/\$n/running" ;; esac; exit 0 ;;
esac
case "\$1" in
  start) if [ "\${2:-}" = hatamoto-demo-pg.service ]; then   # the demo's Postgres unit
           "$PG_BIN/pg_ctl" -D "$PGDEMO" -o "-p $PORT -k $SOCK" -l "$D/pg.log" -w start >/dev/null 2>&1; exit 0; fi
         set -a; . "$D/demo.env"; set +a
         setsid "$BIN" serve >> "$D/svc.log" 2>&1 < /dev/null & echo \$! > "$D/svc.pid" ;;
  stop)  [ -f "$D/svc.pid" ] && { kill "\$(cat "$D/svc.pid")" 2>/dev/null || true; for _ in \$(seq 1 20); do kill -0 "\$(cat "$D/svc.pid")" 2>/dev/null || break; sleep 0.5; done; rm -f "$D/svc.pid"; } ; exit 0 ;;
esac
STUB
chmod +x "$D/systemctl"
reset() { DEMO_ALLOW_USER_MISMATCH=${DEMO_ALLOW_USER_MISMATCH-1} SYSTEMCTL="$D/systemctl" PSQL="${PSQL:-$PG_BIN/psql}" DEMO_LOCK="$D/lock" bash $here/reset.sh --config "${CFG:-$D/reset.env}" "$@"; }

# ---- dry run: checks pass, nothing changes -----------------------------------------------------
echo sentinel > "$R/data/sentinel"
reset --dry-run >"$D/dry.out" 2>&1 || { cat "$D/dry.out"; fail "dry run"; }
grep -q "checks passed" "$D/dry.out" && grep -q "would: stop" "$D/dry.out" && grep -q "would: create hatamoto_demo from template" "$D/dry.out" || { cat "$D/dry.out"; fail "dry run output"; }
[ -f "$R/data/sentinel" ] && [ ! -e "$D/systemctl.log" ] && [ "$(SU -c "select count(*) from pg_database where datname='hatamoto_demo'")" = 0 ] || fail "the dry run changed something"
ok "dry run: every step listed, nothing changed"

# ---- real run 1 (the demo database does not exist yet) -----------------------------------------
reset >"$D/run1.out" 2>&1 || { cat "$D/run1.out"; fail "first reset"; }
grep -q "healthy: the demo is reset" "$D/run1.out" || fail "no health line"
[ ! -e "$R/data/sentinel" ] && [ -f "$R/data/.hatamoto-demo" ] || fail "data dir not wiped / marker lost"
curl -fs "http://127.0.0.1:$APP/features" | grep -q "data-hm-demo-banner" || fail "the reset demo does not serve the seeded site"
# the seeded pages under an enforced CSP (as demo.env sets): the enforcing header is there, and the seed content
# (and the demo banner) bring no inline script or inline handler that the policy would block
for path in / /about /contact /features /blog /blog/what-to-try; do
  curl -fsS -D "$D/h.txt" -o "$D/page.html" "http://127.0.0.1:$APP$path" || fail "GET $path"
  grep -qi '^content-security-policy:' "$D/h.txt" && ! grep -qi '^content-security-policy-report-only:' "$D/h.txt" || { cat "$D/h.txt"; fail "$path: no enforcing Content-Security-Policy header"; }
  # an executable inline script would be blocked; JSON-LD and speculation-rules data blocks are not executed
  ! grep -iE '<script' "$D/page.html" | grep -viE ' src=|ld\+json|speculationrules' | grep -q . || fail "$path: an inline <script>"
  ! grep -qiE ' on(click|load|error|mouseover|submit|focus)=' "$D/page.html" || fail "$path: an inline event handler"
done
ok "the seeded pages are served with an enforcing CSP and contain no inline script or handler"
[ "$(SU -c "select shobj_description(oid,'pg_database') from pg_database where datname='hatamoto_demo'")" = hatamoto-demo ] || fail "demo database comment"
[ "$(SU -c "select pg_get_userbyid(datdba) from pg_database where datname='hatamoto_demo'")" = hatamoto_demo ] || fail "owner"
ok "real run: database recreated from the template, data dir restored, service started, healthy"
SU -c "create role nopriv nologin" >/dev/null
[ "$(can_connect nopriv hatamoto_demo)" = f ] && [ "$(can_connect hatamoto_demo hatamoto_demo)" = t ] && [ "$(can_connect hatamoto_demo_reset hatamoto_demo)" = t ] || fail "the reset did not set CONNECT on the demo database"
SU -c "drop role nopriv" >/dev/null
SU -c "select datacl from pg_database where datname='hatamoto_demo'" | grep -qE '(^\{|,)=[A-Za-z]*c[A-Za-z]*/' && fail "the demo database still grants CONNECT to PUBLIC"
ok "the reset leaves CONNECT to the owner and the reset role only (no CONNECT for PUBLIC in datacl)"

# ---- vandalism disappears on the next run; a second run is safe ---------------------------------
DATABASE_URL=$APP_URL HATAMOTO_DATA=$R/data "$BIN" entity create --schema post --name "Vandal" --slug vandal --publish >/dev/null 2>&1 || fail "could not vandalise"
echo junk > "$R/data/uploads/vandal.txt"
[ "$(AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo -c "select count(*) from hatamoto_entities where slug='vandal'")" = 1 ] || fail "vandal row missing"
# a visitor installs a plugin: the app makes its role (cluster-wide) and schema, as plugindb does
id8=$(SU -d hatamoto_demo -c "select left(id,8) from hatamoto_instance")
SU -c "create role vtmp login password 'x'" >/dev/null; verifier=$(SU -c "select rolpassword from pg_authid where rolname='vtmp'"); SU -c "drop role vtmp" >/dev/null
AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo -v ON_ERROR_STOP=1 -c "select hatamoto_admin.provision_plugin_role('vandalplug', '$verifier')" \
  -c "grant connect on database hatamoto_demo to hm_p_${id8}_vandalplug" \
  -c "begin; create schema plugin_vandalplug authorization hm_p_${id8}_vandalplug; set local role hm_p_${id8}_vandalplug; create table plugin_vandalplug.t(x int); commit" >/dev/null 2>"$D/prov.err" || { cat "$D/prov.err"; fail "could not make the vandal plugin role"; }
# roles the reset must NOT touch: another database's plugin role, and one made by hand for this database
SU -c "create role hm_p_deadbeef_other nologin" >/dev/null; SU -c "create role hm_p_${id8}_byhand nologin" >/dev/null
[ "$(SU -c "select count(*) from pg_roles where rolname='hm_p_${id8}_vandalplug'")" = 1 ] || fail "orphan role not created"
reset --dry-run >"$D/dry2.out" 2>&1 || { cat "$D/dry2.out"; fail "dry run with an orphan"; }
grep -q "dropping plugin role hm_p_${id8}_vandalplug" "$D/dry2.out" && [ "$(SU -c "select count(*) from pg_roles where rolname='hm_p_${id8}_vandalplug'")" = 1 ] || { cat "$D/dry2.out"; fail "dry run did not list (or dropped) the orphan"; }
reset >"$D/run2.out" 2>&1 || { cat "$D/run2.out"; fail "second reset"; }
[ "$(SU -c "select count(*) from pg_roles where rolname='hm_p_${id8}_vandalplug'")" = 0 ] || { cat "$D/run2.out"; fail "the orphaned plugin role survived the reset"; }
[ "$(SU -c "select count(*) from pg_roles where rolname in ('hm_p_deadbeef_other','hm_p_${id8}_byhand')")" = 2 ] || fail "the reset dropped a role that is not this database's plugin role"
[ "$(can_connect hm_p_${id8}_byhand hatamoto_demo)" = t ] && [ "$(can_connect hm_p_deadbeef_other hatamoto_demo)" = f ] || fail "the reset must re-grant CONNECT to this instance's plugin roles only"
SU -c "revoke connect on database hatamoto_demo from hm_p_${id8}_byhand" >/dev/null
SU -c "drop role hm_p_deadbeef_other; drop role hm_p_${id8}_byhand" >/dev/null
ok "orphaned plugin roles are dropped by the reset; other roles are left alone"
[ "$(AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo -c "select count(*) from hatamoto_entities where slug='vandal'")" = 0 ] && [ ! -e "$R/data/uploads/vandal.txt" ] || fail "changes survived the reset"
reset >"$D/run3.out" 2>&1 || fail "a third, immediate reset failed"
ok "changes are gone after a reset; running it again is safe"

# ---- a full demo disk: the ballast and the uploads go first, a downed Postgres is started ---------------
# A fake full state (no mount is possible here): a big file in the uploads and the ballast. A psql wrapper records
# what exists when the reset first talks to Postgres: both must be gone by then.
BALLAST=$R/.ballast; fallocate -l 4M "$BALLAST"; mkdir -p "$R/data/uploads"; head -c 6000000 /dev/zero > "$R/data/uploads/fill.bin"
cat > "$D/psql-spy" <<SPY
#!/usr/bin/env bash
[ -e "$D/spy.out" ] || { { [ -e "$BALLAST" ] && echo ballast || echo no-ballast; [ -e "$R/data/uploads/fill.bin" ] && echo uploads || echo no-uploads; } > "$D/spy.out"; }
exec "$PG_BIN/psql" "\$@"
SPY
chmod +x "$D/psql-spy"; rm -f "$D/spy.out"
PSQL="$D/psql-spy" reset >"$D/full.out" 2>&1 || { cat "$D/full.out"; fail "a reset of a full demo"; }
[ "$(cat "$D/spy.out")" = $'no-ballast\nno-uploads' ] || { cat "$D/spy.out"; fail "the ballast or the uploads still existed at the first Postgres call"; }
[ "$(stat -c %s "$BALLAST")" = 4194304 ] && [ ! -e "$R/data/uploads/fill.bin" ] || fail "the ballast is not back at its size, or the fill survived"
ok "full disk: the ballast and the uploads are deleted before the first Postgres call; the ballast is recreated at the end"
# Postgres down (what a full disk can do): the reset frees room, starts the demo's cluster, and recovers
"$PG_BIN/pg_ctl" -D "$PGDEMO" -m immediate stop >/dev/null
: > "$D/systemctl.log"
reset >"$D/pgdown.out" 2>&1 || { cat "$D/pgdown.out"; fail "a reset with the demo's Postgres down"; }
grep -q "systemctl start hatamoto-demo-pg.service" "$D/systemctl.log" && grep -q "healthy: the demo is reset" "$D/pgdown.out" || { cat "$D/pgdown.out" "$D/systemctl.log"; fail "the downed Postgres was not started"; }
[ "$(SU -c "select count(*) from pg_database where datname='hatamoto_demo'")" = 1 ] || fail "demo database missing after the Postgres-down reset"
ok "Postgres down: the reset starts hatamoto-demo-pg.service after freeing space, then resets as usual"

# ---- the main site's database is untouched ---------------------------------------------------
[ "$(MSU -c "select oid from pg_database where datname='hatamoto_core_fake'")" = "$main_oid" ] && [ "$(PGPASSWORD=mainpw "$PG_BIN/psql" -h 127.0.0.1 -p "$MPORT" -U mainapp -d hatamoto_core_fake -X -At -c "select x from keep")" = 42 ] || fail "main database changed"
ok "the main cluster's database is untouched (same oid, same row)"

# ---- refusals: each one exits 2 and changes nothing -----------------------------------------------
refused() { # refused LABEL CONFIGSED...: a config variant must be refused
  local label=$1; shift
  cp "$D/reset.env" "$D/bad.env"; for e in "$@"; do echo "$e" >> "$D/bad.env"; done
  local before; before=$(SU -c "select oid from pg_database where datname='hatamoto_demo'")
  CFG=$D/bad.env reset >"$D/refuse.out" 2>&1 && { cat "$D/refuse.out"; fail "$label was not refused"; }
  grep -q "REFUSED" "$D/refuse.out" || { cat "$D/refuse.out"; fail "$label: no REFUSED line"; }
  [ "$(SU -c "select oid from pg_database where datname='hatamoto_demo'")" = "$before" ] || fail "$label changed the demo database"
  [ "$(MSU -c "select oid from pg_database where datname='hatamoto_core_fake'")" = "$main_oid" ] || fail "$label touched the main database"
  ok "refused: $label"
}
refused "DEMO_DB is the main database" DEMO_DB=hatamoto_core_fake
refused "DEMO_DB not a demo name" DEMO_DB=postgres
refused "DEMO_DB differs from the service's DATABASE_URL" DEMO_DB=hatamoto_demo_other
refused "template equals the database" DEMO_TEMPLATE_DB=hatamoto_demo
DEMO_ALLOW_USER_MISMATCH= refused "DEMO_USER of another demo" DEMO_USER=hatamoto-demo-hotel
refused "DEMO_UNIT of another demo" DEMO_UNIT=hatamoto-demo@hn.service
refused "the blog demo with another demo's login role" DEMO_OWNER_ROLE=hatamoto_demo_hn
refused "the blog demo with another demo's service env" DEMO_APP_ENV=/etc/hatamoto-demo/hn/demo.env
refused "the blog demo with another demo's template data dir" DEMO_DATA_TEMPLATE=$R/hn/template-data
refused "data dir /opt/hatamoto" DEMO_DATA_DIR=/opt/hatamoto/data
refused "data dir outside the demo root" DEMO_DATA_DIR=$D
refused "data dir with .." DEMO_DATA_DIR=$R/data/../../etc
refused "data dir differs from the service's HATAMOTO_DATA" DEMO_DATA_DIR=$R/template-data
rm "$R/data/.hatamoto-demo"; refused "data dir without the marker"; touch "$R/data/.hatamoto-demo"
SU -c "create database hatamoto_demo_decoy" >/dev/null
mkdir -p "$D/decoy" "$R/decoy/template-data"; sed "s#/hatamoto_demo?#/hatamoto_demo_decoy?#" "$D/demo.env" > "$D/decoy/demo.env"
refused "a database without the demo comment" DEMO_APP_ENV=$D/decoy/demo.env DEMO_DB=hatamoto_demo_decoy DEMO_TEMPLATE_DB=hatamoto_demo_decoy_template DEMO_OWNER_ROLE=hatamoto_demo_decoy DEMO_DATA_TEMPLATE=$R/decoy/template-data DEMO_UNIT=hatamoto-demo@decoy.service
grep -q "is not commented\|not the demo database" "$D/refuse.out" || { cat "$D/refuse.out"; fail "the decoy was refused for another reason than its comment"; }
[ "$(SU -c "select count(*) from pg_database where datname='hatamoto_demo_decoy'")" = 1 ] || fail "the decoy was dropped"
refused "unreadable service env" DEMO_APP_ENV=$D/nope.env
refused "wrong admin password" "DEMO_ADMIN_URL=postgresql://hatamoto_demo_reset:wrong@127.0.0.1:$PORT/postgres?sslmode=disable"
refused "a password in DEMO_ADMIN_URL (it would show in the process list)" "DEMO_ADMIN_URL=postgresql://hatamoto_demo_reset:$DEMO_RESET_PASSWORD@127.0.0.1:$PORT/postgres?sslmode=disable"
chmod 644 "$D/pgpass"; refused "a pgpass file that others can read"; chmod 600 "$D/pgpass"
refused "a data template with dot segments" DEMO_DATA_TEMPLATE=$R/template-data/../template-data

# ---- the guards on WHICH cluster the reset talks to ------------------------------------------------------
# a reset config that points at the main site's cluster (its port and its data dir) must be refused
MSU -c "create role hatamoto_demo_reset login password 'x-main-reset-pw'" >/dev/null
MSU -c "grant pg_read_all_settings to hatamoto_demo_reset" >/dev/null
echo "127.0.0.1:$MPORT:*:hatamoto_demo_reset:x-main-reset-pw" >> "$D/pgpass"
sed "s#@127.0.0.1:$PORT/#@127.0.0.1:$MPORT/#" "$D/demo.env" > "$D/mainport.env"
refused "the demo cluster's port is wrong (the reset config says another port)" DEMO_PG_PORT=$MPORT
refused "the admin URL points at another cluster than DEMO_PG_PORT" "DEMO_ADMIN_URL=postgresql://hatamoto_demo_reset@127.0.0.1:$MPORT/postgres?sslmode=disable"
grep -q "listens on port $MPORT" "$D/refuse.out" || { cat "$D/refuse.out"; fail "no port message"; }
refused "the connected cluster is not the one at DEMO_PG_DATA (a main-site cluster, right port, wrong data dir)" DEMO_APP_ENV=$D/mainport.env DEMO_PG_PORT=$MPORT "DEMO_ADMIN_URL=postgresql://hatamoto_demo_reset@127.0.0.1:$MPORT/postgres?sslmode=disable"
grep -q "data directory" "$D/refuse.out" || { cat "$D/refuse.out"; fail "no data directory message"; }
refused "the demo service connects to another port than DEMO_PG_PORT" DEMO_APP_ENV=$D/mainport.env
refused "DEMO_PG_PORT 5432" DEMO_PG_PORT=5432
refused "DEMO_PG_DATA outside the demo root" DEMO_PG_DATA=/var/lib/postgresql/16/main
refused "DEMO_PG_DATA inside the live data dir" DEMO_PG_DATA=$R/data/pg
refused "DEMO_PG_DATA with dot segments" DEMO_PG_DATA=$R/pg/../pg
sed -i "s/^cluster_name = 'hatamoto-demo'/cluster_name = 'other'/" "$PGDEMO/postgresql.demo.conf"; "$PG_BIN/pg_ctl" -D "$PGDEMO" restart -o "-p $PORT -k $SOCK" -l "$D/pg.log" -w >/dev/null
refused "the cluster is not named hatamoto-demo"
sed -i "s/^cluster_name = 'other'/cluster_name = 'hatamoto-demo'/" "$PGDEMO/postgresql.demo.conf"; "$PG_BIN/pg_ctl" -D "$PGDEMO" restart -o "-p $PORT -k $SOCK" -l "$D/pg.log" -w >/dev/null
reset --dry-run >"$D/dry3.out" 2>&1 || { cat "$D/dry3.out"; fail "dry run after the guards"; }
ok "the cluster guards refuse a wrong port, data dir, name; the right cluster passes"

# ---- isolation: what the demo roles can and cannot do in their cluster -----------------------------------
AS hatamoto_demo "$DEMO_APP_PASSWORD" postgres -c "select 1" >/dev/null 2>&1 && fail "the demo role connects to the postgres database"
AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo_template -c "select 1" >/dev/null 2>&1 && fail "the demo role connects to the template database"
AS hatamoto_demo_reset "$DEMO_RESET_PASSWORD" hatamoto_demo -c "select 1" >/dev/null || fail "the reset role cannot read the demo database"
AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo -c "select 1" >/dev/null || fail "the demo role cannot use its own database"
PGPASSWORD=$DEMO_APP_PASSWORD "$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U hatamoto_demo -d hatamoto_demo -X -At -c "select 1" >/dev/null 2>&1 && fail "the demo role connects over the unix socket"
AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo -c "create role evil" >/dev/null 2>&1 && fail "the demo role creates roles"
AS hatamoto_demo "$DEMO_APP_PASSWORD" hatamoto_demo -c "create database evil" >/dev/null 2>&1 && fail "the demo role creates databases"
AS hatamoto_demo_reset "$DEMO_RESET_PASSWORD" postgres -c "create role evil" >/dev/null 2>&1 && fail "the reset role creates roles"
# the demo roles do not exist in the main cluster at all (its own roles, its own port)
PGPASSWORD=$DEMO_APP_PASSWORD "$PG_BIN/psql" -h 127.0.0.1 -p "$MPORT" -U hatamoto_demo -d hatamoto_core_fake -X -At -c "select 1" >/dev/null 2>&1 && fail "the demo role connects to the main cluster"
[ "$(MSU -c "select count(*) from pg_database where datname='hatamoto_core_fake'")" = 1 ] || fail "main database gone"
ok "isolation: roles stay inside their databases, cannot create roles or databases, and do not exist in the main cluster"
# plugin roles (hm_p_<id>_<name>) reach the demo database, and only it
SU -c "create role hm_p_00000000_probe login password 'probe-pw'" >/dev/null
AS hm_p_00000000_probe probe-pw hatamoto_demo -c "select 1" >/dev/null 2>&1 && fail "a plugin role connects without a CONNECT grant"   # no CONNECT privilege yet, as for a real plugin role
SU -d hatamoto_demo -c "grant connect on database hatamoto_demo to hm_p_00000000_probe" >/dev/null
AS hm_p_00000000_probe probe-pw hatamoto_demo -c "select 1" >/dev/null || fail "a plugin role cannot reach the demo database"
AS hm_p_00000000_probe probe-pw postgres -c "select 1" >/dev/null 2>&1 && fail "a plugin role reaches the postgres database"
AS hm_p_00000000_probe probe-pw hatamoto_demo_template -c "select 1" >/dev/null 2>&1 && fail "a plugin role reaches the template"
SU -d hatamoto_demo -c "revoke connect on database hatamoto_demo from hm_p_00000000_probe" >/dev/null; SU -c "drop role hm_p_00000000_probe" >/dev/null
ok "plugin roles reach only the demo database (pg_hba)"

# ---- an upgrade: a new template gets a new instance id; drop-stale-roles.sql removes the old roles ------
# (after a new release: drop both databases, drop the stale roles, recreate the template; the caller names the ids)
old8=$(SU -d hatamoto_demo_template -c "select left(id,8) from hatamoto_instance")
"$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -q -v ON_ERROR_STOP=1 -c "drop database hatamoto_demo with (force)" -c "drop database hatamoto_demo_template with (force)" >/dev/null
SU -c "select count(*) from pg_roles where rolname like 'hatamoto\_role\_admin\_%' or rolname like 'hm\_p\_%'" | grep -qv '^0$' || fail "the test cluster has no role-admin/plugin roles to drop"
stale_roles="select count(*) from pg_roles where rolname like 'hatamoto\\_role\\_admin\\_%' or rolname like 'hm\\_p\\_%'"
SU -v ON_ERROR_STOP=1 -f $here/drop-stale-roles.sql >"$D/stale.list" 2>&1 || { cat "$D/stale.list"; fail "drop-stale-roles.sql without ids"; }
grep -q "$old8.*stale" "$D/stale.list" && grep -q 'nothing was dropped' "$D/stale.list" || { cat "$D/stale.list"; fail "list mode"; }
[ "$(SU -c "$stale_roles")" != 0 ] || fail "the call without ids dropped roles"
SU -v ON_ERROR_STOP=1 -q -v ids=$old8 -f $here/drop-stale-roles.sql >/dev/null 2>"$D/stale.err" || { cat "$D/stale.err"; fail "drop-stale-roles.sql ids=$old8"; }
[ "$(SU -c "$stale_roles")" = 0 ] || fail "stale roles survived"
SU -v ON_ERROR_STOP=1 -q -v ids=nothex -f $here/drop-stale-roles.sql >/dev/null 2>&1 && fail "bad ids accepted"
[ "$(SU -c "select count(*) from pg_roles where rolname in ('hatamoto_demo','hatamoto_demo_reset')")" = 2 ] || fail "drop-stale-roles.sql dropped a demo login"
"$PG_BIN/psql" -h 127.0.0.1 -p "$MPORT" -U postgres -X -q -c "select 1" >/dev/null 2>&1 || true
PGPASSWORD=pw "$PG_BIN/psql" -h 127.0.0.1 -p "$MPORT" -U postgres -X -At -f $here/drop-stale-roles.sql 2>&1 | grep -q "not the hatamoto-demo cluster\|cluster_name" || fail "drop-stale-roles.sql did not refuse the main cluster"
ok "an upgrade leaves no stale roles: drop-stale-roles.sql lists without ids, drops the named ids' role admin and plugin roles, keeps the logins, rejects bad ids and refuses another cluster"

# ---- two demos side by side (hn, hotel): one reset never touches the other ------------------------------
# Each demo: setup.sql -v demo=<name>, its own data dirs, env files, pgpass and reset config, a template migrated
# as its own role. The demo servers are not started: the systemctl stub only records, and the resets run CURL=true.
for n in hn hotel; do
  case $n in hn) AP=$((APP+10)) ;; hotel) AP=$((APP+11)) ;; esac
  "$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -q -v ON_ERROR_STOP=1 -v demo=$n -f $here/setup.sql >/dev/null 2>&1 || fail "setup.sql -v demo=$n"
  mkdir -p "$D/$n" "$R/$n/data" "$R/$n/template-data"; touch "$R/$n/data/.hatamoto-demo"
  SU -d hatamoto_demo_${n}_template -q -v app_role=hatamoto_demo_$n -f deploy/sql/role-admin-bootstrap.sql >/dev/null 2>&1 || fail "plugin role bootstrap on the $n template"
  cat > "$D/$n/demo.env" <<ENV
ENVIRONMENT=development
API_HOST=127.0.0.1
API_PORT=$AP
PUBLIC_BASE_URL=http://127.0.0.1:$AP
DATABASE_URL=postgresql://hatamoto_demo_$n:$DEMO_APP_PASSWORD@127.0.0.1:$PORT/hatamoto_demo_$n?sslmode=disable
HATAMOTO_DATA=$R/$n/data
MEDIA_UPLOAD_DIR=$R/$n/data/uploads
HATAMOTO_DEMO=1
CSP_ENFORCE=true
HATAMOTO_DEMO_LOGIN_EMAIL=demo@example.test
HATAMOTO_DEMO_LOGIN_PASSWORD=demo-password-123
HATAMOTO_REGISTRY_URL=off
WORKER_DISABLE_JOBS=agent_ranges_refresh,agent_verify,update_check,webhook_deliver,webhook_prune
HATAMOTO_AGENT_RANGES=off
ENV
  echo "127.0.0.1:$PORT:*:hatamoto_demo_${n}_reset:$DEMO_RESET_PASSWORD" > "$D/$n/pgpass"; chmod 600 "$D/$n/pgpass"
  cat > "$D/$n/reset.env" <<ENV
DEMO_APP_ENV=$D/$n/demo.env
DEMO_DB=hatamoto_demo_$n
DEMO_TEMPLATE_DB=hatamoto_demo_${n}_template
DEMO_OWNER_ROLE=hatamoto_demo_$n
DEMO_DATA_DIR=$R/$n/data
DEMO_DATA_TEMPLATE=$R/$n/template-data
DEMO_DATA_ROOT=$R
DEMO_PG_DATA=$(realpath "$PGDEMO")
DEMO_PG_PORT=$PORT
DEMO_ADMIN_URL=postgresql://hatamoto_demo_${n}_reset@127.0.0.1:$PORT/postgres?sslmode=disable
DEMO_PGPASSFILE=$D/$n/pgpass
DEMO_UNIT=hatamoto-demo@$n.service
DEMO_USER=$(id -un)
DEMO_HEALTH_URL=http://127.0.0.1:$AP/health
DEMO_BALLAST_MB=4
ENV
  # the template is migrated by the app as its own role: the seeding-time hba line for this demo, a short boot, removed again
  sed -i "1i host  hatamoto_demo_${n}_template  hatamoto_demo_$n  127.0.0.1/32  scram-sha-256" "$HBA"; "$PG_BIN/pg_ctl" -D "$PGDEMO" reload >/dev/null; sleep 1
  ( set -a; . "$D/$n/demo.env"; set +a
    export DATABASE_URL="postgresql://hatamoto_demo_$n:$DEMO_APP_PASSWORD@127.0.0.1:$PORT/hatamoto_demo_${n}_template?sslmode=disable" HATAMOTO_DATA=$R/$n/template-data MEDIA_UPLOAD_DIR=$R/$n/template-data/uploads
    "$BIN" serve >"$D/tpl-$n.log" 2>&1 & echo $! > "$D/tpl-$n.pid"
    for _ in $(seq 1 60); do curl -fs -o /dev/null "http://127.0.0.1:$AP/health" && break; sleep 1; done
    curl -fs -o /dev/null "http://127.0.0.1:$AP/health"; rc=$?
    kill "$(cat "$D/tpl-$n.pid")"; wait "$(cat "$D/tpl-$n.pid")" 2>/dev/null; exit $rc ) || fail "migrating the $n template"
  sed -i "/^host  hatamoto_demo_${n}_template  hatamoto_demo_$n  127/d" "$HBA"; "$PG_BIN/pg_ctl" -D "$PGDEMO" reload >/dev/null
done
reset2() { local n=$1; shift; DEMO_ALLOW_USER_MISMATCH=${DEMO_ALLOW_USER_MISMATCH-1} SYSTEMCTL="$D/systemctl" PSQL=$PG_BIN/psql CURL=true DEMO_LOCK="$D/lock-$n" bash $here/reset.sh --config "${CFG:-$D/$n/reset.env}" "$@"; }
attrs=$(SU -c "select rolname, rolsuper, rolcreaterole, rolcreatedb, rolreplication, rolbypassrls, rolconnlimit from pg_roles where rolname ~ '^hatamoto_demo_(hn|hotel)' order by 1")
[ "$attrs" = $'hatamoto_demo_hn|f|f|f|f|f|8\nhatamoto_demo_hn_reset|f|f|t|f|f|2\nhatamoto_demo_hotel|f|f|f|f|f|8\nhatamoto_demo_hotel_reset|f|f|t|f|f|2' ] || fail "role attributes of the further demos: $attrs"
[ "$(SU -c "select pg_has_role('hatamoto_demo_hn_reset','hatamoto_demo_hn','member'), pg_has_role('hatamoto_demo_hn_reset','hatamoto_demo_hotel','member'), pg_has_role('hatamoto_demo_hotel_reset','hatamoto_demo_hn','member')")" = "t|f|f" ] || fail "a reset role is a member of another demo's login"
# per-demo defaults: a dry run without DEMO_LOCK and DEMO_BALLAST names its own lock and ballast (and writes nothing to /run)
DEMO_ALLOW_USER_MISMATCH=1 SYSTEMCTL=$D/systemctl PSQL=$PG_BIN/psql CURL=true bash $here/reset.sh --dry-run --config "$D/hn/reset.env" >"$D/dry-hn.out" 2>&1 || { cat "$D/dry-hn.out"; fail "dry run of hn"; }
grep -q "lock /run/hatamoto-demo-reset-hn.lock, ballast $R/.ballast-hn" "$D/dry-hn.out" || { cat "$D/dry-hn.out"; fail "per-demo lock and ballast defaults"; }
reset2 hn >"$D/run-hn.out" 2>&1 && reset2 hotel >"$D/run-hotel.out" 2>&1 || { cat "$D/run-hn.out" "$D/run-hotel.out"; fail "the first resets of hn and hotel"; }
ok "two demos: setup.sql -v demo, templates migrated, per-demo role attributes and defaults, both first resets"
SU -c "create role nopriv nologin" >/dev/null
for db in hatamoto_demo_hn hatamoto_demo_hn_template; do [ "$(can_connect nopriv $db)" = f ] || fail "PUBLIC can connect to $db"; done
SU -c "drop role nopriv" >/dev/null
ok "hn's database and template do not grant CONNECT to PUBLIC"

# the user/unit cross-check on hn: another demo's user or unit, the override outside test mode or from the config
hn_oid=$(SU -c "select oid from pg_database where datname='hatamoto_demo_hn'")
hn_refused() { # hn_refused LABEL MESSAGE-OR-EMPTY CONFIGLINE [ENV...]
  local label=$1 msg=$2 line=$3; shift 3
  cp "$D/hn/reset.env" "$D/hn/bad.env"; echo "$line" >> "$D/hn/bad.env"
  CFG=$D/hn/bad.env env "$@" bash -c 'reset2 hn --dry-run' >"$D/hn-refuse.out" 2>&1 && { cat "$D/hn-refuse.out"; fail "hn $label was not refused"; }
  grep -q "REFUSED" "$D/hn-refuse.out" || { cat "$D/hn-refuse.out"; fail "hn $label: no REFUSED line"; }
  [ -z "$msg" ] || grep -qF "$msg" "$D/hn-refuse.out" || { cat "$D/hn-refuse.out"; fail "hn $label: message"; }
  [ "$(SU -c "select oid from pg_database where datname='hatamoto_demo_hn'")" = "$hn_oid" ] || fail "hn $label changed the database"
  ok "refused (hn): $label"
}
export -f reset2; export D PG_BIN here
hn_refused "DEMO_USER of another demo" "DEMO_USER hatamoto-demo-hotel is not this demo's user (hatamoto-demo-hn)" DEMO_USER=hatamoto-demo-hotel DEMO_ALLOW_USER_MISMATCH=
hn_refused "DEMO_UNIT of another demo" "is not this demo's unit" DEMO_UNIT=hatamoto-demo@hotel.service
hn_refused "DEMO_OWNER_ROLE of another demo" "DEMO_OWNER_ROLE hatamoto_demo_hotel is not this demo's login" DEMO_OWNER_ROLE=hatamoto_demo_hotel
hn_refused "DEMO_TEMPLATE_DB of another demo" "is not this demo's template" DEMO_TEMPLATE_DB=hatamoto_demo_hotel_template
hn_refused "DEMO_DATA_TEMPLATE of another demo" "is not this demo's template data dir" DEMO_DATA_TEMPLATE=$R/hotel/template-data
hn_refused "DEMO_APP_ENV of another demo" "is not in this demo's directory" DEMO_APP_ENV=$D/hotel/demo.env
cp "$D/hn/reset.env" "$D/hn/bad.env"
env -u SYSTEMCTL DEMO_ALLOW_USER_MISMATCH=1 PSQL=$PG_BIN/psql CURL=true bash $here/reset.sh --dry-run --config "$D/hn/reset.env" >"$D/hn-refuse.out" 2>&1 && fail "the user override without test mode was accepted"
grep -q "REFUSED: DEMO_USER" "$D/hn-refuse.out" || { cat "$D/hn-refuse.out"; fail "override without SYSTEMCTL: message"; }
ok "refused (hn): the override without SYSTEMCTL"
hn_refused "the override written into the config" "is not this demo's user" DEMO_ALLOW_USER_MISMATCH=1 DEMO_ALLOW_USER_MISMATCH=
cp "$D/hn/reset.env" "$D/hn/bad.env"; echo DEMO_USER=hatamoto-demo-hn >> "$D/hn/bad.env"
CFG=$D/hn/bad.env DEMO_ALLOW_USER_MISMATCH= reset2 hn --dry-run >"$D/hn-ok.out" 2>&1 && grep -q "checks passed" "$D/hn-ok.out" || { cat "$D/hn-ok.out"; fail "hn with its own user was refused"; }
ok "hn with its own DEMO_USER passes the dry run without the override"
cp "$D/hn/reset.env" "$D/hn/slash.env"; echo "DEMO_DATA_TEMPLATE=$R/hn/template-data//" >> "$D/hn/slash.env"
CFG=$D/hn/slash.env DEMO_ALLOW_USER_MISMATCH=1 reset2 hn --dry-run >"$D/hn-slash.out" 2>&1 && grep -q "copy $R/hn/template-data into" "$D/hn-slash.out" || { cat "$D/hn-slash.out"; fail "a trailing slash on DEMO_DATA_TEMPLATE was not normalised"; }
ok "hn: trailing slashes on DEMO_DATA_TEMPLATE are stripped"

# sentinels in hotel: a row, a data-dir file, its ballast (another size than a reset makes), a plugin role of its own
hotel8=$(SU -d hatamoto_demo_hotel -c "select left(id,8) from hatamoto_instance"); hn8=$(SU -d hatamoto_demo_hn -c "select left(id,8) from hatamoto_instance")
[[ $hotel8 =~ ^[0-9a-f]{8}$ && $hn8 =~ ^[0-9a-f]{8}$ && $hotel8 != "$hn8" ]] || fail "the demos' instance ids: $hn8 $hotel8"
SU -c "create role vtmp login password 'x'" >/dev/null; verifier=$(SU -c "select rolpassword from pg_authid where rolname='vtmp'"); SU -c "drop role vtmp" >/dev/null
for n in hn hotel; do
  id8=$hn8; p=orphan; [ $n = hotel ] && { id8=$hotel8; p=keep; }
  AS hatamoto_demo_$n "$DEMO_APP_PASSWORD" hatamoto_demo_$n -v ON_ERROR_STOP=1 -c "select hatamoto_admin.provision_plugin_role('$p', '$verifier')" \
    -c "grant connect on database hatamoto_demo_$n to hm_p_${id8}_$p" >/dev/null 2>"$D/prov.err" || { cat "$D/prov.err"; fail "plugin role of $n"; }
done
AS hatamoto_demo_hotel "$DEMO_APP_PASSWORD" hatamoto_demo_hotel -c "create table sentinel(x int); insert into sentinel values (7)" >/dev/null || fail "hotel sentinel row"
echo sentinel > "$R/hotel/data/sentinel"; fallocate -l 5M "$R/.ballast-hotel"
hotel_oid=$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel'")
[ -f "$R/.ballast-hn" ] && [ "$(stat -c %s "$R/.ballast-hn")" = 4194304 ] || fail "hn ballast not at its own default path"
# a template made before setup.sql revoked PUBLIC's CONNECT: the next reset takes it away again
SU -c "grant connect on database hatamoto_demo_hn_template to public" >/dev/null; SU -c "create role nopriv3 nologin" >/dev/null
[ "$(can_connect nopriv3 hatamoto_demo_hn_template)" = t ] || fail "the test could not give PUBLIC CONNECT on the hn template"
: > "$D/systemctl.log"
reset2 hn >"$D/run-hn2.out" 2>&1 || { cat "$D/run-hn2.out"; fail "second reset of hn"; }
[ "$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel'")" = "$hotel_oid" ] \
  && [ "$(AS hatamoto_demo_hotel "$DEMO_APP_PASSWORD" hatamoto_demo_hotel -c "select x from sentinel")" = 7 ] || fail "the reset of hn touched hotel's database"
[ "$(cat "$R/hotel/data/sentinel")" = sentinel ] && [ "$(stat -c %s "$R/.ballast-hotel")" = 5242880 ] || fail "the reset of hn touched hotel's data dir or ballast"
[ "$(SU -c "select count(*) from pg_roles where rolname='hm_p_${hotel8}_keep'")" = 1 ] || fail "the reset of hn dropped hotel's plugin role"
[ "$(SU -c "select count(*) from pg_roles where rolname='hm_p_${hn8}_orphan'")" = 0 ] || fail "the reset of hn kept its orphaned plugin role"
[ "$(stat -c %s "$R/.ballast-hn")" = 4194304 ] || fail "hn ballast not recreated"
[ -s "$D/systemctl.log" ] && ! grep -qv '^systemctl \(stop\|start\) hatamoto-demo@hn.service$' "$D/systemctl.log" || { cat "$D/systemctl.log"; fail "the reset of hn called systemctl for something else than hatamoto-demo@hn.service"; }
[ "$(can_connect nopriv3 hatamoto_demo_hn_template)" = f ] && [ "$(can_connect hatamoto_demo_hn_reset hatamoto_demo_hn_template)" = t ] || fail "the reset did not revoke PUBLIC's CONNECT on the template (or took it from the reset role)"; SU -c "drop role nopriv3" >/dev/null
ok "a reset of hn leaves hotel's database (same oid, sentinel row), data dir, ballast and plugin role alone; systemctl saw only hatamoto-demo@hn.service"

# one demo's running reset does not block another demo's
flock "$D/lock-hotel" sleep 20 & holder=$!
for _ in $(seq 1 20); do flock -n "$D/lock-hotel" true 2>/dev/null || break; sleep 0.2; done
reset2 hotel >"$D/locked.out" 2>&1 && { kill "$holder" 2>/dev/null; fail "a second reset of hotel ran under its lock"; }
grep -q "another reset is running" "$D/locked.out" || { kill "$holder" 2>/dev/null; cat "$D/locked.out"; fail "no lock refusal"; }
reset2 hn >"$D/run-hn3.out" 2>&1 || { kill "$holder" 2>/dev/null; cat "$D/run-hn3.out"; fail "hn reset while hotel's lock is held"; }
kill "$holder" 2>/dev/null; wait "$holder" 2>/dev/null || true
ok "locks are per demo: hotel's held lock refuses a second hotel reset and does not stop hn's"

# the roles of one demo reach nothing of another
for r in hatamoto_demo_hn hatamoto_demo_hn_reset; do
  for db in hatamoto_demo_hotel hatamoto_demo_hotel_template; do
    AS $r "$DEMO_APP_PASSWORD" $db -c "select 1" >/dev/null 2>&1 && fail "$r connects to $db"
    AS $r "$DEMO_RESET_PASSWORD" $db -c "select 1" >/dev/null 2>&1 && fail "$r connects to $db"
  done
done
AS hatamoto_demo_hn_reset "$DEMO_RESET_PASSWORD" hatamoto_demo_hn -c "select 1" >/dev/null || fail "the hn reset role cannot read the hn database"
AS hatamoto_demo_hn "$DEMO_APP_PASSWORD" hatamoto_demo_hn -c "select 1" >/dev/null || fail "the hn login cannot use the hn database"
AS hatamoto_demo_hn "$DEMO_APP_PASSWORD" hatamoto_demo_hn_template -c "select 1" >/dev/null 2>&1 && fail "the hn login reaches the hn template"
# a plugin role passes pg_hba's per-name pattern of another demo, but CONNECT keeps it in its own database
AS hm_p_${hotel8}_keep x hatamoto_demo_hn -c "select 1" >/dev/null 2>&1 && fail "a hotel plugin role connects to hn's database"
AS hm_p_${hotel8}_keep x hatamoto_demo_hotel -c "select 1" >/dev/null || fail "hotel's plugin role cannot reach hotel"
AS hm_p_${hotel8}_keep x hatamoto_demo_hn -c "select count(*) from hatamoto_instance" >/dev/null 2>&1 && fail "a hotel plugin role reads hn's data"
AS hm_p_${hotel8}_keep x hatamoto_demo_hn_template -c "select 1" >/dev/null 2>&1 && fail "a hotel plugin role reaches the hn template"
ok "per-demo roles: each login and reset role reaches its own databases only"

# setup.sql refuses names it must not take, and creates nothing
objs() { SU -c "select (select string_agg(rolname, ',' order by 1) from pg_roles), (select string_agg(datname, ',' order by 1) from pg_database)"; }
before=$(objs)
for bad in reset template pg data Bad hn_x 12345678901234567; do
  "$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -q -v ON_ERROR_STOP=1 -v demo=$bad -f $here/setup.sql >/dev/null 2>&1 && fail "setup.sql accepted demo=$bad"
done
[ "$(objs)" = "$before" ] || fail "a refused setup.sql changed roles or databases"
ok "setup.sql -v demo=reset|template|pg|data|Bad|hn_x|too long: refused, nothing created"

# upgrade of one demo: its ids are dropped, the other demo's roles stay; a live id is refused
live_roles="select count(*) from pg_roles where rolname like 'hatamoto\\_role\\_admin\\_$hotel8' or rolname like 'hm\\_p\\_${hotel8}\\_%'"
SU -v ON_ERROR_STOP=1 -q -v ids=$hotel8 -f $here/drop-stale-roles.sql >/dev/null 2>&1 && fail "drop-stale-roles.sql dropped a live id"
[ "$(SU -c "$live_roles")" = 2 ] || fail "a refused drop-stale-roles.sql changed hotel's roles"
SU -v ON_ERROR_STOP=1 -f $here/drop-stale-roles.sql 2>&1 | grep -q "$hotel8.*live" || fail "list mode does not show hotel's id as live"
"$PG_BIN/psql" -h "$SOCK" -p "$PORT" -U postgres -X -q -v ON_ERROR_STOP=1 -c "drop database hatamoto_demo_hn with (force)" -c "drop database hatamoto_demo_hn_template with (force)" >/dev/null
SU -v ON_ERROR_STOP=1 -q -v ids=$hn8 -f $here/drop-stale-roles.sql >/dev/null 2>"$D/stale.err" || { cat "$D/stale.err"; fail "drop-stale-roles.sql ids=$hn8"; }
[ "$(SU -c "select count(*) from pg_roles where rolname like 'hatamoto\\_role\\_admin\\_$hn8' or rolname like 'hm\\_p\\_${hn8}\\_%'")" = 0 ] || fail "hn's stale roles survived"
[ "$(SU -c "$live_roles")" = 2 ] || fail "dropping hn's ids touched hotel's roles"
[ "$(SU -c "select count(*) from pg_roles where rolname in ('hatamoto_demo_hn','hatamoto_demo_hn_reset','hatamoto_demo_hotel','hatamoto_demo_hotel_reset')")" = 4 ] || fail "drop-stale-roles.sql dropped a demo login"
ok "drop-stale-roles.sql: a live id is refused, hn's ids are dropped, hotel's roles and the logins stay"

# ---- weekly rebuild of hotel's template: a failed seed changes nothing; a good one swaps, resets, drops the old roles ----
# (hn's databases are gone here; hotel's live database, template, $hotel8 and its hand-made plugin role are intact.)
SEEDP=$((APP+21))
printf 'DEMO_SEED_PORT=%s\nDEMO_PG_SOCKET=%s\n' "$SEEDP" "$SOCK" >> "$D/hotel/reset.env"
rebuild() { DEMO_ALLOW_USER_MISMATCH=${DEMO_ALLOW_USER_MISMATCH-1} SYSTEMCTL="$D/systemctl" PSQL=$PG_BIN/psql CURL=${RB_CURL:-true} DEMO_LOCK="$D/lock-hotel" DEMO_REBUILD_LOCK="$D/rlock-hotel" \
  DEMO_REBUILD_RETRY_SLEEP=1 SU_PSQL="$PG_BIN/psql" HATAMOTO_BIN="${RB_BIN:-$BIN}" bash $here/rebuild.sh --config "${CFG:-$D/hotel/reset.env}" ${KITARGS---kit hotel} "$@"; }
# the stand-ins use what rebuild.sh gives the seed (BASE, HATAMOTO_DATA); CURL=true skips rebuild.sh's own wait, so they wait themselves
cat > "$D/seed-fail" <<'S'
#!/usr/bin/env bash
curl -fs -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused --retry-all-errors "$BASE/health" || exit 3
echo "seed stand-in: failing on purpose"; exit 1
S
cat > "$D/seed-ok" <<'S'
#!/usr/bin/env bash
curl -fs -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused --retry-all-errors "$BASE/health" || exit 3
# a plugin of the kit: the app makes its role and grants it CONNECT at install; its pool then logs in over TCP as that
# role to the database being seeded (DATABASE_URL), which only the rebuild's temporary pg_hba line admits
dbn=${DATABASE_URL##*/}; dbn=${dbn%%\?*}
id8=$("$PG_BIN/psql" "$DATABASE_URL" -XAt -c "select left(id,8) from hatamoto_instance") || exit 4
"$PG_BIN/psql" "$DATABASE_URL" -XAt -v ON_ERROR_STOP=1 -c "select hatamoto_admin.provision_plugin_role('seedplug', '$PLUG_VERIFIER')" \
  -c "grant connect on database $dbn to hm_p_${id8}_seedplug" >/dev/null || exit 4
[ "$(PGPASSWORD=x "$PG_BIN/psql" -h 127.0.0.1 -p "$PORT" -U "hm_p_${id8}_seedplug" -d "$dbn" -XAt -c "select 1")" = 1 ] \
  || { echo "seed stand-in: the plugin role cannot connect to $dbn"; exit 5; }
touch "$HATAMOTO_DATA/rebuilt"; echo "seed stand-in: ok"
S
chmod +x "$D/seed-fail" "$D/seed-ok"
SU -c "create role vtmp2 login password 'x'" >/dev/null; export PLUG_VERIFIER=$(SU -c "select rolpassword from pg_authid where rolname='vtmp2'") PG_BIN PORT; SU -c "drop role vtmp2" >/dev/null
tpl_oid=$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel_template'"); live_oid=$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel'")
tpl_names="select count(*) from pg_database where datname in ('hatamoto_demo_hotel_template_new','hatamoto_demo_hotel_template_prev')"
nothing_left() { ! curl -fs -o /dev/null --max-time 2 "http://127.0.0.1:$SEEDP/health" && ! grep -q 'hatamoto_demo_hotel_template_new' "$HBA" && [ ! -e "$R/hotel/template-data.new" ] && [ "$(SU -c "$tpl_names")" = 0 ]; }

# a failed seed
DEMO_SEED_CMD="$D/seed-fail" rebuild >"$D/rb-fail.out" 2>&1 && { cat "$D/rb-fail.out"; fail "a failed seed did not fail the rebuild"; }
grep -q "seed stand-in: failing on purpose" "$D/rb-fail.out" || { cat "$D/rb-fail.out"; fail "the failing seed stand-in did not run"; }
[ "$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel_template'")" = "$tpl_oid" ] \
  && [ "$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel'")" = "$live_oid" ] \
  && [ "$(SU -d hatamoto_demo_hotel_template -c "select left(id,8) from hatamoto_instance")" != "" ] \
  && [ ! -e "$R/hotel/template-data/rebuilt" ] && nothing_left || { cat "$D/rb-fail.out"; fail "a failed rebuild left changes"; }
ok "rebuild: a failed seed fails the run and keeps the old template and live database; no _new database, hba line, data dir or seed server is left"

# the seed server and the seed run as DEMO_USER, not as root: a stand-in setpriv records how it is called (REBUILD_EUID=0
# makes rebuild.sh act as root; the stand-in drops nothing)
cat > "$D/setpriv-stub" <<S
#!/usr/bin/env bash
echo "\$*" >> "$D/setpriv.log"; while [ "\$1" != -- ]; do shift; done; shift; exec "\$@"
S
chmod +x "$D/setpriv-stub"; : > "$D/setpriv.log"; me=$(id -un)
REBUILD_EUID=0 SETPRIV="$D/setpriv-stub" DEMO_SEED_CMD="$D/seed-fail" rebuild >"$D/rb-priv.out" 2>&1 && fail "a failed seed did not fail the rebuild (setpriv run)"
grep -q "seed stand-in: failing on purpose" "$D/rb-priv.out" || { cat "$D/rb-priv.out"; fail "the seed did not run through setpriv"; }
want="--reuid=$me --regid=$(id -g) --init-groups --no-new-privs -- "
[ "$(grep -c -- "^$want" "$D/setpriv.log")" = 2 ] && grep -q -- "^${want}$BIN serve\$" "$D/setpriv.log" && grep -q -- "^${want}bash -c $D/seed-fail\$" "$D/setpriv.log" || { cat "$D/setpriv.log"; fail "the seed server and the seed are not both started as DEMO_USER"; }
nothing_left || fail "the setpriv run left something behind"
# REBUILD_EUID alone (no SETPRIV in the environment) is ignored: nothing is dropped and no setpriv is called
: > "$D/setpriv.log"
REBUILD_EUID=0 DEMO_SEED_CMD="$D/seed-fail" rebuild >"$D/rb-euid.out" 2>&1 && fail "a failed seed did not fail the rebuild (REBUILD_EUID alone)"
grep -q "seed stand-in: failing on purpose" "$D/rb-euid.out" && [ ! -s "$D/setpriv.log" ] || { cat "$D/rb-euid.out"; fail "REBUILD_EUID without SETPRIV changed how the seed is started"; }
nothing_left || fail "the REBUILD_EUID run left something behind"
# a trailing slash on DEMO_DATA_TEMPLATE: the new data dir is template-data.new, not template-data/.new
cp "$D/hotel/reset.env" "$D/hotel/slash.env"; echo "DEMO_DATA_TEMPLATE=$R/hotel/template-data/" >> "$D/hotel/slash.env"
cat > "$D/seed-where" <<S
#!/usr/bin/env bash
echo "seed data: \$HATAMOTO_DATA"; exit 1
S
chmod +x "$D/seed-where"
CFG=$D/hotel/slash.env DEMO_SEED_CMD="$D/seed-where" rebuild >"$D/rb-slash.out" 2>&1 && fail "the slash run did not fail"
grep -q "seed data: $R/hotel/template-data.new\$" "$D/rb-slash.out" || { cat "$D/rb-slash.out"; fail "a trailing slash on DEMO_DATA_TEMPLATE changed the new data dir"; }
nothing_left || fail "the slash run left something behind"
ok "rebuild (as root): the seed server and the seed are both started through setpriv as DEMO_USER, with no new privileges"

# a seed server that dies at start: its log tail reaches the journal without the connection string's password or a secret
# (the fake secrets are made up here, so no literal in this file looks like one)
sec1=$(head -c 9 /dev/urandom | od -An -tx1 | tr -d ' \n'); sec2=$(head -c 9 /dev/urandom | od -An -tx1 | tr -d ' \n'); sec3=$(head -c 9 /dev/urandom | od -An -tx1 | tr -d ' \n')
cat > "$D/serve-dies" <<S
#!/usr/bin/env bash
echo "level=ERROR msg=\\"cannot connect\\" dsn=postgresql://hatamoto_demo_hotel:$sec1@127.0.0.1:5442/x?sslmode=disable"
echo "SESSION_SECRET=$sec2 api_key: $sec3"
exit 1
S
chmod +x "$D/serve-dies"
RB_CURL=false RB_BIN="$D/serve-dies" DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-dies.out" 2>&1 && fail "a seed server that died did not fail the rebuild"
grep -q "did not come up" "$D/rb-dies.out" && grep -q "cannot connect" "$D/rb-dies.out" && ! grep -q "$sec1\\|$sec2\\|$sec3" "$D/rb-dies.out" || { cat "$D/rb-dies.out"; fail "the seed server's log tail is missing or shows a secret"; }
nothing_left || fail "a dead seed server left something behind"
ok "rebuild: a seed server that dies at start fails the run; the log tail shows no password or secret"

# a config reset.sh refuses is refused by rebuild.sh too, and nothing is created
cp "$D/hotel/reset.env" "$D/hotel/bad.env"; echo "DEMO_UNIT=hatamoto-demo@hn.service" >> "$D/hotel/bad.env"
rc=0; CFG=$D/hotel/bad.env DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-bad.out" 2>&1 || rc=$?
{ [ "$rc" = 2 ] && grep -q REFUSED "$D/rb-bad.out" && [ "$(SU -c "select oid from pg_database where datname='hatamoto_demo_hotel_template'")" = "$tpl_oid" ] && nothing_left; } || { cat "$D/rb-bad.out"; fail "rebuild did not refuse a wrong DEMO_UNIT (exit $rc)"; }
rc=0; DEMO_ALLOW_USER_MISMATCH= DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-user.out" 2>&1 || rc=$?
{ [ "$rc" = 2 ] && grep -q "REFUSED" "$D/rb-user.out" && nothing_left; } || { cat "$D/rb-user.out"; fail "rebuild did not refuse the user mismatch that reset.sh refuses (exit $rc)"; }
rc=0; DEMO_SEED_CMD="$D/seed-ok" rebuild --blog >"$D/rb-args.out" 2>&1 || rc=$?
[ "$rc" = 64 ] || { cat "$D/rb-args.out"; fail "--kit with --blog was not a usage error (exit $rc)"; }
rc=0; KITARGS="--kit hn" DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-kit.out" 2>&1 || rc=$?
{ [ "$rc" = 2 ] && grep -q "REFUSED: --kit hn does not match" "$D/rb-kit.out" && nothing_left; } || { cat "$D/rb-kit.out"; fail "rebuild --kit hn on hotel's config was not refused (exit $rc)"; }
rc=0; KITARGS="--blog" DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-blog.out" 2>&1 || rc=$?
{ [ "$rc" = 2 ] && grep -q "REFUSED: --blog is for the blog demo" "$D/rb-blog.out" && nothing_left; } || { cat "$D/rb-blog.out"; fail "rebuild --blog on hotel's config was not refused (exit $rc)"; }
ok "rebuild: refuses what reset.sh refuses (wrong unit, wrong user), a kit that is not the config's demo, --blog on a kit demo, and bad arguments; nothing was created"

# a good seed: swapped, one reset, the old instance's roles dropped
# (a killed run left a temporary hba line, of another login than rebuild.sh writes: only its marker identifies it)
sed -i "1i host  hatamoto_demo_hotel_template_new  gone_role  127.0.0.1/32  scram-sha-256  # demo-rebuild:hatamoto_demo_hotel_template_new" "$HBA"
echo old > "$R/hotel/template-data/old-marker"; : > "$D/systemctl.log"
# (cwd is /, as under the rebuild unit: the seed server's secret must not be written relative to it)
rootsrc=$(cd "$here" && pwd)
(cd / && here=$rootsrc DEMO_SEED_CMD="$D/seed-ok" rebuild) >"$D/rb-ok.out" 2>&1 || { cat "$D/rb-ok.out"; fail "rebuild from a non-writable cwd"; }
[ -n "$(ls -A "$R/hotel/template-data/secrets" 2>/dev/null)" ] || fail "the seed server's secret is not in the template data dir"
new8=$(SU -d hatamoto_demo_hotel_template -c "select left(id,8) from hatamoto_instance")
[[ $new8 =~ ^[0-9a-f]{8}$ && $new8 != "$hotel8" ]] || fail "the rebuilt template has no new instance id"
[ "$(SU -c "select shobj_description(oid,'pg_database') from pg_database where datname='hatamoto_demo_hotel_template'")" = hatamoto-demo-template ] || fail "rebuilt template comment"
[ "$(SU -d hatamoto_demo_hotel -c "select left(id,8) from hatamoto_instance")" = "$new8" ] || fail "the live hotel database was not reset from the new template"
[ "$(SU -c "$tpl_names")" = 0 ] || fail "temporary databases left"
[ -f "$R/hotel/template-data/rebuilt" ] && [ ! -e "$R/hotel/template-data/old-marker" ] && [ -f "$R/hotel/data/rebuilt" ] && [ ! -e "$R/hotel/template-data.prev" ] || fail "data dirs not swapped/reset"
[ "$(SU -c "select count(*) from pg_roles where rolname like 'hm\\_p\\_${hotel8}\\_%' or rolname = 'hatamoto_role_admin_$hotel8'")" = 0 ] || fail "the old instance's roles survived the rebuild"
grep -q 'systemctl stop hatamoto-demo@hotel.service' "$D/systemctl.log" && grep -q 'systemctl start hatamoto-demo@hotel.service' "$D/systemctl.log" || fail "the rebuild did not run one reset"
nothing_left || fail "something temporary is left after the rebuild"
SU -c "create role nopriv2 nologin" >/dev/null; [ "$(can_connect nopriv2 hatamoto_demo_hotel_template)" = f ] && [ "$(can_connect nopriv2 hatamoto_demo_hotel)" = f ] || fail "PUBLIC CONNECT on the rebuilt template or the live database"; SU -c "drop role nopriv2" >/dev/null
ok "rebuild: the seeded template is swapped in (new instance $new8), the demo reset from it, the old instance's roles dropped, nothing temporary left (a leftover hba line of a killed run is removed at the start)"

# a leftover _prev is refused, and so is a leftover .prev dir; nothing is changed
SU -c "create database hatamoto_demo_hotel_template_prev" >/dev/null
rc=0; DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-prev.out" 2>&1 || rc=$?
{ [ "$rc" = 2 ] && grep -q "_prev exists" "$D/rb-prev.out"; } || { cat "$D/rb-prev.out"; fail "a leftover _prev database was not refused (exit $rc)"; }
SU -c "drop database hatamoto_demo_hotel_template_prev" >/dev/null
mkdir "$R/hotel/template-data.prev"
rc=0; DEMO_SEED_CMD="$D/seed-ok" rebuild >"$D/rb-prev2.out" 2>&1 || rc=$?
{ [ "$rc" = 2 ] && grep -q "template-data.prev exists" "$D/rb-prev2.out"; } || { cat "$D/rb-prev2.out"; fail "a leftover .prev dir was not refused (exit $rc)"; }
rmdir "$R/hotel/template-data.prev"; nothing_left || fail "a refused rebuild created something"
ok "rebuild: a leftover _prev database or .prev data dir is refused (exit 2) and nothing is created"

# ---- a mistyped HATAMOTO_DEMO must stop the server, not start a normal instance ----------------------
for v in enabled 2 tru; do
  HATAMOTO_DEMO=$v timeout 20 "$BIN" serve >"$D/badflag.out" 2>&1 && fail "HATAMOTO_DEMO=$v started the server"
  grep -q "invalid HATAMOTO_DEMO" "$D/badflag.out" || { cat "$D/badflag.out"; fail "HATAMOTO_DEMO=$v: no clear error"; }
done
ok "HATAMOTO_DEMO=enabled/2/tru stops the server with an error"

# ---- unit files ------------------------------------------------------------------------------------
u=$here/hatamoto-demo.service
for want in User=hatamoto-demo ProtectSystem=strict ProtectHome=true NoNewPrivileges=true ReadWritePaths=/var/lib/hatamoto-demo/data ReadOnlyPaths=/var/lib/hatamoto-demo/template-data InaccessiblePaths="-/opt/hatamoto -/etc/hatamoto -/var/lib/hatamoto-demo/pg" ExecStart="/opt/hatamoto-demo/bin/hatamoto serve" MemoryMax=; do
  grep -q -- "^$want" $u || fail "$u lacks $want"
done
grep -q '^ReadWritePaths=/var/lib/hatamoto-demo/data$' $u && ! grep -q '^ReadWritePaths=.*template-data' $u || fail "$u lets the demo write the template data dir"
for want in CSP_ENFORCE=true HATAMOTO_DEMO=1 HATAMOTO_DEMO_MEDIA_QUOTA_MB= HATAMOTO_DEMO_WRITE_BUDGET_MB=; do
  grep -q "^$want" $here/demo.env.example || fail "demo.env.example lacks $want"
done
p=$here/hatamoto-demo-pg.service
for want in User=hatamoto-demo-pg ProtectSystem=strict ReadWritePaths=/var/lib/hatamoto-demo/pg RequiresMountsFor=/var/lib/hatamoto-demo MemoryMax= "ExecStart=/usr/lib/postgresql/16/bin/postgres -D /var/lib/hatamoto-demo/pg -p 5442"; do
  grep -q -- "^$want" $p || fail "$p lacks $want"
done
grep -q 'hatamoto-demo-pg.service' $u && grep -q 'hatamoto-demo-pg.service' $here/hatamoto-demo-reset.service || fail "the demo and reset units do not wait for the demo cluster"
for f in demo.env.example reset.env.example; do
  grep -q '5442' $here/$f && ! grep -q '5432' $here/$f || fail "$f is not on the demo cluster's port"
done
grep -q '^DEMO_PG_DATA=/var/lib/hatamoto-demo/pg' $here/reset.env.example || fail "reset.env.example has no DEMO_PG_DATA"
grep -q '^OnCalendar=hourly' $here/hatamoto-demo-reset.timer || fail "timer is not hourly"
grep -q 'hatamoto-demo-reset.service' $here/hatamoto-demo-reset.timer || fail "timer does not run the reset"
if command -v systemd-analyze >/dev/null; then
  out=$(systemd-analyze verify $here/hatamoto-demo.service $here/hatamoto-demo-pg.service $here/hatamoto-demo-reset.service $here/hatamoto-demo-reset.timer 2>&1 | grep -v "is not executable: No such file" || true)
  [ -z "$out" ] || fail "systemd-analyze verify: $out"
fi
ok "unit files: own user, ProtectSystem, no /opt/hatamoto, hourly timer; systemd-analyze verify clean"

# the template units, the timer drop-ins, the per-demo examples and pitch files
t=$here/hatamoto-demo@.service
for want in User=hatamoto-demo-%i Group=hatamoto-demo-%i ProtectSystem=strict ProtectHome=true NoNewPrivileges=true EnvironmentFile=/etc/hatamoto-demo/%i/demo.env ReadWritePaths=/var/lib/hatamoto-demo/%i/data ReadOnlyPaths=/var/lib/hatamoto-demo/%i/template-data ExecStart="/opt/hatamoto-demo/bin/hatamoto serve" MemoryMax=384M; do
  grep -q -- "^$want" $t || fail "$t lacks $want"
done
grep -q '^ReadWritePaths=/var/lib/hatamoto-demo/%i/data$' $t && ! grep -q '^ReadWritePaths=.*template-data' $t || fail "$t lets a demo write its template data dir"
# /etc/hatamoto-demo stays readable (the pitch file); the main site's and the cluster's paths do not
grep -q '^InaccessiblePaths=.*-/opt/hatamoto ' $t && grep -q '^InaccessiblePaths=.*-/etc/hatamoto ' $t && grep -q '^InaccessiblePaths=.*-/var/lib/hatamoto-demo/pg' $t \
  && ! grep -q '^InaccessiblePaths=.*/etc/hatamoto-demo' $t || fail "$t InaccessiblePaths"
grep -q 'hatamoto-demo-pg.service' $t && grep -q 'hatamoto-demo-pg.service' $here/hatamoto-demo-reset@.service || fail "the template units do not wait for the demo cluster"
grep -q '^ExecStart=/opt/hatamoto-demo/reset.sh --config /etc/hatamoto-demo/%i/reset.env$' $here/hatamoto-demo-reset@.service || fail "reset@ ExecStart"
grep -q '^OnCalendar=hourly' $here/hatamoto-demo-reset@.timer && grep -q '^Unit=hatamoto-demo-reset@%i.service' $here/hatamoto-demo-reset@.timer || fail "reset@ timer"
[ "$(grep -c '^OnCalendar=' $here/hn/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/hn/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:20:00$' $here/hn/reset-timer.conf || fail "hn timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/hotel/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/hotel/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:40:00$' $here/hotel/reset-timer.conf || fail "hotel timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/publisher/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/publisher/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:10:00$' $here/publisher/reset-timer.conf || fail "publisher timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/retail/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/retail/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:30:00$' $here/retail/reset-timer.conf || fail "retail timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/restaurant/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/restaurant/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:05:00$' $here/restaurant/reset-timer.conf || fail "restaurant timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/realty/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/realty/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:15:00$' $here/realty/reset-timer.conf || fail "realty timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/charity/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/charity/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:25:00$' $here/charity/reset-timer.conf || fail "charity timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/directory/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/directory/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:35:00$' $here/directory/reset-timer.conf || fail "directory timer drop-in"
[ "$(grep -c '^OnCalendar=' $here/studio/reset-timer.conf)" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' $here/studio/reset-timer.conf | head -1)" = "" ] && grep -q '^OnCalendar=\*-\*-\* \*:50:00$' $here/studio/reset-timer.conf || fail "studio timer drop-in"
# the weekly rebuild units and drop-ins
rs=$here/hatamoto-demo-rebuild@.service; rt=$here/hatamoto-demo-rebuild@.timer
grep -q '^ExecStart=/opt/hatamoto-demo/src/deploy/demo/rebuild.sh --config /etc/hatamoto-demo/%i/reset.env --kit %i$' $rs || fail "rebuild@ ExecStart"
for want in NoNewPrivileges=true ProtectSystem=strict "ReadWritePaths=/var/lib/hatamoto-demo /run" TimeoutStartSec= Type=oneshot PrivateDevices=true \
  ProtectKernelTunables=true ProtectControlGroups=true RestrictNamespaces=true RestrictSUIDSGID=true "RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX" SystemCallFilter=@system-service; do
  grep -q -- "^$want" $rs || fail "$rs lacks $want"
done
grep -q '^OnCalendar=Sun \*-\*-\* 04:00:00 UTC$' $rt && grep -q '^Unit=hatamoto-demo-rebuild@%i.service$' $rt && grep -q '^Persistent=false$' $rt || fail "rebuild@ timer"
dropin() { # dropin FILE TIME: two OnCalendar lines, the first empty, then the Sunday slot
  [ "$(grep -c '^OnCalendar=' "$1")" = 2 ] && [ "$(sed -n 's/^OnCalendar=//p' "$1" | head -1)" = "" ] && grep -q "^OnCalendar=Sun \*-\*-\* $2 UTC\$" "$1"; }
dropin $here/hotel/rebuild-timer.conf 04:30:00 || fail "hotel rebuild timer drop-in"
dropin $here/publisher/rebuild-timer.conf 05:30:00 || fail "publisher rebuild timer drop-in"
dropin $here/retail/rebuild-timer.conf 06:00:00 || fail "retail rebuild timer drop-in"
dropin $here/studio/rebuild-timer.conf 06:30:00 || fail "studio rebuild timer drop-in"
dropin $here/restaurant/rebuild-timer.conf 07:00:00 || fail "restaurant rebuild timer drop-in"
dropin $here/realty/rebuild-timer.conf 07:30:00 || fail "realty rebuild timer drop-in"
dropin $here/charity/rebuild-timer.conf 08:00:00 || fail "charity rebuild timer drop-in"
dropin $here/directory/rebuild-timer.conf 08:30:00 || fail "directory rebuild timer drop-in"
dropin $here/rebuild-timer-blog.conf 05:00:00 || fail "blog rebuild timer drop-in"
[ "$(grep -c '^ExecStart=' $here/rebuild-blog.conf)" = 2 ] && [ "$(sed -n 's/^ExecStart=//p' $here/rebuild-blog.conf | head -1)" = "" ] \
  && grep -q '^ExecStart=/opt/hatamoto-demo/src/deploy/demo/rebuild.sh --config /etc/hatamoto-demo/reset.env --blog$' $here/rebuild-blog.conf || fail "blog rebuild service drop-in"
for f in reset.env.example hn/reset.env.example hotel/reset.env.example publisher/reset.env.example retail/reset.env.example studio/reset.env.example restaurant/reset.env.example realty/reset.env.example charity/reset.env.example directory/reset.env.example; do
  grep -q '^DEMO_SEED_PORT=' $here/$f && ! grep -q '5432' $here/$f || fail "$f lacks DEMO_SEED_PORT"
done
for n in hn:8092 hotel:8093 publisher:8094 retail:8095 studio:8096 restaurant:8097 realty:8098 charity:8099 directory:8100; do
  name=${n%:*}; port=${n#*:}
  for f in demo.env.example reset.env.example; do
    grep -q '5442' $here/$name/$f && ! grep -q '5432' $here/$name/$f || fail "$name/$f is not on the demo cluster's port"
  done
  for want in CSP_ENFORCE=true HATAMOTO_DEMO=1 API_PORT=$port HATAMOTO_DEMO_PITCH_FILE=/etc/hatamoto-demo/$name/pitch.json; do
    grep -q "^$want" $here/$name/demo.env.example || fail "$name/demo.env.example lacks $want"
  done
  grep -q "^DEMO_UNIT=hatamoto-demo@$name.service" $here/$name/reset.env.example || fail "$name/reset.env.example lacks its unit"
  python3 - "$here/$name/pitch.json" <<'PY' || fail "$name/pitch.json"
import json, re, sys
d = json.load(open(sys.argv[1]))
assert d and all(re.fullmatch(r"[a-z0-9][a-z0-9-]*(/[a-z0-9][a-z0-9-]*)?", k) for k in d), "key"
assert all(isinstance(v.get("body"), str) and 0 < len(v["body"]) <= 400 and len(v.get("title", "")) <= 80 for v in d.values()), "body"
PY
done
if command -v systemd-analyze >/dev/null; then
  cp $t "$D/hatamoto-demo@t.service"; cp $here/hatamoto-demo-reset@.service "$D/hatamoto-demo-reset@t.service"; cp $here/hatamoto-demo-reset@.timer "$D/hatamoto-demo-reset@t.timer"
  cp $here/hatamoto-demo-pg.service "$D/hatamoto-demo-pg.service"
  cp $rs "$D/hatamoto-demo-rebuild@t.service"; cp $rt "$D/hatamoto-demo-rebuild@t.timer"
  out=$(cd "$D" && systemd-analyze verify ./hatamoto-demo@t.service ./hatamoto-demo-reset@t.service ./hatamoto-demo-reset@t.timer ./hatamoto-demo-pg.service ./hatamoto-demo-rebuild@t.service ./hatamoto-demo-rebuild@t.timer 2>&1 | grep -v "is not executable: No such file" || true)
  [ -z "$out" ] || fail "systemd-analyze verify (template units): $out"
fi
ok "template units, timer drop-ins (:05, :10, :15, :20, :30, :40, :50), rebuild units and drop-ins (Sun 04:00/04:30/05:00/05:30/06:00/06:30/07:00/07:30), hn/hotel/publisher/retail/studio/restaurant/realty examples and pitch files; systemd-analyze verify clean"

# ---- hn stories.json: the fixture the hn seed hook reads (offline checks; the full seed needs the registry) ----
st=$(python3 - "$here/hn/stories.json" <<'PY' || fail "hn/stories.json"
import json, re, sys
d = json.load(open(sys.argv[1], encoding="utf-8"))
keys = {"item", "title", "url", "text", "kind", "points"}
assert isinstance(d, list) and d, "empty"
assert all(isinstance(r, dict) and set(r) == keys for r in d), "keys must be exactly " + ",".join(sorted(keys))
n = [r["item"] for r in d]
assert all(type(i) is int for i in n) and n[0] == 1 and all(a < b for a, b in zip(n, n[1:])), "items must be ints, ascending, from 1"
assert all(isinstance(r["title"], str) and 0 < len(r["title"]) <= 80 and r["title"] == " ".join(r["title"].split()) for r in d), "title: 1 to 80 characters, single spaces"
assert all(r["url"] == "" or re.match(r"https?://", r["url"]) for r in d), "url"
assert all(isinstance(r["text"], str) and type(r["points"]) is int and r["points"] >= 1 for r in d), "text/points"
email = re.compile(r"[^@\s]+@[^@\s]+\.[a-z]+", re.I)
assert not any(email.search(r["title"]) or email.search(r["url"]) for r in d), "an e-mail address in a title or url"
print(len(d), n[-1])
PY
)
ok "hn stories.json: ${st% *} items, last ${st#* }"

# ---- hn seed hook: psql gets the password from the environment, never on its command line ----------------------
mkdir "$D/fakebin"; cat > "$D/fakebin/psql" <<'FP'
#!/usr/bin/env bash
printf '%s\n' "$*" > "$FAKE_PSQL_OUT"; printf 'PGPASSWORD=%s PGHOST=%s PGPORT=%s PGUSER=%s PGDATABASE=%s PGSSLMODE=%s\n' "${PGPASSWORD-}" "${PGHOST-}" "${PGPORT-}" "${PGUSER-}" "${PGDATABASE-}" "${PGSSLMODE-}" >> "$FAKE_PSQL_OUT"
echo 3
FP
chmod +x "$D/fakebin/psql"
got=$(PATH="$D/fakebin:$PATH" FAKE_PSQL_OUT="$D/fake-psql.out" DATABASE_URL='postgresql://hatamoto_demo_hn:pa%40ss-w0rd@127.0.0.1:5442/hatamoto_demo_hn_template_new?sslmode=disable' \
  bash -c 'die() { echo "$*" >&2; exit 2; }; BASE=http://127.0.0.1:1; . "$1"; hn_setting submit_per_hour' _ $here/hn/seed.sh) || fail "the hn hook's hn_setting"
[ "$got" = 3 ] && ! grep -q 'pa%40ss\|pa@ss\|postgresql:' <(head -1 "$D/fake-psql.out") \
  && grep -qx 'PGPASSWORD=pa@ss-w0rd PGHOST=127.0.0.1 PGPORT=5442 PGUSER=hatamoto_demo_hn PGDATABASE=hatamoto_demo_hn_template_new PGSSLMODE=disable' "$D/fake-psql.out" || { cat "$D/fake-psql.out"; fail "the hn hook puts the database password on psql's command line, or reads the URL wrong"; }
ok "hn seed hook: psql reads the password from PGPASSWORD (decoded), host/port/user/database from the environment; none of it in the arguments"

# ---- Caddy blocks: each validates, and answers with the right headers ------------------------------------
if [ -n "$CADDY" ]; then
  UP=$((APP + 1)); CP=$((APP + 2))
  cat > "$D/up.py" <<PY
import http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.send_header("Strict-Transport-Security","max-age=1"); self.send_header("X-Frame-Options","DENY")
        self.send_header("Content-Type","text/html"); self.end_headers(); self.wfile.write(b"<html>upstream</html>")
    do_HEAD = do_GET
http.server.HTTPServer(("127.0.0.1", $UP), H).serve_forever()
PY
  python3 "$D/up.py" >/dev/null 2>&1 & echo $! > "$D/up.pid"
  for cf in demo.hatamoto.dev.caddy hn.demo.hatamoto.dev.caddy hotel.demo.hatamoto.dev.caddy publisher.demo.hatamoto.dev.caddy retail.demo.hatamoto.dev.caddy studio.demo.hatamoto.dev.caddy restaurant.demo.hatamoto.dev.caddy realty.demo.hatamoto.dev.caddy charity.demo.hatamoto.dev.caddy directory.demo.hatamoto.dev.caddy; do
    "$CADDY" validate --config $here/$cf --adapter caddyfile >/dev/null 2>&1 || fail "caddy validate $cf"
    ok "caddy validate: $here/$cf"
    # the same block, served on a local port instead of the public name and the demo port replaced by the stand-in
    sed -E -e "s#^[a-z.]*demo\.hatamoto\.dev \{#http://127.0.0.1:$CP {#" -e "s#127\.0\.0\.1:(809[0-9]|81[0-9][0-9])#127.0.0.1:$UP#" $here/$cf > "$D/Caddyfile"
    grep -q "^http://127.0.0.1:$CP {" "$D/Caddyfile" && grep -q "127.0.0.1:$UP" "$D/Caddyfile" || fail "$cf: the live-check rewrite did not apply"
    ( cd "$D" && "$CADDY" run --config "$D/Caddyfile" --adapter caddyfile >"$D/caddy.log" 2>&1 & echo $! > "$D/caddy.pid" )
    for _ in $(seq 1 30); do curl -fs -o /dev/null "http://127.0.0.1:$CP/" && break; sleep 0.5; done
    h=$(curl -sI "http://127.0.0.1:$CP/about")
    grep -qi '^x-robots-tag: noindex, nofollow, noarchive' <<<"$h" || { echo "$h"; fail "$cf: no X-Robots-Tag noindex"; }
    [ "$(grep -ci '^strict-transport-security:' <<<"$h")" = 1 ] && grep -qi 'max-age=63072000' <<<"$h" || { echo "$h"; fail "$cf: HSTS is not exactly one Caddy header"; }
    grep -qi '^x-frame-options: DENY' <<<"$h" || fail "$cf: the app's own headers must pass through"
    curl -s "http://127.0.0.1:$CP/robots.txt" | grep -q "Disallow: /" || fail "$cf: robots.txt"
    ok "caddy live ($cf): X-Robots-Tag noindex, one HSTS (Caddy's), app headers kept, robots.txt disallows"
    # one Caddy at a time: the next block needs its admin and listen ports
    kill "$(cat "$D/caddy.pid")" 2>/dev/null || true
    for _ in $(seq 1 20); do kill -0 "$(cat "$D/caddy.pid")" 2>/dev/null || break; sleep 0.25; done
    rm -f "$D/caddy.pid"
  done
else
  echo "note: no caddy (set REAL_CADDY): the Caddy blocks were not checked"
fi
echo "test-demo: all ok"
