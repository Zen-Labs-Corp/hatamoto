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
[ "$(grep -cxF $'\tlisten 80;' "$tmp/r")" = 1 ] || fail "nginx: one port 80 site server in TLS mode"
[ "$(grep -cxF $'\tlisten 80 default_server;' "$tmp/r")" = 1 ] || fail "nginx: one port 80 catch-all in TLS mode"
render nginx h.example off old.example > "$tmp/r"; has "$tmp/r" $'\treturn 301 http://h.example$request_uri;' || fail "nginx off redirect"
render apache h.example auto old.example > "$tmp/r"; has "$tmp/r" $'\tServerAlias old.example' || fail "apache alias"
render apache h.example off > "$tmp/r"
[ "$(grep -c 'X-Forwarded-Proto "http"' "$tmp/r")" = 1 ] || fail "apache off protocol header"
render apache h.example auto > "$tmp/r"; has "$tmp/r" $'\tRequestHeader set X-Forwarded-Proto "https"' || fail "apache https protocol header"
pass "per-server details"

# --- nginx hardening: catch-all, IPv6, TLS floor, body limit, include placement
# count FILE PATTERN: matching lines (grep -c exits 1 on zero, which set -e would trip on)
count() { grep -cE -- "$2" "$1" || true; }
# lineno FILE FIXED-LINE [N]: line number of the Nth exact match
lineno() { grep -nxF -- "$2" "$1" | sed -n "${3:-1}p" | cut -d: -f1; }
for m in auto internal off; do
  for old in "" old.example; do
    label="nginx $m${old:+ with old host}"
    render nginx h.example "$m" $old > "$tmp/r"
    [ "$(count "$tmp/r" '^	client_max_body_size ')" = 1 ] || fail "$label: client_max_body_size count"
    [ "$(count "$tmp/r" '^[[:space:]]*client_max_body_size ')" = 1 ] || fail "$label: client_max_body_size outside server level"
    has "$tmp/r" $'\tclient_max_body_size 406m;' || fail "$label: limit is not 406m at server level"
    first="$(lineno "$tmp/r" 'server {')"
    [ "$(lineno "$tmp/r" $'\tclient_max_body_size 406m;')" -gt "$first" ] || fail "$label: limit before the first server"
    loc="$(grep -nxF $'\tlocation / {' "$tmp/r" | cut -d: -f1 | while read -r n; do
      sed -n "$((n + 1))p" "$tmp/r" | grep -q 'proxy_pass' && echo "$n"; done)"
    [ -n "$loc" ] || fail "$label: no proxying location /"
    [ "$(lineno "$tmp/r" $'\tclient_max_body_size 406m;')" -lt "$loc" ] || fail "$label: limit after location /"
    [ "$(count "$tmp/r" '^		include /etc/nginx/hatamoto.d/\*.conf;$')" = 1 ] || fail "$label: include count or depth"
    [ "$(count "$tmp/r" 'include ')" = 1 ] || fail "$label: include outside location /"
    inc="$(lineno "$tmp/r" $'\t\tinclude /etc/nginx/hatamoto.d/*.conf;')"
    mcp="$(lineno "$tmp/r" $'\t\tlocation = /mcp {')"
    [ "$inc" -gt "$loc" ] && [ "$inc" -lt "$mcp" ] || fail "$label: include not between location / and the nested /mcp"
    [ "$(count "$tmp/r" '^	location = /mcp \{')" = 0 ] || fail "$label: /mcp is a sibling of location /"
    [ "$(count "$tmp/r" '^	listen 80 default_server;$')" = 1 ] || fail "$label: catch-all count"
    awk '/^server \{/ { blk = "" } { blk = blk $0 "\n" }
      /^\}/ { if (blk ~ /default_server/ && blk ~ /server_name/) bad = 1
               if (blk ~ /default_server/ && blk !~ /return 444;/) bad = 1
               if (blk ~ /server_name h\.example;/ && blk ~ /default_server/) bad = 1 }
      END { exit bad }' "$tmp/r" || fail "$label: catch-all has a server_name or no 444, or the site is default_server"
    case "$m" in
      off) [ "$(count "$tmp/r" 'return 444;')" = 1 ] || fail "$label: one 444 expected" ;;
      *)
        [ "$(count "$tmp/r" 'return 444;')" = 2 ] || fail "$label: two 444 expected"
        [ "$(count "$tmp/r" 'ssl_reject_handshake on;')" = 1 ] || fail "$label: one ssl_reject_handshake expected"
        [ "$(count "$tmp/r" 'ssl_protocols TLSv1.2 TLSv1.3;')" = "$(count "$tmp/r" '^	listen 443 ')" ] || fail "$label: TLS floor not in every 443 server"
        [ "$(count "$tmp/r" '^	ssl_ciphers ')" = "$(count "$tmp/r" '^	listen 443 ')" ] || fail "$label: ciphers not in every 443 server"
        [ "$(count "$tmp/r" '^	ssl_prefer_server_ciphers off;')" = "$(count "$tmp/r" '^	listen 443 ')" ] || fail "$label: ssl_prefer_server_ciphers not in every 443 server" ;;
    esac
    has "$tmp/r" $'\tlisten [::]:80 default_server;' || fail "$label: no IPv6 catch-all"
    # the port 80 catch-all answers ACME for any Host (certbot runs before the site names a new domain)
    cs="$(awk '/^server \{/ { blk = "" } { blk = blk $0 "\n" } /^\}/ { if (blk ~ /listen 80 default_server;/) printf "%s", blk }' "$tmp/r")"
    printf '%s\n' "$cs" | grep -qxF $'\tlocation /.well-known/acme-challenge/ {' || fail "$label: catch-all 80 has no ACME location"
    printf '%s\n' "$cs" | grep -qxF $'\t\troot /var/www/hatamoto-acme;' || fail "$label: catch-all 80 ACME root"
    printf '%s\n' "$cs" | grep -qxF $'\tlocation / {' || fail "$label: catch-all 80 has no refusing location /"
    printf '%s\n' "$cs" | grep -qxF $'\t\treturn 444;' || fail "$label: catch-all 80 does not refuse other paths"
    has "$tmp/r" $'\tlisten [::]:80;' || fail "$label: no IPv6 site listen"
    if [ "$m" != off ]; then
      has "$tmp/r" $'\tlisten [::]:443 ssl default_server;' || fail "$label: no IPv6 TLS catch-all"
      has "$tmp/r" $'\tlisten [::]:443 ssl;' || fail "$label: no IPv6 TLS site listen"
    fi
    PX_IPV6=0 render nginx h.example "$m" $old > "$tmp/r"
    [ "$(count "$tmp/r" '\[::\]')" = 0 ] || fail "$label: [::] with PX_IPV6=0"
    PXN_SSL_REJECT=0 render nginx h.example "$m" $old > "$tmp/r"
    if [ "$m" = off ]; then
      [ "$(count "$tmp/r" 'return 444;')" = 1 ] || fail "$label: PXN_SSL_REJECT=0 changes TLS off"
    else
      grep -qF '/etc/ssl/hatamoto/_default/fullchain.pem' "$tmp/r" || fail "$label: no _default certificate"
      grep -qF '/etc/ssl/hatamoto/_default/privkey.pem' "$tmp/r" || fail "$label: no _default key"
      [ "$(count "$tmp/r" 'ssl_reject_handshake')" = 0 ] || fail "$label: ssl_reject_handshake with PXN_SSL_REJECT=0"
      [ "$(count "$tmp/r" 'return 444;')" = 2 ] || fail "$label: two 444 expected with PXN_SSL_REJECT=0"
    fi
    PX_BODY_MB=406 render nginx h.example "$m" $old > "$tmp/r"
    has "$tmp/r" $'\tclient_max_body_size 406m;' || fail "$label: PX_BODY_MB ignored"
  done
done
pass "nginx: catch-all, IPv6, TLS floor, server-level limit, include inside location /"

# --- Apache hardening: catch-all, TLS floor, hidden-file block, include placement
for m in auto internal off; do
  for old in "" old.example; do
    label="apache $m${old:+ with old host}"
    render apache h.example "$m" $old > "$tmp/r"
    # vhost N of PORT (1-based) printed whole
    vhost() { awk -v port="$1" -v want="$2" '/^<VirtualHost / { on = ($0 == "<VirtualHost *:" port ">"); if (on) n++ }
      on && n == want { print } /^<\/VirtualHost>/ { on = 0 }' "$tmp/r"; }
    vhost 80 1 | grep -qxF $'\tServerName catch-all.invalid' || fail "$label: first *:80 is not the catch-all"
    vhost 80 1 | grep -qxF $'\t\tRequire all denied' || fail "$label: catch-all 80 does not deny"
    vhost 80 1 | grep -qxF $'\tAlias /.well-known/acme-challenge/ /var/www/hatamoto-acme/.well-known/acme-challenge/' || fail "$label: catch-all 80 has no ACME alias"
    vhost 80 1 | grep -qxF $'\t<Location "/.well-known/acme-challenge/">' || fail "$label: catch-all 80 does not grant the ACME path"
    vhost 80 1 | awk '/<Location "\/">/ { d = NR } /<Location "\/.well-known\/acme-challenge\/">/ { g = NR } END { exit !(d && g > d) }' || fail "$label: ACME grant must follow the deny"
    if [ "$m" != off ]; then
      vhost 443 1 | grep -qxF $'\tServerName catch-all.invalid' || fail "$label: first *:443 is not the catch-all"
      vhost 443 1 | grep -qxF $'\tSSLCertificateFile /etc/ssl/hatamoto/_default/fullchain.pem' || fail "$label: catch-all 443 does not use the _default pair"
      vhost 443 1 | grep -qxF $'\t\tRequire all denied' || fail "$label: catch-all 443 does not deny"
      nv="$(count "$tmp/r" '^<VirtualHost \*:443>')"
      [ "$(count "$tmp/r" '^	SSLProtocol -all \+TLSv1.2 \+TLSv1.3$')" = "$nv" ] || fail "$label: TLS floor not in every 443 vhost"
      for i in $(seq "$nv"); do
        v="$(vhost 443 "$i")"
        e="$(printf '%s\n' "$v" | grep -nxF $'\tSSLEngine on' | cut -d: -f1)"
        p="$(printf '%s\n' "$v" | grep -n '^	SSLProtocol ' | cut -d: -f1)"
        c="$(printf '%s\n' "$v" | grep -n '^	SSLCertificateFile ' | cut -d: -f1)"
        [ "$e" -lt "$p" ] && [ "$p" -lt "$c" ] || fail "$label: 443 vhost $i: SSLProtocol not between SSLEngine and SSLCertificateFile"
      done
    fi
    [ "$(count "$tmp/r" '^	IncludeOptional /etc/apache2/hatamoto.d/\*.conf$')" = 1 ] || fail "$label: IncludeOptional count"
    [ "$(grep -cxF $'\t<LocationMatch "/\\.(?!well-known(/|$))">' "$tmp/r")" = 1 ] || fail "$label: hidden-file block count"
    lm="$(lineno "$tmp/r" $'\t</LocationMatch>')"
    inc="$(lineno "$tmp/r" $'\tIncludeOptional /etc/apache2/hatamoto.d/*.conf')"
    aof="$(grep -n '^	AddOutputFilterByType ' "$tmp/r" | head -n 1 | cut -d: -f1)"
    pp="$(grep -n '^	ProxyPass "/mcp"' "$tmp/r" | head -n 1 | cut -d: -f1)"
    [ "$lm" -lt "$inc" ] && [ "$inc" -lt "$aof" ] && [ "$aof" -lt "$pp" ] || fail "$label: order LocationMatch < IncludeOptional < AddOutputFilterByType < ProxyPass"
    if grep -q LimitRequestBody "$tmp/r"; then fail "$label: LimitRequestBody"; fi
  done
done
pass "apache: catch-all, TLS floor, hidden-file block, IncludeOptional before ProxyPass"

# --- helpers: body limit formula, cipher constant, version compare
# MEDIA:AV:want. The limit follows the larger cap; an unset or invalid AV counts as 300.
for row in 10:10:261 191:10:261 192:10:262 300:10:406 10:300:406 10:0:406 10:abc:406 10:192:262 ::406 abc::406 0::406 00::406 08::406 010::406 0300::406 0192::406 0192:1:262; do
  IFS=: read -r pm pa pw <<EOR
$row
EOR
  [ "$(pure fb_proxy_body_mb "$pm" "$pa")" = "$pw" ] || fail "fb_proxy_body_mb '$pm' '$pa': want $pw"
done
# shellcheck disable=SC2016 # the single-quoted script expands in the child shell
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
    grep -qxF -- "$line" <<<"$rendered" || fail "$p: line of deploy/proxy missing from the render: $line"
  done < <(norm < "$file" | sed 's/^\(listen .*\) http2;$/\1;/' | awk -v keys=" $* " 'substr($0, 1, 1) != "#" { k = $1; if (index(keys, " " k " ")) print }' | sort -u)
  [ "$n" -gt 0 ] || fail "$p: no directive compared"
}
nginx_conf="$repo/deploy/proxy/nginx/hatamoto.conf"
apache_conf="$repo/deploy/proxy/apache/hatamoto.conf"
if [ ! -f "$nginx_conf" ] || [ ! -f "$apache_conf" ]; then
  echo "SKIP: deploy/proxy is absent (part proxy-docs not merged): directive parity not checked"
else
  parity nginx "$nginx_conf" proxy_pass proxy_http_version proxy_set_header proxy_read_timeout \
    proxy_send_timeout proxy_buffering proxy_request_buffering gzip gzip_types gzip_proxied gzip_vary gzip_min_length \
    ssl_certificate ssl_certificate_key listen return include ssl_protocols ssl_ciphers ssl_prefer_server_ciphers \
    ssl_reject_handshake
  parity apache "$apache_conf" ProxyRequests ProxyPreserveHost ProxyPass ProxyPassReverse RequestHeader LimitRequestBody \
    ProxyTimeout AddOutputFilterByType SetEnv SSLEngine SSLCertificateFile SSLCertificateKeyFile SSLProtocol \
    SSLCipherSuite SSLHonorCipherOrder IncludeOptional '<LocationMatch' Require
  pass "every upstream directive of deploy/proxy/{nginx,apache}/hatamoto.conf is rendered"
fi

echo "ok: test-proxy-render"
