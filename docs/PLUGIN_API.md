# Plugin API (SDK 0.33)

Compatibility promises for everything on this page: [STABILITY.md](../STABILITY.md).

Version history: [SDK_CHANGELOG.md](SDK_CHANGELOG.md).

> **Plugin screen is a tab (compat, no SDK change).** A plugin's admin page now opens as its own first tab, `<admin>/plugins/<name>/app`, sized to its content. Older cores show the same page under Settings. Nothing to migrate and no manifest field changed.
>
> **`entities.list` page size (compat, no SDK change; hosts reporting SDK 0.27.1).** `entities.list` returns up to the `limit` asked for, at most 200 (default 50); a larger `limit` is clamped to 200, not refused. Earlier hosts returned 20 items for any `limit` above 100. Page with `next_cursor` until it is `null`: a page can hold fewer items than `limit` and still have a cursor, so do not stop at a short page. Items are ordered newest first. If a page would exceed the 2 MiB result cap the call fails with `invalid_argument`; ask for a smaller `limit`. No argument, result field or SDK type changed.
>
> **Plugin pages start runs (compat, no SDK change).** On a plugin's admin page the owner's page may call `hatamoto.runInputs("<run>", {name: value})`: core asks the owner in its own dialog (the run title and every input), then starts the declared run; the promise gives `{ok:true, run_id, url}` or `{ok:false, error}` (`"cancelled"` when the owner says no). `hatamoto.runInputs({...})` with one object still fills the Runs tab's start form as before.
>
> **Content type updates (compat, no SDK change).** When an installed plugin is updated (while enabled) or enabled again, core compares each shipped `schemas/<slug>.json` with the stored schema of a content type that plugin installed and adds the top-level properties the stored one lacks, as optional fields (never added to `required`; appended to `x-hm-order` when the stored schema has one). Nothing else changes: existing properties are never removed, retyped or edited, whoever added them, so the owner's edits and existing entries are kept; a property the new schema drops or retypes stays as stored and is logged. A type the site or another plugin owns is never touched. A fresh install never changes an existing type, even one a plugin of the same name left behind. An owner who deleted a shipped field gets it back at the next update or when the plugin is enabled again. In the admin, the update prompt lists the fields each type gains, and an update that adds fields is reviewed rather than applied in one click (also in Update all); a disabled plugin has nothing to review, its fields are added when it is enabled. No manifest field or SDK range is involved; a plugin whose schemas do not change sees no difference. Rolling back keeps the added fields.
>
> **Host limits (compat, no SDK change).** Core now bounds what a guest module may declare or do while it is instantiated, and the same checks apply every time a plugin is loaded, at boot included: a module may declare at most 1,048,576 table entries in total (Go guests declare about 8,000) and no duplicate section; the WebAssembly reference-types feature is off (see [Writing a plugin in another language](#writing-a-plugin-in-another-language)); instantiating a module, start section included, must finish within the 5 s start bound; and a protocol message above 4 MiB from the plugin's database fails the call and replaces the connection (results stay capped at 1000 rows and 1 MiB). No manifest field, host function or SDK type changed, and Go `wasip1` plugins, including all first-party ones, are unaffected. An installed plugin that exceeds a limit is not loaded after the upgrade: it is reported with an error (the plugin's status and the server log, for example `tables declare N entries (max 1048576)`), and it loads again once rebuilt within the limits.
>
> **0.23.0 changes (not purely additive).** New permission `entities.filter`. A plugin's `entity.before_save` filter is registered only while the owner holds it: the plugin asks for it in `permissions`, and the owner ticks it on the plugin's Permissions tab. This is not purely additive: a plugin built for `^0.22` or older has its `entity.before_save` filter run only with the grant. Authors add `entities.filter` to `permissions` and declare `^0.23`. Plugins that were installed before the permission existed and register the filter keep it: the first start of this version records the installed plugins (whatever their state), and each one is granted `entities.filter` once, when it is next loaded; the owner can revoke it. A plugin installed or updated afterwards is not kept and must ask for the permission. If you roll back to an older release and upgrade again, plugins installed on the older release in between are not kept. An update that widens access or changes the signer clears the plugin's grants, including a kept `entities.filter`, and a plugin whose new manifest does not ask for it cannot get it back until its author ships a manifest that asks. An update that newly asks for it needs the owner's confirmation and clears the grants, like `site.scripts` (a plugin that already holds it, kept from before, is not asked again). A plugin that asks for it declares `^0.23`, because an older host refuses the unknown permission name.
>
> `standing_approval.create` also arrives in 0.22: it lets an approved run publish new entries by itself (see [Creating content automatically](#creating-content-automatically)). It needs `^0.22`; an older host ignores it and creates wait for review.
>
> **0.18 needs `^0.18`.** A plugin that uses `csp`, `request_headers`, `translation_of`, `changeset.media.alt` or shipped content types must declare `"sdk": "^0.18"`: an older host ignores those fields without an error and the plugin would run without them.
>
> **0.17 changes (breaking).** Content writes move into **runs** and **changesets** (see [Runs and changesets](#runs-and-changesets) and [ADR 0004](adr/0004-plugin-changesets.md)), shipped with core 1.1.0. The twelve direct write functions are removed with no shim: `entities.create`, `entities.update`, `entities.set_status`, `entities.delete`, `terms.save`, `terms.delete`, `menus.save`, `menus.add_item`, `menus.delete_item`, `media.upload`, `redirects.create` and `redirects.delete`. So are the five permissions `entities.write`, `terms.write`, `menus.write`, `media.write` and `redirects.write`. Replacements: the `changeset.*` functions for content, `media.import_url` with `changeset.media.attach` for media. A manifest that requests a removed permission is refused at load with a message naming the replacement; a call to a removed function returns `unavailable` naming it. New: the `runs` manifest block, the `on_run_step` export, `run.*`, `upload.read`, `buffer.*`, `media.import_url`, `site.info`, `entities.slug_taken`, `changeset.*`, and the error codes `phase_denied` and `not_owned`. The run and changeset functions (`run.*`, `buffer.*`, `upload.read`, `media.import_url`, `site.info`, `entities.slug_taken`, `changeset.*`) reject arguments nested deeper than 32 levels, arrays of more than 10,000 elements and requests of more than 200,000 JSON tokens with `invalid_argument`; the other functions keep their existing limits (a request is at most 1 MiB). Stored grants for a removed permission are left in place and ignored. The changelog entries below are history: they name functions that 0.17 removed. A plugin built for `^0.5` to `^0.16` that never wrote content loads and runs as before. SDK 0.27 brings direct writes back for one case only: `entities.create`, `entities.update` and `entities.delete` under the new permission `entities.write.own`, limited to the one content type the plugin declares in `entity_schema`. The permission `entities.write` stays removed.

Hatamoto plugins are WebAssembly modules run by the host with
[Extism](https://extism.org) on wazero. A plugin ships as a **package**, a signed
`.hmp` zip you install from the admin, the registry or the CLI (see
[PACKAGES.md](PACKAGES.md) for the format, signing and trust):

```
plugin.json     manifest
plugin.wasm     the module
migrations/     optional: NNN_name.sql, goose format (see "Own data")
partials/       optional: <name>.html template partials
sections/       optional: <type>.html section templates
assets/         optional: public files; assets/plugin.css and assets/plugin.js load on every page
ui/             optional: the plugin's admin page (see "Admin page")
```

## Packaging

To publish a plugin from your own GitHub repo, see [PLUGINS_WRITE_AND_SUBMIT.md](PLUGINS_WRITE_AND_SUBMIT.md#part-2-publish-your-plugin).

```sh
hatamoto keys generate --name mykey                       # once
hatamoto plugin pack ./myplugin --key mykey.key           # myplugin-1.0.0.hmp
hatamoto package install myplugin-1.0.0.hmp               # or upload it in Admin > Plugins
```

Installing shows the owner your manifest's permissions (nothing is granted until
ticked), loads the plugin at once and, with `db` granted, provisions its schema
and runs `migrations/`. Updating a package replaces the module and keeps grants;
permissions a new version adds need a new tick. Uninstalling unloads it, revokes
its grants and, if the owner chooses, drops its schema, role, `kv` rows and
settings; core content is never touched. Tell users which signer key to trust
(`HATAMOTO_TRUSTED_KEYS`), or publish in a registry that does.

**Public assets.** `assets/` is served publicly at `/p/<plugin>/assets/<file>`
(GET and HEAD, `nosniff`, sandboxing CSP) and takes priority over your own
`/p/<plugin>/...` routes. If `assets/plugin.css` / `assets/plugin.js` exist,
every public page links them (the `plugin-head` / `plugin-body` slots of the
theme; see THEMES.md). **`assets/plugin.js` and `render.head` `script-src` tags
need the `site.scripts` permission** (listed in `plugin.json`, granted by the
owner): the script runs on every public page with the visitor's page privileges
(it can change what visitors see and send, but it cannot read an admin page or
send an admin request that passes the guard, and the builder canvas and previews do
not run it; see `docs/SECURITY_MODEL.md`), so without the grant it is neither linked nor
emitted, and the markup of its `sections/` and `partials/` may not contain scripts either. The file is still served at its `/p/<plugin>/assets/` URL (it is a
static asset), it is just never referenced. `plugin.css` needs no grant.
On a theme with `csp.strictScripts` (the default theme) the public `script-src`
is `'self'` only: plugins must load code with `<script src>` (a file under
`/p/<plugin>/assets/` or a `script-src` head tag), never inline script, handler
attributes (`onclick=...`) or `javascript:` URLs, including ones created at
runtime. Those are blocked (enforcing; the default on new installs) or only reported (report-only, on sites installed earlier until the owner turns protection on).

**Development.** `HATAMOTO_PLUGIN_DIR=./plugins` loads `./plugins/<name>/` as an
unsigned in-memory package (nothing stored, restart to reload). It is a
development override, not a way to deploy: production installs packages.

## Admin page

A manifest may declare a page of the plugin's own:

```json
"ui": {"title": "Leads", "entry": "index.html", "roles": ["owner", "editor"]}
```

`ui/<entry>` (default `ui/index.html`) is the plugin's own first tab,
`<admin>/plugins/<name>/app`, labelled `ui.title` (the plugin name when empty).
`<admin>/plugins/<name>` opens it for the listed roles (owner only by default),
once the plugin is loaded. The Settings tab keeps only the settings form, and an
editor listed in `ui.roles` sees only this screen. (`<admin>` is your install's private admin address, printed by `hatamoto admin-url`; tests and the QA scripts pin it to `/admin`.) The old `/admin/plugins/<name>/ui` address redirects to the screen. It runs in `<iframe sandbox="allow-scripts">` **without**
`allow-same-origin`: an opaque origin, so no admin cookies, no admin DOM, no
storage. It is served from `/plugin-ui/<name>/` (outside the admin address) with:

```
Content-Security-Policy: sandbox allow-scripts; default-src 'none'; script-src 'self';
  style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'none';
  form-action 'none'; base-uri 'none'; frame-ancestors 'self'
```

**Sizing.** The frame is full width and follows the page's height: `/plugin-ui/_sdk/bridge.js` reports it to the admin, which clamps it to 320-20000 px and applies it to the frame's own height only, after checking the frame's nonce. The page does not scroll inside the frame up to 20000 px. Keep content in normal flow and do not size the page to `100vh` or `100%`. A page that does not load bridge.js keeps a fixed-height frame.

**No menu entries.** A plugin cannot add items to the admin sidebar or any core menu. Core lists it in the plugins subnav and list, and shows its screen, Settings, Permissions and, for the owner, Runs and Automatic updates tabs on its plugin page; it cannot add entries of its own.

No inline script or style, no `eval`, no network of its own. The HTML document
needs a signed-in user of an allowed role and the one-time ticket in its URL
(`?t=`, valid 60 seconds, bound to that session and file) that the plugin page
minted when it rendered; without it, with a reused or expired one, or from
another session, the answer is the admin 404. Scripts, styles and images are
static files and need no ticket. Everything the page does goes through the bridge:

```html
<script src="/plugin-ui/_sdk/bridge.js"></script>
<script src="app.js"></script>   <!-- app.js: -->
```
```js
await hatamoto.ready;                                   // {plugin, functions, camera, timeZone}
const r = await hatamoto.route("GET", "/leads", null, {page: 1});
//   -> {status, content_type, body}  one of the plugin's own routes
const h = await hatamoto.host("kv.get", {key: "last"});
//   -> {ok, result} | {ok:false, error:{code, message}}  a granted host function
const o = await hatamoto.openAdmin({screen: "form.submission", id: submissionId});
//   -> {ok:true} | {ok:false, error:{code, message}}  moves the admin window (needs a click)
```

The bridge is `postMessage` to the admin page, which relays to
`POST <admin>/plugins/<name>/bridge` (session + CSRF). `route` runs the plugin's
own route through the same registry as `/api/v1/p/<name>/...` as the **signed-in
user** (the route's `roles` apply, so a route that lists only `owner` refuses an
editor who opened the page). `host` is **owner only**: the owner granted those
permissions to the plugin's code, not to every editor, so an editor's bridge call
to `host` is refused with 403 and an editor reaches only the plugin's own routes
(where the plugin's `roles` and validation apply). For the owner a host function
runs only if the plugin holds its permission (checked in the admin script and
again on the server); functions it was not granted answer `capability_denied`.
The bridge is rate limited per user and plugin. Nothing else crosses: the page
cannot read the user, the session, the CSRF token or other plugins.

**Site time zone.** `ready` also carries `timeZone`, the site's time zone as an IANA name (also `hatamoto.timeZone`). Show schedules and dates in it with `Intl.DateTimeFormat(undefined, {timeZone})` and say which zone, so the page agrees with the admin's own schedule fields. A core older than this release leaves it `undefined`: fall back to "UTC" and label it.

**Run inputs.** `hatamoto.runInputs` has two forms.

1. `hatamoto.runInputs({name: value, ...})` (Runs tab only) keeps the values in core's own start form, outside the frame, and makes no request: only the inputs the run declares are kept (anything else is ignored), each value is cut at 4096 characters, and a value that is not an object is refused. A core older than this form throws "values must be an object" for the string form, so a plugin should catch that and fall back to the one-argument form or its own button. The owner then starts the run with the admin's Start button. The hosts the run may reach are ticked by the owner in the admin, never chosen by the page.
2. `hatamoto.runInputs("<run>", {name: value, ...})` starts the run. It is for the owner only: an editor's page gets a rejection (and the server answers 403). The run must be declared in the manifest, there are at most 16 inputs, and only inputs the run declares are accepted. Each value is at most 4096 bytes and is refused, not cut. The call needs a click in the page just before it, and only one start waits at a time; otherwise the promise rejects with an Error. Core then shows its own confirm, outside the frame, naming the run and every input (each value is quoted, control characters are shown as spaces, and a long value is cut in that message only, marked with … and its full length; the message also names the one host the run may reach). After a cancel the frame must wait 3 seconds before asking again, and after 3 cancels it is refused until the page reloads, and nothing is sent unless the owner presses Start. The promise resolves with `{ok:false, error:"cancelled"}` when the owner cancels, `{ok:true, run_id, url}` when the run started, or `{ok:false, error}` when core refused it (for example a run already in progress: "That plugin already has a run in progress. Wait for it to end before starting another."). A page-started run gets no upload (the file field of the Runs tab is not available to it). The `url` is the run's progress page in the admin; the page cannot navigate there itself (its frame is sandboxed), so core shows a "Started" notice. A run started this way may reach only the first `allowed_hosts` entry of the manifest (the host the Runs tab always ticks): the page never chooses hosts, and a run that needs more hosts is started from the Runs tab.

**Open a core screen (SDK 0.32).** `hatamoto.openAdmin({screen, id})` moves the whole admin window to one fixed core screen. The list is closed:

- `form.submission`: `id` is a submission id (a UUID string). The window goes to that form's Submissions tab with the submission open.
- `entity.edit`: `id` is an entity id (a UUID string). The window goes to the entry's edit screen.

Core checks that the item exists and that the signed-in user may read the submission, or edit the entry, and only then moves the window. The page never receives the address: it gets `{ok:true}` back, and the window then moves away from the page. Any role the page is open to may call it; the per-item check is the gate. The call needs a click in the page just before it, otherwise the promise rejects with an Error, and so does a `screen` outside the list ("unknown screen"). Any other failure (an expired session, the rate limit, a server error) also rejects, with a message that names only the HTTP status. A target that is missing, is not a UUID, or that the user may not open all give the same answer: `{ok:false, error:{code:"permission_denied", message}}`, the admin shows "That item no longer exists or you cannot open it." and the page does not move. There is no new tab, no other screen and no free address. A plugin feature-detects it with `typeof hatamoto.openAdmin === "function"`; `ready.functions` lists host functions only and does not name it. It is part of SDK 0.32, so a plugin that relies on it declares `^0.32`.

**Download a file (SDK 0.32).** `hatamoto.download({path, query})` saves the answer of one of the plugin's own admin routes as a file in the admin window. Core calls the route with GET as the signed-in user (the route's `roles` decide, as for `hatamoto.route`; same path rules and rate limit) and serves the answer as a download only when the route answers 200 with `Content-Type` `text/csv`, `application/pdf` or `application/json` (a charset is allowed) and `Content-Disposition: attachment; filename="export.csv"`. The filename is kept when it is 1 to 120 characters, ends in the type's extension, does not start with a dot and has none of `/ \ " ' ; : * ? < > |` and no control or invisible format characters; otherwise core names the file `download.csv` (`.pdf`, `.json`). The body counts against the plugin's output cap: 1 MiB by default, up to 4 MiB with `limits.max_output_bytes`, measured on the route's whole encoded answer, so the file itself is somewhat smaller. The page never receives the bytes: it gets `{ok:true}` back. The call needs a click in the page just before it, otherwise the promise rejects with an Error. It allows at most one download per click: another call within 5 seconds of a download that was started is refused with an Error ("one download per click"), and a call that failed before a file was saved does not count. Any other failure (an expired session, the rate limit, a malformed path) also rejects, naming only the HTTP status. A route that answers anything else, or that the user may not call, gives `{ok:false, error:{code:"permission_denied", message}}` and the admin shows "This file could not be downloaded."; every refusal looks the same. Each download is written to the audit log (route, filename, size, user). A plugin feature-detects it with `typeof hatamoto.download === "function"`; `ready.functions` does not name it. It is part of SDK 0.32, so a plugin that relies on it declares `^0.32`.

### Camera

A plugin whose page needs a photo (a scan, a receipt, a profile picture) declares it in the manifest:

```json
"ui": {"title": "Scanner", "entry": "index.html", "allow": ["camera"]}
```

```js
await hatamoto.ready;
if (hatamoto.camera.available) {            // the owner granted it; false otherwise
  const r = await hatamoto.camera.capture(); // call it from a click handler
}
//   -> {ok:true, image:"data:image/jpeg;base64,...", width, height}
//   |  {ok:false, error:"cancelled" | "denied" | "unavailable"}
```

The call opens a dialog that **core** draws on the admin page, outside the frame: the person sees the live preview, clicks **Capture** and gets one JPEG, at most 1280 px on the longer side and about 1 MB. `cancelled` means they closed the dialog, `denied` that the browser refused the camera (the dialog stays open with the reason until the person closes it), `unavailable` that there is no camera or the browser cannot open one. The result shape and these three codes are stable.

The owner must tick `ui.allow:camera` on the plugin's Permissions tab. It is unticked by default, kept when the plugin is updated and revoked when it is uninstalled. Without the grant the call does not return `{ok:false}`: the promise **rejects** with an `Error`, so check `hatamoto.camera.available` (also `camera` in the `hatamoto.ready` value) before showing a scan button, or wrap the call in `try`/`catch`. The call also needs a person's click in the page just before it: from a timer or on load the promise rejects with an `Error` too, and only one capture can be open at a time (a second call returns `cancelled`). After a capture ends without a photo (cancelled, denied, unavailable), new calls return `cancelled` without opening the dialog for about 5 seconds, so a page that calls again on `cancelled` cannot trap the person in it. If the browser's own camera prompt is left unanswered, further captures stay blocked until it is answered or the page is reloaded. Clicks on **Capture** are ignored for half a second after the preview appears. Revoking the grant applies the next time the page loads. The frame's sandbox and Content-Security-Policy stay as above: the plugin never touches the camera itself, and the camera stops when the dialog closes. Declare `^0.22.2` to rely on it: `^0.22` also matches a 0.22.1 host, which ignores `allow` and the grant.

The bridge serves only the first document loaded in the frame, and every request
carries a per-load nonce. If the page navigates the frame elsewhere, the host
stops relaying and blanks the frame (its ticket is spent, so a reload inside the
frame does not load the page again) and the admin shows a "Plugin page disconnected" notice. **Residual risk:** a sandboxed frame can
still navigate itself once, so a plugin UI can leak what it can read (what the
bridge returned to it) through that navigation; the CSP cannot stop it. Install
only plugins you trust with what their page can see.

The contract is the Go module `hatamoto.dev/sdk` (version `0.38.0`; plugins built for `^0.5` to `^0.37` still load, unless they request a removed write permission):
hook names, payload types and the manifest. Its subpackage `sdk/guest` is the
Go guest layer. Any language with an [Extism PDK](https://extism.org/docs/concepts/pdk)
can write a plugin from this document alone.

```sh
go get hatamoto.dev/sdk@v0.38.0
```

SDK 0.19.0 ships with Hatamoto `v1.1.0`, which serves every range back to `^0.5`. Declare the oldest range your plugin needs, so it also loads on older servers. The `site.scripts` permission belongs to SDK 0.12.0, but the range you declare does not gate it: hosts from v0.30.0 accept it under any range and enforce it, older hosts reject it as unknown.

`hatamoto.dev/sdk` (and `hatamoto.dev/core`) are vanity import paths: hatamoto.dev
answers `?go-get=1` with a `go-import` meta tag pointing at the code repository
(`deploy/caddy/hatamoto.dev.caddy`), so the import path never changes when the
repository moves. `hatamoto.dev/sdk` is the public repository
[Zen-Labs-Corp/hatamoto-sdk](https://github.com/Zen-Labs-Corp/hatamoto-sdk), a root module with
plain release tags: version `0.30.0` is the git tag `v0.30.0`. The core repository stays
the source of truth for the code (`backend/pkg/sdk`); `scripts/publish-sdk.sh` exports that
directory to the SDK repository and tags it `v<Version>` (the `Version` constant in
`version.go`), or `--tag v<Version>-rc.N` for a release candidate of the same tree. Send SDK changes to core. Core release tags are plain `vX.Y.Z` too, in a
different repository.

> **0.12 changes:** browser JavaScript needs a grant: the `site.scripts` permission. Without it a plugin's
> `assets/plugin.js` is not linked on public pages and the `script-src` tags of its `render.head` filter are dropped
> (see [Public assets](#packaging)); the same goes for scripts in its `partials/` and `sections/` markup (see [Template functions, partials and sections](#template-functions-partials-and-sections)). Additive for the manifest, **behaviour-changing for installed plugins**: a plugin
> that shipped `assets/plugin.js` before 0.12 stops running its script until its author lists `site.scripts` in
> `plugin.json` and the owner grants it. `plugin.css` is not gated.
>
> **Public locales:** on a site with several public locales
> (see [ADR 0003](adr/0003-public-locales.md)) the existing fields carry the page's locale; SDK 0.15 adds the fields listed below.
> `HeadContext.language` is the locale of the page being rendered, `EntitySummary.locale` is the entity's locale, and the
> `sitemap.urls` filter gets the file's locale tag in `language` (it stays empty on a one-language site). The host prints
> hreflang itself, and drops a `render.head` link with `rel` `alternate` and an `hreflang` that duplicates one it computed.
>
> **0.9 changes:** `render.page` sends slim blocks by default (see [PageContext](#pagecontext)):
> `id`, `type`, `title`, `hidden` and a few scalar `fields`, no content; the host puts
> the original content back by id. Plugins built for an SDK before 0.9 keep receiving
> whole blocks, and `render_page.full_blocks` in `plugin.json` opts a 0.9 plugin in.
>
> **0.8 changes:** `sitemap.urls` is additions-only (see [SitemapURLs](#sitemapurls));
> a host function refused for a missing grant answers
> `{"code":"capability_denied","capability":"<permission>"}` (was `permission_denied`;
> `guest.CapabilityDenied(err)` reads it); and `limits.timeout_ms` is replaced by
> per-hook `limits.hook_timeouts_ms` (see [Sandbox and limits](#sandbox-and-limits)).
> A 0.7 plugin that still returns a whole sitemap list adds nothing; one that tests
> for `permission_denied` must test `capability_denied`; an old `limits.timeout_ms` is
> ignored (hooks get the defaults).
>
> **0.7 change:** the `locale` JSON field of `HeadContext` and `SitemapURLs` is
> now `language` (the locale concept is gone; on `HeadContext` it holds the BCP 47
> site language, e.g. `en-AU`). Plugins built for `^0.5`/`^0.6` still load but see
> an empty `locale`; rename the field and rebuild against `^0.7`.

Entity reads also carry `sort_order` (the stored manual order among siblings, `0` until an owner orders them). It is additive and not filled by every read path.

## Calling convention

- The module is a WASI **reactor** (no `_start`; `_initialize` is run once per instance). For Go:
  `GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .`
  with the standard toolchain (Go 1.27+; no TinyGo needed). `make plugin-hello` does this for the reference plugin.
- A hook is handled by **exporting a function** named after it. The host registers a handler for every hook whose export exists and ignores the rest.
- Input and output are **JSON** through the Extism input and output buffers (`pdk.Input()`, `pdk.Output()`).
- The export returns `0` on success. On failure it sets the Extism error message and returns non-zero.
- Export names: replace `.` with `_` in the hook name and prefix `on_` for an action or `filter_` for a filter.

## Hooks and exports

| Hook | Kind | Export | Payload (input) | Result (output) |
|---|---|---|---|---|
| `entity.created` | action | `on_entity_created` | [EntityEvent](#entityevent) | none |
| `entity.updated` | action | `on_entity_updated` | EntityEvent | none |
| `entity.published` | action | `on_entity_published` | EntityEvent | none |
| `entity.deleted` | action | `on_entity_deleted` | EntityEvent | none |
| `import.completed` | action | `on_import_completed` | [ImportEvent](#importevent) | none |
| `agent.hit` | action | `on_agent_hit` | [AgentHitEvent](#agenthitevent) | none |
| `agent.first_crawl` | action | `on_agent_first_crawl` | [AgentFirstCrawlEvent](#agentfirstcrawlevent) | none |
| `jsonld.enrich` | filter | `filter_jsonld_enrich` | [JSONLDDoc](#jsonlddoc) | JSONLDDoc |
| `sitemap.urls` | filter | `filter_sitemap_urls` | [SitemapURLs](#sitemapurls) | SitemapURLs |
| `form.submitted` | action | `on_form_submitted` | [FormSubmittedEvent](#formsubmittedevent) | none |
| `form.submission.purged` | action (needs `forms.read`) | `on_form_submission_purged` | [FormSubmissionPurgedEvent](#formsubmissionpurgedevent) | none |
| `form.submit.before` | filter (needs `forms.read`) | `filter_form_submit_before` | [FormSubmitBeforeEvent](#formsubmitbeforeevent) | none (return `guest.Reject(reason)` to refuse) |
| `render.head` | filter | `filter_render_head` | [HeadContext](#headcontext) | HeadContext |
| `render.site_graph` | filter | `filter_render_site_graph` | [SiteGraph](#sitegraph) | SiteGraph |
| `render.page` | filter | `filter_render_page` | [PageContext](#pagecontext) | PageContext |
| `request.redirect` | filter | `filter_request_redirect` | [RedirectContext](#requestredirect) | RedirectContext |
| `entity.before_save` | filter (needs the `entities.filter` grant) | `filter_entity_before_save` | [EntityDraft](#entitydraft) | EntityDraft |
| `builder.data` | filter | `filter_builder_data` | [BuilderDataRequest](#builderdata) | BuilderDataRequest |
| `comment.created` | action (needs `comments.read`) | `on_comment_created` | [CommentEvent](#commentevent) | none |
| `comment.approved` | action (needs `comments.read`) | `on_comment_approved` | CommentEvent | none |
| `comment.spam` | action (needs `comments.read`) | `on_comment_spam` | CommentEvent | none |
| `comment.updated` | action (needs `comments.read`, SDK 0.27) | `on_comment_updated` | CommentEvent | none |
| `comment.deleted` | action (needs `comments.read`) | `on_comment_deleted` | CommentEvent (ids and `status` only) | none |
| `comment.check` | filter (needs `comments.read`) | `filter_comment_check` | [CommentCheck](#commentcheck) | CommentCheck (`score`, `reasons` only) |
| `comment.draft` | filter (needs `comments.read`, SDK 0.27) | `filter_comment_draft` | [CommentDraft](#commentdraft) | CommentDraft (`author_name` or `reject` only) |

**0.27 hooks.** `comment.updated` (Go constant `sdk.CommentUpdated`) fires when a comment is edited, marked dead or restored, or anonymised by an erase, and never when only its rank changes. `comment.draft` (Go filter token `sdk.CommentDraftF`, payload type `sdk.CommentDraft`) is described under [CommentDraft](#commentdraft). `comment.updated` is delivered now; your own `comments.mark_dead` and `comments.restore` calls echo back to you as `comment.updated`, so a handler must be idempotent. `comment.draft` is called now. `comment.deleted` also fires, for comments that were once approved, when a comment is purged, when a commenter's data is erased (the comments deleted, not the anonymised ones; held comments too, since they went out with `comment.created`), when an admin deletes a comment together with its replies and when an entity's comments are removed with it.

**Actions** run asynchronously after the event, in a background goroutine; the
output is ignored and a failure is only logged. **Filters** run in order on the
request path; each receives the previous filter's result and returns the value
to pass on. Plugins run in plugin-name order.

### Events (SDK 0.35)

One plugin can announce that something happened, and other plugins can react to it. The emitter declares each event in its manifest `emits` list and publishes it with the host function `events.emit`. A receiver lists the event in its `subscribes` list and exports a function for it. Core keeps the events in a queue in Postgres and calls the receiver, so an event survives a restart and a slow receiver does not hold up the emitter. A plugin that uses any of this declares `^0.35`.

An event name is `<plugin>.<event>`: the emitting plugin's own name, a dot, and an event name of the form `^[a-z][a-z0-9_]{0,39}$` (`shop.purchase`). `emits` is a list of at most 16 objects `{ "name", "schema" }`. The schema is a JSON Schema object of at most 8 KiB that uses only the keywords `type`, `properties`, `required`, `items`, `enum` and `maxLength`, plus the boolean `x-personal`. Its root `type` is `"object"`. A property marked `"x-personal": true` holds personal data, such as an email address.

```json
{
  "name": "shop",
  "sdk": "^0.35",
  "emits": [{
    "name": "shop.purchase",
    "schema": {
      "type": "object",
      "required": ["order", "total"],
      "properties": {
        "order": { "type": "string", "maxLength": 40 },
        "total": { "type": "integer" },
        "email": { "type": "string", "maxLength": 200, "x-personal": true }
      }
    }
  }]
}
```

`subscribes` is a list of at most 16 event names from other plugins. A plugin cannot subscribe to its own events. For each entry the plugin exports `on_event_<plugin>_<event>`, with every `.` and `-` of the name written as `_` (`shop.purchase` becomes `on_event_shop_purchase`, `my-shop.new-order` becomes `on_event_my_shop_new_order`). Two entries that map to one export name are refused. A plugin whose `subscribes` entry has no such export fails to load, with a status error that names the export. In Go, `sdk.EventExport(name)` returns the export name and `guest.OnEvent(name, fn)` registers the handler.

To publish, call `events.emit` (`sdk.FnEventsEmit`) with `{ "name", "payload", "key"? }` (`sdk.EventEmitArgs`); in Go, `guest.EmitEvent(name, payload, key)`. The result is `{ "stored": true }` when the emit is accepted for this call, or `false` when the same event name and `key` were already emitted earlier in the same call. A `key` that was stored by an earlier call is not looked up: the emit is accepted (`true`), and the event is dropped silently after the call. So `stored` does not tell you whether this event is new; do not use it to decide on a side effect such as a mail. No permission is needed: the manifest `emits` list is the declaration. These calls answer `invalid_argument`: a name the manifest does not declare, a payload that fails its schema or is larger than 32 KiB, a `key` longer than 120 bytes, a payload or `key` that holds the character U+0000 (PostgreSQL cannot store it), and an emit made by an event handler that is already four events deep. More than 16 emits in one call answer `rate_limited`. `events.emit` is not callable in runs (`phase_denied`).

An emit is held until the hook call that made it returns. When the call returns an error, its emits are dropped; when it succeeds, they are stored. A `key` makes an emit idempotent: the same event name and key from the same plugin store one event and sends one delivery per receiver, which suits a hook that can run twice for the same cause.

The receiver's export gets an `sdk.EventDelivery`:

| Field | Meaning |
|---|---|
| `id` | the delivery's id, the same on every retry |
| `name` | the event name |
| `emitter` | the emitting plugin |
| `key` | the emit's `key`, absent when there was none; it reaches every receiver whether or not it holds `events.personal`, so never put personal data in it |
| `emitted_at` | RFC 3339 time of the emit |
| `attempt` | the try number, from 1 |
| `payload` | the payload; properties marked `x-personal` are removed unless the receiver holds `events.personal` |

The export returns nothing; an error means the try failed. Delivery is at least once and has no ordering: a handler must cope with a repeat (use `id` or `key`) and with events arriving out of order. A failed try is repeated after 1, 5, 15 and 30 minutes, and the fifth failure marks the delivery dead. A try whose worker died counts as a failure once its 60 second lease runs out. The owner sees the counts for each receiver on the plugin's Events tab and can requeue the dead ones with "Retry failed".

The owner decides which plugins hear which: each emitter and receiver pair has a switch on the Events tab, on by default. A switched-off link, a plugin that is disabled or removed, an emitter that is not loaded, and a receiver whose current manifest no longer lists the event in `subscribes` (or that lacks the handler export) get no delivery; a pending one is marked skipped. A receiver that calls `events.emit` from its handler starts a chain; core stops it at four steps. At most 5,000 deliveries wait for one receiver at a time; past that, new events are not queued for it.

The permission `events.personal` (a warning permission) lets a receiver get the `x-personal` properties. It needs `subscribes`, and an update that newly asks for it needs the owner's confirmation. Event rows are kept for 7 days after their last delivery, delivered and skipped deliveries for 7 days and dead ones for 30.

An owner can also forward a declared event to a webhook (value `plugin.<plugin>.<event>`); see [Webhooks](WEBHOOKS.md#plugin-events).

### Failure handling (fail open)

A filter that returns a non-zero status, traps, runs out of memory, exceeds its
timeout, or returns output that does not decode leaves the value **unchanged**
(as it was before that plugin) and is logged; the request goes on, and the
other plugins still run. An action failure is logged. The instance that failed
is discarded, never reused. When the guest traps (the Go runtime inside it dies, an
`unreachable`, an out-of-bounds access) in a filter, a template func or a `GET` or `HEAD` route,
the call is run once more on a new instance before it counts as a failure; a timeout is not
repeated, and actions and `POST` routes are never run twice. An empty output from a filter means "unchanged". A guest that only reports an
ordinary error (error message plus non-zero status, no trap) keeps its
instance. A hook that traps or times out 3 calls in a row is switched off for
5 seconds; each time it fails again right after the pause, the pause doubles, up to
30 seconds, and one successful call resets it (logged when it opens; calls fail open at
once), per plugin and hook. Waiting for a free instance and starting one never count
toward the timeout. The guest's own runtime start (a Go plugin's `_initialize`) runs inside
the first call of a new instance, so that first call gets up to 1 second on top of the hook's timeout.

**Exception:** `access.check` fails closed: any failure serves the teaser of a gated entry, never the body (see [Access provider](#access-provider-sdk-031)). `access.visitor` fails to public: any failure answers `{"level":"public","tiers":[]}`, as if the visitor held nothing (see [Visitor access for other plugins](#visitor-access-for-other-plugins-sdk-032)). `access.gate` fails open: any failure leaves the gate section as it was (see [Access provider](#access-provider-sdk-031)).

When a request runs several filters under one deadline (page head, JSON-LD,
sitemap), each filter gets at most its fair share of the time that is left, so
a slow plugin cannot starve the ones after it. A plugin that has nothing to do for the
request (a `render.page` filter whose paths do not match, a `builder.data` filter with no
request for its sources) is not called and takes no share.

The one deliberate exception is `entity.before_save`, which runs only while the plugin holds the `entities.filter` permission: set the error message to
`hatamoto:reject:<reason>` and return non-zero to **refuse the save** (HTTP 422
with `<reason>`). One failed call there still fails open. While the circuit breaker has this hook
switched off (3 failed calls in a row, see above), the save is **refused**
instead, with the message that the plugin hook is disabled after repeated
failures; it works again when the pause is over. Filters of other hooks
stay fail open. The filter also runs for an update dry run (`dry_run`): it receives the normal `update` draft (after a merge patch is applied) and must not have side effects beyond returning the draft.

`comment.check` is the second deliberate exception, and it fails closed in the other direction: it runs on a comment a visitor is submitting, and any error, trap, timeout, `hatamoto:reject:` answer, busy plugin or open circuit breaker **holds the comment for moderation** (it is not lost and not published). All plugins share one budget of 500 ms for the whole chain, and each call also has the plugin's own hook timeout (default 250 ms, `limits.hook_timeouts_ms["comment.check"]`). A cold plugin instance may not start within the budget, so the first comment after a restart can be held. The filter is registered only while the plugin holds `comments.read`.

`comment.draft` (SDK 0.27) is the third deliberate exception and fails closed too: any error, trap or timeout **rejects the draft** with the public message "Sign-in name unavailable, try again". A `reject` answer is shown to the visitor as it is, at most 200 bytes. The filter is called only for a content type with the community policy on and the author name locked, and is registered only while the plugin holds `comments.read`.

`form.submit.before` (SDK 0.39) is not fail-closed: only a deliberate `guest.Reject` refuses the submission, and every other failure lets it through, so a broken plugin never blocks a form.

`answers.rewrite` (SDK 0.37) is another fail-closed filter: any error, trap, timeout, empty or oversize answer, malformed output, busy plugin or open circuit breaker gives no rewrites, and the caller shows a short message instead of a suggestion. See [Rewrite provider](#rewrite-provider-sdk-037).

### Payload schemas

All fields are always present unless marked optional. IDs are UUID strings.
Timestamps are RFC 3339. Unknown fields in a returned filter value are ignored, and top-level fields a
filter leaves out keep their previous value, so a plugin may return only what it
changed (a field it does return replaces the old one as a whole).

Output is bounded: at most `limits.max_output_bytes` (default 1 MiB, up to 4 MiB;
more fails the call), `render.head` at most 64 tags, `render.site_graph` at most 64 elements per array and 20,000 tokens, `sitemap.urls` at most 5,000
additions, and arrays and nesting in other payloads are capped (JSON-LD: 1,000
elements per array, depth 32). Output over a cap is treated as a failure.

#### EntityRef
```json
{ "id": "string", "schema_slug": "string", "slug": "string", "locale": "string", "name": "string", "status": "string", "version": 0 }
```

#### EntityEvent
Same fields as EntityRef.
```json
{ "id": "string", "schema_slug": "string", "slug": "string", "locale": "string", "name": "string", "status": "string", "version": 0 }
```

#### ImportEvent
Fired **once per import batch** (`entity.Service.Import`: the WordPress importer, the
archive import, any bulk load), after the rows were stored. Imported rows fire **no**
`entity.created` / `entity.updated` / `entity.published`, so a plugin that must see
imported content reacts to this action and lists what changed through its host API.
Core webhooks deliver it as the webhook event `import.completed` with the same counts. Failed items
are only counted.
```json
{ "source": "wordpress", "created": 120, "updated": 3, "failed": 1 }
```

#### CommentEvent
Fired for `comment.created`, `comment.approved`, `comment.spam` and `comment.deleted`, and delivered **only to plugins that hold `comments.read`** (checked at each delivery). Since SDK 0.25.0.
```json
{ "id": "string", "entity_id": "string", "parent_id": "string", "author_name": "Ada", "staff": false,
  "body_html": "<p>Nice post.</p>", "status": "pending", "locale": "en", "commenter_key": "string", "created_at": "2026-01-02T03:04:05Z" }
```
`parent_id`, `author_name`, `staff`, `body_html`, `locale` and `commenter_key` are left out when empty. `commenter_key` (SDK 0.27) is the pseudonymous key of the commenter for this plugin (see [Visitor and commenter keys](#visitor-and-commenter-keys-sdk-027)); it is absent for staff and never sent to webhooks. `status` is `pending`, `approved`, `spam` or `trash`, and, since SDK 0.27, `dead`; `staff` is true for a comment written by a signed-in owner or editor. `body_html` is sanitised once when the comment is written.

- `comment.created` fires when a comment is stored as pending or approved, or confirmed by its author. A comment that is auto-approved also fires `comment.approved`; the two may arrive in either order, so key on the comment `id` and read `status`. A comment the spam filters store as spam fires nothing, and no event fires for an unconfirmed draft.
- `comment.approved` fires when a comment becomes approved.
- `comment.spam` fires when a moderator marks a comment as spam.
- `comment.deleted` fires when a comment is trashed or deleted. For comments that were once approved it also fires (since SDK 0.27) when the retention job purges spam or trash, when a comment is deleted together with its replies (once for each reply), when an entity is deleted with its comments, and when a commenter's data is erased and the comment is deleted with it. A comment that was never approved (held, or stored as spam by the filters) is removed in those cases without an event, except in an erase, which also announces held (pending) comments, because their name and body went out with `comment.created`; a comment the spam filters stored as spam and an unconfirmed draft are still removed silently. A comment kept for its replies is anonymised instead and fires no `comment.deleted`; plugins get `comment.updated` for it (empty `author_name`, `body_html` `[deleted]`), webhooks get nothing, so a webhook receiver that mirrored its name or body is not told. The payload holds ids and `status` only. It may arrive twice for one comment (trash, then delete). It is not sent for unconfirmed drafts purged after 24 hours. Events from one purge or cascade are delivered one after another on a single worker, not all at once. Use `id` as the idempotency key.
- Edits, unapprovals and restoring a trashed comment send no event. From SDK 0.27, `comment.updated` fires on an edit, on mark dead and on restore (never on a rank change); the payload `status` is the new status.

A comment event never carries the commenter's email, a hash, the IP address, the user agent, the author's web address, a spam score or reasons, or the raw body.

#### CommentCheck
The value of the `comment.check` filter, run on a new comment before it is stored, only for plugins that hold `comments.read`. Since SDK 0.25.0.
```json
{ "body": "string", "link_domains": ["example.com"], "body_hash": "string", "commenter_key": "string", "schema": "story", "addr_key": "string", "area_key": "string", "score": 0, "reasons": ["string"] }
```
`body` is the raw comment text, `link_domains` the domains it links to and `body_hash` a site-keyed hash of the normalised body. SDK 0.27 adds `commenter_key` (needs `comments.read`), `schema` (the slug of the content type the comment is on; the key is `schema`, not `entity_schema`) and, only with `client.key`, `addr_key` (the visitor's address) and `area_key` (the visitor's /24 or /64 network). See [Visitor and commenter keys](#visitor-and-commenter-keys-sdk-027). The payload never holds the IP address, a network hash, the email, the name or the entity. `score` and `reasons` are **output only** and arrive empty; every other field of the answer is ignored.

A plugin can only add to the spam score. `score` is `0` to `sdk.CommentCheckMaxScore` (100): a negative value counts as 0 and a larger one is cut to 100. The host adds the scores of all plugins (cut to 100 again) and maps the sum onto its own scale; 100 alone marks the comment as spam, lower sums may hold it for moderation. `reasons` keeps at most 8 entries of 200 bytes, each prefixed with the plugin name, and is shown to the moderator. Failures hold the comment, see [Failure handling](#failure-handling-fail-open).

#### CommentDraft
The value of the `comment.draft` filter (SDK 0.27, Go type `sdk.CommentDraft`, filter token `sdk.CommentDraftF`). Core calls it while a visitor submits a comment on a content type with the community policy on, where the form's name field is hidden and the author name is filled by the plugin. Only plugins that hold `comments.read` are called.
```json
{ "commenter_key": "string", "author_name": "string", "schema": "story" }
```
`commenter_key` is the pseudonymous key of the signed-in commenter, `author_name` arrives empty and `schema` is the content type slug. The plugin answers with `author_name` (the canonical name the comment is stored under) or with `reject`, a public message of at most 200 bytes that is shown to the visitor instead. Every other field of the answer is ignored. Any error or timeout rejects the draft, see [Failure handling](#failure-handling-fail-open). Core calls each granted plugin in name order, with a 500 ms budget for the whole chain. The first `reject` stops the chain and is shown to the visitor (cut to 200 bytes, control characters dropped); otherwise the last plugin's `author_name` (1 to 80 characters after trimming) is stored. An error, a guest `Reject` error, a trap, a timeout or an empty name shows "Sign-in name unavailable, try again" and stores nothing.

#### AgentHitEvent
No IP address and no user agent are ever included. `entity_id` is `""` when the path is not an entity page; `status` is `0` when unknown.
```json
{ "agent_id": "string", "operator": "string", "purpose": "string", "verification": "string",
  "method": "string", "path": "string", "entity_id": "string", "source": "string",
  "status": 0, "bytes": 0, "duration_ms": 0, "occurred_at": "2026-01-02T03:04:05Z" }
```

#### AgentFirstCrawlEvent
```json
{ "entity_id": "string", "agent_id": "string", "operator": "string", "purpose": "string",
  "first_at": "2026-01-02T03:04:05Z", "published_at": "2026-01-01T00:00:00Z" }
```
`published_at` is omitted when the entity has no publish time.

#### FormSubmittedEvent
Fired after a public form submission was stored. It carries the submitted fields, so it is delivered **only to plugins that hold `forms.read`**; the visitor's IP address and user agent are never included.
```json
{ "form_id": "string", "form_slug": "contact", "submission_id": "string",
  "fields": { "email": "a@example.com" }, "source_path": "/contact", "submitted_at": "2026-01-02T03:04:05Z",
  "attribution": { "first": { "channel": "ai_assistants", "source": "perplexity", "landing": "/pricing" },
                   "last": { "channel": "email", "source": "newsletter", "medium": "email" } } }
```
`fields` is a `map[string]any`. The value of a file field is an object `{ "id": "string", "name": "string", "size": 0, "type": "string" }` (the reference to the stored file: the original name cleaned, the size in bytes, the detected content type). It carries no path and no address, and the plugin cannot read the file. Read it as a map and ignore keys you do not know; a plugin written before file fields only sees one more key whose value is an object.

#### FormSubmissionPurgedEvent
Fired (SDK 0.39) after stored form submissions were removed, so a plugin that keeps its own copy can delete it. Delivered **only to plugins that hold `forms.read`**. It holds ids only: no answers, no IP address, no user agent.
```json
{ "form_id": "string", "form_slug": "contact", "submission_ids": ["string"], "reason": "purged" }
```
`reason` is `deleted` (one submission deleted by an administrator or through the API), `purged` (removed at the end of the form's retention period) or `form_deleted` (removed with the form). A bulk removal fires one event per form, and a form with very many submissions gets several events. A plugin written for an older SDK is never called.

#### FormSubmitBeforeEvent
The value of the `form.submit.before` filter (SDK 0.39). It runs after a public submission passed validation and before the submission is stored, mailed or sent on. The plugin receives the submitted fields (file fields as in `FormSubmittedEvent`, only the reference) and answers in one of two ways: return the value as it is to let the submission through, or return the error `guest.Reject(reason)` to refuse it. A refused submission is not stored, no notification is sent, uploaded files are discarded, and the visitor gets HTTP 422 with the reason (the form error on a plain form post). Changes to the fields are ignored. Any other error, a trap or a timeout is logged and the submission goes on (fail open). It is registered only while the plugin holds `forms.read`, and the host calls the chain only when a plugin registered it. No IP address or user agent is included.
```json
{ "form_id": "string", "form_slug": "contact", "fields": { "email": "a@example.com" }, "source_path": "/contact" }
```

#### PageContext
The value of `render.page`, the request-aware page filter. It runs for each public page view of an entity or listing page (not for 404 and error pages). `cookies` holds only the cookies the plugin declared in `plugin.json` (`cookies`), under the short name you declared; `blocks` are the page's sections *derived from `page_doc`* (pages that have no doc yet use their stored `page_sections`); a page the section model cannot express (builder-only) is not filtered, and a plugin that needs its component data reads `attributes.page_doc` through the host entity API. Blocks are **slim** by default: `id`, `type`, `title`, `hidden` and `fields`, the short scalar values (string up to 64 bytes, number, boolean) of the content keys `variant`, `anchor` and `label`. There is no `content`, no rich text and no nested data, so the call stays under 1 ms for a typical page (4 to 12 blocks). The host keeps the original content and re-attaches it by id. Set `"render_page": { "full_blocks": true }` in `plugin.json` to receive every block with its whole `content` instead (slower: see the cost below; still bounded by the output and decode caps). A plugin built for an SDK range that does not include 0.9 (`^0.8` and older) gets whole blocks automatically and its result is used as returned, as before.
The result may

- return `blocks` to reorder, drop or replace blocks (a block with `"hidden": true` is dropped). **Slim mode:** return a block as received, without `content`, to keep it (the host re-attaches its content; `fields` in a result are ignored); return it with `content` to **replace** that block's content, optionally with another `type` and `title` (an omitted type keeps the original; a block with an unknown id needs a `type`). The host sanitises replaced content when rendering, like any block. **Full mode:** the returned list is used as it is,
- list block ids in `hide` to drop them without rebuilding the list (return only `hide` and `blocks` stays as received),
- add `set_cookies`. Each name must be declared in the manifest. **Cookies are namespaced:** the browser cookie is `hmp_<plugin>_<name>` (the host maps it both ways), so a plugin never receives or sets the session cookie, the CSRF cookie, `__Host-`/`__Secure-` cookies or another plugin's cookies, and the manifest refuses names starting with `hatamoto_`, `__Host-`, `__Secure-` or `hmp_`; the host forces `HttpOnly`, `SameSite=Lax`, `Secure` on HTTPS and `Path=/` unless a path is given, values must be cookie-safe ASCII (at most 2 KiB), `max_age` at most one year.

A result that breaks a rule (undeclared cookie, too many blocks (200) or cookies (8)) is dropped whole: fail open, the page keeps what it had. Plugins run in name order and each sees the previous result. A plugin that declares `page_paths` in its manifest (SDK 0.24; exact public request paths, no trailing slash (except `/`); the request path is matched after the trailing slash is dropped, at most 16, otherwise the same rules as `redirect_paths`, core paths refused) is called only for those paths, and only they are served `Cache-Control: private, no-store` with `Vary: Cookie` and kept out of the page cache. Every other page is cached as if the plugin handled nothing. Without `page_paths`, `page_path_prefixes` or `render_page.sections` the filter runs for every page and no page is shared-cached, so declare the paths whenever the filter only acts on a few pages. Several plugins may declare the same path. An older host ignores `page_paths` and calls the filter on every page, so a plugin that keeps a lower `sdk` range must still return early in its filter unless `p.Path` is one of its paths; declare `^0.24` to rely on the host doing the scoping. `page_paths` are request paths, not pages: a locale-prefixed or alternate URL of the same content is not covered, the plugin is not called there and that response is page-cached, so list every URL the filter must act on.
```json
{ "path": "/members/guide", "query": { "p": "2" }, "cookies": { "unlock": "1" },
  "entity": { "id": "string", "schema_slug": "page", "slug": "guide", "locale": "en", "name": "Guide" },
  "blocks": [ { "id": "intro", "type": "content", "title": "Intro", "fields": { "variant": "dark" } },
              { "id": "secret", "type": "content", "title": "Members only" } ],
  "hide": ["secret"],
  "set_cookies": [ { "name": "visited", "value": "1", "max_age": 3600 } ] }
```

SDK 0.27 adds `query` (`map[string]string`), `commenter_key`, `addr_key` and `net_key`, all left out when empty. `query` holds only the keys the plugin declared in `page_query`, with the first value of each; a value over 256 bytes is dropped; values are passed as received (escape on output); a plugin without `page_query` gets no `query`; the query never changes which pages are filtered or cached. `commenter_key` needs `comments.read`; `addr_key` and `net_key` need `client.key`. See [Visitor and commenter keys](#visitor-and-commenter-keys-sdk-027).

A plugin that declares `page_path_prefixes` (SDK 0.27; up to 8, each in the `/x/` form) is called for every public request path under one of them, and those pages are uncached like exact `page_paths`: `Cache-Control: private, no-store`, `Vary: Cookie`, never stored in the page cache. `/item/` matches `/item/<anything>` and not `/item` or `/items/x`. A plugin that declares only prefixes is not site-wide: it is not called on other pages. `/` and prefixes whose first segment core serves (`/p/`, `/api/`, `/uploads/`, `/media/`, `/theme/`, `/-/`, `/admin/`, `/mcp/`, ...) are refused at load and at install. Locale-prefixed URLs are not matched, as for `page_paths`. A URL under a prefix that resolves to no page is a 404 rendered afresh on every request (it is not stored in the 404 cache) and does not call the plugin, unless the plugin declares `page_path_fallback`. `page_query` is a list of query keys (at most 16; declaring `page` is allowed): `render.page` gets `query` with the first value of each declared key present, a value over 256 bytes is dropped (the key is absent, never truncated) and undeclared keys never reach the plugin. A host older than 0.27 ignores both fields: it passes no query, and a plugin that declares only `page_path_prefixes` is called on every page there (site-wide, uncached). Declare `^0.27` to rely on them.

`render_page.sections` (SDK 0.34, declare `^0.34`; feature `plugin.page-sections`) lists up to 8 section types the plugin ships itself (`sections/<type>.html`). `page_paths` and `page_path_prefixes` are optional. `render.page` is then called on any page, whatever its path and locale prefix, whose sections hold one of those types (hidden sections count), in addition to the page scope if one is declared. A plugin that declares only `render_page.sections` is not site-wide: it is not called on other pages, and they stay cached. Such a page is `Cache-Control: private, no-cache, no-store` with `Vary: Cookie` and is never stored in the page cache; the plugin still gets only its own `page_query` keys and cookies. A page that is only a builder document the section model cannot express is not matched. A type the plugin does not ship, a duplicate, an empty type, more than 8, or an `sdk` range that admits 0.31 is refused at load and at install.

On a page where `render.page` ran, a section of a type owned by a plugin that registers `render.page` is rendered with `data-hm-needs-live`, so a kit export puts its notice above it (see [Notices in kit exports](STATIC_EXPORT.md#notices-in-kit-exports)).

A plugin that declares `page_path_fallback: true` (SDK 0.34, declare `^0.34`; needs at least one `page_path_prefixes` entry) can answer a path under its prefix that resolves to no page. Core then looks for the base page, the prefix without its trailing slash (`/item` for `/item/`). If that is a page or an entry, core builds its view and calls `render.page` with `path` set to the requested path and `base_path` set to the matched prefix as declared (`/item/`). Only the owning plugin sees `base_path`. The page is served only when the result sets `path_found: true`; a missing claim, an error, a timeout or an invalid result is the site's 404, logged like any 404 and never cached, and the cookies of that call are not set. A redirect, listing or archive at the base path does not count as a base page, and core does not follow it.

The result may also set `title`: one line, trimmed, at most 200 characters. It replaces the page title and `og:title` (the site name is still appended to `<title>`); an empty title keeps the base page's. A title that breaks the rule drops the whole result, so the path is a 404. The canonical URL and `og:url` name the requested path, also when the base page has its own `canonical_url`. The base page's hreflang alternates, breadcrumb, JSON-LD documents and comments are left out, because they describe `/item`, not `/item/x`; add your own JSON-LD with `render.head`. Other plugins whose scope covers the path still run, in the chain's usual order, but their `path_found` and `title` are ignored. A page that exists at the requested path always wins, and stored and entry redirects apply first, so the fallback only runs where the site would otherwise answer 404. A base page that is only a builder document the section model cannot express never calls the plugin, so its paths are 404. A gated base page the visitor cannot open is a 404 without calling the plugin; gate the plugin's own data with `access.visitor`. Fallback pages are `Cache-Control: private, no-store` with `Vary: Cookie` and never enter the page cache, and themes get `.PathFallback` (see [THEMES.md](THEMES.md)). One plugin may own a prefix: installing, updating or enabling a second plugin that declares the same prefix is refused with a message naming the prefix and the other plugin, whether or not that plugin is enabled, and a load is refused while another enabled plugin declares it. A manifest that declares the field and admits SDK 0.31 is refused at load and install; an older host ignores the field, so there the prefix 404s as before.

#### request.redirect
The value of `request.redirect` (SDK 0.22). The host calls it for a `GET` or `HEAD` request whose path is exactly one the plugin declared in `redirect_paths`, before routing, stored redirects and the page cache. It is never called for another path, another method, or a request the site's access gate holds back, and a path that differs only by a trailing slash is a different path. A declared path must start with `/`, carry no query, fragment, wildcard, whitespace, `..` or `//`, and be at most 256 bytes (16 paths per plugin). The host refuses a path it serves itself: the admin, the API, `/p/` plugin routes, media, uploads and static assets, `/health`, `robots.txt`, sitemaps and feeds, the root icons, the locale switcher `/locale`, the MCP sign-in paths under `/oauth/` and any root-level `.txt` or `.xml` file. `/` is allowed. Paths that core already answers as scanner probes never reach the filter.

`path` is the request path and `query` the raw query string. `cookies` holds only the cookies the plugin declared (`cookies`), under the short name. `country` is the visitor's ISO 3166-1 alpha-2 code, or empty when there is no country database or the address is unknown; the address itself is never passed. The database is the file named by `HATAMOTO_GEOIP_DB` (the same one the analytics country report uses); the host reloads it when the file changes, so a replaced file takes effect without a restart.

The result may

- set `redirect` to `{ "status": 302 | 307, "location": "/path?query" }`. `location` must be a same-site path with an optional query (no scheme, host, `//`, backslash or control byte, at most 2048 bytes), the same rule as a public route's `Location`. The response is the redirect with `Cache-Control: no-store`.
- add `set_cookies`, with the same rules as `render.page` (declared names only, namespaced `hmp_<plugin>_<name>`, `HttpOnly`, `SameSite=Lax`).
- answer with cookies only. The cookies are set and the page is rendered normally, but that response is `Cache-Control: no-store` with `Vary: Cookie`, whichever handler answers the path (page, stored redirect, 404), and is neither read from nor written to the page cache.

An empty answer leaves the request to normal handling, including the page cache. Because the answer depends on the visitor, the normal response on a declared path is never shared-cacheable: `public` becomes `private`, `s-maxage` is dropped and `Vary: Cookie` is added (the rule plugin routes with declared cookies follow), so a CDN or proxy cache in front of the site cannot replay one visitor's response and skip the hook. The page cache inside core is still used. A result that breaks a rule (status other than 302 or 307, bad `location`, undeclared cookie) is dropped whole. Fail open applies: an error, a trap or a timeout is logged and the request is handled as if the plugin were not installed. The default timeout is 250 ms (the host also bounds the whole call), tunable with `limits.hook_timeouts_ms["request.redirect"]`. A plugin that uses `redirect_paths`, the `request.redirect` filter or that timeout key must declare `"sdk": "^0.22"`: a host older than 0.22 then refuses it visibly, where a lower range would load it with the field ignored (or, for the timeout key, refuse the manifest as an unknown hook) and the redirects would silently stop.

Two plugins cannot declare the same path: the install, an upgrade and enabling a plugin are refused with a message naming the path, whether or not the other plugin is enabled. Declaring `redirect_paths` is shown to the owner in the plugin's permissions as "Pages it may redirect".
```json
{ "path": "/go", "query": "utm=x", "cookies": { "pref": "b" }, "country": "XX",
  "redirect": { "status": 302, "location": "/start?utm=x" },
  "set_cookies": [ { "name": "pref", "value": "b", "max_age": 31536000 } ] }
```

#### JSONLDDoc
Modify and return `doc` (the schema.org document). Keep `entity` and `base_url` as received. `doc` is the entity node, never a `@graph`; on an entry page it already carries the `author_from` author, and a plugin can override it. The FAQPage wrap, the canonical address, the byline credits and the `emit_webpage` switch are applied afterwards.
```json
{ "entity": { "...EntityRef" }, "base_url": "https://example.com", "doc": { "@type": "Article" } }
```

#### SitemapURLs
Additions only. The host sends `group`, `language`, `segment` and `file` (the group slug of the sitemap file, `"misc"` for the misc sitemap; `language` is the BCP 47 tag of the locale a per-locale file belongs to, and empty on a one-language site; `segment` is that locale's stored URL segment, empty for a default locale served without a prefix; `file` is the full file key, for example `xx-misc`, while `group` stays the bare name; with the site setting `sitemap_naming` on `legacy` a prefixed locale has one file holding all its groups, so `file` is the segment alone (`xx`) and the filter runs once per group in it, with `group` the bare group name each time and the results merged without repeated `loc`; the shared bare files send `file` `blog` or `misc` and no `language` or `segment`; the payload shape and the SDK version do not change; `segment` and `file` are empty on a one-language site and since SDK 0.15) and in `add` the entries that `sitemap.urls` filters before yours already added (empty for the first). It never sends the file's own URL list: a Go guest needs about 0.5 s to decode and encode 5,000 URLs. Append your entries to `add` and return the value; the host appends the ones whose `loc` the file does not already have, so a plugin can neither change nor remove existing entries. Set at most 5,000 entries in `add` in total (more fails the call, fail open). A filter that adds a site-wide URL should target one file (usually `"misc"`). The result is cached with the sitemap XML, so keep it deterministic.
```json
{ "group": "misc", "language": "en-XX", "segment": "xx", "file": "xx-misc",
  "add": [ { "loc": "https://example.com/a", "lastmod": "2026-01-01", "changefreq": "weekly", "priority": 0.5,
             "alternates": [ { "rel": "alternate", "hreflang": "fr", "href": "https://example.com/fr/a" } ] } ] }
```
`alternates` is optional.

#### HeadContext
The input describes the page (`language` is the BCP 47 language of the page: the site language, or the page's locale on a site with several public locales) and carries no tags; since SDK 0.15 `locale` is the page's BCP 47 tag and `segment` its stored URL segment, both empty on a one-language site, and `segment` also empty for a default locale served without a prefix (`language` holds the same tag as `locale` on a multi-locale site); the result's `tags` are **appended** to the page head. The host builds and escapes the markup, drops attributes outside the allowlist per kind (`meta`: `name`, `property`, `content`; `link`: `rel`, `href`, `type`, `hreflang`, `crossorigin`; `script-src`: `src`, `crossorigin`) and unsafe URL schemes.
Set `replace_site_graph` when your `jsonld` tags carry their own Organization/WebSite graph; if the chain fails or no valid `jsonld` tag results, the generic graph stays. The generic graph includes the per-locale `LocalBusiness` node of a site with several public locales, so replacing it drops that node too. The payload of this filter is unchanged by per-locale business details. To extend the generic graph instead of replacing it, use [`render.site_graph`](#sitegraph); when a valid `replace_site_graph` result is accepted the generic graph is not built and `render.site_graph` does not run. Hreflang de-duplication is exact: a plugin link is dropped only when its language (case-insensitive) and its address both equal a computed alternate, so any difference prints both.
```json
{ "path": "/blog/x", "language": "en-XX", "locale": "en-XX", "segment": "xx", "schema_slug": "post", "entity_id": "string",
  "tags": [ { "kind": "meta|link|script-src|jsonld", "attrs": { "name": "robots", "content": "noindex" }, "jsonld": {} } ],
  "replace_site_graph": false }
```
`tags`, `attrs` and `jsonld` are optional; `jsonld` is only used for kind `jsonld`.

Core prints a robots meta on every indexed page and an `og:image` from the site logo when nothing else sets one. A `meta` tag with `name` `robots` replaces the core robots default (not a robots value from the entry or Settings > SEO), and a `meta` tag with `property` `og:image` or `name` `twitter:image` replaces the logo image (not an entry or Settings > Social image), so the page carries one tag instead of two.

#### SiteGraph
Since SDK 0.16.0. The input describes the page (`path`, `language`, `schema_slug`, `entity_id` and, on a site with several public locales, `locale` and `segment`, as in [HeadContext](#headcontext)) and carries the `nodes` of the generic site graph: the Organization, the per-locale LocalBusiness (only on a site with several public locales, for a locale with an office) and the WebSite. Return the nodes; the host merges your answer into its own graph:
- A node with the `@id` of a core node may add keys the core node does not have. It cannot change `@id` or `@type`, and it cannot remove or overwrite a key the core node already prints.
- A node with a new, unique `@id` is appended after the core nodes. A node without an `@id`, or one that repeats an `@id`, is dropped.
- The host does not re-encode core values, so numbers and strings print as before.

Output is bounded like the head filter: more than 64 elements in any one array (at any depth) or more than 20,000 tokens fails the call, so a plugin that echoes a large core array back must trim it or return only the nodes it changes. The filter is fail-open: on an error, a timeout or a panic the generic graph is printed unchanged and the page is not cached (a degraded page, like a failed `render.head`). With `replace_site_graph` accepted from `render.head`, the generic graph is not built and this filter does not run. Like `render.head` it can run more than once for one render (a page with a paged builder loop builds its head twice), so keep it free of side effects.
```json
{ "path": "/", "language": "en-XX", "locale": "en-XX", "segment": "xx", "schema_slug": "page", "entity_id": "string",
  "nodes": [ { "@type": "Organization", "@id": "https://example.test#organization", "name": "Example Co" } ] }
```
`locale` and `segment` are left out on a one-language site.

#### EntityDraft
Return a modified draft to change `name`, `slug` or `attributes` before they are saved; other fields are ignored. `operation` is `create`, `update` or `restore`; `id` is `""` for create.
```json
{ "operation": "create", "id": "", "schema_slug": "post", "name": "string", "slug": "string", "locale": "string", "attributes": {} }
```

#### builder.data
Answers the data-source requests one page render collected for the page builder. Registered only for a plugin that declares `builder_sources` and holds the `builder.data` permission. The input carries only the requests that name the plugin's own sources; return the same object with `results` set, one per request, matched by `id`. Treat `id` as opaque: for a loop with params it carries a `:p<16 hex>` suffix (a hash of the values), so echo it unchanged and never parse it. `params` is present only on an items request whose loop set at least one valid value, see [Source params](#source-params).
```json
{ "path": "/", "language": "en", "schema_slug": "page", "entity_id": "",
  "requests": [ { "id": "string", "source": "ext.<plugin>.<name>", "limit": 12, "params": { "category": "news" } } ],
  "results":  [ { "id": "string", "value": "string", "items": [ { "title": "", "url": "", "excerpt": "", "image": "", "category": "", "author": "", "author_url": "", "published_at": "", "attrs": { "k": "v" } } ], "error": "" } ] }
```
##### Source params
An `items` source can declare up to 8 `params`, each `{ "name", "label", "type", "options" }`: `name` follows the source name rule (`^[a-z][a-z0-9_-]{0,31}$`, unique in the source), `label` is 1 to 60 characters, `type` is `text`, `select`, `bool` or `number`. A `select` has 1 to 50 `options`, each `{ "value", "label" }` (`label` defaults to `value` and is at most 60 characters, values unique, non-empty, at most 200 bytes); no other type takes `options`. `params` on a `value` source, a ninth param, an unknown type, or a bad option list refuses the manifest at load.

The host sanitizes before your plugin sees a value, against your declaration at request time (so it is authoritative, and a plugin update that changes its options takes effect at once): unknown names are dropped; `text` must be a non-empty string of at most 200 bytes; `select` must equal one option value; `bool` must be a JSON boolean and only `true` is sent (`false` and empty values are dropped, so absent means off); `number` must be a finite JSON number and always arrives as a float64 (`3` and `3.0` are the same value). `params` is omitted when nothing survives, and then the request is byte-identical to a request without params. Two loops with the same source, limit and sanitized values share one request whatever the key order; different values give separate requests, and each counts toward the 16-request cap. Saving a page only checks the shape of a loop's stored `params` (an object of at most 32 scalars, strings up to 200 bytes), never your declaration, so a plugin update cannot make a saved page unsaveable.

Caps (the whole result is dropped when broken): at most 16 requests per render, 48 items per result, strings of at most 2048 bytes of valid UTF-8, 16 `attrs` keys per item, output JSON of at most 64 elements per array and depth 6. The default filter timeout is 250 ms (`limits.hook_timeouts_ms["builder.data"]`, up to 10 s) inside a 500 ms budget for the batch; a failure leaves the affected props empty and keeps the page out of the page cache. Full contract, ownership and freshness rules: [WIDGET_PACKS.md](WIDGET_PACKS.md#data-sources).

## plugin.json

```json
{
  "name": "leads",
  "version": "0.2.0",
  "sdk": "^0.8",
  "description": "optional",
  "config": { "greeting": "konnichiwa" },
  "permissions": ["forms.read", "kv", "db", "mail.send", "http.fetch"],
  "allowed_hosts": ["api.example.com", "*.googleapis.com"],
  "routes": [
    { "method": "GET",  "path": "/leads", "roles": ["owner", "editor"] },
    { "method": "POST", "path": "/hooks/{id}", "public": true }
  ],
  "cron": [ { "name": "digest", "every": "15m" } ],
  "cookies": ["unlock"],
  "funcs": ["badge"],
  "limits": { "memory_pages": 256, "hook_timeouts_ms": { "render.page": 100, "entity.published": 5000 }, "max_instances": 4 },
  "settings_schema": { "type": "object", "properties": {} }
}
```

| Field | Meaning |
|---|---|
| `name` | `^[a-z][a-z0-9-]{1,39}$`; equals the directory name. `browse`, `security`, `webhooks`, `gtm` and `google-analytics` are reserved: a new install under them is refused (the admin serves `/plugins/browse` and `/plugins/security`), while a plugin already installed as `browse` or `security` can still be updated and uninstalled, and one already installed as `webhooks`, `gtm` or `google-analytics` can only be uninstalled |
| `version` | the plugin's own semver |
| `sdk` | SDK range the plugin was built against (`^0.8`, `>=0.5 <0.9`); the host refuses a plugin whose range does not contain its SDK version. This SDK is 0.38.0 and also serves `^0.5` to `^0.37` plugins |
| `license` | `""` (default) or `"commercial"` (SDK 0.26). A commercial plugin installs and runs only on a host whose edition registered a plugin key (`edition.RegisterPluginKey`), is signed by that key and is entitled (`edition.PluginEntitled`). Declare `"sdk": "^0.26"` or later: an older host ignores the field, so install refuses a range that admits one. A new install refuses any other value (`"Commercial"`, `"MIT"`, an object); a plugin already installed with one keeps loading as a normal plugin, because only the exact string `"commercial"` has meaning when a manifest is loaded |
| `description` | optional |
| `config` | string map readable in the guest (`pdk.GetConfig`) |
| `permissions` | capabilities the plugin asks for; see [Permissions](#permissions). Unknown names are refused |
| `allowed_hosts` | allowlist for `http.fetch` and `packages.inspect`: exact hosts, `*.suffix` (subdomains only, not the apex), `host:port`, or `*` (any public host, for plugins that call URLs the owner configures). Without a port only 80 and 443 are allowed, `*` included; `*:8443` lists a port explicitly. A `*` entry needs the separate `http.fetch.any` permission (below) in `permissions`, and works only while the owner has granted it. The address guard still refuses private addresses. It does nothing unless `http.fetch` or `packages.inspect` is granted |
| `routes` | HTTP routes the plugin serves; see [Routes](#routes) (at most 64) |
| `cron` | scheduled calls; see [Cron](#cron) (at most 16) |
| `cookies` | cookie names `render.page` and the plugin's public routes may read and set (at most 8; `[A-Za-z0-9_-]`) |
| `access_provider` | boolean (SDK 0.31), default false. Marks the plugin as the site's access provider, the one plugin that answers the `access.check` filter. One per site: a second install or enable is refused. See [Access provider](#access-provider-sdk-031) |
| `shares_identity` | boolean (SDK 0.34, declare `^0.34`), default false. Valid only with `access_provider`. Lets a plugin that holds `access.identity` get a per-plugin subject and the visitor's verified email from `access.visitor`. Shown on the plugin's page. Refused at load without `access_provider`, or when the `sdk` range admits 0.31. See [Visitor access for other plugins](#visitor-access-for-other-plugins-sdk-032) |
| `rewrite_provider` | boolean (SDK 0.37, declare `^0.37`), default false. Marks the plugin as the site's source of better wording for the Answers page. It needs the `answers.rewrite` permission. Refused at load without the permission, or when the `sdk` range admits 0.36. See [Rewrite provider](#rewrite-provider-sdk-037) |
| `redirect_paths` | exact public paths the `request.redirect` filter is called for, at most 16 (SDK 0.22; the plugin must declare `"sdk": "^0.22"`); see [request.redirect](#requestredirect). Paths are matched against the decoded request path, so declare them decoded: a `%` is refused. The host refuses paths it serves itself and a path another plugin already declares |
| `redirect_hosts` | exact https hosts a public route may send visitors to with a `Location` header, at most 4 (SDK 0.32; the plugin must declare `"sdk": "^0.32"`); see [Routes](#routes). Each is a lowercase host of at least two labels, with no scheme, port, path, wildcard or IP address, no duplicate, and must also be listed in `allowed_hosts` by exact name (a `*` there does not count). The install prompt shows them as "Sends visitors to other sites" and an update that adds one asks for confirmation again |
| `page_paths` | exact public paths the `render.page` filter is called for and that stay uncached, at most 16 (SDK 0.24; no trailing slash except `/`; otherwise the shape rules of `redirect_paths`; the host refuses core paths and duplicates within the manifest; several plugins may declare the same path). Request paths, not pages: locale or alternate URLs are not covered. An older host ignores it and calls the filter on every page, so the filter must check `p.Path` itself unless you declare `^0.24` |
| `page_query` | query keys the plugin's `render.page` filter reads (SDK 0.27, declare `^0.27`): at most 16 keys of `[A-Za-z0-9_-]`, 1 to 64 bytes each, no duplicates. The host hands `PageContext.query` the **first value** of each declared key only; a value over 256 bytes is dropped (the key is absent). Keys not declared are never passed |
| `page_path_prefixes` | path prefixes the `render.page` filter is called for and that stay uncached, at most 8 (SDK 0.27, declare `^0.27`). Each starts and ends with `/`, is 2 to 256 bytes and follows the character rules of `page_paths`. `/` and any prefix that equals or covers a core path (`/p/`, `/admin`, `/api/`, `/uploads/`, `/media/`, `/theme/`, `/-/`, the sitemap and robots paths) are refused. `/item/` matches `/item/<x>` and not `/item`. Prefix pages are uncached like exact ones. A 404 under a prefix renders afresh each request and does not call the plugin, unless the plugin declares `page_path_fallback` |
| `page_path_fallback` | boolean (SDK 0.34, declare `^0.34`), default false. Needs at least one `page_path_prefixes` entry. A path under a prefix that resolves to no page renders the base page (the prefix without its trailing slash) when the plugin's `render.page` result sets `path_found`; otherwise it is the site's 404. One plugin per prefix: a second install, update or enable that declares the same prefix is refused. See the `render.page` filter above |
| `emits` | events the plugin publishes (SDK 0.35, declare `^0.35`), at most 16: `[{ "name": "<plugin>.<event>", "schema": {...} }]`. Names are unique and start with the plugin's own name; the schema is a restricted JSON Schema of at most 8 KiB. See [Events](#events-sdk-035) |
| `subscribes` | event names of other plugins the plugin receives (SDK 0.35, declare `^0.35`), at most 16, unique, none of its own. Each needs the export `on_event_<plugin>_<event>`. See [Events](#events-sdk-035) |
| `entity_schema` | the one content type the plugin owns (SDK 0.27, declare `^0.27`): a slug matching `^[a-z]([a-z0-9]\|-[a-z0-9]){0,39}$` (dashes, no underscores, at most 40 bytes). `entities.write.own` or `comments.moderate` requires it, and it requires `entities.write.own`. The built-in types `page`, `post`, `person` and `block` are refused. The package ships `schemas/<slug>.json`, and install is refused without it |
| `entity_fields` | attribute keys the plugin may write on its `entity_schema` (SDK 0.27, declare `^0.27`): at most 16, each `[a-z][a-z0-9_]*`. The entity name and `status` are always writable, nothing else is. Requires `entity_schema` |
| `uses_types` | the content types the plugin reads or renders, each with the fingerprint it was built against (SDK 0.35, declare `^0.35`): at most 16 entries `{ "type": "<slug>", "fingerprint": "4f2a" }`, the type a slug as in `entity_schema`, the fingerprint the four hex digits after `@` in the type's `slug@xxxx` (shown on the type's page and by `hatamoto schema impact`), no type twice. The member is optional. The site reports a type change that affects a plugin that names the type; it never refuses to load the plugin. The fingerprint covers each top-level field's name, type, format, required flag and choices, not titles, defaults, order or settings |
| `request_headers` | extra request header names passed to the plugin's routes, at most 8 (SDK 0.18). `authorization`, `cookie`, `proxy-authorization`, `x-forwarded-for`, `x-real-ip`, `forwarded` and `cf-connecting-ip` are refused by name, and so is any header whose name carries an address (`ip`, `client`, `real`, `for`, `addr`, `forwarded` as a word, such as `true-client-ip` or `fastly-client-ip`), `proxy-*` and the hop-by-hop headers |
| `csp` | `{ "script_src": [], "connect_src": [], "frame_src": [], "img_src": [] }`, each at most 8 entries of `https://host` or `https://*.host` (SDK 0.18; no wildcard in `script_src`, none over a shared suffix such as `*.github.io`, no IP address). The hosts join the public pages' Content-Security-Policy only while the plugin is installed and enabled: `script-src` and `connect-src` change what a page may load; `img-src` and `frame-src` are accepted and shown but change nothing while the base policy allows every https origin there. A community plugin may only list `img_src` (other lists are refused at install). An update that adds a host asks the owner to confirm. Composed in one place (`cspWithExtras` in the render handlers), per response, so enabling or disabling applies at once |
| `render_page` | optional; `{ "full_blocks": true }` sends `render.page` the whole block content (SDK 0.9+; older plugins always get it); `{ "sections": ["promo"] }` also runs it on pages holding those own section types (SDK 0.32) |
| `builder_sources` | data sources for the page builder (at most 8; needs the `builder.data` permission): `[{ "name", "label", "kind": "value"\|"items", "class": "text"\|"url"\|"image", "params": [...] }]` (`class` defaults to `text`; value sources only; `params`, at most 8 typed filters, items sources only, see [Source params](#source-params)); see [builder.data](#builderdata) |
| `funcs` | template functions; see [Templates](#template-functions-partials-and-sections) (at most 64; `^[a-z][a-z0-9_]{0,31}$`) |
| `limits` | see below; all optional |
| `settings_schema` | optional JSON Schema (2020-12); backs `GET/PUT /api/v1/plugins/{name}/settings` and `settings.get` |

## Permissions

A plugin always loads. What it may *do* is decided by the owner. Nothing is granted by default.

- `GET /api/v1/plugins` (owner) lists each plugin with `permissions` (requested), `granted`, `routes`, `cron`, `cookies`, `redirect_paths`, `shares_identity` (only for an access provider that sets it), `funcs` and `data_error` (why its own data is not ready, if so) and `templates_refused` (the sections and partials that are not registered; absent when none). Each entry is a string that carries its reason, and it also lists a template stopped by the output limit. `templates_paused` (templates the range breaker skips for now, each with `kind`, `name` and `until`, an RFC 3339 UTC time; absent when none). The list is filled when an install, an upgrade or an enable finishes, and when a server picks up a CLI install, so no page view is needed first.
- `POST /api/v1/plugins/{name}/grant` (owner) with `{"permissions": ["kv", "db"]}` sets the granted set. The list **replaces** the earlier grant (grant fewer to revoke) and must be a subset of what `plugin.json` requests (`400` otherwise). The response is the plugin's view. Grants live in Postgres (`hatamoto_plugin_grants`) and apply at once; granting `kv` or `db` also prepares the plugin's data (see [Own data](#own-data)).
- A host function called without its grant returns the typed error `{"code":"capability_denied","capability":"<permission>"}` (plus a `message`); the denied operation never reaches the service behind it, and the plugin keeps running. In Go, `guest.CapabilityDenied(err)` returns the permission name.

| Permission | Host functions |
|---|---|
| `entities.read` | `entities.get`, `entities.list`, `entities.translations`, `changeset.entity.suggest`, `changeset.entity.suggestions` |
| `terms.read` | `terms.list`, `terms.get` |
| `menus.read` | `menus.list`, `menus.get` |
| `media.read` | `media.get`, `media.list` |
| `redirects.read` | `redirects.list` |
| removed in 0.17 | `entities.write`, `terms.write`, `menus.write`, `media.write`, `redirects.write`: no longer exist. Use a run and the `changeset.*` functions (no permission needed). A manifest that lists one is refused at load. `entities.write` stays removed; `entities.create\|update\|delete` return under `entities.write.own` (SDK 0.27) |
| `forms.read` | `forms.list`, `forms.submissions`, and delivery of the `form.submitted` and `form.submission.purged` actions and the `form.submit.before` filter (the last two SDK 0.39, declare `^0.39`) |
| `media.private` | `media.sign`, `media.bundle` (SDK 0.34, declare `^0.34`), and `private: true` on `changeset.media.attach` (SDK 0.38, declare `^0.38`). A warning permission. With `media.read` it also lets `media.list` and `media.get` return private items. See [Private media links](#private-media-links-sdk-032) |
| `forms.files.link` | `forms.file_link` (SDK 0.34, declare `^0.34`). A warning permission; the manifest must also ask for `forms.read`, else it is refused at load. See [Links to uploaded form files](#links-to-uploaded-form-files-sdk-032) |
| `access.read` | `access.visitor` fields `level` and `tiers` (SDK 0.34, declare `^0.34`). Not a warning permission. See [Visitor access for other plugins](#visitor-access-for-other-plugins-sdk-032) |
| `access.identity` | `access.visitor` fields `subject` and `email` (SDK 0.34, declare `^0.34`). A warning permission. It works only when the access provider declares `shares_identity`, and calling the function still needs `access.read`. See [Visitor access for other plugins](#visitor-access-for-other-plugins-sdk-032) |
| `comments.read` | `comments.thread`, `comments.counts`, `comments.by_author`, `comments.subtree`, delivery of the `comment.created`, `comment.approved`, `comment.spam`, `comment.updated` and `comment.deleted` actions, and the `comment.check` and `comment.draft` filters (without the grant none of these is registered). With the grant, comment payloads and items also carry a pseudonymous `commenter_key` for each commenter (never the email; see [Visitor and commenter keys](#visitor-and-commenter-keys-sdk-027)). Plugins never create comments; moderation is `comments.moderate`, and `comments.identity` creates commenters, never comments. Not a warning permission. A plugin that asks for it declares `^0.25`; `comments.by_author`, `comments.subtree`, `comment.updated`, `comment.draft` and `commenter_key` need `^0.27` |
| `settings` | `settings.get` (the plugin's own settings) |
| `log` | `log` |
| `mail.send` | `mail.send` |
| `http.fetch` | `http.fetch`, to the hosts in `allowed_hosts` |
| `http.fetch.any` | lets `http.fetch` and `packages.inspect` honour a `*` / `*:port` entry of `allowed_hosts`: **any public web address**. The prompt shows it as a warning, `package.grants` and the install/update audit record it, and an update that newly asks for it (or lists new hosts) needs the owner's confirmation and clears the plugin's grants, like a change of signer. Needs `http.fetch` too |
| `packages.inspect` | `packages.inspect`: download a Hatamoto package from an https URL and report what it is and whether a key signed it. It reaches only the hosts the plugin may reach with `http.fetch` (its `allowed_hosts`, redirects included). The prompt reads "Download and check Hatamoto packages from the web" and lists those hosts as "Web addresses it may call". It installs nothing and is not a warning permission |
| `kv` | `kv.get`, `kv.set`, `kv.delete`, `kv.list` |
| `db` | `db.query`, `db.exec`, and the plugin's migrations |
| `site.scripts` | no host function: the plugin's browser JavaScript runs on your public pages. Needed for `assets/plugin.js` to be linked and for `script-src` tags of a `render.head` filter to be emitted. The prompt shows it as a warning: "Runs its JavaScript on every public page, with full access to the site, including signed-in admins. Without it the plugin's script is not loaded." (an update that newly asks for it, and the plugin's page in the admin, repeat that wording). The warning is deliberately broad. The script has the visitor's page privileges and the admin is sealed against it, with the limits listed in `docs/SECURITY_MODEL.md` (Admin isolation); an update that newly asks for it needs the owner's confirmation and clears the grants. `sections/*.html` and `partials/*.html` that contain scripts are also stopped without it. A plugin that ships a script without the grant shows a note in the admin with a link to grant it |
| `builder.island` | no host function: a widget pack whose `widgets/*/island.js` runs JavaScript on your site's pages. Required in `plugin.json` when the package ships an island; shown as a warning in the prompt; an update that newly asks for it needs the owner's confirmation and clears the grants. Without the grant the widgets render but no island is served |
| `builder.data` | the `builder.data` filter: the plugin answers page-builder data requests for the sources it declares in `builder_sources` (no host function; without the grant the filter is not registered) |
| `entities.filter` | the `entity.before_save` filter: the plugin sees every entity draft as it is saved and may change it or refuse the save (no host function; without the grant the filter is not registered). A plugin that asks for it declares `^0.23` |
| `client.key` | no host function: the plugin sees a pseudonymous `addr_key` and `net_key` for each visitor on its pages and routes, and `area_key` in `comment.check` (SDK 0.27, declare `^0.27`). A warning permission: "Pseudonymous visitor keys." The keys are not the address, but they are stable, so the plugin can recognise a returning visitor and block a network; they are personal data and your privacy notice should say so. An update that newly asks for it needs the owner's confirmation and clears the grants |
| `entities.write.own` | `entities.create`, `entities.update`, `entities.delete` on the one content type declared in `entity_schema`, and only on entries the plugin created (SDK 0.27, declare `^0.27`). A warning permission: entries publish at once, without the owner's review. 60 writes per minute per plugin, burst 20, fixed and not owner-tunable; audit actions `plugin.entity.create`, `plugin.entity.update`, `plugin.entity.delete`. An update that newly asks for it needs the owner's confirmation and clears the grants |
| `comments.moderate` | `comments.mark_dead`, `comments.restore`, `comments.set_rank`, `comments.set_viewer`, only for comments on the plugin's own `entity_schema` (SDK 0.27, declare `^0.27`). A warning permission: it changes what visitors see without the owner's review. It cannot post comments or touch other content types. Same limiter as `entities.write.own` (60 per minute per plugin, burst 20, fixed); audit action `plugin.comment.moderate`. An update that newly asks for it needs the owner's confirmation and clears the grants |
| `comments.identity` | `comments.identity.ensure`, `comments.identity.revoke`, and the `commenter_session` field of a public route response (SDK 0.29, declare `^0.29`). A warning permission: the plugin decides who may comment as which commenter, with no email involved. The manifest must also ask for `comments.read` and declare `entity_schema` (which needs `entities.write.own`), else it is refused at load. Same writes limiter as `entities.write.own` (60 per minute per plugin, burst 20, fixed, one token per call); audit action `plugin.comment.identity` (`ensure`, `link` and `revoke` are the recorded events, in `detail.fn`; the raw account is never logged or audited). An update that newly asks for it needs the owner's confirmation and clears the plugin's grants |
| `data.seal` | `data.seal`, `data.open` (SDK 0.30, declare `^0.30`). Not a warning permission. It has no manifest dependencies. |
| `events.personal` | no host function (SDK 0.35, declare `^0.35`). A warning permission: the plugin receives the `x-personal` properties of the events it subscribes to. Requires `subscribes`; an update that newly asks for it needs confirmation. |
| `answers.rewrite` | no host function (SDK 0.37, declare `^0.37`). Not a warning permission. Registers the `answers.rewrite` filter, and only for the plugin that sets `rewrite_provider`. See [Rewrite provider](#rewrite-provider-sdk-037) |

## Host functions

There is one import, `hm_call` in wasm module `extism:host/user`. It takes a pointer to a JSON request in Extism memory and returns a pointer to a JSON response. The Go guest wraps it as `guest.Call(fn, args, &result)`; another language declares the import with its PDK's host-function support (`extism:host/user`, one `i64` pointer in, one `i64` pointer out) and frees the response.

```json
{ "fn": "kv.get", "args": { "key": "k" } }
```
```json
{ "ok": true,  "result": { "found": false } }
{ "ok": false, "error": { "code": "capability_denied", "capability": "kv", "message": "kv.get needs the \"kv\" permission, which the owner has not granted" } }
```

Error codes: `capability_denied` (the error also has `capability`: the missing permission), `invalid_argument` (bad or unknown argument, validation failure, a conflict), `not_found`, `rate_limited`, `blocked` (refused by policy: http.fetch allowlist or address guard, SQL guard, database privileges), `reentrant`, `timeout`, `unavailable` (the backing service is not configured, or the plugin's database role is missing; also a call to a function removed in 0.17; a plugin treats it as "feature off"), `internal`, `unknown_function`, `phase_denied` (the function is not available in the current run phase, is a run function called outside a run, or is called outside the context it allows, see `access.visitor`) and `not_owned` (a run tried to change an object the owner or another source owns, see [Runs and changesets](#runs-and-changesets); or, for `comments.mark_dead`, `comments.restore` and `comments.set_rank`, a comment that is not on a content type the plugin created). Arguments are strict: an unknown field is `invalid_argument`. Every call has a deadline (at most 15 s and never longer than the hook call that is running), a request is at most 1 MiB and a result at most 2 MiB (ask for less: `limit`/`cursor`). IDs are UUID strings.

| Function | Arguments | Result |
|---|---|---|
| `permissions` (always allowed) | none | `{ "granted": [..], "requested": [..], "mail"?: { "recipients_per_hour": n } }`; `mail` only when `mail.send` is granted (SDK 0.22.1). |
| `entities.get` | `{ "id" }`, `{ "path": "/a/b" }`, or `{ "slug", "parent_id"?, "schema_slug"? }` (`schema_slug` needs `parent_id`; send one selector only) | Entity |
| `entities.list` | `{ "schema_slug"?, "status"?, "search"?, "term"? (`{ "kind", "slug" }`, needs `terms.read`), "limit"? (default 50, max 200; larger is clamped to 200), "cursor"? (the previous `next_cursor`) }` | `{ "items": [Entity], "next_cursor" }` (`next_cursor` is null on the last page) |
| `entities.translations` | `{ "id" }` | `[ { "id", "locale", "status", "path"? } ]` (the entity's translation group, itself included, ordered by locale; `[]` when it has none or is alone) |
| `terms.list` | `{ "kind"?, "search"?, "limit"? }` | `{ "items", "total" }` |
| `terms.get` | `{ "kind", "slug" }` | Term |
| `menus.list` / `menus.get` | `{}` / `{ "slug" }` | menus / menu with items |
| `media.get` / `media.list` | `{ "id" }` / `{ "search"?, "folder"?, "mime_type"?, "limit"?, "offset"? }` | media (id, filename, mime_type, file_size, public_url, width, height, alt_text). Private items (see [Private media links](#private-media-links-sdk-032)) are returned only to a plugin that holds `media.read` and `media.private`, and have no `public_url`; without `media.private` the result is unchanged. Folders are one level (`/Name`, 1 to 60 letters, digits, spaces, hyphens or underscores); `folder` matches ignoring case and a leading slash, and a legacy name that no longer follows the rule can still be filtered on. |
| `redirects.list` | `{ "search"?, "page"?, "per_page"? }` | `{ "items", "total" }` |
| `forms.list` | `{}` | `{ "items": [ { id, name, slug, status, fields } ] }` |
| `forms.submissions` | `{ "form_slug", "limit"?, "offset"? }` | `{ "items": [ { id, status, data, created_at } ], "total" }`. IP address and user agent are never included |
| `forms.file_link` (`sdk.FnFormsFileLink`, SDK 0.32) | `{ "submission_id", "field", "ttl_s" }`: `ttl_s` is a required integer from 60 to 604800 | `{ "url", "expires_at" }`. Needs `forms.files.link`. 60 per minute per plugin |
| `access.visitor` (`sdk.FnAccessVisitor`, SDK 0.32) | `{}` | `{ "level", "tiers", "subject"?, "email"? }`. Needs `access.read`; `subject` and `email` also need `access.identity`. Only on the plugin's own public route or in `render.page`, else `phase_denied`. Fails to public |
| `comments.thread` | `{ "entity_id", "page"?, "include_dead"? }` | `{ "items": [ CommentItem ], "page", "has_more"? }`, with `CommentItem` = `{ id, parent_id?, depth?, author_name, staff?, body_html, commenter_key?, rank?, status?, created_at }` (`commenter_key`, `rank` and `status` since SDK 0.27; `status` is `approved` or `dead`; `rank` and `status` are omitted when zero-valued: an absent `status` means `approved` and an absent `rank` means 0). `include_dead` is honoured only with `comments.moderate`, and then only on the plugin's own content type: its dead comments come with their body and author. Otherwise a dead comment appears as a placeholder (empty `author_name` and `body_html`, `status` `dead`), so replies keep their parent. Approved and dead comments, of a published entity whose comments are shown; an entity that is not public, or whose comments are hidden or off, gives an empty thread, never an error. `page` is clamped. The email, hashes, IP address, user agent and author web address are never included |
| `comments.counts` | `{ "entity_ids": [1 to 100 ids] }` | `{ "counts": { "<id>": n } }`: approved comments per entity, `0` for an entity that is not public or has comments hidden or off. An empty list or more than 100 ids is `invalid_argument` |
| `comments.by_author` (`sdk.FnCommentsByAuthor`, SDK 0.27) | `{ "commenter_key", "page"?, "include_dead"? }` | `CommentThread` of the commenter behind the calling plugin's key: approved comments of public entities, newest first, 50 per page, `has_more`. An unknown key (or another plugin's key) is an empty page, never an error; `commenter_key` is 1 to 128 bytes, else `invalid_argument`. Items carry this plugin's `commenter_key`, `status` and `rank`. Dead comments come only with `include_dead` and `comments.moderate`, only on the plugin's own content type, and then in full; otherwise they are left out (no placeholders in this list). A comment is listed by its own status only: an approved reply under a pending, spam or trash parent is still listed here, although `comments.thread` and `comments.subtree` leave it out (and `comments.subtree` answers `not_found` for it). Needs `comments.read`; read limiter |
| `comments.subtree` (`sdk.FnCommentsSubtree`, SDK 0.27) | `{ "comment_id", "page"?, "include_dead"? }` | `CommentSubtree` = `{ "ancestors": [CommentItem], "items": [CommentItem], "page", "has_more" }`: `ancestors` root first, `items` = the comment, then its replies in path order (also on a rank-ordered type), 200 items per page, next page = `page` + 1. Approved and dead comments as in `comments.thread`: a dead one is a placeholder (empty `author_name` and `body_html`, no `commenter_key`, `status` `dead`) unless `include_dead` with `comments.moderate` on the plugin's own content type; a reply under a comment that is neither approved nor dead is left out. A comment that is unknown, pending, spam or trash, under such an ancestor, or on a non-public entity answers `not_found` "comment not found" (the same for all). Needs `comments.read`; read limiter |
| `entities.create` (`sdk.FnEntitiesCreate`, SDK 0.27) | `EntityWrite` = `{ "name", "slug"?, "locale"?, "attributes", "status"? }` | Entity. `status` is `published` (default) or `draft`. Created in the plugin's `entity_schema` only, with origin `plugin:<name>`. Needs `entities.write.own` |
| `entities.update` (`sdk.FnEntitiesUpdate`, SDK 0.27) | `EntityWrite` = `{ "id", "name"?, "attributes"?, "status"? }` | Entity. Only the keys in `entity_fields`, the name and the status, and only on entries the plugin created in its schema. Needs `entities.write.own` |
| `entities.delete` (`sdk.FnEntitiesDelete`, SDK 0.27) | `{ "id" }` | `{}`. Moves an entry the plugin created in its schema to Trash; afterwards the entry answers `not_found` as before and its slug is free again. An owner restores it or deletes it for good from Site > Trash. Needs `entities.write.own` |
| `comments.mark_dead` (`sdk.FnCommentsMarkDead`, SDK 0.27) | `{ "ids": [1 to 100 ids] }` | `{ "changed": n }`. All or nothing: an unknown id or one on a content type the plugin did not create is `not_owned` and nothing changes. Needs `comments.moderate` |
| `comments.restore` (`sdk.FnCommentsRestore`, SDK 0.27) | `{ "ids": [1 to 100 ids] }` | `{ "changed": n }`. All or nothing: an unknown id or one on a content type the plugin did not create is `not_owned` and nothing changes. Needs `comments.moderate` |
| `comments.set_rank` (`sdk.FnCommentsSetRank`, SDK 0.27) | `{ "items": [ CommentRankItem ] }`, 1 to 200 items of `{ "id", "rank" }` (`rank` is a number) | `{ "changed": n }`. Higher rank sorts first among siblings, at every level (top-level comments and the replies under each comment), when the content type orders by rank; ties and unranked comments (rank 0) are newest first, so rank the replies too if their order matters. Fires no event; each entity's cached page is invalidated at most once per batch and once per 10 seconds. All or nothing, `not_owned` as above. Needs `comments.moderate` |
| `comments.set_viewer` (`sdk.FnCommentsSetViewer`, SDK 0.27) | `{ "commenter_key", "show_dead" }` | `{}`. Stores the show-dead flag for that commenter; it affects only the plugin's own content type and takes effect within 30 seconds. `show_dead` false clears the flag. Needs `comments.moderate` |
| `comments.identity.ensure` (`sdk.FnCommentsIdentityEnsure`, SDK 0.29) | `{ "account" }`: 1 to 128 bytes of text without control characters, an id that is stable in the plugin (for example `u_42`) | `{ "commenter_key" }`. Idempotent: the same account always gives the same commenter and key; the first call creates a commenter with no email. The key is this plugin's `commenter_key` for it. A fresh key may take up to about 2 seconds to resolve in `comments.by_author` and `comments.set_viewer` (an unknown key is an empty page or ignored until then). Needs `comments.identity`; writes limiter |
| `comments.identity.revoke` (`sdk.FnCommentsIdentityRevoke`, SDK 0.29) | `{ "account" }` | `{ "revoked" }`. Signs the account's commenter out in every browser; it signs in again with `commenter_session`. An account the plugin has no commenter for gives `false`. Needs `comments.identity`; writes limiter |
| `data.seal` (`sdk.FnDataSeal`, SDK 0.30) | `{ "plaintext", "context" }`: `plaintext` is 1 to 65536 bytes of UTF-8 text (`sdk.MaxSealPlaintextBytes`; encode binary as base64 first), `context` is 1 to 128 bytes of text without control characters (`sdk.MaxSealContextBytes`, `sdk.ValidSealContext`) | `{ "sealed" }`: opaque text, store it as is. Needs `data.seal` |
| `data.open` (`sdk.FnDataOpen`, SDK 0.30) | `{ "sealed", "context" }` | `{ "plaintext" }`. Needs `data.seal` |
| `events.emit` (`sdk.FnEventsEmit`, SDK 0.35) | `{ "name", "payload", "key"? }`: `name` is declared in `emits`, `payload` matches its schema and is at most 32 KiB, `key` at most 120 bytes | `{ "stored" }`: `true` when accepted for this call, `false` for a name and `key` repeated within the call; a key stored by an earlier call is dropped silently after the call. No permission. Held until the hook call succeeds; `phase_denied` in runs. See [Events](#events-sdk-035) |
| `settings.get` | `{}` | the plugin's own settings object, schema defaults merged in (write-only values included: they are the plugin's own secrets; one that cannot be read is left out) |
| `log` | `{ "level": "debug|info|warn|error", "message" }` | `{}`. At most 10 lines/s (burst 20), then `rate_limited`; messages are cut at 4 KiB |
| `mail.send` | `{ "to": [1..10 plain addresses], "subject", "text"?, "html"?, "headers"?: { "List-Unsubscribe"?, "List-Unsubscribe-Post"? }, "private"?: bool }` (`sdk.MailSendArgs`) | `{ "sent": n }`. `private` (SDK 0.36) is optional: true keeps the body out of the site's email log and masks the recipients there; the entry still shows the time, the plugin, the status and the subject, so keep personal data out of the subject. Without `private`, the log keeps the body with links that look like tokens replaced by `[hidden link]`; such an entry cannot be resent. The mail itself is sent unchanged. An older host refuses the member, so a plugin that sends it declares `^0.36`. `headers` (SDK 0.32) is optional; without it the mail is sent as before. `List-Unsubscribe` is 1 to 4 comma-separated `<https://...>` or `<mailto:...>` URIs, at most 900 bytes (http is refused). `List-Unsubscribe-Post` is exactly `List-Unsubscribe=One-Click` and only valid with an https `List-Unsubscribe` URI (RFC 8058). Names are case-insensitive; any other name, a duplicate or a bad value is `invalid_argument` and takes no quota. An older host refuses the `headers` member, so a plugin that sends it declares `^0.32`. Goes through the site's mail service and From identity; owner-set recipients per hour (default 360, which is 6 a minute; 1 to 3600, set by the owner on the plugin Permissions tab; burst clamp(N/36, 10, 100), so a very low quota still allows a short burst of up to 10; one token per recipient), then `rate_limited` "mail quota (N recipients per hour) reached"; `unavailable` when mail is not configured. The plugin cannot change the limit |
| `http.fetch` | `{ "method"?, "url", "headers"?, "body"? or "body_b64"?, "timeout_ms"? }` | `{ "status", "headers", "body" or "body_b64", "truncated"? }`. At most 600 requests per plugin per minute (`HATAMOTO_PLUGIN_FETCH_PER_MINUTE`, burst 60), then `rate_limited`. `truncated` means the body was cut at 1 MiB: treat it as an error, ask for less (the Search Console plugin sends `prettyPrint=false` and pages of 1,000 rows) |
| `packages.inspect` | `{ "url", "signer_key"? }` | `{ "kind", "name", "version", "sha256", "size", "signer_key_id", "signature_ok", "sdk"?, "permissions"?, "allowed_hosts"?, "description"?, "problems" }`. Spends one token of the plugin's `http.fetch` rate limit; see **packages.inspect** below |
| `kv.get` | `{ "key" }` | `{ "found": bool, "value"? }` |
| `kv.set` | `{ "key", "value" (any JSON, at most 256 KiB), "ttl_seconds"? }` | `{}` |
| `kv.delete` / `kv.list` | `{ "key" }` / `{ "prefix"?, "limit"? (100, max 1000) }` | `{}` / `{ "keys": [..] }` |
| `db.query` | `{ "sql", "args"? }` | `{ "columns", "rows": [[..]], "truncated"? }` (at most 1,000 rows and 1 MiB) |
| `db.exec` | `{ "sql", "args"? }` | `{ "rows_affected" }` |

**0.27 functions.** The nine functions above marked SDK 0.27 (`entities.create`, `entities.update`, `entities.delete`, `comments.mark_dead`, `comments.restore`, `comments.set_rank`, `comments.set_viewer`, `comments.by_author`, `comments.subtree`) are part of the contract now. `entities.create`, `entities.update` and `entities.delete` are implemented (see [Entity writes by a plugin](#entity-writes-by-a-plugin-entitieswriteown)); the four moderation functions `comments.mark_dead`, `comments.restore`, `comments.set_rank` and `comments.set_viewer` are implemented (see [Comment moderation](#comment-moderation-sdk-027)); `comments.by_author` and `comments.subtree` are implemented too; without the grant the usual `capability_denied` comes first. The write functions share one limiter: 60 calls per minute per plugin, burst 20, then `rate_limited`; `comments.by_author` and `comments.subtree` share one read limiter: 1,800 calls per minute per plugin, burst 60, then `rate_limited`; the audit actions are `plugin.entity.create`, `plugin.entity.update`, `plugin.entity.delete` and `plugin.comment.moderate`. The usual error codes apply (`rate_limited`, `capability_denied`, `not_owned`, `invalid_argument`, `not_found`, `unavailable`). A plugin never creates comments. `comments.identity.ensure` and `comments.identity.revoke` (SDK 0.29, see [Commenter sign-in by a plugin](#commenter-sign-in-by-a-plugin-sdk-029)) share the writes limiter and create commenters, never comments.

### Entity writes by a plugin (`entities.write.own`)

With `entities.write.own` and a manifest `entity_schema`, a plugin creates, edits and deletes entries of that one content type with `entities.create`, `entities.update` and `entities.delete` (SDK 0.27). The entries go through the same entity service as the admin: schema validation, HTML sanitising, slug rules, link index and events all apply. Nothing is held for review: a created entry is **published at once** unless the plugin asks for `draft`.

- **One content type.** `entity_schema` names it and the package ships `schemas/<slug>.json`. Ownership is checked on every call against the plugin that installed the type, never trusted from the manifest alone: a plugin loaded from `HATAMOTO_PLUGIN_DIR` (never installed) can write only a type that an installed package of the same name created. A built-in type, an owner-made type or another plugin's type answers `not_owned` and writes nothing.
- **Own entries only.** An entry created by a plugin has origin `plugin:<name>`. `entities.update` and `entities.delete` refuse (`not_owned`) an entry the owner or another source made; an unknown id is `not_found`. The message names neither the content type nor the origin. The owner keeps the last word on publishing: a plugin may set `published` only on an entry that has never been published. A plugin cannot republish an entry that was published and then unpublished (the owner or the plugin unpublished it): only the owner can publish it again, and an update that asks for `published` is `invalid_argument` ("only the owner can republish this entry"). It cannot update or delete an archived or scheduled entry either (`invalid_argument`). It can still delete its own unpublished drafts and create new entries, so this is not a takedown guarantee: against a misbehaving plugin the owner revokes `entities.write.own` or uninstalls it. An owner's body or SEO edit takes the entry over under the ownership rule below; a rename or an edit of other fields does not, and a later plugin update may overwrite it. Uninstalling the plugin and keeping its content hands the entries in the plugin's own content types to the owner (their `updated_at` is not changed), so a later package with the same name cannot change them; entries a changeset imported into other types keep their origin.
- **Writable.** `name`, the attribute keys listed in `entity_fields` (create and update) and `status`: `published` (the create default) or `draft`. `slug` and `locale` are set at create only (without a slug one is derived from the name, a taken slug gets a numeric suffix; the locale defaults as for the admin). An update merges `attributes` into the stored ones at the top level, and a `null` value removes the key; author, parent, publish date and origin cannot be set. Any other attribute key, or a status other than `published` or `draft`, is `invalid_argument`, and so is an update that sets nothing or a blank `name`.
- **Size.** At most 64 KiB per string, 4,096 strings (map keys included) and 256 KiB of attributes per call, else `invalid_argument`.
- **Delete** moves the entry to Trash: to the plugin it is gone (`not_found`, its slug is free again), and its comments stay until an owner deletes it for good from Site > Trash. An entry that has child entries cannot be deleted (`invalid_argument`).
- **Rate limit.** One limiter per plugin shared by the three functions and the comment moderation functions: 60 writes per minute, burst 20, not owner-tunable; over it `rate_limited` ("entities.create: 60 per minute"). A call refused for its arguments or its grant spends no token; one the service refuses (`not_owned`) does.
- **Audit.** Each successful write adds one row to the audit log: `plugin.entity.create`, `plugin.entity.update` or `plugin.entity.delete`, actor `plugin:<name>` (kind `plugin`), target the entry id, detail with the plugin, the content type and the name (create, delete) or the changed fields (update). The row is written in the same transaction as the write, so a registered audit sink that refuses it refuses the write; a call that is cancelled or times out before the commit rolls back and stores nothing (no audit row, no events), and once the commit has happened the reload and events still run. Refusals write no row, and a plugin write adds no `entity.*` row.
- **Hooks and events.** No `entity.before_save` filter runs and no visitor's session applies to the write. A create emits `entity.created` and, when published, `entity.published`; an update emits `entity.updated` (or `entity.published` when it takes a draft live); a delete emits `entity.deleted`. A plugin that reacts to those actions in the same plugin can write again; the limiter bounds the loop.
- **Updates.** An update of the plugin that changes `entity_schema`, or adds keys to `entity_fields`, needs the owner's confirmation and clears the plugin's grants, like any widened access. Removing keys or the permission never asks. Fields an update adds to the content type (see the note at the top) are writable only once they are listed in `entity_fields`.
- **Uninstall.** Uninstalling with "remove content types" deletes the type and its entries, as for any package that ships a schema.

**Page-cache cost.** Every rendered page carries the any-entity tag, so each write drops every cached page and all sitemaps at once (the entity hook; a published create fires two events and so two drops). The hook's drop is by tag, not a flush of the whole cache: an in-flight store that carries no entity tag is unaffected. On top of that the content-change poller adds full purges, coalesced: the first change after a quiet period purges at once, then at most one per gap while writes keep coming, plus one trailing purge. The gap is 15 s in production (poll every 3 s) and 5 s in development, so the sustained limit of 60 writes a minute costs at most 60 / 15 + 2 = 6 poller purges a minute in production. A published page stays cold only until its next render. Keep votes, scores, ranks and counters in the plugin's own database (`db`), never in entity attributes: every entity update purges the page cache, a `db` write does not. `TestPluginEntityWriteCacheCost` pins these numbers.

### Comment moderation (SDK 0.27)

`comments.mark_dead`, `comments.restore`, `comments.set_rank` and `comments.set_viewer` need `comments.moderate` and act only on comments of the plugin's own `entity_schema`. Ownership is the content type's creator, the plugin that installed it, and is checked on every call: a plugin that names a type another plugin created gets `not_owned`. A plugin loaded only from the development directory (`HATAMOTO_PLUGIN_DIR`) owns no content type, because that load does not install its types, so every moderation call answers `not_owned` until the same plugin has been installed once.

- **Limits.** 1 to 100 ids per `mark_dead` or `restore`, 1 to 200 items per `set_rank`; more or fewer is `invalid_argument`. The batch is all or nothing: one unknown or foreign id gives `not_owned` and changes nothing.
- **Rate.** 60 calls per minute per plugin, burst 20, shared with `entities.write.own`, one token per call whatever the batch size, then `rate_limited`.
- **Audit.** Each successful call writes the audit action `plugin.comment.moderate`.
- **Dead.** A dead comment stays in its thread as a placeholder, its replies stay, and it is excluded from comment counts. It is never purged. Only approved comments can be marked dead, so a held (pending) comment stays in the moderation queue; others are skipped and not counted in `changed`. `restore` makes a dead comment approved again. Visitors see the placeholder; the author sees their own text, and a visitor the plugin flagged with `set_viewer` sees every dead comment of that content type. The same applies to `comments.thread` with `include_dead`.
- **Events.** `mark_dead` and `restore` fire `comment.updated` for each changed comment, also to the plugin that made the call. `set_rank` fires nothing.
- **Caches.** A `set_viewer` change takes effect within 30 seconds.

### Commenter sign-in by a plugin (SDK 0.29)

A plugin that holds `comments.identity` can sign visitors in as commenters without an email. The plugin keeps its own accounts (a login form on its own route, its own password check) and tells core who the visitor is. Core stores no password, has no login page for this and never hashes one: the plugin hashes and checks passwords itself. A commenter made this way has no email address; it is tied to the plugin and the account id the plugin chose (for example `u_42`), so two plugins never share a commenter.

`comments.identity.ensure` makes the commenter for an account and returns its `commenter_key`; `comments.identity.revoke` signs it out everywhere. To sign a browser in or out, a route response of the plugin carries `commenter_session`:

```json
{ "status": 200, "body": "{}", "commenter_session": { "account": "u_42" } }
{ "status": 200, "body": "{}", "commenter_session": { "account": "u_42", "link": true, "max_age": 86400 } }
{ "status": 200, "body": "{}", "commenter_session": { "sign_out": true } }
```

- **Shapes.** `{account}` signs this browser in as that account's commenter, creating the commenter when it does not exist. `{account, link: true}` first links the browser's current commenter to the account (see below). `{sign_out: true}` stands alone and clears the commenter cookie on this browser. `max_age` (seconds, not negative, only with an account) shortens the cookie; it is never longer than the site's `device_cookie_days`. A bad shape (an empty or over-long account, control characters, `sign_out` with another field, a negative `max_age`) is refused.
- **Where it is honoured.** Only on the response of a non-GET, non-HEAD **public** route of a plugin holding `comments.identity`, and only for a same-origin request: `Sec-Fetch-Site: same-origin` and, when an `Origin` header is sent, an origin equal to the site's host. A cross-origin request is answered `403`. A GET or HEAD, an admin route, a plugin without the grant and a bad shape are answered `502`; `503` when the site cannot issue commenter cookies. The refusal body is a plain `plugin error`, and the host drops every header and `set_cookies` entry of that response, so a refused response sets nothing.
- **The cookie.** The host builds the `hm_c` commenter cookie itself (`HttpOnly`, `SameSite=Lax`, `Secure` on HTTPS), with the lifetime of the site's `device_cookie_days` capped by `max_age`. The plugin never sees or sets it, and cannot read it on later requests. The response is sent `Cache-Control: no-store`. Revoking the plugin's grant does not invalidate cookies already issued: they stay valid until they expire or the commenter is signed out in Admin > Settings > Comments > Commenters (Sign out all devices, or Block). Removing the plugin does: it detaches all the plugin's commenters and ends every sign-in of each, including linked email members on all their devices. A reinstall, or another package with the same name, starts with new, empty commenters and inherits none; their comments stay, attributed to the old commenters.
- **Link.** `link: true` binds the browser's current commenter to the account only when that commenter belongs to no plugin account yet and the account has no commenter yet; the commenter then keeps its trust level and comments. In every other case `link` is ignored and the browser is signed in as the account's own commenter (created when missing). Two browsers linking at once cannot bind the same account twice. Send `link: true` only from an explicit "connect this account" action by the signed-in user, never on a routine signup or login: on a shared browser the current commenter may be someone else's, and linking would join it to the account.
- **Posting.** On a content type with a sign-in policy, a signed-in plugin commenter posts without an email: no confirmation or reply mail is sent and no email-domain check applies. Blocks, spam checks, trust, slow mode and captcha work as for any commenter, keyed on the commenter. Replies to such a comment send no mail to the commenter.
- **Data.** Export and Erase by commenter in the admin work for these commenters. Erasing removes core's records only; the plugin's own account data is the plugin author's to delete.

A **Term** may carry an optional `seo` object, `{ "meta_title", "meta_description", "canonical_url", "og_image", "no_index" }` (every member optional, the whole object left out when nothing is saved): the search appearance an owner set on the term's edit page. It is an additive field of `terms.get` and `terms.list` results and is read-only through the host API, the REST term routes and MCP; edit it on the term's admin page (`changeset.term.upsert` does not set it).

Menu items: `link_type` is `entity`, `custom`, `external`, `archive` or `none`. A `none` item has no link and is shown as plain text, for example a heading above a group of links (existing `#` items were migrated to it). Menu items are staged with `changeset.menu.upsert`, whose items carry a `label` and a `url` or `entity_key`; `menus.get` returns the item types. An item of another type saved without its target also renders as plain text. Every item carries an `attrs` object, `{}` when empty, with `style`, `color`, `badge` and `icon` (ids of presets the active theme declares; an id the theme does not know is kept and not shown), `show_on` (`desktop` or `mobile`; empty means all devices), `id`, `title`, `aria_label` and `rel` (a list of `nofollow`, `sponsored`, `ugc`, `me`). `css_classes` is at most 200 characters; it must not contain control characters, quotes, backticks or angle brackets.

**`render.site_graph` and `render.head` can run more than once per render** (a page with a paged builder loop builds its head twice). A page served from the cache does not run them at all, so keep the filter free of side effects (no `kv` counters or outbound pings).

**Cached pages and plugin data.** What a plugin renders into a public page (template funcs, `render.head`, `render.site_graph` and `render.page` output) is cached with the page for `HATAMOTO_PAGE_CACHE_TTL` (default 5 minutes, up to 24 hours), including values a func reads with `kv.get` or `db.query`. A plugin cannot purge the page cache (there is no `cache.invalidate` host function): new `kv`/`db` data reaches cached pages when the TTL expires or when anything else clears the cache (an entity write, a publish of a changeset, a settings save, a menu or theme change). See [Page cache](THEMES.md#page-cache). A `render.page` plugin that declares `page_paths`, `page_path_prefixes` or `render_page.sections` makes only those pages uncached (for sections: pages holding a declared type); while a `render.page` plugin that declares none of them is loaded, no page is cached.

**`page_sections` is derived.** `entities.get`/`entities.list` and the `entity.before_save` input carry `attributes.page_sections` computed from `attributes.page_doc` at read time (the same list the public JSON shows), and the key is absent for a builder-only page. The stored key is a frozen legacy mirror that is never read here. A write that sends back the derived `page_sections` unchanged is accepted as a no-op; one that changes it on a page that has a `page_doc` is refused (`page_sections_removed`), and a `before_save` edit to it is discarded with a warning: change `page_doc` instead.

**Entity writes** happen only when the owner publishes a changeset, through the same service as the admin API: schema validation, HTML sanitising, slug rules and events all apply. A plugin writes directly only through `entities.write.own` (SDK 0.27, its own content type: see [Entity writes by a plugin](#entity-writes-by-a-plugin-entitieswriteown)); otherwise it does not write directly, so the old re-entrancy guard for plugin writes is gone and `reentrant` is no longer returned (the code stays in the list for older plugins). Reads are never guarded. `entity.before_save` filters are not run on changeset content (see [Runs and changesets](#runs-and-changesets)).

**Entity trees (SDK 0.10).** An Entity is `{ id, schema_slug, slug, locale, name, status, version, parent_id?, path?, url?, attributes, published_at?, updated_at, terms? }`. `parent_id` is the parent entity (absent for a root); `path` is the canonical public path the site serves it at (`/services/seo/local`, from the schema's URL pattern and the parent chain); `url` is `path` behind the public origin when `PUBLIC_BASE_URL` (or the owner's site address) is set, otherwise the path alone. A changeset entity upsert takes `parent_key` (the entity service applies the rules of the admin and REST API when the changeset is published): the parent must exist, the move may not make the entity its own ancestor, and the chain may not be deeper than a URL can express (8 levels); a refused parent is `invalid_argument`. Slugs are unique per schema and locale, not among all siblings (a page and a post can share a slug at the root), so `entities.get` with `{ "slug", "parent_id", "schema_slug" }` can match one row per locale. It returns the site-language row when there is one (`"parent_id": null` means a root row), otherwise the one other-locale row, and it finds drafts; when no site-language row exists and two other-locale rows match, it is `invalid_argument` (no row is guessed). There is no `locale` selector for slugs: reach another locale's row by `id` (from `entities.list`, the entity payloads or `entities.translations`), or by its locale-prefixed `path`, never by slug. Without `schema_slug`, rows of several schemas sharing the slug give `invalid_argument` instead of a guess, so always send it when you act on what you find; `schema_slug` without `parent_id`, or mixing `id`/`path`/`slug`, is `invalid_argument`; a bare `{ "slug" }` returns the site-language row first, then a root row before a nested one, then the oldest. `{ "path": "/a/b" }` resolves a URL with the router the public site uses, so it finds exactly what a visitor would get (published entities only; a trailing slash is ignored; redirects are not followed). For a plugin whose `sdk` range requires 0.15 or later, on a multi-locale site a locale-prefixed path such as `/xx/a/b` is read in that locale, as the public site does, and a path of a hidden locale is `not_found`; an unprefixed path is read as before. A plugin built for `^0.14` or older gets no prefix handling and resolves paths exactly as before 0.15. Any other path is `not_found`.

**Translations (SDK 0.15).** An Entity carries `translation_group`, the id its translations share; it is absent when the entity has none or the host has no translation groups (a missing field always means the entity is ungrouped; a failed lookup in `entities.get` or `entities.list` returns `internal`). `entities.translations` with `{ "id" }` returns the members of that entity's group, the entity included, ordered by locale, each as `{ id, locale, status, path? }` (`path` is the canonical public path, absent when the host cannot compute paths). A group of one entity counts as no group: the result is `[]`. The host does not copy or inherit fields between translations: a plugin that wants inheritance reads the source with `entities.get`, and stages the copy with `changeset.entity.upsert`.

**Terms (SDK 0.20).** For a plugin whose `sdk` range requires 0.20 or later and that holds `terms.read`, an Entity carries `terms`: `[{ kind, slug, name }]`, ordered by kind, then name. An entity with no terms has `"terms": []`; every other plugin gets no `terms` key, so plugins built for `^0.19` or older, and plugins without `terms.read`, see the same result as before. A failed lookup returns `internal`, never a missing key. `entities.list` takes `term: { "kind", "slug" }` and keeps only entities carrying exactly that term (not entities that carry one of its child terms). It needs `terms.read` (`capability_denied` without it, whatever the `sdk` range); a term that does not exist gives `{ "items": [], "next_cursor": null }`, and a malformed `kind` is `invalid_argument`. The terms of a page are read with one batched query. In a run's fetch phase the terms and the filter are available as well, on public entities only (the visitor rule applies before terms are loaded); `terms.list` and `terms.get` stay transform-phase functions. `EntityEvent` and the `entity.*` event payloads do not carry terms: read them with `entities.get`.

**http.fetch** and **packages.inspect** are the only server-side network a plugin has, and both are limited to the same `allowed_hosts` list (markup and CSS it ships can still make visitors' browsers load resources from other hosts; see `docs/SECURITY_MODEL.md`). In order: the URL host and port must match `allowed_hosts` (`blocked` otherwise; `http` and `https` only, no credentials in the URL, methods GET/HEAD/POST/PUT/PATCH/DELETE); the host is **resolved by the host** and every answer must be a public address: loopback, private (10/8, 172.16/12, 192.168/16, fc00::/7), link-local (169.254/16 including cloud metadata, fe80::/10), CGNAT, multicast, unspecified, documentation and reserved ranges, and IPv4-in-IPv6 forms (mapped, NAT64, 6to4) are refused, and one bad answer refuses the host; the connection is then made to the checked IP, never to the name again, so DNS cannot rebind between check and connect; every redirect hop (at most 5) repeats all of this. Request body at most 1 MiB, response at most 1 MiB (`truncated`), 10 s by default and 30 s at most. Redirects are followed (at most 5 hops, each re-checked as above); cookies and proxies from the environment are off; `Set-Cookie` and other response headers outside a short allowlist are not passed back.

**packages.inspect** (SDK 0.21) downloads one package and returns a verdict; it needs the `packages.inspect` permission. It reaches only the hosts `http.fetch` may reach: the URL host must match the manifest's `allowed_hosts` (a `*` entry counts only with the `http.fetch.any` grant, and during the fetch phase of a run only the hosts the owner confirmed for that run count), and so must the host of every redirect hop; a host outside the list is `blocked`, as for `http.fetch`. A package on a GitHub release therefore needs `github.com` and the host GitHub redirects release downloads to, currently `release-assets.githubusercontent.com` (older links used `objects.githubusercontent.com`), in `allowed_hosts`. `url` must be `https` (`invalid_argument` if it is another scheme or empty, or longer than 2,048 bytes). Credentials in the URL, a port other than 443 or a missing host are `blocked`. The host resolves the name itself and refuses non-public addresses and every redirect hop that is not https on port 443 (`blocked`), exactly like `http.fetch`. The host runs at most two inspections at once (`rate_limited` "busy" while both are taken); a call that gets a slot then spends one token of the plugin's `http.fetch` rate limit (`rate_limited`). The whole call is subject to the 15 s host call ceiling (`timeout`). The archive is read up to 64 MiB; a longer body stops the read and is reported as a problem. `signer_key` is the base64 ed25519 public key the package is expected to be signed by; without it the signature is not accepted. The result is never an error for a bad package: an unreachable URL, a non-2xx answer ("download answered 404"), an oversized or corrupt archive, an unsigned package, a signature by another key (the problem names the package's own signer id, also returned as `signer_key_id`) or a changed file all give `signature_ok: false` and one or more strings in `problems` (never null). `kind`, `name`, `version`, `sdk`, `permissions`, `allowed_hosts` and `description` come from the package manifest and are filled only when the archive parsed; `kind` is `plugin`, `theme` or `kit` (a kit is applied with `hatamoto kit apply`, never installed). A language pack parses but is not reported: `kind`, `name` and `version` are empty, `signature_ok` is false and `problems` holds one string. There is no `title`. `sha256` and `size` describe the archive. The package body, or any part of it, is never returned or logged, and nothing is installed.

**Registry helper (SDK 0.21).** The package `hatamoto.dev/sdk/registry` has the types of a registry index (`Index`, `Entry`, `Revocation`) and `registry.SignIndex(index, privateKey)`, which signs an index JSON document into the same signed envelope the server verifies, byte for byte the same as the server's own signer, plus `registry.KeyID(publicKey)`. It uses the standard library only, so a plugin can import it. `Index.Revoked`, `Revocation` and `Entry.SignerKey` are enforced for the developer index only: a revocation there disables (does not delete) the installed developer package on the next read of that index, which happens about every 6 hours while a developer package is installed. The first-party registry ignores them.

### Access provider (SDK 0.31)

An entry can require an access level of its readers: `members` or `paid` (the level names core knows), or a list of tier slugs. A plugin that decides who may read such an entry is the site's **access provider**. It marks itself in `plugin.json` with `"access_provider": true`. There is one per site: installing or enabling a second one is refused. Without a provider, a gated entry is served as its teaser to everyone.

The filter `access.check` (Go `sdk.AccessCheck`, guest export `filter_access_check`, value `sdk.AccessCheckValue`) asks the provider about one visitor and one entry.

- In: `cookies` (the provider's own declared cookies the request carries, by manifest name, for example `s`; the browser name is `hmp_<plugin>_s`), `entity` (an `EntityRef`) and `required` (`{level, tiers}`; `tiers` only for the `tiers` level).
- Out: `granted` (boolean; the only input the host uses) and `level` (optional, for display only).

Rules the host enforces:

- It fails closed. An error, a timeout, a trap, a malformed answer, a busy plugin, an open breaker, a missing grant, no provider or an entry whose access value is not understood all serve the teaser, never the body. This is the exception to [fail open](#failure-handling-fail-open) that every other filter follows.
- The timeout is 1000 ms, set with `limits.hook_timeouts_ms["access.check"]`; the host caps the whole call at 1000 ms.
- It is called once per gated entry rendered in full, for a request that carries the provider's session cookie. It is never called for listings, feeds, cards, search or other pages that only show the teaser.
- The provider's cookie `s` (browser name `hmp_<plugin>_s`) is the session cookie. A request that carries it is rendered for that visitor alone: the response is private and not stored in the page cache. Every other request, including one that carries only another declared cookie such as a referral marker, gets the teaser with `Cache-Control: private, no-cache` and `Vary: Cookie`, and the teaser is not stored in the page cache, so a visitor who joins sees the full entry on the next load.
- A cookie must be declared in the manifest to reach the provider.

**Gate section.** A visitor who is not granted sees the entry's teaser and, at the cut, a section of type `<plugin>_gate` (template `section-<plugin>_gate`, file `sections/<plugin>_gate.html`). The active theme's definition of that section wins over the plugin's; with none, only the teaser shows. See [Gated entries and the cut](THEMES.md#gated-entries-and-the-cut).

**Editor options.** The post editor lists the provider's levels through the `builder.data` source `access_options` (`ext.<plugin>.access_options`). Each item has a level (`members`, `paid` or `tiers`), a tier slug for a tier item, and a label. Items with an unknown level, a bad slug or no label are dropped, and an unanswered source leaves the editor with Public only. This is a core convention, not part of the filter contract.

**Teasers for other plugins.** `entities.get` and `entities.list` return the teaser of a gated entry (the part before the cut, or the excerpt or first words, and the other body attributes removed; for a short entry with no cut and no excerpt the teaser is empty) to every plugin except the access provider. A plugin that did not declare `access_provider` and used to read these bodies now reads the teaser.

The entity DTO of a gated entry then carries `"body_withheld": true`, so the plugin can tell that `attributes` hold the teaser. The key is absent on every other entry, and a public entry keeps its bytes. A plugin must not write that teaser back. The host refuses a write that sets `content`, `body`, `page_doc` or `page_sections` on a gated entry, from every plugin except the access provider, with `invalid_argument`. This covers `entities.update`, and `changeset.entity.upsert` for an entry whose source key already maps to a gated entry or that is a `translation_of` one, since a translation inherits the source's access. Other attributes of a gated entry stay writable. Staff and the provider are unaffected.

SDK 0.31.0 defines the field and the filter and Hatamoto implements them from v1.5.1; declare `"sdk": "^0.31"`, because an older host refuses the unknown field.

**Visitor filter (SDK 0.32).** The filter `access.visitor` (Go `sdk.AccessVisitor`, guest export `filter_access_visitor`, value `sdk.AccessVisitorValue`) lets the provider describe the current visitor to other plugins, which reach it through the host function `access.visitor` (see [Visitor access for other plugins](#visitor-access-for-other-plugins-sdk-032)).

- In: `cookies`, the provider's declared cookies the request carries, by manifest name. No other cookie reaches the provider.
- Out: `level` (`public`, `members` or `paid`), `tiers` (the tier slugs the visitor holds), and `subject` and `email` (read only when the manifest sets `shares_identity`).
- The host sanitizes the answer. An unknown level is `public`. Tier slugs follow the tier slug rule, are deduplicated, and a level name is dropped. More than 32 tiers make the whole answer `public`. A `public` answer carries no tiers. A `subject` is 1 to 256 bytes with no control characters; otherwise both `subject` and `email` are dropped. An `email` is at most 254 bytes and one bare address; otherwise only it is dropped.
- The timeout is 1000 ms, set with `limits.hook_timeouts_ms["access.visitor"]`; the host caps the call at 1000 ms. An error, a timeout, a trap, a malformed answer, a busy plugin or an open breaker is `public`.
- The provider is asked only when its `sdk` range admits `0.32.0` and the request carries its session cookie `s`. A provider that calls `access.visitor` itself gets `public` without a call.

**Gate filter (SDK 0.33).** The filter `access.gate` (Go `sdk.AccessGate`, guest export `filter_access_gate`, value `sdk.AccessGateValue`, plans `sdk.GatePlan`) lets the provider hand the gate section the plans a visitor can choose from, so a theme can draw a plan picker.

- In: `cookies` (the provider's declared cookies the request carries, by manifest name; empty for an anonymous visitor), `entity` and `required`.
- Out: `plans`, `viewer_plan`, `signed_in`, `checkout_action` and `signup_action`. A plan has `id`, `name`, `summary`, `free`, `currency`, `monthly`, `yearly`, `trial_days`, `features` and `recommended`. Prices are integer minor units of the currency, `nil` when the plan is not offered at that interval.
- It is called once per gated entry page whose visitor is not granted, with or without a session cookie. When the request carries none of the provider's cookies (an anonymous visitor), core keeps the answer, or its failure, for 15 seconds per entity and requirement (at most 512 are kept), so the provider is asked about an anonymous view at most about once per 15 seconds. An answer for a request with cookies is never kept. It is never called for granted readers, listings, feeds, search or media.
- The host sanitizes the answer, and one broken rule drops the whole of it. There must be 1 to `MaxGatePlans` (8) plans. A plan `id` follows the tier slug rule and is unique. `name` is 1 to `MaxGatePlanNameBytes` (80) bytes, `summary` at most `MaxGateSummaryBytes` (160) bytes and may be empty, and both are valid UTF-8 with no control characters and none of these: the bidi controls U+202A to U+202E and U+2066 to U+2069, the marks U+200E, U+200F and U+061C, the zero-width space U+200B, the word joiner and invisible operators U+2060 to U+2064, the deprecated controls U+206A to U+206F, the interlinear annotation marks U+FFF9 to U+FFFB, the Mongolian vowel separator U+180E, the byte-order mark U+FEFF, and the line and paragraph separators U+2028 and U+2029 (ZWNJ, ZWJ, soft hyphen and tag characters are allowed). At most `MaxGatePlanFeatures` (12) features, each 1 to `MaxGateFeatureBytes` (160) bytes on the same text rule. `trial_days` is 0 to `MaxGateTrialDays` (365). A free plan has no prices, no currency and no trial. Any other plan has at least one price, each 0 to `MaxGatePrice` (100,000,000) minor units, and a currency of three letters, upper-cased by the host. At most one plan is `recommended`. `checkout_action` and `signup_action` are empty or a path under `/p/<plugin>/` of at most `MaxGateActionBytes` (512) bytes, with no scheme, host, fragment, `..`, backslash, space or control character. A `viewer_plan` that names no listed plan is cleared and the rest of the answer stays.
- The timeout is 1000 ms, set with `limits.hook_timeouts_ms["access.gate"]`; the host caps the call at 1000 ms. An error, a timeout, a trap, a refused answer, a busy plugin or an open breaker is fail open: the gate section renders as it did before.
- The provider is asked only when its `sdk` range admits `0.33.0`, so declare `^0.33`. A manifest that names `access.gate` in `hook_timeouts_ms` while its range admits 0.32.0 is refused at load. An older host refuses the unknown hook key.
- Core adds `remainder_minutes` to the gate content itself, and turns the answer into display strings for the theme. See [Gated entries and the cut](THEMES.md#gated-entries-and-the-cut).

#### Gated media (SDK 0.32)

A media item can carry an access level too (`members`, `paid` or `tiers`), set on its page in the admin. `/media/` then serves the file, and its image variants, only to staff or to a visitor the access provider grants. The provider is asked with the same `access.check` filter: the value carries `media: {"id": "<uuid>"}` (`sdk.MediaRef`), `entity` is empty, and the requirement is in `required`.

- A provider whose manifest `sdk` range does not admit `0.32.0` is not asked, and gated media is denied; declare `"sdk": "^0.32"` to serve it. A request without the provider's session cookie is denied without a call. An error, a timeout, a trap, a malformed answer, a busy plugin, an open breaker, no provider or an access value core does not understand all deny. It fails closed, like gated entries.
- A signed-in admin whose role may update the media item is served without a call. Any other session is treated as a visitor.
- Every answer for a gated file (the bytes, a range, the refusal) is `Cache-Control: private, no-store` with `X-Robots-Tag: noindex` and no `ETag`; a conditional request is decided by the check first. A denied `HEAD` is a bare `403`.
- A denied `GET` is a `403` page in the site theme whose only section is the provider's gate section (`<plugin>_gate`), with content `{media_id, level, tiers?}`; without that section the theme's error page is used. Copies of a file fetched before it was gated may stay in browser and CDN caches for up to a day.
- `media.get` and `media.list` return `access: {level, tiers?}` for a gated item, to every plugin including the provider, and no `public_url`. The REST media reads do the same and also omit `storage_path` and the variants. A public item is unchanged.
- Media served from another address than the core `/media` path (a `MEDIA_BASE_URL` pointing elsewhere) cannot be gated: the admin refuses a gated level for it.
- Static export leaves gated media out, and sitemaps omit their image URLs.

The core feature `media.access` reports support. The level lives in the table `hatamoto_media_access`; a core that does not know it serves the file publicly (see [SDK_CHANGELOG](SDK_CHANGELOG.md#0320)).

### Sealed values of a plugin (SDK 0.30)

A plugin that holds `data.seal` can keep a value of its own, such as an API token or a note, encrypted at rest. `data.seal` returns an opaque text; it starts with a version marker chosen by the host, so the host can read a value sealed under an older algorithm after a later change; the plugin must treat the text as opaque and never parse it. The plugin stores it wherever it likes (a `kv` entry, a column of its own table) and gives it back to `data.open` later. The value is sealed with AES-256-GCM under a key derived from the server secret and bound to the plugin and to the `context` string, so another plugin, or the same plugin with another context, cannot open it. Use one context per kind of value (for example `api-token`). The key has the same lifecycle as write-only settings (see "Secrets are write-only settings"): when the server secret changes, values sealed before can no longer be opened.

SDK 0.30.0 defines these functions and Hatamoto implements them from v1.4.7; declare `"sdk": "^0.30"`, because an older host refuses the `data.seal` permission. The host answers:

- `unavailable` when it has no sealing key (no server secret), and when a value does not open: it belongs to another plugin or another context, it was tampered with, or the server secret changed. One code covers both "no sealing key" and "does not open" on purpose: a plugin cannot tell these cases apart, so it learns nothing about why.
- `invalid_argument` for a malformed `sealed` value, an empty or over-long `plaintext`, or a bad `context`. Text that is not valid UTF-8 (raw bad bytes or a lone surrogate escape such as `\ud800`) in any argument is refused as `invalid_argument` rather than replaced.
- `capability_denied` without the `data.seal` grant.

### Links to uploaded form files (SDK 0.32)

A plugin that holds `forms.files.link` and `forms.read` can mint a time-limited link to one file uploaded with a form submission, for example to put in a mail. `forms.file_link` takes the submission `id`, the `field` (the field `name`, the key of the submission `data`) and `ttl_s`, and returns `{ "url", "expires_at" }`. `expires_at` is RFC 3339 in UTC.

The `url` is `/-/ff/<token>`, made absolute when the site has a base URL. The token is signed with a key derived from the server secret and holds the submission, the field and the expiry; nothing else is stored. Anyone who holds the link can download the file without signing in, until it expires (at most 7 days). The response is an attachment with `X-Content-Type-Options: nosniff`, `Cache-Control: private, no-store`, `X-Robots-Tag: noindex` and `Referrer-Policy: no-referrer`. An expired, tampered or malformed link, a deleted or purged submission, a file that is gone and a field that no longer holds a file all answer the same plain 404. A link is not revoked when the grant is: rotating the server secret revokes every link.

Each mint is written to the audit log as `form.file_link` (actor `plugin:<name>`, target the submission id) and each download as `form.file_download`; neither records the token, the file name or the visitor. The submission drawer shows how often a plugin linked to a file and how often it was downloaded by link.

SDK 0.32.0 defines this function; declare `"sdk": "^0.32"`, because an older host refuses the permission. The host answers:

- `invalid_argument` when `ttl_s` is missing, not an integer or outside 60 to 604800, when `submission_id` is not a UUID, and when the submission or the field does not exist or the field holds no file.
- `capability_denied` without the `forms.files.link` grant, and `phase_denied` inside a run.
- `unavailable` when the host has no server secret or no forms.
- `rate_limited` after 60 mints in a minute, per plugin.

### Visitor access for other plugins (SDK 0.32)

A plugin that holds `access.read` can ask who the current visitor is in terms of the site's access provider: `access.visitor` takes `{}` and returns `{ "level", "tiers" }`, where `level` is `public`, `members` or `paid` and `tiers` is always a list of tier slugs (`[]` when none). With `access.identity` as well, and when the provider's manifest sets `shares_identity`, the result also carries `subject` and `email`.

The function answers only in two places: the plugin's own **public** route, and the plugin's own `render.page` call. Anywhere else (an admin route, a run, a cron job, another plugin's hook or another plugin's request) it returns `phase_denied`. Hooks of the same plugin that run synchronously from its route or `render.page` call, such as its own `entities.filter` hook after an `entities.create`, inherit the scope and are answered.

- Without a provider, with two providers, with a provider whose `sdk` range does not admit `0.32.0`, with no session cookie, or on any provider failure (error, timeout, trap, malformed answer, busy plugin, open breaker), the answer is `{"level":"public","tiers":[]}`. The provider is called with a 1000 ms cap and sees only its own declared cookies. The call never fails the plugin's request.
- `subject` is the provider's subject for the visitor, mapped per plugin: base64url of an HMAC-SHA256 over the provider name, the calling plugin name and the provider's subject, keyed from the server secret. Two plugins get different subjects for one visitor, and the provider's own id is never shown. The subject changes if the server secret is rotated, and for every visitor and every plugin at once if the site replaces its access provider or reinstalls it under another name, because the provider name is part of the input; a plugin that keys member data by `subject` loses that link. Without a server secret no plugin gets a `subject` or an `email`. `email` is the verified address the provider reports.
- A route that called `access.visitor` is answered with `Cache-Control: private, no-cache, no-store` and `Vary: Cookie`, whatever headers the plugin set, even when the call fell back to `public`. A page on which `render.page` ran is private and is never stored in the page cache.
- The grant is audited when it is given (`package.install`, `package.update` and `package.grants` events); single calls are not audited. An update that newly asks for `access.identity` needs confirmation.

SDK 0.32.0 defines this function; declare `"sdk": "^0.32"`. A manifest that asks for `access.read` or `access.identity`, or sets `shares_identity`, and also allows SDK 0.31 is refused at load. The host answers:

- `capability_denied` naming `access.read` without that grant, including for a plugin that holds only `access.identity`.
- `phase_denied` outside the contexts above.
- `invalid_argument` when the argument is not `{}`.

### Suggested edits (SDK 0.32)

A plugin can propose edits to entries it does not own. The owner decides each one on the review screen; nothing is published until then, and the entry keeps its owner.

A run declares what it may suggest in `suggests`, a list of `{ "schema", "fields" }`. `schema` is a content type slug and `fields` are top-level attribute keys of that type (1 to 32 distinct keys, matching `^[a-z][a-z0-9_]{0,63}$`). A type is listed once per run, and the run needs the `entities.read` permission. The name, slug, status and parent of an entry cannot be suggested.

`changeset.entity.suggest` takes `entity_id` and `fields`, a map from attribute key to the new value, with 1 to 32 keys. Only the keys in `fields` change when the owner accepts; the other attributes keep their current values at that time. A new call for the same entry replaces the plugin's earlier suggestion that is still open, so at most one suggestion per plugin and entry waits at a time. A changeset that holds a suggestion is never published automatically, and a standing approval does not cover it.

`changeset.entity.suggestions` takes up to 100 entry ids and answers with one state for each, in the order asked:

- `open`: the suggestion waits for the owner.
- `accepted`: the owner accepted it and it was applied.
- `declined`: the owner declined it, it no longer applied cleanly at publish, or it was reverted.
- `none`: no suggestion is on record. This includes a changeset the owner discarded or that expired, because discarding removes its suggestions.

On the review screen of the run's changeset, suggestions appear in a "Suggested edits" card with the entry, each field's current and suggested value, and an Accept or Decline choice. If the entry changed meanwhile, accepting applies the suggested keys over the current values; a value that no longer fits the content type skips that suggestion and reads `declined`.

SDK 0.32.0 defines the field and the functions; declare `"sdk": "^0.32"`. A manifest that declares `suggests` and also allows SDK 0.31 is refused at load. The host answers:

- `invalid_argument` for a run without `suggests`, a field the run did not declare, a key that is not a top-level attribute key, a broken limit, an id that is not valid, or an entry the plugin owns (use `changeset.entity.upsert` for those).
- `not_owned` when the entry's content type is not listed in the run's `suggests`.
- `not_found` for an entry that does not exist, or that is not published: a run reads only published entries.
- `capability_denied` without the `entities.read` grant, and `phase_denied` outside a run, or for `changeset.entity.suggest` in the fetch phase.

### Rewrite provider (SDK 0.37)

A plugin can offer better wording for the sentences an editor sends from the Answers page. It is the site's rewrite provider when its manifest sets `rewrite_provider` and it holds the `answers.rewrite` permission. The Answers page uses the answer to stage a suggested edit that a person reviews; nothing is published by the call.

The hook is the filter `answers.rewrite` (`sdk.AnswersRewriteF`, export `filter_answers_rewrite`, value type `sdk.AnswersRewriteValue`). It is registered only for the plugin that sets `rewrite_provider`, and only while the permission is granted. The plugin receives:

```json
{"locale": "en", "sentences": [{"id": "s3", "text": "Many customers use it.", "reason": "vague", "phrase": "many"}]}
```

and answers with:

```json
{"rewrites": [{"id": "s3", "text": "1,200 customers used it in 2025."}]}
```

The plugin sees only `locale` and `sentences` (`id`, `text`, `reason` and the optional `phrase`). It never sees the rest of the page. Core takes back only `rewrites`, and ignores every other member of the answer.

- Limits: 1 to 20 sentences per call, each 1 to 600 bytes, with unique ids. Each rewrite is at most 1200 bytes. Input outside the limits is refused before any plugin call. An answer with one rewrite over 1200 bytes is refused whole.
- Cleaning: rewrites for ids core did not send are dropped, and for a repeated id the first one counts. The text is made valid UTF-8, control characters are dropped and runs of whitespace become one space. A rewrite that is empty after that, or equal to its sentence, is dropped. Rewrites are plain text: core does not strip markup here, it escapes the text when it inserts it, so a rewrite can never add markup or links.
- Timeout: the default is 20000 ms, set with `limits.hook_timeouts_ms["answers.rewrite"]` from 1 to 45000. The wasm host bounds every call of a rewrite provider by 45000 ms; every other plugin keeps its 10000 ms bound. One call can also wait for a free instance (2 s) and a cold start (5 s) first.
- Fail closed: an error, trap, timeout, empty answer, an answer with no usable rewrite, malformed output, busy plugin or open circuit breaker gives no rewrites. Core never returns part of an answer together with an error.
- One provider: if two enabled plugins qualify, there is no source and no call is made.
- Logs: core logs the plugin name, the hook and the error, never the sentences or the rewrites.

SDK 0.37.0 defines the filter, the permission and the field; declare `"sdk": "^0.37"`. A manifest that sets `rewrite_provider`, asks for `answers.rewrite` or names `answers.rewrite` in `hook_timeouts_ms`, and also allows SDK 0.36 is refused at load. An older host ignores the unknown `rewrite_provider` field (manifests are decoded leniently) and refuses the unknown permission and hook key. The decision is recorded in [ADR 0019](adr/0019-answers-rewrite-hook.md).

### Private media links (SDK 0.32)

A media folder can be private. Its files have no public address and are served only through a link that a plugin mints. A plugin that holds `media.private` can mint two kinds of link, for example to put in a mail.

`media.sign` takes `ids` (media ids), `size`, `ttl_s`, and optionally `download` and `filename`, and returns a list of `{ "id", "url", "expires_at" }` in the order of `ids`. `expires_at` is RFC 3339 in UTC. `media.bundle` takes `ids`, `size`, `name` and `ttl_s`, and returns `{ "parts": [ { "url", "bytes" } ] }`: one ZIP archive per part, with the exact size of each in bytes.

Rules for both:

- `size` is `thumbnail` (150 px crop), `medium` (300 px longest edge), `large` (1024 px longest edge) or `original` (the stored file). A file that is not an image accepts only `original`.
- `ttl_s` is required, an integer from 60 to 86400 (one day).
- `ids` are UUID strings and must be distinct: at most 500 for `media.sign` and at most 10000 for `media.bundle`.
- Every id must be a private media item. An id that is unknown or not private fails the whole call with `invalid_argument` and names the id; nothing is minted.
- `filename` (`media.sign`) and `name` (`media.bundle`) are plain file names of at most 200 characters, with no `/`, `\`, control characters or `"`. `name` is required and `.zip` is added, with a part number when there is more than one part.
- `download: true` makes the file an attachment. A file type that the host always serves as an attachment stays one; `download: false` and `filename` never turn it into an inline file.

The `url` is `/-/pm/<token>`, made absolute when the site has a base URL. The token is signed with a key derived from the server secret and holds the item, the size, the expiry, `download` and `filename`, so none of them can be changed. Anyone who holds a link can fetch the file without signing in, until it expires, so treat it as a secret. A link is not revoked when the grant is; rotating the server secret revokes every link. An expired or tampered link, a file that is gone and a file that is no longer private all answer the same plain 404. Expiry is checked at the start of each request, so a download that is resumed after the expiry needs a new link.

A file link answers with the headers of a public media file (`Content-Type`, `Content-Disposition`, `Content-Security-Policy`, `X-Content-Type-Options: nosniff`, `ETag`, `Content-Length`) and supports `Range`. The headers also include `Cache-Control: private, no-store`, `X-Robots-Tag: noindex` and `Referrer-Policy: no-referrer`.

A bundle part is a store-only ZIP64 archive. Its exact `Content-Length` is known before the first byte, so a download manager can resume it with a `Range` request. Files are packed in the order of `ids`. A part holds at most 4 GiB; a single file larger than that fails the call with `invalid_argument`. The site serves two bundle streams at the same time. A request that finds both streams busy gets `503` with `Retry-After: 30`.

Each `media.sign` call and each `media.bundle` call is written to the audit log (actor `plugin:<name>`) with the number of files, the size and the lifetime. It does not record the token or the file names.

SDK 0.32.0 defines these functions; declare `"sdk": "^0.32"`. A manifest that asks for `media.private` and also allows SDK 0.31 is refused at load. The host answers:

- `invalid_argument` for a broken limit, size, id or name rule above.
- `capability_denied` without the `media.private` grant, and `phase_denied` inside a run.
- `unavailable` when the host has no server secret, or private media storage is not available (see the operator guide on object storage).
- `rate_limited` for `media.bundle` after 60 bundles in a minute, per plugin.

#### Creating a private file (SDK 0.39)

A plugin marks an upload private when it attaches it: pass `"private": true` to `changeset.media.attach`. The flow is the one for any import: `media.import_url` in the fetch phase gives a handle, `changeset.media.attach` in the transform phase stages the item, and the owner publishes the changeset. At publish the file is written to the private store and nowhere else. Until then the imported bytes wait as a staged copy under `<tenant>/staged/` in the media store; `/media` answers 404 for that path, but when the media prefix of an object-storage bucket is public-read (or a CDN serves the bucket directly), anyone who knows the staged key can fetch it, so keep that prefix private on a site that stages private media. The record has `private: true` and no `public_url`, `/media/<path>` answers 404 for it, and it stays out of the picker, the sitemap, feeds and exports. An item already imported under the same `source_key` is left as it is, so a file that was attached public earlier stays public. Files published before 0.38 are not changed. Do not roll the core back below 0.38 while changesets with private media are staged: an older core ignores the `private` member and would publish the file as a public one, with a `public_url`. Publish or reject those changesets first.

The call needs the `media.private` permission and a manifest that declares `^0.38`:

- `capability_denied` without the `media.private` grant.
- `invalid_argument` when the manifest also admits SDK 0.37.
- `unavailable` when the host has no private media store.
- `phase_denied` in the fetch phase, like the rest of `changeset.media.attach`.

A file attached to a private folder is private as well, with or without the member.

To play or download the file, mint a link at request time. Run `media.sign` from a route or a render hook, not from a run (inside a run it answers `phase_denied`), with `size: "original"` and a short `ttl_s`, and put the returned `/-/pm/<token>` URL in the page, for example as the `src` of an `<audio>` element. The link serves `Range`, so a browser can seek: `bytes=a-b` and `bytes=-n` answer `206` with `Content-Range`, and an unsatisfiable range answers `416`. Audio types (`audio/mpeg`, `audio/wave`, `audio/mp4`, `application/ogg`) are served inline with `Accept-Ranges: bytes`. The response is `Cache-Control: private, no-store` and `X-Robots-Tag: noindex`, and the request log records the path as `/-/pm/<token>`, never the token. Mint a new link for each page view that needs one, so a shared link dies within its lifetime.

## Visitor and commenter keys (SDK 0.27)

Plugins that hold `client.key` or `comments.read` get pseudonymous keys instead of addresses or emails: `addr_key` (the visitor's address), `net_key` (the visitor's network), `area_key` (the same network key, under the name the comment payloads use) and `commenter_key` (a commenter). Each is

```
HMAC-SHA256(DeriveKey(serverSecret, "plugin-client/<purpose>"), plugin name + ":" + input)
```

encoded as base64url. The purposes are `addr`, `net` and `commenter`. For `addr` and `net` the input is the address after IPv4-mapped addresses are unmapped, and for `net` the /24 (IPv4) or /64 (IPv6) network; the derivation keys differ from the ones core uses for its comment hashes, so a plugin's key never matches core's block list.

- One key space per plugin: two plugins cannot link a visitor.
- Keys are never rotated. Rotating the server secret changes them.
- They are never sent on webhooks.
- They are personal data: your privacy notice should say so.
- `addr_key`, `net_key` and `area_key` are empty without the `client.key` grant, on admin routes, in background hooks, for an address that cannot be parsed and when the server has no secret. Revoking `client.key` stops them on the next request.
- An IPv4 `addr_key` can be brute-forced by anyone who holds the server secret (only 2^32 addresses exist), so treat it as personal data, not as anonymous.
- The keys follow the client address the server trusts (`trusted_proxies`): a wrong proxy setting gives wrong keys.
- The host never logs a key.

`commenter_key` is filled for plugins that hold `comments.read`, on every comment event except `comment.deleted`, in `comment.check`, in `comment.draft`, on `comments.thread`, `comments.by_author` and `comments.subtree` items, in `render.page` and on public routes, whenever the visitor has a valid device cookie. In `comment.check` it comes only from that verified device: an email address typed into the form never yields a key. Core resolves a `commenter_key` back to the commenter only inside `comments.by_author`, for the calling plugin, from an in-memory index (keys are still never stored).

## Other names fixed by the 0.27 contract

These are part of the 0.27 contract and live.

The sign-in routes (`/-/comments/signin`, `/-/comments/signin/{token}`, `/-/comments/signout`) and the theme layout `comment-signin`; see [COMMENTS.md](COMMENTS.md).

- Comment status `dead`, and the comment column `rank` (a double-precision number, `0` by default).
- Content type settings: `settings.comments.order` is `newest`, `oldest` or `rank`; `settings.comments.policy` is `{ enabled, max_depth, edit_window_minutes, slow_mode_seconds }` with `max_depth` 1 to 32 (default 10), `edit_window_minutes` default 15 and at most 1440, and `slow_mode_seconds` 0 for off.
- The owner-only action `kit.apply`, and the kit package format: see [KITS.md](KITS.md).

## Runs and changesets

Since SDK 0.17 a plugin no longer writes content directly. The owner starts a **run**; the plugin's `on_run_step` export is called by the host, collects data, and **stages** objects into a **changeset**. Nothing is live until the owner reviews and publishes the changeset (see [ADR 0004](adr/0004-plugin-changesets.md)). No host function, flag or environment variable writes live content outside a published changeset, except `entities.create|update|delete` under the warned `entities.write.own` grant, limited to the plugin's own content type.

Runs need **no permission**. They are gated by the run itself: a run function called outside a run is `phase_denied`, and every function is checked against the current phase.

### The `runs` block

```json
"runs": [
  {
    "name": "import",
    "title": "Import from a file",
    "inputs": [ { "name": "source", "label": "Source address", "type": "url", "required": true } ],
    "stages": ["fetch", "transform"],
    "proposes": ["site_settings"]
  }
]
```

| Field | Meaning |
|---|---|
| `name` | `^[a-z][a-z0-9_-]*$` style identifier (the plugin name rule), unique within the plugin |
| `title` | shown to the owner when starting the run; required |
| `inputs` | values the owner enters at start (at most 16): `{ "name", "label", "type"?, "required"?, "options"? }`; `type` is `text` (default), `url`, `number`, `bool` or `select` (with `options`) |
| `stages` | must be exactly `["fetch", "transform"]` |
| `proposes` | proposal kinds the run may submit with `changeset.propose`: `site_settings`, `url_patterns`, `home_page`, `menu_location` |
| `suggests` | optional (SDK 0.34, declare `^0.34`): `[ { "schema", "fields" } ]`, the content types whose entries the run may suggest edits to and the top-level attribute keys it may suggest (1 to 32 distinct keys per type, each type listed once). Needs the `entities.read` permission. See [Suggested edits](#suggested-edits-sdk-032) |
| `cron` | optional: the name of a job in the manifest's `cron` block. When that job fires, the host starts this run instead of calling `on_cron_<job>`. Needs `standing_approval` |
| `standing_approval` | optional: the rule the owner may approve once so this cron-started run publishes itself; see [Standing approvals](#standing-approvals) |

A plugin declares at most 8 runs. A plugin with a `runs` block must export `on_run_step`; otherwise it is refused at load.

### Standing approvals

Two ways to keep a value current without a review each time.

**Layer 1: the data path (no approval).** Keep the value (a price, a count, a rate) in the plugin's own store (`kv` or `db`), refresh it from `on_cron_<job>`, and show it in the theme with `{{ plugin_<name>_<func> ... }}` (see [Template functions](#template-functions-partials-and-sections)). The output is escaped as text, never markup, and no content is written, so nothing needs approval. Use this first.

**Layer 2: a standing approval.** When the value must live in an entity attribute, a cron-started run may publish itself, but only inside a rule the owner approved:

```json
"cron": [ { "name": "prices", "every": "1h" } ],
"runs": [
  {
    "name": "refresh_prices",
    "title": "Refresh prices",
    "stages": ["fetch", "transform"],
    "cron": "prices",
    "standing_approval": { "fields": ["price"], "schemas": ["product"], "max_per_hour": 100 }
  }
]
```

| Field | Meaning |
|---|---|
| `cron` | names a declared cron job; required with `standing_approval`, and an error without it |
| `standing_approval.fields` | attribute keys the run may change, 1 to 16, each matching the identifier pattern, no duplicates |
| `standing_approval.schemas` | content type slugs the rule applies to, 1 to 16, each an identifier or a content type slug matching the `entity_schema` rule (dashes, no underscores, at most 40 bytes; a dashed slug is SDK 0.27.1, declare `^0.27.1`), no duplicates |
| `standing_approval.max_per_hour` | most automatic changes an hour; 0 or absent means 200, and more than 200 is refused |
| `standing_approval.create.schemas` | optional: content type slugs whose new entries the run may publish by itself, 1 to 16, same slug rule, each also listed in `standing_approval.schemas` |
| `standing_approval.create.max_per_hour` | most new entries an hour, 1 to 100; there is no default, so it must be set |
| `standing_approval.create.link_fields` | optional (SDK 0.28, declare `^0.28`): 1 to 8 top-level attribute keys, each a plain `{"type":"string","format":"uri"}` field of every listed create schema the package ships. In an automatic create each may hold one `https://` link: lower-case scheme and host, at most 2,048 bytes, no user or password, no IP address, no port, a host name with a dot that is not the site's own or preview host, and no image, audio, video or PDF file name. Any other link, and these links in any other key, the name, slug, locale, search text or HTML, still waits for review. It needs the site address (`PUBLIC_BASE_URL` or the address in the site settings); without it no link qualifies. An older host ignores the field |
| `standing_approval.read_store` | optional (SDK 0.34, declare `^0.34`): `true` lets the cron started run of an approved rule call `kv.get`, `kv.list` and `db.query` on the plugin's own storage in the transform phase; `db.query` runs in a read-only transaction, so a write (including `RETURNING` and `nextval`) fails with `blocked`. The plugin still needs the `kv` / `db` permission. Shown on the rule card; adding it changes the manifest, so an earlier approval ends. Owner-started runs and the fetch phase are unchanged. An approval recorded before the host knew the field does not allow reads. On a host that reports 0.32.0 but has no run reads, the member is ignored and the run keeps `phase_denied`; an approval given there carries no `read_store`, so after upgrading the owner turns automatic updates off and allows them again to grant the reads. |

A run with a `standing_approval` takes no `inputs`, and a manifest may have only one such run (the host approves one rule per plugin; a second is refused at load). A cron-started run has no owner to confirm hosts, so its fetch phase may call the manifest's `allowed_hosts` (the owner saw them at install), except the `*` wildcard, which a cron-started run never gets. A manifest with a `standing_approval` may list at most 32 `allowed_hosts` besides `*`. The block is additive: older hosts ignore it, and there is no new host function or permission. Cron, hooks and routes still cannot write content except through `entities.write.own`: to change content on a schedule, use a cron-started run with a standing approval.

Nothing happens until the owner approves the rule on the plugin's **Automatic updates** tab (a step-up sign-in is required). Without an active approval the cron tick does not start the run. With one, the run publishes itself only when every item is an update of a listed field on an object the plugin owns (`origin` is `plugin:<name>`), the field is a number, boolean, date or enum in the entity schema, nothing else in the item changed, there is no proposal and the hourly cap holds. Anything else stays staged for review as usual. Never published automatically: HTML, links, slugs, free text, deletes, terms, menus, redirects and media. New entries wait for review too, unless the rule opts in with `create`, described next.

Because the item replaces the whole attributes object, a price-only update must resend `slug`, `name` and `parent` unchanged (and the other attributes as they are); a changed slug, name or parent is outside the rule and the changeset waits for review.

The approval is void when the plugin's version or manifest changes, when a schema the rule names changes, or when the plugin is uninstalled. The owner then sees the plugin as updated, with the rule paused until they review and allow it again. A once a day summary lists what published automatically, and Settings, Changes marks those changesets as published automatically. New entries are listed in their own section of the summary, apart from the updates.

#### Creating content automatically

Add `create` to the rule to let the approved run also publish new entries of the schemas it lists:

```json
"standing_approval": {
  "fields": ["price"], "schemas": ["product"], "max_per_hour": 100,
  "create": { "schemas": ["product"], "max_per_hour": 20 }
}
```

The owner sees one more line on the Automatic updates tab ("May publish new product entries on its own, up to 20 an hour") before approving. New entries go through the same path as a change the owner reviews: validation, HTML sanitising, slug rules, events, revision history and undo. Their origin is `plugin:<name>`, so later updates to them follow the update rule.

The hourly create cap is separate from the update cap: creates do not use the update budget, and updates do not use the create budget. Adding or changing `create` or `link_fields` in a plugin update changes the manifest, so an existing approval is void until the owner allows the new rule.

To let new entries carry a web link, list the keys in `create.link_fields`:

```json
"create": { "schemas": ["event"], "max_per_hour": 20, "link_fields": ["ticket_url"] }
```

Each key must be a plain `{"type":"string","format":"uri"}` property (only `type`, `format`, `title` and `description`) in the create schemas the package ships; install refuses the package otherwise, and the check is repeated against the live schema when a run publishes. The gate reads `link_fields` from the rule the owner approved, never from a later manifest. The owner sees one more line before approving, naming the fields by their schema titles ("New entries may carry web links in: Ticket link"), and the daily summary adds a "Linked hosts" column to the new entries section ("tickets.example 2, meet.example 1": host names only, most linked first). A value must not contain quotes (`"` or `'`), angle brackets, backticks or backslashes: percent-encode them (an apostrophe as `%27`), or the create waits for review. A value that holds a second link (for example `](`) also waits for review. A link in these fields still faces the image, media path and media library checks. Updates are unchanged: a changed link in an update waits for review.

A changeset stays staged for review as a whole, with nothing published, when any item:

- deletes anything, or is a redirect, a menu, a media item or alt text, a term to create, or a proposal;
- creates an entry in a schema that `create.schemas` does not list, or sets a status other than draft or published;
- touches content another source owns;
- sets `translation_of` to an entry the plugin does not own, or to one outside the listed schemas;
- gives a slug that is already taken in the schema;
- carries a link, a path or a file in the entry's name, slug, locale or search text, or in any attribute value or key, at any depth: text with `://`, a scheme such as `http:`, `data:`, `javascript:`, `mailto:` or `tel:` directly followed by a character other than whitespace (`tel:+44...`), a leading `/` or `\`, a leading `www.`, a file name ending in an image, audio, video or PDF extension (`.jpg`, `.png`, `.svg`, `.mp4`, `.pdf` and so on), or CSS `url(` / `image-set(`. In HTML, a link attribute (`href`, `src`, `srcset`, `action`, `formaction`, `cite`, `data`, `poster`, `background`, `xlink:href`, `ping`, `longdesc`, `manifest`, `codebase`, `data-entity-id`) with a non-blank value makes the create wait whatever its target, relative ones included (`<a href="tickets">`, `<a href="#more">`), and any other attribute is checked like plain text. A link written in the middle of plain text counts only when it has `://` or one of the scheme forms above. This holds for every field, whatever the schema says, so a create with a ticket link waits for review, except one link in a key listed in `create.link_fields` (see the table and below). The names (top-level attribute keys only; `cover` is not one, since it can be a cover charge, and a cover image is caught as a link) `hero_image`, `thumbnail`, `headshot`, `logo`, `image`, `photo`, `featured_image` and `og_image` are treated as images and wait whenever they hold anything. Plain prose, numbers, times (`19:30`), labels with whitespace after the colon (`Doors: 7pm`, `Tel: 020 7946 0000`, `About: the venue`) and fractions (`see page 3/4`) are fine, as is HTML without links or link attributes (`<p class="lead">Doors 7pm</p>`);
- is too large to publish on its own: a single string over 64 KiB, more than 4,096 strings (map keys included), or attributes over 256 KiB;
- would take the hour past `create.max_per_hour`.

A create that sets `status` to `published` goes live when the rule allows it; without `status` it lands as a draft. `status` is ignored for an entry the key maps to when the changeset is published, so an update never changes a status, even from a changeset staged before the entry existed. A changeset that mixes a create with anything outside the rule waits as a whole. A new entry cannot carry terms: an entity item has no terms field, and a changeset with a term item waits for review.

### `on_run_step`

The host calls `on_run_step` with `{ "run_id", "phase", "cursor" }` (`phase` is `fetch` or `transform`; `cursor` is the last `run.checkpoint` of the phase, empty at the start) until the plugin calls `run.finish` in both phases. The output carries nothing (`{}`): progress and completion are reported with `run.*` calls. In Go, register it with `guest.OnRunStep`.

- A step runs under the usual hook timeout (10 s by default, `limits.hook_timeouts_ms["on_run_step"]`) and the sandbox limits below. State that must survive a step goes into `run.checkpoint` (at most 4 KiB) or the buffer, never into the instance.
- A step that fails, times out or trips the circuit breaker fails the run; steps are not retried. `run.fail {reason}` fails it deliberately. A failed run discards its changeset and buffer.
- `run.finish` ends the current phase: fetch moves to transform (the cursor resets), transform finishes the run and leaves the changeset staged for the owner. A step cap bounds a plugin that never finishes.
- **One run per plugin is active at a time.** Starting a second is refused. A run left `running` by a server crash is failed and discarded at the next start.
- The owner starts a run from the admin with the plugin's inputs, the **hosts** it may fetch from (confirmed at start) and, when the run needs one, an uploaded file.

### Phases

The fetch phase collects data from the outside and sees no site data; the transform phase sees the published site but has no network. Inside a run a function that is not listed is denied.

| Functions | fetch | transform |
|---|---|---|
| `permissions`, `log`, `settings.get`, `run.info`, `run.checkpoint`, `run.progress`, `run.finish`, `run.fail` | yes | yes |
| `http.fetch`, `packages.inspect`, `upload.read`, `buffer.put`, `media.import_url` | yes | `phase_denied` |
| `buffer.get`, `buffer.list`, `site.info`, `entities.slug_taken`, `changeset.*` | `phase_denied` | yes |
| `changeset.entity.suggestions` | yes | yes |
| `entities.get`, `entities.list`, `entities.translations`, `terms.list`, `terms.get`, `menus.get`, `menus.list`, `media.get`, `media.list`, `redirects.list` (published reads) | `phase_denied` | yes |
| `kv.*`, `db.*`, `mail.send`, `forms.list`, `forms.submissions`, `forms.file_link`, `media.sign`, `media.bundle`, `access.visitor` | `phase_denied` | `phase_denied` |

Exception (SDK 0.32): in the transform phase of a cron started run whose active approval carries `standing_approval.read_store`, `kv.get`, `kv.list` and `db.query` are allowed (read-only transaction). Every other function keeps the rule above.

Outside a run, the run-only functions (`run.*`, `upload.read`, `buffer.*`, `media.import_url`, `entities.slug_taken`, `changeset.*`) return `phase_denied` ("only available inside a run"); every other function behaves as before. `site.info` is not run-only from SDK 0.32 (see [Callable from any hook](#callable-from-any-hook-sdk-032)); the table above lists its phases inside a run.

`http.fetch` inside a run still needs the `http.fetch` grant. Only the host list changes: in the fetch phase the hosts the owner confirmed for the run **replace** `allowed_hosts`. `media.import_url` needs no grant, shares the same guarded client and per-plugin rate limit, and fetches only from the run's hosts.

### Run functions

| Function | Phase | Arguments | Result |
|---|---|---|---|
| `run.info` | both | `{}` | `{ "run_id", "name", "phase", "cursor", "params"?, "hosts"?, "upload_id"? }` (`params` holds the owner's inputs by name) |
| `run.checkpoint` | both | `{ "cursor" }` (at most 4 KiB) | `{}`; passed back on the next step |
| `run.progress` | both | `{ "done", "total"?, "message"? }` | `{}`; shown in the run view and in the Message column of the Runs tab list |
| `run.finish` | both | `{ "summary"? }` | `{}`; ends the phase |
| `run.fail` | both | `{ "reason" }` | `{}`; fails the run |
| `upload.read` | fetch | `{ "upload_id", "offset", "len" }` (len at most 256 KiB) | `{ "data_b64", "size", "eof" }`; only the run's own upload. The first read of a large upload may return `timeout` while the host fetches it; retry the same read, also in a later step |
| `buffer.put` | fetch | `{ "key", "value_b64" }` | `{}` |
| `buffer.get` | transform | `{ "key" }` | `{ "found", "value_b64"? }` |
| `buffer.list` | transform | `{ "prefix"?, "after"?, "limit"? }` | `{ "keys", "next"? }` |
| `media.import_url` | fetch | `{ "url", "filename"? }` | `{ "handle" }`; a staged file to pass to `changeset.media.attach` |
| `site.info` | transform (any hook outside a run, SDK 0.32) | `{}` | `{ "title", "tagline"?, "time_zone", "language", "locales"?, "url_patterns"? }`; never secrets |
| `entities.slug_taken` | transform | `{ "schema", "slug", "locale"? }` | `{ "taken" }`; published, public entities only |

The buffer is per run: at most 64 MiB, 10,000 keys, keys of 256 bytes, values of 1 MiB (the request cap). A put over a quota is `invalid_argument`. No function takes a filesystem path.

### Callable from any hook (SDK 0.32)

`site.info` answers from every hook: routes (`http_handle`), `render.page`, filters, actions, cron jobs and template funcs, and inside a run in the transform phase as before. It needs no permission. Arguments `{}`; result `{ "title", "tagline"?, "time_zone", "language", "locales"?, "url_patterns"? }`, never secrets, contact details or install data. Outside a run the host caches the result per process for up to 60 seconds; saving the site settings clears it. A host that reports 0.32.0 may predate this and refuse the call outside a run with `phase_denied`: a plugin treats `phase_denied` from `site.info` outside a run as "not available" and falls back (for example to UTC or a setting).

### Changeset functions

All run in the transform phase and stage an item; each returns `{ "source_key", "created" }` (`created` is true when no earlier run mapped the key). `source_key` is the plugin's own stable key: the same key on a later run updates the object the first run created, so runs are idempotent. Stage parents before children.

| Function | Arguments |
|---|---|
| `changeset.entity.upsert` | `{ "source_key", "schema", "slug"?, "parent_key"?, "translation_of"? (an entity id or the source key of an entity staged earlier or published by an earlier run: at publish the entity joins the source's translation group, so `locale` is required and must differ from the source's; a missing source or a refused link skips the item as a conflict, and a revert puts the previous group back; SDK 0.18), "locale"? (a new entity with none gets the site language, or `und` for a type marked "Shared across languages"), "name", "attributes"?, "status"? (`draft` or `published`; anything else is `invalid_argument`; applies when the upsert creates an entry, ignored for an entry the key already maps to; SDK 0.28.1), "seo"? }`; `parent_key` is the source key of a parent staged earlier in the run or mapped by an earlier run; `seo` is `{ "meta_title", "meta_description", "canonical", "robots", "meta_title_exact"? }` (`meta_title_exact` is a boolean, SDK 0.32: true prints the meta title as written, without the site name; it is ignored without a meta title, an older host refuses the unknown member, so declare `^0.32` to rely on it; the flag is set-only: sending `false` does not clear an existing `true`) |
| `changeset.term.upsert` | `{ "source_key", "kind", "slug", "name", "description"? }` |
| `changeset.person.upsert` | `{ "source_key", "slug", "name", "bio"? }`: a byline, never a user account. It is a term of the byline kind; where the site has none, the call is `unavailable` |
| `changeset.media.alt` | `{ "media_id", "alt" }` (SDK 0.18): stages a new alt text for media the owner uploaded; the run must declare `proposes: ["media_alt"]`; media another source owns is `not_owned`, a missing one `not_found`; publish applies it and revert restores the old text |
| `changeset.entity.suggest` | `{ "entity_id", "fields" }` (SDK 0.32): stages new values for top-level attributes of an entry the plugin does not own; the run must declare the entry's type and the keys in `suggests`. Result `{ "source_key": "suggest:<entity_id>", "created": false }` (`created` is always false). Needs `entities.read`. See [Suggested edits](#suggested-edits-sdk-032) |
| `changeset.entity.suggestions` | `{ "entity_ids" }` (SDK 0.32, 1 to 100 ids): where the plugin's latest suggestion for each entry stands, `{ "states": [ { "entity_id", "state" } ] }` in the order asked; `state` is `open`, `accepted`, `declined` or `none`. Callable in both phases. Needs `entities.read` |
| `changeset.media.attach` | `{ "source_key", "handle", "alt"?, "caption"?, "credit"? (stored on the media record at publish; SDK 0.18), "private"? (SDK 0.38; needs `media.private`, see [Private media links](#private-media-links-sdk-032)) }`; the handle comes from this run's `media.import_url` |
| `changeset.menu.upsert` | `{ "source_key", "slug", "name", "items"? }`, items `{ "label", "url"?, "entity_key"?, "children"? }`; the plugin's own menus, never a menu location |
| `changeset.redirect.upsert` | `{ "source_key", "from", "to", "status_code"? }`; the target is on the same site, and `from` may not be a live path |
| `changeset.delete` | `{ "kind", "source_key" }`; `kind` is `entity`, `term`, `menu`, `media` or `redirect`; only objects a run created |
| `changeset.propose` | `{ "kind", "payload" }`; `kind` must be in the run's `proposes` |

Proposals are changes to site settings the owner signs off separately, not content: `site_settings` is limited to the title, tagline, time zone and language; the other kinds are `url_patterns`, `home_page` and `menu_location`. A kind the run did not declare is `invalid_argument`.

### Ownership

Every staged object remembers its origin. A run may create and update only objects it (or an earlier run of the same plugin) created, found by `source_key`. A call that would change an object created by the owner or by another source returns `not_owned`; ownership is decided by the host from the `source_key`, a plugin cannot pass an origin. The changeset errors map to the usual codes: an unknown kind, a bad item or an unsupported operation is `invalid_argument`; a missing object is `not_found`; an expired or unstaged changeset is `unavailable`.

**When a person takes an object over.** An entity a run created stays tracked by that plugin until someone edits what the run imported. A write by a person, an API key (REST `PUT` or `PATCH /api/v1/entities/{id}`, a version restore) or MCP (`entities_update`) that changes the body (`content`, `body`, `page_doc`, `page_sections`), the slug, the parent or an SEO field (`meta_title`, `meta_title_exact`, `meta_description`, `canonical_url`, `no_index`, `schema_type`, `custom_jsonld`, `jsonld_webpage`, `jsonld_breadcrumb`, `hide_from_sitemap`, `breadcrumb_title`, `primary_term`, the `og_*` fields, `seo.*`) takes the entity over, in the same transaction as the write. The comparison ignores empty values (an absent key, `""`, `false` and an empty object are the same) and surrounding whitespace, line breaks count the same in CRLF and LF, and a write that sends the stored values back, or leaves out `page_doc` (which the core keeps), changes nothing. Other attributes (a featured flag, an excerpt, custom fields), the name, the locale, the status, terms and a run's own publish never take an entity over. From then on a changeset item for that entity gets `not_owned` until the owner hands it back, from the editor's "Who owns this page" card (owner and editor roles). The takeover is recorded in the audit log (`took_ownership` on the update, or an `entity.take_over` row), and for REST and MCP in the server log and the MCP audit as `entities_take_over`.

Two behaviours to know:

- **`entity.before_save` filters do not see changeset content.** Content staged by a run is written when the owner publishes it, by the core, and plugin `entity.before_save` filters are not run on it yet. Do not rely on that hook to adjust imported content.
- The owner's review decides what goes live; a plugin cannot publish.

### Errors added in 0.17

`phase_denied`: the function is not available in the current phase, or is a run function called outside a run. `not_owned`: the object belongs to the owner or another source. Both are in the error-code list under [Host functions](#host-functions).

## Own data

A plugin that holds `kv` or `db` gets its own Postgres schema `plugin_<name>` (a `-` in the name becomes `_`) and its own `LOGIN` role `hm_p_<id8>_<name>` (`<id8>`: the first 8 hex digits of the database's id, so two Hatamoto databases in one cluster never share a role). **The database is the boundary, not the SQL guard.**

- **Own role and own pool.** The role has a random 32-byte password (stored in the core table `hatamoto_plugin_credentials`, which no plugin role can read; rotated whenever the plugin is re-provisioned, i.e. when it loads or its grants change; never logged, and handed to Postgres only as a SCRAM-SHA-256 verifier). Each plugin has its **own small connection pool** (at most 2 connections, to the same host and database as `DATABASE_URL`, authenticating as the plugin role). The *session user* of every plugin SQL statement is therefore the plugin role, which is a member of no other role: `SET ROLE`, `RESET ROLE`, `SET SESSION AUTHORIZATION`, `set_config('role', ...)` or `query_to_xml('...set_config...')` can only land on the plugin role itself. Core code never uses a plugin pool, and plugin SQL never runs on the core pool, so nothing a plugin leaves in its session (role, `search_path`, temp tables, advisory locks) can reach a core query. A connection returns to the plugin's pool after `DISCARD ALL`.
- **Privileges.** The role owns its schema and nothing else. It is `NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT`, `CONNECTION LIMIT 4`, with per-role `statement_timeout` (10 s), `idle_in_transaction_session_timeout`, `lock_timeout`, `temp_file_limit` (when the provisioning user may set it) and `search_path = plugin_<name>`. Core tables, sequences and (non-extension) routines in `public` grant nothing to `PUBLIC` (migration `202610161000_plugin_isolation.sql` revokes any such grant the application role owns and makes new objects start closed; objects it does not own and that are open to `PUBLIC` make the host refuse `db.*` until their owner closes them, see docs/deploy/plugin-database.md), so it cannot read `hatamoto_users` or any other core table. It sees names in the catalogs but not other sessions' query text (`pg_stat_activity` shows `<insufficient privilege>`), cannot read server files, run programs or load extensions.
- `kv` is the core table `hatamoto_plugin_kv`, touched only by the host, at most 10 000 keys and 64 MiB of values per plugin (a full store answers `invalid_argument`).
- `db.query` and `db.exec` run in one transaction on the plugin's pool that begins with `SET LOCAL search_path = plugin_<name>` and the call's timeouts. Use unqualified table names; arguments are `$1`, `$2`, ... filled from the JSON `args` array (numbers, strings, booleans, `null`; objects and arrays are sent as JSON text).
- **SQL guard (defence in depth only, NOT the boundary).** The host also sends exactly one statement per call, on the extended protocol, and only if it passes a lexical guard: it must start with `SELECT`, `INSERT`, `UPDATE`, `DELETE`, `WITH` or `VALUES`, and must not use `set_config`, `current_setting`, `session_user`, `copy`, `public`, `information_schema`, `SELECT ... INTO`, any `pg_*` name, `dblink*`, `query_to_xml*`/`table_to_xml*`/`cursor_to_xml*`/`schema_to_xml*`/`database_to_xml*`, `ts_stat`, `ts_rewrite` or the large-object functions. (Words inside string literals and comments are ignored; Unicode escapes and non-ASCII outside literals are refused.) A refused statement returns `blocked` and is never sent. The test suite runs every escape attempt a second time with the guard switched off.
- **Migrations.** `migrations/NNN_name.sql` in the plugin directory, in goose format (only the `-- +goose Up` section runs). They run through goose **on the plugin's own pool, as the plugin role**, with a version table in the plugin's own schema (`plugin_<name>.goose_db_version`), once, in version order, when the plugin loads with `db` granted or when `db` is granted. A migration may `CREATE`, `ALTER` or `DROP` tables, indexes, views, sequences and types and use the DML above; functions, procedures, triggers, extensions, roles, schemas, policies, `GRANT` and temp tables are refused (the whole directory is checked before anything runs; a file that fails the check fails the plugin's load). A failing migration rolls back and is reported as the plugin's `data_error`; the plugin stays loaded.

**Migrations and rollback.** The `-- +goose Down` section never runs, in an update or in a rollback. When the owner rolls a plugin back to an earlier version, core restores the plugin schema from a snapshot taken before the update: it replays the older version's migrations on an empty schema and reloads the snapshot rows by column name. Keep every migration replayable on an empty schema, do not name the schema in them (the plugin's `search_path` selects it), and add columns rather than renaming or reordering them, so rows saved by one version still load by column name in the other. See [Roll back a plugin](site/updates/roll-back-a-plugin.md).
- Uninstalling a plugin keeps its data unless the owner chooses "delete its data too": then the host drops the schema (as the plugin role), the role and credentials, the `kv` rows and the settings (see [PACKAGES.md](PACKAGES.md#uninstall-and-your-data)).
- There is no disk quota on a plugin's tables yet.

**Needs password authentication for plugin roles.** The plugin pool connects over the same host as `DATABASE_URL`, as a different user, with a password. `pg_hba.conf` (or, on a managed cluster, the provider's role login rules) must allow that, for example (this is what hatamoto.dev uses):

```
host  all  all  127.0.0.1/32  scram-sha-256
```

A deployment that reaches Postgres over a Unix socket with `peer` authentication only must add a `host`/`scram-sha-256` (or `md5`) rule for the plugin roles and point `DATABASE_URL` at that TCP address. If a plugin pool cannot connect, `db.*` and migrations answer `unavailable` with that message (kv is not affected); the host retries on the next call.

**What the database user needs.** Creating `hm_p_<id8>_<name>` takes a privilege (`CREATEROLE`) that the application's own database role should not hold: on a shared PostgreSQL cluster that role may own other databases. The host therefore tries, in order:

1. **The bootstrap functions** (self-hosted installs on a shared or locked-down cluster). Run one command, once, as the PostgreSQL superuser or as a role with `CREATEROLE` and `CREATEDB` that has `CREATE` on the database with the grant option (inherited from the database owner role it is a member of with `INHERIT TRUE`; for example the admin user a managed provider gives you; see the [managed PostgreSQL guide](site/operate/managed-postgresql.md)), in the Hatamoto database (the `<application user>` is the user in `DATABASE_URL`):

   ```sh
   sudo -u postgres psql -X -v ON_ERROR_STOP=1 -v app_role=<application user> \
     -d <hatamoto database> -f deploy/sql/role-admin-bootstrap.sql
   ```

   It is idempotent (rerun it any time) and needs PostgreSQL 16+. It creates the role `hatamoto_role_admin_<id8>` (per database; `NOLOGIN`, `CREATEROLE`, plus `SET` on the `temp_file_limit` parameter; PG16 `CREATEROLE` can manage only roles it created) and, in the schema `hatamoto_admin`, the `SECURITY DEFINER` functions `provision_plugin_role(name, scram_verifier)` and `drop_plugin_role(name)`. They pin `search_path = pg_catalog, pg_temp`, accept only `^[a-z][a-z0-9_]{0,40}$`, derive the role name themselves, record each role they create in `hatamoto_admin.plugin_roles` and refuse to touch, grant, rotate or drop any role not recorded for this database, and are executable by the application role alone (not `PUBLIC`, not the plugin roles). The application role gains no attribute and the cluster's other databases and roles are not affected. The function also grants the new role to the application role `WITH INHERIT FALSE, SET TRUE` (membership runs app -> plugin only), so the app can create the plugin's schema but does not inherit its rights. A role that is not a superuser may be refused `SET` on `temp_file_limit`: the script then skips that grant with a notice, plugin roles run without the cap, the plugin's settings page shows a note and the server logs one INFO line per start. `scripts/ship.sh` runs this in its preflight on the production host.
2. **Direct `CREATE ROLE`**, when the application role itself has `CREATEROLE` or is a superuser. This is the case for dockerised installs where the app user owns the database or is the cluster superuser, and for CI: they need nothing.
3. Otherwise `db.*` and migrations answer `unavailable` (the reason, including this instruction, is shown as `data_error`); `kv` and everything else still work.

## Routes

Declare routes in `plugin.json`; the plugin's `http_handle` export serves them.

- Non-public routes are served at `/api/v1/p/<plugin>/<path>` behind the normal admin authentication and CSRF protection. `roles` lists who may call (`owner`, `editor`, `viewer`); the default is **owner only**. API keys cannot reach plugin routes.
- `"public": true` routes are served at `/p/<plugin>/<path>`: anonymous, rate limited per client address (10 requests/s, burst 30 by default; the operator sets them with `HATAMOTO_PLUGIN_PUBLIC_RATE` and `HATAMOTO_PLUGIN_PUBLIC_BURST`). A public route has no `roles`.
- `path` uses `net/http` patterns (`/leads`, `/leads/{id}`, `/files/{rest...}`); two routes that overlap are refused when the manifest loads. A wrong method on a known path is `405`, an unknown path `404`.
- In static hosting mode `/p/<plugin>/...` answers CORS for the static origin: the preflight allows `GET`, `POST`, `PUT`, `PATCH` and `DELETE` with the headers `Content-Type` and `X-Page-URL`, and never credentials. Declared cookies therefore do not travel from static pages. Plugin markup with root-relative `/p/` links works on a static page only if the plugin builds the URLs from the content of `<meta name="hm-live-origin">`. This is no contract change.
- The two mount points are fixed (`/api/v1/p/{plugin}/{rest...}` and `/p/{plugin}/{rest...}`), so a plugin cannot shadow a core route. Per-plugin routers sit behind an atomic pointer: a plugin's routes appear, change and disappear when it is loaded, reloaded or unloaded, without a restart. (`/p/<installed plugin>/...` is reserved for plugins on the public site. Any other one-segment `/p/<slug>` address may answer a stored redirect or a page, and follows the site access mode.)
- A public route may answer `302`, `303` or `307` with a `Location` of the form `https://<host>/...`, only when `<host>` is listed in the manifest's `redirect_hosts` (and `allowed_hosts`). The host must match exactly: userinfo, a port, another subdomain, an uppercase or trailing-dot host, `http://` and scheme-relative locations are refused. Any other status, an admin route, or any other absolute `Location` is answered `502`, as before. Same-site locations keep working without a declaration. A plugin that uses it declares `^0.32`: an older host refuses the unknown field.

The request is JSON on the `http_handle` input and the response JSON on its output:

```json
{ "method": "POST", "path": "/hooks/42", "query": { "a": ["1"] },
  "headers": { "content-type": "application/json" },
  "body": "{...}", "body_b64": "",
  "user": { "id": "uuid", "role": "owner" } }
```

Today `user.role` is one of the six built-in roles, never `viewer` (a route's `roles` may list `viewer`, which no user role matches); a route's `roles` accept `owner`, `editor` or `viewer`, `ui.roles` only `owner` and `editor`, and the plugin UI needs an action the four newer built-in roles (`author`, `contributor`, `reviewer`, `read-only`) do not have, so people with those roles never reach plugin routes or pages. Treat `role` as an open set anyway and do not assume it is one of the first two.
```json
{ "status": 200, "headers": { "Content-Type": "application/json" }, "body": "{...}", "body_b64": "" }
```

`user` is absent on public routes. `pattern` is the manifest route that matched (e.g. `/items/{id}`) and `path_values` its wildcard values; `path` is exactly the path the route was matched and authorised on: a path the router would clean or redirect (`..`, `//`, a missing trailing slash) is `404`, never another route. Request headers passed are `Accept`, `Accept-Language`, `Content-Type`, `User-Agent`, `Referer`, `Origin`, `X-Request-Id` (never `Authorization`, cookies or the client address); plus the names in the manifest's `request_headers` (passed unchanged); on public routes the declared `cookies` arrive in `cookies` (short names) and the response may carry `set_cookies` (same names, limits and flags as `render.page`: namespaced `hmp_<plugin>_<name>`, `HttpOnly`, `SameSite=Lax`, `Secure` on HTTPS; an invalid set is a `502`, a response that sets a cookie is never cached, and with declared `cookies` a public response to a request that carries one of them is never shared-cacheable: `public`/`s-maxage` become `no-store`, the rest `private`; every public response of such a plugin has `Vary: Cookie`, and an anonymous request (none of its cookies sent) keeps the plugin's own `Cache-Control`; a plugin holding `client.key` gets the same `no-store`/`private` treatment on every public response, because its responses may differ per visitor, but no `Vary: Cookie` unless it also declares `cookies`); the body is at most 1 MiB (`413` beyond) and arrives as `body`, or as `body_b64` when it is not UTF-8. Response headers passed are `Content-Type`, `Cache-Control`, `Location`, `Content-Disposition`, `ETag` (no `Set-Cookie`); `status` defaults to 200 and must be 200 to 599. A `GET` or `HEAD` answer of `200` that sets no cookie is revalidated: when `If-None-Match` matches the response's `ETag` the host answers `304` with no body, and a response that is cacheable (a `Cache-Control` without `no-store`, `no-cache` or `private`) and has no `ETag` of its own gets one from its body. A `304` does not count against the per-address limit of public routes. Every plugin response is `Cache-Control: no-store` unless the plugin sets it (on the authenticated `/api/v1/p/` mount `public`/`s-maxage` are replaced by `no-store` and the rest is made `private`), and carries `Content-Security-Policy: sandbox; default-src 'none'; ...` and `X-Content-Type-Options: nosniff`, so HTML a plugin returns runs without scripts in an opaque origin. `Location` may only be a same-site path (`/x`, not `//host` or an absolute URL), so a route cannot become an open redirect on the site's origin; anything else is a `502`. The one exception is a public route answering `302`, `303` or `307` with an absolute `https://` `Location` whose host is listed in the manifest's `redirect_hosts`; the response is then forced to `Cache-Control: no-store`, and while the plugin is enabled the public pages' CSP `form-action` includes the declared hosts (not for a community plugin: its `form-action` is never widened, so a hosted checkout must be reached by a plain link (`<a href>`), not a form (GET or POST)). A trap, timeout or error is a `502` (`503` when the plugin is saturated or switched off by the circuit breaker) with `{"error":"plugin error"}`; details go to the host log.

**Visitor keys on routes (SDK 0.27).** The request also carries `commenter_key` (needs `comments.read`), `addr_key` and `net_key` (need `client.key`) on public routes, left out when empty. They are empty on admin routes and in background hooks. See [Visitor and commenter keys](#visitor-and-commenter-keys-sdk-027).

## Cron

`"cron": [ { "name": "digest", "every": "15m" } ]` calls the export `on_cron_digest` on the in-process scheduler (the one that runs core maintenance) every `every`, a Go duration of **at least 1 minute**. The first call is one period after the plugin loads or the server starts; a run that is still going when the next is due delays it instead of overlapping. Input: `{ "name": "digest", "scheduled_at": "<RFC 3339>" }`; output ignored; a failure is logged. With several servers on one database, each cron job runs on one of them per interval. Jobs are added and removed with the plugin, no restart. They do not run when the process runs with `WORKER_DRAIN` or the worker off. Cron cannot write content except through `entities.write.own`. To keep a theme value fresh, store it in the plugin store and show it with `{{ plugin_<name>_<func> ... }}`; to change content on a schedule, use a cron-started run with a standing approval (see [Standing approvals](#standing-approvals)).

## Template functions, partials and sections

Plugin code never runs inside a template. The theme can call:

- **Functions** declared in `funcs`: `{{ plugin_<name>_<func> "arg" 1 }}` (a `-` in the plugin name is `_`). The host calls the export `func_<func>` with the arguments as a JSON array and uses the output as **plain text**: it is escaped by `html/template` like any string, so it can never inject markup. Each call runs for the func's own timeout (250 ms, or `limits.hook_timeouts_ms["func_<name>"]` up to 10 s); output up to 64 KiB. An error, a timeout or an oversized answer renders as an **empty string** (logged), never a failed page, and after 3 consecutive failures of the same func that func (not the plugin's others) is skipped for 30 s; a busy plugin (no free instance slot) and open hook breakers do not count as failures. One call can take at most slot wait (2 s) + cold start (5 s) + the func's timeout (≈7.25 s with defaults, 17 s at the 10 s maximum); neither a slow func that succeeds nor a busy plugin is ever paused, so a page calling funcs N times can take N times that. A page rendered while a func was blank or skipped by that pause (and one where a `render.head`, `render.page` or `jsonld.enrich` filter failed, timed out or was skipped by the circuit breaker) is served `Cache-Control: private, no-store` and is **not stored in the page cache**, so a bad moment is never frozen into cached pages. The signal is process-wide: while a plugin is failing, pages rendered at the same time may also stay uncached.
- **Partials**: `partials/<name>.html` in the plugin directory is available as `{{ template "plugin/<name>/<partial>" . }}` (`-` is `_` in the plugin name).
- **Section packs**: `sections/<type>.html` defines a section type (`[a-z][a-z0-9_]*`); the file must define `"section-<type>"`, like a theme's own sections. A section type the active theme defines wins; a type two plugins both ship is refused for the second.

**Plugin templates may only define names of their own** (partials: `plugin/<name>/...`; sections: `section-<type>` and `plugin/<name>/...`). The host parses each plugin template in a scratch set first. A `{{define "head"}}` (or any other theme template), a syntax error, an unknown function or a section that does not define its own entry rejects **all of that plugin's templates** (logged); the theme is never touched, and a broken plugin template can neither replace a theme template nor stop the theme from compiling. Template text is trusted markup like the theme's own, so install only template packs you would put in a theme, **except for scripts**: a plugin's partials and sections get the same markup check as widget packs (the same code: `<script>`, `<iframe>`, `<object>`, `<embed>`, `<base>`, `<meta>`, `<link>`, `<svg>`, `<math>`, `<template>`, `<noscript>`, `<dialog>`, `<textarea>`, `<title>`, `on*` handler attributes, `srcdoc`, `formaction`, `http-equiv`, `xlink:href`, and `javascript:`, `data:` or `vbscript:` URLs, with the template's actions cut out and in place, plus a sample render of the output), with two exceptions: `<form>` with an `action` that is an http(s) or relative URL (and `method`), and inline `<style>` and `style=""`. The check is about scripts, not network: URLs to other https hosts (`<img src>`, CSS `url()`) are allowed, so a plugin's markup and CSS, `assets/plugin.css` included, can make visitors' browsers request other hosts without any grant (see `docs/SECURITY_MODEL.md`). Beyond that markup check, a **structural rule** applies. Each branch of the template (the body and every `{{if}}`/`{{else}}`/`{{range}}`/`{{with}}` body) is read by the HTML tokenizer of `golang.org/x/net/html`, so tags, quotes, comments and raw-text elements are found the way a browser finds them. A **printing action** (`{{.X}}`, `{{.X | f}}`, `{{print ...}}`) is allowed **only in text content or entirely inside a quoted attribute value** (single or double quotes). It is refused in a tag name, between attributes, in an attribute name, in an unquoted value (`<p class={{.X}}>`), in an end tag, in a comment, in `<!DOCTYPE>`, and anywhere inside `<style>`, `<textarea>`, `<title>`, `<xmp>`, `<iframe>`, `<noembed>`, `<noframes>`, `<noscript>` or `<plaintext>`. `{{if}}`, `{{range}}`, `{{with}}`, `{{break}}`, `{{continue}}` and `{{template}}` calls are allowed **only in text content** (never inside a tag, a quoted value, a comment or `<style>`), and every branch must start and end in text. A branch that ends inside a tag, a comment or a raw-text element is refused. Accepted: `<p class="a {{.X}}" title='{{.Y}}'>`, `{{if .X}}<input checked>{{else}}<input>{{end}}`, `<ul>{{range .Xs}}<li>{{.}}</li>{{end}}</ul>`, `<div>{{template "plugin/me/card" .}}</div>`, `<style>.a{color:red}</style>` (no action inside). Refused: `<scr{{"ipt"}}>`, `<{{.Tag}}>`, `<p {{.Attr}}>`, `<p on{{.X}}="...">`, `<input {{if .X}}checked{{end}}>`, `<p class="{{if .X}}a{{end}}">`, `<div class="{{template "x" .}}">`, `<style>.a{color:{{.X}}}</style>`, `<!-- {{.X}} -->`. **Author guidance:** to switch an attribute on or off, wrap the whole element in text (`{{if .X}}<input checked>{{else}}<input>{{end}}`); to vary an attribute's value, print it with an action or a func inside the quotes (`class="{{.X}}"`, `class="{{pick .X}}"`), not with `{{if}}`; for dynamic CSS, set a `style="..."` attribute value or a class instead of an action inside `<style>`; or ask for `site.scripts`. The rule reads the template source, so it does not depend on what data the template meets. **URL attributes** (exactly `href`, `src`, `action`, `formaction`, `poster`, `cite`, `data`, `background` and `xlink:href`; `data-*` attributes do not count): a template action may not contribute to the URL scheme. Looking at the value up to its first literal `/`, `?` or `#`, it is accepted when that part holds no action, when it is exactly one action at the start (optionally followed by literal text with no `:` and no `&`, such as `.html`), or when literal text before the first action starts with `http:`, `https:`, `mailto:` or `tel:`. So `href="{{.X}}"`, `href="/{{.Lang}}/x"`, `href="mailto:{{.X}}"` and `href="{{.Base}}/x"`, `href="{{.Content.slug}}.html"` and `src="{{.Content.file}}.webp"` pass, while `href="post-{{.X}}"`, `href="java{{.X}}:x"`, `href="{{.X}}:y"` and `href="{{.A}}{{.B}}"` need `site.scripts`. A `{{range}}` in a plugin template may iterate any value: content data, a variable, a number or a function result. Every plugin `range` in a render draws on one budget of 100000 iterations per page render; builder blocks, layout parts and the trial render of sections share the first budget and the page render gets a second; the compile-time sample render gets one budget for the whole sample render, not one per template; theme templates are not counted. When the budget is spent the loop stops, the rest of that loop and of every later plugin loop in the render is left out, the page is served but not cached, and a warning that names the plugin and the template is logged (at most once a minute for each). A template that runs out of the budget in 3 renders within 10 minutes is paused: for the next 10 minutes a paused **section** that starts and ends in text renders nothing (its whole output, not only its loops), while every other template only has its loops stopped and keeps the rest of its output: a **partial** (`plugin/<name>/...`, which a theme may call from an attribute or a script, so its escaping must not change) and a section with actions outside text content (a `site.scripts` template with actions inside `<script>`, or one that opens a `<script>` another template closes). A stopped loop still evaluates its range pipeline. The page is served but not cached, and one warning names the plugin, the template and the time it is tried again. After the pause one render tries it again; if that render stays within the budget the pause ends, otherwise it is paused again at once. The pause is kept in memory per process (a restart clears it), the plugin's page in the admin shows the paused templates under "templates paused" and `GET /api/v1/plugins` lists them in `templates_paused`. Because the budget is shared per render, only the template whose loop takes the last iteration and then asks for one more is counted (a loop that ends exactly at zero is not charged): templates that meet the empty budget later stop their loops as before but are not counted and are never paused for it. Plugin template text is trusted for CPU and memory like theme markup (install only plugins you trust). The range budget bounds loop iterations and nothing else is bounded: the rules that follow are static guards against accidental recursion, fan-out and nesting, not a bound on what a template can cost. They apply across all of the plugin's templates together: `{{template}}` calls to the plugin's own templates may not form a cycle (a template that calls itself, or two that call each other, a partial and a section included), a template may not call another plugin's templates (`plugin/<other>/...`, or another plugin's `section-<type>` or `sections/<type>.html`), no template may expand to more than 1000 template calls (every call counts, whichever `{{if}}` branch it is in, and each call adds what its callee expands to), and ranges that start again from the content (`$.Content...`, or `.Content...` at a template root, also under a `{{with $.Content}}`) may nest at most two deep, counting such ranges in a template called from inside a `{{range}}`. Ranges over the current item's children (`{{range .Content.groups}}{{range .items}}{{range .tags}}`) add no depth. Calls to theme templates count as one call each. The call rules are checked on every load: a plugin that breaks one (a cycle, a call to another plugin, too many calls, ranges nested more than two deep) has **all** its templates rejected, so an installed plugin can lose them after a host upgrade. Every section or partial that is not registered, at registration or at compile, is listed with its reason in `templates_refused` of `GET /api/v1/plugins` and on the plugin's admin page ("Needs attention"), where each reason is a plain sentence. The list is current right after an install, an upgrade or an enable. A preview, a smoke render or a theme check never changes it, and a removed plugin is never listed. For a plugin without `site.scripts`, the output of the sample render is also capped at 256 KiB: a template that goes over it is not registered, and it is listed as an output-limit stop among the templates that are not registered, not as a scripts stop. With `site.scripts` that cap does not apply. Also, the sample render represents the output of the string-building builtins (`printf`, `print`, `println`, `slice`, `html`, `js`, `urlquery`) but caps each result at 4 KiB so it stays cheap, whereas the output of plugin funcs is not represented (it runs only for a plugin without `site.scripts`). A partial or section that carries anything else is **not registered** unless the owner granted the plugin `site.scripts`. A stopped section type renders nothing and a stopped partial renders empty; the plugin's page in the admin says which and why. The grant is read on every render, so a revoke takes effect without reinstalling and a grant brings them back. A grant counts only while the plugin's current manifest still lists `site.scripts`: after an update that drops it, the stored grant is ignored. **With more than one replica**, a revoke or grant made on one replica clears that replica's page cache at once, but the others keep serving their cached pages (and the plugin.js link) until their cache entries expire or they next reload plugins, which is when they re-read the grants; plan for that window after a revoke. A `render.page` block may only use core and theme section types or the plugin's own, never another plugin's. The compiled set is cached; a failed rebuild is not retried until the registry or the theme changes.

Partials, sections and funcs are removed again when the plugin is unloaded or reloaded.

## Search performance provider (internal, not yet a stable plugin surface)

The Google section of Analytics can show impressions, clicks, average position
and index status when something supplies them. That is an in-process Go
interface in `internal/searchperf`, filled through `GrowthDeps.SearchPerf`
(nil by default, which shows a "not connected" notice):

```go
type Provider interface {
	Summary(ctx context.Context, rg Range) (s Summary, ok bool, err error)
	Pages(ctx context.Context, rg Range, paths []string) (map[string]PageStats, error)
}
```

`ok=false` means not connected or no data. Nothing in the SDK, the hooks, the
manifest or the host functions changed: a plugin cannot supply this data yet,
and the interface may change until a plugin surface is designed for it.

## Visitor consent

When the owner turns on the cookie banner (Settings > Privacy & tracking > Cookie consent), scripts a plugin adds to public pages can read the visitor's choice from `window.hm.consent`: `get()` returns `{necessary, analytics, marketing, functional, decided}`, `allows(category)` returns a boolean, and the `hm:consent` event on `document` fires on every change. If `hm.consent` is undefined the banner is off and every category is granted. Do not set cookies for analytics or marketing before `allows` says yes. The full contract is in the Settings reference under "Visitor consent API".

## Sandbox and limits

| Limit | Default | Range | Notes |
|---|---|---|---|
| `limits.memory_pages` | 256 (16 MiB) | 64 to 1024 | cap on each linear memory, in 64 KiB pages. A standard Go guest needs 64 (4 MiB) to start. The host module and the guest each get the cap, so one instance can use up to about 2x `memory_pages` (the guest module plus Extism's kernel module). The host's default allocator also holds the old and the new buffer while a memory grows, so the host heap can briefly reach twice that; `TestMemoryCeilingIsTwiceMaxPages` and `TestConcurrentMemoryBombsBounded` pin both bounds |
| `limits.hook_timeouts_ms` | filters and template funcs 250 (`answers.rewrite` 20000), everything else 10000 | each value 1 to 10000; `answers.rewrite` 1 to 45000 | a map of hook to milliseconds, per hook call, always enforced (a cancelled request context also stops the guest). The timeout covers the guest's run only: waiting for a free instance slot and starting a cold instance are bounded separately (below) and never count against it. Keys: a hook name (`render.page`, `entity.published`, ...), `http_handle`, `on_cron_<job>` or `func_<name>`; an unknown key is refused. **A timeout of 0 is refused at load** (a guest without a deadline cannot be stopped), so omit a hook to get its default. The default is 250 ms for filters (they run on the request path) and 10 s for actions, cron jobs and routes |
| `limits.max_instances` | 4 | 1 to 16 | concurrent calls of the plugin and so live instances. Callers beyond it wait for a slot until their own deadline or the slot-wait cap, whichever is first: 2 s for filters and template funcs, `max(2 s, the hook's timeout)` for actions, routes and cron, then fail (`saturated`, fail open) without touching any instance; a cold instance may take at most 5 s to start. Worst case for one call without a caller deadline: slot wait + 5 s + the hook's timeout (a filter with the 250 ms default: 2 s + 5 s + 250 ms; a func with a 8 s timeout: 2 s + 5 s + 8 s; an action: 10 s + 5 s + 10 s), so queueing is always bounded. Calls made with a caller deadline (`render.head`, `jsonld.enrich`, `sitemap.urls`) share that deadline with the slot wait and the cold start; if it cuts the guest short before the hook's own timeout, the instance is discarded, and the circuit breaker is charged unless the guest ran for less time than the call spent waiting for its slot and instance (then the wait, not the guest, ate the budget). A guest that hangs with the time to itself is always charged, whatever timeout it declares. A caller that goes away (the client disconnects and the request is cancelled) is not charged, since it says nothing about the guest, but the instance is still discarded; a caller deadline and the hook's own timeout are charged as described above. A reload or unload waits for in-flight calls to finish: for up to 2 s for a rewrite provider, and for up to the plugin's call bound (10 s) for every other plugin, so an ordinary call is not cut. It then cancels those still running (they fail like a caller that went away and are not charged to the breaker); while it waits, new calls to that plugin queue behind it. Worst-case memory: `max_instances x memory_pages x 64 KiB x 2` |
| `limits.max_output_bytes` | 1 MiB | up to 4 MiB | largest output of one call; larger output fails the call and discards the instance |

Also fixed:
- **No filesystem**: nothing is mounted (empty `AllowedPaths`); stdout and stderr are discarded (unless the host process itself runs with `EXTISM_ENABLE_WASI_OUTPUT` set, which routes them to the host's own stdout and stderr).
- **No network** except the guarded `http.fetch`: Extism's own `http_request` is never granted.
- **No host functions** beyond Extism's built-ins (`config`, `log`, input/output, vars with a 64 KiB cap) and the one `hm_call` import (see [Host functions](#host-functions)), whose every function is permission checked (run functions need no permission and are checked against the run phase). Logs written with the PDK (`pdk.Log`) reach the host log tagged with the plugin name; each line is cut at 4 KiB and a plugin gets a burst of 20 lines, then 10 per second (the rest is dropped, with one notice).
- **Module size**: `plugin.wasm` up to 64 MiB.
- **Tables**: a module declares at most 1,048,576 table entries in total (Go guests declare about 8,000). Reference types are not enabled, so a module cannot grow a table at run time.
- **Instantiation**: creating an instance, including a start section, must finish within the 5 s start bound, like a cold instance (compiling is not part of that bound).
- **Database messages**: a protocol message above 4 MiB from the database fails the call and replaces the connection; results stay capped at 1000 rows and 1 MiB.
- A Go guest costs about 0.5 ms per hook call, so keep hook payloads small; a first compile takes about a second per Go module, a cached load about 50 ms (`TestCompileCacheWarmLoad` asserts at most 100 ms). A `render.page` round trip on the default slim payload costs about 0.5 to 0.8 ms (p50 480 µs for 4 blocks, 660 µs for 8, 810 µs for 12; `TestRenderPageP50` asserts under 1 ms). With `render_page.full_blocks` it costs about 0.5 ms plus 0.5 ms per KB of blocks: 1.2 ms for 4 short blocks, 4.1 ms for a 7 KB page of 12 blocks (`BenchmarkRenderPage`), so use it only when the plugin must read block content.

Environment: `HATAMOTO_PLUGIN_DIR` (development override only, unset by default), `HATAMOTO_DATA` (the server's state directory, default `./data`; `/app/data` in the Docker image) and `HATAMOTO_PLUGIN_CACHE_DIR` (default `$HATAMOTO_DATA/cache/wasm`; `off` keeps the cache in memory). The compile cache is created with mode 0700, can be deleted at any time (it is rebuilt on the next load) and falls back to memory, with a warning, if the directory cannot be used. It holds native machine code that the server executes: make it writable only by the hatamoto user.

Plugin directories may be symlinks. A Go guest's `init()` runs on the first hook call, not at load, so a guest whose `init()` panics loads but fails every call.

**Settings** (`settings_schema`) drive the admin settings form and are read by the guest with `settings.get` (permission `settings`). Use `config` in the manifest for fixed values.

## Go module extension points

For wrapper modules, not wasm plugins: a Go program with its own `main` that
imports `hatamoto.dev/core/app` and calls `app.Main` (see the `edition`
package). The packages below are public API. Names and behaviour are frozen
until the next major release, like the rest of this document. Register from an
`init` function: `app.Main` freezes every registry, and a later call panics, as
do a nil value, an invalid name and (where only one is allowed) a second call.
Nothing registered means no change. Module code that errors or panics fails
closed. Design records: [ADR 0007](adr/0007-module-extension-points.md), [ADR 0012](adr/0012-module-runtime-hooks.md), [ADR 0016](adr/0016-agent-publishing-policy.md).

**Agent publishing policy.** `agentpolicy.Register(p)` installs one `Policy` whose `Decide(ctx, Request) (Decision, error)` is asked for a write made with an API key (REST and MCP) that publishes, schedules, restores or edits live content, unpublishes or archives it (`ActionUnpublish`), edits a reusable block, theme part or person (`ActionEdit`), and for the REST link insert. Those last three cannot be staged, so `RequireReview` refuses them. An API key cannot delete entities, so delete is not asked. It answers `Allow()`, `RequireReview(reason)` or `Deny(reason)`; the site's own review rule still applies and the stricter answer wins. A change held only by the agent policy has the requester `api-key:<key id>`, so the key's creator may approve it; a change the site's own review rule held keeps the creator as requester. A `Deny`, an error, a panic or a zero `Decision` refuses the write and stages nothing; REST answers 403 with the reason and MCP returns it as the error text. People are not asked. A person's MCP connection (signed in with OAuth, when the owner allows it) is asked like a key, with `Request.Subject` set to `agentpolicy.SubjectGrant` (`SubjectKey` otherwise), `KeyID` the connection's id and `KeyName` `mcp-grant:<grant id>`; a change held only by the policy then has the requester `mcp-grant:<grant id>`, and audit rows carry the actor kind `audit.KindGrant`. `agentpolicy.Changes(ctx, keyID, since)` takes a grant id as well and lists what a key or connection changed (audit rows, oldest first, at most `agentpolicy.MaxChanges`) and works in serve only. `Request` and `Entity` may gain fields, so build them with keyed literals. Cache slow lookups in the policy: it is called on the request path. See [ADR 0016](adr/0016-agent-publishing-policy.md).

**Edition plugin key.** `edition.RegisterPluginKey(pub ed25519.PublicKey)` sets the one key that plugins declaring `license: "commercial"` must be signed with. Register it from the same `init` as `edition.Register`; it panics after `app.Main` started, on a second call or on a key that is not an ed25519 public key. The key is never added to `HATAMOTO_TRUSTED_KEYS`, and trusted keys never sign a commercial plugin. `PluginEntitled(ctx, plugin)` on the `Gate` is asked for each commercial plugin on every reconcile, so cache the answer. With no key registered, or no entitlement, every commercial plugin is refused. See [Trust and the unsigned opt-in](PACKAGES.md#trust-and-the-unsigned-opt-in) and [ADR 0015](adr/0015-plugin-license.md).

| Package | Use |
|---|---|
| `module/cli` | `Register(Command{Name, Usage, Run})` adds a `hatamoto <name>` command; `Run` gets `*Env{DB, Logger, DataDir, Out, Err}`; `Exit(code, err)` sets the exit code. A core command name always wins: a module command with a core command's name never runs, including a name core adds in a later release, so give module commands a module-specific prefix (`reports-export`, not `export`). |
| `module/migrate` | `Register(module, fsys)` adds goose SQL migrations that run after core's, in `serve` and `hatamoto migrate`, recorded in `module_<name>_goose_db_version` (never `goose_db_version`). Modules migrate in registration (`init`) order; files use timestamp versions, run with out-of-order allowed, and core never runs a down migration (only `-- +goose Up` matters). `Err(module)` is the last run's result. A failed module migration does not stop `serve` (that module's services are not started) but makes `hatamoto migrate` exit non-zero. Name every table, index and function `module_<name>_...` or use your own schema; never alter core objects. `Err` is always nil inside a CLI command. |
| `module/secret` | `Seal`/`Open(module, purpose, aad, ...)` with a key derived under `module/<module>/<purpose>`; `ErrNoSecret` when the process has no server secret. |
| `module/service` | `Register(module, run)` starts `run(ctx)` in `serve` only, after migrations and before the HTTP listener accepts; it runs in every serve process (each replica, and both processes briefly during an update switch), so once-per-install work needs a transaction-scoped advisory lock (`pg_advisory_xact_lock`) or a row claim; `ctx` is cancelled at shutdown and shutdown waits up to 10 s; panics are recovered; no restart. |
| `module/route` | `Register(Mount{Module, Prefix, Handler, MaxBody})` serves `Handler` for every request under a public prefix such as `/example/` (not `/oauth/register/`, `/oauth/token/`, `/oauth/revoke/` or `/oauth/authorize/`, which core serves), before the site access gate, locale handling and redirect rules. Core applies no authentication (the module checks its callers), its sign-in rate limit (5 requests a second per client address, burst 10) and a body cap (`MaxBody`, default 1 MiB, at most 32 MiB). Methods: GET, HEAD, POST, PUT, PATCH, DELETE. The session cookie reaches the handler and core adds no CSRF protection to module routes: the module must authenticate its own callers and must not trust the core session cookie for state-changing requests. One auth rate limiter is shared by all module mounts. A module whose migrations failed is not mounted. |
| `module/job` | `Register(module, name, every, run)` runs `run(ctx)` about once per `every` (at least one minute) across all servers sharing the database and across restarts, claimed in the table `hatamoto_job_claims`. Id `module:<module>:<name>`; shown on the Jobs screen; not run from the admin, when the worker is off, in drain mode or when `WORKER_DISABLE_JOBS` lists the id. A panic is recovered. A run longer than `every` can overlap the next claim on another server, so make jobs safe to repeat. |
| `module/mail` | `ToOwners(ctx, module, Message)` and `ToUser(ctx, module, userID, Message)` send through core's mail path: logged with kind `module` (body not kept), suppressed when mail is off or in staging mode (the call returns nil). `ErrNoMailer` outside `serve`. |
| `module/db` | `Pool()` returns core's database pool (`*pgxpool.Pool` from `github.com/jackc/pgx/v5`), the one core uses: same role and connection limit, so never `Close` it and keep queries short. It connects with `DATABASE_URL`, which may go through a transaction-mode pooler (`DATABASE_DIRECT_URL` is only for core's session-bound work), so keep no session state on it: no session advisory locks, `SET`, `LISTEN` or temp tables; use `pg_advisory_xact_lock` inside a transaction or a row claim. Because it is published before migrations run, do not query at registration or init time and do not rely on your own tables until your service or route code runs. In `serve` it is available from just after the database opens (before migrations) until shutdown, so services, routes, admin pages, authorizers and hooks can use it; it is cleared after services stop and before the pool closes. In a module command it is the same pool as `Env.DB`. Elsewhere (core's own commands, `init`, tests that set nothing) it returns `ErrNotReady`: fail closed. Call `Pool()` where you use it rather than keeping the result. There is no setter: reach it through a variable your tests can replace. |

**Review policy.** `review.Register(policy)` decides the review stages of a human edit (see [ADR 0011](adr/0011-review-policy.md)). `review.Edit` carries `RequesterRole` (the requester's role; for an API key, its creator's role) and `Bypass`, true when the requester holds the core action `entity.review.bypass` (Owner and Reviewer by default). The default policy stages nothing while the site's review switch is off or `Bypass` is true; a registered policy sees both fields and may ignore `Bypass`, for example to stage an owner's change. `Edit` also has `SlugChange` and `Delete`; core does not set them yet (always false), so a policy must not rely on them in this release. `Edit` may gain fields: build it with keyed literals. `Edit.Locale` is the entry's locale as read before the change (empty on a single-locale site with no locale). `Edit.Section` is the first segment of the entry's public path without the locale prefix, for example `/pricing`; it is empty for the home page, for an entry with no public page, and where core cannot tell (the CLI with `--as`), and core only works it out while a policy is registered. When the URL registry cannot be read the section is unknown: the edit is held (as for a policy error) instead of reaching the policy with an empty section. `review.RegisterGroups(resolver)` installs one `GroupResolver` (init only, single slot; it panics after `app.Main` started, on a second call, on nil and on a typed nil). Its `MayDecide(ctx, userID, role, group, entityID) (bool, error)` is asked for a stage whose group is not `reviewers`; an error or a panic denies. The decide right `entity.review.decide` is still required, and a requester never decides their own change. The resolver owns group membership and must honour `ctx`; it is called for each queue row, each view of a change and each decision, so keep it fast or cache. With a resolver, a user who is not in the stage's group does not see that change in the queue and cannot open or decide it, an owner included, so answer true for the role `owner` if owners should see every stage. Without a resolver such a stage cannot be decided in core (a holder of the decide right can discard it). `review.Pending(ctx)` returns the staged edits waiting at a stage, oldest first, at most `review.MaxPending`, as `PendingStage`: `ChangesetID` (the admin page is `<admin>/review/<ChangesetID>`), `EntityID`, `EntityName`, `Schema`, `Requester` (user id), `Stage`, `Index` (0-based, so "stage Index+1 of Total"), `Total`, `RequestedAt` and `EnteredAt` (UTC; when the change reached `Stage`: the request time for the first stage, else the time of the previous stage's approval). It checks no rights, works in serve only and returns `review.ErrUnavailable` elsewhere. It is meant for a `module/job` reminder that mails through `module/mail`. The admin shows "Stage n of m: Name" for a change with several stages or a renamed stage.

**Reserved prefixes.** A route prefix may not start with a path core serves (the admin, `api`, plugin, media, form, health and MCP paths and the other paths core reserves), may not overlap another module's, and `hatamoto serve` exits at boot for a prefix under the admin address, under or over `PUBLIC_API_PREFIX` or on a scanner probe path. Under `/auth/`, `/auth/<name>/` is allowed except the paths core serves: `/auth/login` and `/auth/register`.

**Trust.** A wrapper module is fully trusted, compiled-in code: it runs with the core database role and the same process environment (including the server secret). The secret key domain and the separate migrations table prevent accidental clashes, not a malicious module. `cli.Env.DB` and `db.Pool()` return a `*pgxpool.Pool` from `github.com/jackc/pgx/v5`, which is part of the contract.

Module names match `^[a-z][a-z0-9_]{0,30}$`; command names `^[a-z][a-z0-9-]{0,31}$`.

## Writing a plugin in Go

Outside this repository (your own module, no `replace`) see [PLUGINS_WRITE_AND_SUBMIT.md](PLUGINS_WRITE_AND_SUBMIT.md) to write and publish a plugin.

```go
package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnAction(sdk.EntityPublished, func(ev sdk.EntityEvent) error {
		guest.Log(guest.LogInfo, "published "+ev.Slug)
		return nil
	})
	guest.OnFilter(sdk.JSONLDEnrich, func(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
		d.Doc["x-hello"] = "hi"
		return d, nil
	})
}

//go:wasmexport on_entity_published
func onEntityPublished() int32 { return guest.Run(sdk.EntityPublished.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrich() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

func main() {}
```

`//go:wasmexport` must sit on a function in `package main`, so each handled hook needs its one-line export. `guest.Reject("reason")` is the error to return from an `entity.before_save` filter to refuse the save. `guest.Handle(export, input)` runs a handler without the PDK, for unit tests on any platform. The complete example is `examples/plugins/hello`.

Capabilities in Go:

```go
func init() {
	// A route of plugin.json: export http_handle.
	guest.OnHTTP(func(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
		var kv struct{ Found bool `json:"found"` }
		if err := guest.Call(sdk.FnKVGet, map[string]string{"key": "hits"}, &kv); err != nil {
			var he *sdk.HostError // he.Code is "capability_denied" until granted; guest.CapabilityDenied(err) names the permission
			return sdk.HTTPResponse{Status: 503, Body: err.Error()}, nil
		}
		return sdk.HTTPResponse{Body: "ok"}, nil
	})
	guest.OnCron("digest", func(ev sdk.CronEvent) error { return nil })            // on_cron_digest
	guest.OnFunc("badge", func(args []json.RawMessage) (string, error) { return "x", nil }) // func_badge
	guest.OnAction(sdk.FormSubmitted, func(ev sdk.FormSubmittedEvent) error { return nil })
	guest.OnFilter(sdk.RenderPage, func(p sdk.PageContext) (sdk.PageContext, error) {
		if p.Cookies["unlock"] != "1" {
			p.Hide = append(p.Hide, "members-only")
		}
		return p, nil
	})
}

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }
```

## First-party plugins (reference code)

The first-party plugins live in the public `Zen-Labs-Corp/hatamoto-first-party` monorepo, one folder each:

- [`hatamoto-first-party/plugins/searchconsole`](https://github.com/Zen-Labs-Corp/hatamoto-first-party/tree/main/plugins/searchconsole)
  is a complete, signed plugin that exercises most of the above; it has a README.
- [`hatamoto-first-party/plugins/gtm`](https://github.com/Zen-Labs-Corp/hatamoto-first-party/tree/main/plugins/gtm) is the smallest real
  one: a `settings_schema`, a `render.head` filter that adds a `<meta>` tag, and an
  `assets/plugin.js` the core links on every public page.

The smaller reference in core is `examples/plugins/hello`. Patterns worth
copying:

- **Logic in plain Go, exports in one file.** Everything but `exports_wasip1.go`
  (the `//go:wasmexport` lines) builds and tests on the host: the host-function
  call is a package variable (`callHost`) that `host_wasip1.go` sets to
  `guest.Call` and tests replace.
- **One document per query.** `SELECT coalesce(jsonb_agg(to_jsonb(t)), '[]') FROM (...) t`
  returns a single cell the guest decodes into a struct, so the plugin never
  deals with column types.
- **A queue in a table, drained by cron.** Action hooks must be fast and must not
  touch the network: a slow call there holds one of the plugin's instances, and a
  few traps open the circuit breaker (up to 30 s of dropped events). Core webhooks follow
  the same rule: events only insert delivery rows. The cron job claims due rows one at a time atomically
  (`... FOR UPDATE SKIP LOCKED` in a `WITH ... UPDATE ... RETURNING`) and leases
  them for a minute, so two callers never send one delivery twice, sends within a
  time budget (each request's `timeout_ms` is cut to the time left, so the call
  finishes inside `timeout_ms`), and counts a claim whose call died as an attempt
  when its lease expires.
- **Secrets are write-only settings.** `"writeOnly": true` in `settings_schema`:
  the API and admin form never return them (the form renders a password input
  that says a value is stored and never fills it in, not even after a failed
  save); the plugin reads them with `settings.get`. An empty value keeps the
  stored one; the form's "Clear the stored value" box, or `null` in the JSON API,
  removes it. Write-only values are stored sealed with the server secret
  (AES-256-GCM), bound to the plugin and the key, and `settings.get` returns the
  plain value. After the server secret changes (a restore with `--force`, a
  rotation) a sealed value cannot be read: `settings.get` leaves the key out, so
  the plugin sees it as unset, and the form asks for the value again. Only
  top-level properties are handled: a nested `writeOnly` is neither masked nor
  sealed.
- **OAuth through plugin routes.** An authenticated route starts the flow (state
  and PKCE verifier in `kv` with a TTL), a *public* route is the redirect target
  and trusts only the one-time state.
- **Verifying a webhook** (receiver side): see [WEBHOOKS.md](WEBHOOKS.md).

## Writing a plugin in another language

The first-party registry builds Go plugins only; the developer index takes any signed `.hmp` (see [PLUGINS_WRITE_AND_SUBMIT.md](PLUGINS_WRITE_AND_SUBMIT.md#part-2-publish-your-plugin)). A plugin in another language can also be packed and installed on your own server.

Use that language's Extism PDK: export the functions named above (hook exports, `http_handle`, `on_cron_<name>`, `func_<name>`), read the input as JSON, write the result as JSON, and set the error message plus a non-zero return for failures. To call a host function, import `hm_call` from `extism:host/user` (one `i64` memory offset in, one out) and send `{"fn": ..., "args": ...}` as described under [Host functions](#host-functions). The host does not enable the WebAssembly reference-types feature for guest modules. A module with one funcref table, `call_indirect` (including the padded, multi-byte immediates a linker leaves) and bulk-memory instructions loads; a module that uses `ref.*` or `table.*` instructions, declares a second table or a table that is not funcref, or has an element segment for a table other than 0, is refused at load (`TestReferenceTypesAreOff` loads small modules of each shape). Such modules are only emitted when the code or the target features ask for them. If your toolchain emits them, switch the feature off: for Rust, `-C target-feature=-reference-types` (or `-C target-cpu=mvp`). These tests use hand-built modules, not output of a real Rust, TinyGo or AssemblyScript build, so check your own build by installing it on a test server. Go `wasip1` guests are unaffected (their modules use one funcref table and none of these instructions). Mind the limits: the module must be instantiated within `memory_pages` and the 5 s start bound, and must not spin (the call is killed at the hook's timeout).
