#!/usr/bin/env bash
# test-bump-compose-image.sh - offline test of scripts/bump-compose-image.sh. Run by `make check`.
set -euo pipefail
S="$(git rev-parse --show-toplevel)/scripts/bump-compose-image.sh"
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
F=$T/compose.yml
R=$T/README.md
mk() {
  cat >"$R" <<'Y'
`docker-compose.yml` runs `ghcr.io/zen-labs-corp/hatamoto:v1.0.0`:

    image: ghcr.io/zen-labs-corp/hatamoto:v1.0.0
Y
  cat >"$F" <<'Y'
services:
  db:
    image: postgres:16
  hatamoto:
    image: ghcr.io/zen-labs-corp/hatamoto:v1.0.0
  mailpit:
    image: axllent/mailpit:v1.34
Y
}
mk; cp "$F" "$T/orig"; cp "$R" "$T/rorig"
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "bump to v1.4.6 failed"
grep -qxF '    image: ghcr.io/zen-labs-corp/hatamoto:v1.4.6' "$F" || fail "image line not rewritten"
[[ $(grep -c 'hatamoto:v1.4.6' "$R") == 2 ]] || fail "README tags not rewritten"
! grep -q 'v1.0.0' "$R" || fail "README still has the old tag"
[[ $(diff "$T/orig" "$F" | grep -c '^>') == 1 ]] || fail "more than one line changed"
cp "$F" "$T/once"; cp "$R" "$T/ronce"
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "second run failed"
cmp -s "$T/once" "$F" && cmp -s "$T/ronce" "$R" || fail "second run changed the files"
for bad in 1.4.6 v1.4 v1.4.6-rc.1 v01.4.6 vX.Y.Z; do
  mk; rc=0; bash "$S" "$bad" "$F" "$R" >/dev/null 2>&1 || rc=$?
  [[ $rc == 2 ]] || fail "$bad: exit $rc, want 2"
  cmp -s "$T/orig" "$F" && cmp -s "$T/rorig" "$R" || fail "$bad: file changed"
done
grep -v 'hatamoto:v1' "$T/orig" >"$F"; cp "$F" "$T/zero"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "zero image lines: exit $rc, want 1"
cmp -s "$T/zero" "$F" || fail "zero image lines: file changed"
mk; echo '    image: ghcr.io/zen-labs-corp/hatamoto:v1.1.0' >>"$F"; cp "$F" "$T/two"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "two image lines: exit $rc, want 1"
cmp -s "$T/two" "$F" || fail "two image lines: file changed"
mk; echo 'no tag here' >"$R"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "README without a tag: exit $rc, want 1"
cmp -s "$T/orig" "$F" || fail "README without a tag: compose changed"
# render.yaml and the DO template next to the compose file are bumped with it.
mkspecs() {
  mk; mkdir -p "$T/.do"
  cat >"$T/render.yaml" <<'Y'
services:
  - type: web
    image:
      url: ghcr.io/zen-labs-corp/hatamoto:v1.0.0
Y
  cat >"$T/.do/deploy.template.yaml" <<'Y'
spec:
  services:
    - name: hatamoto
      image:
        registry_type: GHCR
        repository: hatamoto
        tag: v1.0.0
Y
  cp "$T/render.yaml" "$T/render.orig"; cp "$T/.do/deploy.template.yaml" "$T/do.orig"
}
unchanged() { # label: nothing was written (compose, README, render, DO)
  cmp -s "$T/orig" "$F" && cmp -s "$T/rorig" "$R" && cmp -s "$T/render.orig" "$T/render.yaml" \
    && cmp -s "$T/do.orig" "$T/.do/deploy.template.yaml" || fail "$1: a file changed"
}
mkspecs; cp "$F" "$T/orig"; cp "$R" "$T/rorig"
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "bump with specs failed"
grep -qxF '      url: ghcr.io/zen-labs-corp/hatamoto:v1.4.6' "$T/render.yaml" || fail "render url not rewritten"
grep -qxF '        tag: v1.4.6' "$T/.do/deploy.template.yaml" || fail "DO tag not rewritten"
[[ $(diff "$T/render.orig" "$T/render.yaml" | grep -c '^>') == 1 ]] || fail "render: more than one line changed"
[[ $(diff "$T/do.orig" "$T/.do/deploy.template.yaml" | grep -c '^>') == 1 ]] || fail "DO: more than one line changed"
cp "$T/render.yaml" "$T/render.once"; cp "$T/.do/deploy.template.yaml" "$T/do.once"
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "second run with specs failed"
cmp -s "$T/render.once" "$T/render.yaml" && cmp -s "$T/do.once" "$T/.do/deploy.template.yaml" || fail "second run changed the specs"
# a spec on an old tag alone makes the run a bump again
cp "$T/render.orig" "$T/render.yaml"
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "run with stale render failed"
cmp -s "$T/render.once" "$T/render.yaml" || fail "stale render not rewritten"
# explicit paths in another directory
mkspecs; mkdir "$T/other"; mv "$T/render.yaml" "$T/other/r.yaml"; mv "$T/.do/deploy.template.yaml" "$T/other/d.yaml"
bash "$S" v1.4.6 "$F" "$R" "$T/other/r.yaml" "$T/other/d.yaml" >/dev/null || fail "explicit 5-arg bump failed"
grep -q 'hatamoto:v1.4.6' "$T/other/r.yaml" && grep -q 'tag: v1.4.6' "$T/other/d.yaml" || fail "explicit files not rewritten"
# no partial bump: zero or two url lines, a missing explicit path, a DO file for another image
mkspecs; : >"$T/render.yaml"; cp "$T/render.yaml" "$T/render.orig"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "zero url lines: exit $rc, want 1"; unchanged "zero url lines"
mkspecs; echo '      url: ghcr.io/zen-labs-corp/hatamoto:v1.1.0' >>"$T/render.yaml"; cp "$T/render.yaml" "$T/render.orig"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "two url lines: exit $rc, want 1"; unchanged "two url lines"
mkspecs
rc=0; bash "$S" v1.4.6 "$F" "$R" "$T/missing.yaml" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "missing explicit render: exit $rc, want 1"; unchanged "missing explicit render"
mkspecs; sed -i 's/repository: hatamoto/repository: other/' "$T/.do/deploy.template.yaml"; cp "$T/.do/deploy.template.yaml" "$T/do.orig"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "foreign DO image: exit $rc, want 1"; unchanged "foreign DO image"
# docs pages next to the compose file (docs/site/...) are bumped with it, prose included.
mkdocs() {
  mkspecs; mkdir -p "$T/docs/site/start-here" "$T/docs/site/getting-started"
  for d in start-here/quickstart.md getting-started/install-docker.md; do
    cat >"$T/docs/site/$d" <<'Y'
Pull the image, such as `v1.0.0`.

       image: ghcr.io/zen-labs-corp/hatamoto:v1.0.0
       db: postgres:16

Compose v2 runs it. A later tag like v1.0.10 stays.
Y
  done
  Q=$T/docs/site/start-here/quickstart.md; D=$T/docs/site/getting-started/install-docker.md
  cp "$Q" "$T/q.orig"; cp "$D" "$T/d.orig"
  cp "$F" "$T/orig"; cp "$R" "$T/rorig"
}
docs_unchanged() { # label: nothing was written anywhere
  unchanged "$1"
  cmp -s "$T/q.orig" "$Q" && cmp -s "$T/d.orig" "$D" || fail "$1: a docs file changed"
}
mkdocs
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "bump with docs failed"
for p in "$Q" "$D"; do
  ! grep -q 'v1\.0\.0' "$p" || fail "$p: old tag left"
  grep -q 'v1\.0\.10' "$p" && grep -q 'postgres:16' "$p" && grep -q 'Compose v2' "$p" || fail "$p: decoy changed"
  [[ $(grep -o 'v1\.4\.6' "$p" | wc -l) == 2 ]] || fail "$p: want 2 new tags"
done
cp "$Q" "$T/q.once"; cp "$D" "$T/d.once"
out=$(bash "$S" v1.4.6 "$F" "$R")
[[ $out == "all files already on v1.4.6" ]] || fail "second run with docs: $out"
# a stale docs page alone makes the run a bump again
cp "$T/q.orig" "$Q"
out=$(bash "$S" v1.4.6 "$F" "$R")
[[ $out != "all files already on v1.4.6" ]] && cmp -s "$T/q.once" "$Q" || fail "stale quickstart not rewritten"
# adjacent old tags (one space, one comma apart) are all rewritten
mkdocs; echo 'a v1.0.0 v1.0.0 v1.0.0, v1.0.0,v1.0.0 x v1.0.10' >>"$Q"
bash "$S" v1.4.6 "$F" "$R" >/dev/null || fail "bump with adjacent tags failed"
! grep -q 'v1\.0\.0' "$Q" || fail "adjacent old tag left"
grep -qxF 'a v1.4.6 v1.4.6 v1.4.6, v1.4.6,v1.4.6 x v1.0.10' "$Q" || fail "adjacent tags wrong"
# a docs page without a pin
mkdocs; grep -v 'hatamoto:v1' "$T/q.orig" >"$Q"; cp "$Q" "$T/q.orig"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "docs without a pin: exit $rc, want 1"; docs_unchanged "docs without a pin"
# two different tags in one docs page
mkdocs; echo '       image: ghcr.io/zen-labs-corp/hatamoto:v1.1.0' >>"$D"; cp "$D" "$T/d.orig"
rc=0; bash "$S" v1.4.6 "$F" "$R" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "two docs tags: exit $rc, want 1"; docs_unchanged "two docs tags"
# explicit paths in another directory, and a missing explicit path
mkdocs; mkdir "$T/other2"; mv "$Q" "$T/other2/q.md"; mv "$D" "$T/other2/d.md"
bash "$S" v1.4.6 "$F" "$R" "" "" "$T/other2/q.md" "$T/other2/d.md" >/dev/null || fail "explicit 7-arg bump failed"
grep -q 'hatamoto:v1.4.6' "$T/other2/q.md" && grep -q 'hatamoto:v1.4.6' "$T/other2/d.md" || fail "explicit docs not rewritten"
mkdocs
rc=0; bash "$S" v1.4.6 "$F" "$R" "" "" "$T/missing.md" >/dev/null 2>&1 || rc=$?
[[ $rc == 1 ]] || fail "missing explicit quickstart: exit $rc, want 1"; docs_unchanged "missing explicit quickstart"
rm -rf "$T/docs" "$T/other2"
echo "bump-compose-image tests ok"
