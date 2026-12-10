
# First-boot stage: runs once per instance (idempotent, resumes after a failure).
# Creates every secret, the database, the env file and the Caddy site, starts
# the services and prints the setup link. Nothing here runs at build time.

APP_DIR=/opt/hatamoto
APP_USER=hatamoto
APP_PORT=8090
FB_ALPHABET='ABCDEFGHJKMNPQRSTUVWXYZ23456789'
FB_TMP=""
FB_IP=""
FB_HOST=""
FB_PENDING_DOMAIN=""

fb_sleep() { sleep "${HATAMOTO_FIRSTBOOT_POLL:-1}"; }

# fb_valid_ip IP succeeds for a dotted IPv4 address.
fb_valid_ip() {
  printf '%s\n' "$1" | grep -Eq '^[0-9]{1,3}(\.[0-9]{1,3}){3}$' || return 1
  fvi_ok=0
  for fvi_o in $(printf '%s' "$1" | tr '.' ' '); do
    [ "$fvi_o" -le 255 ] || fvi_ok=1
  done
  return "$fvi_ok"
}

# fb_valid_domain NAME: lower-case letters, digits, dots and dashes; no leading
# or trailing dash or dot, no empty label, at least one dot.
fb_valid_domain() {
  [ "${#1}" -le 253 ] || return 1
  printf '%s\n' "$1" | grep -Eq '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$'
}

# fb_sslip_name IP prints the dashed sslip.io name of an address.
fb_sslip_name() {
  fb_valid_ip "$1" || die "not an IPv4 address: $1"
  printf '%s.sslip.io\n' "$(printf '%s' "$1" | tr '.' '-')"
}

# fb_gen_hex BYTES prints that many random bytes as lower-case hex.
fb_gen_hex() {
  od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'
  echo
}

# fb_check_code CODE succeeds when the setup code is acceptable to the server
# (backend/internal/config/admin.go): letters, digits and dashes only, at least
# 12 characters once normalised, at least 4 distinct, not one short unit repeated.
fb_check_code() {
  printf '%s\n' "$1" | grep -Eq '^[A-Za-z0-9-]+$' || { echo "use letters, digits and dashes only" >&2; return 1; }
  fcc_norm="$(printf '%s' "$1" | tr '[:lower:]' '[:upper:]' | tr -d '-')"
  [ "${#fcc_norm}" -ge 12 ] || { echo "it needs at least 12 letters or digits (dashes do not count)" >&2; return 1; }
  fcc_distinct="$(printf '%s' "$fcc_norm" | fold -w1 | sort -u | wc -l | tr -d ' ')"
  [ "$fcc_distinct" -ge 4 ] || { echo "it needs at least 4 different characters" >&2; return 1; }
  fcc_rep="$(awk -v c="$fcc_norm" 'BEGIN { n = length(c); for (u = 1; u <= n / 2; u++) if (n % u == 0) { s = substr(c, 1, u); r = ""; for (i = 0; i < n / u; i++) r = r s; if (r == c) { print "rep"; exit } } }')"
  [ -z "$fcc_rep" ] || { echo "it must not be one short piece repeated" >&2; return 1; }
}

# fb_gen_code prints a fresh setup code like K7M2-RT9P-QW4X.
fb_gen_code() {
  while :; do
    fgc_raw="$(LC_ALL=C tr -dc "$FB_ALPHABET" < /dev/urandom | head -c 12)"
    [ "${#fgc_raw}" -eq 12 ] || continue
    fgc_code="$(printf '%s' "$fgc_raw" | cut -c1-4)-$(printf '%s' "$fgc_raw" | cut -c5-8)-$(printf '%s' "$fgc_raw" | cut -c9-12)"
    fb_check_code "$fgc_code" 2>/dev/null || continue
    printf '%s\n' "$fgc_code"
    return 0
  done
}

# fb_render_env DBPASSWORD SECRET CODE BASE_URL prints the service environment file.
# Plain KEY=value lines (systemd reads them); the password is hex so it needs no URL encoding.
# HATAMOTO_UPDATES is left unset on purpose: the default is automatic signed updates.
# CSP_ENFORCE=true: new installs block scripts from other sites (hardening guide).
fb_render_env() {
  cat <<HM_ENV
DATABASE_URL=postgres://$APP_USER:$1@127.0.0.1:5432/$APP_USER?sslmode=disable
ENVIRONMENT=production
PUBLIC_BASE_URL=$4
API_HOST=127.0.0.1
MEDIA_UPLOAD_DIR=$APP_DIR/uploads
HATAMOTO_CONFIG_FILE=$APP_DIR/config/hatamoto.env
HATAMOTO_SECRET=$2
CSP_ENFORCE=true
HM_ENV
  # No code once the owner exists (the clean-up removed it): nothing to write back.
  [ -z "$3" ] || printf 'HATAMOTO_SETUP_CODE=%s\n' "$3"
}

# fb_render_caddyfile HOST TLS EMAIL [OLD] prints the Caddyfile: one site in front of the app.
# TLS is auto (public certificate), internal (Caddy's own CA) or off (plain http).
# A different OLD host gets a second site that redirects permanently to HOST.
fb_render_caddyfile() {
  printf '# Written by the Hatamoto installer.\n'
  if [ -n "$3" ] && [ "$2" != off ]; then
    printf '{\n\temail %s\n}\n' "$3"
  fi
  case "$2" in
    off) printf 'http://%s {\n' "$1" ;;
    *) printf '%s {\n' "$1" ;;
  esac
  [ "$2" != internal ] || printf '\ttls internal\n'
  printf '\tencode zstd gzip\n\treverse_proxy 127.0.0.1:%s\n}\n' "$APP_PORT"
  if [ -n "${4:-}" ] && [ "$4" != "$1" ]; then
    case "$2" in
      off) printf '\nhttp://%s {\n\tredir http://%s{uri} permanent\n}\n' "$4" "$1" ;;
      internal) printf '\n%s {\n\ttls internal\n\tredir https://%s{uri} permanent\n}\n' "$4" "$1" ;;
      *) printf '\n%s {\n\tredir https://%s{uri} permanent\n}\n' "$4" "$1" ;;
    esac
  fi
}

# fb_banner LINK CODE [DOMAIN IP] prints the message the owner sees on the
# console and at login. DOMAIN and IP add the "waiting for DNS" line.
fb_banner() {
  printf '\n  Hatamoto is ready.\n\n'
  printf '  Open this link to create your owner account\n'
  printf '  (the setup code is already filled in):\n\n'
  printf '    %s\n\n' "$1"
  printf '  Setup code: %s\n' "$2"
  if [ -n "${3:-}" ]; then
    printf '  Domain:     %s (waiting for DNS -> %s;\n' "$3" "${4:-}"
    printf '              will switch automatically)\n'
  fi
  printf '  Updates:    automatic (stable channel)\n'
  printf '  Status:     systemctl status hatamoto-api\n\n'
  printf '  This message disappears once the owner account exists.\n\n'
}

# fb_is_public IP succeeds for a valid IPv4 address outside the private, loopback,
# link-local, shared (100.64.0.0/10) and "this network" ranges.
fb_is_public() {
  fb_valid_ip "$1" || return 1
  case "$1" in
    0.* | 10.* | 127.* | 169.254.* | 192.168.*) return 1 ;;
    172.*) fip_o="$(printf '%s' "$1" | cut -d. -f2)"; [ "$fip_o" -lt 16 ] || [ "$fip_o" -gt 31 ] ;;
    100.*) fip_o="$(printf '%s' "$1" | cut -d. -f2)"; [ "$fip_o" -lt 64 ] || [ "$fip_o" -gt 127 ] ;;
    *) return 0 ;;
  esac
}

# fb_local_ips prints the IPv4 addresses bound to this machine's interfaces.
fb_local_ips() {
  ip -4 -o addr show scope global 2>/dev/null | awk '{ for (i = 1; i < NF; i++) if ($i == "inet") { sub(/\/.*/, "", $(i + 1)); print $(i + 1) } }'
}

# fb_route_src prints the address this machine uses to reach the internet.
fb_route_src() {
  ip -4 route get 1.1.1.1 2>/dev/null | awk '{ for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit } }'
}

# fb_public_ip prints this machine's public IPv4 address. The setup link and the
# site name are built from it, so the answer of a third party (ipify) is not trusted blindly:
#   - HATAMOTO_PUBLIC_IP wins, unchecked;
#   - an ipify answer that is private, loopback or 0.0.0.0 is ignored;
#   - an ipify answer that is bound to a local interface is used;
#   - one that differs from a public address bound here loses to the local address (a warning names both);
#   - with no public address bound here (NAT providers such as EC2 or Lightsail) it is used, with a
#     warning naming both: set HATAMOTO_PUBLIC_IP to silence it;
#   - without an answer, the source address of the default route.
fb_public_ip() {
  if [ -n "$IN_PUBLIC_IP" ]; then
    fb_valid_ip "$IN_PUBLIC_IP" || die "HATAMOTO_PUBLIC_IP is not an IPv4 address: $IN_PUBLIC_IP"
    printf '%s\n' "$IN_PUBLIC_IP"
    return 0
  fi
  fpi_net="$(curl -4 --silent --fail --max-time 8 --retry 2 --proto '=https' --tlsv1.2 https://api.ipify.org 2>/dev/null || true)"
  fpi_src="$(fb_route_src)"
  if fb_valid_ip "$fpi_net" && ! fb_is_public "$fpi_net"; then
    warn "ignoring $fpi_net from api.ipify.org: not a public address"
    fpi_net=""
  fi
  if fb_valid_ip "$fpi_net"; then
    fpi_bound=0
    fpi_pub=""
    fb_is_public "$fpi_src" && fpi_pub="$fpi_src"
    for fpi_a in $(fb_local_ips); do
      [ "$fpi_a" != "$fpi_net" ] || fpi_bound=1
      [ -n "$fpi_pub" ] || ! fb_is_public "$fpi_a" || fpi_pub="$fpi_a"
    done
    if [ "$fpi_bound" = 1 ] || { [ "$fpi_pub" = "$fpi_net" ] && [ -n "$fpi_pub" ]; }; then
      printf '%s\n' "$fpi_net"
    elif [ -n "$fpi_pub" ]; then
      warn "api.ipify.org says $fpi_net but this machine has the public address $fpi_pub: using $fpi_pub (set HATAMOTO_PUBLIC_IP to choose)"
      printf '%s\n' "$fpi_pub"
    else
      warn "api.ipify.org says $fpi_net, which is not bound on this machine (behind NAT, source address ${fpi_src:-unknown}): using it; set HATAMOTO_PUBLIC_IP if it is wrong"
      printf '%s\n' "$fpi_net"
    fi
    return 0
  fi
  fb_valid_ip "$fpi_src" || die "cannot find the public IP address: set HATAMOTO_PUBLIC_IP"
  printf '%s\n' "$fpi_src"
}

# fb_dns_matches DOMAIN IP succeeds when DOMAIN has an A record equal to IP.
fb_dns_matches() {
  getent ahostsv4 "$1" 2>/dev/null | awk -v ip="$2" '$1 == ip { found = 1 } END { exit !found }'
}

# fb_env_get FILE KEY prints the value of KEY in a plain env file.
fb_env_get() {
  sed -n "s/^$2=//p" "$1" | head -n 1
}

# fb_env_edit FILE FUNC [ARG...] rewrites FILE with the output of "FUNC FILE ARG...".
# Every root-side read-modify-write of the env file goes through here: one flock on a
# lock file under /run (skipped when flock is missing), a unique temp file in the same
# directory that starts as a copy of the file (cp -p: same owner and mode), then an
# atomic rename. Two timers editing the file at once cannot lose each other's edit.
fb_env_edit() {
  fee_file="$1"
  fee_fn="$2"
  shift 2
  fee_lock="$(dest /run/hatamoto-env.lock)"
  mkdir -p "$(dirname "$fee_lock")"
  (
    if command -v flock >/dev/null 2>&1; then
      exec 9> "$fee_lock"
      flock 9 || exit 1
    fi
    fee_tmp="$(mktemp "$fee_file.XXXXXX")" || exit 1
    trap 'rm -f "$fee_tmp"' EXIT
    cp -p "$fee_file" "$fee_tmp" || exit 1
    "$fee_fn" "$fee_file" "$@" > "$fee_tmp" || exit 1
    mv -f "$fee_tmp" "$fee_file"
  )
}

# fb_psql runs psql as the postgres superuser; SQL comes on stdin so no secret is in a process list.
# Terse errors keep psql from echoing the failed statement (a password) to the console and logs.
fb_psql() {
  sudo -u postgres psql -X -q -v ON_ERROR_STOP=1 -v VERBOSITY=terse "$@"
}

# fb_as_app CMD... runs the hatamoto binary as the service user from the app
# directory with the service environment (never as root).
fb_as_app() {
  sudo -u "$APP_USER" sh -c 'envfile=$1; app=$2; shift 2; set -a; . "$envfile"; set +a; cd "$app" && HATAMOTO_DATA="$app/data" exec "$app/bin/hatamoto" "$@"' sh \
    "$(dest "$APP_DIR/config/hatamoto.env")" "$(dest "$APP_DIR")" "$@"
}

# fb_database creates the login role and database, or resets the role's password on a rerun.
# The role needs CREATEROLE: plugins get their own Postgres roles (see "Plugin
# database access" in the configuration reference) and the server creates them
# through the application role. It is not a superuser.
fb_database() {
  fd_pw="$1"
  fd_ready=0
  fd_i=0
  while [ "$fd_i" -lt 60 ]; do
    if [ "$(fb_psql -tA -c 'select 1' 2>/dev/null)" = 1 ]; then fd_ready=1; break; fi
    fd_i=$((fd_i + 1))
    fb_sleep
  done
  [ "$fd_ready" = 1 ] || die "PostgreSQL does not answer: check systemctl status postgresql"
  if [ "$(fb_psql -tA -c "select 1 from pg_roles where rolname = '$APP_USER'")" = 1 ]; then
    printf "SET log_min_error_statement = panic;\nALTER ROLE %s WITH LOGIN CREATEROLE PASSWORD '%s';\n" "$APP_USER" "$fd_pw" | fb_psql
  else
    printf "SET log_min_error_statement = panic;\nCREATE ROLE %s WITH LOGIN CREATEROLE PASSWORD '%s';\n" "$APP_USER" "$fd_pw" | fb_psql
  fi
  if [ "$(fb_psql -tA -c "select 1 from pg_database where datname = '$APP_USER'")" != 1 ]; then
    printf 'CREATE DATABASE %s OWNER %s;\n' "$APP_USER" "$APP_USER" | fb_psql
  fi
}

# fb_wait_ready waits up to 120 s for the app's own readiness probe. Only the
# HTTP status counts (that is the /ready contract); the body differs by release.
fb_wait_ready() {
  fwr_i=0
  while [ "$fwr_i" -lt 120 ]; do
    if curl -fsS -o /dev/null --max-time 3 "http://127.0.0.1:$APP_PORT/ready" 2>/dev/null; then return 0; fi
    fwr_i=$((fwr_i + 1))
    fb_sleep
  done
  die "hatamoto did not become ready in 120 s: see journalctl -u hatamoto-api"
}

# fb_admin_url prints the private admin address (the first line must be a URL: before the
# server's first start the command prints a sentence instead, so retry).
fb_admin_url() {
  fau_i=0
  while [ "$fau_i" -lt 30 ]; do
    fau_line="$(fb_as_app admin-url 2>/dev/null | head -n 1 || true)"
    case "$fau_line" in http://* | https://*) printf '%s\n' "$fau_line"; return 0 ;; esac
    fau_i=$((fau_i + 1))
    fb_sleep
  done
  die "hatamoto did not report its admin address: run 'hatamoto admin-url' as the $APP_USER user"
}

# fb_wait_proxy checks /health through Caddy. A certificate that is not issued yet
# is not an error: Caddy keeps retrying, so this only reports.
fb_wait_proxy() {
  fwp_host="$1"
  fwp_i=0
  while [ "$fwp_i" -lt 60 ]; do
    case "$IN_TLS" in
      off) fwp_out="$(curl -fsS --max-time 5 --resolve "$fwp_host:80:127.0.0.1" "http://$fwp_host/health" 2>/dev/null || true)" ;;
      internal) fwp_out="$(curl -fsSk --max-time 5 --resolve "$fwp_host:443:127.0.0.1" "https://$fwp_host/health" 2>/dev/null || true)" ;;
      *) fwp_out="$(curl -fsS --max-time 5 --resolve "$fwp_host:443:127.0.0.1" "https://$fwp_host/health" 2>/dev/null || true)" ;;
    esac
    [ -z "$fwp_out" ] || return 0
    fwp_i=$((fwp_i + 1))
    fb_sleep
  done
  return 1
}

# fb_ensure_host_keys: a sealed image has none; sshd needs them before anyone can log in.
fb_ensure_host_keys() {
  command -v ssh-keygen >/dev/null 2>&1 || return 0
  for feh_k in "$(dest /etc/ssh)"/ssh_host_*_key; do
    [ ! -e "$feh_k" ] || return 0
  done
  mkdir -p "$(dest /etc/ssh)"
  if [ -n "$R" ]; then ssh-keygen -A -f "$R" >/dev/null 2>&1 || true; else ssh-keygen -A >/dev/null 2>&1 || true; fi
  systemctl restart ssh >/dev/null 2>&1 || systemctl restart sshd >/dev/null 2>&1 || true
}

# fb_fresh_snakeoil makes this instance's own copy of the key PostgreSQL's default
# config points at (the seal removes the image's; a shared key would be no secret).
fb_fresh_snakeoil() {
  command -v make-ssl-cert >/dev/null 2>&1 || return 0
  # make-ssl-cert reads debconf, which another package job may hold locked for a while at boot.
  ffs_i=0
  until ffs_out="$(make-ssl-cert generate-default-snakeoil --force-overwrite 2>&1)"; do
    ffs_i=$((ffs_i + 1))
    [ "$ffs_i" -lt 120 ] || die "cannot generate the TLS key PostgreSQL needs: $ffs_out"
    fb_sleep
  done
}

# fb_valid_email ADDR succeeds for a plain single-line address (no spaces, braces or newline).
fb_valid_email() {
  case "$1" in *'
'*) return 1 ;; esac
  [ "${#1}" -le 254 ] || return 1
  printf '%s\n' "$1" | grep -Eq '^[A-Za-z0-9._%+-]+@[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?\.[A-Za-z][A-Za-z0-9-]*[A-Za-z0-9]$'
}

# fb_persist_one FILE NAME VALUE appends NAME=VALUE unless the file already has NAME
# (an image author's value wins) or VALUE is empty or not plain enough for systemd's
# EnvironmentFile and sh alike.
fb_persist_one() {
  [ -n "$3" ] || return 0
  ! grep -q "^$2=" "$1" || return 0
  case "$3" in
    *[!A-Za-z0-9@._:/+%-]*) warn "$2 has unusual characters: not saved for a resumed run"; return 0 ;;
  esac
  # A hand-written file may lack the final newline: do not glue onto its last line.
  [ ! -s "$1" ] || [ -z "$(tail -c1 "$1")" ] || printf '\n' >> "$1"
  printf '%s=%s\n' "$2" "$3" >> "$1"
}

# fb_persist_inputs saves the non-secret inputs where hatamoto-firstboot.service reads them,
# so a run that fails and resumes at the next boot sees what the user asked for.
# Never the setup code or any secret.
fb_persist_inputs() {
  fpi_file="$(dest /etc/default/hatamoto-install)"
  mkdir -p "$(dirname "$fpi_file")"
  [ -e "$fpi_file" ] || : > "$fpi_file"
  chmod 0600 "$fpi_file"
  fb_persist_one "$fpi_file" HATAMOTO_DOMAIN "${HATAMOTO_DOMAIN:-}"
  fb_persist_one "$fpi_file" HATAMOTO_TLS "${HATAMOTO_TLS:-}"
  fb_persist_one "$fpi_file" HATAMOTO_BACKUPS "${HATAMOTO_BACKUPS:-}"
  fb_persist_one "$fpi_file" HATAMOTO_PUBLIC_IP "${HATAMOTO_PUBLIC_IP:-}"
  fb_persist_one "$fpi_file" HATAMOTO_FIREWALL "${HATAMOTO_FIREWALL:-}"
  fb_persist_one "$fpi_file" HATAMOTO_ADMIN_EMAIL "${HATAMOTO_ADMIN_EMAIL:-}"
  fb_persist_one "$fpi_file" HATAMOTO_VERSION "${HATAMOTO_VERSION:-}"
  fb_persist_one "$fpi_file" HATAMOTO_PROXY "${HATAMOTO_PROXY:-}"
}

# fb_stage NAME runs a stage defined by another part.
fb_stage() {
  command -v "$1" >/dev/null 2>&1 || die "stage not available in this build: $1"
  "$1"
}

stage_firstboot() {
  set +x
  umask 077
  cd /
  fs_done="$(dest "$STATE_DIR")/firstboot.done"
  if [ -f "$fs_done" ]; then
    log "first boot already done"
    fb_proxy_refresh
    return 0
  fi
  [ -x "$(dest "$APP_DIR/bin/hatamoto")" ] || die "hatamoto is not installed: run the build stage first (install.sh build)"
  need_cmd sudo
  need_cmd curl
  case "$IN_TLS" in auto | internal | off) ;; *) die "HATAMOTO_TLS must be auto, internal or off" ;; esac
  [ -z "$IN_EMAIL" ] || fb_valid_email "$IN_EMAIL" || die "HATAMOTO_ADMIN_EMAIL is not an email address: $IN_EMAIL"
  proxy_resolve
  case "$IN_PROXY" in
    nginx) command -v nginx >/dev/null 2>&1 || die "HATAMOTO_PROXY=nginx but nginx is not installed: run install.sh with HATAMOTO_PROXY=nginx (prebuilt images use Caddy)" ;;
    apache) command -v apachectl >/dev/null 2>&1 || die "HATAMOTO_PROXY=apache but Apache is not installed: run install.sh with HATAMOTO_PROXY=apache (prebuilt images use Caddy)" ;;
  esac
  if [ "$IN_PROXY" != caddy ]; then
    [ "$IN_TLS" != auto ] || command -v certbot >/dev/null 2>&1 || die "HATAMOTO_PROXY=$IN_PROXY with HATAMOTO_TLS=auto needs certbot: run install.sh with HATAMOTO_PROXY=$IN_PROXY (prebuilt images use Caddy)"
    [ "$IN_TLS" != internal ] || need_cmd openssl
  fi
  fb_persist_inputs

  FB_TMP="$(mktemp -d)"
  trap 'rm -rf "$FB_TMP"' EXIT
  install -d -m 0700 "$(dest "$STATE_DIR")"
  fb_ensure_host_keys

  # Where the site lives: the domain when it already points here, else the sslip.io name.
  fs_ip="$(fb_public_ip)"
  fs_host="$(fb_sslip_name "$fs_ip")"
  fs_pending=""
  if [ -n "$IN_DOMAIN" ]; then
    fs_domain="$(printf '%s' "$IN_DOMAIN" | tr '[:upper:]' '[:lower:]')"
    fb_valid_domain "$fs_domain" || die "HATAMOTO_DOMAIN is not a valid host name: $IN_DOMAIN"
    if fb_dns_matches "$fs_domain" "$fs_ip"; then
      fs_host="$fs_domain"
    else
      fs_pending="$fs_domain"
      warn "$fs_domain does not point to $fs_ip yet: serving on $fs_host and switching automatically once it does"
    fi
  fi
  # The parts below (and the DNS switch) read these.
  # shellcheck disable=SC2034 # read by the DNS-switch part
  FB_IP="$fs_ip"
  # shellcheck disable=SC2034 # read by the DNS-switch part
  FB_HOST="$fs_host"
  # shellcheck disable=SC2034 # read by the DNS-switch part
  FB_PENDING_DOMAIN="$fs_pending"
  if [ "$IN_TLS" = off ]; then fs_base="http://$fs_host"; else fs_base="https://$fs_host"; fi

  # Secrets: a rerun after a failure keeps the ones already written.
  fs_envfile="$(dest "$APP_DIR/config/hatamoto.env")"
  if [ -f "$fs_envfile" ] && [ -n "$(fb_env_get "$fs_envfile" HATAMOTO_SECRET)" ]; then
    fs_dbpw="$(fb_env_get "$fs_envfile" DATABASE_URL | sed -n 's#^postgres://[^:]*:\([^@]*\)@.*#\1#p')"
    fs_secret="$(fb_env_get "$fs_envfile" HATAMOTO_SECRET)"
    fs_code="$(fb_env_get "$fs_envfile" HATAMOTO_SETUP_CODE)"
    # A missing code is fine once the owner exists (checked below, with PostgreSQL up):
    # the clean-up timer removed it before this resumed run.
    if [ -z "$fs_dbpw" ]; then
      die "the existing env file is incomplete: remove $fs_envfile and run again"
    fi
    log "resuming a first boot that did not finish"
  else
    fs_dbpw="$(fb_gen_hex 24)"
    fs_secret="$(fb_gen_hex 32)"
    if [ -n "$IN_SETUP_CODE" ]; then
      fb_check_code "$IN_SETUP_CODE" || die "HATAMOTO_SETUP_CODE is not acceptable"
      fs_code="$IN_SETUP_CODE"
    else
      fs_code="$(fb_gen_code)"
    fi
  fi

  fb_fresh_snakeoil
  # Swap before PostgreSQL, migrate and Caddy: a 1 GB machine can run out of memory in them.
  fb_stage setup_swap
  systemctl enable --now postgresql >/dev/null 2>&1 || die "cannot start postgresql"
  # A sealed image started PostgreSQL at boot without the key: bring it up again.
  systemctl restart postgresql >/dev/null 2>&1 || die "cannot restart postgresql"
  fb_database "$fs_dbpw"
  if [ -z "$fs_code" ]; then
    fs_owners="$(cd / && fb_psql -d hatamoto -tAc 'select count(*) from hatamoto_users' 2>/dev/null)" || fs_owners=0
    case "$fs_owners" in '' | 0 | *[!0-9]*) die "the existing env file is incomplete: remove $fs_envfile and run again" ;; esac
  fi

  fb_render_env "$fs_dbpw" "$fs_secret" "$fs_code" "$fs_base" > "$FB_TMP/hatamoto.env"
  install -m 0640 -o root -g "$APP_USER" "$FB_TMP/hatamoto.env" "$fs_envfile"
  fb_as_app migrate >/dev/null || die "database migration failed: see the output above"

  case "$IN_PROXY" in
    caddy)
      fs_caddy="$(dest /etc/caddy/Caddyfile)"
      mkdir -p "$(dirname "$fs_caddy")"
      if [ -f "$fs_caddy" ] && ! grep -q '^# Written by the Hatamoto installer' "$fs_caddy" && [ ! -e "$fs_caddy.orig" ]; then
        cp "$fs_caddy" "$fs_caddy.orig"
      fi
      fb_render_caddyfile "$fs_host" "$IN_TLS" "$IN_EMAIL" > "$FB_TMP/Caddyfile"
      install -m 0644 "$FB_TMP/Caddyfile" "$fs_caddy"

      # Restart, not just start: on a sealed image or a resumed run both services may
      # already be running with the package default config / the old env file.
      systemctl enable caddy >/dev/null 2>&1 || die "cannot enable caddy"
      systemctl restart caddy >/dev/null 2>&1 || die "cannot start caddy: see journalctl -u caddy"
      ;;
    *) fb_proxy_firstboot "$IN_PROXY" "$fs_host" "$IN_TLS" "$IN_EMAIL" ;;
  esac
  systemctl enable hatamoto-api >/dev/null 2>&1 || die "cannot enable hatamoto-api"
  systemctl restart hatamoto-api >/dev/null 2>&1 || die "cannot start hatamoto-api: see journalctl -u hatamoto-api"
  fb_wait_ready

  fs_admin="$(fb_admin_url)"
  printf '%s\n' "$fs_admin" > "$FB_TMP/link"
  install -m 0600 -o root "$FB_TMP/link" "$(dest "$STATE_DIR")/link"
  fs_link="$fs_admin/setup#code=$fs_code"

  if ! fb_wait_proxy "$fs_host"; then
    case "$IN_PROXY" in
      caddy)
        # With a public certificate the issuance may still be pending; with Caddy's own CA or plain http nothing can be.
        [ "$IN_TLS" = auto ] || die "no answer through Caddy: see journalctl -u caddy"
        warn "no answer through Caddy yet: the certificate may still be pending (Caddy keeps retrying); see journalctl -u caddy"
        ;;
      *) die "no answer through $IN_PROXY: see journalctl -u $(fb_proxy_service "$IN_PROXY")" ;;
    esac
  fi

  # Housekeeping parts, then the done marker last.
  fb_stage install_motd
  fb_stage install_dns_switch
  fb_stage setup_backups
  # Last, so a failed earlier part never leaves the timer to delete a code the resume needs.
  fb_stage install_setupcode_clean

  if [ -n "$fs_code" ]; then
    fb_banner "$fs_link" "$fs_code" "$fs_pending" "$fs_ip"
    if [ -z "$R" ] && [ -w /dev/console ]; then
      fb_banner "$fs_link" "$fs_code" "$fs_pending" "$fs_ip" > /dev/console 2>/dev/null || true
    fi
  else
    log "the owner account already exists: no setup code to show"
  fi
  [ "$IN_PROXY" = caddy ] || log "proxy: $IN_PROXY (change the domain later: install.sh set-domain HOST)"
  : > "$fs_done"
  log "first boot done"
}
