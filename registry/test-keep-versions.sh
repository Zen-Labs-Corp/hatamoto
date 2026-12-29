#!/usr/bin/env bash
# Offline test for registry/keep-versions.sh: fake archive and packages, no network, no build.
# Run: registry/test-keep-versions.sh
set -euo pipefail
export LC_ALL=C.UTF-8
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
script="$here/keep-versions.sh"
fail() { echo "FAIL: $*" >&2; exit 1; }
arch=$work/archive pk=$work/packages
mkdir -p "$arch" "$pk"

# archive <name> <version> <key> [ext (.kit or empty)] [kind] [build]: one archived build; its bytes are the file name.
archive() {
  local name=$1 v=$2 key=$3 ext=${4:-} kind=${5:-plugin} b=${6:-b1} f
  f=$arch/$name/$name-$v-aaaaaaaaaaaa-$key-$b$ext
  mkdir -p "$arch/$name"
  printf '%s' "$(basename "$f")" >"$f.hmp"
  jq -n --arg n "$name" --arg v "$v" --arg k "$key" --arg h "$(sha256sum "$f.hmp" | cut -d' ' -f1)" --arg kind "$kind" \
    '{name:$n,version:$v,key_id:$k,sha256:$h} + (if $kind == "plugin" then {} else {kind:$kind} end)' >"$f.json"
  echo "$f.hmp"
}
# Plugin "hello": newest 0.10.0 plus 7 older versions, one of them built twice and one with another key.
for v in 0.2.0 0.3.0 0.4.0 0.5.0 0.6.0 0.8.0 0.9.0; do archive hello $v K1 >/dev/null; done
archive hello 0.9.0 K1 "" plugin b2 >/dev/null
archive hello 0.7.0 K2 >/dev/null          # signed by a key that is not the newest file's
archive hello 0.11.0 K1 >/dev/null         # newer than the current file: never listed
cp "$(archive hello 0.10.0 K1)" "$pk/hello.hmp"
# Kit "hello" shares the name: its versions stay apart from the plugin's.
archive hello 1.0.0 K1 .kit kit >/dev/null
cp "$(archive hello 1.1.0 K1 .kit kit)" "$pk/hello.kit.hmp"
# A package with no archive at all, and one whose newest is not in the archive.
echo x >"$pk/plain.hmp"
echo y >"$pk/lone.hmp"; archive lone 1.0.0 K1 >/dev/null

"$script" "$arch" "$pk" >"$work/out" || fail "script failed: $(cat "$work/out")"
got=$(cd "$pk/versions/hello" && ls | tr '\n' ' ')
want="hello-0.5.0.hmp hello-0.6.0.hmp hello-0.8.0.hmp hello-0.9.0.hmp hello-1.0.0.kit.hmp "
[ "$got" = "$want" ] || fail "versions/hello = $got, want $want"
[ "$(cat "$pk/versions/hello/hello-0.9.0.hmp")" = "hello-0.9.0-aaaaaaaaaaaa-K1-b2" ] || fail "the last build of 0.9.0 must win"
[ ! -e "$pk/versions/plain" ] && [ ! -e "$pk/versions/lone" ] || fail "packages with no archived history got a versions directory"
[ -f "$pk/hello.hmp" ] && [ -f "$pk/hello.kit.hmp" ] || fail "the newest files must stay at the top level"

# keep=2: the newest plus one older.
"$script" "$arch" "$pk" 2 >/dev/null
[ "$(cd "$pk/versions/hello" && ls | tr '\n' ' ')" = "hello-0.9.0.hmp hello-1.0.0.kit.hmp " ] || fail "keep=2 left $(ls "$pk/versions/hello")"

# A corrupt archived file is a hard error.
echo tampered >"$arch/hello/hello-0.9.0-aaaaaaaaaaaa-K1-b2.hmp"
if "$script" "$arch" "$pk" >/dev/null 2>&1; then fail "a file that does not match its sidecar was accepted"; fi
echo "PASS: keep-versions"
