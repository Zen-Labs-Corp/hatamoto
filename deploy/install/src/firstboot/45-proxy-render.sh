# Pure helpers and renderers for nginx and Apache 2.4 (HATAMOTO_PROXY). Caddy keeps
# fb_render_caddyfile in 40-firstboot.sh. The upstream directives (forwarded headers, body
# limit, compression, the /mcp stream) follow deploy/proxy/{nginx,apache}/hatamoto.conf.
# No http2 directive: its syntax differs between nginx releases. No security headers:
# Hatamoto sends its own.
#
# Renderer knobs (unset means the default; the callers probe the machine and set them):
#   PX_IPV6         1|0, default 1: nginx also listens on [::]
#   PXN_SSL_REJECT  1|0, default 1: the nginx 443 catch-all refuses the handshake
#                   (needs nginx >= 1.19.4); 0 serves the _default certificate instead
#   PX_BODY_MB      nginx request body limit in MiB, default fb_proxy_body_mb 10 (the 300 MB audio/video default sets the result, so the 10 only matters for a small MEDIA_MAX_AV_MB)
PROXY_ACME_ROOT=/var/www/hatamoto-acme
PXN_GZIP_TYPES="text/css text/javascript application/javascript application/json application/ld+json application/xml application/rss+xml application/atom+xml text/xsl text/plain image/svg+xml"
# TLS 1.2 ciphers of deploy/proxy/{nginx,apache}/hatamoto.conf (TLS 1.3 suites are the library defaults).
PX_TLS_CIPHERS="ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305"
PROXY_DEFAULT_CERT=_default # /etc/ssl/hatamoto/_default: throwaway pair of the catch-all

# fb_proxy_body_mb MEDIA_MB [AV_MB] prints the request body limit in MiB: the MCP upload of the
# larger of the two caps (base64, plus 1 MiB) or the WordPress import (256 MiB), whichever is
# larger, plus 5 MiB of room. Anything but a positive integer counts as the default (10 for
# MEDIA_MB, a stand-in below the real 100 MB maximum that the AV default outweighs; 300 for AV_MB).
fb_proxy_body_mb() {
  pbm_m="$1"
  case "$pbm_m" in "" | *[!0-9]* | 0) pbm_m=10 ;; esac
  pbm_m=${pbm_m#"${pbm_m%%[!0]*}"} # leading zeros are decimal, not octal, and 08 is no arithmetic
  [ -n "$pbm_m" ] || pbm_m=10
  pbm_a="${2:-}"
  case "$pbm_a" in "" | *[!0-9]* | 0) pbm_a=300 ;; esac
  pbm_a=${pbm_a#"${pbm_a%%[!0]*}"}
  [ -n "$pbm_a" ] || pbm_a=300
  [ "$pbm_a" -le "$pbm_m" ] || pbm_m=$pbm_a
  pbm_mcp=$(((pbm_m * 4 + 2) / 3 + 1))
  [ "$pbm_mcp" -ge 256 ] || pbm_mcp=256
  echo $((pbm_mcp + 5))
}

# fb_ver_ge A B: A >= B for dotted numeric versions; an empty or non-numeric A is older.
fb_ver_ge() {
  case "$1" in "" | *[!0-9.]*) return 1 ;; esac
  awk -v a="$1" -v b="$2" 'BEGIN { na = split(a, x, "."); nb = split(b, y, ".");
    for (i = 1; i <= 3; i++) { p = (i <= na) ? x[i] + 0 : 0; q = (i <= nb) ? y[i] + 0 : 0;
      if (p > q) exit 0; if (p < q) exit 1 } exit 0 }'
}

# fb_proxy_site P prints the installer-owned site file of the proxy (a server path).
fb_proxy_site() {
  case "$1" in
    nginx) echo /etc/nginx/sites-available/hatamoto ;;
    apache) echo /etc/apache2/sites-available/hatamoto.conf ;;
  esac
}

# fb_proxy_service P prints the systemd unit name of the proxy.
fb_proxy_service() {
  case "$1" in
    nginx) echo nginx ;;
    apache) echo apache2 ;;
  esac
}

# fb_proxy_certdir HOST TLS prints the directory with fullchain.pem and privkey.pem.
fb_proxy_certdir() {
  case "$2" in
    internal) echo "/etc/ssl/hatamoto/$1" ;;
    *) echo "/etc/letsencrypt/live/$1" ;;
  esac
}

# pxn_listen PORT [ssl] [default_server] prints the listen lines of a server: IPv4, and
# IPv6 unless PX_IPV6=0.
pxn_listen() {
  pxl_opts="${2:+ $2}${3:+ $3}"
  printf '\tlisten %s%s;\n' "$1" "$pxl_opts"
  [ "${PX_IPV6:-1}" != 1 ] || printf '\tlisten [::]:%s%s;\n' "$1" "$pxl_opts"
}

# pxn_tls prints the TLS floor of a 443 server (deploy/proxy order).
pxn_tls() {
  printf '\tssl_protocols TLSv1.2 TLSv1.3;\n\tssl_ciphers %s;\n\tssl_prefer_server_ciphers off;\n' "$PX_TLS_CIPHERS"
}

# pxn_catchall TLS prints the servers that answer every other name and bare addresses:
# connection closed (444), no certificate shown when the handshake can be refused.
# Deliberate difference from deploy/proxy: the port 80 catch-all still serves the ACME
# webroot for any Host, because certbot asks for a new domain before the site names it.
pxn_catchall() {
  printf '# Other names and bare addresses: connection closed, handshake refused.\n'
  printf '# Port 80 keeps the ACME path for any name: a new domain is validated before the site lists it.\n'
  printf '\nserver {\n'
  pxn_listen 80 "" default_server
  pxn_acme
  printf '\n\tlocation / {\n\t\treturn 444;\n\t}\n}\n'
  [ "$1" != off ] || return 0
  printf '\nserver {\n'
  pxn_listen 443 ssl default_server
  pxn_tls
  if [ "${PXN_SSL_REJECT:-1}" = 1 ]; then
    printf '\tssl_reject_handshake on;\n'
  else
    printf '\tssl_certificate /etc/ssl/hatamoto/%s/fullchain.pem;\n' "$PROXY_DEFAULT_CERT"
    printf '\tssl_certificate_key /etc/ssl/hatamoto/%s/privkey.pem;\n' "$PROXY_DEFAULT_CERT"
  fi
  printf '\treturn 444;\n}\n'
}

# pxn_upstream prints the proxied part of an nginx server block. The body limit is at server
# level and the hatamoto.d include one level down, so a file there can set its own limit.
# shellcheck disable=SC2016 # nginx variables ($host, $scheme) are printed literally
pxn_upstream() {
  printf '\t# Request body limit from MEDIA_MAX_SIZE_MB and MEDIA_MAX_AV_MB, with room for MCP uploads and imports.\n'
  printf '\t# Raise it in /etc/nginx/hatamoto.d/, not here: nginx refuses the same directive twice.\n'
  printf '\tclient_max_body_size %sm;\n\n' "${PX_BODY_MB:-$(fb_proxy_body_mb 10)}"
  printf '\tgzip on;\n\tgzip_vary on;\n\tgzip_types %s;\n\n' "$PXN_GZIP_TYPES"
  printf '\tproxy_http_version 1.1;\n\tproxy_set_header Connection "";\n'
  printf '\tproxy_set_header Host $host;\n'
  printf '\tproxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n'
  printf '\tproxy_set_header X-Forwarded-Proto $scheme;\n'
  printf '\tproxy_set_header X-Forwarded-Host $host;\n\n'
  printf '\tlocation / {\n\t\tproxy_pass http://127.0.0.1:%s;\n' "$APP_PORT"
  printf '\t\t# Files here may set client_max_body_size and proxy_*_timeout. Never proxy_set_header.\n'
  printf '\t\tinclude /etc/nginx/hatamoto.d/*.conf;\n\n'
  printf '\t\tlocation = /mcp {\n\t\t\tproxy_pass http://127.0.0.1:%s;\n' "$APP_PORT"
  printf '\t\t\tproxy_buffering off;\n\t\t\tproxy_read_timeout 3600s;\n\t\t\tgzip off;\n\t\t}\n\t}\n'
  printf '\n\t# Hidden files (/.env, /.git) never reach Hatamoto; /.well-known does (ACME, security.txt).\n'
  printf '\tlocation ~ /\\.(?!well-known(/|$)) {\n\t\treturn 404;\n\t}\n'
}

# pxn_acme prints the location every port 80 server keeps for certificate issue and renewal.
pxn_acme() {
  printf '\tlocation /.well-known/acme-challenge/ {\n\t\troot %s;\n\t}\n' "$PROXY_ACME_ROOT"
}

# fb_render_nginx HOST TLS [OLD] prints the nginx site file: HOST in front of the app.
# TLS is auto (certbot certificate), internal (self-signed) or off (plain http).
# A different OLD host redirects permanently to HOST.
# shellcheck disable=SC2016 # nginx variables ($request_uri) are printed literally
fb_render_nginx() {
  pxn_old=""
  if [ -n "${3:-}" ] && [ "$3" != "$1" ]; then pxn_old="$3"; fi
  printf '# Written by the Hatamoto installer.\n'
  pxn_catchall "$2"
  if [ "$2" = off ]; then
    printf '\nserver {\n'
    pxn_listen 80
    printf '\tserver_name %s;\n\n' "$1"
    pxn_acme
    printf '\n'
    pxn_upstream
    printf '}\n'
    if [ -n "$pxn_old" ]; then
      printf '\nserver {\n'
      pxn_listen 80
      printf '\tserver_name %s;\n\treturn 301 http://%s$request_uri;\n}\n' "$pxn_old" "$1"
    fi
    return 0
  fi
  printf '\nserver {\n'
  pxn_listen 80
  printf '\tserver_name %s%s;\n\n' "$1" "${pxn_old:+ $pxn_old}"
  pxn_acme
  printf '\n\tlocation / {\n\t\treturn 301 https://%s$request_uri;\n\t}\n}\n' "$1"
  pxn_dir="$(fb_proxy_certdir "$1" "$2")"
  printf '\nserver {\n'
  pxn_listen 443 ssl
  printf '\tserver_name %s;\n' "$1"
  printf '\tssl_certificate %s/fullchain.pem;\n\tssl_certificate_key %s/privkey.pem;\n' "$pxn_dir" "$pxn_dir"
  pxn_tls
  printf '\n'
  pxn_upstream
  printf '}\n'
  if [ -n "$pxn_old" ]; then
    pxn_dir="$(fb_proxy_certdir "$pxn_old" "$2")"
    printf '\nserver {\n'
    pxn_listen 443 ssl
    printf '\tserver_name %s;\n' "$pxn_old"
    printf '\tssl_certificate %s/fullchain.pem;\n\tssl_certificate_key %s/privkey.pem;\n' "$pxn_dir" "$pxn_dir"
    pxn_tls
    printf '\treturn 301 https://%s$request_uri;\n}\n' "$1"
  fi
}

# pxa_upstream PROTO prints the proxied part of an Apache virtual host.
pxa_upstream() {
  printf '\tProxyRequests Off\n\tProxyPreserveHost On\n'
  printf '\tRequestHeader unset X-Forwarded-Host\n\tRequestHeader set X-Forwarded-Proto "%s"\n\n' "$1"
  # Dot paths stay hidden, also behind a doubled slash; /.well-known/ (ACME) is not matched.
  # shellcheck disable=SC2016 # literal $ in the Apache regex
  printf '\t<LocationMatch "/\\.(?!well-known(/|$))">\n\t\tRequire all denied\n\t</LocationMatch>\n\n'
  printf '\tIncludeOptional /etc/apache2/hatamoto.d/*.conf\n\n'
  printf '\tAddOutputFilterByType DEFLATE text/html %s\n\n' "$PXN_GZIP_TYPES"
  printf '\tProxyPass "/mcp" "http://127.0.0.1:%s/mcp" flushpackets=on timeout=3600\n' "$APP_PORT"
  printf '\t<Location "/mcp">\n\t\tSetEnv no-gzip 1\n\t</Location>\n\n'
  printf '\tProxyPass "/" "http://127.0.0.1:%s/"\n' "$APP_PORT"
  printf '\tProxyPassReverse "/" "http://127.0.0.1:%s/"\n' "$APP_PORT"
}

# pxa_acme prints the directives every port 80 virtual host keeps for certificate issue and renewal.
pxa_acme() {
  printf '\tAlias /.well-known/acme-challenge/ %s/.well-known/acme-challenge/\n' "$PROXY_ACME_ROOT"
  printf '\t<Directory %s/.well-known/acme-challenge/>\n\t\tRequire all granted\n\t</Directory>\n' "$PROXY_ACME_ROOT"
}

# pxa_tls DIR prints the TLS floor and certificate of a 443 virtual host (deploy/proxy order).
pxa_tls() {
  printf '\tSSLEngine on\n\tSSLProtocol -all +TLSv1.2 +TLSv1.3\n\tSSLCipherSuite %s\n\tSSLHonorCipherOrder off\n' "$PX_TLS_CIPHERS"
  printf '\tSSLCertificateFile %s/fullchain.pem\n\tSSLCertificateKeyFile %s/privkey.pem\n' "$1" "$1"
}

# pxa_catchall TLS prints the first virtual hosts, so a request for another name never
# reaches Hatamoto. Deliberate difference from deploy/proxy: the port 80 one still serves the
# ACME webroot for any name (certbot asks for a new domain before the site names it); the
# later, more specific Location grants it.
pxa_catchall() {
  printf '# Other names and bare addresses: refused (port 80 keeps the ACME path).\n'
  printf '\n<VirtualHost *:80>\n\tServerName catch-all.invalid\n'
  pxa_acme
  printf '\t<Location "/">\n\t\tRequire all denied\n\t</Location>\n'
  printf '\t<Location "/.well-known/acme-challenge/">\n\t\tRequire all granted\n\t</Location>\n</VirtualHost>\n'
  [ "$1" != off ] || return 0
  printf '\n<VirtualHost *:443>\n\tServerName catch-all.invalid\n'
  pxa_tls "/etc/ssl/hatamoto/$PROXY_DEFAULT_CERT"
  printf '\t<Location "/">\n\t\tRequire all denied\n\t</Location>\n</VirtualHost>\n'
}

# fb_render_apache HOST TLS [OLD] prints the Apache 2.4 site file; arguments as fb_render_nginx.
fb_render_apache() {
  pxa_old=""
  if [ -n "${3:-}" ] && [ "$3" != "$1" ]; then pxa_old="$3"; fi
  printf '# Written by the Hatamoto installer.\n'
  pxa_catchall "$2"
  if [ "$2" = off ]; then
    printf '\n<VirtualHost *:80>\n\tServerName %s\n\n' "$1"
    pxa_acme
    printf '\tProxyPass "/.well-known/acme-challenge/" "!"\n\n'
    pxa_upstream http
    printf '</VirtualHost>\n'
    if [ -n "$pxa_old" ]; then
      printf '\n<VirtualHost *:80>\n\tServerName %s\n\tRedirect permanent / http://%s/\n</VirtualHost>\n' "$pxa_old" "$1"
    fi
    return 0
  fi
  printf '\n<VirtualHost *:80>\n\tServerName %s\n' "$1"
  [ -z "$pxa_old" ] || printf '\tServerAlias %s\n' "$pxa_old"
  printf '\n'
  pxa_acme
  printf '\n\tRewriteEngine On\n'
  printf '\tRewriteCond %%{REQUEST_URI} !^/\\.well-known/acme-challenge/\n'
  printf '\tRewriteRule ^ https://%s%%{REQUEST_URI} [R=301,L]\n</VirtualHost>\n' "$1"
  printf '\n<VirtualHost *:443>\n\tServerName %s\n' "$1"
  pxa_tls "$(fb_proxy_certdir "$1" "$2")"
  printf '\n'
  pxa_upstream https
  printf '</VirtualHost>\n'
  if [ -n "$pxa_old" ]; then
    printf '\n<VirtualHost *:443>\n\tServerName %s\n' "$pxa_old"
    pxa_tls "$(fb_proxy_certdir "$pxa_old" "$2")"
    printf '\tRedirect permanent / https://%s/\n</VirtualHost>\n' "$1"
  fi
}

# fb_render_proxy P HOST TLS [OLD] renders the site file of nginx or apache.
fb_render_proxy() {
  prp_p="$1"
  shift
  case "$prp_p" in
    nginx) fb_render_nginx "$@" ;;
    apache) fb_render_apache "$@" ;;
  esac
}
