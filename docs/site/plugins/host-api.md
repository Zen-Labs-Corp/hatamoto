---
title: The host API
nav_title: Host API
description: Every function a plugin can call on the server, the permission each one needs, its arguments, its result and its errors.
---

The **host API** is the set of functions a plugin calls to work with your site: read content, stage content changes in a run, store data, send mail or fetch a web address. This page lists the SDK, how a call works, every permission and every function. To make your first call, follow [Keep data and add a route](keep-data-and-routes.md).

A plugin reaches the server through one imported function, `hm_call`, in the wasm module `extism:host/user`. Every capability behind it is checked against a permission the owner granted. The definitions live in `backend/pkg/sdk/hostapi.go` and `permissions.go`.

## SDK version

The contract between the server and a plugin is the Go module `hatamoto.dev/sdk`. The current SDK version is `0.30.0`. The manifest declares the range a plugin was built against, and the server refuses a plugin whose range does not contain a version it serves. This server serves `0.30.0` and also plugins built for `0.5.0` to `0.29.0` (see [The sdk range](manifest.md#the-sdk-range)). Minor versions are additive, and before 1.0 a breaking change bumps the minor.

```go
// backend/pkg/sdk/version.go
const Version = "0.30.0"
var CompatibleWith = []string{"0.5.0", "0.6.0", "0.7.0", "0.8.0", "0.9.0", "0.10.0", "0.11.0", "0.12.0", "0.13.0", "0.14.0", "0.15.0", "0.16.0", "0.17.0", "0.18.0", "0.19.0", "0.20.0", "0.21.0", "0.22.0", "0.22.2", "0.23.0", "0.24.0", "0.25.0", "0.26.0", "0.27.0", "0.27.1", "0.28.0", "0.28.1", "0.29.0"}
```

Fetch it with `go get hatamoto.dev/sdk@v0.30.0`. SDK 0.19.0 ships with Hatamoto `v1.1.0`, which serves every range back to `^0.5`. Declare the oldest range your plugin needs, so it also loads on older servers. The `site.scripts` permission belongs to SDK 0.12.0, but the range you declare does not gate it: hosts from v0.30.0 accept it under any range and enforce it, older hosts reject it as unknown. The import path is a vanity path that points at the public SDK repository, so it does not change if the repository moves. It is a root module with plain tags: version `v0.27.0` is the git tag `v0.27.0`. The SDK root package has no dependencies beyond the standard library, and its `guest` subpackage is the Go layer over the Extism PDK. The Go helpers are `guest.OnAction`, `guest.OnFilter`, `guest.OnHTTP`, `guest.OnCron`, `guest.OnRunStep`, `guest.OnFunc`, `guest.Call`, `guest.Config`, `guest.Log`, `guest.Reject`, `guest.CapabilityDenied` and `guest.Handle`.

## How calls work

The host uses [Extism](https://extism.org) on top of the wazero runtime, so a plugin has no native code, is not compiled into the Hatamoto program and shares no memory with the server. The module is a WASI **reactor**: it has no `_start`, and `_initialize` runs once per instance. The server registers a handler for every hook whose export exists (see [Export names](hooks-and-events.md#export-names)). Input and output are JSON, passed through the Extism input and output buffers. An export returns `0` on success. On failure it sets the Extism error message and returns non-zero.

In Go, `guest.Run(export)` does this: it reads the input, runs the handler registered for that export and writes the output. `guest.Handle(export, input)` runs the same handler without the runtime, so unit tests work on any platform. How the server loads and isolates modules is on [Plugin runtime](../architecture/plugin-runtime.md).

## Permissions

A plugin always loads. What it may do is decided by the owner, and nothing is granted by default. The owner's view comes from `GET /api/v1/plugins`, which lists each plugin's requested and granted permissions. `POST /api/v1/plugins/{name}/grant` with `{"permissions": ["kv", "db"]}` sets the granted set. The list replaces the earlier grant (grant fewer to revoke) and must be a subset of what the manifest requests. Grants live in Postgres and apply at once.

| Permission | Host functions |
|---|---|
| `entities.read` | `entities.get`, `entities.list`, `entities.translations` |
| `terms.read` | `terms.list`, `terms.get` |
| `menus.read` | `menus.list`, `menus.get` |
| `media.read` | `media.get`, `media.list` |
| `redirects.read` | `redirects.list` |
| `entities.write.own` (SDK 0.27) | `entities.create`, `entities.update`, `entities.delete`, on the one content type the manifest names in `entity_schema` and only on entries the plugin created (origin `plugin:<name>`). `attributes` keys must be in `entity_fields`; `status` is `published` (the create default) or `draft`. Entries go live at once, without the owner's review, and every write is audited. 60 writes a minute per plugin, burst 20 (`rate_limited`); an entry or type that is not the plugin's is `not_owned`. A plugin may publish only an entry that was never published. A plugin cannot republish an entry that was published and then unpublished (the owner or the plugin unpublished it): only the owner can publish it again, and an update that asks for `published` is `invalid_argument` ("only the owner can republish this entry"). It cannot update or delete an archived or scheduled entry either (`invalid_argument`). It can still delete its own unpublished drafts and create new entries, so this is not a takedown guarantee: against a misbehaving plugin the owner revokes `entities.write.own` or uninstalls it. An owner's body or SEO edit takes the entry over under the ownership rule; a rename or an edit of other fields does not, and a later plugin update may overwrite it. Declare `^0.27` |
| `comments.identity` (SDK 0.29) | `comments.identity.ensure`, `comments.identity.revoke`, and the `commenter_session` field of a public route response: the plugin signs visitors in as commenters it vouches for, with no email. A warning permission. Needs `comments.read` and `entity_schema` too. 60 calls a minute per plugin, burst 20, shared with `entities.write.own`; audited as `plugin.comment.identity`. Declare `^0.29` |
| `data.seal` (SDK 0.30) | `data.seal`, `data.open`: seal the plugin's own values with a key derived from the site's secret, bound to the plugin and a context. Not a warning permission. Declare `^0.30` |
| `events.personal` (SDK 0.35) | No host function. The plugin receives the personal properties of the events it subscribes to. A warning permission; it needs `subscribes`. |
| `answers.rewrite` (SDK 0.37) | No host function. Registers the `answers.rewrite` filter for the plugin that sets `rewrite_provider`, so it can offer better wording for sentences an editor sends from the Answers page. Not a warning permission. |
| `access.read` (SDK 0.32) | `access.visitor`, fields `level` and `tiers`: the current visitor's membership level and tier slugs, from the site's access provider. Not a warning permission. Declare `^0.32` |
| `access.identity` (SDK 0.32) | `access.visitor`, fields `subject` and `email`: a per-plugin id and the verified email of the signed-in visitor. Works only if the access provider declares `shares_identity`, and needs `access.read` to call the function. A warning permission. Declare `^0.32` |
| removed in 0.17 | `terms.write`, `menus.write`, `media.write` and `redirects.write` no longer exist, and neither does the old `entities.write` (its narrow successor is `entities.write.own`, above). A manifest that lists one is refused at load. Content is staged in a run with the `changeset.*` functions, which need no permission (see [Runs and changesets](#runs-and-changesets)) |
| `forms.read` | `forms.list`, `forms.submissions`, and delivery of the `form.submitted` action |
| `comments.read` | `comments.thread`, `comments.counts`, `comments.by_author`, `comments.subtree`, delivery of the `comment.*` actions, and the `comment.check` filter; there is no write function for comments |
| `settings` | `settings.get` (the plugin's own settings) |
| `log` | `log` |
| `mail.send` | `mail.send` |
| `http.fetch` | `http.fetch`, to the hosts in `allowed_hosts` |
| `http.fetch.any` | lets `http.fetch` and `packages.inspect` honour a `*` entry of `allowed_hosts`; needs `http.fetch` too |
| `packages.inspect` | `packages.inspect`: download a Hatamoto package from an https URL on one of the plugin's `allowed_hosts` and report what it is and whether a key signed it. The prompt reads "Download and check Hatamoto packages from the web" |
| `kv` | `kv.get`, `kv.set`, `kv.delete`, `kv.list` |
| `db` | `db.query`, `db.exec`, and the plugin's migrations |
| `builder.data` | no function: lets the plugin answer the `builder.data` filter for the sources it declares; without the grant the filter is not registered |
| `entities.filter` | no function: lets the plugin's `entity.before_save` filter run, so it sees every draft as it is saved; without the grant the filter is not registered |
| `builder.island` | no function: needed by a package whose widgets ship an `island.js`, a script that runs on your public pages; without the grant the widgets render but the script is not served |
| `site.scripts` | no function: links `assets/plugin.js`, emits `script-src` tags from `render.head` and lets partials and sections that contain scripts register; runs JavaScript on every public page with full access to the site, including signed-in admins; ungranted plugins' `plugin.js` is not linked and their sections/partials must pass the markup check; warned in the install prompt |

The function `permissions` is always allowed and returns `{ "granted": [..], "requested": [..] }`, plus `"mail": { "recipients_per_hour": n }` when `mail.send` is granted (SDK 0.22.1). `mail` is absent on hosts older than 0.22.1, so treat a missing field as unknown and assume the default.

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

A plugin never learns the admin address: no host function returns it. In the admin, the owner grants and revokes on the plugin's **Permissions** tab (`<admin>/plugins/<name>/permissions`). `guest.Log` is not a host function: it writes through the PDK's own log call and needs no permission. Its lines reach the server log tagged with the plugin name, each cut at 4 KiB, with a burst of 20 lines and then 10 per second, and `debug` lines are dropped. The `log` host function below is the permission-checked alternative.

## Calling a function

The request is JSON: `{ "fn": "kv.get", "args": { "key": "k" } }`. The response is either a result or a typed error:

```json
{ "ok": true,  "result": { "found": false } }
{ "ok": false, "error": { "code": "capability_denied", "capability": "kv", "message": "kv.get needs the \"kv\" permission, which the owner has not granted" } }
```

The Go guest wraps this as `guest.Call(fn, args, &result)`. The function names are constants such as `sdk.FnKVGet`. A call with a missing grant returns the typed error and the denied operation never reaches the service behind it. `guest.CapabilityDenied(err)` returns the permission name.

```go
var kv struct{ Found bool `json:"found"` }
err := guest.Call(sdk.FnKVGet, map[string]string{"key": "hits"}, &kv)
if name, denied := guest.CapabilityDenied(err); denied {
	// ask the owner to grant `name`
}
```

### Error codes

| Code | Meaning |
|---|---|
| `capability_denied` | The permission is not granted (the error also has `capability`). |
| `invalid_argument` | Bad or unknown argument, a validation failure or a conflict. Arguments are strict: an unknown field is refused. |
| `not_found` | The target does not exist. |
| `rate_limited` | A per-plugin rate limit was hit. |
| `blocked` | Refused by policy: the `http.fetch` allowlist or address guard, the SQL guard, or database privileges. |
| `reentrant` | No longer returned since 0.17 (plugins do not write directly). |
| `timeout` | The call's deadline passed. |
| `unavailable` | The backing service is not configured, or the plugin's database role is missing. Also a call to a function removed in 0.17; the message names its replacement. |
| `internal` | An unexpected host error. |
| `unknown_function` | No such function. |
| `phase_denied` | The function is not available in the current run phase, or is a run function called outside a run. |
| `not_owned` | A run tried to change an object the owner or another source owns. |

Every call has a deadline of at most 15 seconds and never longer than the hook call that is running. A request is at most 1 MiB and a result at most 2 MiB, so ask for less with `limit` and `cursor`.

## Function reference

| Function | Arguments | Result |
|---|---|---|
| `entities.get` | `{ "id" }`, `{ "path" }`, or `{ "slug", "parent_id"?, "schema_slug"? }` (one selector only) | Entity |
| `entities.list` | `{ "schema_slug"?, "status"?, "search"?, "term"? (`{ "kind", "slug" }`, needs `terms.read`), "limit"? (default 50, max 200; larger is clamped to 200), "cursor"? (the previous `next_cursor`) }` | `{ "items", "next_cursor" }` (`next_cursor` is null on the last page) |
| `entities.translations` | `{ "id" }` | `[ { "id", "locale", "status", "path"? } ]`, the entity's translation group ordered by locale, `[]` when it has none or is alone |
| `terms.list` / `terms.get` | `{ "kind"?, "search"?, "limit"? }` / `{ "kind", "slug" }` | `{ "items", "total" }` / Term |
| `menus.list` / `menus.get` | `{}` / `{ "slug" }` | menus / menu with items |
| `media.get` / `media.list` | `{ "id" }` / `{ "search"?, "folder"?, "mime_type"?, "limit"?, "offset"? }` | media. Folders are one level (`/Name`, 1 to 60 letters, digits, spaces, hyphens or underscores); `folder` matches ignoring case and a leading slash, and a legacy name that no longer follows the rule can still be filtered on. |
| `redirects.list` | `{ "search"?, "page"?, "per_page"? }` | `{ "items", "total" }` |
| `forms.list` | `{}` | `{ "items": [ { id, name, slug, status, fields } ] }` |
| `forms.submissions` | `{ "form_slug", "limit"?, "offset"? }` | `{ "items", "total" }`, never with IP or user agent |
| `comments.thread` | `{ "entity_id", "page"? }` | `{ "items": [ { id, parent_id?, depth?, author_name, staff?, body_html, created_at } ], "page", "has_more"? }`: approved comments of a published entity whose comments are shown, otherwise an empty thread. Never the email, hashes, IP address, user agent or author web address |
| `comments.by_author` | `{ "commenter_key", "page"?, "include_dead"? }` | the same shape as `comments.thread`: the approved comments of public entities by the commenter behind the plugin's own `commenter_key`, newest first, 50 per page; an unknown key is an empty page. Dead comments only with `include_dead` and `comments.moderate` on the plugin's own content type, otherwise left out. A comment is listed by its own status only, so an approved reply under a hidden parent still appears here although `comments.thread` and `comments.subtree` leave it out. SDK 0.27 |
| `comments.subtree` | `{ "comment_id", "page"?, "include_dead"? }` | `{ "ancestors", "items", "page", "has_more"? }`: the comment's ancestors (root first) and the comment with its replies in path order, 200 per page. Dead comments are blank placeholders unless `include_dead` with `comments.moderate` on the plugin's own content type. An unknown or non-public comment is `not_found`. SDK 0.27 |
| `comments.identity.ensure` | `{ "account" }` (1 to 128 bytes of text, stable in the plugin, for example `u_42`) | `{ "commenter_key" }`. Idempotent. A fresh key may take up to about 2 seconds to resolve in `comments.by_author` and `comments.set_viewer`. SDK 0.29 |
| `comments.identity.revoke` | `{ "account" }` | `{ "revoked" }`: signs the account's commenter out in every browser; `false` for an unknown account. SDK 0.29 |
| `comments.counts` | `{ "entity_ids": [1 to 100 ids] }` | `{ "counts": { "<id>": n } }`: approved comments per entity, `0` when the entity is not public or has comments hidden or off. An empty list or more than 100 ids is `invalid_argument` |
| `data.seal` | `{ "plaintext", "context" }` (plaintext 1 to 65536 bytes of UTF-8 text, base64 binary first; context 1 to 128 bytes of text without control characters) | `{ "sealed" }`: opaque text, store it as is. SDK 0.30 |
| `data.open` | `{ "sealed", "context" }` | `{ "plaintext" }`; `unavailable` without a server secret or when the value does not open (another plugin or context, damaged, secret changed). SDK 0.30 |
| `access.visitor` | `{}` | `{ "level", "tiers", "subject"?, "email"? }`: `level` is `public`, `members` or `paid`, `tiers` is always a list. Only on the plugin's own public route or in `render.page`, else `phase_denied`. Any provider failure answers `public`. A route that called it is served `private, no-cache, no-store`. SDK 0.32 |
| `settings.get` | `{}` | the plugin's settings, schema defaults merged in |
| `log` | `{ "level", "message" }` (level is `debug`, `info`, `warn` or `error`) | `{}` |
| `mail.send` | `{ "to": [1 to 10 addresses], "subject", "text"?, "html"?, "headers"? }` | `{ "sent": n }` |
| `http.fetch` | `{ "method"?, "url", "headers"?, "body"? or "body_b64"?, "timeout_ms"? }` | `{ "status", "headers", "body" or "body_b64", "truncated"? }` |
| `packages.inspect` | `{ "url", "signer_key"? }` | `{ "kind", "name", "version", "sha256", "size", "signer_key_id", "signature_ok", "problems", .. }`; see [packages.inspect](#packages-inspect) |
| `kv.get` / `kv.set` | `{ "key" }` / `{ "key", "value", "ttl_seconds"? }` | `{ "found", "value"? }` / `{}` |
| `kv.delete` / `kv.list` | `{ "key" }` / `{ "prefix"?, "limit"? (100, max 1000) }` | `{}` / `{ "keys" }` |
| `db.query` | `{ "sql", "args"? }` | `{ "columns", "rows", "truncated"? }` |
| `db.exec` | `{ "sql", "args"? }` | `{ "rows_affected" }` |
| `events.emit` | `{ "name", "payload", "key"? }` | `{ "stored" }`. Publishes an event the manifest declares in `emits`; no permission is needed. `payload` must match the event's schema and stay under 32 KiB, and `key` (at most 120 bytes) makes a repeat of the same event name and key store nothing. `stored` is `true` when the emit is accepted for this call and `false` for a name and key repeated within the call; a key stored by an earlier call is dropped silently after the call. The event is held until the hook call succeeds. Not callable in runs. See [Hooks and events](hooks-and-events.md#events-between-plugins) |

Notes on specific functions:

- **Term `seo`** is read-only. A Term result carries it; the search appearance of a term is edited on its admin page only.
- **`log`** allows 10 lines per second (burst 20), then `rate_limited`. Messages are cut at 4 KiB.
- **`mail.send`** goes through the site's mail service and From identity, allows the owner-set recipients per hour (default 360, 1 to 3600, set on the plugin Permissions tab; the plugin cannot change it; burst clamp(N/36, 10, 100), so a very low quota still allows a short burst of up to 10), answers `rate_limited` "mail quota (N recipients per hour) reached" past it, and answers `unavailable` when mail is not configured. The optional `headers` (SDK 0.32) may hold only `List-Unsubscribe` (1 to 4 comma-separated `<https://...>` or `<mailto:...>` URIs, at most 900 bytes) and `List-Unsubscribe-Post` (exactly `List-Unsubscribe=One-Click`, only with an https URI); any other name, a duplicate or a bad value is `invalid_argument` and takes no quota. A plugin that sends `headers` declares `^0.32`.
- **`kv.set`** values are any JSON up to 256 KiB. A plugin may hold 10,000 keys and 64 MiB of values.
- **`db.query`** returns at most 1,000 rows and 1 MiB. See [Data, routes and cron](data-routes-cron.md).

## Runs and changesets

Content changes are made by a **run** the owner starts. The plugin declares it in the manifest (`runs`, see [The manifest](manifest.md#runs)) and exports `on_run_step`. The host calls the export in two phases, **fetch** (network, the owner's upload and a buffer, no site data) and **transform** (the buffer and the published site, no network), until the plugin calls `run.finish` in both. The plugin **stages** objects into a changeset; nothing is live until the owner publishes it. Runs need no permission. Full contract, including every argument: [Plugin API](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/PLUGIN_API.md#runs-and-changesets).

| Functions | fetch | transform |
|---|---|---|
| `permissions`, `log`, `settings.get`, `run.info`, `run.checkpoint`, `run.progress`, `run.finish`, `run.fail` | yes | yes |
| `http.fetch`, `packages.inspect`, `upload.read`, `buffer.put`, `media.import_url` | yes | no |
| `buffer.get`, `buffer.list`, `site.info`, `entities.slug_taken`, published reads, `changeset.*` | no | yes |
| `kv.*`, `db.*`, `mail.send`, `forms.list`, `forms.submissions`, `comments.thread`, `comments.counts`, `comments.by_author`, `comments.subtree` | no | no |

A function not allowed in the current phase fails with `phase_denied`, and so does a run function called outside a run. The one exception: in the transform phase of a cron started run whose approved rule sets `standing_approval.read_store`, `kv.get`, `kv.list` and `db.query` (read-only) are allowed.

| Function | Phase | Arguments | Result |
|---|---|---|---|
| `run.info` | both | `{}` | `{ "run_id", "name", "phase", "cursor", "params"?, "hosts"?, "upload_id"? }` |
| `run.checkpoint` / `run.progress` | both | `{ "cursor" }` / `{ "done", "total"?, "message"? }` | `{}` |
| `run.finish` / `run.fail` | both | `{ "summary"? }` / `{ "reason" }` | `{}` |
| `upload.read` | fetch | `{ "upload_id", "offset", "len" }` (at most 256 KiB) | `{ "data_b64", "size", "eof" }` |
| `buffer.put` | fetch | `{ "key", "value_b64" }` | `{}` |
| `buffer.get` / `buffer.list` | transform | `{ "key" }` / `{ "prefix"?, "after"?, "limit"? }` | `{ "found", "value_b64"? }` / `{ "keys", "next"? }` |
| `media.import_url` | fetch | `{ "url", "filename"? }` | `{ "handle" }` |
| `site.info` | transform (any hook, SDK 0.32) | `{}` | `{ "title", "tagline"?, "time_zone", "language", "locales"?, "url_patterns"? }` |
| `entities.slug_taken` | transform | `{ "schema", "slug", "locale"? }` | `{ "taken" }`, published public entities only |
| `changeset.entity.upsert` | transform | `{ "source_key", "schema", "slug"?, "parent_key"?, "translation_of"?, "locale"?, "name", "attributes"?, "status"?, "seo"? }` | `{ "source_key", "created" }` |
| `changeset.term.upsert` / `changeset.person.upsert` | transform | `{ "source_key", "kind", "slug", "name", "description"? }` / `{ "source_key", "slug", "name", "bio"? }` | `{ "source_key", "created" }` |
| `changeset.media.alt` | transform | `{ "media_id", "alt" }`; the run declares `proposes: ["media_alt"]` | `{ "source_key", "created" }` |
| `changeset.entity.suggest` | transform | `{ "entity_id", "fields" }`; the run declares the entry's type and keys in `suggests` (SDK 0.32, needs `entities.read`) | `{ "source_key", "created" }` (`created` is always false) |
| `changeset.entity.suggestions` | both | `{ "entity_ids" }` (1 to 100) | `{ "states": [ { "entity_id", "state" } ] }`, state `open`, `accepted`, `declined` or `none` |
| `changeset.media.attach` | transform | `{ "source_key", "handle", "alt"?, "caption"?, "credit"?, "private"? }` (`private` needs `media.private`, SDK 0.38) | `{ "source_key", "created" }` |
| `changeset.menu.upsert` | transform | `{ "source_key", "slug", "name", "items"? }` | `{ "source_key", "created" }` |
| `changeset.redirect.upsert` | transform | `{ "source_key", "from", "to", "status_code"? }` | `{ "source_key", "created" }` |
| `changeset.delete` | transform | `{ "kind", "source_key" }` | `{ "source_key", "created" }` |
| `changeset.propose` | transform | `{ "kind", "payload" }` | `{}` |

From SDK 0.32 `site.info` is also callable from any hook (routes, `render.page`, filters, actions, cron, funcs), not only inside a run; declare `^0.32`. A host that reports 0.32.0 may predate this and answer `phase_denied` outside a run: treat that as "not available" and fall back.

- **One active run per plugin.** A failed step, `run.fail` or a crash fails the run and discards its changeset.
- **Hosts.** The owner confirms the hosts at start. In the fetch phase they replace `allowed_hosts` for `http.fetch` (which still needs the `http.fetch` grant) and bound `media.import_url`.
- **Ownership.** A run changes only objects it created, found by `source_key`. An object made by the owner or another source gives `not_owned`.
- **`changeset.person.upsert`** stages a byline, never a user account; it is a term of the byline kind, and is `unavailable` on a site without one.
- **`changeset.entity.suggest`** stages new values for top-level attributes of an entry the plugin does not own. The owner decides on the review screen and nothing publishes before that. A new suggestion for the same entry replaces the plugin's open one. An unlisted type is `not_owned`, an unlisted field or an entry the plugin owns is `invalid_argument`.
- **`changeset.propose`** kinds are `site_settings` (title, tagline, time zone, language only), `url_patterns`, `home_page` and `menu_location`, and must be listed in the run's `proposes`.
- **Buffer quota.** 64 MiB, 10,000 keys per run; a value is at most 1 MiB.

## Entity trees and reads

A plugin does not write entities directly. It stages them in a run and the owner publishes the changeset, through the same service as the admin API, so schema validation, HTML sanitising, slug rules and events all apply. `entity.before_save` filters are not run on changeset content yet. Reads are never guarded.

An Entity is `{ id, schema_slug, slug, locale, name, status, version, parent_id?, path?, url?, attributes, published_at?, updated_at, terms? }`. `path` is the canonical public path the site serves it at, and `url` is that path behind the public origin when it is known. Staged entities follow the same page rules as MCP: send `attributes.page_doc`, not `page_sections` (see [How the tools behave](../ai-seo/mcp.md#how-the-tools-behave)). A staged entity names its parent with `parent_key` (the source key of an entity staged earlier in the run or created by an earlier run), under the admin's rules: an entity cannot become its own ancestor and the chain may be at most 8 levels deep. `locale` is a BCP 47 tag such as `en` or `fr`. Slugs are unique per schema and locale, so a lookup by `{ "slug", "parent_id", "schema_slug" }` can match one row per locale: the site-language row comes first (`"parent_id": null` means a root), and rows in other locales are reached by `id` or by their locale-prefixed path only. `{ "path": "/a/b" }` resolves a URL with the router the public site uses and finds published entities only; for a plugin declaring 0.15 or later, on a multi-locale site a locale-prefixed path such as `/xx/a/b` is read in that locale and a hidden locale's path is `not_found`; plugins built for `^0.14` or older get no prefix handling. An Entity also carries `translation_group` (SDK 0.15), the id its translations share, absent when it has none (a missing field always means ungrouped; a failed group lookup in `entities.get` or `entities.list` returns `internal`). For a plugin declaring 0.20 or later that holds `terms.read`, an Entity also carries `terms` (SDK 0.20): `[{ "kind", "slug", "name" }]` ordered by kind, then name, and `[]` when the entity has none; other plugins get no `terms` key, so older plugins see the same result as before. `entities.list` with `term: { "kind", "slug" }` keeps only entities carrying exactly that term (not child terms); it needs `terms.read` (`capability_denied` otherwise), an unknown term gives an empty page, and a malformed kind is `invalid_argument`. In a run's fetch phase both apply to public entities only. `EntityEvent` carries no terms; read them with `entities.get`.

## http.fetch

`http.fetch` and `packages.inspect` are the only network a plugin has, and both reach only the hosts in `allowed_hosts`. In order:

1. The URL host and port must match `allowed_hosts`, else `blocked`. Only `http` and `https` are allowed, with no credentials in the URL and the methods GET, HEAD, POST, PUT, PATCH and DELETE.
2. The host resolves the name itself and every answer must be a public address. Loopback, private, link-local (including cloud metadata addresses), carrier-grade NAT, multicast, reserved ranges and IPv4-in-IPv6 forms are refused, and one bad answer refuses the host.
3. The connection goes to the checked IP, never to the name again, so DNS cannot rebind between check and connect.
4. Redirects are followed up to 5 hops, and each hop repeats all of this.

Request and response bodies are capped at 1 MiB (`truncated` means the response was cut: treat it as an error and ask for less). The default timeout is 10 seconds and the maximum 30, but a call never outlives the 15 second host-call deadline or the running hook's timeout. Cookies and environment proxies are off, and `Set-Cookie` plus other response headers outside a short allowlist are not passed back. Each plugin may make 600 requests per minute (burst 60), tunable with `HATAMOTO_PLUGIN_FETCH_PER_MINUTE`; beyond it calls answer `rate_limited`.

## packages.inspect

`packages.inspect` (SDK 0.21, permission `packages.inspect`) downloads one package from a web address on the plugin's `allowed_hosts` and returns a verdict. It installs nothing. The request is `{ "url", "signer_key"? }`: `url` must be `https` (`invalid_argument` otherwise), and `signer_key` is the base64 ed25519 public key the package is expected to be signed by.

The result is `{ "kind", "name", "version", "sha256", "size", "signer_key_id", "signature_ok", "sdk"?, "permissions"?, "allowed_hosts"?, "description"?, "problems" }`. A package that cannot be fetched, parsed or verified is reported in `problems` (never null) with `signature_ok: false`, never as an error: an unreachable address, a non-2xx answer, a body over the 64 MiB archive limit, a corrupt or unsigned package, a signature by another key (the problem names the package's own signer id, which is also `signer_key_id`) or a file changed after signing. The manifest fields are filled only when the archive parsed, and there is no `title`. The package body is never returned or logged.

The download follows the same rules as `http.fetch`: the host of the address, and of every redirect, must be in `allowed_hosts` (a `*` entry counts only with `http.fetch.any`; during a run's fetch phase, only the hosts the owner confirmed), otherwise the call is `blocked`. The host resolves the name itself, refuses non-public addresses (`blocked`), and allows port 443 only; credentials in the address or a missing host are `blocked` too. A package on a GitHub release needs `github.com` and the host GitHub redirects release downloads to, currently `release-assets.githubusercontent.com` (older links used `objects.githubusercontent.com`), in `allowed_hosts`. At most two inspections run at once on the server (`rate_limited` while both are taken); a call that gets a slot spends one token of the plugin's `http.fetch` rate limit (`rate_limited`), and the call is cut by the 15 second host call limit (`timeout`).

The package `hatamoto.dev/sdk/registry` holds the registry index types and `registry.SignIndex`, which signs an index into the same envelope, byte for byte, as the server's own signer, plus `registry.KeyID`. It uses the standard library only. `Index.Revoked`, `Revocation` and `Entry.SignerKey` are enforced for the developer index only: a revocation there disables (does not delete) the installed developer package on the next read of that index, about every 6 hours while a developer package is installed. The first-party registry ignores them.

## Cached pages and plugin data

What a plugin renders into a public page (template functions, `render.head` and `render.page` output) is cached with the page for `HATAMOTO_PAGE_CACHE_TTL` (default 5 minutes, allowed 30 seconds to 30 days), including values a function read with `kv.get` or `db.query`. A plugin cannot purge the page cache. New data reaches cached pages when the TTL expires or when anything else clears the cache, such as publishing a changeset, a settings save or a menu change. See [Performance and cache](../admin/performance-cache.md).
