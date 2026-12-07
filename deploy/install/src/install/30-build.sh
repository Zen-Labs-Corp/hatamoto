
# Build stage: packages, the verified binary, the unit, the firewall. Safe to
# bake into an image: it creates no env file, secret, database role or Caddy
# site, and it never starts or enables hatamoto-api (the first-boot stage does).

APP_DIR=/opt/hatamoto
APP_USER=hatamoto
PGDG_KEY=/usr/share/keyrings/postgresql-archive-keyring.asc
CADDY_KEY=/usr/share/keyrings/caddy-stable-archive-keyring.asc
# Primary key fingerprint of the Caddy stable repository key (checked after download).
CADDY_KEY_FPR=65760C51EDEA2017CEA2CA15155B6D79CA56EA34 # gitleaks:allow
# Primary key fingerprint of the apt.postgresql.org key ACCC4CF8 (checked after download).
PGDG_KEY_FPR=B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8 # gitleaks:allow
BUILD_PACKAGES="ca-certificates curl jq openssl sudo iproute2 ufw unattended-upgrades caddy"

# build_proxy_packages prints the package list for the chosen proxy; caddy keeps BUILD_PACKAGES as is.
build_proxy_packages() {
  case "$IN_PROXY" in
    nginx) printf '%s\n' "${BUILD_PACKAGES% caddy} nginx certbot" ;;
    apache) printf '%s\n' "${BUILD_PACKAGES% caddy} apache2 certbot" ;;
    *) printf '%s\n' "$BUILD_PACKAGES" ;;
  esac
}

# build_proxy_guard refuses an explicit nginx or Apache on a machine the build already set up
# for Caddy (the Caddy package's /etc/caddy/Caddyfile or its repository present) when no choice
# is saved: the rerun would install a second web server. The installed binary is no signal: a
# nginx or Apache build that failed under an older installer leaves it too. Runs before any change.
build_proxy_guard() {
  [ "$IN_PROXY" != caddy ] || return 0
  ! grep -q '^HATAMOTO_PROXY=' "$(dest /etc/default/hatamoto-install)" 2>/dev/null || return 0
  if [ -e "$(dest /etc/caddy/Caddyfile)" ] ||
    [ -e "$(dest /etc/apt/sources.list.d/caddy-stable.list)" ]; then
    die "HATAMOTO_PROXY=$IN_PROXY but this machine is set up for caddy: that would install a second web server. Nothing changed (switching the proxy is a manual step, see the install guide)"
  fi
}

# build_record_proxy saves a non-default proxy choice so a later first-boot or rerun keeps it.
# It runs before any package, so a failed build still refuses another proxy.
build_record_proxy() {
  [ "$IN_PROXY" != caddy ] || return 0
  brp_file="$(dest /etc/default/hatamoto-install)"
  mkdir -p "$(dirname "$brp_file")"
  [ -e "$brp_file" ] || : > "$brp_file"
  chmod 0600 "$brp_file"
  ! grep -q '^HATAMOTO_PROXY=' "$brp_file" || return 0
  [ ! -s "$brp_file" ] || [ -z "$(tail -c1 "$brp_file")" ] || printf '\n' >> "$brp_file"
  printf 'HATAMOTO_PROXY=%s\n' "$IN_PROXY" >> "$brp_file"
}

# build_os prints "ID VERSION_ID CODENAME" from the os-release file, or dies.
# Ubuntu LTS 22.04, 24.04, 26.04 and Debian 12, 13 are supported; another Ubuntu
# release is tried with a warning (short-term releases work, they are just untested).
build_os() {
  bo_file="$(dest /etc/os-release)"
  bo_list="Ubuntu 22.04, 24.04, 26.04 LTS and Debian 12, 13 (amd64 or arm64)"
  [ -r "$bo_file" ] || die "cannot read /etc/os-release: supported systems are $bo_list"
  # shellcheck source=/dev/null
  bo_line="$( . "$bo_file" && printf '%s %s %s' "${ID:-}" "${VERSION_ID:-}" "${VERSION_CODENAME:-}" )"
  case "$bo_line" in
    "ubuntu 22.04 "* | "ubuntu 24.04 "* | "ubuntu 26.04 "* | "debian 12 "* | "debian 13 "*) ;;
    "ubuntu "*) warn "${bo_line% *} is not a supported LTS release; trying anyway (supported: $bo_list)" ;;
    *) die "unsupported system: ${bo_line% *}: supported systems are $bo_list" ;;
  esac
  printf '%s\n' "$bo_line"
}

# build_pg_major prints the PostgreSQL major to install: 16, 17 or 18 (default 18).
# An existing cluster keeps its major; HATAMOTO_PG_MAJOR may only confirm it.
build_pg_major() {
  bm_want="$IN_PG_MAJOR"
  case "$bm_want" in
    "" | 16 | 17 | 18) ;;
    *) die "HATAMOTO_PG_MAJOR must be 16, 17 or 18 (got $bm_want)" ;;
  esac
  bm_have=""
  for bm_dir in "$(dest /etc/postgresql)"/*; do
    case "${bm_dir##*/}" in
      *[!0-9]* | "") continue ;;
    esac
    [ -d "$bm_dir" ] || continue
    bm_have="$bm_have ${bm_dir##*/}"
  done
  # shellcheck disable=SC2046,SC2086 # the list is words on purpose
  set -- $bm_have
  if [ $# -eq 0 ]; then
    printf '%s\n' "${bm_want:-18}"
    return 0
  fi
  if [ $# -gt 1 ]; then
    [ -n "$bm_want" ] || die "several PostgreSQL clusters exist ($bm_have ): set HATAMOTO_PG_MAJOR to the one Hatamoto should use (16, 17 or 18)"
    case " $bm_have " in
      *" $bm_want "*) printf '%s\n' "$bm_want"; return 0 ;;
    esac
    die "HATAMOTO_PG_MAJOR=$bm_want matches none of the existing PostgreSQL clusters ($bm_have )"
  fi
  case "$1" in
    16 | 17 | 18) ;;
    *) die "the existing PostgreSQL cluster is version $1: Hatamoto needs 16, 17 or 18, and the installer does not migrate clusters" ;;
  esac
  [ -z "$bm_want" ] || [ "$bm_want" = "$1" ] ||
    die "HATAMOTO_PG_MAJOR=$bm_want, but the existing PostgreSQL cluster is version $1 (the installer does not migrate clusters)"
  printf '%s\n' "$1"
}

# build_policy_deny keeps packages from starting services while they install
# (a started Postgres or Caddy would create state the image must not carry).
build_policy_deny() {
  bp_file="$(dest /usr/sbin/policy-rc.d)"
  BUILD_POLICY=""
  [ ! -e "$bp_file" ] || return 0
  mkdir -p "$(dirname "$bp_file")"
  printf '#!/bin/sh\nexit 101\n' > "$bp_file"
  chmod 0755 "$bp_file"
  BUILD_POLICY="$bp_file"
}

build_policy_restore() {
  [ -z "${BUILD_POLICY:-}" ] || rm -f "$BUILD_POLICY"
  BUILD_POLICY=""
}

# build_apt_update runs apt-get update, retrying only while another process holds the
# package lists lock (DPkg::Lock::Timeout does not cover it): apt then says so on stderr.
# LC_ALL=C keeps that message untranslated; warnings of a successful update are still shown.
# Any other failure (network, bad repository) ends at once. At most HATAMOTO_APT_TRIES
# attempts (default 30), HATAMOTO_APT_RETRY_SLEEP seconds apart (default 10).
build_apt_update() {
  bau_try=1
  bau_err="$(mktemp)"
  while ! LC_ALL=C DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=600 update -qq 2> "$bau_err"; do
    cat "$bau_err" >&2
    if ! grep -Eq 'Could not get lock /var/lib/apt/lists|Unable to lock directory /var/lib/apt/lists' "$bau_err"; then
      rm -f "$bau_err"
      return 1
    fi
    if [ "$bau_try" -ge "${HATAMOTO_APT_TRIES:-30}" ]; then
      rm -f "$bau_err"
      return 1
    fi
    bau_try=$((bau_try + 1))
    sleep "${HATAMOTO_APT_RETRY_SLEEP:-10}"
  done
  cat "$bau_err" >&2
  rm -f "$bau_err"
}

# build_apt runs apt-get non-interactively; a failure removes the policy file and dies.
# A fresh cloud image holds the dpkg lock for its first minutes (apt-daily, cloud-init): wait for it.
# "update" goes through build_apt_update; the other verbs are not retried.
build_apt() {
  if [ "$1" = update ]; then
    build_apt_update || { build_policy_restore; die "apt-get update failed"; }
  elif ! DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=600 "$@"; then
    build_policy_restore
    die "apt-get $1 failed"
  fi
}

# build_pgdg_suite ID CODENAME prints the apt.postgresql.org suite to use. The
# five supported codenames publish their own suite and are not probed. An unknown
# codename is probed (retry, timeout) and falls back to the newest LTS suite of the
# same family only when the archive answers 404 or 410; any other failure dies,
# so a network hiccup never writes a foreign suite.
build_pgdg_suite() {
  case "$2" in
    jammy | noble | resolute | bookworm | trixie) printf '%s\n' "$2"; return 0 ;;
  esac
  case "$2" in
    *[!a-z0-9]*) die "unexpected distribution codename '$2'" ;;
  esac
  if [ -n "$2" ]; then
    bp_code="$(curl -sI --proto '=https' --tlsv1.2 --retry 3 --max-time 10 -o /dev/null -w '%{http_code}' \
      "https://apt.postgresql.org/pub/repos/apt/dists/$2-pgdg/Release" 2>/dev/null)" || bp_code=000
    case "$bp_code" in
      2*) printf '%s\n' "$2"; return 0 ;;
      404 | 410) ;;
      *) build_policy_restore; die "cannot check apt.postgresql.org for a '$2' suite (HTTP $bp_code)" ;;
    esac
  fi
  case "$1" in
    ubuntu) bp_suite=resolute ;;
    *) bp_suite=trixie ;;
  esac
  warn "apt.postgresql.org has no suite for '$2'; using $bp_suite"
  printf '%s\n' "$bp_suite"
}

# build_pgdg ID CODENAME adds the PostgreSQL project's apt repository, which
# carries every supported major (the distributions ship one or two). A list from an
# earlier fallback is rewritten when the codename has its own suite.
build_pgdg() {
  bg_list="$(dest /etc/apt/sources.list.d/pgdg.list)"
  bg_suite="$(build_pgdg_suite "$1" "$2")"
  if [ -f "$bg_list" ]; then
    [ "$bg_suite" != "$2" ] || grep -q " $bg_suite-pgdg " "$bg_list" || rm -f "$bg_list"
    [ ! -f "$bg_list" ] || return 0
  fi
  mkdir -p "$(dirname "$(dest "$PGDG_KEY")")" "$(dirname "$bg_list")"
  curl --fail --silent --show-error --retry 3 --proto '=https' --tlsv1.2 \
    --output "$(dest "$PGDG_KEY")" https://www.postgresql.org/media/keys/ACCC4CF8.asc ||
    { build_policy_restore; die "cannot fetch the PostgreSQL repository key"; }
  bg_fpr="$(build_key_fpr "$(dest "$PGDG_KEY")")"
  if [ "$bg_fpr" != "$PGDG_KEY_FPR" ]; then
    rm -f "$(dest "$PGDG_KEY")"
    build_policy_restore
    die "the PostgreSQL repository key has fingerprint ${bg_fpr:-unknown}, expected $PGDG_KEY_FPR"
  fi
  printf 'deb [signed-by=%s] https://apt.postgresql.org/pub/repos/apt %s-pgdg main\n' "$PGDG_KEY" "$bg_suite" > "$bg_list"
}

# build_key_fpr FILE prints the primary key fingerprint of an armored key file.
# apt trusts every key in a signed-by file, so a file with more than one primary
# key prints "several-keys" instead, which never matches a pin.
build_key_fpr() {
  gpg --show-keys --with-colons "$1" 2>/dev/null |
    awk -F: '$1 == "pub" { n++; p = 1; next } p && $1 == "fpr" { if (f == "") f = $10; p = 0 }
      END { print (n > 1) ? "several-keys" : f }'
}

# build_caddy ID CODENAME adds the Caddy project's apt repository on Ubuntu 22.04
# (jammy), whose archive has no caddy package; other systems keep the distro's.
build_caddy() {
  bk_list="$(dest /etc/apt/sources.list.d/caddy-stable.list)"
  [ "$1 $2" = "ubuntu jammy" ] || return 0
  [ ! -f "$bk_list" ] || return 0
  mkdir -p "$(dirname "$(dest "$CADDY_KEY")")" "$(dirname "$bk_list")"
  curl --fail --silent --show-error --retry 3 --proto '=https' --tlsv1.2 \
    --output "$(dest "$CADDY_KEY")" https://dl.cloudsmith.io/public/caddy/stable/gpg.key ||
    { build_policy_restore; die "cannot fetch the Caddy repository key"; }
  bk_fpr="$(build_key_fpr "$(dest "$CADDY_KEY")")"
  if [ "$bk_fpr" != "$CADDY_KEY_FPR" ]; then
    rm -f "$(dest "$CADDY_KEY")"
    build_policy_restore
    die "the Caddy repository key has fingerprint ${bk_fpr:-unknown}, expected $CADDY_KEY_FPR"
  fi
  printf 'deb [signed-by=%s] https://dl.cloudsmith.io/public/caddy/stable/deb/debian any-version main\n' "$CADDY_KEY" > "$bk_list"
}

# build_check_pg_dump MAJOR: backups need a pg_dump of the server's major version.
build_check_pg_dump() {
  need_cmd pg_dump
  bc_major="$(pg_dump --version | awk '{ for (i = 1; i <= NF; i++) if ($i ~ /^[0-9]+(\.[0-9]+)*$/) { split($i, p, "."); print p[1]; exit } }')"
  [ "$bc_major" = "$1" ] || die "pg_dump is version ${bc_major:-unknown}, not $1: nightly backups would fail"
}

build_user_and_dirs() {
  id -u "$APP_USER" >/dev/null 2>&1 ||
    useradd --system --home "$APP_DIR" --shell /usr/sbin/nologin "$APP_USER" ||
    die "cannot create the $APP_USER user"
  install -d -m 0755 "$(dest "$APP_DIR")"
  install -d -o root -g root -m 0755 "$(dest "$APP_DIR/bin")"
  install -d -o "$APP_USER" -g "$APP_USER" -m 0750 "$(dest "$APP_DIR/data")" "$(dest "$APP_DIR/uploads")"
  install -d -o root -g "$APP_USER" -m 0750 "$(dest "$APP_DIR/config")"
}

# build_binary installs the verified binary. An existing install is kept unless
# a version was asked for or it is older than the installer floor: the supervisor
# owns updates after that, but a binary below the floor cannot finish first boot.
# A version that cannot be read is kept.
build_binary() {
  bb_bin="$(dest "$APP_DIR/bin/hatamoto")"
  if [ -x "$bb_bin" ] && [ -z "$IN_VERSION" ]; then
    bb_have="$("$bb_bin" version 2>/dev/null | grep -Eo 'v[0-9]+\.[0-9]+\.[0-9]+' | head -n 1 || true)"
    if [ -z "$bb_have" ] || ! trust_version_lt "$bb_have" "$INSTALLER_MIN_VERSION"; then
      log "hatamoto is already installed, keeping it"
      return 0
    fi
    log "hatamoto $bb_have is older than $INSTALLER_MIN_VERSION, replacing it"
  fi
  bb_version="$(trust_pick_version)"
  bb_dir="$(mktemp -d)"
  trust_fetch "$bb_version" "$bb_dir/hatamoto"
  install -m 0755 -o root -g root "$bb_dir/hatamoto" "$bb_bin"
  rm -rf "$bb_dir"
  log "installed hatamoto $bb_version"
}

# build_unit installs the shipped unit with the shipped installer, both embedded verbatim.
build_unit() {
  bu_unit="$(dest /etc/systemd/system/hatamoto-api.service)"
  mkdir -p "$(dirname "$bu_unit")"
  bu_dir="$(mktemp -d)"
  payload_unit > "$bu_unit.new"
  payload_install_unit > "$bu_dir/install-unit.sh"
  UNIT="$bu_unit" sh "$bu_dir/install-unit.sh" >/dev/null || { rm -rf "$bu_dir"; die "cannot install the hatamoto-api unit"; }
  rm -rf "$bu_dir"
}

build_firewall() {
  [ "$IN_FIREWALL" != 0 ] || { log "firewall left alone (HATAMOTO_FIREWALL=0)"; return 0; }
  {
    ufw default deny incoming &&
      ufw default allow outgoing &&
      ufw allow 22/tcp &&
      ufw allow 80/tcp &&
      ufw allow 443/tcp &&
      ufw --force enable
  } >/dev/null || die "cannot configure the firewall (set HATAMOTO_FIREWALL=0 if the provider firewall does the job)"
}

build_unattended() {
  bu_conf="$(dest /etc/apt/apt.conf.d/20auto-upgrades)"
  mkdir -p "$(dirname "$bu_conf")"
  printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' > "$bu_conf"
  systemctl enable unattended-upgrades >/dev/null 2>&1 || warn "cannot enable unattended-upgrades"
}

# build_firstboot_files installs the first-boot script and the unit that runs it once.
build_firstboot_files() {
  bf_lib="$(dest "$LIB_DIR")"
  bf_unit="$(dest /etc/systemd/system/hatamoto-firstboot.service)"
  mkdir -p "$bf_lib" "$(dirname "$bf_unit")"
  payload_firstboot > "$bf_lib/firstboot.sh"
  chmod 0755 "$bf_lib/firstboot.sh"
  # /etc/default/hatamoto-install may carry the HATAMOTO_* inputs for a sealed image.
  cat > "$bf_unit" <<HM_UNIT
[Unit]
Description=Hatamoto first boot
ConditionPathExists=!$STATE_DIR/firstboot.done
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
Type=oneshot
EnvironmentFile=-/etc/default/hatamoto-install
ExecStart=/bin/sh $LIB_DIR/firstboot.sh first-boot
TimeoutStartSec=900

[Install]
WantedBy=multi-user.target
HM_UNIT
  systemctl daemon-reload
  systemctl enable hatamoto-firstboot.service >/dev/null 2>&1 || die "cannot enable hatamoto-firstboot.service"
}

stage_build() {
  sb_os="$(build_os)"
  sb_id="${sb_os%% *}"
  sb_codename="${sb_os##* }"
  sb_pg="$(build_pg_major)"
  proxy_resolve
  build_proxy_guard
  build_record_proxy
  arch >/dev/null
  need_cmd apt-get
  log "build stage on $sb_os, PostgreSQL $sb_pg"

  build_policy_deny
  build_apt update -qq
  build_apt install -y --no-install-recommends ca-certificates curl gnupg
  build_pgdg "$sb_id" "$sb_codename"
  case "$IN_PROXY" in caddy) build_caddy "$sb_id" "$sb_codename" ;; esac
  build_apt update -qq
  # shellcheck disable=SC2046,SC2086 # the list is words on purpose
  build_apt install -y --no-install-recommends -o Dpkg::Options::=--force-confold $(build_proxy_packages) "postgresql-$sb_pg"
  build_policy_restore
  build_check_pg_dump "$sb_pg"

  build_user_and_dirs
  build_binary
  build_unit
  build_firewall
  build_unattended
  build_firstboot_files
  log "build stage done"
}
