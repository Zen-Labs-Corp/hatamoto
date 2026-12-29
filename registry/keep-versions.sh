#!/usr/bin/env bash
# keep-versions.sh - put the older versions of every built package next to the newest.
#
# Usage: keep-versions.sh <archive-dir> <packages-dir> [keep]
#
# Run by `make registry` after the plugin, theme and kit builds and before
# `registry index`. For each <packages-dir>/<name>.hmp or <name>.kit.hmp it copies
# the keep-1 (default 4) next older archived versions to
# <packages-dir>/versions/<name>/<name>-<version>.hmp (.kit.hmp for a kit), so with
# the newest the registry holds the last 5. `registry index` lists them in each
# entry's "versions"; the single-version fields stay the newest, so older clients
# work unchanged.
#
# An archived build counts only when its sidecar was signed with the same key as the
# newest file, its .hmp matches the sidecar sha256 and its version is a plain x.y.z
# older than the newest. Of several builds of one version the last by file name wins.
set -Eeuo pipefail
export LC_ALL=C
die() { echo "keep-versions: $*" >&2; exit 1; }
[ $# -ge 2 ] && [ $# -le 3 ] || { echo "usage: $0 <archive-dir> <packages-dir> [keep]" >&2; exit 2; }
archive=$1 packages=$2 keep=${3:-5}
[[ $keep =~ ^[1-9][0-9]?$ ]] || die "keep must be a number from 1 to 99"
[ -d "$packages" ] || die "$packages is not a directory"
semver_re='^[0-9]+\.[0-9]+\.[0-9]+$'

rm -rf "$packages/versions"
shopt -s nullglob
for top in "$packages"/*.hmp; do
  file=$(basename "$top")
  case $file in
    *.kit.hmp) name=${file%.kit.hmp} ext=.kit ;;
    *) name=${file%.hmp} ext= ;;
  esac
  if [ ! -d "$archive/$name" ]; then
    echo "WARNING: keep-versions: no archive folder $archive/$name; $file gets no older versions (run make registry-pull-archive?)" >&2
    continue
  fi
  sum=$(sha256sum "$top" | cut -d' ' -f1)
  cur_key= cur_ver= cur_kind=
  for side in "$archive/$name"/"$name"-*"$ext".json; do
    # a plugin sidecar glob also matches a kit's (<name>-*.json): keep the kinds apart
    [ "$ext" = .kit ] || [[ $side != *.kit.json ]] || continue
    if [ "$(jq -r '.sha256 // empty' "$side")" = "$sum" ]; then
      cur_key=$(jq -r '.key_id // empty' "$side") cur_ver=$(jq -r '.version // empty' "$side") cur_kind=$(jq -r '.kind // "plugin"' "$side")
    fi
  done
  # Not built from the archive (nothing signed it there): nothing older to keep.
  [ -n "$cur_key" ] && [[ $cur_ver =~ $semver_re ]] || continue

  declare -A pick=()
  for side in "$archive/$name"/"$name"-*"$ext".json; do
    [ "$ext" = .kit ] || [[ $side != *.kit.json ]] || continue
    jq -e --arg k "$cur_key" --arg d "$cur_kind" '.key_id == $k and (.kind // "plugin") == $d' "$side" >/dev/null || continue
    v=$(jq -r '.version // empty' "$side")
    [[ $v =~ $semver_re ]] || continue
    [ "$v" != "$cur_ver" ] && [ "$(printf '%s\n%s\n' "$v" "$cur_ver" | sort -V | tail -n1)" = "$cur_ver" ] || continue
    hmp="${side%.json}.hmp"
    [ -f "$hmp" ] || die "$side has no $(basename "$hmp")"
    [ "$(sha256sum "$hmp" | cut -d' ' -f1)" = "$(jq -r '.sha256 // empty' "$side")" ] || die "$hmp does not match its sidecar sha256"
    pick[$v]=$hmp   # sidecars sort by file name, so the last build of a version wins
  done
  n=0
  while IFS= read -r v; do
    [ -n "$v" ] || continue
    (( n < keep - 1 )) || break
    mkdir -p "$packages/versions/$name"
    cp "${pick[$v]}" "$packages/versions/$name/$name-$v$ext.hmp"
    n=$((n + 1))
  done < <(printf '%s\n' "${!pick[@]}" | sort -rV)
  unset pick
  echo "keep-versions: $name $cur_ver (+$n older)"
done
