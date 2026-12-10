# Refresh of nginx and Apache installs made by an older installer. Every path goes through dest;
# the functions it calls are in 46-proxy-ops.sh and 50-motd-dns.sh.

# fb_proxy_refresh brings an nginx or Apache install made by an older installer up to date: the
# DNS-switch script (only while a switch waits) and the renewal timer. The domain, the site file
# and the certificates are left alone. Caddy installs need nothing.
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
  if fb_proxy_has_selfsigned; then
    install_selfsigned_renew || die "cannot install the certificate renewal timer: $ISR_WHY"
    log "$SELFSIGNED_UNIT.timer: installed"
  fi
  log "nothing else changed"
}
