# Pure helpers and renderers for nginx and Apache 2.4 (HATAMOTO_PROXY). Caddy keeps
# fb_render_caddyfile in 40-firstboot.sh. The upstream directives (forwarded headers, body
# limit, compression, the /mcp stream) follow deploy/proxy/{nginx,apache}/hatamoto.conf.
# No http2 directive: its syntax differs between nginx releases. No security headers:
# Hatamoto sends its own.

PROXY_ACME_ROOT=/var/www/hatamoto-acme
PXN_GZIP_TYPES="text/css text/javascript application/javascript application/json application/ld+json application/xml application/rss+xml application/atom+xml text/xsl text/plain image/svg+xml"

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

# pxn_upstream prints the proxied part of an nginx server block.
# shellcheck disable=SC2016 # nginx variables ($host, $scheme) are printed literally
pxn_upstream() {
  printf '\tclient_max_body_size 30m;\n\n'
  printf '\tgzip on;\n\tgzip_vary on;\n\tgzip_types %s;\n\n' "$PXN_GZIP_TYPES"
  printf '\tproxy_http_version 1.1;\n\tproxy_set_header Connection "";\n'
  printf '\tproxy_set_header Host $host;\n'
  printf '\tproxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n'
  printf '\tproxy_set_header X-Forwarded-Proto $scheme;\n'
  printf '\tproxy_set_header X-Forwarded-Host $host;\n\n'
  printf '\tlocation / {\n\t\tproxy_pass http://127.0.0.1:%s;\n\t}\n\n' "$APP_PORT"
  printf '\tlocation = /mcp {\n\t\tproxy_pass http://127.0.0.1:%s;\n' "$APP_PORT"
  printf '\t\tproxy_buffering off;\n\t\tproxy_read_timeout 3600s;\n\t\tgzip off;\n\t}\n'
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
  if [ "$2" = off ]; then
    printf '\nserver {\n\tlisten 80 default_server;\n\tserver_name %s;\n\n' "$1"
    pxn_acme
    printf '\n'
    pxn_upstream
    printf '}\n'
    if [ -n "$pxn_old" ]; then
      printf '\nserver {\n\tlisten 80;\n\tserver_name %s;\n\treturn 301 http://%s$request_uri;\n}\n' "$pxn_old" "$1"
    fi
    return 0
  fi
  printf '\nserver {\n\tlisten 80 default_server;\n\tserver_name %s%s;\n\n' "$1" "${pxn_old:+ $pxn_old}"
  pxn_acme
  printf '\n\tlocation / {\n\t\treturn 301 https://%s$request_uri;\n\t}\n}\n' "$1"
  pxn_dir="$(fb_proxy_certdir "$1" "$2")"
  printf '\nserver {\n\tlisten 443 ssl;\n\tserver_name %s;\n' "$1"
  printf '\tssl_certificate %s/fullchain.pem;\n\tssl_certificate_key %s/privkey.pem;\n\n' "$pxn_dir" "$pxn_dir"
  pxn_upstream
  printf '}\n'
  if [ -n "$pxn_old" ]; then
    pxn_dir="$(fb_proxy_certdir "$pxn_old" "$2")"
    printf '\nserver {\n\tlisten 443 ssl;\n\tserver_name %s;\n' "$pxn_old"
    printf '\tssl_certificate %s/fullchain.pem;\n\tssl_certificate_key %s/privkey.pem;\n' "$pxn_dir" "$pxn_dir"
    printf '\treturn 301 https://%s$request_uri;\n}\n' "$1"
  fi
}

# pxa_upstream PROTO prints the proxied part of an Apache virtual host.
pxa_upstream() {
  printf '\tProxyRequests Off\n\tProxyPreserveHost On\n'
  printf '\tRequestHeader unset X-Forwarded-Host\n\tRequestHeader set X-Forwarded-Proto "%s"\n\n' "$1"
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

# pxa_tls DIR prints the certificate directives of a 443 virtual host.
pxa_tls() {
  printf '\tSSLEngine on\n\tSSLCertificateFile %s/fullchain.pem\n\tSSLCertificateKeyFile %s/privkey.pem\n' "$1" "$1"
}

# fb_render_apache HOST TLS [OLD] prints the Apache 2.4 site file; arguments as fb_render_nginx.
fb_render_apache() {
  pxa_old=""
  if [ -n "${3:-}" ] && [ "$3" != "$1" ]; then pxa_old="$3"; fi
  printf '# Written by the Hatamoto installer.\n'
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
