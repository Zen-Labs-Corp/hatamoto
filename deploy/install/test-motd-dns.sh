#!/usr/bin/env bash
# test-motd-dns.sh - install_motd and install_dns_switch against fake commands and a fixture root.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok: $*"; }

bash "$here/build-install.sh" --out "$tmp/asm" >/dev/null
fb="$tmp/asm/firstboot.sh"

bin="$tmp/bin"; mkdir -p "$bin"
mk() { cat > "$bin/$1"; chmod +x "$bin/$1"; }
mk sudo <<'F'
#!/bin/sh
[ "$1" != -n ] || shift
[ "$1" != -u ] || shift 2
exec "$@"
F
mk psql <<'F'
#!/bin/sh
echo "${FAKE_OWNERS:-0}"
F
mk unshare <<'F'
#!/bin/sh
echo "unshare $*" >> "$CALLS"
[ -z "${FAKE_NO_MOUNTNS:-}" ] || exit 1
F
mk systemd-run <<'F'
#!/bin/sh
echo "systemd-run $*" >> "$CALLS"
[ -z "${FAKE_NO_SANDBOX:-}" ] || exit 1
F
mk systemctl <<'F'
#!/bin/sh
echo "systemctl $*" >> "$CALLS"
F
mk curl <<'F'
#!/bin/sh
echo ok
F
mk getent <<'F'
#!/bin/sh
[ -n "${FAKE_DNS_IP:-}" ] || exit 2
printf '%s STREAM %s\n' "$FAKE_DNS_IP" "$2"
F
mk install <<'F'
#!/bin/sh
dirs=0; mode=""; args=""
while [ $# -gt 0 ]; do
  case "$1" in -d) dirs=1 ;; -m) mode="$2"; shift ;; -o | -g) shift ;; *) args="$args $1" ;; esac
  shift
done
set -- $args
if [ "$dirs" = 1 ]; then mkdir -p "$@"; [ -z "$mode" ] || chmod "$mode" "$@"; else cp "$1" "$2"; [ -z "$mode" ] || chmod "$mode" "$2"; fi
F
cat > "$tmp/hatamoto.fake" <<'F'
#!/bin/sh
echo "$PUBLIC_BASE_URL/k7qm-x2rf-9tdc"
F

mkroot() {
  local r="$tmp/$1"
  mkdir -p "$r/opt/hatamoto/bin" "$r/opt/hatamoto/config" "$r/etc/caddy" "$r/usr/local/lib/hatamoto" "$r/var/lib/hatamoto-install"
  cp "$tmp/hatamoto.fake" "$r/opt/hatamoto/bin/hatamoto"; chmod +x "$r/opt/hatamoto/bin/hatamoto"
  cp "$fb" "$r/usr/local/lib/hatamoto/firstboot.sh"
  printf 'DATABASE_URL=postgres://hatamoto:pw@127.0.0.1/hatamoto\nPUBLIC_BASE_URL=https://203-0-113-7.sslip.io\nHATAMOTO_SETUP_CODE=K7M2-RT9P-QW4X\n' > "$r/opt/hatamoto/config/hatamoto.env"
  chmod 0640 "$r/opt/hatamoto/config/hatamoto.env"
  echo "https://203-0-113-7.sslip.io/k7qm-x2rf-9tdc" > "$r/var/lib/hatamoto-install/link"
  echo "$r"
}
envrun() { local r="$1"; shift; env PATH="$bin:$PATH" CALLS="$tmp/calls" HATAMOTO_INSTALL_ROOT="$r" HATAMOTO_FIRSTBOOT_POLL=0 HATAMOTO_SYSTEMD_DIR="$tmp" "$@"; }
setup() { # setup ROOT PENDING_DOMAIN
  # shellcheck disable=SC2016 # the single-quoted script expands in the child shell
  envrun "$1" HATAMOTO_INSTALL_SOURCE_ONLY=1 sh -c '. "$1"; FB_PENDING_DOMAIN="$2"; FB_IP=203.0.113.7; install_motd; install_dns_switch' _ "$fb" "$2"
}

# --- MOTD
r="$(mkroot motd)"; : > "$tmp/calls"
setup "$r" "" >/dev/null 2>&1 || fail "setup failed"
m="$r/etc/update-motd.d/99-hatamoto"
{ [ -x "$m" ] && [ "$(stat -c %a "$m")" = 755 ] && [ "$(head -n1 "$m")" = '#!/bin/sh' ]; } || fail "motd file"
out="$(envrun "$r" FAKE_OWNERS=0 sh "$m")"
grep -q 'Setup code: K7M2-RT9P-QW4X' <<<"$out" || fail "no code: $out"
grep -q '/k7qm-x2rf-9tdc/setup#code=K7M2-RT9P-QW4X' <<<"$out" || fail "no link"
grep -q 'Updates:    automatic (stable channel)' <<<"$out" || fail "no updates line"
if grep -q 'Domain:' <<<"$out"; then fail "domain line without pending"; fi
pass "motd shows code and link while no owner exists"
[ -z "$(envrun "$r" FAKE_OWNERS=1 sh "$m")" ] || fail "motd not silent once the owner exists"
pass "motd silent once the owner exists"
{ [ ! -e "$r/etc/systemd/system/hatamoto-dns-switch.timer" ]; } || fail "timer without a pending domain"

# --- pending domain
r="$(mkroot pend)"; : > "$tmp/calls"
setup "$r" example.com >/dev/null 2>&1 || fail "pending setup failed"
out="$(envrun "$r" FAKE_OWNERS=0 sh "$r/etc/update-motd.d/99-hatamoto")"
grep -q 'Domain:     example.com (waiting for DNS -> 203.0.113.7;' <<<"$out" || fail "pending line: $out"
t="$r/etc/systemd/system/hatamoto-dns-switch"
{ grep -q 'OnUnitActiveSec=5min' "$t.timer" && grep -q 'Type=oneshot' "$t.service"; } || fail "timer or service text"
if grep -q '%h' "$t.service" "$t.timer"; then fail "%h in units"; fi
grep -qx 'systemctl enable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "timer not enabled"
pass "pending domain: line shown, timer installed"

sw() { envrun "$r" "$@" sh "$r/usr/local/lib/hatamoto/dns-switch.sh"; }
envf="$r/opt/hatamoto/config/hatamoto.env"
cp "$envf" "$tmp/env.before"; cp "$r/etc/caddy/Caddyfile" "$tmp/cf" 2>/dev/null || true
: > "$tmp/calls"
sw FAKE_DNS_IP=198.51.100.9 >"$tmp/o" 2>&1 || fail "mismatch run failed"
cmp -s "$envf" "$tmp/env.before" || fail "env changed on mismatch"
[ ! -e "$r/etc/caddy/Caddyfile" ] || fail "caddyfile written on mismatch"
if grep -q 'restart hatamoto-api' "$tmp/calls"; then fail "restart on mismatch"; fi
pass "dns mismatch changes nothing"

: > "$tmp/calls"
sw FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "match run failed: $(cat "$tmp/o")"
grep -qx 'PUBLIC_BASE_URL=https://example.com' "$envf" || fail "env not switched"
grep -qx 'HATAMOTO_SETUP_CODE=K7M2-RT9P-QW4X' "$envf" || fail "env lost lines"
[ "$(stat -c %a "$envf")" = 640 ] || fail "env perms $(stat -c %a "$envf")"
grep -qx 'example.com {' "$r/etc/caddy/Caddyfile" || fail "caddyfile not switched"
[ "$(grep -c 'encode zstd gzip' "$r/etc/caddy/Caddyfile")" = 1 ] || fail "dns-switch encode"
{ grep -qx 'systemctl restart hatamoto-api' "$tmp/calls" && grep -qx 'systemctl reload caddy' "$tmp/calls"; } || fail "services not cycled"
grep -qx 'systemctl disable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "timer not disabled"
[ "$(cat "$r/var/lib/hatamoto-install/link")" = "https://example.com/k7qm-x2rf-9tdc" ] || fail "link not refreshed"
[ "$(stat -c %a "$r/var/lib/hatamoto-install/link")" = 600 ] || fail "link perms"
if grep -q 'K7M2' "$tmp/o"; then fail "code printed by the timer script"; fi
[ ! -e "$r/var/lib/hatamoto-install/dns-certbot-backoff" ] || fail "backoff state on a Caddy box"
if grep -q '^certbot' "$tmp/calls"; then fail "certbot on a Caddy box"; fi
pass "dns match switches env, Caddyfile, link; disables timer; keeps perms; no code in output"

h="$(sha256sum "$envf" "$r/etc/caddy/Caddyfile" | sha256sum)"
: > "$tmp/calls"
sw FAKE_DNS_IP=203.0.113.7 >/dev/null 2>&1 || fail "rerun failed"
[ "$h" = "$(sha256sum "$envf" "$r/etc/caddy/Caddyfile" | sha256sum)" ] || fail "rerun changed files"
if grep -q 'restart hatamoto-api' "$tmp/calls"; then fail "rerun restarted"; fi
pass "rerun idempotent"

# --- invalid domain
r="$(mkroot bad)"
if setup "$r" -evil.example.com >/dev/null 2>"$tmp/err"; then fail "bad domain accepted"; fi
grep -q 'not a valid host name' "$tmp/err" || fail "message"
{ [ ! -e "$r/etc/systemd/system/hatamoto-dns-switch.timer" ]; } || fail "timer for bad domain"
pass "invalid domain rejected"

# --- resolved domain removes a stale timer
r="$(mkroot stale)"; setup "$r" example.com >/dev/null 2>&1; setup "$r" "" >/dev/null 2>&1
{ [ ! -e "$r/etc/systemd/system/hatamoto-dns-switch.timer" ] && [ ! -e "$r/var/lib/hatamoto-install/dns-pending" ]; } || fail "stale timer kept"
pass "no pending domain removes the timer"

# --- setup code clean-up
r="$(mkroot clean)"; : > "$tmp/calls"
# shellcheck disable=SC2016 # the single-quoted script expands in the child shell
envrun "$r" HATAMOTO_INSTALL_SOURCE_ONLY=1 sh -c '. "$1"; install_setupcode_clean' _ "$fb" >/dev/null 2>&1 || fail "clean setup failed"
c="$r/etc/systemd/system/hatamoto-setupcode-clean"
{ grep -q 'OnUnitActiveSec=5min' "$c.timer" && grep -q 'Type=oneshot' "$c.service" && [ -x "$r/usr/local/lib/hatamoto/setupcode-clean.sh" ]; } || fail "clean units or script missing"
grep -qx 'systemctl enable --now hatamoto-setupcode-clean.timer' "$tmp/calls" || fail "clean timer not enabled"
envf="$r/opt/hatamoto/config/hatamoto.env"
printf 'ONLY=after\n' >> "$envf"
cl() { envrun "$r" "$@" sh "$r/usr/local/lib/hatamoto/setupcode-clean.sh"; }
cp "$envf" "$tmp/env.before"; : > "$tmp/calls"
cl FAKE_OWNERS=0 >"$tmp/o" 2>&1 || fail "no-owner run failed"
cmp -s "$envf" "$tmp/env.before" || fail "env changed with no owner"
if grep -q 'disable' "$tmp/calls"; then fail "timer disabled with no owner"; fi
pass "no owner yet: the setup code stays"
cl FAKE_OWNERS=1 >"$tmp/o" 2>&1 || fail "owner run failed: $(cat "$tmp/o")"
if grep -q 'SETUP_CODE' "$envf"; then fail "setup code kept"; fi
grep -v '^HATAMOTO_SETUP_CODE=' "$tmp/env.before" | cmp -s - "$envf" || fail "other lines changed"
[ "$(stat -c %a "$envf")" = 640 ] || fail "env perms $(stat -c %a "$envf")"
[ "$(find "$(dirname "$envf")" -mindepth 1 -maxdepth 1 | wc -l)" = 1 ] || fail "temp file left behind"
grep -qx 'systemctl disable --now hatamoto-setupcode-clean.timer' "$tmp/calls" || fail "timer not disabled"
if grep -q 'K7M2' "$tmp/o"; then fail "code printed by the clean-up script"; fi
pass "owner exists: only the setup code line is removed, mode kept, timer disabled, nothing printed"
h="$(sha256sum "$envf")"; : > "$tmp/calls"
cl FAKE_OWNERS=1 >/dev/null 2>&1 || fail "rerun failed"
[ "$h" = "$(sha256sum "$envf")" ] || fail "rerun changed the env file"
if grep -q 'restart' "$tmp/calls"; then fail "rerun restarted something"; fi
pass "rerun is a no-op"

# --- both scripts edit one env file: they take turns under the shared lock
r="$(mkroot race)"; setup "$r" example.com >/dev/null 2>&1
# shellcheck disable=SC2016 # the single-quoted script expands in the child shell
envrun "$r" HATAMOTO_INSTALL_SOURCE_ONLY=1 sh -c '. "$1"; install_setupcode_clean' _ "$fb" >/dev/null 2>&1 || fail "clean setup failed"
envf="$r/opt/hatamoto/config/hatamoto.env"
mkdir -p "$r/run"; mkfifo "$tmp/release"
( flock 9; timeout 10 cat "$tmp/release" >/dev/null ) 9> "$r/run/hatamoto-env.lock" &
holder=$!
sleep 0.3
cl() { envrun "$r" "$@" sh "$r/usr/local/lib/hatamoto/setupcode-clean.sh"; }
cp "$envf" "$tmp/env.before"
sw FAKE_DNS_IP=203.0.113.7 >"$tmp/o1" 2>&1 & p1=$!
cl FAKE_OWNERS=1 >"$tmp/o2" 2>&1 & p2=$!
sleep 0.5
cmp -s "$envf" "$tmp/env.before" || fail "env edited while the lock was held"
echo go > "$tmp/release"
wait "$p1" "$p2" "$holder" || fail "a script failed: $(cat "$tmp/o1" "$tmp/o2")"
grep -qx 'PUBLIC_BASE_URL=https://example.com' "$envf" || fail "dns edit lost"
if grep -q SETUP_CODE "$envf"; then fail "clean edit lost: $(cat "$tmp/o1" "$tmp/o2"; sed "s/=.*//" "$envf")"; fi
[ "$(stat -c %a "$envf")" = 640 ] || fail "env perms"
[ "$(find "$r/opt/hatamoto/config" -mindepth 1 -maxdepth 1 | wc -l)" = 1 ] || fail "temp file left: $(find "$r/opt/hatamoto/config" -mindepth 1 -maxdepth 1)"
pass "env edits are serialised, both applied, no temp left"

# --- set-domain
sd_root() { # sd_root NAME [CADDYFILE_TEXT]
  local d; d="$(mkroot "$1")"
  : > "$d/var/lib/hatamoto-install/firstboot.done"
  printf '%s' "${2:-}" > "$d/etc/caddy/Caddyfile"
  echo "$d"
}
sdrun() { local d="$1"; shift; envrun "$d" HATAMOTO_PUBLIC_IP=203.0.113.7 "$@" sh "$d/usr/local/lib/hatamoto/firstboot.sh" set-domain "${SD_ARGS[@]}"; }
auto_cf=$'# Written by the Hatamoto installer.\n{\n\temail ops@example.com\n}\n203-0-113-7.sslip.io {\n\tencode zstd gzip\n\treverse_proxy 127.0.0.1:8090\n}\n'

# DNS ok: env, both site blocks, restart, ready wait, link, no pending, timer off
r="$(sd_root sdok "$auto_cf")"; setup "$r" example.com >/dev/null 2>&1
rm -f "$r/etc/caddy/Caddyfile"; printf '%s' "$auto_cf" > "$r/etc/caddy/Caddyfile"
: > "$tmp/calls"
SD_ARGS=(Cms.Example.com --email you@example.com)
sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "set-domain failed: $(cat "$tmp/o")"
envf="$r/opt/hatamoto/config/hatamoto.env"
grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$envf" || fail "set-domain env"
grep -qx 'HATAMOTO_SETUP_CODE=K7M2-RT9P-QW4X' "$envf" || fail "set-domain env lost lines"
cfx="$r/etc/caddy/Caddyfile"
grep -qx 'cms.example.com {' "$cfx" || fail "new host block"
grep -qx '203-0-113-7.sslip.io {' "$cfx" || fail "old host block"
grep -qxP '\tencode zstd gzip' "$cfx" || fail "set-domain encode"
[ "$(grep -c 'encode zstd gzip' "$cfx")" = 1 ] || fail "set-domain encode count"
grep -qxP '\tredir https://cms.example.com\{uri\} permanent' "$cfx" || fail "redirect"
grep -qxP '\temail you@example.com' "$cfx" || fail "email flag ignored"
{ grep -qx 'systemctl restart hatamoto-api' "$tmp/calls" && grep -qx 'systemctl reload caddy' "$tmp/calls"; } || fail "set-domain services"
grep -qx 'systemctl disable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "set-domain timer not disabled"
[ ! -e "$r/var/lib/hatamoto-install/dns-pending" ] || fail "pending kept"
[ "$(cat "$r/var/lib/hatamoto-install/link")" = "https://cms.example.com/k7qm-x2rf-9tdc" ] || fail "set-domain link"
grep -q 'Admin: https://cms.example.com/k7qm-x2rf-9tdc' "$tmp/o" || fail "admin link not printed"
if grep -q 'K7M2' "$tmp/o"; then fail "set-domain printed the setup code"; fi
for f in "$r"/etc/caddy/*; do
  [ "${f##*/}" = Caddyfile ] || fail "caddy temp left: ${f##*/}"
done
pass "set-domain with DNS ok rewrites env and Caddyfile, keeps the old host as a redirect"

# same host again: no-op
h="$(sha256sum "$envf" "$cfx" | sha256sum)"; : > "$tmp/calls"
SD_ARGS=(cms.example.com)
sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "same-host run failed"
[ "$h" = "$(sha256sum "$envf" "$cfx" | sha256sum)" ] || fail "same host changed files"
if grep -q restart "$tmp/calls"; then fail "same host restarted"; fi
pass "set-domain with the current host is a no-op"

# a second domain replaces the old host
SD_ARGS=(www.example.com)
sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "second set-domain failed: $(cat "$tmp/o")"
grep -qx 'cms.example.com {' "$cfx" || fail "previous host not the redirect"
if grep -q 'sslip.io' "$cfx"; then fail "two old hosts kept"; fi
grep -qx 'PUBLIC_BASE_URL=https://www.example.com' "$envf" || fail "second env"
pass "set-domain keeps only the last old host"

# DNS not ok: nothing rewritten, pending + timer
r="$(sd_root sdwait "$auto_cf")"; : > "$tmp/calls"
cp "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before"; cp "$r/etc/caddy/Caddyfile" "$tmp/cf.before"
SD_ARGS=(cms.example.com --email you@example.com)
sdrun "$r" FAKE_DNS_IP=198.51.100.9 >"$tmp/o" 2>&1 || fail "waiting set-domain failed: $(cat "$tmp/o")"
cmp -s "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before" || fail "env changed while waiting"
cmp -s "$r/etc/caddy/Caddyfile" "$tmp/cf.before" || fail "Caddyfile changed while waiting"
[ "$(cat "$r/var/lib/hatamoto-install/dns-pending")" = "cms.example.com 203.0.113.7 auto you@example.com" ] || fail "pending: $(cat "$r/var/lib/hatamoto-install/dns-pending")"
grep -qx 'systemctl enable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "timer not enabled"
if grep -q 'restart hatamoto-api' "$tmp/calls"; then fail "restart while waiting"; fi
grep -q 'waiting for DNS -> 203.0.113.7' "$tmp/o" || fail "no waiting message: $(cat "$tmp/o")"
[ -x "$r/usr/local/lib/hatamoto/dns-switch.sh" ] || fail "dns-switch.sh not refreshed"
pass "set-domain with DNS not ready queues the switch and changes nothing else"

# the queued switch then moves the site and keeps the redirect
: > "$tmp/calls"
sw FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "queued switch failed: $(cat "$tmp/o")"
grep -qx 'cms.example.com {' "$r/etc/caddy/Caddyfile" || fail "queued switch Caddyfile"
grep -qx '203-0-113-7.sslip.io {' "$r/etc/caddy/Caddyfile" || fail "queued switch redirect"
pass "the DNS-switch timer script keeps the old host as a redirect"

# TLS mode derived from the Caddyfile, and from the saved inputs
r="$(sd_root sdint $'203-0-113-7.sslip.io {\n\ttls internal\n\tencode zstd gzip\n\treverse_proxy 127.0.0.1:8090\n}\n')"
SD_ARGS=(cms.example.com)
sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "internal set-domain failed: $(cat "$tmp/o")"
grep -qxP '\ttls internal' "$r/etc/caddy/Caddyfile" || fail "tls internal lost"
grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$r/opt/hatamoto/config/hatamoto.env" || fail "internal base url"
r="$(sd_root sdoff $'http://203-0-113-7.sslip.io {\n\tencode zstd gzip\n\treverse_proxy 127.0.0.1:8090\n}\n')"
sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "off set-domain failed"
grep -qx 'http://cms.example.com {' "$r/etc/caddy/Caddyfile" || fail "tls off lost"
grep -qx 'PUBLIC_BASE_URL=http://cms.example.com' "$r/opt/hatamoto/config/hatamoto.env" || fail "off base url"
r="$(sd_root sdsaved "$auto_cf")"; mkdir -p "$r/etc/default"; printf 'HATAMOTO_TLS=off\nHATAMOTO_ADMIN_EMAIL=saved@example.com\n' > "$r/etc/default/hatamoto-install"
sdrun "$r" FAKE_DNS_IP=198.51.100.9 >"$tmp/o" 2>&1 || fail "saved-input set-domain failed"
[ "$(cat "$r/var/lib/hatamoto-install/dns-pending")" = "cms.example.com 203.0.113.7 off saved@example.com" ] || fail "saved inputs not used"
pass "set-domain derives TLS mode and email from saved inputs or the Caddyfile"

# bad arguments
r="$(sd_root sdbad "$auto_cf")"; cp "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before"
for bad in "-evil.example.com" "a b" "cms.example.com --email" "cms.example.com --email no-at" "cms.example.com --bogus" ""; do
  # shellcheck disable=SC2206 # intentional word splitting of the case string
  SD_ARGS=($bad)
  if sdrun "$r" FAKE_DNS_IP=203.0.113.7 >/dev/null 2>&1; then fail "accepted: $bad"; fi
done
cmp -s "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before" || fail "env changed by a refused call"
r="$(mkroot nodone)"; SD_ARGS=(cms.example.com)
if sdrun "$r" FAKE_DNS_IP=203.0.113.7 >/dev/null 2>&1; then fail "set-domain before first boot accepted"; fi
pass "set-domain refuses bad host, bad email, missing value and an unfinished install"

# a failed caddy reload restores the Caddyfile
r="$(sd_root sdrb "$auto_cf")"; cp "$r/etc/caddy/Caddyfile" "$tmp/cf.before"
mk systemctl <<'F'
#!/bin/sh
echo "systemctl $*" >> "$CALLS"
case "$*" in *caddy*) [ -z "${FAKE_CADDY_FAIL:-}" ] || exit 1 ;; esac
F
SD_ARGS=(cms.example.com)
cp "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before"
if sdrun "$r" FAKE_DNS_IP=203.0.113.7 FAKE_CADDY_FAIL=1 >"$tmp/o" 2>&1; then fail "caddy failure not reported"; fi
cmp -s "$r/etc/caddy/Caddyfile" "$tmp/cf.before" || fail "Caddyfile not restored"
pass "a Caddyfile caddy rejects is rolled back"

# the failure left env and Caddyfile untouched, so a second run with a working caddy switches
cmp -s "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before" || fail "env not restored after caddy failure"
grep -q 'previous Caddyfile and PUBLIC_BASE_URL' "$tmp/o" || fail "rollback message: $(cat "$tmp/o")"
sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "retry failed: $(cat "$tmp/o")"
grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$r/opt/hatamoto/config/hatamoto.env" || fail "retry did not switch env"
grep -qx 'cms.example.com {' "$r/etc/caddy/Caddyfile" || fail "retry did not switch Caddyfile"
pass "a failed caddy reload leaves env and Caddyfile as they were; the retry switches"

# --- install.sh set-domain: core pre-check, refreshed on-box script, forwarded arguments
isd="$tmp/asm/install.sh"
floor="$(cat "$here/MIN_CORE_VERSION")"
isd_root() { # isd_root NAME CORE_VERSION_OUTPUT
  local d; d="$(sd_root "$1" "$auto_cf")"
  # shellcheck disable=SC2016 # the single-quoted script expands in the stub, not here
  printf '#!/bin/sh\ncase "$1" in version) echo "%s" ;; *) echo "$PUBLIC_BASE_URL/k7qm-x2rf-9tdc" ;; esac\n' "$2" > "$d/opt/hatamoto/bin/hatamoto"
  echo "$d"
}
isdrun() { local d="$1"; shift; envrun "$d" HATAMOTO_PUBLIC_IP=203.0.113.7 FAKE_DNS_IP=203.0.113.7 sh "$isd" set-domain "$@"; }

r="$(isd_root isdold "hatamoto v0.9.0 (abc)")"; cp "$r/etc/caddy/Caddyfile" "$tmp/cf.before"
echo stale > "$r/usr/local/lib/hatamoto/firstboot.sh"
if isdrun "$r" cms.example.com >"$tmp/o" 2>&1; then fail "core below the floor accepted"; fi
grep -q "older than $floor" "$tmp/o" || fail "old core message: $(cat "$tmp/o")"
grep -q 'update Hatamoto first' "$tmp/o" || fail "old core hint"
cmp -s "$r/etc/caddy/Caddyfile" "$tmp/cf.before" || fail "Caddyfile changed for an old core"
[ "$(cat "$r/usr/local/lib/hatamoto/firstboot.sh")" = stale ] || fail "on-box script refreshed for an old core"

r="$(isd_root isdok "hatamoto $floor (abc)")"; : > "$tmp/calls"
echo stale > "$r/usr/local/lib/hatamoto/firstboot.sh"
isdrun "$r" Cms.Example.com --email you@example.com >"$tmp/o" 2>&1 || fail "install.sh set-domain failed: $(cat "$tmp/o")"
cmp -s "$r/usr/local/lib/hatamoto/firstboot.sh" "$fb" || fail "on-box firstboot.sh not refreshed"
grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$r/opt/hatamoto/config/hatamoto.env" || fail "arguments not forwarded"
grep -qxP '\temail you@example.com' "$r/etc/caddy/Caddyfile" || fail "--email not forwarded"

r="$(isd_root isdunk "dev build")"
isdrun "$r" cms.example.com >"$tmp/o" 2>&1 || fail "unparseable core version refused: $(cat "$tmp/o")"
r="$(isd_root isdnone "hatamoto $floor")"; rm -f "$r/opt/hatamoto/bin/hatamoto"
if isdrun "$r" cms.example.com >/dev/null 2>&1; then fail "set-domain without a binary accepted"; fi
if isdrun "$r" >/dev/null 2>&1; then fail "set-domain without a host accepted"; fi
pass "install.sh set-domain refuses an old core, refreshes the on-box scripts and forwards arguments"

# --- nginx and Apache (HATAMOTO_PROXY): set-domain, the DNS-switch timer, rollback
mk nginx <<'F'
#!/bin/sh
case "$1" in -v) echo "nginx version: nginx/${FAKE_NGINX_VERSION:-1.24.0}" >&2; exit 0 ;; esac
echo "nginx $*" >> "$CALLS"
[ -z "${FAKE_NGINX_FAIL:-}" ] || { echo "nginx: [emerg] boom" >&2; exit 1; }
F
mk apachectl <<'F'
#!/bin/sh
echo "apachectl $*" >> "$CALLS"
[ -z "${FAKE_APACHE_FAIL:-}" ] || { echo "AH00526: boom" >&2; exit 1; }
F
mk certbot <<'F'
#!/bin/sh
echo "certbot $*" >> "$CALLS"
[ -z "${FAKE_CERTBOT_FAIL:-}" ] || { echo "certbot: boom" >&2; exit 1; }
host=""
while [ $# -gt 0 ]; do case "$1" in -d) host="$2"; shift ;; esac; shift; done
mkdir -p "$HATAMOTO_INSTALL_ROOT/etc/letsencrypt/live/$host"
echo pem > "$HATAMOTO_INSTALL_ROOT/etc/letsencrypt/live/$host/fullchain.pem"
echo pem > "$HATAMOTO_INSTALL_ROOT/etc/letsencrypt/live/$host/privkey.pem"
F
mk openssl <<'F'
#!/bin/sh
echo "openssl $*" >> "$CALLS"
case "$1" in x509) [ -z "${FAKE_CERT_EXPIRING:-}" ] || exit 1; exit 0 ;; esac
while [ $# -gt 0 ]; do case "$1" in -keyout | -out) echo pem > "$2"; shift ;; esac; shift; done
F
mk systemctl <<'F'
#!/bin/sh
echo "systemctl $*" >> "$CALLS"
case "$*" in *caddy*) [ -z "${FAKE_CADDY_FAIL:-}" ] || exit 1 ;; esac
[ "$*" != daemon-reload ] || [ -z "${FAKE_DAEMON_RELOAD_FAIL:-}" ] || exit 1
[ "$*" != "restart hatamoto-api" ] || [ -z "${FAKE_API_FAIL:-}" ] || exit 1
F

# date: `-u +%s` answers FAKE_NOW when set; everything else is the real date.
realdate="$(command -v date)"
mk date <<F
#!/bin/sh
if [ -n "\${FAKE_NOW:-}" ] && [ "\$*" = "-u +%s" ]; then echo "\$FAKE_NOW"; exit 0; fi
exec $realdate "\$@"
F

# mvbin: mv wrapper that logs when MV_WATCH is absent after a move (and refuses --exchange on
# MV_NO_EXCHANGE), an exch stand-in for the rename syscall, and a python3 that FAKE_NO_PY disables.
mvbin="$tmp/mvbin"; mkdir -p "$mvbin"
realmv="$(command -v mv)"; realpy="$(command -v python3 || true)"
cat > "$mvbin/mv" <<F
#!/bin/sh
if [ -n "\${MV_NO_EXCHANGE:-}" ]; then for a in "\$@"; do [ "\$a" != --exchange ] || exit 1; done; fi
$realmv "\$@" || exit \$?
if [ -n "\${MV_WATCH:-}" ] && [ ! -e "\$MV_WATCH" ] && [ ! -L "\$MV_WATCH" ]; then echo "MISSING after mv \$*" >> "\$CALLS"; fi
F
cat > "$mvbin/exch" <<F
#!/bin/sh
echo "exch \$*" >> "\$CALLS"
[ -z "\${FAKE_NO_EXCH:-}" ] || exit 1
[ "\$1" != -- ] || shift
$realmv "\$1" "\$1.swap" && $realmv "\$2" "\$1" && $realmv "\$1.swap" "\$2"
F
cat > "$mvbin/python3" <<F
#!/bin/sh
[ -z "\${FAKE_NO_PY:-}" ] || exit 1
exec "$realpy" "\$@"
F
chmod +x "$mvbin"/*

# The exchange primitives for real, with no stand-in: the plain PATH uses whichever of exch,
# mv --exchange or python3 this host has; the second run leaves python3 only. A host or filesystem
# without RENAME_EXCHANGE gives no swap, which is a skip, not a failure.
xdir="$tmp/xchg"
for xmode in "plain:" "python3 only:PATH=$mvbin:$bin:$PATH FAKE_NO_EXCH=1 MV_NO_EXCHANGE=1"; do
  rm -rf "$xdir"; mkdir -p "$xdir/folder" "$xdir/target"; echo f > "$xdir/folder/id"; echo t > "$xdir/target/id"; ln -s target "$xdir/link"
  # shellcheck disable=SC2086,SC2016 # the mode holds env assignments; the script expands in the child shell
  if envrun "$tmp" HATAMOTO_INSTALL_SOURCE_ONLY=1 ${xmode#*:} sh -c '. "$1"; fb_rename_exchange "$2" "$3"' _ "$fb" "$xdir/folder" "$xdir/link" >/dev/null 2>&1; then
    { [ -L "$xdir/folder" ] && [ -d "$xdir/link" ] && [ ! -L "$xdir/link" ] && [ "$(cat "$xdir/folder/id")" = t ] && [ "$(cat "$xdir/link/id")" = f ]; } || fail "fb_rename_exchange (${xmode%%:*}) returned 0 but the names were not swapped"
    pass "fb_rename_exchange (${xmode%%:*}) swaps a folder and a link"
  else
    echo "skip: fb_rename_exchange (${xmode%%:*}): no tool here can swap two names in one rename"
  fi
done

oldhost=203-0-113-7.sslip.io
pxsite() { case "$1" in nginx) echo "$2/etc/nginx/sites-available/hatamoto" ;; apache) echo "$2/etc/apache2/sites-available/hatamoto.conf" ;; esac; }
pxsvc() { case "$1" in nginx) echo nginx ;; apache) echo apache2 ;; esac; }
pxsvc_dir() { case "$1" in nginx) echo nginx ;; apache) echo apache2 ;; esac; }
pxflag() { case "$1" in nginx) echo FAKE_NGINX_FAIL=1 ;; apache) echo FAKE_APACHE_FAIL=1 ;; esac; }
psd_root() { # psd_root NAME PROXY TLS: a finished install set up with nginx or Apache
  local d; d="$(sd_root "$1" "# package default")"
  mkdir -p "$d/etc/default" "$(dirname "$(pxsite "$2" "$d")")"
  printf 'HATAMOTO_PROXY=%s\nHATAMOTO_TLS=%s\n' "$2" "$3" > "$d/etc/default/hatamoto-install"
  # shellcheck disable=SC2016 # the single-quoted script expands in the child shell
  envrun "$d" HATAMOTO_INSTALL_SOURCE_ONLY=1 sh -c '. "$1"; shift; fb_render_proxy "$@"' _ "$fb" "$2" "$oldhost" "$3" > "$(pxsite "$2" "$d")"
  if [ "$3" = auto ]; then
    mkdir -p "$d/etc/letsencrypt/live/$oldhost"
    echo pem > "$d/etc/letsencrypt/live/$oldhost/fullchain.pem"
  fi
  echo "$d"
}
nocaddy() { if grep -q 'caddy' "$tmp/calls"; then fail "$1: caddy was touched"; fi; [ "$(cat "$2/etc/caddy/Caddyfile")" = "# package default" ] || fail "$1: Caddyfile changed"; }
leftovers() { find "$1/etc" \( -name '*.prev' -o -name '*.new' \) | grep . || true; }

for p in nginx apache; do
  svc="$(pxsvc "$p")"; flag="$(pxflag "$p")"
  r="$(psd_root "psd-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
  : > "$tmp/calls"
  SD_ARGS=(Cms.Example.com --email you@example.com)
  sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p set-domain failed: $(cat "$tmp/o")"
  grep -qF -- '-d cms.example.com' "$tmp/calls" || fail "$p: certbot not asked for the new host"
  grep -q -- '--email you@example.com --no-eff-email' "$tmp/calls" || fail "$p: certbot email"
  cn="$(grep -n '^certbot' "$tmp/calls" | head -n 1 | cut -d: -f1)"
  rn="$(grep -nx "systemctl reload $svc" "$tmp/calls" | head -n 1 | cut -d: -f1)"
  { [ -n "$cn" ] && [ -n "$rn" ] && [ "$cn" -lt "$rn" ]; } || fail "$p: certbot ($cn) must run before the reload ($rn)"
  [ "$(stat -c %a "$r/var/www/hatamoto-acme/.well-known/acme-challenge")" = 755 ] || fail "$p: ACME webroot not 0755, the web server cannot read challenges"
  grep -q 'cms.example.com' "$site" || fail "$p: new host missing from the site file"
  grep -qF "/etc/letsencrypt/live/cms.example.com/" "$site" || fail "$p: new certificate path"
  if [ "$p" = nginx ]; then
    grep -qF "return 301 https://cms.example.com\$request_uri;" "$site" || fail "nginx: old-host redirect"
  else
    grep -qF 'Redirect permanent / https://cms.example.com/' "$site" || fail "apache: old-host redirect"
  fi
  grep -qF "/etc/letsencrypt/live/$oldhost/" "$site" || fail "$p: old-host certificate path"
  grep -qx 'systemctl restart hatamoto-api' "$tmp/calls" || fail "$p: api not restarted"
  grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$envf" || fail "$p: base url"
  [ -z "$(leftovers "$r")" ] || fail "$p: files left: $(leftovers "$r")"
  nocaddy "$p set-domain" "$r"
  [ "$(cat "$r/var/lib/hatamoto-install/link")" = "https://cms.example.com/k7qm-x2rf-9tdc" ] || fail "$p: link"
  pass "$p: set-domain gets the certificate first, switches the site, redirects the old host"

  # an old host that is not a valid domain is dropped with a warning, never rendered or used as a path
  for badold in 'a;b.example.com' '..' 'Bad_Host'; do
    r="$(psd_root "psd-bad-$p" "$p" internal)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
    sed -i "s#^PUBLIC_BASE_URL=.*#PUBLIC_BASE_URL=https://$badold#" "$envf"
    : > "$tmp/calls"; SD_ARGS=(cms.example.com)
    sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p: set-domain with old host '$badold' failed: $(cat "$tmp/o")"
    grep -q 'cms.example.com' "$site" || fail "$p: new host missing with old host '$badold'"
    if grep -qF "$badold" "$site"; then fail "$p: invalid old host '$badold' reached the site file"; fi
    if [ -e "$r/etc/ssl/hatamoto/$badold" ] && [ "$badold" != '..' ]; then fail "$p: invalid old host '$badold' used as a path"; fi
    grep -q 'old host' "$tmp/o" || fail "$p: no warning for old host '$badold': $(cat "$tmp/o")"
  done
  pass "$p: an invalid old host is dropped with a warning"

  # the override folder survives set-domain; the body limit follows MEDIA_MAX_SIZE_MB
  r="$(psd_root "psd-keep-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
  case "$p" in nginx) hd="$r/etc/nginx/hatamoto.d" ;; apache) hd="$r/etc/apache2/hatamoto.d" ;; esac
  mkdir -p "$hd"
  case "$p" in
    nginx) printf 'client_max_body_size 1g;\nproxy_read_timeout 900s;\n' > "$hd/10-local.conf" ;;
    apache) printf 'ProxyTimeout 300\n' > "$hd/10-local.conf" ;;
  esac
  printf 'operator note\n' > "$hd/README"; cp "$hd/10-local.conf" "$tmp/local.before"; cp "$hd/README" "$tmp/readme.before"
  echo 'MEDIA_MAX_SIZE_MB=300' >> "$envf"
  for avcase in "|406m" "MEDIA_MAX_AV_MB=0|406m" "MEDIA_MAX_AV_MB=-5|406m" "MEDIA_MAX_AV_MB=600|806m"; do
    if [ "$p" = nginx ]; then
      av_env="${avcase%%|*}"; av_want="${avcase##*|}"
      cp "$envf" "$tmp/env.before"
      [ -z "$av_env" ] || echo "$av_env" >> "$envf"
      SD_ARGS=(cms.example.com); : > "$tmp/calls"
      sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "nginx: set-domain with '$av_env' failed: $(cat "$tmp/o")"
      grep -qxF $'\tclient_max_body_size '"$av_want"';' "$site" || fail "nginx: '$av_env' did not give $av_want"
      cp "$tmp/env.before" "$envf"
    fi
  done
  for kh in cms.example.com www.example.com; do
    SD_ARGS=("$kh"); : > "$tmp/calls"
    sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p: set-domain $kh with an override folder failed: $(cat "$tmp/o")"
    cmp -s "$hd/10-local.conf" "$tmp/local.before" || fail "$p: set-domain changed hatamoto.d/10-local.conf"
    cmp -s "$hd/README" "$tmp/readme.before" || fail "$p: set-domain rewrote the README"
    if [ "$p" = nginx ]; then
      grep -qxF $'\tclient_max_body_size 406m;' "$site" || fail "nginx: limit not derived from MEDIA_MAX_SIZE_MB"
      [ "$(grep -c '^[[:space:]]*client_max_body_size ' "$site")" = 1 ] || fail "nginx: duplicate client_max_body_size in the site"
      grep -qxF $'\t\tinclude /etc/nginx/hatamoto.d/*.conf;' "$site" || fail "nginx: include inside location /"
    else
      grep -qxF $'\tIncludeOptional /etc/apache2/hatamoto.d/*.conf' "$site" || fail "apache: include"
    fi
    grep -qF "/etc/letsencrypt/live/$kh/" "$site" || fail "$p: site not switched to $kh"
    [ -z "$(leftovers "$r")" ] || fail "$p: files left: $(leftovers "$r")"
  done
  pass "$p: set-domain keeps hatamoto.d and derives the body limit"

  # certbot failure: nothing changed
  r="$(psd_root "psd-cb-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
  cp "$site" "$tmp/site.before"; cp "$envf" "$tmp/env.before"; : > "$tmp/calls"
  mkdir -p "$r/etc/$(pxsvc_dir "$p")/hatamoto.d"; echo 'operator file' > "$r/etc/$(pxsvc_dir "$p")/hatamoto.d/10-local.conf"
  SD_ARGS=(cms.example.com)
  if sdrun "$r" FAKE_DNS_IP=203.0.113.7 FAKE_CERTBOT_FAIL=1 >"$tmp/o" 2>&1; then fail "$p: a certbot failure was accepted"; fi
  cmp -s "$site" "$tmp/site.before" || fail "$p: site file changed after a certbot failure"
  cmp -s "$envf" "$tmp/env.before" || fail "$p: env changed after a certbot failure"
  grep -q 'nothing changed' "$tmp/o" || fail "$p: certbot message: $(cat "$tmp/o")"
  [ -z "$(leftovers "$r")" ] || fail "$p: files left after a certbot failure"
  [ "$(ls "$r/etc/$(pxsvc_dir "$p")/hatamoto.d")" = 10-local.conf ] || fail "$p: hatamoto.d changed after a certbot failure"
  pass "$p: certbot failure changes nothing"

  # config test failure: previous site file back, retry works
  r="$(psd_root "psd-cfg-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
  cp "$site" "$tmp/site.before"; cp "$envf" "$tmp/env.before"; : > "$tmp/calls"
  if sdrun "$r" FAKE_DNS_IP=203.0.113.7 "$flag" >"$tmp/o" 2>&1; then fail "$p: a rejected site file was accepted"; fi
  cmp -s "$site" "$tmp/site.before" || fail "$p: site file not restored"
  cmp -s "$envf" "$tmp/env.before" || fail "$p: env changed after a rejected site file"
  grep -q 'the previous site file and PUBLIC_BASE_URL are back' "$tmp/o" || fail "$p: rollback message: $(cat "$tmp/o")"
  if grep -q '^systemctl restart hatamoto-api' "$tmp/calls"; then fail "$p: api restarted after a rejected site file"; fi
  [ -z "$(leftovers "$r")" ] || fail "$p: files left after a rollback"
  sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p: retry failed: $(cat "$tmp/o")"
  grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$envf" || fail "$p: retry did not switch"
  pass "$p: a rejected site file is rolled back; the retry switches"

  # api restart failure: site file and PUBLIC_BASE_URL back
  r="$(psd_root "psd-api-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
  cp "$site" "$tmp/site.before"; cp "$envf" "$tmp/env.before"; : > "$tmp/calls"
  if sdrun "$r" FAKE_DNS_IP=203.0.113.7 FAKE_API_FAIL=1 >"$tmp/o" 2>&1; then fail "$p: an api failure was accepted"; fi
  cmp -s "$site" "$tmp/site.before" || fail "$p: site file not restored after an api failure"
  cmp -s "$envf" "$tmp/env.before" || fail "$p: PUBLIC_BASE_URL not restored after an api failure"
  grep -q 'did not restart' "$tmp/o" || fail "$p: api message: $(cat "$tmp/o")"
  [ -z "$(leftovers "$r")" ] || fail "$p: files left after an api failure"
  pass "$p: an api that does not restart rolls the site file and PUBLIC_BASE_URL back"

  # internal TLS: self-signed certificate, no certbot
  r="$(psd_root "psd-int-$p" "$p" internal)"; site="$(pxsite "$p" "$r")"; : > "$tmp/calls"
  sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p: internal set-domain failed: $(cat "$tmp/o")"
  grep -q '^openssl req .*CN=cms.example.com' "$tmp/calls" || fail "$p: openssl not called for the new host"
  if grep -q '^certbot' "$tmp/calls"; then fail "$p: certbot with TLS internal"; fi
  grep -qF "/etc/ssl/hatamoto/cms.example.com/" "$site" || fail "$p: self-signed path"
  if [ "$p" = apache ]; then [ -s "$r/etc/ssl/hatamoto/_default/fullchain.pem" ] || fail "apache: no _default pair after an internal set-domain"; fi
  u="$r/etc/systemd/system/hatamoto-selfsigned-renew"
  { grep -qx 'OnCalendar=daily' "$u.timer" && grep -qx 'Type=oneshot' "$u.service" && [ -x "$r/usr/local/lib/hatamoto/selfsigned-renew.sh" ]; } || fail "$p: renewal timer or script missing"
  renew() { envrun "$r" "$@" sh "$r/usr/local/lib/hatamoto/selfsigned-renew.sh"; }
  : > "$tmp/calls"
  renew >"$tmp/o" 2>&1 || fail "$p: renewal run failed: $(cat "$tmp/o")"
  if grep -qE '^openssl req|^systemctl reload' "$tmp/calls"; then fail "$p: renewed a certificate that is not expiring: $(cat "$tmp/calls")"; fi
  : > "$tmp/calls"
  renew FAKE_CERT_EXPIRING=1 >"$tmp/o" 2>&1 || fail "$p: expiring renewal failed: $(cat "$tmp/o")"
  grep -q '^openssl req .*CN=cms.example.com' "$tmp/calls" || fail "$p: expiring certificate not renewed: $(cat "$tmp/calls")"
  [ "$(grep -cx "systemctl reload $svc" "$tmp/calls")" = 1 ] || fail "$p: proxy must reload exactly once: $(cat "$tmp/calls")"
  cb="$r/etc/ssl/hatamoto"
  [ -L "$cb/cms.example.com" ] || fail "$p: the renewed certificate is not a symlink"
  [ "$(find "$cb" -maxdepth 1 -name '.cms.example.com@*' | wc -l)" = 1 ] || fail "$p: versioned folders left: $(ls -A "$cb")"
  [ -z "$(find "$cb" \( -name '*@link' -o -name '*@legacy' -o -name '*.new' \) )" ] || fail "$p: temporary files left: $(ls -A "$cb")"
  [ -s "$cb/cms.example.com/fullchain.pem" ] && [ -s "$cb/cms.example.com/privkey.pem" ] || fail "$p: no pair behind the link"
  [ "$(stat -c %a "$cb/cms.example.com/privkey.pem")" = 600 ] || fail "$p: key mode after a renewal"
  # a crash after the exchange leaves the old folder at .NAME@link: the next renewal clears it
  mkdir "$cb/.cms.example.com@link"; echo c > "$cb/.cms.example.com@link/fullchain.pem"
  renew FAKE_CERT_EXPIRING=1 >"$tmp/o" 2>&1 || fail "$p: renewal with a directory at .NAME@link failed: $(cat "$tmp/o")"
  [ -L "$cb/cms.example.com" ] && [ -s "$cb/cms.example.com/fullchain.pem" ] || fail "$p: no pair behind the link after a leftover .NAME@link"
  [ -z "$(find "$cb" -name '*@link')" ] || fail "$p: leftover .NAME@link kept: $(ls -A "$cb")"
  # a flat folder from an older installer is moved by one exchange rename: the name is never absent
  flat() { rm -rf "$cb/cms.example.com" "$cb"/.cms.example.com@*; mkdir "$cb/cms.example.com"; echo c > "$cb/cms.example.com/fullchain.pem"; echo k > "$cb/cms.example.com/privkey.pem"; }
  mvp="PATH=$mvbin:$bin:$PATH"
  flat; : > "$tmp/calls"
  renew "$mvp" MV_WATCH="$cb/cms.example.com" FAKE_CERT_EXPIRING=1 >"$tmp/o" 2>&1 || fail "$p: legacy renewal failed: $(cat "$tmp/o")"
  grep -q '^exch ' "$tmp/calls" || fail "$p: no exchange rename: $(cat "$tmp/calls")"
  if grep -q '^MISSING' "$tmp/calls"; then fail "$p: the certificate folder was absent: $(grep '^MISSING' "$tmp/calls")"; fi
  [ -L "$cb/cms.example.com" ] || fail "$p: the flat folder was not migrated"
  [ -z "$(find "$cb" \( -name '*@link' -o -name '*@legacy' \) )" ] || fail "$p: legacy or link files left: $(ls -A "$cb")"
  [ "$(find "$cb" -maxdepth 1 -name '.cms.example.com@*' | wc -l)" = 1 ] || fail "$p: versioned folders left: $(ls -A "$cb")"
  [ -s "$cb/cms.example.com/fullchain.pem" ] && [ -s "$cb/cms.example.com/privkey.pem" ] || fail "$p: no pair behind the link"
  # no exchange tool: renewed in place, never absent, warned; a later run with a tool migrates it
  flat; : > "$tmp/calls"
  renew "$mvp" MV_WATCH="$cb/cms.example.com" FAKE_NO_EXCH=1 MV_NO_EXCHANGE=1 FAKE_NO_PY=1 FAKE_CERT_EXPIRING=1 >"$tmp/o" 2>&1 || fail "$p: no-tool renewal failed: $(cat "$tmp/o")"
  if grep -q '^MISSING' "$tmp/calls"; then fail "$p: the folder was absent without a tool: $(grep '^MISSING' "$tmp/calls")"; fi
  { [ -d "$cb/cms.example.com" ] && [ ! -L "$cb/cms.example.com" ]; } || fail "$p: the flat folder was not kept"
  [ "$(cat "$cb/cms.example.com/fullchain.pem")" = pem ] || fail "$p: the flat folder was not renewed in place"
  [ "$(stat -c %a "$cb/cms.example.com/privkey.pem")" = 600 ] || fail "$p: key mode after the in-place renewal"
  grep -q 'renewed it in place' "$tmp/o" || fail "$p: no in-place warning: $(cat "$tmp/o")"
  [ -z "$(find "$cb" -name '.cms.example.com@*')" ] || fail "$p: versioned folders left: $(ls -A "$cb")"
  renew "$mvp" MV_WATCH="$cb/cms.example.com" FAKE_CERT_EXPIRING=1 >"$tmp/o" 2>&1 || fail "$p: migrating run failed: $(cat "$tmp/o")"
  [ -L "$cb/cms.example.com" ] || fail "$p: the flat folder was not migrated later"
  # a crash between the two renames: the folder is put back
  rm -rf "$cb"/cms.example.com "$cb"/.cms.example.com@*
  mkdir "$cb/.cms.example.com@legacy"; echo c > "$cb/.cms.example.com@legacy/fullchain.pem"; echo k > "$cb/.cms.example.com@legacy/privkey.pem"
  renew >"$tmp/o" 2>&1 || fail "$p: recovery run failed: $(cat "$tmp/o")"
  [ -d "$cb/cms.example.com" ] && [ ! -L "$cb/cms.example.com" ] && [ -s "$cb/cms.example.com/fullchain.pem" ] || fail "$p: the folder was not restored"
  [ ! -e "$cb/.cms.example.com@legacy" ] || fail "$p: legacy folder kept after the restore"
  # another name that starts the same is never touched
  mkdir "$cb/.cms.example.com.evil@x"
  renew FAKE_CERT_EXPIRING=1 >"$tmp/o" 2>&1 || fail "$p: prefix renewal failed: $(cat "$tmp/o")"
  [ -d "$cb/.cms.example.com.evil@x" ] || fail "$p: a folder of another name was removed"
  pass "$p: internal TLS uses a self-signed certificate, renewed when it expires"

  # a renewal timer that cannot be installed does not undo the switch
  r="$(psd_root "psd-timer-$p" "$p" internal)"; envf="$r/opt/hatamoto/config/hatamoto.env"; : > "$tmp/calls"
  sdrun "$r" FAKE_DNS_IP=203.0.113.7 FAKE_DAEMON_RELOAD_FAIL=1 >"$tmp/o" 2>&1 || fail "$p: set-domain died on a timer failure: $(cat "$tmp/o")"
  grep -qx 'PUBLIC_BASE_URL=https://cms.example.com' "$envf" || fail "$p: timer failure left PUBLIC_BASE_URL unswitched"
  grep -q 'cms.example.com' "$r/var/lib/hatamoto-install/link" || fail "$p: timer failure left the admin link"
  [ ! -e "$r/var/lib/hatamoto-install/dns-pending" ] || fail "$p: pending kept after a timer failure"
  grep -q 'the site now answers on' "$tmp/o" || fail "$p: no final message after a timer failure: $(cat "$tmp/o")"
  grep -qF 'warning: could not install the certificate renewal timer (systemctl daemon-reload failed); the domain is switched, renew by hand with: /bin/sh /usr/local/lib/hatamoto/selfsigned-renew.sh' "$tmp/o" || fail "$p: timer warning: $(cat "$tmp/o")"
  r="$(psd_root "psd-timer2-$p" "$p" internal)"; site="$(pxsite "$p" "$r")"
  setup "$r" cms.example.com >/dev/null 2>&1 || fail "$p: timer setup failed"
  printf 'cms.example.com 203.0.113.7 internal -\n' > "$r/var/lib/hatamoto-install/dns-pending"
  sw FAKE_DNS_IP=203.0.113.7 FAKE_DAEMON_RELOAD_FAIL=1 >"$tmp/o" 2>&1 || fail "$p: the DNS-switch timer died on a renewal timer failure: $(cat "$tmp/o")"
  [ ! -e "$r/var/lib/hatamoto-install/dns-pending" ] || fail "$p: the DNS-switch timer left dns-pending after a renewal timer failure"
  pass "$p: a failing renewal timer install is a warning on set-domain and the DNS-switch timer"

  # the old host has no certificate: no redirect, a warning
  r="$(psd_root "psd-nocert-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; : > "$tmp/calls"
  rm -rf "$r/etc/letsencrypt/live/$oldhost"
  sdrun "$r" FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p: set-domain without an old certificate failed: $(cat "$tmp/o")"
  grep -q "warning: no certificate for the old host $oldhost" "$tmp/o" || fail "$p: warning: $(cat "$tmp/o")"
  if grep -q "$oldhost" "$site"; then fail "$p: the old host is still in the site file"; fi
  pass "$p: an old host without a certificate is dropped with a warning"

  # the DNS-switch timer reads the saved choice
  r="$(psd_root "psd-sw-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"
  setup "$r" cms.example.com >/dev/null 2>&1 || fail "$p: timer setup failed"
  printf 'cms.example.com 203.0.113.7 auto -\n' > "$r/var/lib/hatamoto-install/dns-pending"
  cp "$site" "$tmp/site.before"; : > "$tmp/calls"
  sw FAKE_DNS_IP=198.51.100.9 >"$tmp/o" 2>&1 || fail "$p: mismatch run failed"
  cmp -s "$site" "$tmp/site.before" || fail "$p: site changed on a DNS mismatch"
  sw FAKE_DNS_IP=203.0.113.7 >"$tmp/o" 2>&1 || fail "$p: timer switch failed: $(cat "$tmp/o")"
  grep -q 'cms.example.com' "$site" || fail "$p: timer did not switch the site"
  grep -qF -- '-d cms.example.com' "$tmp/calls" || fail "$p: timer did not get a certificate"
  nocaddy "$p timer" "$r"
  [ ! -e "$r/var/lib/hatamoto-install/dns-pending" ] || fail "$p: pending kept"
  grep -qx 'systemctl disable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "$p: timer not disabled"
  pass "$p: the DNS-switch timer switches the saved proxy"

  # certbot backoff: 1 h after the first failure, doubling, at most 24 h; manual set-domain is never gated
  r="$(psd_root "psd-bo-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; envf="$r/opt/hatamoto/config/hatamoto.env"
  setup "$r" cms.example.com >/dev/null 2>&1 || fail "$p: backoff timer setup failed"
  printf 'cms.example.com 203.0.113.7 auto -\n' > "$r/var/lib/hatamoto-install/dns-pending"
  bo="$r/var/lib/hatamoto-install/dns-certbot-backoff"
  cp "$site" "$tmp/site.before"; cp "$envf" "$tmp/env.before"; : > "$tmp/calls"
  if sw FAKE_DNS_IP=203.0.113.7 FAKE_CERTBOT_FAIL=1 FAKE_NOW=1000000 >"$tmp/o" 2>&1; then fail "$p: a certbot failure was accepted"; fi
  [ "$(grep -c '^certbot' "$tmp/calls")" = 1 ] || fail "$p: certbot calls: $(cat "$tmp/calls")"
  grep -qF 'certbot failed for cms.example.com (attempt 1); next attempt in 1h (at 1970-01-12T14:46Z)' "$tmp/o" || fail "$p: backoff line: $(cat "$tmp/o")"
  cmp -s "$site" "$tmp/site.before" || fail "$p: site changed by a failed attempt"
  cmp -s "$envf" "$tmp/env.before" || fail "$p: env changed by a failed attempt"
  [ -s "$r/var/lib/hatamoto-install/dns-pending" ] || fail "$p: pending lost"
  [ "$(cat "$bo")" = "cms.example.com 1 1003600" ] || fail "$p: state: $(cat "$bo")"
  : > "$tmp/calls"
  sw FAKE_DNS_IP=203.0.113.7 FAKE_CERTBOT_FAIL=1 FAKE_NOW=1001800 >"$tmp/o" 2>&1 || fail "$p: a run inside the window failed: $(cat "$tmp/o")"
  if grep -q '^certbot' "$tmp/calls"; then fail "$p: certbot inside the backoff window"; fi
  [ ! -s "$tmp/o" ] || fail "$p: output inside the window: $(cat "$tmp/o")"
  n=2
  for h in 2 4 8 16 24 24; do
    next="$(cut -d' ' -f3 "$bo")"; : > "$tmp/calls"
    if sw FAKE_DNS_IP=203.0.113.7 FAKE_CERTBOT_FAIL=1 FAKE_NOW="$((next - 1))" >"$tmp/o" 2>&1 && grep -q '^certbot' "$tmp/calls"; then fail "$p: certbot one second early"; fi
    if sw FAKE_DNS_IP=203.0.113.7 FAKE_CERTBOT_FAIL=1 FAKE_NOW="$next" >"$tmp/o" 2>&1; then fail "$p: attempt $n accepted"; fi
    grep -qF "(attempt $n); next attempt in ${h}h (at " "$tmp/o" || fail "$p: attempt $n line: $(cat "$tmp/o")"
    [ "$(cut -d' ' -f3 "$bo")" = "$((next + h * 3600))" ] || fail "$p: attempt $n next epoch: $(cat "$bo")"
    n=$((n + 1))
  done
  next="$(cut -d' ' -f3 "$bo")"; : > "$tmp/calls"
  sw FAKE_DNS_IP=203.0.113.7 FAKE_NOW="$next" >"$tmp/o" 2>&1 || fail "$p: the attempt after the window failed: $(cat "$tmp/o")"
  [ "$(grep -c '^certbot' "$tmp/calls")" = 1 ] || fail "$p: certbot must run once: $(cat "$tmp/calls")"
  { [ ! -e "$bo" ] && [ ! -e "$r/var/lib/hatamoto-install/dns-pending" ]; } || fail "$p: state left after success"
  grep -qx 'systemctl disable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "$p: timer not disabled"
  grep -q 'cms.example.com' "$site" || fail "$p: backoff success did not switch the site"
  pass "$p: the DNS-switch timer backs off after certbot failures"

  r="$(psd_root "psd-bom-$p" "$p" auto)"; : > "$tmp/calls"
  mkdir -p "$r/var/lib/hatamoto-install"; echo 'cms.example.com 3 9999999999' > "$r/var/lib/hatamoto-install/dns-certbot-backoff"
  SD_ARGS=(cms.example.com)
  sdrun "$r" FAKE_DNS_IP=203.0.113.7 FAKE_NOW=1000000 >"$tmp/o" 2>&1 || fail "$p: manual set-domain gated: $(cat "$tmp/o")"
  grep -q '^certbot' "$tmp/calls" || fail "$p: manual set-domain did not call certbot"
  [ ! -e "$r/var/lib/hatamoto-install/dns-certbot-backoff" ] || fail "$p: backoff kept after a manual set-domain"
  pass "$p: a manual set-domain is never gated and clears the backoff"

  # an explicit HATAMOTO_PROXY that disagrees with the saved one dies before any work
  other=nginx; [ "$p" = nginx ] && other=apache
  r="$(psd_root "psd-mm-$p" "$p" auto)"; site="$(pxsite "$p" "$r")"; cp "$site" "$tmp/site.before"; : > "$tmp/calls"
  if sdrun "$r" FAKE_DNS_IP=203.0.113.7 HATAMOTO_PROXY=$other >"$tmp/o" 2>&1; then fail "$p: a proxy mismatch was accepted"; fi
  grep -q "set up for $p" "$tmp/o" || fail "$p: mismatch message: $(cat "$tmp/o")"
  [ ! -s "$tmp/calls" ] || fail "$p: commands ran before the mismatch: $(cat "$tmp/calls")"
  cmp -s "$site" "$tmp/site.before" || fail "$p: site changed on a mismatch"
  pass "$p: a proxy mismatch dies first"
done

# a Caddy box asked for nginx: no site file, nothing touched
r="$(sd_root sdcaddynginx "$auto_cf")"; cp "$r/etc/caddy/Caddyfile" "$tmp/cf.before"; cp "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before"; : > "$tmp/calls"
SD_ARGS=(cms.example.com)
if sdrun "$r" FAKE_DNS_IP=203.0.113.7 HATAMOTO_PROXY=nginx >"$tmp/o" 2>&1; then fail "nginx on a Caddy box accepted"; fi
grep -q 'set up for caddy' "$tmp/o" || fail "caddy mismatch message: $(cat "$tmp/o")"
cmp -s "$r/etc/caddy/Caddyfile" "$tmp/cf.before" || fail "Caddyfile changed"
cmp -s "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before" || fail "env changed"
pass "a Caddy box asked for nginx dies as a proxy mismatch"

echo "ok: test-motd-dns"
