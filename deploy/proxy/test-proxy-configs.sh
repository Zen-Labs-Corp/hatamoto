#!/usr/bin/env bash
# test-proxy-configs.sh - the shipped reverse-proxy files under deploy/proxy/ parse
# (caddy validate, nginx -t, apachectl configtest) and, in front of a stub upstream,
# forward what Hatamoto reads (Host, X-Forwarded-For/-Proto/-Host, the last two set even when forged), accept a 15 MiB body,
# keep the upstream's X-Frame-Options and stream /mcp. Needs docker, curl, openssl.
#
# Each proxy runs in the official image, pinned by digest (override with CADDY_IMAGE,
# NGINX_IMAGE, OLD_NGINX_IMAGE, NGINX118_IMAGE, HTTPD_IMAGE, STUB_IMAGE). The stub upstream owns the network namespace and
# publishes ports 80 and 443 on 127.0.0.1; the proxy joins it (--network container:), so the
# shipped 127.0.0.1:8090 upstream is used unmodified. Files go in with docker cp, never a
# bind mount (the snap-packaged docker cannot read /tmp, so staging is under $HOME).
# The shipped files are never edited: the copies get Caddy's test-only global options, the
# admin block uncommented and, for httpd, the modules the page tells you to enable.
#
# Caddy and Apache set no proxy body cap, so only nginx gets the 413 check (just above the
# shipped limit, read from the nginx file). A second nginx run adds a file in /etc/nginx/hatamoto.d/ that raises the limit
# past that size and expects the same body to reach the stub. The nginx file listens on IPv6 too (a real request over [::1] reaches the stub; also checked
# in /proc/net/tcp6 of the proxy container) and refuses unknown names: connection closed on port
# 80 (curl 52), handshake refused on 443 with an unknown or no SNI (curl 35).
#
# The docs drift check also proves statically that every 443 block of the nginx and Apache
# files and recipes carries the three TLS lines (the live rows below cannot: the images' OpenSSL
# refuses TLS 1.0 and 1.1 by itself).
# Every proxy must refuse TLS 1.0 and 1.1 (server alert) and accept 1.2 and 1.3. When the host
# openssl cannot offer 1.0 or 1.1 the row prints SKIP, which does not fail the run; the 1.2 and
# 1.3 rows are the positive controls and always count. The commented pre-1.19.4 nginx variant
# is uncommented and parse-checked on nginx 1.22 and on nginx 1.18 (Ubuntu 22.04 ships 1.18,
# which has no ssl_reject_handshake). The shipped file itself needs nginx 1.19.4, so it has no 1.18 row.
#
# The "Without a domain" recipes on the nginx and Apache pages (nginx-ip and apache-ip blocks)
# are parse-checked too, with a self-signed certificate at the paths they name.
#
# Apache has no 444: unknown names on 80 and 443 must get 403 without reaching the stub. Dot
# paths (/.env, //.git/config, an encoded /%2e%65nv, /.git;x/config, /.well-known/../.env, and
# non-first segments /a/.env, /a/.git/config, /.well-known/.env; sent with --path-as-is) get 404
# on nginx and 403 on Apache, while /.well-known/security.txt and /.well-known/acme-challenge/x
# reach the stub on both. A second Apache run stages /etc/apache2/hatamoto.d/ with a RequestHeader that must
# reach the stub, and the plain run must not show it.
#
# The docs drift check runs first and needs no docker. It also checks that the Compose
# snippets on the Caddy, nginx and Apache pages pin the image tags this script tests.
# Without docker: SKIP + exit 0, unless HATAMOTO_REQUIRE_DOCKER=1 (CI), which makes it an error.
# row never fails, so the A && row ok || row FAIL pairs below are if-then-else.
# shellcheck disable=SC2015
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/../.." && pwd)

CADDY_DEFAULT=caddy:2.11.9@sha256:4851e54a46b206517c574821bb5cc67f170d2156041e9fbc4c9193b45e84a75b
NGINX_DEFAULT=nginx:1.30.8@sha256:755983e0e0e568e4c86297cc91485d7a6f9fb73e42d8a19cdba3eac9e8b8cfc9
HTTPD_DEFAULT=httpd:2.4.71@sha256:eef26a140e2817b6d9fa9b9eba883eb79b5a40032ca988503c8f7e40f90d0959
CADDY_IMAGE=${CADDY_IMAGE:-$CADDY_DEFAULT}
NGINX_IMAGE=${NGINX_IMAGE:-$NGINX_DEFAULT}
HTTPD_IMAGE=${HTTPD_IMAGE:-$HTTPD_DEFAULT}
OLD_NGINX_IMAGE=${OLD_NGINX_IMAGE:-nginx:1.22.1@sha256:fc5f5fb7574755c306aaf88456ebfbe0b006420a184d52b923d2f0197108f6b7}
NGINX118_IMAGE=${NGINX118_IMAGE:-nginx:1.18@sha256:e90ac5331fe095cea01b121a3627174b2e33e06e83720e9a934c7b8ccc9c55a0}
STUB_IMAGE=${STUB_IMAGE:-python:3.15.2-alpine@sha256:0f9552bb28711333da16915ec146f5e6bb44a7fdac9ced15dc17c2e0206346dd}

fail() { echo "FAIL: $*" >&2; exit 1; }

# Drift check: the full config on each docs page is the shipped file, byte for byte. It runs
# before the docker probe, so it is enforced where docker is missing too. DOCS_OPERATE_DIR
# points it at another copy of the pages (used to test the check itself).
w0=$(mktemp -d)
trap 'rm -rf "$w0"' EXIT

# block <page> <tag>: the one fenced block with that language tag, de-indented by its
# opening fence's indent. Exit 2 unless exactly one exists.
block() {
  awk -v tag="$2" '
    function lead(s) { match(s, /^ */); return RLENGTH }
    !inb && /^ *```[A-Za-z0-9_+.-]*[ \t]*$/ { t = $0; sub(/^ *```/, "", t); sub(/[ \t]*$/, "", t)
      ind = lead($0); inb = 1; keep = (t == tag); if (keep) n++; next }
    inb && /^ *```[ \t]*$/ { inb = 0; next }
    inb && keep { l = $0; if (substr(l, 1, ind) ~ /^ *$/) l = substr(l, ind + 1); print l }
    END { exit (n == 1 ? 0 : 2) }' "$1"
}
# tls_lines KIND FILE COUNT: every 443 server block (nginx: a server with a "listen ... 443"
# line; Apache: a <VirtualHost *:443>) carries the three TLS lines below, and there are COUNT
# of them. Static, because the images' OpenSSL refuses TLS 1.0/1.1 even without these lines.
TLS_NGINX_P='ssl_protocols TLSv1.2 TLSv1.3;'
TLS_NGINX_C='ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305;'
TLS_NGINX_H='ssl_prefer_server_ciphers off;'
TLS_APACHE_P='SSLProtocol -all +TLSv1.2 +TLSv1.3'
TLS_APACHE_C='SSLCipherSuite ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305'
TLS_APACHE_H='SSLHonorCipherOrder off'
tls_lines() {
  local kind=$1 file=$2 want=$3 p c h
  if [ "$kind" = nginx ]; then p=$TLS_NGINX_P c=$TLS_NGINX_C h=$TLS_NGINX_H; else p=$TLS_APACHE_P c=$TLS_APACHE_C h=$TLS_APACHE_H; fi
  awk -v kind="$kind" -v want="$want" -v p="$p" -v c="$c" -v h="$h" '
    function close_block() { if (inb && is443) { n++; if (!(hp && hc && hh)) { bad++; printf "FAIL: %s: 443 block at line %d lacks a TLS line\n", FILENAME, start > "/dev/stderr" } } inb = 0 }
    { line = $0; sub(/^[ \t]+/, "", line); sub(/[ \t]+$/, "", line) }
    kind == "nginx" && line == "server {" { close_block(); inb = 1; is443 = hp = hc = hh = 0; start = NR }
    kind == "apache" && line ~ /^<VirtualHost / { close_block(); inb = 1; hp = hc = hh = 0; start = NR; is443 = (line ~ /:443>$/) }
    inb && kind == "nginx" && line ~ /^listen .*443( |;)/ { is443 = 1 }
    inb && line == p { hp = 1 }
    inb && line == c { hc = 1 }
    inb && line == h { hh = 1 }
    kind == "nginx" && /^}/ { close_block() }
    kind == "apache" && line == "</VirtualHost>" { close_block() }
    END { if (n != want) { printf "FAIL: %s: %d 443 blocks, want %d\n", FILENAME, n, want > "/dev/stderr"; exit 1 } exit (bad ? 1 : 0) }' "$file"
}
drift_check() {
  local d=${DOCS_OPERATE_DIR:-$root/docs/site/operate} page tag file
  while read -r page tag file; do
    [ -f "$d/$page" ] || fail "$page: page not found in $d"
    block "$d/$page" "$tag" >"$w0/blk" || fail "$page: want exactly one \`\`\`$tag block"
    cmp -s "$w0/blk" "$root/$file" || { diff -u "$root/$file" "$w0/blk" >&2 || true; fail "$page \`\`\`$tag block differs from $file"; }
  done <<'LIST'
reverse-proxy-caddy.md caddyfile deploy/proxy/caddy/Caddyfile
reverse-proxy-nginx.md nginx deploy/proxy/nginx/hatamoto.conf
reverse-proxy-apache.md apache deploy/proxy/apache/hatamoto.conf
LIST
  ! grep -qE '^ *```(caddyfile|nginx|apache)[ \t]*$' "$d/reverse-proxy-tls.md" 2>/dev/null || fail "reverse-proxy-tls.md carries a full config block"
  # the Compose snippets pin the tags this script tests (the part before the digest)
  grep -q "image: ${CADDY_DEFAULT%%@*}\$" "$d/reverse-proxy-caddy.md" || fail "reverse-proxy-caddy.md: Compose image is not ${CADDY_DEFAULT%%@*}"
  grep -q "image: ${NGINX_DEFAULT%%@*}\$" "$d/reverse-proxy-nginx.md" || fail "reverse-proxy-nginx.md: Compose image is not ${NGINX_DEFAULT%%@*}"
  grep -q "FROM ${HTTPD_DEFAULT%%@*}\$" "$d/reverse-proxy-apache.md" || fail "reverse-proxy-apache.md: Dockerfile is not FROM ${HTTPD_DEFAULT%%@*}"
  echo "ok: Compose snippets pin the tested image tags"
  # self-test: a one-byte change must be caught
  sed '/^ *```nginx[ \t]*$/,/^ *```[ \t]*$/s/example\.com/example.org/' "$d/reverse-proxy-nginx.md" >"$w0/neg.md"
  block "$w0/neg.md" nginx | cmp -s - "$root/deploy/proxy/nginx/hatamoto.conf" && fail "drift check missed a changed byte"
  echo "ok: doc blocks equal deploy/proxy files"
  # the TLS floor is in every 443 block of the files and of the no-domain recipes
  tls_lines nginx "$root/deploy/proxy/nginx/hatamoto.conf" 3 || fail "nginx file: TLS lines"
  tls_lines apache "$root/deploy/proxy/apache/hatamoto.conf" 3 || fail "Apache file: TLS lines"
  block "$d/reverse-proxy-nginx.md" nginx-ip >"$w0/ip" || fail "nginx page: want exactly one \`\`\`nginx-ip block"
  tls_lines nginx "$w0/ip" 1 || fail "nginx-ip recipe: TLS lines"
  block "$d/reverse-proxy-apache.md" apache-ip >"$w0/ip" || fail "Apache page: want exactly one \`\`\`apache-ip block"
  tls_lines apache "$w0/ip" 1 || fail "apache-ip recipe: TLS lines"
  # self-test: dropping any one TLS line from the first 443 block must be caught
  local pat
  for pat in 'ssl_protocols' 'ssl_ciphers' 'ssl_prefer_server_ciphers'; do
    sed "0,/^ *$pat /{/^ *$pat /d}" "$root/deploy/proxy/nginx/hatamoto.conf" >"$w0/neg.conf"
    ! tls_lines nginx "$w0/neg.conf" 3 2>/dev/null || fail "TLS check missed a removed $pat line"
  done
  for pat in 'SSLProtocol' 'SSLCipherSuite' 'SSLHonorCipherOrder'; do
    sed "0,/^ *$pat /{/^ *$pat /d}" "$root/deploy/proxy/apache/hatamoto.conf" >"$w0/neg.conf"
    ! tls_lines apache "$w0/neg.conf" 3 2>/dev/null || fail "TLS check missed a removed $pat line"
  done
  echo "ok: every 443 block carries the TLS lines"
}
drift_check

DOCKER_MODE=""
if docker info >/dev/null 2>&1; then DOCKER_MODE=plain
elif sg docker -c 'docker info' >/dev/null 2>&1; then DOCKER_MODE=sg
fi
if [ -z "$DOCKER_MODE" ]; then
  echo "SKIP: docker is not usable here (docker info fails, also through sg docker): proxy config test not run" >&2
  [ "${HATAMOTO_REQUIRE_DOCKER:-0}" != 1 ] || exit 1
  exit 0
fi
d() {
  if [ "$DOCKER_MODE" = sg ]; then sg docker -c "$(printf '%q ' docker "$@")"; else docker "$@"; fi
}

label="hatamoto-proxy-test=$$-$RANDOM"
w=$(mktemp -d "$HOME/hatamoto-proxy-test.XXXXXX")
cleanup() {
  local c
  for c in $(d ps -aq --filter "label=$label"); do d rm -f "$c" >/dev/null 2>&1 || true; done
  rm -rf "$w" "$w0"
}
trap cleanup EXIT

# Test certificate for the paths the nginx and Apache files reference.
mkdir -p "$w/le/live/example.com"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=example.com \
  -addext subjectAltName=DNS:example.com,DNS:www.example.com \
  -keyout "$w/le/live/example.com/privkey.pem" -out "$w/le/live/example.com/fullchain.pem" 2>/dev/null

# Stub upstream: echoes the request headers it saw and the body size.
cat >"$w/stub.py" <<'EOF'
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def body_len(self):
        n = 0
        if self.headers.get("Transfer-Encoding", "").lower() == "chunked":
            while True:
                size = int(self.rfile.readline().split(b";")[0], 16)
                if size == 0:
                    self.rfile.readline()
                    return n
                n += len(self.rfile.read(size))
                self.rfile.readline()
        left = int(self.headers.get("Content-Length") or 0)
        while left > 0:
            chunk = self.rfile.read(min(left, 1 << 20))
            if not chunk:
                break
            left -= len(chunk)
            n += len(chunk)
        return n

    def handle_any(self):
        n = self.body_len()
        if self.path.startswith("/mcp"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(b"data: one\n\n")
            self.wfile.flush()
            time.sleep(3)
            self.wfile.write(b"data: two\n\n")
            self.wfile.flush()
            self.close_connection = True
            return
        lines = [k.lower() + ": " + v for k, v in self.headers.items()]
        lines.append("body-bytes: %d" % n)
        out = ("\n".join(lines) + "\n").encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain")
        self.send_header("X-Frame-Options", "SAMEORIGIN")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    do_GET = do_POST = do_PUT = handle_any


ThreadingHTTPServer(("127.0.0.1", 8090), H).serve_forever()
EOF

# Copies of the shipped files. Admin variant: uncomment the block between the markers.
uncomment='/# BEGIN large admin uploads/,/# END large admin uploads/{/# BEGIN\|# END/!s/^\( *\)# /\1/}'
mkdir -p "$w/caddy" "$w/nginx" "$w/apache"
{ printf '{\n    local_certs\n    skip_install_trust\n    admin off\n}\n\n'; cat "$root/deploy/proxy/caddy/Caddyfile"; } >"$w/caddy/Caddyfile"
cp "$root/deploy/proxy/nginx/hatamoto.conf" "$w/nginx/hatamoto.conf"
sed "$uncomment" "$root/deploy/proxy/nginx/hatamoto.conf" >"$w/nginx/hatamoto-admin.conf"
cp "$root/deploy/proxy/apache/hatamoto.conf" "$w/apache/hatamoto.conf"
sed "$uncomment" "$root/deploy/proxy/apache/hatamoto.conf" >"$w/apache/hatamoto-admin.conf"
: >"$w/nginx/default.conf"
block "$root/docs/site/operate/reverse-proxy-nginx.md" nginx-ip >"$w/nginx/ip.conf" || fail "nginx page: want exactly one \`\`\`nginx-ip block"
block "$root/docs/site/operate/reverse-proxy-apache.md" apache-ip >"$w/apache/ip.conf" || fail "Apache page: want exactly one \`\`\`apache-ip block"
# Self-signed certificate for the no-domain recipes, at the paths those blocks use.
mkdir -p "$w/nginx-etc/ssl" "$w/apache-etc/ssl"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=192.168.1.20 -addext subjectAltName=IP:192.168.1.20 \
  -keyout "$w/nginx-etc/ssl/hatamoto.key" -out "$w/nginx-etc/ssl/hatamoto.crt" 2>/dev/null
cp "$w/nginx-etc/ssl/"* "$w/apache-etc/ssl/"
# nginx before 1.19.4: drop ssl_reject_handshake and uncomment the alternative between its markers.
sed -e '/ssl_reject_handshake on;/d' \
  -e '/# BEGIN nginx before 1.19.4/,/# END nginx before 1.19.4/{/# BEGIN\|# END/!s/^\( *\)# /\1/}' \
  "$root/deploy/proxy/nginx/hatamoto.conf" >"$w/nginx/hatamoto-old.conf"
cmp -s "$w/nginx/hatamoto.conf" "$w/nginx/hatamoto-old.conf" && fail "pre-1.19.4 block not found in the nginx file"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=catch-all.invalid \
  -keyout "$w/nginx-etc/ssl/catch-all.key" -out "$w/nginx-etc/ssl/catch-all.crt" 2>/dev/null
# hatamoto.d override: a file that raises the body limit (nginx) or sets a request header (Apache).
mkdir -p "$w/nginx-d" "$w/apache-d/hatamoto.d"
echo 'RequestHeader set X-Hatamoto-D override' >"$w/apache-d/hatamoto.d/50-test.conf"
cmp -s "$w/nginx/hatamoto.conf" "$w/nginx/hatamoto-admin.conf" && fail "admin block not found in the nginx file"
# The admin block overrides the server-level limit, so it must not be smaller.
srv_mb="$(sed -n 's/^    client_max_body_size \([0-9]*\)m;.*/\1/p' "$root/deploy/proxy/nginx/hatamoto.conf" | head -n1)"
adm_mb="$(sed -n 's/^ *client_max_body_size \([0-9]*\)m;.*/\1/p' "$w/nginx/hatamoto-admin.conf" | tail -n1)"
[ -n "$srv_mb" ] && [ "${adm_mb:-0}" -ge "$srv_mb" ] || fail "nginx admin block limit (${adm_mb:-none}m) is below the server limit (${srv_mb:-none}m)"
# Test bodies derive from the shipped limit: over_mb is just above it, the hatamoto.d file raises it past over_mb.
over_mb=$((srv_mb + 1)); over_bytes=$((over_mb * 1048576))
echo "client_max_body_size $((over_mb + 5))m;" >"$w/nginx-d/50-test.conf"
cmp -s "$w/apache/hatamoto.conf" "$w/apache/hatamoto-admin.conf" && fail "admin block not found in the Apache file"
# httpd: the official httpd.conf with the modules the page tells you to enable, the
# listener, and the shipped file included.
d run --rm "$HTTPD_IMAGE" cat /usr/local/apache2/conf/httpd.conf >"$w/apache/httpd.conf"
for m in ssl socache_shmcb proxy proxy_http headers deflate filter; do
  sed -i "s|^#\(LoadModule ${m}_module \)|\1|" "$w/apache/httpd.conf"
done
printf 'Listen 443\nServerName localhost\nInclude conf/extra/hatamoto.conf\n' >>"$w/apache/httpd.conf"

bad=0
row() { # row LEG CHECK ok|FAIL|SKIP   (SKIP does not fail the run)
  printf '%-8s %-34s %s\n' "$1" "$2" "$3"
  [ "$3" = ok ] || [ "$3" = SKIP ] || bad=1
}

# tls_probe PORT VERSION: prints ok (handshake done), refused (server alert), skip (this
# openssl cannot offer VERSION: client-side refusal only) or other (anything else, a failure). OPENSSL_CONF=/dev/null and SECLEVEL=0 let it speak TLS 1.0/1.1.
tls_probe() {
  local o
  o=$(OPENSSL_CONF=/dev/null openssl s_client -connect "127.0.0.1:$1" -servername example.com "-$2" \
        -cipher 'ALL:@SECLEVEL=0' </dev/null 2>&1) || true
  if grep -q '^New, TLSv1' <<<"$o"; then echo ok
  elif grep -q 'alert protocol version' <<<"$o"; then echo refused
  elif grep -qiE 'no protocols available|unknown option|option unknown' <<<"$o"; then echo skip
  else echo other; fi
}

# run_once IMAGE FILES... -- CMD...: create, copy, start attached; exit code is the result.
run_once() {
  local image=$1 c rc=0 spec; shift
  local -a files=()
  while [ "$1" != -- ]; do files+=("$1"); shift; done
  shift
  c=$(d create --label "$label" "$image" "$@")
  for spec in "${files[@]}"; do d cp "${spec%%=*}" "$c:${spec#*=}" >/dev/null; done
  d start -a "$c" >"$w/parse.log" 2>&1 || rc=$?
  [ "$rc" = 0 ] || sed 's/^/    /' "$w/parse.log" >&2
  d rm -f "$c" >/dev/null
  return "$rc"
}

parse() { # parse LEG CHECK IMAGE FILES... -- CMD...
  local leg=$1 check=$2; shift 2
  if run_once "$@"; then row "$leg" "$check" ok; else row "$leg" "$check" FAIL; fi
}

caddy_cmd=(caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile)
parse caddy "parse Caddyfile" "$CADDY_IMAGE" "$w/caddy/Caddyfile=/etc/caddy/Caddyfile" -- "${caddy_cmd[@]}"
for v in hatamoto hatamoto-admin; do
  parse nginx "nginx -t ($v)" "$NGINX_IMAGE" "$w/nginx/$v.conf=/etc/nginx/conf.d/hatamoto.conf" \
    "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/le=/etc/letsencrypt" -- nginx -t
  [ "$v" != hatamoto ] || parse nginx "nginx -t (1.22, $v)" "$OLD_NGINX_IMAGE" "$w/nginx/$v.conf=/etc/nginx/conf.d/hatamoto.conf" \
    "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/le=/etc/letsencrypt" -- nginx -t
  parse apache "configtest ($v)" "$HTTPD_IMAGE" "$w/apache/$v.conf=/usr/local/apache2/conf/extra/hatamoto.conf" \
    "$w/apache/httpd.conf=/usr/local/apache2/conf/httpd.conf" "$w/le=/etc/letsencrypt" -- apachectl configtest
done
# Without a domain: the recipe replaces the domain file, with no Let's Encrypt certificate.
parse nginx "nginx -t (no domain)" "$NGINX_IMAGE" "$w/nginx/ip.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/nginx-etc/ssl=/etc/nginx/ssl" -- nginx -t
parse nginx "nginx -t (1.22, no domain)" "$OLD_NGINX_IMAGE" "$w/nginx/ip.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/nginx-etc/ssl=/etc/nginx/ssl" -- nginx -t
parse nginx "nginx -t (1.22, pre-1.19.4)" "$OLD_NGINX_IMAGE" "$w/nginx/hatamoto-old.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/le=/etc/letsencrypt" "$w/nginx-etc/ssl=/etc/nginx/ssl" -- nginx -t
parse nginx "nginx -t (1.18, no domain)" "$NGINX118_IMAGE" "$w/nginx/ip.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/nginx-etc/ssl=/etc/nginx/ssl" -- nginx -t
parse nginx "nginx -t (1.18, pre-1.19.4)" "$NGINX118_IMAGE" "$w/nginx/hatamoto-old.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/le=/etc/letsencrypt" "$w/nginx-etc/ssl=/etc/nginx/ssl" -- nginx -t
parse apache "configtest (no domain)" "$HTTPD_IMAGE" "$w/apache/ip.conf=/usr/local/apache2/conf/extra/hatamoto.conf" \
  "$w/apache/httpd.conf=/usr/local/apache2/conf/httpd.conf" "$w/apache-etc=/etc/apache2" -- apachectl configtest

# v6req PORT: GET /x over [::1]:PORT with Host example.com (TLS with SNI example.com on 443); prints the reply.
v6req='
import socket, ssl, sys
port = int(sys.argv[1])
s = socket.create_connection(("::1", port), timeout=5)
if port == 443:
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    s = ctx.wrap_socket(s, server_hostname="example.com")
s.sendall(b"GET /x HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n")
buf = b""
while True:
    b = s.recv(65536)
    if not b:
        break
    buf += b
sys.stdout.write(buf.decode("latin1").replace("\r", ""))
'

# live LEG IMAGE MODE FILES... -- CMD...   MODE: no | 413 (over_mb is refused) | override (over_mb passes)
live() {
  local leg=$1 image=$2 mode=$3 rc stub proxy p80 p443 i out code spec; shift 3
  local -a files=()
  while [ "$1" != -- ]; do files+=("$1"); shift; done
  shift
  stub=$(d create --label "$label" --sysctl net.ipv6.conf.all.disable_ipv6=0 -p 127.0.0.1::80 -p 127.0.0.1::443 "$STUB_IMAGE" python /stub.py)
  d cp "$w/stub.py" "$stub:/stub.py" >/dev/null
  d start "$stub" >/dev/null
  p443=$(d port "$stub" 443/tcp | head -1 | sed 's/.*://')
  p80=$(d port "$stub" 80/tcp | head -1 | sed 's/.*://')
  proxy=$(d create --label "$label" --network "container:$stub" "$image" "$@")
  for spec in "${files[@]}"; do d cp "${spec%%=*}" "$proxy:${spec#*=}" >/dev/null; done
  d start "$proxy" >/dev/null
  c() {
    curl -sk --connect-to "example.com:443:127.0.0.1:$p443" --connect-to "www.example.com:443:127.0.0.1:$p443" \
      --connect-to "example.com:80:127.0.0.1:$p80" \
      --connect-to "unknown.test:443:127.0.0.1:$p443" --connect-to "unknown.test:80:127.0.0.1:$p80" "$@"
  }
  for i in $(seq 100); do
    c -fs -o /dev/null https://example.com/ 2>/dev/null && break
    [ "$i" -lt 100 ] || { d logs "$proxy" >&2 || true; d rm -f "$proxy" "$stub" >/dev/null; fail "$leg: proxy did not answer"; }
    sleep 0.2
  done

  : >"$w/hdr"
  out=$(c -D "$w/hdr" -H 'X-Forwarded-For: 198.51.100.9' -H 'X-Forwarded-Proto: http' -H 'X-Forwarded-Host: evil.test' https://example.com/ | tr -d '\r' || true)
  first=$out
  tr -d '\r' <"$w/hdr" >"$w/hdr.clean"
  [ "$(grep -c '^host: example.com$' <<<"$out")" = 1 ] && row "$leg" "host" ok || row "$leg" "host" FAIL
  [ "$(grep -c '^x-forwarded-proto:' <<<"$out")" = 1 ] && grep -q '^x-forwarded-proto: https$' <<<"$out" \
    && row "$leg" "x-forwarded-proto https once" ok || row "$leg" "x-forwarded-proto https once" FAIL
  [ "$(grep -c '^x-forwarded-host:' <<<"$out")" = 1 ] && grep -q '^x-forwarded-host: example.com$' <<<"$out" && row "$leg" "x-forwarded-host" ok || row "$leg" "x-forwarded-host" FAIL
  xff=$(grep '^x-forwarded-for:' <<<"$out" | sed 's/.*: //; s/.*, *//' || true)
  if grep -qE '^[0-9a-fA-F.:]+$' <<<"$xff" && [ "$xff" != 198.51.100.9 ]; then row "$leg" "x-forwarded-for appended" ok
  else row "$leg" "x-forwarded-for appended" FAIL; fi
  [ "$(grep -ci '^x-frame-options:' "$w/hdr.clean")" = 1 ] && grep -qi '^x-frame-options: SAMEORIGIN$' "$w/hdr.clean" \
    && row "$leg" "x-frame-options once" ok || row "$leg" "x-frame-options once" FAIL

  out=$(head -c 15728640 /dev/zero | c --data-binary @- https://example.com/ || true)
  grep -q '^body-bytes: 15728640$' <<<"$out" && row "$leg" "15 MiB body" ok || row "$leg" "15 MiB body" FAIL
  case $leg in
    apache.d) grep -q '^x-hatamoto-d: override$' <<<"$first" && row "$leg" "hatamoto.d applied" ok || row "$leg" "hatamoto.d applied" FAIL ;;
    apache) ! grep -q '^x-hatamoto-d:' <<<"$first" && row "$leg" "hatamoto.d absent" ok || row "$leg" "hatamoto.d absent" FAIL ;;
  esac
  case $leg:$mode in
    *:413)
      code=$(head -c "$over_bytes" /dev/zero | c --data-binary @- -o /dev/null -w '%{http_code}' https://example.com/ || true)
      [ "$code" = 413 ] && row "$leg" "$over_mb MiB body is 413" ok || row "$leg" "$over_mb MiB body is 413" FAIL ;;
    nginx*:override)
      out=$(head -c "$over_bytes" /dev/zero | c --data-binary @- https://example.com/ || true)
      grep -q "^body-bytes: $over_bytes\$" <<<"$out" && row "$leg" "$over_mb MiB body via hatamoto.d" ok || row "$leg" "$over_mb MiB body via hatamoto.d" FAIL ;;
  esac

  for v in tls1 tls1_1; do
    case $(tls_probe "$p443" "$v") in
      refused) row "$leg" "$v refused" ok ;;
      skip) row "$leg" "$v refused" SKIP ;;
      *) row "$leg" "$v refused" FAIL ;;
    esac
  done
  for v in tls1_2 tls1_3; do
    [ "$(tls_probe "$p443" "$v")" = ok ] && row "$leg" "$v accepted" ok || row "$leg" "$v accepted" FAIL
  done

  # A real IPv6 request from inside the shared network namespace: SNI and Host example.com.
  case $leg in
    nginx*)
      out=$(d exec "$stub" python -c "$v6req" 443 || true)
      grep -q '^body-bytes:' <<<"$out" && grep -q '^host: example.com$' <<<"$out" && row "$leg" "ipv6 https reaches app" ok || row "$leg" "ipv6 https reaches app" FAIL
      out=$(d exec "$stub" python -c "$v6req" 80 || true)
      head -1 <<<"$out" | grep -qE '^HTTP/1.1 (301|308) ' && grep -qi '^location: https://example.com/x' <<<"$out" && row "$leg" "ipv6 http redirects" ok || row "$leg" "ipv6 http redirects" FAIL ;;
  esac

  case $leg in
    nginx*)
      d exec "$proxy" cat /proc/net/tcp6 >"$w/tcp6" 2>/dev/null || : >"$w/tcp6"
      if awk '$4=="0A"{print $2}' "$w/tcp6" | grep -q ':0050$' && awk '$4=="0A"{print $2}' "$w/tcp6" | grep -q ':01BB$'; then
        row "$leg" "ipv6 listen 80 443" ok; else row "$leg" "ipv6 listen 80 443" FAIL; fi
      rc=0; c -o /dev/null http://unknown.test/ 2>/dev/null || rc=$?
      [ "$rc" = 52 ] && row "$leg" "catch-all http 444" ok || row "$leg" "catch-all http 444" FAIL
      rc=0; c -o /dev/null https://unknown.test/ 2>/dev/null || rc=$?
      [ "$rc" = 35 ] && row "$leg" "catch-all sni refused" ok || row "$leg" "catch-all sni refused" FAIL
      rc=0; c --http1.1 -o "$w/body" -H 'Host: unknown.test' https://example.com/ 2>/dev/null || rc=$?
      # curl sees the closed TLS connection as 52 or 56 depending on how it ends; any failure with no reply counts
      if [ "$rc" != 0 ] && [ ! -s "$w/body" ]; then row "$leg" "foreign Host on valid SNI 444" ok; else row "$leg" "foreign Host on valid SNI 444" FAIL; fi
      rc=0; curl -sk -o /dev/null "https://127.0.0.1:$p443/" 2>/dev/null || rc=$?
      [ "$rc" = 35 ] && row "$leg" "no-sni refused" ok || row "$leg" "no-sni refused" FAIL ;;
    apache*)
      code=$(c -o "$w/body" -w '%{http_code}' http://unknown.test/ || true)
      if [ "$code" = 403 ] && ! grep -q '^body-bytes:' "$w/body"; then row "$leg" "catch-all http 403" ok; else row "$leg" "catch-all http 403" FAIL; fi
      code=$(c -o "$w/body" -w '%{http_code}' https://unknown.test/ || true)
      if [ "$code" = 403 ] && ! grep -q '^body-bytes:' "$w/body"; then row "$leg" "catch-all https 403" ok; else row "$leg" "catch-all https 403" FAIL; fi ;;
  esac

  # Hidden paths: nginx answers 404, Apache 403; /.well-known (except hidden parts below it) reaches the app.
  case $leg in nginx*) hid=404 ;; apache*) hid=403 ;; *) hid= ;; esac
  if [ -n "$hid" ]; then
    for p in //.git/config /.env /%2e%65nv /.git\;x/config /.well-known/../.env /a/.env /a/.git/config /.well-known/.env; do
      code=$(c --path-as-is -o "$w/hid" -w '%{http_code}' "https://example.com$p" || true)
      if [ "$code" = "$hid" ] && ! grep -q '^body-bytes:' "$w/hid"; then row "$leg" "hidden $p $hid" ok; else row "$leg" "hidden $p $hid" FAIL; fi
    done
    for p in /.well-known/security.txt /.well-known/acme-challenge/x; do
      out=$(c --path-as-is -w '\n%{http_code}' "https://example.com$p" || true)
      if grep -q '^body-bytes:' <<<"$out" && [ "$(tail -1 <<<"$out")" = 200 ]; then row "$leg" "$p reaches app" ok
      else row "$leg" "$p reaches app" FAIL; fi
    done
  fi

  out=$(c -N --max-time 2 -H 'Accept-Encoding: gzip' https://example.com/mcp || true)
  grep -q '^data: one' <<<"$out" && ! grep -q '^data: two' <<<"$out" \
    && row "$leg" "mcp streams, uncompressed" ok || row "$leg" "mcp streams, uncompressed" FAIL

  out=$(c -o /dev/null -w '%{http_code} %{redirect_url}' http://example.com/x || true)
  [[ "$out" =~ ^(301|308)\ https://example.com/x$ ]] && row "$leg" "http redirects" ok || row "$leg" "http redirects" FAIL
  out=$(c -o /dev/null -w '%{http_code} %{redirect_url}' https://www.example.com/x || true)
  [[ "$out" =~ ^(301|308)\ https://example.com/x$ ]] && row "$leg" "www redirects" ok || row "$leg" "www redirects" FAIL

  d rm -f "$proxy" "$stub" >/dev/null
}

live caddy "$CADDY_IMAGE" no "$w/caddy/Caddyfile=/etc/caddy/Caddyfile" -- \
  caddy run --config /etc/caddy/Caddyfile --adapter caddyfile
live nginx "$NGINX_IMAGE" 413 "$w/nginx/hatamoto.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/le=/etc/letsencrypt" -- nginx -g 'daemon off;'
live nginx.d "$NGINX_IMAGE" override "$w/nginx/hatamoto.conf=/etc/nginx/conf.d/hatamoto.conf" \
  "$w/nginx/default.conf=/etc/nginx/conf.d/default.conf" "$w/le=/etc/letsencrypt" "$w/nginx-d=/etc/nginx/hatamoto.d" -- nginx -g 'daemon off;'
live apache "$HTTPD_IMAGE" no "$w/apache/hatamoto.conf=/usr/local/apache2/conf/extra/hatamoto.conf" \
  "$w/apache/httpd.conf=/usr/local/apache2/conf/httpd.conf" "$w/le=/etc/letsencrypt" -- httpd-foreground
live apache.d "$HTTPD_IMAGE" override "$w/apache/hatamoto.conf=/usr/local/apache2/conf/extra/hatamoto.conf" \
  "$w/apache/httpd.conf=/usr/local/apache2/conf/httpd.conf" "$w/le=/etc/letsencrypt" "$w/apache-d=/etc/apache2" -- httpd-foreground

[ "$bad" = 0 ] || fail "proxy configs: see FAIL rows above"
echo "ok: proxy configs (caddy nginx apache)"
