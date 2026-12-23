# Side effects for nginx and Apache 2.4 (HATAMOTO_PROXY): enable the site, test, certificates,
# the first-boot sequence, the move to a new domain and its rollback. The renderers are in
# 45-proxy-render.sh. Every path goes through dest; nginx, apachectl, a2*, certbot, openssl
# and systemctl are called unrooted (the tests put stubs on PATH).

# fb_proxy_enable P enables the installer site and disables the distribution default site.
fb_proxy_enable() {
  case "$1" in
    nginx)
      pxe_dir="$(dest /etc/nginx/sites-enabled)"
      mkdir -p "$pxe_dir"
      ln -sf ../sites-available/hatamoto "$pxe_dir/hatamoto"
      rm -f "$pxe_dir/default"
      ;;
    apache)
      a2enmod -q ssl proxy proxy_http headers rewrite deflate >/dev/null || die "cannot enable the Apache modules"
      a2dissite -q 000-default >/dev/null 2>&1 || true
      a2ensite -q hatamoto >/dev/null || die "cannot enable the Apache site"
      ;;
  esac
}

# fb_proxy_test P checks the configuration; the proxy's own output stays visible.
fb_proxy_test() {
  case "$1" in
    nginx) nginx -t -q ;;
    apache) apachectl configtest ;;
  esac
}

# fb_proxy_reload P reloads the proxy, or restarts it when a reload is refused.
fb_proxy_reload() {
  pxr_svc="$(fb_proxy_service "$1")"
  systemctl reload "$pxr_svc" || systemctl restart "$pxr_svc"
}

SELFSIGNED_UNIT=hatamoto-selfsigned-renew

# fb_rename_exchange A B swaps the names A and B in one rename (RENAME_EXCHANGE), so B never
# disappears; A and B may be a folder and a symlink. Tries util-linux exch, coreutils
# mv --exchange, then python3 (renameat2 through libc). Fails when none works here.
fb_rename_exchange() {
  exch -- "$1" "$2" >/dev/null 2>&1 && return 0
  mv --exchange -T -- "$1" "$2" >/dev/null 2>&1 && return 0
  python3 - "$1" "$2" >/dev/null 2>&1 <<'HM_EXCH' && return 0
import ctypes, os, sys
libc = ctypes.CDLL(None, use_errno=True)
f = getattr(libc, "renameat2", None)
sys.exit(0 if f is not None and f(-100, os.fsencode(sys.argv[1]), -100, os.fsencode(sys.argv[2]), 2) == 0 else 1)
HM_EXCH
  return 1
}

# fb_proxy_selfsigned NAME [force] creates the self-signed pair behind /etc/ssl/hatamoto/NAME (NAME
# is a host, or _default for the catch-all, CN default.invalid). An existing pair is kept unless
# force. The pair is written into a hidden versioned folder .NAME@STAMP and NAME is a symlink to
# it, replaced by one rename, so each lookup of NAME resolves to the old folder or the new one;
# a reader that opens the key and the chain in separate lookups can still pair them across a swap. The
# leading dot keeps the folders out of the renewal glob; "@" never occurs in a host name, so
# .NAME@* cannot match another name. A flat NAME folder from an older installer is moved to the
# link by one exchange rename (NAME never disappears); where no exchange tool works it is renewed
# in place and stays flat until a later run can move it.
fb_proxy_selfsigned() {
  pxs_base="$(dest /etc/ssl/hatamoto)"
  pxs_link="$pxs_base/$1"
  fb_proxy_cert_recover "$1"
  [ "${2:-}" = force ] || [ ! -s "$pxs_link/fullchain.pem" ] || return 0
  pxs_cn="$1"
  [ "$1" != _default ] || pxs_cn=default.invalid
  install -d -m 0700 "$pxs_base"
  pxs_ver=".$1@$(date +%Y%m%d%H%M%S)"
  pxs_n=0
  while [ -e "$pxs_base/$pxs_ver.$pxs_n" ]; do pxs_n=$((pxs_n + 1)); done
  pxs_ver="$pxs_ver.$pxs_n"
  install -d -m 0700 "$pxs_base/$pxs_ver"
  openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 825 -subj "/CN=$pxs_cn" \
    -addext "subjectAltName=DNS:$pxs_cn" -keyout "$pxs_base/$pxs_ver/privkey.pem" -out "$pxs_base/$pxs_ver/fullchain.pem" >/dev/null 2>&1 ||
    { rm -rf "${pxs_base:?}/${pxs_ver:?}"; die "cannot create a self-signed certificate for $pxs_cn"; }
  chmod 0600 "$pxs_base/$pxs_ver/privkey.pem"
  chmod 0644 "$pxs_base/$pxs_ver/fullchain.pem"
  # Whatever sits at this name is garbage: a link of an earlier run, or the flat folder a crash left after the exchange.
  rm -rf "${pxs_base:?}/.$1@link"
  ln -sfn "$pxs_ver" "$pxs_base/.$1@link"
  if [ -d "$pxs_link" ] && [ ! -L "$pxs_link" ]; then
    if ! fb_rename_exchange "$pxs_base/.$1@link" "$pxs_link"; then
      rm -f "$pxs_base/.$1@link"
      # Not atomic as a pair: between the two renames a reader sees the new key with the old chain
      # (or the reverse); proxies read both at reload, which comes after this loop.
      for pxs_f in privkey.pem fullchain.pem; do
        cp "$pxs_base/$pxs_ver/$pxs_f" "$pxs_link/.$pxs_f.new"
        mv -f "$pxs_link/.$pxs_f.new" "$pxs_link/$pxs_f"
      done
      chmod 0600 "$pxs_link/privkey.pem"
      chmod 0644 "$pxs_link/fullchain.pem"
      rm -rf "${pxs_base:?}/${pxs_ver:?}"
      warn "cannot swap $pxs_link for a link in one rename here (no exch, mv --exchange or python3 could swap them in one rename on this host or filesystem): renewed it in place, the folder stays flat until a later renewal"
      return 0
    fi
  else
    mv -fT "$pxs_base/.$1@link" "$pxs_link"
  fi
  for pxs_old in "$pxs_base/.$1@"*; do
    if [ "$pxs_old" != "$pxs_base/$pxs_ver" ] && { [ -e "$pxs_old" ] || [ -L "$pxs_old" ]; }; then
      rm -rf "$pxs_old"
    fi
  done
}

# fb_proxy_cert_recover NAME puts back a flat NAME folder that a crash left as .NAME@legacy.
fb_proxy_cert_recover() {
  pxv_base="$(dest /etc/ssl/hatamoto)"
  [ ! -e "$pxv_base/$1" ] && [ ! -L "$pxv_base/$1" ] && [ -d "$pxv_base/.$1@legacy" ] || return 0
  mv -f "$pxv_base/.$1@legacy" "$pxv_base/$1"
  warn "restored the certificate folder $pxv_base/$1 after an interrupted renewal"
}

# fb_proxy_selfsigned_renew P renews every self-signed pair that expires within 30 days, then
# reloads P once. A folder a crash left as .NAME@legacy is put back first.
fb_proxy_selfsigned_renew() {
  pxw_n=0
  for pxw_l in "$(dest /etc/ssl/hatamoto)"/.*@legacy; do
    [ -d "$pxw_l" ] || continue
    pxw_name="$(basename "$pxw_l")"
    pxw_name="${pxw_name#.}"
    pxw_name="${pxw_name%@legacy}"
    [ "$pxw_name" = _default ] || fb_valid_domain "$pxw_name" || continue
    fb_proxy_cert_recover "$pxw_name"
  done
  for pxw_c in "$(dest /etc/ssl/hatamoto)"/*/fullchain.pem; do
    [ -s "$pxw_c" ] || continue
    pxw_name="$(basename "$(dirname "$pxw_c")")"
    [ "$pxw_name" = _default ] || fb_valid_domain "$pxw_name" || continue
    ! openssl x509 -checkend 2592000 -noout -in "$pxw_c" >/dev/null 2>&1 || continue
    fb_proxy_selfsigned "$pxw_name" force
    log "renewed the self-signed certificate for $pxw_name"
    pxw_n=$((pxw_n + 1))
  done
  [ "$pxw_n" = 0 ] || fb_proxy_reload "$1"
}

# fb_mountns_ok succeeds when this host can run the renewal unit's sandbox. ProtectSystem,
# ProtectHome, ReadWritePaths and PrivateTmp need a mount namespace; unprivileged LXC and OpenVZ
# often cannot make one. Some LXC setups can make one but deny the remounts systemd does next, so
# where systemd runs (HATAMOTO_SYSTEMD_DIR is a test hook) a throwaway unit with the same settings is tried too.
# systemd-run --wait talks to the system bus; a host without one (no dbus) cannot be probed, and
# its refusal says nothing about the sandbox, so then only the unshare result counts
# (HATAMOTO_BUS_SOCKET is a test hook).
fb_mountns_ok() {
  unshare --mount true >/dev/null 2>&1 || return 1
  [ -d "${HATAMOTO_SYSTEMD_DIR:-/run/systemd/system}" ] && command -v systemd-run >/dev/null 2>&1 || return 0
  [ -e "${HATAMOTO_BUS_SOCKET:-/run/dbus/system_bus_socket}" ] || return 0
  fmo_to=""
  ! command -v timeout >/dev/null 2>&1 || fmo_to="timeout 20"
  # shellcheck disable=SC2086 # fmo_to is a command and its argument, or empty
  $fmo_to systemd-run --wait --quiet --collect -p ProtectSystem=strict -p ProtectHome=read-only \
    -p PrivateTmp=yes -p ReadWritePaths=-/etc/ssl/hatamoto /bin/true >/dev/null 2>&1
}

# install_selfsigned_renew writes the renewal script, service and daily timer (nginx and Apache
# only: Caddy renews its own certificates).
install_selfsigned_renew() {
  ISR_WHY=""
  isr_unit="$(dest /etc/systemd/system)"
  mkdir -p "$isr_unit" "$(dest "$LIB_DIR")" || { ISR_WHY="cannot create $isr_unit"; return 1; }
  cat > "$(dest "$LIB_DIR/selfsigned-renew.sh")" <<'HM_RENEW' || { ISR_WHY="cannot write $LIB_DIR/selfsigned-renew.sh"; return 1; }
#!/bin/sh
# Renews the self-signed certificates that expire within 30 days. Run daily by
# hatamoto-selfsigned-renew.timer.
set -eu
HATAMOTO_INSTALL_SOURCE_ONLY=1
export HATAMOTO_INSTALL_SOURCE_ONLY
. "${HATAMOTO_INSTALL_ROOT:-}/usr/local/lib/hatamoto/firstboot.sh"
umask 077
proxy_resolve
[ "$IN_PROXY" != caddy ] || exit 0
fb_proxy_selfsigned_renew "$IN_PROXY"
HM_RENEW
  chmod 0755 "$(dest "$LIB_DIR/selfsigned-renew.sh")" || { ISR_WHY="cannot make $LIB_DIR/selfsigned-renew.sh executable"; return 1; }
  # The reload reaches PID 1 over an AF_UNIX socket, so the unit sets no PrivateDevices,
  # RestrictAddressFamilies or PrivateNetwork; only /etc/ssl/hatamoto is writable. Without mount
  # namespaces the four sandbox lines would fail the unit (status 226/NAMESPACE), so they are left out.
  if fb_mountns_ok; then
    isr_box="ProtectSystem=strict
ReadWritePaths=-/etc/ssl/hatamoto
ProtectHome=read-only
PrivateTmp=yes"
  else
    isr_box="# No mount namespaces on this host: no ProtectSystem, ReadWritePaths, ProtectHome or PrivateTmp."
    log "cert-renew: no mount namespaces on this host; running without ProtectSystem/PrivateTmp"
  fi
  cat > "$isr_unit/$SELFSIGNED_UNIT.service" <<HM_SERVICE || { ISR_WHY="cannot write $SELFSIGNED_UNIT.service"; return 1; }
[Unit]
Description=Renew the self-signed certificates of the Hatamoto site

[Service]
Type=oneshot
ExecStart=/bin/sh $LIB_DIR/selfsigned-renew.sh
UMask=0077
$isr_box
NoNewPrivileges=yes
HM_SERVICE
  cat > "$isr_unit/$SELFSIGNED_UNIT.timer" <<'HM_TIMER' || { ISR_WHY="cannot write $SELFSIGNED_UNIT.timer"; return 1; }
[Unit]
Description=Renew the self-signed certificates of the Hatamoto site daily

[Timer]
OnCalendar=daily
RandomizedDelaySec=1h
Persistent=true

[Install]
WantedBy=timers.target
HM_TIMER
  systemctl daemon-reload || { ISR_WHY="systemctl daemon-reload failed"; return 1; }
  systemctl enable --now "$SELFSIGNED_UNIT.timer" >/dev/null 2>&1 || warn "cannot enable $SELFSIGNED_UNIT.timer: renew the certificates by hand with: /bin/sh $LIB_DIR/selfsigned-renew.sh"
}

# fb_proxy_has_selfsigned succeeds when a self-signed pair exists (TLS internal, or the _default
# catch-all pair on TLS auto). It has no side effects, so callers can test it without
# running install_selfsigned_renew inside a condition (which would disable set -e there).
fb_proxy_has_selfsigned() {
  for phs_c in "$(dest /etc/ssl/hatamoto)"/*/fullchain.pem; do
    [ -s "$phs_c" ] && return 0
  done
  return 1
}

# fb_proxy_certbot HOST EMAIL gets a certificate for HOST through the port 80 server's ACME
# location (webroot), so certbot never edits the site file. Returns certbot's status.
fb_proxy_certbot() {
  # First boot runs under umask 077: the web server's user must still reach the challenge files.
  for pxc_d in /var/www "$PROXY_ACME_ROOT" "$PROXY_ACME_ROOT/.well-known" "$PROXY_ACME_ROOT/.well-known/acme-challenge"; do
    install -d -m 0755 "$(dest "$pxc_d")"
    chmod 0755 "$(dest "$pxc_d")"
  done
  if [ -n "$2" ]; then pxc_who="--email $2 --no-eff-email"; else pxc_who="--register-unsafely-without-email"; fi
  # shellcheck disable=SC2086 # pxc_who is words on purpose
  certbot certonly --webroot -w "$PROXY_ACME_ROOT" -d "$1" --cert-name "$1" --non-interactive --agree-tos --keep-until-expiring $pxc_who
}

# fb_proxy_hook P makes every certificate renewal reload the proxy.
fb_proxy_hook() {
  pxh_dir="$(dest /etc/letsencrypt/renewal-hooks/deploy)"
  mkdir -p "$pxh_dir"
  printf '#!/bin/sh\n# Written by the Hatamoto installer.\nsystemctl reload %s\n' "$(fb_proxy_service "$1")" > "$pxh_dir/hatamoto-reload-proxy"
  chmod 0755 "$pxh_dir/hatamoto-reload-proxy"
}

# fb_proxy_unsite P SITE takes the installer site out after a failed first boot: the site is
# disabled; an operator's file saved as SITE.orig comes back (still disabled), else SITE is
# removed; the proxy reloads. A proxy that cannot reload would keep serving the plain-HTTP app,
# so it is stopped.
fb_proxy_unsite() {
  case "$1" in
    nginx) rm -f "$(dest /etc/nginx/sites-enabled/hatamoto)" ;;
    apache) a2dissite -q hatamoto >/dev/null 2>&1 || true ;;
  esac
  if [ -f "$2.orig" ]; then
    mv -f "$2.orig" "$2"
    case "$1" in
      nginx) pxu_how="ln -s ../sites-available/hatamoto /etc/nginx/sites-enabled/hatamoto" ;;
      apache) pxu_how="a2ensite hatamoto" ;;
    esac
    warn "your previous site file is back at $2 but disabled; enable it again with: $pxu_how"
  else
    rm -f "$2"
  fi
  if ! fb_proxy_reload "$1" >/dev/null 2>&1; then
    warn "cannot reload $(fb_proxy_service "$1") after removing the plain-HTTP site: stopping it"
    systemctl stop "$(fb_proxy_service "$1")" >/dev/null 2>&1 || warn "cannot stop $(fb_proxy_service "$1"): stop it by hand"
  fi
}

# fb_proxy_readme P prints the note placed in the override folder hatamoto.d.
fb_proxy_readme() {
  case "$1" in
    nginx)
      cat <<'HM_README'
Files named *.conf here are included inside "location /" of the Hatamoto site, so they
apply to every path. set-domain and first boot never change them.
Use them for client_max_body_size and proxy_*_timeout, for example:
  client_max_body_size 1g;
  proxy_read_timeout 900s;
Never put proxy_set_header here: it would drop the forwarding headers of the site.
HM_README
      ;;
    apache)
      cat <<'HM_README'
Files named *.conf here are read inside the Hatamoto virtual host, before its ProxyPass
lines. set-domain and first boot never change them.
Use them for settings such as ProxyTimeout 300, or a ProxyPass line for one path with a
longer timeout= (it comes before the site's own ProxyPass "/" and wins).
Do not set or unset X-Forwarded-* with RequestHeader, and do not allow dot paths with
Require all granted.
HM_README
      ;;
  esac
}

# fb_proxy_prepare P TLS sets the renderer globals from this machine (IPv6, nginx version,
# MEDIA_MAX_SIZE_MB, MEDIA_MAX_AV_MB), creates the hatamoto.d folder the site includes and, when a 443
# catch-all needs one, the throwaway _default certificate.
# shellcheck disable=SC2034 # the PX_* globals are read by the renderers in 45-proxy-render.sh
fb_proxy_prepare() {
  if grep -q . "$(dest /proc/net/if_inet6)" 2>/dev/null; then PX_IPV6=1; else PX_IPV6=0; fi
  PXN_SSL_REJECT=1
  if [ "$1" = nginx ]; then
    pxp_v="$(nginx -v 2>&1 | sed -n 's#.*nginx/\([0-9][0-9.]*\).*#\1#p' | head -n 1)"
    fb_ver_ge "$pxp_v" 1.19.4 || PXN_SSL_REJECT=0 # ssl_reject_handshake needs 1.19.4
  fi
  # Quotes and spaces are dropped; anything else falls back to 10 (MEDIA_MAX_SIZE_MB; the AV default outweighs it) and 300 (MEDIA_MAX_AV_MB).
  pxp_envf="$(dest /opt/hatamoto/config/hatamoto.env)"
  PX_BODY_MB="$(fb_proxy_body_mb "$(fb_env_get "$pxp_envf" MEDIA_MAX_SIZE_MB 2>/dev/null | tr -d "\"' ")" "$(fb_env_get "$pxp_envf" MEDIA_MAX_AV_MB 2>/dev/null | tr -d "\"' ")")"
  case "$1" in nginx) pxp_d=/etc/nginx/hatamoto.d ;; apache) pxp_d=/etc/apache2/hatamoto.d ;; esac
  install -d -m 0755 "$(dest "$pxp_d")"
  chmod 0755 "$(dest "$pxp_d")"
  if [ ! -e "$(dest "$pxp_d/README")" ]; then
    fb_proxy_readme "$1" > "$(dest "$pxp_d/README")"
    chmod 0644 "$(dest "$pxp_d/README")"
  fi
  if [ "$2" != off ] && { [ "$1" = apache ] || [ "$PXN_SSL_REJECT" = 0 ]; }; then
    fb_proxy_selfsigned "$PROXY_DEFAULT_CERT"
  fi
}

# fb_proxy_firstboot P HOST TLS EMAIL writes the site file, gets the certificate and starts
# the proxy; the first-boot stage calls it where Caddy would be configured.
fb_proxy_firstboot() {
  pxf_site="$(dest "$(fb_proxy_site "$1")")"
  pxf_svc="$(fb_proxy_service "$1")"
  mkdir -p "$(dirname "$pxf_site")"
  if [ -f "$pxf_site" ] && ! grep -q '^# Written by the Hatamoto installer' "$pxf_site" && [ ! -e "$pxf_site.orig" ]; then
    cp "$pxf_site" "$pxf_site.orig"
  fi
  fb_proxy_prepare "$1" "$3"
  # Certbot answers through port 80, so a certificate needs a plain http site first. The
  # site file must exist before a2ensite.
  if [ "$3" = auto ]; then
    fb_render_proxy "$1" "$2" off > "$FB_TMP/site"
  else
    fb_proxy_selfsigned_if "$2" "$3"
    fb_render_proxy "$1" "$2" "$3" > "$FB_TMP/site"
  fi
  install -m 0644 "$FB_TMP/site" "$pxf_site"
  fb_proxy_enable "$1"
  if [ "$3" = auto ]; then
    fb_proxy_test "$1" || die "$pxf_svc rejected the site file $pxf_site: see the output above"
    systemctl enable "$pxf_svc" >/dev/null 2>&1 || die "cannot enable $pxf_svc"
    systemctl restart "$pxf_svc" >/dev/null 2>&1 || die "cannot start $pxf_svc: see journalctl -u $pxf_svc"
    if ! fb_proxy_certbot "$2" "$4"; then
      fb_proxy_unsite "$1" "$pxf_site"
      die "certbot could not get a certificate for $2: DNS must point here and ports 80 and 443 must be open; see /var/log/letsencrypt/letsencrypt.log, then run install.sh first-boot again"
    fi
    log "certificate for $2 (certbot webroot) ok"
    fb_proxy_hook "$1"
    systemctl enable --now certbot.timer >/dev/null 2>&1 || warn "cannot enable certbot.timer: renew with certbot renew"
    fb_render_proxy "$1" "$2" auto > "$FB_TMP/site"
    install -m 0644 "$FB_TMP/site" "$pxf_site"
  fi
  fb_proxy_test "$1" || die "$pxf_svc rejected the site file $pxf_site: see the output above"
  systemctl enable "$pxf_svc" >/dev/null 2>&1 || die "cannot enable $pxf_svc"
  systemctl restart "$pxf_svc" >/dev/null 2>&1 || die "cannot start $pxf_svc: see journalctl -u $pxf_svc"
  if fb_proxy_has_selfsigned; then
    install_selfsigned_renew || die "cannot install the certificate renewal timer: $ISR_WHY"
  fi
  log "site file $pxf_site ok"
}

# fb_proxy_selfsigned_if HOST TLS creates the self-signed certificate when TLS is internal.
fb_proxy_selfsigned_if() {
  [ "$2" != internal ] || fb_proxy_selfsigned "$1"
}

# proxy_rollback P SITE ENVFILE OLD_BASE restores the site file saved as SITE.prev and, when
# OLD_BASE is set, PUBLIC_BASE_URL; the proxy (and the api, if the env changed) are reloaded.
proxy_rollback() {
  if [ -f "$2.prev" ]; then mv -f "$2.prev" "$2"; fi
  fb_proxy_reload "$1" || true
  if [ -n "$4" ]; then
    fb_env_edit "$3" set_base_url "$4" || true
    systemctl restart hatamoto-api || true
  fi
}

# proxy_dns_apply P DOMAIN TLS EMAIL is dns_apply for nginx and Apache: the certificate for
# DOMAIN first, then the site file (the host being replaced keeps a permanent redirect when
# its certificate exists), the config test and reload, then env and api, then the same tail.
proxy_dns_apply() {
  pda_p="$1"
  pda_domain="$2"
  pda_tls="$3"
  pda_email="$4"
  if [ "$pda_tls" = off ]; then pda_base="http://$pda_domain"; else pda_base="https://$pda_domain"; fi
  pda_env="$(dest /opt/hatamoto/config/hatamoto.env)"
  pda_old="$(fb_env_get "$pda_env" PUBLIC_BASE_URL | sed 's#^[A-Za-z]*://##; s#[/:].*$##')"
  if [ -n "$pda_old" ] && ! fb_valid_domain "$pda_old"; then
    warn "ignoring the old host '$pda_old' from PUBLIC_BASE_URL: not a valid domain name, it will not redirect to $pda_domain"
    pda_old=""
  fi
  pda_old_base="$(fb_env_get "$pda_env" PUBLIC_BASE_URL)"
  pda_site="$(dest "$(fb_proxy_site "$pda_p")")"
  pda_svc="$(fb_proxy_service "$pda_p")"
  [ -f "$pda_site" ] || die "no $pda_site: this machine was not set up with HATAMOTO_PROXY=$pda_p"

  case "$pda_tls" in
    auto) [ "${PX_CERT_READY:-}" = "$pda_domain" ] || fb_proxy_certbot "$pda_domain" "$pda_email" || die "certbot could not get a certificate for $pda_domain; nothing changed: DNS must point here and ports 80 and 443 must be open, see /var/log/letsencrypt/letsencrypt.log, then run it again" ;;
    internal) fb_proxy_selfsigned "$pda_domain" ;;
  esac
  if [ -z "$pda_old" ] || [ "$pda_old" = "$pda_domain" ]; then
    pda_old=""
  else
    case "$pda_tls" in
      internal) fb_proxy_selfsigned "$pda_old" ;;
      auto)
        if [ ! -s "$(dest "$(fb_proxy_certdir "$pda_old" auto)/fullchain.pem")" ]; then
          warn "no certificate for the old host $pda_old: it will not redirect to $pda_domain"
          pda_old=""
        fi
        ;;
    esac
  fi

  fb_proxy_prepare "$pda_p" "$pda_tls"
  fb_render_proxy "$pda_p" "$pda_domain" "$pda_tls" "$pda_old" > "$pda_site.new"
  chmod 0644 "$pda_site.new"
  rm -f "$pda_site.prev"
  cp -p "$pda_site" "$pda_site.prev"
  mv -f "$pda_site.new" "$pda_site"
  if [ -n "$pda_old" ]; then
    log "site file: $pda_domain (old host $pda_old redirects here)"
  else
    log "site file: $pda_domain"
  fi

  # The proxy takes the new file first; the env changes only once it is accepted, so a
  # failure leaves the old host fully in place and a retry starts from scratch.
  if ! fb_proxy_test "$pda_p" || ! fb_proxy_reload "$pda_p"; then
    proxy_rollback "$pda_p" "$pda_site" "$pda_env" ""
    die "$pda_svc did not accept the new site file; the previous site file and PUBLIC_BASE_URL are back, nothing changed: see journalctl -u $pda_svc, then run it again"
  fi

  fb_env_edit "$pda_env" set_base_url "$pda_base"
  log "PUBLIC_BASE_URL=$pda_base"
  log "restarting hatamoto-api, waiting for /ready"
  if ! systemctl restart hatamoto-api; then
    proxy_rollback "$pda_p" "$pda_site" "$pda_env" "$pda_old_base"
    die "hatamoto-api did not restart on $pda_base; the previous site file and PUBLIC_BASE_URL are back: see journalctl -u hatamoto-api, then run it again"
  fi
  rm -f "$pda_site.prev"
  fb_wait_ready
  pda_link="$(dest "$STATE_DIR/link")"
  fb_admin_url > "$pda_link.new"
  chmod 0600 "$pda_link.new"
  mv -f "$pda_link.new" "$pda_link"
  if fb_proxy_has_selfsigned && ! install_selfsigned_renew; then
    warn "could not install the certificate renewal timer ($ISR_WHY); the domain is switched, renew by hand with: /bin/sh $LIB_DIR/selfsigned-renew.sh"
  fi
}
