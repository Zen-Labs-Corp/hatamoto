# Refresh of nginx and Apache installs made by an older installer. Every path goes through dest;
# the functions it calls are in 46-proxy-ops.sh and 50-motd-dns.sh.

# fb_proxy_site_old FILE succeeds for a site file an older installer wrote before the catch-all
# servers and the hatamoto.d include: installer header, no catch-all marker. Other files are not ours.
fb_proxy_site_old() {
  grep -q '^# Written by the Hatamoto installer' "$1" 2>/dev/null || return 1
  ! grep -q '^# Other names and bare addresses' "$1"
}

# fb_proxy_tls_guess HOST prints auto, internal or off for an existing install.
fb_proxy_tls_guess() {
  ptg_t="$(fb_env_get "$(dest /etc/default/hatamoto-install)" HATAMOTO_TLS 2>/dev/null || :)"
  case "$ptg_t" in auto | internal | off)
    echo "$ptg_t"
    return 0
    ;;
  esac
  case "$(fb_env_get "$(dest "$APP_DIR/config/hatamoto.env")" PUBLIC_BASE_URL 2>/dev/null || :)" in http://*)
    echo off
    return 0
    ;;
  esac
  if [ -s "$(dest "/etc/ssl/hatamoto/$1/fullchain.pem")" ]; then echo internal; else echo auto; fi
}

# fb_proxy_ownd P prints the folder for the operator's own settings.
fb_proxy_ownd() {
  case "$1" in
    nginx) echo /etc/nginx/hatamoto.d ;;
    apache) echo /etc/apache2/hatamoto.d ;;
  esac
}

# fb_proxy_rerender P HOST renders a site file of an older installer again (config test, reload;
# the previous file is put back with a warning when the proxy refuses it). Other files are left alone.
fb_proxy_rerender() {
  fpe_site="$(dest "$(fb_proxy_site "$1")")"
  if ! fb_proxy_site_old "$fpe_site"; then
    # A run that died after the swap leaves the previous file as .prev: keep it under the kept name.
    [ ! -f "$fpe_site.prev" ] || mv -f "$fpe_site.prev" "$fpe_site.pre-refresh"
    return 0
  fi
  fpe_tls="$(fb_proxy_tls_guess "$2")"
  if [ "$fpe_tls" = auto ] && [ ! -s "$(dest "$(fb_proxy_certdir "$2" auto)/fullchain.pem")" ]; then
    warn "$fpe_site comes from an older installer but there is no certificate for $2: left as it is"
    return 0
  fi
  # The old host is the other name the file answers to; it keeps redirecting when it is valid and,
  # with TLS, has a certificate.
  fpe_old="$(sed -nE 's/^[[:space:]]*(server_name|ServerName|ServerAlias)[[:space:]]+//p' "$fpe_site" | tr -s ' ;\t' '\n' | grep -vxF "$2" | head -n 1 || :)"
  if [ -n "$fpe_old" ]; then
    if ! fb_valid_domain "$fpe_old"; then
      fpe_old=""
    elif [ "$fpe_tls" != off ] && [ ! -s "$(dest "$(fb_proxy_certdir "$fpe_old" "$fpe_tls")/fullchain.pem")" ]; then
      warn "no certificate for the old host $fpe_old: it will not redirect to $2"
      fpe_old=""
    fi
  fi
  [ "$fpe_tls" != internal ] || fb_proxy_selfsigned "$2"
  fb_proxy_prepare "$1" "$fpe_tls"
  fb_render_proxy "$1" "$2" "$fpe_tls" "$fpe_old" > "$fpe_site.new"
  chmod 0644 "$fpe_site.new"
  rm -f "$fpe_site.prev"
  cp -p "$fpe_site" "$fpe_site.prev"
  mv -f "$fpe_site.new" "$fpe_site"
  if fb_proxy_test "$1" && fb_proxy_reload "$1"; then
    # Never included by the proxy (nginx enables names in sites-enabled; Apache reads *.conf only).
    mv -f "$fpe_site.prev" "$fpe_site.pre-refresh"
    log "site file $fpe_site: rendered again in the current shape; the previous one is at $fpe_site.pre-refresh: move your own settings to $(fb_proxy_ownd "$1")/"
  else
    mv -f "$fpe_site.prev" "$fpe_site"
    fb_proxy_reload "$1" || :
    warn "$(fb_proxy_service "$1") did not accept the site file rendered again; the previous one is back: see journalctl -u $(fb_proxy_service "$1")"
  fi
}

# fb_proxy_refresh brings an nginx or Apache install made by an older installer up to date: the
# DNS-switch script (only while a switch waits), the renewal timer, and a site file written before
# the catch-all servers (rendered again). The domain and the certificates are left alone. Caddy
# installs need nothing.
fb_proxy_refresh() {
  proxy_resolve
  [ "$IN_PROXY" != caddy ] || return 0
  [ -f "$(dest "$STATE_DIR/firstboot.done")" ] || return 0
  fpr_host="$(fb_env_get "$(dest "$APP_DIR/config/hatamoto.env")" PUBLIC_BASE_URL 2>/dev/null | sed 's#^[A-Za-z]*://##; s#[/:].*$##')"
  log "existing install ($IN_PROXY, ${fpr_host:-unknown host}): refreshing scripts"
  fpr_pending="$(dest "$STATE_DIR/dns-pending")"
  if [ -f "$fpr_pending" ]; then
    fpr_domain=""
    fpr_ip=""
    read -r fpr_domain fpr_ip _ < "$fpr_pending" || :
    if fb_valid_domain "$fpr_domain" && fb_valid_ip "$fpr_ip"; then
      dns_switch_write
      log "dns-switch script: updated"
    else
      warn "ignoring $fpr_pending: it does not hold a host name and an IPv4 address"
    fi
  fi
  if fb_valid_domain "$fpr_host"; then
    fb_proxy_rerender "$IN_PROXY" "$fpr_host"
  fi
  if fb_proxy_has_selfsigned; then
    install_selfsigned_renew || die "cannot install the certificate renewal timer: $ISR_WHY"
    log "$SELFSIGNED_UNIT.timer: installed"
  fi
  log "the domain did not change"
}
