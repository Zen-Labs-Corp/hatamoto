# Command line

`hatamoto` runs operator commands directly against `DATABASE_URL`, over the same services the API and the MCP server use. Output goes to stdout; logs (warnings and errors) go to stderr.

```
hatamoto entity list [--schema S] [--status S] [--search Q] [--limit N]
hatamoto entity get <id>
hatamoto entity create --schema S --name N [--slug SLUG] [--attributes JSON | --attributes-file F] [--publish] [--as EMAIL]
hatamoto entity publish <id> [--as EMAIL]
hatamoto entity unpublish <id> [--as EMAIL]

hatamoto schema impact <slug> [--schema FILE] [--rename old=new]... [--json]   # fingerprint, field changes and what uses them

hatamoto redirect list [--search Q]
hatamoto redirect create --from /old --to /new [--status 301]
hatamoto redirect delete <id>

hatamoto analytics crawlers [--from D] [--to D] [--limit N]      # AI-crawler fetches per page and agent
hatamoto analytics first-crawls [--from D] [--to D] [--limit N]
hatamoto analytics referrals [--from D] [--to D]                 # AI-assistant visits per day

hatamoto export <file.tar.gz> [--no-submissions]
hatamoto import <file.tar.gz> [--force]                          # --force imports an archive made under a different server secret and drops the commenter emails
hatamoto import wordpress (--url URL --user U --app-password P | --wxr FILE) [--scan-only] [--resume RUN] [--audit-url URL] [--seo-file FILE] [--redirects-file FILE] [--no-probe-redirects] [--form-file FILE]... [--form-entries] [--no-forms]
hatamoto import substack|ghost|feed <file> [--author NAME|ID] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]
hatamoto static export [--out DIR] [--target dir|s3]       # plain files of the public site (not the archive export)
hatamoto render --as-of TIME [--out DIR] (--all | PATH...)  # the public site's HTML as it was at TIME
hatamoto gallery build <theme>@<version> --package F --bundle PATH --out DIR [--base-url URL] [--timeout D] [--max-files N] [--max-bytes SIZE]
hatamoto gallery build-kit <kit>@<version>|FILE --out DIR [--grant P,P] [--base-url URL] [--timeout D] [--max-files N] [--max-bytes SIZE]
hatamoto gallery publish <theme>@<version> --out DIR [--kit]
hatamoto gallery list [--theme T] [--failed] [--limit N]
hatamoto gallery gc <theme> --out DIR [--keep N] [--kit]

hatamoto builder convert [--dry-run] [--verify-render] [--entity ID]

hatamoto locales convert --suggest | --plan FILE [--apply] | --revert ID [--force] | --history  [--json | --text]

hatamoto keys generate [--name N] [--dir D]
hatamoto theme pack <dir> [--key F] [--out F]
hatamoto theme pack (--archive F --sha256 H | --package F) [--registry] [--expect-name N] [--screenshot-out D] [--key F] [--out F]
hatamoto theme check <dir> | --archive F --sha256 H | --package F [--registry] [--expect-name N] [--screenshot-out D]
hatamoto plugin pack <dir> [--key F] [--out F]
hatamoto plugin pack --list-dirs
hatamoto theme dev <dir> [--no-activate]
hatamoto package install <file|url|name> [--grant P,P|all] [--source upload|url|dev] [--dev] [--confirm]
hatamoto package list [--json]
hatamoto package remove language-pack <tag>
hatamoto kit check <dir|file> [--package F] [--expect-name N]
hatamoto kit pack <dir> --key F [--out F] [--expect-name N]
hatamoto kit apply <name|file|url> [--accept-comment-warnings] [--grant P,P] [--activate-theme] [--homepage] [--dry-run] [--dev]
hatamoto kit list
hatamoto theme activate <name|default> [--force]
hatamoto apikey create --name N --scopes a,b [--out FILE] [--as EMAIL] [--description D] [--rate-limit N]
hatamoto apikey list [--json]
hatamoto apikey revoke <id>
hatamoto admin-url                                                # print the admin address (the full link when PUBLIC_BASE_URL or the site address is set)
hatamoto admin-url set <path> [--i-understand-weak]               # store a new admin address; a weak one is refused without the flag
hatamoto admin-url random                                         # store a new random admin address
hatamoto plugin settings set <plugin> key=value...   # key=@FILE or key=- reads the value from a file (max 1 MiB) or stdin; `@@x` sets the literal `@x`
hatamoto version [--json]                                        # version, commit, SDK and edition; --json adds the schema head
hatamoto supervise                                                # run `serve` as a child; releases, health gate, rollback
hatamoto update apply --file F --record R [--sig S]               # install a signed release from local files
hatamoto update rollback [--force]                                # back to the previous release (--force: even a bad-listed one)
hatamoto update status                                            # mode, channel, pin and the last update check (needs the database)
hatamoto update check [--dry-run]                                 # check the channel now (--dry-run: decide, install nothing)
hatamoto update pin vX.Y | unpin                                  # stay on one minor line; security releases still apply
hatamoto update apply vX.Y.Z [--force] [--no-backup]              # download, verify and install a named release, majors too; --no-backup skips the pre-update backup
hatamoto update retry vX.Y.Z [--force] [--no-backup]              # re-install a version that failed its health check, once the cause is fixed
hatamoto backup create [--config P] [--with-media]                 # full backup to $HATAMOTO_DATA/backups (needs the database); --config stores your env file; with MEDIA_STORAGE=s3 the backup holds a media manifest, and --with-media adds the bytes
hatamoto backup list [--json] [--remote]                           # needs only the data dir; --remote lists the off-site bucket (HATAMOTO_OFFSITE_*)
hatamoto backup delete <id>
hatamoto media migrate --to s3|local [--dry-run]                    # copy the media library between local disk and object storage (HATAMOTO_MEDIA_S3_*): verified by sha256, resumable, the source is kept; needs DATABASE_URL
hatamoto media strip-location [--dry-run]                          # remove GPS and other location tags from the stored originals of public JPEG, PNG and WebP images; needs DATABASE_URL
hatamoto backup restore <id|path.tar> [--dry-run] [--force] --admin-url DSN [--config-out P]   # --force restores a backup made under a different server secret and drops the commenter emails, and 2FA, the SMTP password, the off-site key and the spam secret stay unreadable (`user reset-2fa` clears 2FA); rebuild a clean machine from a backup; --dry-run checks and writes nothing; --from-offsite <id> replaces <id|path.tar> and downloads from the off-site bucket
hatamoto backup restore-in-place <id>                              # run by the supervisor for the restore in Settings > Backups; not for manual use
hatamoto registry index <dir> --key F [--meta F] [--out F] [--url-prefix P] [--valid-days N]   # N is 1 to 180, default 90
hatamoto registry page <registry.json> [--out F] [--title T] [--intro T] [--write-url U] [--submit-url U] [--install-hint T] [--trusted-key K]   # static plugin directory page from a signed index, for operators without a CMS page
```

`supervise`, `update apply` and `update rollback` need no database. `supervise` is what the systemd unit and the image run; `update apply` verifies the record signature and the artifact hash against the keys built into the binary, stages the release under `$HATAMOTO_DATA/releases/<version>` and signals the supervisor to switch. A supervisor counts as running while it holds the lock on `supervisor.pid`. Without one, the command moves the links and tells you to restart; that release is health-gated at the next supervisor start. Run it as the service user (never root) and from the service's directory or with `HATAMOTO_DATA` set: the data dir is `./data` otherwise, and the command refuses a directory with no supervisor state. `update rollback` refuses a bad-listed previous release unless `--force`. Those two commands fetch nothing from the network. `update status|check|pin|unpin` read the update settings and need `DATABASE_URL`; `update apply vX.Y.Z` and `update retry vX.Y.Z` download from the release channel (`retry` removes a bad-listed version from the list and installs it through the full gate again; it needs `DATABASE_URL` for the plugin check and refuses a version that failed verification). `update apply vX.Y.Z` takes a backup first and exits non-zero, installing nothing, when it fails; `--no-backup` skips it for that run. `backup create|list|delete|restore` write and read `$HATAMOTO_DATA/backups`; run them as the service user. `backup restore` needs `--admin-url`, a superuser connection string used once for the plugin role setup, and `DATABASE_URL` set to the app role on an empty database; `--dry-run` runs every check and writes nothing. `backup create` and the backup that `update` takes read media from `MEDIA_UPLOAD_DIR` (default `./uploads`, relative to the current directory), so run them from the service's directory or set `MEDIA_UPLOAD_DIR`; a missing media directory or missing referenced files fail the backup. `media migrate` reads the object storage side from `HATAMOTO_MEDIA_S3_*` whatever `MEDIA_STORAGE` says, copies every file the library references and re-reads each copy to compare its sha256, skips files already at the destination with the same sha256 (so a stopped run resumes), never deletes the source, exits non-zero when a file fails and prints the next step (`MEDIA_STORAGE=s3` and a restart, or unset it for `--to local`). `--dry-run` writes nothing. With `MEDIA_STORAGE=s3`, `backup create` stores `media-manifest.json` instead of the media bytes, and `--with-media` copies the bytes too. See [BACKUPS.md](BACKUPS.md) and [UPGRADES.md](UPGRADES.md).

`media strip-location` works on the active store (local disk, or `MEDIA_STORAGE=s3`). It reads every public JPEG, PNG and WebP original and rewrites only those that carry location tags (GPS and XMP location fields), editing the metadata in place: pixels, orientation and other metadata are untouched, nothing is re-encoded. On local disk the file is swapped in by an atomic rename, and the stored size is updated. `--dry-run` prints `N public images checked, M carry location tags (would be rewritten)` and writes nothing; a real run prints `M rewritten, F failed.` and exits non-zero when a file fails. GIF, AVIF, HEIC and RAW files are listed as skipped, because their location tags are not rewritten. Already clean files are left alone, so a second run rewrites nothing. New uploads and replacements are cleaned the same way when they are stored. Old copies in a versioned bucket, a CDN cache or earlier backups are not touched. Run it when nothing is uploading or importing.

`admin-url` needs `DATABASE_URL`. A new address is stored at once and applies after a restart; the command says so. When `HATAMOTO_ADMIN_PATH` is set, that pin is what the server serves and what `admin-url` prints, and the command adds a note with the stored value. A path that is invalid or reserved (for example one a page or redirect already uses) is refused and the command exits 1. A weak address (easy to guess) is refused unless you pass `--i-understand-weak`, which records that you accepted it. The address is private to your install: it is not a stable contract.

`hatamoto healthcheck` exits 0 when the local server answers `/health` (the image's `HEALTHCHECK`; uses `API_PORT`).

Unattended installs (no admin session needed; each writes the database and a running server applies it within seconds):

- `theme activate` runs the checks of Admin > Themes (the theme must exist, render, and cover the section types the content uses; `--force` skips the last) and is audited. `default` is the built-in theme. The CLI runs no plugin code, but it knows the template funcs, partials and sections of the installed, enabled plugins (a func renders empty during the check), so install the plugins first and the theme that calls them second. Unlike the admin, which activates after showing the missing sections, the CLI refuses to activate while sections are missing unless you pass `--force`.
- `apikey create` prints the key **once**: to the new file `FILE` with mode 0600 (an existing file is never overwritten, and no key is created if the file cannot be written), or, without `--out`, alone on stdout (the details go to stderr). Scopes are validated as in the admin. A key acts with its creator's authority, so it is created as `--as EMAIL` or the oldest owner. The audit log records name, scopes and prefix, never the key.
- `apikey list` prints every key with id, name, prefix, scopes, state (`active`, `inactive` for a paused key that can be re-enabled, or `revoked`), last use and creation time; `--json` gives the same fields under `api_keys`; the key and its hash are never shown. `apikey revoke <id>` revokes the key as Admin > API keys does: a running server refuses it at once, the audit log records `api_key.revoked` with actor `cli`; revoking a revoked key changes nothing and exits 0; an unknown id exits 1. Logs of these commands go to stderr, so stdout holds only the data.
- `plugin settings set` takes top-level `key=value` pairs. Values are read as the property's schema type (strings stay text; numbers, booleans, arrays and objects are JSON), merged over the stored settings (write-only values such as secrets are kept unless set), validated against the plugin's `settings_schema` as in the admin, saved and audited (key names only). Put a secret in a file or on stdin, not on the command line, where other local users can read it: `plugin settings set acme token=@/run/secrets/acme` or `... token=-`. The result is validated with the schema defaults applied, so a required property that has a default need not be set. Cached sitemaps that depend on a setting refresh with their TTL.
- `theme check` validates a theme (theme.json, screenshot, package limits) from a directory, an author zip (`--archive F --sha256 H`) or a packed `.hmp` (`--package F`) without a key, refuses a malformed `menus` block (menu locations, see [THEMES.md](THEMES.md#menu-locations-menus)), refuses a malformed `csp.fontHosts` / `csp.styleHosts` list and prints a `warning:` line for font and stylesheet URLs the page policy would block (see [THEMES.md](THEMES.md#font-and-style-hosts-cspfonthosts-cspstylehosts)), and writes nothing except the screenshot when `--screenshot-out D` is given. `--registry` adds the rules of the theme directory: a valid screenshot is required and `default` is refused; `--expect-name N` refuses a theme with another name. `theme pack` takes the same source flags and options, for registry builders. See [THEMES_WRITE_AND_SUBMIT.md](THEMES_WRITE_AND_SUBMIT.md).
- `package install <name>` (an argument that is not an existing file or an `http(s)` URL) installs the plugin, else the theme, with that name from the registry, or from the developer index when the registry lacks it. A name finds plugins and themes only, so install a language pack from a file or a URL, with the same trust and `--confirm` rules (the same or an older version, or another signer, needs `--confirm`; a higher version of an installed tag replaces it). A developer package is refused while the owner's switch is off:

  ```
  acme-seo is a developer package (signed by Acme, key 3f9a1c2b7d4e5f60, not reviewed by Hatamoto).
  Developer packages are off on this site. An owner can turn them on in
  Admin > Plugins > Package security > Allow developer packages.
  ```

  A package signed by another key than the index lists, or an update signed by another key than the installed version, is refused and `--confirm` does not change that. On success the line ends with `(developer: <author>, key <id>)`. `HATAMOTO_DEVELOPER_REGISTRY_URL=off` disables the developer index ([PACKAGES.md](PACKAGES.md#developer-packages)).
- `package remove language-pack <tag>` removes the installed pack of that tag and writes `package.uninstall` to the audit log. It prints `language-pack <name> is not installed` and exits 1 when there is none. A running server applies the change within seconds. Plugins and themes are removed in the admin.
- `package list` shows installed plugins, themes and language packs with version, source, signer and the active theme; `--json` also reports `allow_unsigned` and `allow_developer`.

- `kit check` and `kit pack` need no database and no network. `kit apply` sets a site up from a signed kit (plugins, theme, content types, pages, menus) and records it; it is audited as `kit.apply`. Comments go on only with `--accept-comment-warnings` and a site address; the community policy of a content type goes on only with the same flag (it accepts that warning too) and needs no address. Permissions the owner must tick (the "Handle with care" ones and `ui.allow:*`) are granted only when named in `--grant`, as `<plugin>:<permission>` (a bare name works when one plugin of the kit asks for it). Applying a second time changes nothing. `kit list` shows the applied kits and the registry's. `package install` refuses a kit. See [KITS.md](KITS.md).

Packages (signing, trust, the registry): see [PACKAGES.md](PACKAGES.md); to publish a plugin or a theme, see [PLUGINS_WRITE_AND_SUBMIT.md](PLUGINS_WRITE_AND_SUBMIT.md#part-2-publish-your-plugin) and [THEMES_WRITE_AND_SUBMIT.md](THEMES_WRITE_AND_SUBMIT.md#part-2-publish-your-theme). `package install` and `theme dev` write the database; a running server applies the change within seconds.

Dates are `YYYY-MM-DD` (UTC); the default range is the last 30 days.

## schema impact

`hatamoto schema impact <slug>` shows the fingerprint of a content type (`event@4f2a`) and which installed plugins and theme templates use it. It only reads: nothing is written and no plugin runs.

```
hatamoto schema impact event                                   # fingerprint and current dependents
hatamoto schema impact event --schema new-event.json           # what saving this schema would change
hatamoto schema impact event --schema new.json --rename place=venue
```

- With `--schema FILE` (`-` reads standard input, at most 1 MiB) the first line reads `event@4f2a -> event@9c1d (breaking)`, followed by the field changes, the plugins and the templates the change touches. Without it the first line is the current fingerprint and the sections list the current dependents.
- A field removed, renamed or retyped, or made required, is breaking. An added optional field is not. A rename is seen only when you pass `--rename old=new` (repeatable); otherwise it reads as one field removed and another added.
- `plugins:` lists plugins whose manifest names the type in `uses_types` (with the fingerprint they were built against) or as `entity_schema`. `templates:` lists `package: package/file:line` for each template line that reads a field, marked `uses` when the template names the type and `may use` when it does not. An `unchecked:` line names packages that could not be scanned; an empty `templates:` section is then not proof that nothing uses the type. The same names are in the `unchecked` member of the REST report.
- `--json` prints the full report. The command exits 0 whatever it finds.
- Template matching is textual; the limits are in [THEMES.md](THEMES.md#schema-impact-scan).

## builder convert

`hatamoto builder convert` moves pages from `attributes.page_sections` to a `page_doc` v2 tree ([BUILDER.md](BUILDER.md)).

```
hatamoto builder convert --dry-run --verify-render     # report only; writes nothing
hatamoto builder convert                               # convert every page
hatamoto builder convert --entity <id>                 # one page
```

- Each page is rendered both ways with the same view and the bytes are compared **before** any write. Real runs always verify; `--verify-render` makes a dry run do it too. A page that renders differently is not written, and the command exits 1.
- Writes use the entity service (`UpdateEntity`, summary "Converted to builder doc"): one version per page, the stored `page_sections` left as it is. The page keeps its modified date (`updated_at`): a lossless shape change is not a content edit, so `dateModified` and the sitemap `lastmod` do not change. Pages that already have a `page_doc` are skipped, so a second run changes nothing. `--revert` is no longer supported: it exits 1 with "unsupported: the page_sections mirror is no longer maintained".
- `serve` logs `pages without page_doc` once at boot with the number of pages still to convert (a read-only count).
- Output: one row per page (`id`, `slug`, result), then `pages: N convertible: N render-identical: N diffs: N skipped (already v2): N`.
- Verification uses the built-in theme; the CLI does not load the active theme package. Like the other CLI writes it does not fire plugin events or run plugin `before_save`; a running server clears its page cache within seconds after the change.

## locales convert

`hatamoto locales convert` turns region page trees into core locales. Full guide, plan format and checklist: [LOCALE_CONVERSION.md](LOCALE_CONVERSION.md).

```
hatamoto locales convert --suggest                     # print a plan from the data; writes nothing
hatamoto locales convert --plan plan.json              # dry run: print the report; writes nothing
hatamoto locales convert --plan plan.json --apply      # apply (re-analyses under the lock)
hatamoto locales convert --history                     # list conversions
hatamoto locales convert --revert 1 [--force]          # undo conversion 1
```

- Give exactly one of `--suggest`, `--plan`, `--revert`, `--history`. `--apply` needs `--plan`; `--force` needs `--revert`. `--json` (default) prints JSON, `--text` a readable summary; they exclude each other.
- `--suggest` prints the plan on stdout and warnings on stderr.
- Exit codes: 0 ok (a dry run with no blocking errors, a finished apply or revert), 2 blocking errors (the report or the refusal list is printed), 1 usage, IO or any other failure.
- Apply and revert lock writes for up to 5 seconds: editors' saves wait, public pages keep serving. A running server picks the change up within the content poll interval (3 seconds, 1 second in development); no restart is needed. Like the other CLI writes it fires no plugin events.
- Run the migrations first; a database on an older layout reports `trigger_guard_missing`.

## refs rebuild

`hatamoto refs rebuild` rebuilds the index of where each entry is used: reference fields of entries, menu items that link to an entry, and theme settings fields declared with `x-entity-schema`.

```
hatamoto refs rebuild
```

- It reads the stored content and rewrites the index table `hatamoto_entry_refs`. Running it twice gives the same result, and it is safe while the site runs.
- A daily worker job does the same (`entry_refs_rebuild`; the first run comes a few minutes after start, and `WORKER_DISABLE_JOBS` can switch it off).
- Saves keep the index current as they happen. Run the command after a bulk SQL change or an import, which write around the save path.

## i18n

`hatamoto i18n` works with the two catalogs of core strings: public strings (IDs start with `core.`) and admin strings (IDs start with `admin.`). Each has an English text declared in the Go source next to the code that prints it.

```
hatamoto i18n extract [--root DIR] [--scope public|admin] [--out FILE|-] [--check] [--literals]   # write the English catalogs from the source
hatamoto i18n import --locale fr [--dry-run] FILE|-           # save a translated catalog as owner overrides
hatamoto i18n check FILE.hmp|DIR                              # list missing, stale and extra IDs of a language pack
hatamoto i18n pack DIR [--key F] [--out F]                    # build a language pack .hmp from language-pack.json and catalog/
```

- `extract` reads the Go source, so run it in `backend/` of a checkout or pass `--root`. It writes `internal/i18n/catalog/public.en.json` and `internal/i18n/catalog/admin.en.json` only when the content changed. `--scope public` or `--scope admin` writes one of them. `--out FILE` writes elsewhere and `--out -` prints to stdout; without `--scope` it means the public catalog. `--check` writes nothing, lists the differences as `+ id`, `- id` and `~ id`, and exits 2 when a committed file is out of date. `--literals` writes nothing and prints how many admin texts bypass the catalog, per directory, with a total. It needs no database. `--literals` cannot be combined with `--scope public`.
- `import` reads a catalog file of at most 4 MiB, from `FILE` or from stdin with `-`. The file is an object with `format` (1), `scope` (`public`), `locale` and `entries`, and each entry has `id`, `text` and, for plural strings, `plural` with a text per category. Start from the English file and translate the texts. Only format 1 is read; any other or missing `format` is refused and nothing is saved.
- The `locale` in the file must be empty or match `--locale`, which keeps an English copy from being saved under the wrong tag.
- Empty texts and texts equal to the English source are skipped. Every other text is checked against the catalog: the ID must exist, the placeholders must match the English text, and the text must pass the text rules. Rows are saved in one transaction, so a failure saves none of them.
- `--dry-run` validates the file, prints how many strings it would save and opens no database.
- Exit codes: 0 ok, 2 drift for `extract --check` or at least one refused row for `import` (every problem is printed and nothing is saved), 1 usage, IO or any other failure.
- Import is an upsert: strings missing from the file keep their saved text. A running server picks up changes within 60 seconds. To reset a string to English, clear it under Settings > Locales > Language texts; the same page imports a catalog file.

`check` and `pack` work on language packs: the format, the text rules and the limits are in [PACKAGES.md](PACKAGES.md#language-packs).

- `check` takes a `.hmp` file or a pack directory, packs the directory in memory and compares the pack to this core's English catalog. It needs no database or network and does not check the signature (install does). It has no flags. It prints `<tag> (version V, format F)`, then `public: T of N translated`, with `, K outdated` appended when some entries are stale. Under that come the lines `missing <id>`, `stale <id>` and `extra <id> (dropped at install)`. A missing line may end with a note: `placeholders`, `not plural` or `plural: <form>`. A pack with `theme.default.` entries gets a `built-in theme: T of N translated` block of the same kind; one without prints `built-in theme: not covered`. A pack without `catalog/public.json` prints `public: not in this pack` and no built-in theme line. A pack with admin text gets an `admin: T of N translated` block of the same kind; while this core has no admin strings it prints `admin: N entries, not measured`.
- Exit codes for `check`: 0 when nothing is missing, stale or extra, 2 when any ID is, 1 for a refused pack (a format outside what this core reads names both numbers, for example `catalog format 3, this core reads 1`) or an IO error.
- `pack` packs `language-pack.json`, `catalog/public.json` and `catalog/admin.json` and nothing else, refuses links, and signs with the key file `--key` (default `$HATAMOTO_SIGNING_KEY`). The output is `<name>-<version>.hmp` unless `--out` says otherwise, where the name is the lower-case tag. Without a key it prints an `UNSIGNED` warning. Install the result with `package install`.

## static export

`hatamoto static export` renders the public site to plain files in a directory or an S3-compatible bucket. It is not `hatamoto export`, which writes an archive ([EXPORT.md](EXPORT.md)). Guide, layout and known gaps: [STATIC_EXPORT.md](STATIC_EXPORT.md).

```
hatamoto static export --out /srv/site-static         # directory (absolute path)
hatamoto static export --target s3                    # S3-compatible bucket
hatamoto static export                                # the target saved in the hosting settings
```

```
$ hatamoto static export --out /srv/site-static
static: 214 pages, 61 assets, 388 media files  (38.2 MB)
static: changed 12, unchanged 651, removed 3
static: wrote _redirects (41 rules) + 41 redirect stubs, 404.html
static: swapped /srv/site-static (previous kept at /srv/site-static.prev)
static: done in 9.1s, 0 errors

$ hatamoto static export --target s3
static: uploading 12 changed, deleting 3 removed (last) to s3://site/
static: done in 14.0s, 0 errors

$ hatamoto static export --out /srv/site-static      # a page fails to render
static: error: /blog/x: render 500
static: export failed, /srv/site-static unchanged
```

- `--out DIR` writes to a directory and implies `--target dir`. The path must be absolute. The previous output is kept as `DIR.prev`. `--out` with `--target s3` is an error, and so is a positional argument.
- `--target dir|s3` picks the target. With neither flag the command uses the saved settings, and without those it stops with `no target: pass --out DIR or --target s3`.
- For `--target s3` set `HATAMOTO_STATIC_S3_ENDPOINT`, `HATAMOTO_STATIC_S3_REGION`, `HATAMOTO_STATIC_S3_BUCKET`, `HATAMOTO_STATIC_S3_PREFIX`, `HATAMOTO_STATIC_S3_ACCESS_KEY` and `HATAMOTO_STATIC_S3_SECRET_KEY`. They are used when the bucket variable is set; otherwise the saved settings apply. The secret key is never printed.
- Exit codes: 0 ok, 1 the export failed, was refused or another export is running, 2 usage error. A failed export to a directory changes nothing that is published. A failed export to S3 can stop after some uploads: the CLI then prints `static: export failed, s3://bucket/ partially updated (no deletes)`: an upload failure deletes nothing and writes no manifest. If a delete or the manifest write fails, it prints `partially updated` (some objects were deleted). Run it again to finish.
- The command needs `DATABASE_URL` and never migrates: with pending migrations it asks you to run `hatamoto migrate` first. It starts no worker and no listener.
- Run it as the service user from the service's directory (or with `HATAMOTO_DATA` and `MEDIA_UPLOAD_DIR` set) so the server secret and the media directory resolve.
- The admin Hosting page and automatic triggers come in a later change; until then this command is the way to run an export.

## render

`hatamoto render` writes the public site's HTML as it was at a past time. It uses the kept history of pages, menus, redirects and settings, so it answers questions such as what a page said last March. It is an operator command with database access: it needs no admin session, and it ignores the switches of the public content API.

```
hatamoto render --as-of 2026-03-14T09:30 --out ./snap /pricing /about
hatamoto render --as-of 2026-03-14 --all --out ./snap
```

```
$ hatamoto render --as-of 2026-03-14T09:30 --out ./snap /pricing /about
render: as of 2026-03-14 09:30 Europe/Stockholm (2026-03-14T08:30:00Z)
render: 2 pages written to ./snap (0 failed), theme Kiri

$ hatamoto render --as-of 2026-03-14 --all --out ./snap
render: as of 2026-03-14 23:59 Europe/Stockholm (2026-03-14T22:59:59Z)
render: 412 pages written to ./snap (0 failed), theme Kiri

$ hatamoto render --as-of 2019-01-01 /pricing
render: 2019-01-01 is before the kept history
```

- `--as-of TIME` is required. Use RFC 3339 (`2026-03-14T08:30:00Z`), or `YYYY-MM-DD` and `YYYY-MM-DDTHH:MM` in the site timezone. A date alone means the end of that day in the site timezone. A time in the future is a usage error.
- `--out DIR` is where the files go. The default is `render-` plus the UTC time, for example `render-20260314T0830`.
- `PATH...` renders the given paths. Each starts with `/` and has no `..` and no query string. Flags may come before, between or after the paths. Each page is written to the same file name that `static export` uses, for example `/pricing` becomes `pricing/index.html`.
- `--all` renders every page of the sitemap set as it was then, together with the files those pages need. The directory must be missing or empty. Use either `--all` or paths, not both.
- The output is the public view at that time: published content only, as a visitor saw it. It has no notice bar. Robots, sitemap, `llms.txt` and feed files are not written, because they describe the site as it is today.
- If history starts after TIME, the command renders the earliest recorded state and prints the time it used. If the owner's history retention is shorter than the distance to TIME, the command stops with `render: TIME is before the kept history`.
- The retention floor limits the public `?as_of`, this command and the admin history API: `/api/v1/history/{kind}/{id}` answers `410` for an `as_of` before the floor, `/api/v1/timeline` starts at the floor, and `/api/v1/history` leaves out states that ended before it.
- The pages use the theme that is active now, because theme history is not kept yet. The summary names it. When that theme cannot load, the pages use the built-in theme and a line after the summary says so.
- The command never records traffic. It writes no request log line, no 404 log entry, no redirect hit and no analytics, and it starts no export run. It does not touch the live caches, so a running server shows no change.
- It refuses like `static export`: in the demo, while the site access gate is on, and when no site URL is set. The refusal is printed as `render: refused: ...`.
- Exit codes: 0 ok, 1 a page failed to render, the time is before the kept history or the command was refused, 2 usage error. A path that did not exist at TIME fails with `render: PATH: HTTP 404`, and the other paths are still written.
- The command needs `DATABASE_URL` and never migrates. It starts no worker and no listener.
- Run it as the service user from the service's directory, as for `static export`.

## gallery

`hatamoto gallery` builds static demos of a theme: one theme version over one seed bundle into `<out>/demos/<theme>/<version>/`, with a ledger of every build. Guide, folder layout, ledger schema and CI snippet: [THEME_GALLERY.md](THEME_GALLERY.md).

```
hatamoto gallery build example@1.0.0 --package build/example.hmp --bundle seeds/blog --out /srv/gallery
hatamoto gallery build-kit shop@1.0.0 --out /srv/gallery
hatamoto gallery publish shop@1.0.0 --kit --out /srv/gallery
hatamoto gallery publish example@1.0.0 --out /srv/gallery
hatamoto gallery list --failed
hatamoto gallery gc example --out /srv/gallery --keep 3
```

- `build` needs `HATAMOTO_GALLERY_PG_URL`, a Postgres server whose role can create databases. Each build creates a throwaway database there and drops it at the end. `--package` and `--bundle` are required; `--timeout` (120s), `--max-files` (5000) and `--max-bytes` (50MB) cap the build.
- `build` exits 0 when the version is built or was already built, and 1 when it failed (the reasons are printed and stored in `result.json`). `publish` refuses a version that is not built.
- `DATABASE_URL` names the ledger database. `build` and `publish` run without a ledger when it is unset; `list` needs it. Run `hatamoto migrate` first.
- `gc` removes failed versions and built versions beyond `--keep`, never the published one.
- `build-kit` applies one site kit (a registry `<kit>@<version>` or a kit file) to a throwaway site and exports it into `<out>/kits/<kit>/<version>/` for `/k/<kit>/`. It prints the `build` block plus a `pages` line, exits 0 or 1 the same way, and defaults to `--timeout 300s`. `publish --kit` and `gc --kit` act on `<out>/kits`. Ledger rows use the key `kit-<kit>`. See [Kit builds](THEME_GALLERY.md#kit-builds).

## Module commands

A build that registers Go modules (see [Go module extension points](PLUGIN_API.md#go-module-extension-points)) lists their commands under `module commands:` in `hatamoto help`. A standard build has none, and its help text is unchanged.

- Core command names always win: a module command with the name of a core command is never run, including a name core adds in a later release, so use a module-specific prefix for command names.
- A module command exits with the code it chose through `cli.Exit`, from 1 to 255. Any other code, and any plain error, exits 1.
- `hatamoto migrate` runs the module migrations after the core ones and exits non-zero if one of them fails.
- `hatamoto migrate status` adds one `module <name>` section for each module that registered migrations.
- `hatamoto serve` logs a failed module migration and keeps running, but does not start the background services of that module.

## Notes

- `entity create` makes a draft unless `--publish` is given. Attributes are validated against the schema and rich-text HTML is sanitised, as in the API. The theme-driven sanitising of HTML section fields needs the running server's theme; rendering still sanitises them.
- The CLI is a separate process, but its page and menu writes add a row to a content change log in the database. A running server notices it within about one poll interval (3 seconds, 1 outside production) and clears its page cache, so a published page shows without a restart. While writes keep arriving (an import) purges are coalesced and a change can take up to about 15 seconds to show, followed by a final purge once the writes stop.
- `--as EMAIL` attributes the change (`created_by` / `updated_by`) to an existing user and applies that user's role: a contributor cannot publish, an author changes only their own entries. Without it the columns stay empty and the command runs as the system, with no role limit and never held for review. With the site's review switch on, a change made `--as` a user who may not publish without review is not written: `entity publish` prints `Sent for review (change N). It goes live when a reviewer approves it.` and exits 0 (`create --publish` creates the draft and prints the same line after it).
- Writes are audited: `entity create|publish|unpublish`, `redirect create|delete`, `user create`, `user reset-password` and `media sweep` / `media adopt` with `--apply` and `media strip-location` (real run) add a row to the audit log. The actor is `cli`, or the `--as` user for entity commands; `list` and `get` write nothing. A registered audit sink that refuses the row makes an entity command fail and change nothing.
- The CLI builds the entity service without the server's plugin host. `entity create`, `publish` and `unpublish` instead queue the event in the database, in the same transaction as the change. A running server delivers it once, within about one poll interval (3 seconds, 1 outside production; longer while an idle site backs off), as the same `entity.*` event an admin change sends, so plugins and webhooks see it. A server that starts later delivers rows queued in the last 10 minutes (so a change made during a restart still reaches plugins) and drops older ones without sending them. If the entity is gone by then, nothing is sent. The CLI still does not run plugin `before_save` validation, and does not reindex internal links or rewrite links on a slug change. Use the API or MCP server when those must run; the CLI is for operator and recovery work. Redirect commands bypass nothing of the redirect rules (same validation); a running server reads redirect rules again within about a minute.
- `user reset-2fa --email E` removes a user's authenticator app, passkeys and recovery codes.
- `user sign-out-all --yes` cuts every way into the site except passwords: it deletes every session, revokes every API key, voids every unused invite and password-reset link and revokes every preview link. Use it when handing a site to someone else, or after restoring a backup for a new owner. Users, passwords, passkeys, authenticator apps and recovery codes are not touched. Without `--yes` it prints `error: signs out every user and revokes every API key; re-run with --yes` to stderr and exits 1 before it opens the database. It works while the server runs and takes effect at once (sessions, API keys and preview links are checked in the database on every request, with no cache). All changes and one audit row (`user.sign_out_all`, counts only) are written in one transaction, so a failure revokes nothing. The command locks the session, API key, invite/reset and preview link tables against writes for the length of the transaction. Writes already in progress finish first and are swept, and new writes wait until it commits. A request already in flight can still complete after the command, so for a hard guarantee stop the server first. If the tables stay busy the command gives up after 5 seconds with `sign out all: tables busy, nothing was changed; re-run` and changes nothing. Counts are the rows newly changed, so a link that is already expired but not yet revoked is counted, and a second run prints zeros. The output is a stable contract: four lines of `<label> <n> <verb>`, the label padded to 13 columns, then a closing sentence:

  ```text
  sessions      4 deleted
  api keys      3 revoked
  invite/reset  1 revoked
  preview links 2 revoked
  users, passwords and second factors are unchanged
  ```
- `user create` and `user reset-password` are documented in the README; `user create --role` takes `owner`, `editor`, `author`, `contributor`, `reviewer` or `read-only` (default `owner`), and any other value fails with `invalid role`; they also work on an imported database. `user reset-password` works for every user whatever sign-in policy a compiled-in module registered, and for a user created without a password; it is how an owner who is locked out gets back in.
- Export and import: see [EXPORT.md](EXPORT.md). Plain files of the public site: see [STATIC_EXPORT.md](STATIC_EXPORT.md). Importing a WordPress site: see [IMPORT-WORDPRESS.md](IMPORT-WORDPRESS.md). Importing from other platforms: see [IMPORT-PLATFORMS.md](IMPORT-PLATFORMS.md).
