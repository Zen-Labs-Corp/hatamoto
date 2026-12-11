#!/usr/bin/env bash
# test-firstboot.sh - stage_firstboot and its helpers against fake commands and a fixture root.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
export HATAMOTO_BUS_SOCKET="$tmp" # any existing path: the fake systemd-run needs no bus
trap 'rm -rf "$tmp"' EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok: $*"; }

bash "$here/build-install.sh" --out "$tmp/asm" >/dev/null
fbscript="$tmp/asm/firstboot.sh"

# --- fake commands -------------------------------------------------------------
bin="$tmp/bin"
mkdir -p "$bin"
mk() { cat > "$bin/$1"; chmod +x "$bin/$1"; }

mk sudo <<'FAKE'
#!/bin/sh
user=root
if [ "$1" = -u ]; then user="$2"; shift 2; fi
printf 'sudo -u %s %s\n' "$user" "$(basename "$1")" >> "$CALLS"
FAKE_SUDO_USER="$user" exec "$@"
FAKE
mk psql <<'FAKE'
#!/bin/sh
printf 'psql %s\n' "$*" >> "$CALLS"
case "$*" in
  *"select 1 from pg_roles"*) [ ! -e "$TMPD/role" ] || echo 1 ;;
  *"select 1 from pg_database"*) [ ! -e "$TMPD/db" ] || echo 1 ;;
  *"select 1"*) echo 1 ;;
  *"count(*) from hatamoto_users"*) echo "${FAKE_OWNERS:-0}" ;;
  *) # SQL on stdin: keep it outside the fixture root
    sql="$(cat)"
    printf '%s\n' "$sql" >> "$TMPD/psql-stdin"
    if [ -n "${FAKE_PSQL_FAIL:-}" ]; then
      echo "ERROR:  boom" >&2
      case "$*" in *VERBOSITY=terse*) ;; *) printf 'LINE 1: %s\n' "$sql" >&2 ;; esac
      exit 1
    fi
    case "$sql" in *"CREATE ROLE"*) : > "$TMPD/role" ;; esac
    case "$sql" in *"CREATE DATABASE"*) : > "$TMPD/db" ;; esac ;;
esac
FAKE
mk unshare <<'FAKE'
#!/bin/sh
echo "unshare $*" >> "$CALLS"
[ -z "${FAKE_NO_MOUNTNS:-}" ] || exit 1
FAKE
mk systemd-run <<'FAKE'
#!/bin/sh
echo "systemd-run $*" >> "$CALLS"
[ -z "${FAKE_NO_SANDBOX:-}" ] || exit 1
FAKE
mk systemctl <<'FAKE'
#!/bin/sh
printf 'systemctl %s\n' "$*" >> "$CALLS"
# FAKE_UNSITE_RELOAD_FAIL: reload and restart of the proxy fail once certbot has run
case "$*" in
  "reload nginx" | "restart nginx" | "reload apache2" | "restart apache2")
    if [ -n "${FAKE_UNSITE_RELOAD_FAIL:-}" ] && grep -q '^certbot' "$CALLS"; then exit 1; fi ;;
esac
FAKE
mk curl <<'FAKE'
#!/bin/sh
printf 'curl %s\n' "$*" >> "$CALLS"
case "$*" in
  *--resolve*) [ -z "${FAKE_PROXY_FAIL:-}" ] || exit 22; echo ok ;;
  *api.ipify.org*) [ -n "${FAKE_IP:-}" ] && echo "$FAKE_IP" || exit 22 ;;
  # Released binaries answer /ready with JSON, newer ones with "ok": only the status may count.
  */ready*) echo '{"database":"connected","status":"ready"}' ;;
  *) echo ok ;;
esac
FAKE
mk getent <<'FAKE'
#!/bin/sh
[ -n "${FAKE_DNS_IP:-}" ] || exit 2
printf '%s STREAM %s\n' "$FAKE_DNS_IP" "$2"
FAKE
mk ssh-keygen <<'FAKE'
#!/bin/sh
printf 'ssh-keygen %s\n' "$*" >> "$CALLS"
FAKE
mk make-ssl-cert <<'FAKE'
#!/bin/sh
printf 'make-ssl-cert %s\n' "$*" >> "$CALLS"
# a lock held by another job for the first calls
n="$(cat "$TMPD/sslcalls" 2>/dev/null || echo 0)"; echo $((n + 1)) > "$TMPD/sslcalls"
[ "$n" -ge "${FAKE_SSL_BUSY:-0}" ] || { echo "debconf: config.dat is locked by another process" >&2; exit 1; }
FAKE
mk ip <<'FAKE'
#!/bin/sh
case "$*" in
  *"route get"*) [ -z "${FAKE_ROUTE_SRC:-}" ] || echo "1.1.1.1 via 10.0.0.1 dev eth0 src $FAKE_ROUTE_SRC uid 0" ;;
  *addr*) for a in ${FAKE_LOCAL_IPS:-}; do echo "2: eth0    inet $a/24 brd 255.255.255.255 scope global eth0"; done ;;
esac
FAKE
mk ufw <<'FAKE'
#!/bin/sh
printf 'ufw %s\n' "$*" >> "$CALLS"
FAKE
mk install <<'FAKE'
#!/bin/sh
printf 'install %s\n' "$*" >> "$CALLS"
dirs=0; mode=""; args=""
while [ $# -gt 0 ]; do
  case "$1" in
    -d) dirs=1 ;;
    -m) mode="$2"; shift ;;
    -o | -g) shift ;;
    *) args="$args $1" ;;
  esac
  shift
done
# shellcheck disable=SC2086
set -- $args
if [ "$dirs" = 1 ]; then mkdir -p "$@"; [ -z "$mode" ] || chmod "$mode" "$@"
else cp "$1" "$2"; [ -z "$mode" ] || chmod "$mode" "$2"; fi
FAKE
# The fake hatamoto binary: migrate and admin-url only.
fake_hatamoto="$tmp/hatamoto.fake"
cat > "$fake_hatamoto" <<'FAKE'
#!/bin/sh
printf 'hatamoto %s user=%s db=%s\n' "$1" "${FAKE_SUDO_USER:-none}" "$([ -n "${DATABASE_URL:-}" ] && echo set || echo unset)" >> "$CALLS"
case "$1" in
  migrate)
    if [ -n "${FAKE_MIGRATE_FAIL:-}" ] && [ ! -e "$TMPD/migrate-failed" ]; then : > "$TMPD/migrate-failed"; exit 1; fi ;;
  admin-url)
    n="$(cat "$TMPD/adminn" 2>/dev/null || echo 0)"
    echo $((n + 1)) > "$TMPD/adminn"
    if [ "$n" -lt "${FAKE_ADMIN_NOTREADY:-0}" ]; then echo "admin address is not chosen yet; hatamoto picks one at its next start"; exit 0; fi
    echo "$PUBLIC_BASE_URL/k7qm-x2rf-9tdc" ;;
esac
FAKE

mkroot() { # mkroot NAME
  local r="$tmp/$1"
  mkdir -p "$r/opt/hatamoto/bin" "$r/opt/hatamoto/config" "$r/opt/hatamoto/data" "$r/etc/caddy" "$r/etc/ssh"
  cp "$fake_hatamoto" "$r/opt/hatamoto/bin/hatamoto"; chmod +x "$r/opt/hatamoto/bin/hatamoto"
  echo "# package default" > "$r/etc/caddy/Caddyfile"
  : > "$r/etc/ssh/ssh_host_ed25519_key"
  echo "$r"
}

# run_fb ROOT [ENV...]: stub the later parts, run stage_firstboot, stdout to $tmp/out, stderr to $tmp/err.
run_fb() {
  local root="$1"; shift
  rm -rf "$tmp/state"; mkdir -p "$tmp/state"
  # shellcheck disable=SC2016 # the single-quoted script expands in the child shell
  env PATH="$bin:$PATH" CALLS="$tmp/calls" TMPD="$tmp/state" HATAMOTO_INSTALL_ROOT="$root" HATAMOTO_INSTALL_SOURCE_ONLY=1 \
    HATAMOTO_FIRSTBOOT_POLL=0 HATAMOTO_SYSTEMD_DIR="$tmp" HATAMOTO_PUBLIC_IP=203.0.113.7 "$@" \
    sh -c '. "$1"
      install_motd() { echo "install_motd" >> "$CALLS"; }
      install_setupcode_clean() { echo "install_setupcode_clean" >> "$CALLS"; }
      install_dns_switch() { echo "install_dns_switch pending=$FB_PENDING_DOMAIN host=$FB_HOST ip=$FB_IP" >> "$CALLS"; }
      setup_swap() { echo "setup_swap" >> "$CALLS"; }
      setup_backups() { echo "setup_backups" >> "$CALLS"; }
      stage_firstboot' _ "$fbscript" >"$tmp/out" 2>"$tmp/err"
}

# helpers sourced into a plain sh for the pure functions
pure() { HATAMOTO_INSTALL_SOURCE_ONLY=1 sh -c '. "$1"; shift; "$@"' _ "$fbscript" "$@"; }

# --- pure helpers ---------------------------------------------------------------
[ "$(pure fb_sslip_name 203.0.113.7)" = 203-0-113-7.sslip.io ] || fail "sslip name"
if pure fb_sslip_name 300.1.1.1 >/dev/null 2>&1; then fail "bad IP accepted"; fi
pass "sslip name"

codes=""
for _ in $(seq 1 20); do
  c="$(pure fb_gen_code)"
  [[ "$c" =~ ^[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{4}-[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{4}-[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{4}$ ]] || fail "code format/alphabet: $c"
  [ "$(printf '%s' "${c//-/}" | fold -w1 | sort -u | wc -l)" -ge 4 ] || fail "code has fewer than 4 distinct characters: $c"
  codes+="$c"$'\n'
done
[ "$(printf '%s' "$codes" | sort -u | wc -l)" -ge 19 ] || fail "codes are not unique across 20 runs"
pass "generated codes: format, alphabet, distinct, unique"

for ok in K7M2-RT9P-QW4X k7m2rt9pqw4x "K7M2-RT9P-QW4X-ZZ"; do pure fb_check_code "$ok" 2>/dev/null || fail "code rejected: $ok"; done
for bad in "K7M2-RT9P" "AAAA-AAAA-AAAA" "ABAB-ABAB-ABAB" "K7M2 RT9P QW4X" 'K7M2-RT9P-QW4!' "" "ABC-ABC-ABC-ABC"; do
  if pure fb_check_code "$bad" 2>/dev/null; then fail "code accepted: '$bad'"; fi
done
pass "override codes: accepted and rejected"

# grep -q exits on its first match, so a producer still writing gets EPIPE and
# pipefail fails the pipeline. grepq reads all its input and only reports status.
grepq() { grep "$@" >/dev/null; }

env_out="$(pure fb_render_env pw123 sec456 K7M2-RT9P-QW4X https://x.example.com)"
for want in 'DATABASE_URL=postgres://hatamoto:pw123@127.0.0.1:5432/hatamoto?sslmode=disable' ENVIRONMENT=production \
  PUBLIC_BASE_URL=https://x.example.com API_HOST=127.0.0.1 MEDIA_UPLOAD_DIR=/opt/hatamoto/uploads \
  HATAMOTO_CONFIG_FILE=/opt/hatamoto/config/hatamoto.env HATAMOTO_SETUP_CODE=K7M2-RT9P-QW4X HATAMOTO_SECRET=sec456 CSP_ENFORCE=true; do
  printf '%s\n' "$env_out" | grepq -xF "$want" || fail "env lacks $want"
done
if printf '%s\n' "$env_out" | grepq 'HATAMOTO_UPDATES'; then fail "env sets HATAMOTO_UPDATES"; fi
pass "env content"

cf() { local out; out="$(pure fb_render_caddyfile "$@")"; printf '%s\n' "$out"; }
cf h.example auto "" | grepq -x 'h.example {' || fail "auto caddyfile"
if cf h.example auto "" | grepq -E 'tls internal|email'; then fail "auto caddyfile has extras"; fi
cf h.example auto ops@example.com | grepq -xP '\temail ops@example.com' || fail "email missing"
cf h.example internal "" | grepq -xP '\ttls internal' || fail "tls internal missing"
cf h.example off ops@example.com | grepq -x 'http://h.example {' || fail "off caddyfile"
if cf h.example off ops@example.com | grepq email; then fail "off caddyfile carries an email"; fi
cf h.example auto "" | grepq -xP '\treverse_proxy 127.0.0.1:8090' || fail "reverse_proxy missing"
for m in auto internal off; do
  cf h.example $m "" | grepq -xP '\tencode zstd gzip' || fail "encode missing ($m)"
done
pass "Caddyfile for each TLS mode, with and without email"

cf h.example auto "" old.example | grepq -x 'old.example {' || fail "redirect site missing"
cf h.example auto "" old.example | grepq -xP '\tredir https://h.example\{uri\} permanent' || fail "redirect target"
[ "$(cf h.example auto "" old.example | grep -c reverse_proxy)" = 1 ] || fail "old host proxied"
cf h.example internal "" old.example | awk '/^old.example/{f=1} f' | grepq -xP '\ttls internal' || fail "redirect site lacks tls internal"
cf h.example off "" old.example | grepq -x 'http://old.example {' || fail "off redirect site"
cf h.example off "" old.example | grepq -xP '\tredir http://h.example\{uri\} permanent' || fail "off redirect target"
if cf h.example auto "" h.example | grepq redir; then fail "same-host redirect"; fi
[ "$(cf h.example auto "")" = "$(cf h.example auto "" "")" ] || fail "3-arg output changed"
for m in auto internal off; do
  [ "$(cf h.example $m "" old.example | grep -c 'encode zstd gzip')" = 1 ] || fail "old host encodes ($m)"
done
pass "Caddyfile old-host redirect for each TLS mode"

# --- full run ---------------------------------------------------------------------
r="$(mkroot full)"
: > "$tmp/calls"
FAKE_SSL_BUSY=2 FAKE_ADMIN_NOTREADY=2 run_fb "$r" HATAMOTO_SETUP_CODE=k7m2-rt9p-qw4x HATAMOTO_ADMIN_EMAIL=ops@example.com || fail "first boot failed: $(cat "$tmp/err")"
envf="$r/opt/hatamoto/config/hatamoto.env"
[ "$(stat -c %a "$envf")" = 640 ] || fail "env file mode $(stat -c %a "$envf")"
grep -qE '^install -m 0640 -o root -g hatamoto .*/opt/hatamoto/config/hatamoto.env$' "$tmp/calls" || fail "env owner/mode not root:hatamoto 0640"
grep -qx 'HATAMOTO_SETUP_CODE=k7m2-rt9p-qw4x' "$envf" || fail "pinned code not kept"
grep -qx 'PUBLIC_BASE_URL=https://203-0-113-7.sslip.io' "$envf" || fail "base url"
if grep -q 'HATAMOTO_UPDATES' "$envf"; then fail "HATAMOTO_UPDATES in env"; fi
grep -qx 'API_HOST=127.0.0.1' "$envf" || fail "API_HOST"
pass "env file: mode, owner, content"

grep -qx '203-0-113-7.sslip.io {' "$r/etc/caddy/Caddyfile" || fail "caddyfile host"
grep -qx $'\temail ops@example.com' "$r/etc/caddy/Caddyfile" || fail "caddyfile email"
[ "$(cat "$r/etc/caddy/Caddyfile.orig")" = "# package default" ] || fail "package Caddyfile not kept"
pass "Caddyfile written, original kept"

order="$(grep -nE '^systemctl (enable --now postgresql|enable caddy|restart caddy|enable hatamoto-api|restart hatamoto-api)$' "$tmp/calls" | sed 's/^[0-9]*://' | tr '\n' ',')"
[ "$order" = "systemctl enable --now postgresql,systemctl enable caddy,systemctl restart caddy,systemctl enable hatamoto-api,systemctl restart hatamoto-api," ] || fail "service order (running services must be restarted): $order"
[ "$(grep -c '^make-ssl-cert' "$tmp/calls")" = 3 ] || fail "make-ssl-cert not retried while debconf was locked"
snake="$(grep -nE '^(make-ssl-cert generate-default-snakeoil --force-overwrite|systemctl enable --now postgresql|systemctl restart postgresql)$' "$tmp/calls" | sed 's/^[0-9]*://' | uniq | tr '\n' ',')"
[ "$snake" = "make-ssl-cert generate-default-snakeoil --force-overwrite,systemctl enable --now postgresql,systemctl restart postgresql," ] || fail "a fresh snakeoil pair must exist before PostgreSQL starts: $snake"
grep -qx 'hatamoto migrate user=hatamoto db=set' "$tmp/calls" || fail "migrate not run as hatamoto with the env"
if grep -E '^hatamoto ' "$tmp/calls" | grep -vq 'user=hatamoto'; then fail "hatamoto ran as another user"; fi
[ "$(grep -c '^hatamoto admin-url' "$tmp/calls")" = 3 ] || fail "admin-url not retried until it is a URL"
pass "services in order, hatamoto only as the service user, admin-url retried"

grep -qF 'https://203-0-113-7.sslip.io/k7qm-x2rf-9tdc/setup#code=k7m2-rt9p-qw4x' "$tmp/out" || fail "banner link: $(cat "$tmp/out")"
grep -qF 'Setup code: k7m2-rt9p-qw4x' "$tmp/out" || fail "banner code"
grep -q 'Hatamoto is ready.' "$tmp/out" || fail "banner heading"
grep -q 'Updates:    automatic (stable channel)' "$tmp/out" || fail "banner updates"
if grep -q 'Domain:' "$tmp/out"; then fail "domain line without a domain"; fi
[ "$(stat -c %a "$r/var/lib/hatamoto-install/link")" = 600 ] || fail "link file mode"
[ "$(cat "$r/var/lib/hatamoto-install/link")" = "https://203-0-113-7.sslip.io/k7qm-x2rf-9tdc" ] || fail "link file content"
{ grep -qx 'install_motd' "$tmp/calls" && grep -qx 'install_setupcode_clean' "$tmp/calls" && grep -qx 'setup_swap' "$tmp/calls" && grep -qx 'setup_backups' "$tmp/calls"; } || fail "housekeeping parts not called"
[ -f "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "done marker missing"
pass "banner, link file, parts, done marker"

# Swap exists before PostgreSQL starts and before migrate.
swapn="$(grep -nx 'setup_swap' "$tmp/calls" | head -n 1 | cut -d: -f1)"
pgn="$(grep -nx 'systemctl enable --now postgresql' "$tmp/calls" | head -n 1 | cut -d: -f1)"
mign="$(grep -n '^hatamoto migrate' "$tmp/calls" | head -n 1 | cut -d: -f1)"
{ [ -n "$swapn" ] && [ "$swapn" -lt "$pgn" ] && [ "$swapn" -lt "$mign" ]; } || fail "setup_swap must run before postgresql ($pgn) and migrate ($mign): $swapn"
pass "swap before PostgreSQL and migrate"

# The database password lives in the env file only.
dbpw="$(sed -n 's#^DATABASE_URL=postgres://hatamoto:\([^@]*\)@.*#\1#p' "$envf")"
[ "${#dbpw}" -ge 32 ] || fail "database password too short"
grep -q "$dbpw" "$tmp/state/psql-stdin" || fail "password did not reach psql"
if grep -rl -e "$dbpw" "$r" | grep -v 'config/hatamoto.env$' | grep .; then fail "database password found outside the env file"; fi
if grep -q -e "$dbpw" "$tmp/calls" "$tmp/out" "$tmp/err"; then fail "database password in calls or output"; fi
secret="$(sed -n 's/^HATAMOTO_SECRET=//p' "$envf")"
if grep -rl -e "$secret" "$r" | grep -v 'config/hatamoto.env$' | grep .; then fail "server secret found outside the env file"; fi
grep -q 'CREATE ROLE hatamoto WITH LOGIN CREATEROLE PASSWORD' "$tmp/state/psql-stdin" || fail "role statement"
grep -q 'SET log_min_error_statement' "$tmp/state/psql-stdin" || fail "server statement logging not turned down"
if grep -qi 'SUPERUSER' "$tmp/state/psql-stdin"; then fail "role is a superuser"; fi
pass "secrets only in the env file"

# second run is a no-op
before="$(find "$r" -type f -print0 | sort -z | xargs -0 sha256sum)"
n="$(wc -l < "$tmp/calls")"
run_fb "$r" || fail "second run failed"
grep -q 'already done' "$tmp/out" || grep -q 'already done' "$tmp/err" || fail "second run did not say it is done"
[ "$(find "$r" -type f -print0 | sort -z | xargs -0 sha256sum)" = "$before" ] || fail "second run changed files"
[ "$(wc -l < "$tmp/calls")" = "$n" ] || fail "second run ran commands"
pass "second run is a no-op"

# --- generated code when none is pinned ----------------------------------------------
r="$(mkroot gen)"
run_fb "$r" || fail "generated-code run failed: $(cat "$tmp/err")"
gc="$(sed -n 's/^HATAMOTO_SETUP_CODE=//p' "$r/opt/hatamoto/config/hatamoto.env")"
pure fb_check_code "$gc" || fail "generated code not acceptable: $gc"
grep -qF "Setup code: $gc" "$tmp/out" || fail "banner lacks the generated code"
pass "generated code lands in env and banner"

# --- refusals -----------------------------------------------------------------------
r="$(mkroot weak)"
if run_fb "$r" HATAMOTO_SETUP_CODE=short; then fail "weak code accepted"; fi
grep -q 'HATAMOTO_SETUP_CODE is not acceptable' "$tmp/err" || fail "weak code message: $(cat "$tmp/err")"
[ ! -e "$r/opt/hatamoto/config/hatamoto.env" ] || fail "env written for a rejected code"
pass "weak override refused before anything is written"
r="$(mkroot baddomain)"
if run_fb "$r" HATAMOTO_DOMAIN=-bad.example.com; then fail "bad domain accepted"; fi
grep -q 'not a valid host name' "$tmp/err" || fail "domain message"
pass "invalid domain refused"
r="$(mkroot nobin)"; rm "$r/opt/hatamoto/bin/hatamoto"
if run_fb "$r"; then fail "ran without the build stage"; fi
grep -q 'run the build stage first' "$tmp/err" || fail "missing-build message"
pass "first boot without the build stage refused"

# --- domain: pending, then resolving ----------------------------------------------------
r="$(mkroot dnsp)"
: > "$tmp/calls"
run_fb "$r" HATAMOTO_DOMAIN=Example.COM FAKE_DNS_IP=198.51.100.9 || fail "pending-domain run failed: $(cat "$tmp/err")"
grep -qx '203-0-113-7.sslip.io {' "$r/etc/caddy/Caddyfile" || fail "pending domain must serve the sslip name"
grep -q 'Domain:     example.com (waiting for DNS -> 203.0.113.7;' "$tmp/out" || fail "pending line: $(cat "$tmp/out")"
grep -q 'will switch automatically' "$tmp/out" || fail "switch line"
grep -qx 'install_dns_switch pending=example.com host=203-0-113-7.sslip.io ip=203.0.113.7' "$tmp/calls" || fail "dns switch inputs: $(grep dns "$tmp/calls")"
pass "domain not pointing here: sslip name plus pending line"
r="$(mkroot dnsok)"
: > "$tmp/calls"
run_fb "$r" HATAMOTO_DOMAIN=example.com FAKE_DNS_IP=203.0.113.7 || fail "resolving-domain run failed: $(cat "$tmp/err")"
grep -qx 'example.com {' "$r/etc/caddy/Caddyfile" || fail "resolving domain must be served directly"
grep -qx 'PUBLIC_BASE_URL=https://example.com' "$r/opt/hatamoto/config/hatamoto.env" || fail "base url for resolving domain"
if grep -q 'Domain:' "$tmp/out"; then fail "pending line for a resolving domain"; fi
grep -qx 'install_dns_switch pending= host=example.com ip=203.0.113.7' "$tmp/calls" || fail "dns switch told about a resolved domain"
pass "domain pointing here is used directly"

# --- TLS modes through the run ------------------------------------------------------------
r="$(mkroot tlsint)"
run_fb "$r" HATAMOTO_TLS=internal || fail "internal run failed"
grep -qxP '\ttls internal' "$r/etc/caddy/Caddyfile" || fail "tls internal not written"
grep -q -- '-fsSk' "$tmp/calls" || fail "internal CA health check should skip verification"
[ ! -e "$r/etc/systemd/system/hatamoto-selfsigned-renew.timer" ] || fail "renewal timer on a Caddy box"
r="$(mkroot tlsoff)"
run_fb "$r" HATAMOTO_TLS=off || fail "off run failed"
grep -qx 'http://203-0-113-7.sslip.io {' "$r/etc/caddy/Caddyfile" || fail "http site"
grep -qx 'PUBLIC_BASE_URL=http://203-0-113-7.sslip.io' "$r/opt/hatamoto/config/hatamoto.env" || fail "http base url"
pass "TLS modes end to end"

# No answer through Caddy: a failure for internal/off, a warning for auto.
for m in internal off; do
  r="$(mkroot "noproxy$m")"
  if run_fb "$r" HATAMOTO_TLS=$m FAKE_PROXY_FAIL=1; then fail "TLS=$m: a missing answer through Caddy was accepted"; fi
  grep -q 'no answer through Caddy' "$tmp/err" || fail "TLS=$m: message: $(cat "$tmp/err")"
  [ ! -e "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "TLS=$m: done marker after a proxy failure"
done
r="$(mkroot noproxyauto)"
run_fb "$r" FAKE_PROXY_FAIL=1 || fail "TLS=auto: a pending certificate must only warn: $(cat "$tmp/err")"
grep -q 'warning: no answer through Caddy yet' "$tmp/err" || fail "TLS=auto warning missing"
pass "no answer through Caddy: failure for internal/off, warning for auto"

# --- public IP detection --------------------------------------------------------------------
r="$(mkroot ipdetect)"
run_fb "$r" HATAMOTO_PUBLIC_IP= FAKE_IP=198.51.100.20 || fail "ip detection run failed: $(cat "$tmp/err")"
grep -q '198-51-100-20.sslip.io' "$r/etc/caddy/Caddyfile" || fail "detected IP not used"
pass "public IP detection"

# fb_public_ip against fake ip and curl: out=stdout, $tmp/pip.err=stderr
pip() { PATH="$bin:$PATH" CALLS=/dev/null pure fb_public_ip 2>"$tmp/pip.err"; }
[ "$(FAKE_IP=198.51.100.20 FAKE_LOCAL_IPS="10.0.0.5 198.51.100.20" FAKE_ROUTE_SRC=198.51.100.20 pip)" = 198.51.100.20 ] || fail "ipify answer bound locally not used"
[ ! -s "$tmp/pip.err" ] || fail "warning for a matching answer: $(cat "$tmp/pip.err")"
[ "$(FAKE_IP=198.51.100.20 FAKE_LOCAL_IPS="203.0.113.9" FAKE_ROUTE_SRC=203.0.113.9 pip)" = 203.0.113.9 ] || fail "a differing ipify answer beat the local public address"
{ grep -q '198.51.100.20' "$tmp/pip.err" && grep -q '203.0.113.9' "$tmp/pip.err"; } || fail "mismatch warning must name both: $(cat "$tmp/pip.err")"
[ "$(FAKE_IP=198.51.100.20 FAKE_LOCAL_IPS="10.0.0.5" FAKE_ROUTE_SRC=10.0.0.5 pip)" = 198.51.100.20 ] || fail "NAT: ipify answer not used"
{ grep -q '198.51.100.20' "$tmp/pip.err" && grep -q '10.0.0.5' "$tmp/pip.err" && grep -q 'HATAMOTO_PUBLIC_IP' "$tmp/pip.err"; } || fail "NAT warning: $(cat "$tmp/pip.err")"
for badip in 10.1.2.3 192.168.1.1 172.20.0.1 127.0.0.1 0.0.0.0 169.254.1.1 100.64.0.1 100.127.255.254; do
  [ "$(FAKE_IP=$badip FAKE_LOCAL_IPS="203.0.113.9" FAKE_ROUTE_SRC=203.0.113.9 pip)" = 203.0.113.9 ] || fail "ipify answer $badip accepted"
  grep -q 'not a public address' "$tmp/pip.err" || fail "no message for $badip"
done
[ "$(FAKE_IP=172.32.0.1 FAKE_LOCAL_IPS="172.32.0.1" pip)" = 172.32.0.1 ] || fail "172.32.0.1 is public"
for goodip in 100.63.0.1 100.128.0.1; do
  [ "$(FAKE_IP=$goodip FAKE_LOCAL_IPS="$goodip" pip)" = "$goodip" ] || fail "$goodip is public"
done
[ "$(FAKE_LOCAL_IPS="" FAKE_ROUTE_SRC=203.0.113.9 pip)" = 203.0.113.9 ] || fail "no ipify answer: route source not used"
[ "$(HATAMOTO_PUBLIC_IP=192.0.2.1 FAKE_IP=198.51.100.20 pip)" = 192.0.2.1 ] || fail "explicit HATAMOTO_PUBLIC_IP lost"
pass "public IP: ipify answer cross-checked against local addresses"

# --- admin email validation
for good in ops@example.com a.b+c@sub.example.org ops@example.xn--p1ai; do pure fb_valid_email "$good" || fail "good email refused: $good"; done
for bad in ops@example.c ops@example.1com ops@example.com- ops@example.-com 'a b@x.com' 'x@' 'x@y' 'ops@example.com}' $'ops@example.com\nx@example.com' '@example.com'; do
  if pure fb_valid_email "$bad"; then fail "bad email accepted: $bad"; fi
done
r="$(mkroot badmail)"
if run_fb "$r" HATAMOTO_ADMIN_EMAIL='a b@x.com'; then fail "bad email accepted by the stage"; fi
grep -q 'HATAMOTO_ADMIN_EMAIL is not an email address' "$tmp/err" || fail "bad email not explained: $(cat "$tmp/err")"
[ ! -e "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "done marker after a bad email"
pass "admin email validated"

# --- the saved inputs file may lack a final newline
r="$(mkroot nonl)"
mkdir -p "$r/etc/default"; printf 'HATAMOTO_TLS=auto' > "$r/etc/default/hatamoto-install"
run_fb "$r" HATAMOTO_DOMAIN=cms.example.com || fail "no-newline run failed: $(cat "$tmp/err")"
{ grep -qx 'HATAMOTO_TLS=auto' "$r/etc/default/hatamoto-install" && grep -qx 'HATAMOTO_DOMAIN=cms.example.com' "$r/etc/default/hatamoto-install"; } || fail "inputs glued onto one line: $(cat "$r/etc/default/hatamoto-install")"
pass "inputs appended on their own line"

# --- a failing role statement never shows the password
r="$(mkroot psqlfail)"
if run_fb "$r" FAKE_PSQL_FAIL=1; then fail "psql failure ignored"; fi
dbpw="$(sed -n "s/.*PASSWORD '\([^']*\)'.*/\1/p" "$tmp/state/psql-stdin")"
[ "${#dbpw}" -ge 32 ] || fail "no password to look for"
grep -q 'boom' "$tmp/err" || fail "psql error not shown"
if grep -q -e "$dbpw" "$tmp/out" "$tmp/err"; then fail "database password in the output of a failed psql"; fi
grep -q -e '-v VERBOSITY=terse' "$tmp/calls" || fail "psql not run with terse errors"
pass "psql errors are terse"

# --- resume after a failed migrate keeps the secrets ------------------------------------------
r="$(mkroot resume)"
if FAKE_MIGRATE_FAIL=1 run_fb "$r"; then fail "migrate failure ignored"; fi
[ ! -e "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "done marker after a failure"
first="$(cat "$r/opt/hatamoto/config/hatamoto.env")"
# run_fb recreates the state dir; keep the role/db markers a real server would still have.
: > "$tmp/calls"
rm -rf "$tmp/state"; mkdir -p "$tmp/state"; : > "$tmp/state/role"; : > "$tmp/state/db"; : > "$tmp/state/migrate-failed"
# shellcheck disable=SC2016 # the single-quoted script expands in the child shell
env PATH="$bin:$PATH" CALLS="$tmp/calls" TMPD="$tmp/state" HATAMOTO_INSTALL_ROOT="$r" HATAMOTO_INSTALL_SOURCE_ONLY=1 \
  HATAMOTO_FIRSTBOOT_POLL=0 HATAMOTO_SYSTEMD_DIR="$tmp" HATAMOTO_PUBLIC_IP=203.0.113.7 sh -c '. "$1"
    install_motd() { :; }; install_setupcode_clean() { :; }; install_dns_switch() { :; }; setup_swap() { :; }; setup_backups() { :; }
    stage_firstboot' _ "$fbscript" >"$tmp/out" 2>"$tmp/err" || fail "resume failed: $(cat "$tmp/err")"
[ "$(cat "$r/opt/hatamoto/config/hatamoto.env")" = "$first" ] || fail "resume changed the secrets"
grep -q 'ALTER ROLE hatamoto' "$tmp/state/psql-stdin" || fail "resume did not reset the role password"
[ -f "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "resume did not finish"
pass "resume keeps secrets and finishes"

# --- resume after the clean-up timer removed the setup code ----------------------------------------
r="$(mkroot nocode)"
if FAKE_MIGRATE_FAIL=1 run_fb "$r"; then fail "migrate failure ignored"; fi
envf="$r/opt/hatamoto/config/hatamoto.env"
grep -v '^HATAMOTO_SETUP_CODE=' "$envf" > "$tmp/env.nocode"; cp "$tmp/env.nocode" "$envf"
if run_fb "$r" FAKE_OWNERS=0; then fail "a missing code was accepted with no owner"; fi
grep -q 'incomplete' "$tmp/err" || fail "no-owner refusal not explained: $(cat "$tmp/err")"
[ ! -e "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "done marker without code or owner"
: > "$tmp/calls"
run_fb "$r" FAKE_OWNERS=1 || fail "resume without a code but with an owner failed: $(cat "$tmp/err")"
[ -f "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "resume did not finish"
if grep -q 'SETUP_CODE' "$envf"; then fail "setup code written back"; fi
if grep -q 'Setup code' "$tmp/out"; then fail "banner printed without a code"; fi
pass "resume accepts a removed setup code once the owner exists"
# The clean timer is installed after the backups part, just before the done marker.
bn="$(grep -nx 'setup_backups' "$tmp/calls" | head -n 1 | cut -d: -f1)"
cn="$(grep -nx 'install_setupcode_clean' "$tmp/calls" | head -n 1 | cut -d: -f1)"
{ [ -n "$bn" ] && [ -n "$cn" ] && [ "$bn" -lt "$cn" ]; } || fail "clean timer not installed after setup_backups"
pass "setup code clean timer installed last"

# --- a failed run keeps the inputs for the resume at the next boot ----------------------------------
r="$(mkroot inputs)"
inputs=(HATAMOTO_DOMAIN=cms.example.com HATAMOTO_TLS=internal HATAMOTO_BACKUPS=0 HATAMOTO_FIREWALL=0 HATAMOTO_ADMIN_EMAIL=ops@example.com HATAMOTO_VERSION=v1.2.3)
if FAKE_MIGRATE_FAIL=1 run_fb "$r" "${inputs[@]}" HATAMOTO_SETUP_CODE=k7m2-rt9p-qw4x; then fail "migrate failure ignored"; fi
saved="$r/etc/default/hatamoto-install"
[ "$(stat -c %a "$saved")" = 600 ] || fail "saved inputs mode $(stat -c %a "$saved" 2>&1)"
for want in "${inputs[@]}" HATAMOTO_PUBLIC_IP=203.0.113.7; do grep -qxF "$want" "$saved" || fail "saved inputs lack $want: $(cat "$saved")"; done
if grep -q 'SETUP_CODE\|k7m2' "$saved"; then fail "the setup code was saved in the inputs file"; fi
# The resumed run (the unit) starts with only what the file holds, as systemd's EnvironmentFile would.
mapfile -t fromfile < "$saved"
rm -rf "$tmp/state"; mkdir -p "$tmp/state"; : > "$tmp/state/role"; : > "$tmp/state/db"; : > "$tmp/state/migrate-failed"
# shellcheck disable=SC2016 # the single-quoted script expands in the child shell
run_resume() { env -i PATH="$bin:$PATH" CALLS="$tmp/calls" TMPD="$tmp/state" HATAMOTO_INSTALL_ROOT="$r" HATAMOTO_INSTALL_SOURCE_ONLY=1 \
  HATAMOTO_FIRSTBOOT_POLL=0 HATAMOTO_SYSTEMD_DIR="$tmp" "${fromfile[@]}" sh -c '. "$1"
    install_motd() { :; }; install_setupcode_clean() { :; }; install_dns_switch() { echo "pending=$FB_PENDING_DOMAIN" >> "$CALLS"; }; setup_swap() { :; }; setup_backups() { :; }
    stage_firstboot' _ "$fbscript" >"$tmp/out" 2>"$tmp/err"; }
: > "$tmp/calls"
run_resume || fail "resume from the saved inputs failed: $(cat "$tmp/err")"
grep -qxF $'\ttls internal' "$r/etc/caddy/Caddyfile" || fail "resume lost HATAMOTO_TLS"
grep -qxF $'\temail ops@example.com' "$r/etc/caddy/Caddyfile" || fail "resume lost HATAMOTO_ADMIN_EMAIL"
grep -qx 'pending=cms.example.com' "$tmp/calls" || fail "resume lost HATAMOTO_DOMAIN"
pass "a failed run saves its inputs (0600, no setup code) and the resume sees them"
# An image author's value is never replaced.
r="$(mkroot inputs-keep)"
mkdir -p "$r/etc/default"; printf 'HATAMOTO_TLS=internal\n' > "$r/etc/default/hatamoto-install"
run_fb "$r" HATAMOTO_TLS=off HATAMOTO_DOMAIN=cms.example.com || fail "keep run failed: $(cat "$tmp/err")"
{ [ "$(grep -c '^HATAMOTO_TLS=' "$r/etc/default/hatamoto-install")" = 1 ] && grep -qx 'HATAMOTO_TLS=internal' "$r/etc/default/hatamoto-install"; } || fail "saved TLS value was replaced"
grep -qx 'HATAMOTO_DOMAIN=cms.example.com' "$r/etc/default/hatamoto-install" || fail "missing input not added"
pass "values already in the inputs file are kept"

# --- host keys of a sealed image ----------------------------------------------------------------
r="$(mkroot keys)"; rm "$r/etc/ssh/ssh_host_ed25519_key"
: > "$tmp/calls"
run_fb "$r" || fail "keys run failed"
grep -q '^ssh-keygen -A' "$tmp/calls" || fail "host keys not generated"
grep -q '^systemctl restart ssh' "$tmp/calls" || fail "sshd not restarted"
pass "missing SSH host keys are generated"

# --- nginx and Apache (HATAMOTO_PROXY) ---------------------------------------------------------
mk nginx <<'FAKE'
#!/bin/sh
case "$1" in -v) echo "nginx version: nginx/${FAKE_NGINX_VERSION:-1.24.0}" >&2; exit 0 ;; esac
printf 'nginx %s\n' "$*" >> "$CALLS"
[ -z "${FAKE_NGINX_FAIL:-}" ] || { echo "nginx: [emerg] boom" >&2; exit 1; }
FAKE
mk apachectl <<'FAKE'
#!/bin/sh
printf 'apachectl %s\n' "$*" >> "$CALLS"
[ -z "${FAKE_APACHE_FAIL:-}" ] || { echo "AH00526: boom" >&2; exit 1; }
FAKE
for a2 in a2enmod a2ensite a2dissite; do
  mk "$a2" <<'FAKE'
#!/bin/sh
printf '%s %s\n' "$(basename "$0")" "$*" >> "$CALLS"
FAKE
done
mk certbot <<'FAKE'
#!/bin/sh
printf 'certbot %s\n' "$*" >> "$CALLS"
[ -z "${FAKE_CERTBOT_FAIL:-}" ] || { echo "certbot: boom" >&2; exit 1; }
host=""
while [ $# -gt 0 ]; do case "$1" in -d) host="$2"; shift ;; esac; shift; done
mkdir -p "$HATAMOTO_INSTALL_ROOT/etc/letsencrypt/live/$host"
echo pem > "$HATAMOTO_INSTALL_ROOT/etc/letsencrypt/live/$host/fullchain.pem"
echo pem > "$HATAMOTO_INSTALL_ROOT/etc/letsencrypt/live/$host/privkey.pem"
FAKE
mk openssl <<'FAKE'
#!/bin/sh
printf 'openssl %s\n' "$*" >> "$CALLS"
while [ $# -gt 0 ]; do case "$1" in -keyout | -out) echo pem > "$2"; shift ;; esac; shift; done
FAKE

mkroot_proxy() { # mkroot_proxy NAME: a root with the nginx and Apache directories
  local r; r="$(mkroot "$1")"
  mkdir -p "$r/etc/nginx/sites-available" "$r/etc/nginx/sites-enabled" "$r/etc/apache2/sites-available"
  : > "$r/etc/nginx/sites-available/default"
  ln -s ../sites-available/default "$r/etc/nginx/sites-enabled/default"
  echo "$r"
}
pxsite() { case "$1" in nginx) echo "$2/etc/nginx/sites-available/hatamoto" ;; apache) echo "$2/etc/apache2/sites-available/hatamoto.conf" ;; esac; }
pxsvc() { case "$1" in nginx) echo nginx ;; apache) echo apache2 ;; esac; }
nocaddy() { if grep -q '^systemctl .*caddy' "$tmp/calls"; then fail "$1: caddy was touched"; fi; [ "$(cat "$2/etc/caddy/Caddyfile")" = "# package default" ] || fail "$1: Caddyfile changed"; }
host=203-0-113-7.sslip.io
mkdir -p "$tmp/bin2"
for f in "$bin"/*; do case "$(basename "$f")" in nginx | apachectl) ;; *) ln -sf "$f" "$tmp/bin2/" ;; esac; done

for p in nginx apache; do
  svc="$(pxsvc "$p")"
  r="$(mkroot_proxy "px-auto-$p")"; site="$(pxsite "$p" "$r")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_ADMIN_EMAIL=ops@example.com || fail "$p auto run failed: $(cat "$tmp/err")"
  grep -q '^# Written by the Hatamoto installer' "$site" || fail "$p: site marker"
  grep -qF "/etc/letsencrypt/live/$host/" "$site" || fail "$p: site lacks the certificate path"
  grep -qF "certbot certonly --webroot -w /var/www/hatamoto-acme -d $host" "$tmp/calls" || fail "$p: certbot call: $(grep certbot "$tmp/calls")"
  grep -q -- '--email ops@example.com --no-eff-email' "$tmp/calls" || fail "$p: certbot email"
  grep -qx 'systemctl enable --now certbot.timer' "$tmp/calls" || fail "$p: certbot.timer"
  hook="$r/etc/letsencrypt/renewal-hooks/deploy/hatamoto-reload-proxy"
  [ "$(stat -c %a "$hook")" = 755 ] || fail "$p: hook mode"
  for d in var/www var/www/hatamoto-acme var/www/hatamoto-acme/.well-known var/www/hatamoto-acme/.well-known/acme-challenge; do
    [ "$(stat -c %a "$r/$d")" = 755 ] || fail "$p: $d mode $(stat -c %a "$r/$d"), the web server cannot read ACME challenges"
  done
  grep -qx "systemctl reload $svc" "$hook" || fail "$p: hook does not reload $svc"
  grep -qx "systemctl restart $svc" "$tmp/calls" || fail "$p: $svc not restarted"
  grep -qx 'systemctl restart hatamoto-api' "$tmp/calls" || fail "$p: api not restarted"
  nocaddy "$p auto" "$r"
  grep -q 'ssl_certificate' "$site" || [ "$p" = apache ] || fail "nginx: no tls block"
  if [ "$p" = nginx ]; then
    if [ -e "$r/etc/nginx/sites-enabled/default" ] || [ -L "$r/etc/nginx/sites-enabled/default" ]; then fail "nginx: default site still enabled"; fi
    [ -L "$r/etc/nginx/sites-enabled/hatamoto" ] || fail "nginx: site not enabled"
    grep -qx 'nginx -t -q' "$tmp/calls" || fail "nginx: config test"
  else
    grep -qx 'a2enmod -q ssl proxy proxy_http headers rewrite deflate' "$tmp/calls" || fail "apache: modules: $(grep a2enmod "$tmp/calls")"
    grep -qx 'a2dissite -q 000-default' "$tmp/calls" || fail "apache: default site"
    grep -qx 'a2ensite -q hatamoto' "$tmp/calls" || fail "apache: a2ensite"
    grep -qx 'apachectl configtest' "$tmp/calls" || fail "apache: config test"
  fi
  [ "$(cat "$r/etc/caddy/Caddyfile")" = "# package default" ] || fail "$p: Caddyfile changed"
  grep -qx "HATAMOTO_PROXY=$p" "$r/etc/default/hatamoto-install" || fail "$p: choice not saved"
  grep -qx "hatamoto: proxy: $p (change the domain later: install.sh set-domain HOST)" "$tmp/out" || fail "$p: proxy line"
  [ -f "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "$p: done marker"
  if [ "$p" = nginx ]; then
    [ ! -e "$r/etc/systemd/system/hatamoto-selfsigned-renew.timer" ] || fail "nginx: renewal timer without a self-signed pair"
  else
    [ -e "$r/etc/systemd/system/hatamoto-selfsigned-renew.timer" ] || fail "apache: no renewal timer for the _default pair"
    grep -qx 'systemctl enable --now hatamoto-selfsigned-renew.timer' "$tmp/calls" || fail "apache: renewal timer not enabled"
  fi
  pass "$p: auto TLS end to end"

  case "$p" in nginx) hd="$r/etc/nginx/hatamoto.d" ;; apache) hd="$r/etc/apache2/hatamoto.d" ;; esac
  [ "$(stat -c %a "$hd")" = 755 ] || fail "$p: hatamoto.d mode"
  [ -s "$hd/README" ] || fail "$p: hatamoto.d README missing"
  if [ -n "$(find "$hd" -name '*.conf')" ]; then fail "$p: the installer wrote a .conf into hatamoto.d"; fi
  if [ "$p" = nginx ]; then
    grep -qxF $'\tclient_max_body_size 406m;' "$site" || fail "nginx: body limit"
    grep -qxF $'\tssl_reject_handshake on;' "$site" || fail "nginx: catch-all reject"
    grep -qxF $'\t\tinclude /etc/nginx/hatamoto.d/*.conf;' "$site" || fail "nginx: include inside location /"
    [ ! -e "$r/etc/ssl/hatamoto/_default" ] || fail "nginx: _default certificate with ssl_reject_handshake"
    if grep -qF '[::]' "$site"; then fail "nginx: IPv6 listen without IPv6"; fi
    # IPv6 present
    r6="$(mkroot_proxy "px-v6-$p")"; mkdir -p "$r6/proc/net"
    echo '00000000000000000000000000000001 01 80 10 80       lo' > "$r6/proc/net/if_inet6"
    run_fb "$r6" HATAMOTO_PROXY=nginx || fail "nginx ipv6 run failed: $(cat "$tmp/err")"
    grep -qxF $'\tlisten [::]:443 ssl;' "$(pxsite nginx "$r6")" || fail "nginx: no IPv6 443 listen"
    grep -qxF $'\tlisten [::]:80 default_server;' "$(pxsite nginx "$r6")" || fail "nginx: no IPv6 80 listen"
    # nginx older than 1.19.4
    r6="$(mkroot_proxy "px-old-$p")"
    run_fb "$r6" HATAMOTO_PROXY=nginx FAKE_NGINX_VERSION=1.18.0 || fail "old nginx run failed: $(cat "$tmp/err")"
    [ -s "$r6/etc/ssl/hatamoto/_default/fullchain.pem" ] || fail "old nginx: no _default certificate"
    grep -qF '/etc/ssl/hatamoto/_default/fullchain.pem' "$(pxsite nginx "$r6")" || fail "old nginx: site lacks _default"
    if grep -q 'ssl_reject_handshake' "$(pxsite nginx "$r6")"; then fail "old nginx: ssl_reject_handshake"; fi
    [ -e "$r6/etc/systemd/system/hatamoto-selfsigned-renew.timer" ] || fail "old nginx: no renewal timer for the _default pair"
  else
    [ -s "$r/etc/ssl/hatamoto/_default/fullchain.pem" ] && [ -s "$r/etc/ssl/hatamoto/_default/privkey.pem" ] || fail "apache: _default pair missing"
    grep -qxF $'\tIncludeOptional /etc/apache2/hatamoto.d/*.conf' "$site" || fail "apache: include"
    grep -qxF $'\tServerName catch-all.invalid' "$site" || fail "apache: catch-all host"
    grep -qF '<LocationMatch "/\.(?!well-known(/|$))">' "$site" || fail "apache: dot path block"
  fi
  # An operator's README is not overwritten.
  printf 'mine\n' > "$hd/README"
  rm -f "$r/var/lib/hatamoto-install/firstboot.done"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_ADMIN_EMAIL=ops@example.com || fail "$p: rerun failed: $(cat "$tmp/err")"
  [ "$(cat "$hd/README")" = mine ] || fail "$p: README overwritten"
  pass "$p: override folder, limit, catch-all, IPv6 and old nginx"

  r="$(mkroot_proxy "px-nomail-$p")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p || fail "$p no-email run failed: $(cat "$tmp/err")"
  grep -q -- '--register-unsafely-without-email' "$tmp/calls" || fail "$p: no-email flag"
  pass "$p: certbot without an email"

  r="$(mkroot_proxy "px-int-$p")"; site="$(pxsite "$p" "$r")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_TLS=internal || fail "$p internal run failed: $(cat "$tmp/err")"
  grep -q '^openssl req' "$tmp/calls" || fail "$p: openssl not called"
  if grep -q '^certbot' "$tmp/calls"; then fail "$p: certbot with TLS internal"; fi
  [ "$(stat -c %a "$r/etc/ssl/hatamoto/$host/privkey.pem")" = 600 ] || fail "$p: key mode"
  grep -qF "/etc/ssl/hatamoto/$host/" "$site" || fail "$p: site lacks the self-signed path"
  grep -q -- '-fsSk' "$tmp/calls" || fail "$p: internal health check should skip verification"
  u="$r/etc/systemd/system/hatamoto-selfsigned-renew"
  grep -qx 'OnCalendar=daily' "$u.timer" || fail "$p: renewal timer schedule"
  grep -qx 'Persistent=true' "$u.timer" || fail "$p: renewal timer not persistent"
  grep -qx 'Type=oneshot' "$u.service" || fail "$p: renewal service type"
  for hd_line in UMask=0077 ProtectSystem=strict ReadWritePaths=-/etc/ssl/hatamoto ProtectHome=read-only PrivateTmp=yes NoNewPrivileges=yes; do
    grep -qx "$hd_line" "$u.service" || fail "$p: renewal service lacks $hd_line"
  done
  [ "$(stat -c %a "$r/usr/local/lib/hatamoto/selfsigned-renew.sh")" = 755 ] || fail "$p: renewal script mode"
  grep -qx 'systemctl enable --now hatamoto-selfsigned-renew.timer' "$tmp/calls" || fail "$p: renewal timer not enabled"
  pass "$p: internal TLS"

  r="$(mkroot_proxy "px-nons-$p")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_TLS=internal FAKE_NO_MOUNTNS=1 || fail "$p no-mountns run failed: $(cat "$tmp/err")"
  u="$r/etc/systemd/system/hatamoto-selfsigned-renew"
  grep -q '^unshare --mount true' "$tmp/calls" || fail "$p: no mount namespace probe"
  for hd_line in ProtectSystem ReadWritePaths ProtectHome PrivateTmp; do
    if grep -q "^$hd_line=" "$u.service"; then fail "$p: bare unit still has $hd_line"; fi
  done
  for hd_line in UMask=0077 NoNewPrivileges=yes; do
    grep -qx "$hd_line" "$u.service" || fail "$p: bare unit lacks $hd_line"
  done
  grep -q 'hatamoto: cert-renew: no mount namespaces on this host; running without ProtectSystem/PrivateTmp' "$tmp/out" || fail "$p: no log line: $(cat "$tmp/out")"
  pass "$p: no mount namespaces, no sandbox lines in the renewal unit"

  # unshare works but systemd's own sandbox is refused (unprivileged LXC): bare unit as well
  r="$(mkroot_proxy "px-nosbx-$p")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_TLS=internal FAKE_NO_SANDBOX=1 || fail "$p no-sandbox run failed: $(cat "$tmp/err")"
  u="$r/etc/systemd/system/hatamoto-selfsigned-renew"
  grep -q '^systemd-run .*-p ProtectSystem=strict' "$tmp/calls" || fail "$p: sandbox not probed with systemd-run"
  if grep -qE '^(ProtectSystem|ReadWritePaths|ProtectHome|PrivateTmp)=' "$u.service"; then fail "$p: sandbox lines kept after a refused probe"; fi
  grep -q 'cert-renew: no mount namespaces on this host' "$tmp/out" || fail "$p: no log line: $(cat "$tmp/out")"
  pass "$p: a refused systemd sandbox probe gives the bare renewal unit"

  # no system bus (no dbus): systemd-run cannot connect whatever the sandbox allows, so it is not asked
  r="$(mkroot_proxy "px-nobus-$p")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_TLS=internal FAKE_NO_SANDBOX=1 HATAMOTO_BUS_SOCKET="$tmp/no-bus" || fail "$p no-bus run failed: $(cat "$tmp/err")"
  u="$r/etc/systemd/system/hatamoto-selfsigned-renew"
  if grep -q '^systemd-run ' "$tmp/calls"; then fail "$p: systemd-run called without a system bus"; fi
  grep -qx 'ProtectSystem=strict' "$u.service" || fail "$p: sandbox dropped on a host without a system bus"
  pass "$p: a host without a system bus keeps the sandbox"

  r="$(mkroot_proxy "px-off-$p")"; site="$(pxsite "$p" "$r")"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_TLS=off || fail "$p off run failed: $(cat "$tmp/err")"
  if grep -qE '^(certbot|openssl)' "$tmp/calls"; then fail "$p: certificate tool with TLS off"; fi
  if grep -qE 'ssl_certificate|SSLEngine|443' "$site"; then fail "$p: TLS in a plain http site"; fi
  grep -qx "PUBLIC_BASE_URL=http://$host" "$r/opt/hatamoto/config/hatamoto.env" || fail "$p: http base url"
  [ ! -e "$r/etc/systemd/system/hatamoto-selfsigned-renew.timer" ] || fail "$p: renewal timer with TLS off"
  [ -d "$r/etc/$(case "$p" in nginx) echo nginx ;; apache) echo apache2 ;; esac)/hatamoto.d" ] || fail "$p: hatamoto.d missing with TLS off"
  pass "$p: TLS off"

  r="$(mkroot_proxy "px-cbfail-$p")"
  : > "$tmp/calls"
  if run_fb "$r" HATAMOTO_PROXY=$p FAKE_CERTBOT_FAIL=1; then fail "$p: a certbot failure was accepted"; fi
  grep -q 'certbot could not get a certificate for 203-0-113-7.sslip.io' "$tmp/err" || fail "$p: certbot message: $(cat "$tmp/err")"
  [ ! -e "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "$p: done marker after a certbot failure"
    site="$(pxsite "$p" "$r")"
  [ ! -e "$site" ] || fail "$p: plain-HTTP site left after a certbot failure"
  if [ -e "$r/etc/nginx/sites-enabled/hatamoto" ] || [ -L "$r/etc/nginx/sites-enabled/hatamoto" ]; then fail "$p: enabled link left"; fi
  [ "$p" != apache ] || [ "$(grep -c '^a2dissite -q hatamoto$' "$tmp/calls")" = 1 ] || fail "apache: site not disabled"
  [ "$(grep -n '^certbot' "$tmp/calls" | tail -n 1 | cut -d: -f1)" -lt "$(grep -n "^systemctl reload $svc" "$tmp/calls" | tail -n 1 | cut -d: -f1)" ] || fail "$p: no reload after the certbot failure"
  : > "$tmp/calls"
  run_fb "$r" HATAMOTO_PROXY=$p || fail "$p: rerun after a certbot failure: $(cat "$tmp/err")"
  grep -qF "/etc/letsencrypt/live/$host/" "$site" || fail "$p: rerun site lacks the certificate path"
  [ -f "$r/var/lib/hatamoto-install/firstboot.done" ] || fail "$p: rerun left no done marker"
  pass "$p: certbot failure dies, removes the plain-HTTP site, a rerun succeeds"

  r="$(mkroot_proxy "px-cbfail-stop-$p")"
  : > "$tmp/calls"
  if run_fb "$r" HATAMOTO_PROXY=$p FAKE_CERTBOT_FAIL=1 FAKE_UNSITE_RELOAD_FAIL=1; then fail "$p: a certbot failure was accepted (reload fails)"; fi
  grep -q 'certbot could not get a certificate' "$tmp/err" || fail "$p: certbot message with a failing reload: $(cat "$tmp/err")"
  grep -qx "systemctl stop $svc" "$tmp/calls" || fail "$p: proxy not stopped after the reload failed"
  [ "$(grep -n '^certbot' "$tmp/calls" | tail -n 1 | cut -d: -f1)" -lt "$(grep -nx "systemctl stop $svc" "$tmp/calls" | tail -n 1 | cut -d: -f1)" ] || fail "$p: proxy stopped before certbot ran"
  pass "$p: a failed reload after the certbot failure stops the proxy"

  r="$(mkroot_proxy "px-cbfail-orig-$p")"; site="$(pxsite "$p" "$r")"
  mkdir -p "$(dirname "$site")"; echo '# operator site' > "$site"
  : > "$tmp/calls"
  if run_fb "$r" HATAMOTO_PROXY=$p FAKE_CERTBOT_FAIL=1; then fail "$p: a certbot failure was accepted (orig)"; fi
  if [ -e "$r/etc/nginx/sites-enabled/hatamoto" ] || [ -L "$r/etc/nginx/sites-enabled/hatamoto" ]; then fail "$p: the restored operator site is enabled"; fi
  [ "$p" != apache ] || grep -qx 'a2dissite -q hatamoto' "$tmp/calls" || fail "apache: the restored operator site is not disabled"
  grep -q 'but disabled' "$tmp/err" || fail "$p: no warning about the disabled site: $(cat "$tmp/err")"
  [ "$(cat "$site")" = '# operator site' ] || fail "$p: operator site not restored: $(cat "$site")"
  [ ! -e "$site.orig" ] || fail "$p: .orig left"
  pass "$p: certbot failure restores the operator's site file"

  r="$(mkroot_proxy "px-cfgfail-$p")"
  : > "$tmp/calls"
  if [ "$p" = nginx ]; then flag=FAKE_NGINX_FAIL=1; else flag=FAKE_APACHE_FAIL=1; fi
  if run_fb "$r" HATAMOTO_PROXY=$p HATAMOTO_TLS=off "$flag"; then fail "$p: a rejected site file was accepted"; fi
  grep -q "$svc rejected the site file" "$tmp/err" || fail "$p: config message: $(cat "$tmp/err")"
  if grep -q '^systemctl restart hatamoto-api' "$tmp/calls"; then fail "$p: api restarted after a rejected site file"; fi
  pass "$p: config test failure dies before the api"

  r="$(mkroot_proxy "px-noans-$p")"
  if run_fb "$r" HATAMOTO_PROXY=$p FAKE_PROXY_FAIL=1; then fail "$p: a missing answer was accepted"; fi
  grep -q "no answer through $p" "$tmp/err" || fail "$p: no-answer message: $(cat "$tmp/err")"
  pass "$p: no answer through the proxy fails"

  # resume with only the saved inputs, as the unit starts it
  r="$(mkroot_proxy "px-resume-$p")"
  mkdir -p "$r/etc/default"; printf 'HATAMOTO_PROXY=%s\n' "$p" > "$r/etc/default/hatamoto-install"
  : > "$tmp/calls"
  run_fb "$r" || fail "$p: resume from the saved choice failed: $(cat "$tmp/err")"
  [ -f "$(pxsite "$p" "$r")" ] || fail "$p: saved choice ignored"
  nocaddy "$p resume" "$r"
  other=nginx; [ "$p" = nginx ] && other=apache
  rm -f "$r/var/lib/hatamoto-install/firstboot.done"
  if run_fb "$r" HATAMOTO_PROXY=$other; then fail "$p: an explicit mismatch was accepted"; fi
  grep -q "set up for $p" "$tmp/err" || fail "$p: mismatch message: $(cat "$tmp/err")"
  pass "$p: saved choice resumes, a mismatch dies"

  r="$(mkroot_proxy "px-nobin-$p")"
  bincmd=nginx; [ "$p" = nginx ] || bincmd=apachectl
  if run_fb "$r" HATAMOTO_PROXY=$p PATH="$tmp/bin2:$PATH"; then fail "$p: ran without $bincmd"; fi
  grep -q "HATAMOTO_PROXY=$p but .* is not installed" "$tmp/err" || fail "$p: missing binary message: $(cat "$tmp/err")"
  pass "$p: missing binary refused"
done
r="$(mkroot badproxy)"
if run_fb "$r" HATAMOTO_PROXY=haproxy; then fail "unknown proxy accepted"; fi
grep -q 'HATAMOTO_PROXY must be caddy, nginx or apache' "$tmp/err" || fail "unknown proxy message"
pass "unknown proxy refused"

echo "ok: test-firstboot"
