# Theme gallery

`hatamoto gallery` renders one theme over a sample-content bundle into a folder of plain files, and records every attempt in a ledger. A web server then serves the folders at `/t/<theme>/`. The server needs no application and no database.

This is the build side of a demo gallery for theme authors and reviewers. It is not `hatamoto static export`, which exports a real site ([STATIC_EXPORT.md](STATIC_EXPORT.md)), and it does not change the theme package format ([PACKAGES.md](PACKAGES.md)).

- [What it is](#what-it-is)
- [Architecture](#architecture)
- [Commands](#commands)
- [Seed bundles](#seed-bundles)
- [Page kinds](#page-kinds)
- [Ledger](#ledger)
- [Serving](#serving)
- [Kit builds](#kit-builds)
- [CI](#ci)
- [Limits and known gaps](#limits-and-known-gaps)
- [Stage checklist](#stage-checklist)

Stability: the commands and the folder layout follow [STABILITY.md](../STABILITY.md).

## What it is

- One build is one theme version over one seed bundle. The result is `demos/<theme>/<version>/`, which is never edited afterwards.
- A per-theme `current` link says which version the gallery shows. Publishing moves the link; an older version is the rollback.
- Serving is `file_server` only ([deploy/gallery/gallery.caddy](../deploy/gallery/gallery.caddy)), so a demo stays up while the machine that built it is off.
- Every build leaves a row in the ledger, with the reasons when it failed, so a broken theme is visible without reading logs.

## Architecture

`hatamoto gallery build` runs these steps in one process. A process builds exactly one theme.

1. Read the package (`--package`) and check that its `theme.json` name and version match `<theme>@<version>`.
2. If `demos/<theme>/<version>/result.json` already says `built`, print `already built` and exit 0.
3. Add a ledger row (status `queued`).
4. Create a throwaway database `hatamoto_gallery_<8 hex>` on the server named by `HATAMOTO_GALLERY_PG_URL`, migrate it, and point this process at it: its own data and media directories, `PUBLIC_BASE_URL` set to `--base-url`, the worker off, `ENVIRONMENT=development`. The database is dropped when the build ends, whatever the outcome.
5. Install and activate the package, then apply the seed bundle through the real services (users, terms, media, entries, menus, theme settings).
6. Start the site's router without listening, and export the public site from it as an anonymous visitor, the way `static export` does. The fetch is wrapped by the build limits.
7. Probe one page of every page kind ([Page kinds](#page-kinds)).
8. Rewrite every address in the output so the demo works under `/t/<theme>/`, then check that every stylesheet link and local address resolves to a file in the folder.
9. Write `manifest.json` (size, hash and content type of every file) and `result.json`, and copy `assets/screenshot.png` from the package to `screenshots/` when it has one.
10. Move the staging folder to `<version>/`. A failed build leaves a `<version>/` that holds only `result.json`, and a later run replaces it. Finish the ledger row and rewrite the theme's `index.json`.

The throwaway database is why a build never touches the operator's site: the only table written in `DATABASE_URL` is the ledger.

Layout under `--out`:

```
<out>/demos/<theme>/<version>/index.html, 404.html, theme/assets/, media/, result.json, manifest.json, screenshots/
<out>/demos/<theme>/current -> <version>        relative link, swapped atomically
<out>/demos/<theme>/index.json                  rebuilt from every <version>/result.json
```

`index.json` lists the versions of one theme (version, status, finish time, files, bytes) and which one is current. A gallery front end can read it; `publish` and `gc` rewrite it.

A failed build never changes `current`.

## Commands

```
hatamoto gallery build <theme>@<version> --package FILE --bundle PATH --out DIR
                       [--base-url URL] [--timeout 120s] [--max-files 5000] [--max-bytes 50MB]
hatamoto gallery build-kit <kit>@<version>|FILE --out DIR [--grant P,P]
                       [--base-url URL] [--timeout 300s] [--max-files 5000] [--max-bytes 50MB]
hatamoto gallery publish <theme>@<version> --out DIR [--kit]
hatamoto gallery list [--theme T] [--failed] [--limit N]
hatamoto gallery gc <theme> --out DIR [--keep 3] [--kit]
```

`build-kit` is described in [Kit builds](#kit-builds). `publish` and `gc` take `--kit` to act on a kit build.

`build` prints one block and exits 0 when the build is `built`, 1 when it failed:

```
render   archive home notfound page search single taxonomy ... 7/7 kinds ok
limits   files 72/5000  bytes 3.5MB/50.0MB  time 1.5s/120s
warning  seed key "comments" is not applied
output   /srv/gallery/demos/<theme>/<version>/  (result.json, manifest.json, screenshots/)
ledger   hatamoto_gallery_builds #1 built
```

A failed build adds one `failed` line per reason before `output`.

- `--package` is a theme package (a `.hmp` from `hatamoto theme pack`; the build does not check the signature, so `--key` is optional). `--bundle` is a `seed.json` or a directory that holds one; both are required.
- `--out` is the gallery root. The folders go in `<out>/demos/`.
- `--base-url` is the origin the throwaway site pretends to have (default `https://gallery.invalid`). The rewrite pass removes it from the output, so the value does not reach the folder. This applies to theme builds. For a kit build, pick a `--base-url` that is not the origin of the docs link in the notices (`https://hatamoto.dev`), or the link is rebased into the kit folder.
- `--timeout`, `--max-files` and `--max-bytes` cap the build ([Limits and known gaps](#limits-and-known-gaps)). `--max-bytes` takes a plain byte count or a `K`, `M` or `G` suffix (`KB`, `MB`, `GB` also work).
- Re-running `build` for a version that is already built does nothing and exits 0. A built version is immutable; to change it, bump the theme version. A failed version can be rebuilt.

`publish` points `current` at a built version, prints `published <theme>@<version>: current -> <version>`, and refuses a version whose `result.json` is not `built`. When `DATABASE_URL` is set it also stamps the ledger (a database behind this binary is refused before the link moves); a version with no built row there (built elsewhere, for example in CI) is still published and prints a warning, and the exit status stays 0. Publishing an older version is the rollback.

`list` prints one line per recorded build, newest first: `<theme>@<version>  <status>  <first reason>`. `--failed` shows only failures.

`gc` removes failed versions, abandoned staging folders older than an hour, and built versions beyond the newest `--keep`. It never removes the published version.

Environment:

| Variable | Used by | Meaning |
| --- | --- | --- |
| `HATAMOTO_GALLERY_PG_URL` | `build` | A Postgres server whose role may create databases. Required. It is never taken from `DATABASE_URL`, so a site database server is not used by accident. |
| `DATABASE_URL` | `build`, `publish`, `list` | The ledger database, migrated with `hatamoto migrate`. When unset, `build` and `publish` run without a ledger and `list` refuses. |

## Seed bundles

A bundle is the sample content of one demo site, in the `seed.json` format that the site-type bundles use. Media files named in the bundle resolve inside the bundle directory and never outside it. The file is capped at 2 MB.

Applied in stage 1:

- `owner`: the first user, and an author profile when job title, bio or photo are given.
- `site`: name, tagline, colour, language and the header button.
- `media`: images, either a committed file or a generated PNG.
- `categories`.
- `people`: author profiles.
- `pages` and `posts`: content or sections, excerpt, category, featured image, `days_ago` and byline. The page flagged `home` becomes the front page.
- `menus`.
- `theme_settings`.

Skipped, each with a warning in `result.json`: `schemas`, `entries` and `comments`, and any key the loader does not know. A bundle that needs them still builds, and the demo shows what the rest produces.

Core does not know where a themes repository keeps its bundles. The caller picks the bundle and passes the path.

## Page kinds

The set of probed kinds comes from the package: every `layouts/*.html` is mapped to a kind (`single` or `single-<x>` to single, `archive*` to archive, `taxonomy*` to taxonomy, `home`, `author`, `search`, `page`, and `404` to notfound), and home, single, archive, page and notfound are always added. A theme without its own `single` layout is still probed for one, because the renderer falls back to the page layout and that fallback must produce a page. Layouts that are not page kinds (`base`, error and comment layouts) are ignored.

One page per kind is fetched from the rendered site and must answer the expected status (200, or 404 for notfound), an HTML content type, a non-empty body, and the seeded title of the page it asked for. A failure is recorded as a reason in `result.json` and the ledger:

| Reason | Cause |
| --- | --- |
| `kind "<k>": status <n>` | The page answered another status. |
| `kind "<k>": title "<t>" not found` | The page rendered without the seeded title, for example an empty `content` block. |
| `kind "<k>": body empty` | The page has no body. |
| `kind "<k>": content type "<t>" is not html` | The page is not HTML. |
| `kind "<k>": fetch failed: <err>` | The router returned an error. |
| `kind "<k>": the seed has no <thing>` | The bundle cannot exercise a layout the theme ships (for example `author` without `people`). Use a bundle that has the data. |

Other reasons name the step: `limit: ...` (a cap was hit), `export: ...`, `rebase: ...`, `link check: ...` (a stylesheet link or local address does not resolve in the folder; a `?query` or `#fragment` on the link is ignored) and `manifest: ...`.

## Ledger

The table `hatamoto_gallery_builds` holds one row per build attempt, so a retry adds a row. Columns:

| Column | Type | Meaning |
| --- | --- | --- |
| `id` | bigserial | Row id, printed in the `ledger` line. |
| `theme`, `version` | text | The build. |
| `status` | text | `queued`, `built`, `failed` or `published`. |
| `reasons` | jsonb | Failure reasons, an array of strings. |
| `log` | text | The transcript of the build, capped at 64 KB. |
| `files`, `bytes`, `duration_ms` | integer, bigint, integer | Size and time of the output. |
| `core_version` | text | The binary that built it. |
| `started_at`, `finished_at`, `published_at` | timestamptz | When the build ran and when `publish` stamped it. |

List the failures:

```sql
SELECT theme, version, reasons, started_at FROM hatamoto_gallery_builds WHERE status = 'failed' ORDER BY started_at DESC;
```

`hatamoto gallery list --failed` runs the same query. A build that is killed before it records its outcome stays `queued`.

A throwaway database is dropped when the build ends. A killed process can leak one; list them on the server named by `HATAMOTO_GALLERY_PG_URL`:

```sql
SELECT datname FROM pg_database WHERE datname LIKE 'hatamoto_gallery_%';
```

and drop any that no build is using.

## Serving

[deploy/gallery/gallery.caddy](../deploy/gallery/gallery.caddy) is a Caddy site block that the owner applies; nothing in this repository touches the box. Set `HATAMOTO_GALLERY_HOST` (the site address) and `HATAMOTO_GALLERY_ROOT` (the `--out` directory) in Caddy's environment.

- `/t/<theme>/<path>` serves `<out>/demos/<theme>/current/<path>`, with `index.html` for directories.
- A missing path inside a theme answers 404 with that theme's own `404.html`. Any other path answers an empty 404.
- Dot-files and staging folders answer 404. `result.json`, `manifest.json` and `index.json` stay public: they hold nothing secret and help theme authors.
- Pages carry HSTS, `X-Robots-Tag: noindex, nofollow, noarchive` and a `robots.txt` that disallows everything, because demos run sample content.
- The block uses `file_server` only. There is no `reverse_proxy`.

To roll back, publish an older built version: `hatamoto gallery publish <theme>@<older> --out DIR`. Caddy follows the link on the next request, with no reload.

## Kit builds

`hatamoto gallery build-kit` applies one site kit ([KITS.md](KITS.md)) to a throwaway site and exports every public page as an anonymous visitor. It uses the same throwaway database, limits, link check, result and ledger as `build`; only the input and the folder differ.

```
hatamoto gallery build-kit <kit>@<version> --out DIR      # a kit from the registry
hatamoto gallery build-kit FILE --out DIR                 # a local kit package
hatamoto gallery publish <kit>@<version> --kit --out DIR
hatamoto gallery gc <kit> --kit --out DIR [--keep 3]
```

- The input is one argument. `<kit>@<version>` with no `/` is a registry reference; anything else is a file, and its name and version come from its `kit.json`. Use `./` for a file name that contains `@`. A URL is not accepted.
- A registry kit is fetched and verified like `hatamoto kit apply`. If the registry's current version is not the requested one, the build fails and records why, so a wrong version never appears under the requested name. A local file is accepted as an unsigned dev package.
- The kit is applied in full, as `kit apply` does: plugins, theme, content types, pages, menus, forms and settings. The theme, the home page, comments and the community policy are switched on, as on a real site. The age confirmation is left off, because the gate would replace every page an anonymous visitor sees; the build records a warning when the kit asks for it. `--grant P,P` ticks extra plugin permissions with the same meaning as `kit apply --grant`; none are granted by default.
- The addresses are rewritten to `/k/<kit>/`, and the link check runs on the folder.
- Pages with a form, cart or account section get a notice that the feature needs a live site, and the search page is exported with a note. See [Notices in kit exports](STATIC_EXPORT.md#notices-in-kit-exports).
- Every page the kit declares is probed at its public path (the home page at `/`). A declared page that does not answer 200, or is not in the exported folder, fails the build and the reason names the page slug.
- `--timeout` defaults to 300s, because the apply step downloads plugins and themes. The other flags are the same as for `build`.

`build-kit` prints the block of `build`, with one more line before the exit:

```
pages    12/12 declared pages exported
```

It exits 0 when the kit is built or was already built, and 1 when it failed.

Layout under `--out`:

```
<out>/kits/<kit>/<version>/index.html, 404.html, theme/assets/, media/, result.json, manifest.json
<out>/kits/<kit>/current -> <version>
<out>/kits/<kit>/index.json
```

Kits have their own folder because registry names are only unique per kind: a kit and a theme can share a name. `result.json` keeps its `theme` key and holds the kit name there.

The ledger has no kind column, so a kit's rows are stored with the key `kit-<kit>` in the `theme` column. `list` shows them as `kit-<kit>@<version>`, and `list --theme kit-<kit>` filters them. A theme that is itself named `kit-<x>` would share rows with kit `<x>`; no registry package has such a name today.

The web server route for `/k/<kit>/` is not part of [deploy/gallery/gallery.caddy](../deploy/gallery/gallery.caddy) yet. It serves `<out>/kits/<kit>/current/` the same way `/t/<theme>/` serves a theme.

## CI

A theme repository can build its own demo on every change, so a layout that stops rendering fails the check. The step needs a Hatamoto binary that has `hatamoto gallery` and a local Postgres. This GitHub Actions step assumes both exist and that `THEME`, `VERSION` and `SEED` are set:

```yaml
- name: Build the demo
  env:
    HATAMOTO_GALLERY_PG_URL: postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable
  run: |
    hatamoto theme pack "themes/$THEME" --out "build/$THEME.hmp"
    hatamoto gallery build "$THEME@$VERSION" --package "build/$THEME.hmp" --bundle "$SEED" --out build/gallery
- name: Keep the demo
  if: always()
  uses: actions/upload-artifact@v4
  with:
    name: gallery-demo
    path: build/gallery
```

`build` exits 1 when the demo fails, which fails the step; `if: always()` still uploads `result.json` so the reasons are readable. Leave `DATABASE_URL` unset in CI: the build then runs without a ledger. Start Postgres with a service container or a local cluster (`initdb`, then `pg_ctl start`).

## Limits and known gaps

Limits, all reported in `result.json` and named in the failure reason when hit:

| Flag | Default | Cap on |
| --- | --- | --- |
| `--timeout` | 120s | The whole build, seeding included. |
| `--max-files` | 5000 | Files fetched. |
| `--max-bytes` | 50MB | Total bytes fetched. |

Known gaps:

- Addresses built by JavaScript at run time are not rewritten, so a script that assembles a root-relative path keeps the site root.
- Core produces no browser screenshots. The folder holds the package's own `assets/screenshot.png` only.
- Search results, forms, comments and booking are not part of a demo. The search kind is probed, but a form post goes nowhere.
- A demo shows only what the bundle seeds. `schemas`, `entries` and `comments` in a bundle are skipped.
- One process builds one theme. Run builds one after another.

## Stage checklist

Stage 1 (this document):

- [x] `build`, `publish`, `list` and `gc`.
- [x] Throwaway database per build, dropped afterwards.
- [x] Page kinds derived from the package, with failure reasons.
- [x] Time, file and size limits.
- [x] Addresses rewritten to `/t/<theme>/`, stylesheet links checked.
- [x] Ledger table and `list --failed`.
- [x] Caddy site block and the CI snippet.
- [ ] Applying the CI snippet in the themes repository, after its pinned core includes `gallery`.

Later stages:

- [ ] Every theme in the registry.
- [ ] A seed bundle format of its own, and a `theme check` that tells an author what is missing.
- [ ] External submissions: sanitising, quotas and review for content from outside.
- [ ] Moving the existing per-theme demo sites to the gallery, then shutting them down.
- [ ] Search, forms and booking in demos.
- [ ] Browser screenshots of each page kind.
