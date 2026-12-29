---
title: The plugin manifest
nav_title: Manifest
description: Every field of the plugin.json file that describes a plugin, with its limits, defaults and the rules checked when it loads.
---

`plugin.json` is the plugin's **manifest**, the file that describes a plugin: its name, its version and what it needs. This page lists every field and every rule the server checks. To write your first one, follow [Build the hello plugin](hello-plugin.md).

The manifest sits at the root of the package next to `plugin.wasm`. The server validates it when the package is installed and again when it loads. The Go type is `sdk.Manifest` in `backend/pkg/sdk/manifest.go`, and its `Validate` method is the authority for everything on this page.

## Overview

A manifest that uses most fields:

```json
{
  "name": "leads",
  "version": "0.2.0",
  "sdk": "^0.11",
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
  "ui": { "title": "Leads", "entry": "index.html", "roles": ["owner", "editor"] },
  "limits": { "memory_pages": 256, "hook_timeouts_ms": { "render.page": 100, "entity.published": 5000 }, "max_instances": 4 },
  "settings_schema": { "type": "object", "properties": {} }
}
```

## Fields

| Field | Required | Meaning |
|---|---|---|
| `name` | yes | Matches `^[a-z][a-z0-9-]{1,39}$`. It becomes a URL segment, a schema suffix and a settings key. |
| `version` | yes | The plugin's own semantic version. |
| `sdk` | yes | The SDK range the plugin was built against, such as `^0.11` or `>=0.5 <0.9`. See [The sdk range](#the-sdk-range). |
| `description` | no | Free text shown in the admin. |
| `config` | no | A string map the guest reads with `guest.Config(key)` (`pdk.GetConfig`). Use it for fixed values; use `settings_schema` for values the owner edits. |
| `permissions` | no | Capabilities the plugin asks for. Unknown or duplicated names are refused. |
| `allowed_hosts` | no | Allowlist for `http.fetch` and `packages.inspect`. |
| `redirect_hosts` | no | Hosts a public route may redirect to (SDK 0.32: declare `^0.32`). At most 4 exact `https` hosts (no IP address), each also in `allowed_hosts`; public routes only, status `302`, `303` or `307`. An update that adds one needs owner confirmation. |
| `routes` | no | HTTP routes, at most 64. |
| `cron` | no | Scheduled calls, at most 16. |
| `redirect_paths` | no | Exact public paths the `request.redirect` filter is called for, at most 16 (SDK 0.22; declare `^0.22`, see [The sdk range](#the-sdk-range)). Paths are matched decoded: declare `/café`, not `/caf%C3%A9` (a `%` is refused). |
| `shares_identity` | no | Boolean, only with `access_provider` (SDK 0.32; declare `^0.32`). Lets plugins that hold `access.identity` get a per-plugin subject and the visitor's verified email through `access.visitor`. |
| `rewrite_provider` | no | Boolean, needs the `answers.rewrite` permission (SDK 0.37; declare `^0.37`). Marks the plugin as the site's source of better wording for the Answers page. |
| `page_paths` | no | Exact public paths the `render.page` filter is called for and that stay uncached, at most 16 (SDK 0.24; optional range bump, see [The sdk range](#the-sdk-range)). No trailing slash (except `/`); the request path is matched after the trailing slash is dropped. Otherwise the rules of `redirect_paths`; core paths are refused. Request paths, not pages: a locale-prefixed or alternate URL of the same content is not covered and is page-cached. |
| `page_query` | no | Query keys `render.page` reads, at most 16 (SDK 0.27; declare `^0.27`). Keys are `[A-Za-z0-9_-]`, 1 to 64 bytes. The host passes the first value of each declared key; a value over 256 bytes is dropped. |
| `page_path_prefixes` | no | Path prefixes `render.page` is called for and that stay uncached, at most 8 (SDK 0.27; declare `^0.27`). Each starts and ends with `/`; `/` and core paths are refused. `/item/` matches `/item/<x>`, not `/item`. A plugin declaring only prefixes is not called on other pages; a 404 under a prefix renders afresh and does not call the plugin, unless the plugin declares `page_path_fallback`. |
| `page_path_fallback` | no | Boolean (SDK 0.34; declare `^0.34`), needs a `page_path_prefixes` entry. A path under a prefix that resolves to no page renders the base page (`/item` for `/item/`) when the plugin's `render.page` result sets `path_found`; otherwise it is a 404. One plugin per prefix. |
| `entity_schema` | no | The one content type the plugin owns (SDK 0.27; declare `^0.27`): a slug matching `^[a-z]([a-z0-9]\|-[a-z0-9]){0,39}$`. Needs `entities.write.own`; `page`, `post`, `person` and `block` are refused; the package ships `schemas/<slug>.json`. |
| `entity_fields` | no | Attribute keys the plugin may write on its `entity_schema`, at most 16, each `[a-z][a-z0-9_]*` (SDK 0.27; declare `^0.27`). Needs `entity_schema`. |
| `request_headers` | no | Extra request header names passed to this plugin's routes (for example `Stripe-Signature`), at most 8. `Authorization`, `Cookie`, `Proxy-Authorization` and every header that carries the visitor's address are refused. The plugin page lists them. |
| `csp` | no | Hosts to add to your public pages' Content-Security-Policy: `script_src`, `connect_src`, `frame_src`, `img_src`, each at most 8 entries of the form `https://host` or `https://*.host`. No keywords, no `*`, no path or port. The owner sees them in the permission prompt and on the plugin page. Community plugins may only list `img_src`; anything else is refused at install with "Community plugins may only add image hosts." An update that adds a host asks the owner to confirm again. Hosts apply to the public pages only while the plugin is enabled; `script_src` and `connect_src` take effect, `img_src` and `frame_src` are no-ops while the site policy already allows every https image and frame. |
| `cookies` | no | Cookie names `render.page` and the plugin's public routes may read and set, at most 8. |
| `render_page` | no | `{ "full_blocks": true }` sends `render.page` whole blocks (SDK 0.9 and later). `{ "sections": ["<type>"] }` (SDK 0.32, up to 8 section types the plugin ships) also calls `render.page` on any page holding one of them; `page_paths` are optional for it. |
| `funcs` | no | Template functions, at most 64. |
| `ui` | no | An admin page shipped in `ui/`; `allow: ["camera"]` asks for the camera (SDK 0.22.2). |
| `runs` | no | Runs the owner can start, at most 8 (SDK 0.17 and later); see [Runs](#runs). |
| `builder_sources` | no | Data sources the plugin offers to the page builder, at most 8 (SDK 0.11 and later); items sources can declare `params` (0.20). |
| `emits` | no | Events the plugin publishes, at most 16 (SDK 0.35). Each is `{ "name": "<plugin>.<event>", "schema": {...} }`; the schema is limited to `type`, `properties`, `required`, `items`, `enum`, `maxLength` and `x-personal` and is at most 8 KiB. See [Hooks and events](hooks-and-events.md#events-between-plugins). |
| `subscribes` | no | Events of other plugins the plugin receives, at most 16 (SDK 0.35). Each needs an `on_event_<plugin>_<event>` export. |
| `license` | no | `""` (default) or `"commercial"` (SDK 0.26). A commercial plugin runs only on a host whose edition holds a plugin key, is signed by that key and is entitled to the plugin. Declare `^0.26` or later; see [The sdk range](#the-sdk-range). |
| `limits` | no | Resource limits; every field is optional. |
| `settings_schema` | no | JSON Schema (draft 2020-12) for the plugin's settings. |

## The sdk range

The range uses npm rules: `>=x`, `>x`, `<=x`, `<x`, `=x`, a bare version, `^x` and `~x`, and several comparators separated by spaces must all hold. Before 1.0 a caret stops at the next minor, so `^0.8` contains `0.8.x` only.

A plugin that uses `csp`, `request_headers`, `translation_of`, `changeset.media.alt` or shipped content types must declare `^0.18`: an older host ignores those fields without an error. `page_paths` does not force a range bump, but an older host ignores it and calls the `render.page` filter on every page, so a plugin that keeps a lower range must still check `p.Path` in its filter to stay correct there; declare `^0.24` to rely on the host doing the scoping.

A plugin that uses `standing_approval.create.link_fields` declares `^0.28`: an older host ignores the field.

A plugin that sends `status` on `changeset.entity.upsert` declares `^0.28.1`: a 0.28.0 host refuses the unknown member. `status` applies when the upsert creates an entry and is ignored for an entry the key already maps to.

A plugin that asks for `comments.identity` declares `^0.29`: an older host refuses the unknown permission. A plugin that asks for `data.seal` declares `^0.30` for the same reason.

A plugin that asks for `access.read` or `access.identity`, or sets `shares_identity`, declares `^0.32`: an older host refuses the unknown permission or field. A plugin that sets `page_path_fallback` declares `^0.34`: an older host refuses the `^0.34` range, and a host below 0.34 ignores the field itself.

A plugin that uses `page_query`, `page_path_prefixes`, `entity_schema` or `entity_fields`, or asks for `client.key`, `entities.write.own` or `comments.moderate`, declares `^0.27`: an older host ignores the fields and refuses the permissions.

A plugin that uses `redirect_paths`, the `request.redirect` filter or its `limits.hook_timeouts_ms` key must declare `^0.22`, so that an older host refuses it instead of silently dropping the redirects.

The server serves SDK `0.30.0` (`sdk.Version` in `backend/pkg/sdk/version.go`) and also plugins built for `0.5.0` to `0.29.0` (`sdk.CompatibleWith`). It refuses a plugin whose range contains neither the current version nor one in that list. So `"sdk": "^0.8"` loads because `0.8.0` is in the list. A new plugin declares `^0.11` until your users run Hatamoto `v0.31.0` (the release that ships SDK 0.12.0), then `^0.12`. The `site.scripts` permission belongs to SDK 0.12.0, but the range you declare does not gate it: hosts from v0.30.0 accept it under any range and enforce it, older hosts reject it as unknown. Declare `^0.22.2` for the camera: `^0.22` also matches a 0.22.1 host. A plugin that asks for `entities.filter` declares `^0.23`, because an older host refuses the unknown permission name. A plugin that asks for `comments.read` declares `^0.25` for the same reason. A plugin with `"license": "commercial"` declares `^0.26` or later: a host older than 0.26 ignores the field, so install refuses a commercial plugin whose range admits one. (SDK releases are plain `vX.Y.Z` tags in the public SDK repository.)

## Permissions

The permission names are the constants in `backend/pkg/sdk/permissions.go`. The list is fixed and an unknown name is a load error. The write permissions `entities.write`, `terms.write`, `menus.write`, `media.write` and `redirects.write` were removed in SDK 0.17 (Hatamoto 1.1): a manifest that lists one is refused with a message naming the `changeset.*` function that replaces it. Runs need no permission. What each permission unlocks is listed on [The host API](host-api.md#permissions).

```text
entities.read  terms.read  menus.read  media.read
redirects.read  forms.read  comments.read
settings  log  mail.send  http.fetch  http.fetch.any  kv  db
builder.data  builder.island  site.scripts
entities.filter
client.key  entities.write.own  comments.moderate  comments.identity
data.seal  events.personal  answers.rewrite
access.read  access.identity
```

Five of them are warning permissions (SDK 0.27, `comments.identity` from SDK 0.29 and `access.identity` from SDK 0.32; declare `^0.27`, `^0.29` or `^0.32`):

- `client.key`: pseudonymous keys for each visitor's address and network.
- `entities.write.own`: creates, edits and deletes entries of the one content type in `entity_schema`, published at once.
- `comments.moderate`: marks comments on that content type dead or restores them and sets their order.
- `comments.identity` (SDK 0.29, declare `^0.29`): signs visitors in as commenters with accounts the plugin manages, with no email. Needs `comments.read` and `entity_schema`.
- `access.identity` (SDK 0.32, declare `^0.32`): gives the plugin a per-plugin id and the verified email of the signed-in visitor, when the site's access provider sets `shares_identity`. Calling `access.visitor` also needs `access.read`.

The manifest only lists what the plugin asks for. The owner decides what it gets, and a plugin always loads even with nothing granted.

## allowed_hosts

The list only matters when `http.fetch` or `packages.inspect` is granted. Entries are an exact host, `*.suffix` (subdomains only, not the apex), `host:port`, or `*`. Without a port only 80 and 443 are allowed, `*` included, so `*:8443` lists a port explicitly. An empty entry is refused.

`*` means any public address. It is valid only when the plugin also lists `http.fetch.any`, and `http.fetch.any` in turn needs `http.fetch`. The pair exists for plugins that call addresses the owner types in (a plugin that pings URLs the owner configures). The permission prompt shows it as a warning, and an update that newly asks for it needs the owner's confirmation and clears the plugin's grants. The address guard still refuses private, loopback and link-local addresses whatever the list says.

## routes

Each route has a `method` (GET, POST, PUT, PATCH or DELETE), a `path` that starts with `/` and uses `net/http` patterns (`/leads`, `/leads/{id}`, `/files/{rest...}`), an optional `public` flag and an optional `roles` list of `owner`, `editor` or `viewer`. `viewer` is accepted for forward compatibility, but no account has that role today, so such a route is reachable only by the other roles you list.

- A non-public route is served at `/api/v1/p/<plugin>/<path>` behind admin authentication and CSRF protection. With no `roles` it is owner only. API keys cannot reach it.
- A `public` route is served at `/p/<plugin>/<path>` for anonymous callers, rate limited per client address (10 requests/s, burst 30 by default; the operator sets them with `HATAMOTO_PLUGIN_PUBLIC_RATE` and `HATAMOTO_PLUGIN_PUBLIC_BURST`). A public route may not list `roles`.
- Two routes that overlap, or a malformed pattern, make the manifest invalid.

How a route is called and answered is on [Data, routes and cron](data-routes-cron.md#routes).

## cron

`{ "name": "digest", "every": "15m" }` calls the export `on_cron_digest`. `name` matches `^[a-z][a-z0-9_]{0,31}$` and must be unique. `every` is a Go duration of at least one minute.

## cookies and funcs

Cookie names match `^[A-Za-z0-9_-]{1,64}$`. Names that start with `hatamoto_`, `__Host-`, `__Secure-` or `hmp_` (compared case-insensitively) are reserved and refused. The browser cookie is stored as `hmp_<plugin>_<name>`. The same list lets the plugin's public routes read and set these cookies (see [Data, routes and cron](data-routes-cron.md)).

Each func name matches `^[a-z][a-z0-9_]{0,31}$`, is unique, and is called from a theme as `plugin_<name>_<func>`. See [Admin pages and templates](admin-pages-and-templates.md).

## ui

`title` is 1 to 40 characters and is the label of the plugin page's first tab and its page heading. `entry` is a relative `.html` path under `ui/` (default `index.html`; no `..`, no `//`). `roles` lists who may open the page, `owner` and `editor` only. Empty means owner only. `allow` may list `"camera"` (SDK 0.22.2): the owner must also tick the camera switch on the plugin's Permissions tab before the page may call `hatamoto.camera.capture()`. A plugin that relies on it declares `^0.22.2`, because `^0.22` also matches a 0.22.1 host, which ignores `allow`. The viewer role is valid on routes but not on the admin page.

## builder_sources

Each entry declares one data source that the page builder can bind to, answered by the `builder.data` filter (see [Hooks and events](hooks-and-events.md#builder-data)). Declaring any source needs the `builder.data` permission in `permissions`.

| Key | Rule |
|---|---|
| `name` | Matches `^[a-z][a-z0-9_-]{0,31}$`, unique in the plugin. In the builder the source is `ext.<plugin>.<name>`. |
| `label` | 1 to 60 characters, shown in the editor. |
| `kind` | `value` (one string for a field) or `items` (a list for a loop). |
| `class` | For `value` sources only: `text` (the default), `url` or `image`. |
| `params` | For `items` sources only: at most 8 typed filters (SDK 0.20 and later). |

### params

Each param is one filter a query loop can set. The host checks the values and sends the valid ones as `params` on the `builder.data` request.

| Key | Rule |
|---|---|
| `name` | Same shape as a source name, unique in the source. |
| `label` | 1 to 60 characters, shown in the editor. |
| `type` | `text`, `select`, `bool` or `number`. |
| `options` | `select` only, 1 to 50 entries of `{ "value", "label" }`. Values are unique, non-empty and at most 200 bytes; `label` defaults to the value and is at most 60 characters. Other types take none. |

A manifest that breaks a rule, or puts `params` on a `value` source, is refused at load. Values are dropped when they do not fit: unknown names, text over 200 bytes, a select value outside the options, a wrong type, empty text and `false`. A number arrives as a float64. When nothing survives, the request has no `params` and is identical to one for a source without params. Treat the request `id` as opaque (it gains a `:p<hash>` suffix when params are present). Declare `"sdk": "^0.20"`.

## limits

| Field | Default | Allowed | Meaning |
|---|---|---|---|
| `memory_pages` | 256 (16 MiB) | 64 to 1024 | Cap on each wasm linear memory, in 64 KiB pages. A standard Go guest needs 64 to start. |
| `hook_timeouts_ms` | 250 for filters and template funcs (20000 for `answers.rewrite`), 10000 for everything else | each value 1 to 10000 (`answers.rewrite`: 1 to 45000) | Milliseconds per call, keyed by hook name, `http_handle`, `on_cron_<job>` or `func_<name>`. |
| `max_instances` | 4 | 1 to 16 | Concurrent calls and so live instances. |
| `max_output_bytes` | 1 MiB | up to 4 MiB | Largest output of one call. |

A timeout of `0` is refused because a guest without a deadline cannot be stopped. Omit the key to get the default. An unknown key is refused: a hook key must be a built-in hook name, a `on_cron_<job>` key must name a declared job and a `func_<name>` key a declared func. The timeout covers the guest's run only. Waiting for a free instance slot (2 seconds for filters and funcs) and starting a cold instance (at most 5 seconds) are bounded separately.

Worst-case memory is `max_instances x memory_pages x 64 KiB x 2`, because the guest module and Extism's kernel module each get the cap. Lower these numbers for small plugins.

Two limits are not in the manifest. The module file `plugin.wasm` may be at most 64 MiB. A Go guest costs about 0.5 ms per hook call, so keep payloads small and handle only the hooks you need.

## settings_schema

A JSON Schema object backs the admin's settings form and the endpoints `GET` and `PUT /api/v1/plugins/{name}/settings`. The guest reads the stored values with the `settings.get` host function (permission `settings`), with the schema's `default` values merged in. A property with `"writeOnly": true` is never returned by the API or the form, which makes it suitable for secrets. An empty value keeps the stored one. A write-only value is stored sealed and only the plugin can read it back; after the server secret changes, the owner enters it again on the Settings tab. This applies to top-level properties only. The gtm plugin shows the shape:

```json
"settings_schema": {
  "type": "object",
  "properties": {
    "container_id": {
      "type": "string",
      "title": "Container ID",
      "description": "From tagmanager.google.com, e.g. GTM-ABC1234. Leave empty to turn the tag off.",
      "pattern": "^(|\\s*[Gg][Tt][Mm]-[A-Za-z0-9]{4,12}\\s*)$",
      "maxLength": 32
    }
  }
}
```

## Version compatibility notes

Older plugins keep working, with these changes to be aware of:

- **0.7:** the `locale` field of `HeadContext` and `SitemapURLs` became `language`. Plugins built for `^0.5` or `^0.6` load but see an empty `locale`.
- **0.8:** `sitemap.urls` became additions only; a refused host call answers `capability_denied` (it was `permission_denied`); and `limits.hook_timeouts_ms` replaced `limits.timeout_ms`, which is now ignored.
- **0.9:** `render.page` sends slim blocks. A plugin built for an older range keeps receiving whole blocks, and `render_page.full_blocks` opts a newer plugin in.
- **0.10:** the entity host functions gained `parent_id`, `path` and `url`. Purely additive.
- **0.11:** the `builder.data` filter, the `builder.data` and `builder.island` permissions and the `builder_sources` field. Purely additive.
- **0.12:** the `site.scripts` permission: a plugin's browser JavaScript is served only once it is granted. This is not purely additive: an installed plugin's JavaScript stops being injected until the owner grants `site.scripts`, whatever `sdk` range it declares. Enforcement reached hosts in v0.30.0. Declare the permission and ask owners to grant it. Which range to declare is covered in [The sdk range](#the-sdk-range).
- **0.13:** entity payloads carry `locale` (`EntityRef`, `EntityEvent`, `EntitySummary`, `EntityDraft`). Purely additive.
- **0.14:** `FormSubmittedEvent` carries `attribution` (first and last touch). Purely additive.
- **0.15:** locale support: `locale` and `segment` on `HeadContext`, `segment` and `file` on `SitemapURLs`, `translation_group` on entities, `translation_of` on `entities.create`, the `entities.translations` host function and locale-prefixed paths in `entities.get` (the prefix is read only for a plugin whose range requires 0.15 or later). Additive for plugins built for 0.14 or older, which keep creating entities without `locale` (the site language). A plugin declaring 0.15 or later must pass `locale` to `entities.create` on a multi-locale site for schemas that have translations.
- **0.16:** the `render.site_graph` filter. Purely additive.
- **0.17 (breaking, Hatamoto 1.1):** content writes move into runs and changesets. The five `*.write` permissions and the twelve direct write functions (`entities.create`, `entities.update`, `entities.set_status`, `entities.delete`, `terms.save`, `terms.delete`, `menus.save`, `menus.add_item`, `menus.delete_item`, `media.upload`, `redirects.create`, `redirects.delete`) are removed. Added: the `runs` field, the `on_run_step` export, the run, upload, buffer and changeset host functions (see [The host API](host-api.md#runs-and-changesets)) and the error codes `phase_denied` and `not_owned`. A plugin that requests a removed permission is refused at load.
- **0.18 (additive over 0.17):** `request_headers` and `csp` in `plugin.json`, declared cookies on public routes, `translation_of` on `changeset.entity.upsert`, `caption` and `credit` on `changeset.media.attach`, `changeset.media.alt`, public content reads in the run fetch phase, and content types shipped as `schemas/<name>.json`.
- **0.29:** `comments.identity` permission, the `comments.identity.ensure` and `comments.identity.revoke` host functions and the `commenter_session` route response field. Purely additive; an older host refuses the permission.
- 0.35: the `emits` and `subscribes` fields, the `events.emit` host function and the `events.personal` permission. Purely additive; a manifest that uses them and admits 0.34 is refused, so declare `^0.35`.
- 0.39: the `form.submission.purged` action and the `form.submit.before` filter, both for plugins that hold `forms.read`. Purely additive; an older host never calls the exports, so declare `^0.39`.
- 0.37: the `answers.rewrite` filter, the `answers.rewrite` permission and the `rewrite_provider` field. Purely additive; a manifest that uses them and admits 0.36 is refused, so declare `^0.37`.
- **0.30:** the `data.seal` permission and the `data.seal` and `data.open` host functions. Purely additive; an older host refuses the permission.
- **0.28:** `standing_approval.create.link_fields`: up to 8 plain `format: uri` keys that may each hold one `https://` link in an automatic create. Purely additive; an older host ignores the field and such creates wait for review.
- **0.27:** `page_query` and `page_path_prefixes`: `render.page` gets the first value of each declared query key and is called, uncached, under the declared path prefixes. Purely additive; an older host ignores both fields.
- **0.24:** the `page_paths` field: a `render.page` plugin is called, and kept out of the page cache, only for the exact paths it declares. Purely additive; an older host ignores it.
- **0.23:** the `entities.filter` permission: a plugin's `entity.before_save` filter is registered only while the owner holds it. This is not purely additive: a plugin built for `^0.22` or older has its filter run only with the grant, whatever `sdk` range it declares. Plugins installed before the permission existed keep it once (recorded at the first start of this version, granted when each is next loaded); a plugin installed or updated afterwards must ask. An update that widens access or changes the signer clears grants, including a kept `entities.filter`; the author then ships a manifest that asks for it. Add `entities.filter` to `permissions` and declare `^0.23`.

## Runs

`runs` declares the jobs an owner can start. Each entry is `{ "name", "title", "inputs"?, "stages", "proposes"?, "suggests"? }`:

- `name` follows the same pattern as other identifiers and is unique in the plugin; `title` is required.
- `inputs` (at most 16) are `{ "name", "label", "type"?, "required"?, "options"? }`; `type` is `text` (the default), `url`, `number`, `bool` or `select`.
- `stages` must be exactly `["fetch", "transform"]`.
- `proposes` lists the proposal kinds the run may submit: `site_settings`, `url_patterns`, `home_page`, `menu_location`.
- `suggests` (optional, SDK 0.32: declare `^0.32`) is a list of `{ "schema", "fields" }`: the content types whose entries the run may suggest edits to, and the top-level attribute keys it may suggest (1 to 32 distinct keys per type). It needs the `entities.read` permission. The owner accepts or declines each suggestion on the run's review screen.
- `cron` (optional) names a job in the `cron` block. When it fires, the run starts instead of `on_cron_<job>`. It needs `standing_approval`.
- `standing_approval` (optional) is `{ "fields", "schemas", "max_per_hour"? }`: `fields` are the attribute keys the run may change and `schemas` the content type slugs it applies to (each 1 to 16, an identifier or a content type slug with dashes, at most 40 bytes; a dashed slug needs `^0.27.1`); `max_per_hour` is 0 to 200 and 0 means 200. An optional `create` (`schemas`, `max_per_hour`, and `link_fields`: up to 8 plain `format: uri` keys that may each hold one `https://` link in an automatic create, SDK 0.28) lets it publish new entries too. A run with a `standing_approval` takes no `inputs`. `read_store?` (SDK 0.32, declare `^0.32`) is a boolean: when true, the cron started run may read the plugin's own storage in the transform phase. A host without run reads ignores it and the run keeps `phase_denied`; after upgrading, the owner turns automatic updates off and allows them again to grant the reads. The owner approves it on the **Automatic updates** tab. A price-only update must resend `slug`, `name` and `parent` unchanged. See [Data, routes and cron](data-routes-cron.md#update-content-on-a-schedule-standing-approvals).

A plugin with `runs` must export `on_run_step`, or it is refused at load. Its timeout is 10 seconds by default and can be set in `limits.hook_timeouts_ms["on_run_step"]`. How a run works is on [The host API](host-api.md#runs-and-changesets).

## Limits and errors

Every rule above is checked by `Validate`, and a broken rule refuses the whole manifest with a message that names the plugin and the field, for example `sdk: plugin "leads": unknown permission "kv.read"`. `hatamoto plugin pack` runs the same check, so a package it writes always has a valid manifest.
