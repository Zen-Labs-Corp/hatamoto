#!/usr/bin/env bash
# test-proxy-render.sh - the pure nginx and Apache renderers: TLS modes, old host redirect,
# the ACME location, no security headers, and the upstream directives of deploy/proxy.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok: $*"; }

bash "$here/build-install.sh" --out "$tmp/asm" >/dev/null
fbscript="$tmp/asm/firstboot.sh"

pure() { HATAMOTO_INSTALL_SOURCE_ONLY=1 sh -c '. "$1"; shift; "$@"' _ "$fbscript" "$@"; }
# render P HOST TLS [OLD] prints the site file
render() { pure fb_render_proxy "$@"; }

for p in nginx apache; do
  for m in auto internal off; do
    for old in "" old.example; do
      out="$(render "$p" h.example "$m" $old)"
      label="$p $m${old:+ with old host}"
      [ "$(printf '%s\n' "$out" | head -n 1)" = '# Written by the Hatamoto installer.' ] || fail "$label: marker line"
      printf '%s\n' "$out" | grep -q '/.well-known/acme-challenge/' || fail "$label: no ACME location"
      printf '%s\n' "$out" | grep -q '127.0.0.1:8090' || fail "$label: no upstream"
      case "$m" in
        auto)
          printf '%s\n' "$out" | grep -qE '(ssl_certificate|SSLCertificateFile) /etc/letsencrypt/live/h.example/fullchain.pem' || fail "$label: cert path"
          printf '%s\n' "$out" | grep -qE '(ssl_certificate_key|SSLCertificateKeyFile) /etc/letsencrypt/live/h.example/privkey.pem' || fail "$label: key path" ;;
        internal)
          printf '%s\n' "$out" | grep -qE '(ssl_certificate|SSLCertificateFile) /etc/ssl/hatamoto/h.example/fullchain.pem' || fail "$label: cert path"
          if printf '%s\n' "$out" | grep -q letsencrypt/live; then fail "$label: uses a certbot path"; fi ;;
        off)
          if printf '%s\n' "$out" | grep -qiE 'ssl|443'; then fail "$label: carries TLS"; fi ;;
      esac
      if [ -n "$old" ]; then
        printf '%s\n' "$out" | grep -q 'old.example' || fail "$label: old host missing"
        if [ "$m" = off ]; then want='http://h.example'; else want='https://h.example'; fi
        printf '%s\n' "$out" | grep -E '301|permanent' | grep -q "$want" || fail "$label: old host does not redirect to $want"
        if [ "$m" != off ]; then
          printf '%s\n' "$out" | grep -q "/$m/\|/hatamoto/old.example/\|live/old.example/" || fail "$label: old host cert path"
        fi
      elif printf '%s\n' "$out" | grep -q 'old.example'; then
        fail "$label: old host in a render without one"
      fi
      # an OLD equal to HOST adds nothing
      [ "$(render "$p" h.example "$m" h.example)" = "$(render "$p" h.example "$m")" ] || fail "$label: OLD == HOST changed the output"
      # Hatamoto sends its own security headers
      if printf '%s\n' "$out" | grep -qiE 'add_header|X-Frame-Options|Strict-Transport-Security|X-Content-Type-Options|Referrer-Policy'; then
        fail "$label: sets a security header"
      fi
      if printf '%s\n' "$out" | grep -qi http2; then fail "$label: http2 directive"; fi
    done
  done
done
pass "nginx and Apache renders: marker, TLS modes, ACME location, old host redirect, no security headers"

# has FILE LINE: the render in FILE has exactly this line (no pipe, grep -q would break it under pipefail)
has() { grep -qxF -- "$2" "$1"; }
render nginx h.example auto > "$tmp/r"; has "$tmp/r" $'\tserver_name h.example;' || fail "nginx server_name"
render nginx h.example auto old.example > "$tmp/r"
[ "$(grep -c 'listen 80' "$tmp/r")" = 1 ] || fail "nginx: one port 80 server in TLS mode"
render nginx h.example off old.example > "$tmp/r"; has "$tmp/r" $'\treturn 301 http://h.example$request_uri;' || fail "nginx off redirect"
render apache h.example auto old.example > "$tmp/r"; has "$tmp/r" $'\tServerAlias old.example' || fail "apache alias"
render apache h.example off > "$tmp/r"
[ "$(grep -c 'X-Forwarded-Proto "http"' "$tmp/r")" = 1 ] || fail "apache off protocol header"
render apache h.example auto > "$tmp/r"; has "$tmp/r" $'\tRequestHeader set X-Forwarded-Proto "https"' || fail "apache https protocol header"
pass "per-server details"

# --- helpers: body limit formula, cipher constant, version compare
for pair in 10:261 191:261 192:262 300:406 :261 abc:261 0:261; do
  [ "$(pure fb_proxy_body_mb "${pair%%:*}")" = "${pair##*:}" ] || fail "fb_proxy_body_mb ${pair%%:*}: want ${pair##*:}"
done
[ "$(pure eval 'printf %s "$PX_TLS_CIPHERS"')" = "$(grep -m1 -oE 'ssl_ciphers [^;]+' "$repo/deploy/proxy/nginx/hatamoto.conf" | cut -d' ' -f2)" ] || fail "PX_TLS_CIPHERS differs from deploy/proxy"
for v in 1.19.4 1.22.1 1.24.0; do pure fb_ver_ge "$v" 1.19.4 || fail "fb_ver_ge $v 1.19.4 should hold"; done
for v in 1.18.0 1.2 "" 1.x; do if pure fb_ver_ge "$v" 1.19.4; then fail "fb_ver_ge '$v' 1.19.4 should fail"; fi; done
pass "body limit formula, cipher constant, version compare"

# --- directives shared with deploy/proxy, compared on the auto render for example.com
norm() { sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]\{1,\}/ /g' -e 's/[[:space:]]*$//'; }
parity() { # parity PROXY FILE KEYS...: every upstream line of FILE is in the render
  local p="$1" file="$2" rendered line n=0; shift 2
  rendered="$(render "$p" example.com auto | norm)"
  while IFS= read -r line; do
    n=$((n + 1))
    printf '%s\n' "$rendered" | grep -qxF -- "$line" || fail "$p: line of deploy/proxy missing from the render: $line"
  done < <(norm < "$file" | awk -v keys=" $* " 'substr($0, 1, 1) != "#" { k = $1; if (index(keys, " " k " ")) print }' | sort -u)
  [ "$n" -gt 0 ] || fail "$p: no directive compared"
}
nginx_conf="$repo/deploy/proxy/nginx/hatamoto.conf"
apache_conf="$repo/deploy/proxy/apache/hatamoto.conf"
if [ ! -f "$nginx_conf" ] || [ ! -f "$apache_conf" ]; then
  echo "SKIP: deploy/proxy is absent (part proxy-docs not merged): directive parity not checked"
else
  parity nginx "$nginx_conf" proxy_pass proxy_http_version proxy_set_header client_max_body_size proxy_read_timeout \
    proxy_send_timeout proxy_buffering proxy_request_buffering gzip gzip_types gzip_proxied gzip_vary gzip_min_length \
    ssl_certificate ssl_certificate_key
  parity apache "$apache_conf" ProxyRequests ProxyPreserveHost ProxyPass ProxyPassReverse RequestHeader LimitRequestBody \
    ProxyTimeout AddOutputFilterByType SetEnv SSLEngine SSLCertificateFile SSLCertificateKeyFile
  pass "every upstream directive of deploy/proxy/{nginx,apache}/hatamoto.conf is rendered"
fi

echo "ok: test-proxy-render"
