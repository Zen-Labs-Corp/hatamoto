#!/usr/bin/env bash
# test-refresh.sh - fb_proxy_refresh: an nginx or Apache install made by an older installer gets
# the current DNS-switch script and renewal timer without a change to the domain or the certificates;
# a site file an older installer wrote before the catch-all servers is rendered again. Fake commands
# and a fixture root, as in test-motd-dns.sh.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
export HATAMOTO_BUS_SOCKET="$tmp" # any existing path: the fake systemd-run needs no bus
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok: $*"; }

bash "$here/build-install.sh" --out "$tmp/asm" >/dev/null
fb="$tmp/asm/firstboot.sh"

bin="$tmp/bin"; mkdir -p "$bin"
mk() { cat > "$bin/$1"; chmod +x "$bin/$1"; }
# Every command that could change something records itself; a refresh must not call most of them.
for c in systemctl certbot a2ensite a2dissite a2enmod curl; do
  mk "$c" <<'F'
#!/bin/sh
echo "$(basename "$0") $*" >> "$CALLS"
F
done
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
# nginx answers -v; the proxy config test of nginx and Apache fails when FAKE_PROXY_FAIL is set.
mk nginx <<'F'
#!/bin/sh
echo "nginx $*" >> "$CALLS"
if [ "$1" = -v ]; then echo "nginx version: nginx/1.24.0" >&2; exit 0; fi
[ -z "${FAKE_PROXY_FAIL:-}" ] || exit 1
F
mk apachectl <<'F'
#!/bin/sh
echo "apachectl $*" >> "$CALLS"
[ -z "${FAKE_PROXY_FAIL:-}" ] || exit 1
F
mk openssl <<'F'
#!/bin/sh
echo "openssl $*" >> "$CALLS"
while [ $# -gt 0 ]; do case "$1" in -keyout | -out) echo pem > "$2"; shift ;; esac; shift; done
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

host=cms.example.com
mkroot() { # mkroot NAME PROXY: a finished install (firstboot.done) with an old-style site and pair
  local r="$tmp/$1"
  mkdir -p "$r/opt/hatamoto/config" "$r/usr/local/lib/hatamoto" "$r/var/lib/hatamoto-install" "$r/etc/default" "$r/etc/caddy"
  printf 'DATABASE_URL=postgres://hatamoto:pw@127.0.0.1/hatamoto\nPUBLIC_BASE_URL=https://%s\n' "$host" > "$r/opt/hatamoto/config/hatamoto.env"
  : > "$r/var/lib/hatamoto-install/firstboot.done"
  cp "$fb" "$r/usr/local/lib/hatamoto/firstboot.sh"
  if [ "$2" = caddy ]; then
    printf '# Written by the Hatamoto installer.\n%s {\n}\n' "$host" > "$r/etc/caddy/Caddyfile"
  else
    printf 'HATAMOTO_PROXY=%s\n' "$2" > "$r/etc/default/hatamoto-install"
    mkdir -p "$r/etc/nginx/sites-available" "$r/etc/apache2/sites-available"
    echo "# old site for $host" > "$r/etc/nginx/sites-available/hatamoto"
    echo "# old site for $host" > "$r/etc/apache2/sites-available/hatamoto.conf"
  fi
  echo "$r"
}
pair() { # pair ROOT NAME: a self-signed pair as an older installer left it (flat folder)
  mkdir -p "$1/etc/ssl/hatamoto/$2"
  echo "cert $2" > "$1/etc/ssl/hatamoto/$2/fullchain.pem"
  echo "key $2" > "$1/etc/ssl/hatamoto/$2/privkey.pem"
}
envrun() { local r="$1"; shift; env PATH="$bin:$PATH" CALLS="$tmp/calls" HATAMOTO_INSTALL_ROOT="$r" HATAMOTO_FIRSTBOOT_POLL=0 HATAMOTO_SYSTEMD_DIR="$tmp" "$@"; }
refresh() { # refresh ROOT [ENV...]: fb_proxy_refresh, output in $tmp/o
  local r="$1"; shift
  : > "$tmp/calls"
  # shellcheck disable=SC2016 # the single-quoted script expands in the child shell
  envrun "$r" HATAMOTO_INSTALL_SOURCE_ONLY=1 "$@" sh -c '. "$1"; fb_proxy_refresh' _ "$fb" > "$tmp/o" 2>&1
}
snap() { # snap ROOT: remember the files a refresh must not change
  rm -rf "$tmp/snap"; mkdir "$tmp/snap"
  cp "$1/opt/hatamoto/config/hatamoto.env" "$tmp/snap/env"
  cp -a "$1/etc/nginx" "$1/etc/apache2" "$tmp/snap/"
  if [ -d "$1/etc/ssl/hatamoto" ]; then cp -a "$1/etc/ssl/hatamoto" "$tmp/snap/ssl"; fi
}
unchanged() { # unchanged ROOT LABEL
  cmp -s "$1/opt/hatamoto/config/hatamoto.env" "$tmp/snap/env" || fail "$2: PUBLIC_BASE_URL file changed"
  diff -r "$1/etc/nginx" "$tmp/snap/nginx" >/dev/null || fail "$2: nginx files changed"
  diff -r "$1/etc/apache2" "$tmp/snap/apache2" >/dev/null || fail "$2: apache files changed"
  if [ -d "$tmp/snap/ssl" ]; then diff -r "$1/etc/ssl/hatamoto" "$tmp/snap/ssl" >/dev/null || fail "$2: certificates changed"; fi
  if grep -qE '^(certbot|openssl|nginx|apachectl|a2|curl)|^systemctl (reload|restart)' "$tmp/calls"; then fail "$2: a refresh called: $(cat "$tmp/calls")"; fi
}
u=etc/systemd/system/hatamoto-selfsigned-renew

# --- an older nginx or Apache box with a self-signed pair
for p in nginx apache; do
  r="$(mkroot "int-$p" "$p")"; pair "$r" "$host"; snap "$r"
  refresh "$r" || fail "$p: refresh failed: $(cat "$tmp/o")"
  [ -x "$r/usr/local/lib/hatamoto/selfsigned-renew.sh" ] || fail "$p: renewal script missing"
  [ -s "$r/$u.service" ] && [ -s "$r/$u.timer" ] || fail "$p: renewal units missing"
  grep -qx 'systemctl enable --now hatamoto-selfsigned-renew.timer' "$tmp/calls" || fail "$p: renewal timer not enabled"
  if ! { grep -q 'refreshing scripts' "$tmp/o" && grep -q 'hatamoto-selfsigned-renew.timer: installed' "$tmp/o"; }; then fail "$p: log: $(cat "$tmp/o")"; fi
  unchanged "$r" "$p"
  [ ! -e "$r/usr/local/lib/hatamoto/dns-switch.sh" ] || fail "$p: dns-switch script without a pending switch"
  pass "$p: the renewal timer is installed, nothing else changes"
  for hd_line in ProtectSystem=strict ReadWritePaths=-/etc/ssl/hatamoto ProtectHome=read-only PrivateTmp=yes; do
    grep -qx "$hd_line" "$r/$u.service" || fail "$p: unit lacks $hd_line"
  done
  refresh "$r" FAKE_NO_MOUNTNS=1 || fail "$p: refresh without mount namespaces failed: $(cat "$tmp/o")"
  if grep -qE '^(ProtectSystem|ReadWritePaths|ProtectHome|PrivateTmp)=' "$r/$u.service"; then fail "$p: bare unit keeps sandbox lines"; fi
  grep -qx 'NoNewPrivileges=yes' "$r/$u.service" || fail "$p: bare unit lacks NoNewPrivileges"
  grep -q 'cert-renew: no mount namespaces on this host' "$tmp/o" || fail "$p: log: $(cat "$tmp/o")"
  refresh "$r" || fail "$p: refresh with mount namespaces failed: $(cat "$tmp/o")"
  grep -qx 'ProtectSystem=strict' "$r/$u.service" || fail "$p: sandbox not back after a plain refresh"
  refresh "$r" FAKE_NO_SANDBOX=1 || fail "$p: refresh with a refused sandbox failed: $(cat "$tmp/o")"
  if grep -qE '^(ProtectSystem|ReadWritePaths|ProtectHome|PrivateTmp)=' "$r/$u.service"; then fail "$p: unshare passed, systemd-run failed: unit keeps sandbox lines"; fi
  grep -q '^systemd-run ' "$tmp/calls" || fail "$p: systemd-run not called"
  grep -q 'cert-renew: no mount namespaces on this host' "$tmp/o" || fail "$p: log: $(cat "$tmp/o")"
  refresh "$r" FAKE_NO_SANDBOX=1 HATAMOTO_SYSTEMD_DIR="$tmp/none" || fail "$p: refresh without systemd running failed: $(cat "$tmp/o")"
  grep -qx 'ProtectSystem=strict' "$r/$u.service" || fail "$p: no probe was due without a running systemd"
  if grep -q '^systemd-run ' "$tmp/calls"; then fail "$p: systemd-run called without a running systemd"; fi
  pass "$p: the renewal unit follows the mount namespace probe"
done

# --- a site file written before the catch-all servers is rendered again; others are left alone
oldsite() { # oldsite ROOT PROXY: the site file of an installer before #576 (header, no catch-all, old.example.com redirect)
  local f
  printf 'HATAMOTO_TLS=internal\n' >> "$1/etc/default/hatamoto-install"
  pair "$1" "$host"; pair "$1" old.example.com
  if [ "$2" = nginx ]; then
    f="$1/etc/nginx/sites-available/hatamoto"
    printf '%s\n' '# Written by the Hatamoto installer.' '' 'server {' '	listen 80 default_server;' "	server_name $host old.example.com;" \
      '	location / {' "		return 301 https://$host\$request_uri;" '	}' '}' '' 'server {' '	listen 443 ssl;' "	server_name $host;" \
      "	ssl_certificate /etc/ssl/hatamoto/$host/fullchain.pem;" "	ssl_certificate_key /etc/ssl/hatamoto/$host/privkey.pem;" \
      '	location / {' '		proxy_pass http://127.0.0.1:8090;' '	}' '}' '' 'server {' '	listen 443 ssl;' '	server_name old.example.com;' \
      '	ssl_certificate /etc/ssl/hatamoto/old.example.com/fullchain.pem;' '	ssl_certificate_key /etc/ssl/hatamoto/old.example.com/privkey.pem;' \
      "	return 301 https://$host\$request_uri;" '}' > "$f"
  else
    f="$1/etc/apache2/sites-available/hatamoto.conf"
    printf '%s\n' '# Written by the Hatamoto installer.' '' '<VirtualHost *:80>' "	ServerName $host" '	ServerAlias old.example.com' \
      '	RewriteEngine On' "	RewriteRule ^ https://$host%{REQUEST_URI} [R=301,L]" '</VirtualHost>' '' '<VirtualHost *:443>' "	ServerName $host" \
      '	SSLEngine on' "	SSLCertificateFile /etc/ssl/hatamoto/$host/fullchain.pem" "	SSLCertificateKeyFile /etc/ssl/hatamoto/$host/privkey.pem" \
      '	ProxyPass "/" "http://127.0.0.1:8090/"' '</VirtualHost>' '' '<VirtualHost *:443>' '	ServerName old.example.com' \
      '	SSLEngine on' '	SSLCertificateFile /etc/ssl/hatamoto/old.example.com/fullchain.pem' '	SSLCertificateKeyFile /etc/ssl/hatamoto/old.example.com/privkey.pem' \
      "	Redirect permanent / https://$host/" '</VirtualHost>' > "$f"
  fi
}
for p in nginx apache; do
  case "$p" in nginx) site=etc/nginx/sites-available/hatamoto; svc=nginx; test_cmd='nginx -t -q'; inc='include /etc/nginx/hatamoto.d' ;; apache) site=etc/apache2/sites-available/hatamoto.conf; svc=apache2; test_cmd='apachectl configtest'; inc='IncludeOptional /etc/apache2/hatamoto.d' ;; esac
  r="$(mkroot old-$p "$p")"; oldsite "$r" "$p"
  cp "$r/$site" "$tmp/site.before"; cp "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before"
  refresh "$r" || fail "$p: refresh of an old site file failed: $(cat "$tmp/o")"
  grep -q '^# Other names and bare addresses' "$r/$site" || fail "$p: the site file was not rendered again: $(cat "$tmp/o")"
  grep -q "$inc" "$r/$site" || fail "$p: no hatamoto.d include after the re-render"
  grep -q 'old.example.com' "$r/$site" || fail "$p: the old host redirect was lost"
  grep -qx "$test_cmd" "$tmp/calls" || fail "$p: the proxy config was not tested: $(cat "$tmp/calls")"
  grep -qx "systemctl reload $svc" "$tmp/calls" || fail "$p: the proxy was not reloaded: $(cat "$tmp/calls")"
  grep -q 'rendered again' "$tmp/o" || fail "$p: log: $(cat "$tmp/o")"
  cmp -s "$r/$site.pre-refresh" "$tmp/site.before" || fail "$p: the previous site file was not kept byte for byte at $site.pre-refresh"
  grep -q "$site.pre-refresh: move your own settings to /etc/.*/hatamoto.d/" "$tmp/o" || fail "$p: the log does not name the kept file: $(cat "$tmp/o")"
  [ -z "$(find "$r/etc/$(dirname "$site" | cut -d/ -f2)" \( -name '*.prev' -o -name '*.new' \))" ] || fail "$p: temporary site files left"
  cmp -s "$r/opt/hatamoto/config/hatamoto.env" "$tmp/env.before" || fail "$p: PUBLIC_BASE_URL file changed"
  # now current: a second refresh changes nothing and calls no proxy command
  snap "$r"; refresh "$r" || fail "$p: second refresh failed: $(cat "$tmp/o")"
  unchanged "$r" "$p current shape"
  pass "$p: an old-shape site file is rendered again, tested and reloaded"

  r="$(mkroot oldrej-$p "$p")"; oldsite "$r" "$p"; cp "$r/$site" "$tmp/site.before"
  refresh "$r" FAKE_PROXY_FAIL=1 || fail "$p: a rejected re-render failed the refresh: $(cat "$tmp/o")"
  cmp -s "$r/$site" "$tmp/site.before" || fail "$p: the previous site file is not back"
  grep -q 'did not accept the site file' "$tmp/o" || fail "$p: no warning: $(cat "$tmp/o")"
  [ ! -e "$r/$site.prev" ] && [ ! -e "$r/$site.new" ] && [ ! -e "$r/$site.pre-refresh" ] || fail "$p: temporary site files left after a rollback"
  pass "$p: a rejected re-render puts the previous site file back"

  r="$(mkroot oldforeign-$p "$p")"; printf 'HATAMOTO_TLS=internal\n' >> "$r/etc/default/hatamoto-install"; pair "$r" "$host"
  snap "$r"; refresh "$r" || fail "$p: refresh of a foreign file failed: $(cat "$tmp/o")"
  unchanged "$r" "$p foreign"
  pass "$p: a foreign site file is left alone"

  # a .prev left by a run that died after the swap is kept under the kept name, not left lying around
  r="$(mkroot oldstale-$p "$p")"; pair "$r" "$host"; printf 'HATAMOTO_TLS=internal\n' >> "$r/etc/default/hatamoto-install"
  printf '%s\n' '# Written by the Hatamoto installer.' '# Other names and bare addresses' > "$r/$site"; printf 'old\n' > "$r/$site.prev"
  refresh "$r" || fail "$p: refresh with a stale .prev failed: $(cat "$tmp/o")"
  [ ! -e "$r/$site.prev" ] && [ "$(cat "$r/$site.pre-refresh")" = old ] || fail "$p: a stale .prev was not moved to .pre-refresh"
  pass "$p: a stale .prev is moved to the kept name"
done

# --- TLS auto: the catch-all pair alone is enough; no pair, no timer
r="$(mkroot auto-apache apache)"; pair "$r" _default; snap "$r"
refresh "$r" || fail "apache auto: refresh failed: $(cat "$tmp/o")"
[ -s "$r/$u.timer" ] || fail "apache auto: no timer for the _default pair"
unchanged "$r" "apache auto"
r="$(mkroot auto-nginx nginx)"; snap "$r"
refresh "$r" || fail "nginx auto: refresh failed: $(cat "$tmp/o")"
[ ! -e "$r/$u.timer" ] || fail "nginx auto: timer without a pair"
[ ! -s "$tmp/calls" ] || fail "nginx auto: systemctl called without a pair: $(cat "$tmp/calls")"
unchanged "$r" "nginx auto"
pass "TLS auto: a timer for the catch-all pair, none without a pair"

# --- a waiting DNS switch: the script is refreshed, its state is not
for p in nginx apache; do
  r="$(mkroot dns-$p "$p")"; pair "$r" _default
  s="$r/var/lib/hatamoto-install"
  printf 'cms.example.com 203.0.113.7 auto -\n' > "$s/dns-pending"
  printf '3 1700000000\n' > "$s/dns-certbot-backoff"
  cp "$s/dns-pending" "$tmp/pending"; cp "$s/dns-certbot-backoff" "$tmp/backoff"
  echo stale > "$r/usr/local/lib/hatamoto/dns-switch.sh"
  snap "$r"
  refresh "$r" || fail "$p: refresh with a pending switch failed: $(cat "$tmp/o")"
  grep -q 'dns_backoff_due' "$r/usr/local/lib/hatamoto/dns-switch.sh" || fail "$p: dns-switch script not refreshed"
  grep -qx 'systemctl enable --now hatamoto-dns-switch.timer' "$tmp/calls" || fail "$p: dns-switch timer not enabled"
  cmp -s "$s/dns-pending" "$tmp/pending" || fail "$p: dns-pending changed"
  cmp -s "$s/dns-certbot-backoff" "$tmp/backoff" || fail "$p: the certbot backoff changed"
  unchanged "$r" "$p dns"
  grep -q 'dns-switch script: updated' "$tmp/o" || fail "$p: log: $(cat "$tmp/o")"
  pass "$p: a waiting DNS switch gets the new script and keeps its state"
done
r="$(mkroot dns-bad nginx)"; printf 'garbage\n' > "$r/var/lib/hatamoto-install/dns-pending"
refresh "$r" || fail "garbage dns-pending: refresh failed: $(cat "$tmp/o")"
grep -q 'ignoring .*dns-pending' "$tmp/o" || fail "no warning for a bad dns-pending: $(cat "$tmp/o")"
[ ! -e "$r/usr/local/lib/hatamoto/dns-switch.sh" ] || fail "dns-switch script written for a bad dns-pending"
pass "a bad dns-pending is ignored with a warning"

# --- Caddy boxes and unfinished installs get nothing
r="$(mkroot caddy caddy)"; pair "$r" "$host"
find "$r" -type f | sort > "$tmp/before"
refresh "$r" || fail "caddy: refresh failed: $(cat "$tmp/o")"
find "$r" -type f | sort | cmp -s - "$tmp/before" || fail "caddy: files changed"
[ ! -s "$tmp/calls" ] || fail "caddy: a command was called: $(cat "$tmp/calls")"
[ ! -s "$tmp/o" ] || fail "caddy: output: $(cat "$tmp/o")"
r="$(mkroot unfinished nginx)"; pair "$r" "$host"; rm "$r/var/lib/hatamoto-install/firstboot.done"
refresh "$r" || fail "unfinished: refresh failed: $(cat "$tmp/o")"
[ ! -e "$r/$u.timer" ] && [ ! -s "$tmp/calls" ] || fail "unfinished: something was installed"
pass "Caddy boxes and unfinished installs are left alone"

# --- a plain rerun of first boot (install.sh reaches it through the on-box script)
r="$(mkroot rerun nginx)"; pair "$r" "$host"; snap "$r"
: > "$tmp/calls"
envrun "$r" sh "$fb" first-boot > "$tmp/o" 2>&1 || fail "first-boot rerun failed: $(cat "$tmp/o")"
if ! { grep -q 'first boot already done' "$tmp/o" && grep -q 'refreshing scripts' "$tmp/o"; }; then fail "rerun log: $(cat "$tmp/o")"; fi
[ -s "$r/$u.timer" ] || fail "rerun: renewal timer not installed"
unchanged "$r" "rerun"
pass "a rerun of first boot refreshes an older install"

# --- install.sh set-domain with the domain the site already answers on
floor="$(cat "$here/MIN_CORE_VERSION")"
fakecore() { # fakecore ROOT: a core binary that answers the version floor check
  # shellcheck disable=SC2016 # the single-quoted script expands in the stub, not here
  printf '#!/bin/sh\ncase "$1" in version) echo "hatamoto %s (abc)" ;; *) echo "https://%s/k7qm-x2rf-9tdc" ;; esac\n' "$floor" "$host" > "$1/opt/hatamoto/bin/hatamoto"
  chmod +x "$1/opt/hatamoto/bin/hatamoto"
}
sdomain() { envrun "$1" HATAMOTO_PUBLIC_IP=203.0.113.7 sh "$tmp/asm/install.sh" set-domain "$host"; }
r="$(mkroot sd-nginx nginx)"; pair "$r" "$host"; mkdir -p "$r/opt/hatamoto/bin"; fakecore "$r"
echo stale > "$r/usr/local/lib/hatamoto/firstboot.sh"; snap "$r"; : > "$tmp/calls"
sdomain "$r" > "$tmp/o" 2>&1 || fail "set-domain with the current domain failed: $(cat "$tmp/o")"
if ! { grep -q 'already answers on' "$tmp/o" && grep -q 'refreshing scripts' "$tmp/o"; }; then fail "set-domain log: $(cat "$tmp/o")"; fi
cmp -s "$r/usr/local/lib/hatamoto/firstboot.sh" "$fb" || fail "on-box firstboot.sh not refreshed"
[ -s "$r/$u.timer" ] || fail "set-domain: renewal timer not installed"
unchanged "$r" "set-domain"
pass "set-domain with the current domain refreshes an older install"

r="$(mkroot sd-caddy caddy)"; mkdir -p "$r/opt/hatamoto/bin"; fakecore "$r"
: > "$tmp/calls"
sdomain "$r" > "$tmp/o" 2>&1 || fail "caddy set-domain failed: $(cat "$tmp/o")"
grep -q 'already answers on' "$tmp/o" || fail "caddy set-domain log: $(cat "$tmp/o")"
if grep -q 'refreshing scripts' "$tmp/o"; then fail "caddy: refresh output"; fi
[ ! -s "$tmp/calls" ] || fail "caddy set-domain called: $(cat "$tmp/calls")"
pass "set-domain on a Caddy box changes nothing"

echo "ok: test-refresh"
