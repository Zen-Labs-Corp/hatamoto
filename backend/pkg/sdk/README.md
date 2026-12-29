# Hatamoto Plugin SDK

`hatamoto.dev/sdk` is the plugin contract: hook names and
payload types (`events.go`, `hooks.go`), the `plugin.json` manifest
(`manifest.go`) and the export-name rules of the WASM ABI. The root package depends
on nothing but the standard library, never imports Hatamoto core packages, and the
module has its own `go.mod`.

```sh
go get hatamoto.dev/sdk@v0.38.0
```

Releases are plain `vX.Y.Z` tags of this repository, where `X.Y.Z` is the `Version`
constant in `version.go`. This repository is a one-way export of the `backend/pkg/sdk`
directory of the Hatamoto core repository, which stays the source of truth, so
changes are made upstream in Hatamoto core and exported here. Report SDK bugs and
send proposals as issues or pull requests on this repository
([github.com/Zen-Labs-Corp/hatamoto-sdk](https://github.com/Zen-Labs-Corp/hatamoto-sdk));
a pull request is applied upstream and arrives back in the next release.

`hatamoto.dev/sdk/guest` is the Go guest layer: a thin wrapper
over the Extism Go PDK (`github.com/extism/go-pdk`, the module's only dependency) that provides
`OnAction` / `OnFilter` registration and the JSON plumbing. It only builds the
PDK side for `GOOS=wasip1`.

Everything about writing a plugin (export names, JSON schemas of every payload,
manifest, limits, the Go quick start) is in the plugin documentation on
<https://hatamoto.dev/docs> (the plugin API reference ships with Hatamoto core). The first-party plugins
[gtm](https://github.com/Zen-Labs-Corp/hatamoto-first-party/tree/main/plugins/gtm) and
[searchconsole](https://github.com/Zen-Labs-Corp/hatamoto-first-party/tree/main/plugins/searchconsole) are real
examples built on this module.

## Versioning

Semantic, with the pre-1.0 rules in [STABILITY.md](STABILITY.md):
while the SDK is 0.x a minor release may change behaviour, but only after the change was announced as a
deprecation notice in an earlier SDK minor and recorded in the release notes. A patch never breaks a covered surface, except a security exception, which says so in its
release note and advisory. `Version` is the current version; `CompatibleWith` lists every
earlier 0.x minor from 0.5.0, and a host keeps serving all of them until the SDK reaches 1.0. A plugin declares the oldest range it
needs in `plugin.json` (the examples in the core repository declare `^0.8` or `^0.11`, so older hosts still load them); a host refuses a plugin whose range matches neither.

| SDK | Change |
|---|---|
| 0.39.0 | Additive over 0.38: the `form.submission.purged` action (`sdk.FormSubmissionPurged`, `FormSubmissionPurgedEvent`), which names the ids of form submissions that were deleted, purged after their retention period or removed with their form, and the `form.submit.before` filter (`sdk.FormSubmitBefore`, `FormSubmitBeforeEvent`), which lets a plugin refuse a validated submission with `guest.Reject` before it is stored. Both need `forms.read`. A plugin that relies on them declares `^0.39`; an older host never calls the exports. Existing plugins are unaffected. |

| 0.38.0 | Additive over 0.37: the optional `private` member of `changeset.media.attach` (`sdk.MediaAttach.Private`), which stores the file in the private media store from the start, with no public URL; it needs the `media.private` permission. A plugin that sends it declares `^0.38`; an older host refuses the unknown member. Existing plugins are unaffected. |
| 0.37.0 | Additive over 0.36: the `answers.rewrite` filter (`sdk.AnswersRewriteF`, `AnswersRewriteValue`, the `MaxRewrite*` limits), the permission `answers.rewrite` and the manifest field `rewrite_provider`, which let one plugin offer better wording for the sentences an editor sends from the Answers page. A plugin that relies on them declares `^0.37`; an older host ignores the field, and a manifest that uses them and admits an older version is refused. Existing plugins are unaffected. |
| 0.36.0 | Additive over 0.35: the optional `private` member of `mail.send` (`sdk.MailSendArgs.Private`), which keeps the body out of the site's email log and masks the recipients there. A plugin that sends it declares `^0.36`; an older host refuses the unknown member. Existing plugins are unaffected. |
| 0.35.0 | Additive over 0.34: the manifest fields `emits` and `subscribes`, the host function `events.emit`, the permission `events.personal` and the `on_event_<plugin>_<event>` export, which let one plugin publish events that other plugins receive. |
| 0.34.0 | Additive over 0.33: the manifest field `page_path_fallback` and the `render.page` members `base_path`, `path_found` and `title`, which let a plugin answer a path under its page prefix that has no page. A plugin that relies on them declares `^0.34`; a host below 0.34 ignores the field, and a manifest that declares it and admits 0.33 is refused. Existing plugins are unaffected. |
| 0.33.0 | Additive over 0.32: the `access.gate` filter (`sdk.AccessGate`, `AccessGateValue`, `GatePlan`, the `MaxGate*` limits), which lets the access provider supply plans, prices, trial, the viewer's plan and the checkout and signup actions for the gate. A provider that relies on it declares `^0.33`, which an older host refuses. Existing plugins are unaffected. |
| 0.32.0 | Additive over 0.31: the permission `forms.files.link`, the host function `forms.file_link` and the optional `headers` member of `mail.send` (`List-Unsubscribe`, `List-Unsubscribe-Post`). A plugin that relies on them declares `^0.32`, which an older host refuses. Existing plugins are unaffected. |
| 0.31.0 | Additive over 0.30: the optional manifest field `access_provider`, which marks a plugin as the site's access provider, and the `access.check` filter, which asks that plugin whether a visitor may read an entry that requires an access level. A plugin that relies on them declares `^0.31`, which an older host refuses. A provider that declares a lower range loads on an older host that never calls `access.check`. Existing plugins are unaffected. |
| 0.30.0 | Additive over 0.29: the permission `data.seal` (not a warning permission) and the host functions `data.seal` and `data.open`, which seal a plugin's own values with a key derived from the server secret. Hatamoto implements them from v1.4.7. A plugin that relies on them declares `^0.30`: an older host refuses the unknown permission, so the plugin never runs where they are missing. Existing plugins are unaffected. |
| 0.29.0 | Additive over 0.28: the permission `comments.identity` (a warning permission; the manifest must also hold `comments.read` and declare `entity_schema`), the host functions `comments.identity.ensure` and `comments.identity.revoke`, and the `commenter_session` field of a public route response, which let a plugin sign visitors in as commenters it vouches for (an account of its own, no email). A plugin that relies on them declares `^0.29`: an older host refuses the unknown permission. Existing plugins are unaffected. |
| 0.28.1 | Additive over 0.28.0: `changeset.entity.upsert` takes `status` (`draft` or `published`, default draft); a create that a standing approval's create rule allows is published with it, and anywhere else it waits for review. It applies only to a create and is ignored for an entry the key already maps to. A plugin that sends it declares `^0.28.1`, because a 0.28.0 host refuses the unknown member. |
| 0.28.0 | Additive over 0.27: the manifest field `standing_approval.create.link_fields` (at most 8 top-level keys of plain `format: uri` fields of the create schemas; in an approved run's automatic creates each may hold one strict `https://` link, and the owner sees the fields on the approval line). A plugin that relies on it declares `^0.28`: an older host ignores the field and its creates with links wait for review. |
| 0.27.1 | Additive over 0.27.0: `standing_approval.schemas` and `standing_approval.create.schemas` accept content type slugs (the `entity_schema` rule: dashes, no underscores, at most 40 bytes) as well as identifiers (what 0.27.0 accepted, for example `calendar_event`); `fields` keep the identifier rule. A plugin that names a dashed slug declares `^0.27.1`, because a 0.27.0 host refuses the manifest. |
| 0.27.0 | Additive over 0.26: the manifest fields `page_query` (at most 16 keys handed to `render.page`), `page_path_prefixes` (at most 8 path prefixes that narrow `render.page` like `page_paths`), `entity_schema` + `entity_fields` (the one schema a plugin may write); the permissions `client.key`, `entities.write.own` and `comments.moderate` (all three warning permissions); the host functions `entities.create|update|delete`, `comments.mark_dead|restore|set_rank|set_viewer|by_author|subtree`; the `comment.updated` action and `comment.draft` filter; `commenter_key`, `addr_key` and `net_key` on `PageContext` and `HTTPRequest`. A plugin that relies on any of them declares `^0.27`: an older host ignores the fields and refuses the new permissions. |
| 0.26.0 | Additive over 0.25: manifest field `license` (`""` or `"commercial"` for a new install; when loaded, anything but exact `"commercial"` is a normal plugin). A commercial plugin installs and runs only on a host whose edition registered a plugin key, is signed by that key and is entitled; a plugin that sets it declares `^0.26`, because an older host ignores the field. |
| 0.25.0 | Additive over 0.24: permission `comments.read`; actions `comment.created`, `comment.approved`, `comment.spam` and `comment.deleted` (`CommentEvent`, no email, hash, IP address, user agent, spam score or raw body); filter `comment.check` (`CommentCheck`: `body`, `link_domains`, `body_hash` in, `score` 0 to 100 and `reasons` out; it may only add to the spam score and any failure holds the comment); host functions `comments.thread` and `comments.counts` (approved comments only). Nothing is delivered without the grant; a plugin that asks for it declares `^0.25`. |
| 0.24.0 | Additive over 0.23: manifest field `page_paths` (up to 16 exact public request paths, no trailing slash except `/`, otherwise the shape rules of `redirect_paths`, reserved core paths refused by the host). A `render.page` plugin that declares it is called only for those paths and only they are uncached; without it the filter stays site-wide. Request paths, not pages: locale or alternate URLs are not covered and are page-cached. Older hosts ignore the field and call the filter on every page, so check `p.Path` in the filter unless you declare `^0.24`. |
| 0.23.0 | Permission `entities.filter` (not purely additive: a `^0.22` plugin's filter runs only with the grant). A plugin's `entity.before_save` filter is registered only while the owner holds it; a plugin that asks for it declares `^0.23`. |
| 0.22.2 | Additive over 0.22.1: the `ui` manifest block gains `allow` (`camera`); with the owner's `ui.allow:camera` grant the admin page may call `hatamoto.camera.capture()`. Adds `AdminUI.Allow`, `UIAllowCamera`, `PermUICamera`, `ValidGrant` and `Manifest.Asked`. |
| 0.22.1 | Additive over 0.22.0: `permissions()` returns `mail` (`{recipients_per_hour}`) for a plugin granted `mail.send`, the owner-set mail quota (default 360, 1 to 3600). Adds the `PermissionsResult` and `MailQuota` types. |
| 0.22.0 | Additive over 0.21: filter `request.redirect` and manifest field `redirect_paths` (up to 16 exact public paths). For GET and HEAD requests to a declared path the plugin gets `RedirectContext` (`path`, `query`, its declared `cookies`, the visitor's `country`) and may answer with a same-site 302 or 307 and declared cookies, before routing and the page cache. Fail open. A run's `standing_approval` may also carry an optional `create` rule (`{schemas, max_per_hour}`) that lets an approved run publish new entries of those schemas by itself. |
| 0.21.0 | Additive over 0.20: permission `packages.inspect` and host function `packages.inspect` (`{url, signer_key?}` returns `InspectResult`: kind, name, version, `sha256`, size, signer id, `signature_ok`, manifest summary and `problems`); new types `InspectRequest` and `InspectResult`; new package `hatamoto.dev/sdk/registry` (index types, `SignIndex`, `KeyID`; standard library only); `guest.PackagesInspect`. Existing plugins are unaffected. |
| 0.20.0 | Additive over 0.19: `entities.get` and `entities.list` return each entity's `terms` (`[{kind, slug, name}]`) to a plugin whose range requires 0.20 and that holds `terms.read`, and `entities.list` takes a `term` filter (`{kind, slug}`, exact term). New types `EntityTerm` and `EntityTermFilter`. Other plugins see the same results as before. |
| 0.19.0 | Go 1.27 is the SDK floor. The SDK uses the JSON v2 packages; `json.RawMessage` is an alias of `jsontext.Value` in Go 1.27, so types naming `jsontext.Value` are source compatible. Wire bytes are unchanged, also for plugin types the guest marshals (the v1 `omitempty`, `time.Duration`, byte-array and method behaviours are pinned, and the guest reads them back the same way); a struct with two fields sharing a JSON name now fails to marshal |
| 0.18.0 | Additive over 0.17: `request_headers` and `csp` in `plugin.json`, declared cookies on public routes, `translation_of` on `changeset.entity.upsert`, `caption` and `credit` on `changeset.media.attach`, `changeset.media.alt`, public content reads in the run fetch phase, content types shipped as `schemas/<name>.json`. Purely additive |
| 0.17.0 | Runs. The 12 direct write host functions (`entities.create`, `entities.update`, `entities.set_status`, `entities.delete`, `terms.save`, `terms.delete`, `menus.save`, `menus.add_item`, `menus.delete_item`, `media.upload`, `redirects.create`, `redirects.delete`) and the five `*.write` permissions are removed; a manifest asking for one is refused. A plugin declares a `runs` block and exports `on_run_step`; `run.*`, `upload.read`, `buffer.*`, `media.import_url`, `site.info`, `entities.slug_taken` and `changeset.*` stage content into a changeset the owner publishes. New error codes `phase_denied` and `not_owned`; guest wrappers in `guest`. A break for plugins that wrote content |
| 0.16.0 | `render.site_graph` filter (`SiteGraph`): add keys to the Organization, LocalBusiness and WebSite nodes of the site graph and append nodes. Purely additive |
| 0.15.0 | `locale` and `segment` on `HeadContext`, `segment` and `file` on `SitemapURLs`, `translation_group` on entities, `translation_of` on `entities.create`, `entities.translations`, locale-prefixed `entities.get` paths (only for plugins requiring 0.15 or later). Additive for plugins on 0.14 or older; a plugin declaring 0.15 or later must pass `locale` to `entities.create` on a multi-locale site |
| 0.14.0 | `attribution` (first and last touch) on `FormSubmittedEvent`. Purely additive |
| 0.13.0 | `locale` field on the entity payloads (`EntityRef`, `EntityEvent`, `EntitySummary`, `EntityDraft`). Purely additive |
| 0.12.0 | `site.scripts` permission: a plugin's browser JavaScript (`assets/plugin.js`) is served and injected only once it is granted |
| 0.11.0 | `builder.data` filter + permission and `builder_sources` manifest field: plugin data sources (values and item lists) for the page builder |
| 0.10.0 | Entity host functions: `parent_id` on create/update, `parent_id`/`path`/`url` on Entity, `entities.get` by `path` or `parent_id`+`slug`(+`schema_slug`) |
| 0.5.0 | Native Go plugins removed. Plugins are sandboxed WASM modules; payloads are JSON with snake_case fields; `guest` package added; no `pgx` or router types |
| 0.4.0 and earlier | Native, compiled-in plugins (gone) |

## Test

```sh
go vet ./... && go test ./...
GOOS=wasip1 GOARCH=wasm go vet ./guest
```
