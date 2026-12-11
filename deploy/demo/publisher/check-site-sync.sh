#!/usr/bin/env bash
# check-site-sync.sh - is deploy/demo/publisher/site/ the publisher site-type seed of the themes repository, byte for byte?
# Reads the commit and path from site.pin next to this script. Env: HATAMOTO_THEMES_DIR (a checkout of the themes
# repository; unset: prints "skip: ..." and exits 0, so CI without that checkout stays green), HATAMOTO_THEMES_REF
# (compare against this ref instead of the pinned commit, e.g. origin/main to see whether the pin is behind).
# Exit: 0 same, 1 drift (the differing files are listed), 2 usage (no site.pin, unknown commit: fetch first).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
die() { echo "check-site-sync: $*" >&2; exit 2; }
[ -n "${HATAMOTO_THEMES_DIR:-}" ] || { echo "skip: set HATAMOTO_THEMES_DIR to a checkout of the themes repository"; exit 0; }
[ -f "$here/site.pin" ] || die "no site.pin next to this script"
commit=$(sed -n 's/^commit \([0-9a-f]\{7,40\}\)$/\1/p' "$here/site.pin"); path=$(sed -n 's/^path \(.*\)$/\1/p' "$here/site.pin")
[ -n "$commit" ] && [ -n "$path" ] || die "site.pin needs a commit and a path line"
ref=${HATAMOTO_THEMES_REF:-$commit}
git -C "$HATAMOTO_THEMES_DIR" cat-file -e "$ref^{commit}" 2>/dev/null || die "$ref is not in $HATAMOTO_THEMES_DIR (git fetch first)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
git -C "$HATAMOTO_THEMES_DIR" archive "$ref" "$path" | tar -x -C "$tmp" || die "cannot read $path at $ref"
if out=$(diff -rq "$tmp/$path" "$here/site"); then echo "ok: site/ matches $path at $ref"; else echo "drift between site/ and $path at $ref:"; printf '%s\n' "$out"; exit 1; fi
