# Plugin SDK changelog

Version history of the plugin SDK `hatamoto.dev/sdk`, newest first. The current contract is [PLUGIN_API.md](PLUGIN_API.md); the compatibility promises are in [STABILITY.md](../STABILITY.md). Minor versions are additive unless an entry says otherwise; before 1.0 a breaking change bumps the minor.

## 0.39.0

New: the `form.submission.purged` action (`sdk.FormSubmissionPurged`, export `on_form_submission_purged`, payload `sdk.FormSubmissionPurgedEvent` with `form_id`, `form_slug`, `submission_ids` and `reason`). It fires after stored submissions were removed: `deleted` (one submission deleted), `purged` (removed at the end of the form's retention period) or `form_deleted` (removed with the form). The payload holds ids only, never answers, address or user agent, so a plugin that keeps its own copies can delete them. A bulk removal fires one event per form, with a capped number of ids. It reaches only plugins granted `forms.read`.

New: the `form.submit.before` filter (`sdk.FormSubmitBefore`, export `filter_form_submit_before`, value `sdk.FormSubmitBeforeEvent` with `form_id`, `form_slug`, `fields` and `source_path`). It runs after a public submission passed validation and before it is stored, mailed or sent to webhooks. Return `guest.Reject(reason)` to refuse it: the visitor gets HTTP 422 with the reason, or the form error on a plain form post. Changes to the fields are ignored. Any other error, trap or timeout is logged and the submission goes on. The value carries no address or user agent. It reaches only plugins granted `forms.read`, and the host calls it only when a plugin registered it, so a site without such a plugin behaves as before. A plugin that relies on either hook declares `^0.39`; an older host never calls the exports. The host reports `0.39.0`.

## 0.38.0

New: the optional `private` member of `changeset.media.attach` (`sdk.MediaAttach.Private`). With it the file is stored in the private media store from the start: it has no public URL, `/media/<path>` answers 404, and it is served only through a link from `media.sign` (`/-/pm/<token>`, with Range support, so an `<audio>` element can seek). The call needs the `media.private` permission, otherwise it fails with `capability_denied`, and without a private store it fails with `unavailable`. A manifest that admits SDK 0.37 is refused at call time, so a plugin that sends the member declares `^0.38`. Files attached before stay as they are. Until the owner publishes, the imported bytes wait as a staged copy under `<tenant>/staged/`, which `/media` does not serve; a public-read bucket prefix would still expose it. Do not roll the core back below 0.38 while changesets with private media are staged: an older core ignores `private` and would publish the file as public. The host reports `0.38.0` (see [PLUGIN_API.md](PLUGIN_API.md#creating-a-private-file-sdk-038)).

## 0.37.0

New: the `answers.rewrite` filter (`sdk.AnswersRewriteF`, value `sdk.AnswersRewriteValue` with `sdk.RewriteSentence` in and `sdk.RewriteText` out), the permission `answers.rewrite` (`sdk.PermAnswersRewrite`) and the manifest field `rewrite_provider` (`sdk.Manifest.RewriteProvider`). They let one plugin offer better wording for the sentences an editor sends from the Answers page. The host sends at most 20 sentences of at most 600 bytes and takes back plain-text rewrites of at most 1200 bytes each, by sentence id. The hook timeout key `answers.rewrite` has its own range, 1 to 45000 ms, default 20000; every other key stays at 10000. The filter fails closed: any error, trap, timeout, open breaker or malformed answer gives no rewrite. Only one plugin may provide it: with two qualifying plugins the host has no source. A manifest that uses the field, the permission or the key and admits an older version is refused, so a plugin that relies on them declares `^0.37`. The host reports `0.37.0` (see [ADR 0019](adr/0019-answers-rewrite-hook.md)).

## 0.36.0

New: the optional `private` member of `mail.send` (`sdk.MailSendArgs.Private`). With it the site's email log keeps no body for that mail and masks the recipients; the entry still shows the time, the plugin, the status and the subject. An older host refuses the unknown member, so a plugin that sends it declares `^0.36`. The host reports `0.36.0` (see [PLUGIN_API.md](PLUGIN_API.md)).

## 0.35.0

New: plugin events. The manifest fields `emits` (`sdk.Manifest.Emits`, `[]sdk.EventDecl`, at most `sdk.MaxEmits` = 16) and `subscribes` (`sdk.Manifest.Subscribes`, at most `sdk.MaxSubscribes` = 16) let one plugin declare events with a payload schema and another listen to them. The host function `events.emit` (`sdk.FnEventsEmit`, arguments `sdk.EventEmitArgs`, result `sdk.EventEmitResult`) publishes a declared event; the payload is at most `sdk.MaxEventPayloadBytes` = 32 KiB, the optional `key` at most `sdk.MaxEventKeyBytes` = 120 bytes and makes the emit idempotent per event name: `stored` in the result means the emit was accepted for this call, and a key stored by an earlier call is dropped silently after the call. The export `on_event_<plugin>_<event>` (`sdk.EventExport`, input `sdk.EventDelivery`) receives it; a `subscribes` entry without the export fails the load. Delivery is at least once, unordered, retried after 1, 5, 15 and 30 minutes and then dead, and the owner switches each emitter and receiver link on the plugin's Events tab. The schema keywords are limited to `type`, `properties`, `required`, `items`, `enum` and `maxLength`, plus the boolean `x-personal`; a schema is at most `sdk.MaxEventSchemaBytes` = 8 KiB. The new warning permission `events.personal` (`sdk.PermEventsPersonal`) lets a receiver see the `x-personal` properties, which are removed from the payload otherwise; it requires `subscribes`. The Go guest gets `guest.OnEvent` and `guest.EmitEvent`. A manifest that uses `emits`, `subscribes` or `events.personal` and admits SDK 0.34.0 is refused at load, so a plugin that relies on events declares `^0.35`. An older host refuses the unknown fields. The host reports `0.35.0` (see [Events](PLUGIN_API.md#events-sdk-035)).

New: the manifest field `uses_types` (`sdk.Manifest.UsesTypes`, `[]sdk.TypeUse` with `Type` and `Fingerprint`, at most `sdk.MaxUsesTypes` = 16). A plugin lists the content types it reads or renders and the four-digit fingerprint of each as it was built, and the site's type editor and `hatamoto schema impact` list the plugin when a change to the type moves the fingerprint. The field is optional and has no effect on loading; a manifest that uses it and admits SDK 0.34.0 is refused at load, so a plugin that declares it also declares `^0.35`.

## 0.34.0

New: the manifest field `page_path_fallback` (`sdk.Manifest.PagePathFallback`) and the `render.page` members `base_path`, `path_found` and `title` (`sdk.PageContext.BasePath`, `PathFound`, `Title`). A plugin that declares the field, with at least one `page_path_prefixes` entry, can answer a path under its prefix that has no page: core renders the base page (the prefix without its trailing slash) and serves it when the plugin claims the path with `path_found`; otherwise the path stays a 404. `base_path` is the matched prefix and only the owner sees it; `title` replaces the page title. One plugin may own a prefix. An older host ignores the field, so there the prefix 404s as before; a manifest that declares it and admits SDK 0.33 is refused at load. A plugin that relies on it declares `^0.34`. The host reports `0.34.0` (see [PLUGIN_API.md](PLUGIN_API.md)).

## 0.33.0

New: the access provider filter `access.gate` (`sdk.AccessGate`, value `sdk.AccessGateValue`, plans `sdk.GatePlan`, limits `sdk.MaxGate*`). The provider answers, for a visitor who is not granted a gated entry, the plans on offer with prices in minor units, the visitor's own plan, whether they are signed in, and the checkout and signup routes of the provider. The host sanitizes the answer, drops it whole when a rule is broken, and calls the filter at most once per gated entry page, never for media, listings, feeds or search. It fails open: any failure leaves the gate section as before. The timeout is 1000 ms (`limits.hook_timeouts_ms["access.gate"]`). A provider that relies on it declares `^0.33`: an older host refuses the unknown hook key and never calls it, and a manifest that names the key while admitting 0.32.0 is refused. The host reports `0.33.0`. See [Access provider](PLUGIN_API.md#access-provider-sdk-031).

New: the gate section content of a gated entry gains derived keys for themes. A refused view with a provider always has `remainder_minutes`, the reading time of the part after the cut. With an `access.gate` answer it also has `plans` (each plan with the prices as decimal strings in `monthly_major`, `yearly_major` and `yearly_per_month_major`, and `yearly_months_free`), `signed_in`, `viewer_plan`, `checkout_action` and `signup_action`. See [Gated entries and the cut](THEMES.md#gated-entries-and-the-cut).

## 0.32.0

New plugin-facing names of the 0.32 contract. A plugin that relies on any of them declares `^0.32`: an older host refuses the unknown name. A host that reports 0.32.0 without run reads ignores `standing_approval.read_store`, and one that predates `site.info` outside a run refuses it with `phase_denied` (see below). The host reports `0.32.0`.

New: the permission `forms.files.link` and the host function `forms.file_link`, which mints a time-limited link to a file uploaded with a form submission (see [Links to uploaded form files](PLUGIN_API.md#links-to-uploaded-form-files-sdk-032)). The permission needs `forms.read`.

New: the optional `headers` member of `mail.send` and the type `sdk.MailSendArgs`. `headers` may hold only `List-Unsubscribe` and `List-Unsubscribe-Post` (RFC 2369, RFC 8058); any other name is refused with `invalid_argument`. An older host refuses the unknown member, so a plugin that sends it declares `^0.32`.

New: the manifest member `render_page.sections` (`sdk.PageOptions.Sections`, at most `sdk.MaxPageSections` = 8 section types) and the core feature `plugin.page-sections`. A plugin that declares section types it ships (`sections/<type>.html`) gets `render.page` on its `page_paths` / `page_path_prefixes` scope, if any, and on every page whose sections hold one of those types; such a page is served private and never stored in the page cache. A path scope is optional: with sections alone the plugin is called only on pages holding a declared type. A type the plugin does not ship is refused at load and at install. An older host refuses the unknown member, so a plugin that declares it also declares `^0.32`. `render_page.sections` without a path scope needs a core built with this change: no released core refuses it, but one without it fails the load.

New: the permission `media.private` and the host functions `media.sign` and `media.bundle`, with the types `sdk.MediaSignArgs`, `sdk.MediaLink`, `sdk.MediaBundleArgs`, `sdk.MediaBundle` and `sdk.MediaBundlePart`. A media folder can be private: its files have no public address, and a plugin that holds `media.private` mints expiring links to single files (`media.sign`) or to resumable ZIP downloads (`media.bundle`). With `media.read` the permission also lets `media.list` and `media.get` return private items, without a `public_url`; without it their results are unchanged. `media.private` is a warning permission. A plugin that asks for it declares `^0.32`: a manifest that asks for it and admits SDK 0.31 is refused at load (see [Private media links](PLUGIN_API.md#private-media-links-sdk-032)).

New: gated media. A media item can carry an access level, set in the admin only (REST `PUT` and MCP do not accept it yet). `/media/` then serves the file, and its image variants, to staff or to a visitor the site's access provider grants. The `access.check` filter value gains the member `media: {id}` (`sdk.MediaRef`, `sdk.AccessCheckValue.Media`) with an empty `entity`, and the requirement in `required`. Only a provider whose manifest `sdk` range admits `0.32.0` (`^0.32`) is asked; with an older provider, no provider, no session cookie, an error or a timeout the media is denied (fail closed). Gated responses are `Cache-Control: private, no-store` with `X-Robots-Tag: noindex` and no `ETag`; a denied visitor gets a 403 page that holds the provider's gate section (content `{media_id, level, tiers?}`). Static export skips gated media (reported as "gated media"), sitemaps omit it, and the REST media reads and the plugin `media.get` / `media.list` show `access: {level, tiers?}` instead of `public_url`, `storage_path` and variant URLs. Media served from outside the core `/media` path (off-site `MEDIA_BASE_URL`) cannot be gated yet: the admin refuses a gated level for it. The core feature `media.access` reports the support. Rollback: the levels live in the table `hatamoto_media_access`; dropping it makes every item public again, and older cores ignore it.

New: the plugin page bridge method `hatamoto.openAdmin({screen, id})` opens a fixed core screen (`form.submission`, `entity.edit`) in the admin window after core checks the item and the user's role; the page never sees the address. Feature-detect it with `typeof hatamoto.openAdmin === "function"` (an older host's bridge has no such method; `ready.functions` lists host functions only). A plugin that relies on it declares `^0.32`.

New: the manifest field `redirect_hosts` (`sdk.Manifest.RedirectHosts`, at most `sdk.MaxRedirectHosts` = 4 exact lowercase https hosts, each also listed in `allowed_hosts`). A public plugin route may then answer `302`, `303` or `307` with `Location: https://<host>/...` for a declared host; without the declaration an absolute `Location` is still refused. An older host refuses the unknown field, so a plugin that declares it also declares `^0.32`; a manifest that declares it and admits SDK 0.31 is refused at load. Installing shows the hosts, and an update that adds one asks for confirmation again.

New: the optional `sdk.SEO.MetaTitleExact` (`seo.meta_title_exact` of `changeset.entity.upsert`). When true, the meta title is printed as written, without the site name; it is ignored without a meta title. An older host refuses the unknown member, so a plugin that sends it declares `^0.32`.

New: the permissions `access.read` and `access.identity` (a warning permission), the host function `access.visitor` (`sdk.FnAccessVisitor`, result `sdk.AccessVisitorResult`), the access provider filter `access.visitor` (`sdk.AccessVisitor`, value `sdk.AccessVisitorValue`) and the manifest field `shares_identity` (see [Visitor access for other plugins](PLUGIN_API.md#visitor-access-for-other-plugins-sdk-032)). A plugin that holds `access.read` learns the visitor's `level` and `tiers` on its own public route or in `render.page`; with `access.identity`, and a provider that sets `shares_identity`, it also gets a per-plugin `subject` and the verified `email`. Anywhere else the function returns `phase_denied`, and a missing provider or any provider failure answers `{"level":"public","tiers":[]}`. A route that called it is answered `private, no-cache, no-store` with `Vary: Cookie`. A manifest that uses these names and allows SDK 0.31 is refused at load. A plugin that relies on them declares `^0.32`.

New: suggested edits. A run can declare `suggests` (`sdk.Run.Suggests`, a list of `sdk.Suggest` with a content type slug and up to `sdk.MaxSuggestFields` = 32 top-level attribute keys) and stage new values for entries it does not own with `changeset.entity.suggest` (`sdk.EntitySuggest`, result `sdk.UpsertResult`). `changeset.entity.suggestions` (`sdk.SuggestionQuery`, `sdk.SuggestionStates`, `sdk.SuggestionState`, at most `sdk.MaxSuggestionQuery` = 100 ids) reports `open`, `accepted`, `declined` or `none` for each entry. The owner accepts or declines each suggestion on the review screen of the run's changeset; nothing is published without that decision and automatic updates never cover it. Both functions and `suggests` need the `entities.read` permission. An older host refuses the unknown field, so a plugin that suggests edits declares `^0.32`; a manifest that declares `suggests` and admits SDK 0.31 is refused at load (see [Suggested edits](PLUGIN_API.md#suggested-edits-sdk-032)). The core feature `plugin.suggest-edits` reports the support.

New: the optional manifest member `standing_approval.read_store` (`sdk.StandingApproval.ReadStore`). When the owner approves a rule that carries it, the cron started run of that rule may call `kv.get`, `kv.list` and `db.query` on the plugin's own storage in the transform phase; `db.query` runs in a read-only transaction and a write fails with `blocked`. Owner-started runs and the fetch phase are unchanged. A manifest that sets it is refused when its `sdk` range admits 0.31.0: declare `^0.32`. On a host that reports 0.32.0 but has no run reads, the member is ignored and the run keeps `phase_denied`; an approval given there carries no `read_store`, so after upgrading the owner turns automatic updates off and allows them again to grant the reads. See [PLUGIN_API.md](PLUGIN_API.md#standing-approvals).

New: the plugin page bridge method `hatamoto.download({path, query})` saves the answer of one of the plugin's own GET admin routes as a file in the admin window, after a click; core accepts only status 200, `text/csv`, `application/pdf` or `application/json`, a `Content-Disposition: attachment` header and a body within the output cap (`limits.max_output_bytes`, at most 4 MiB). Feature-detect it with `typeof hatamoto.download === "function"`. A plugin that relies on it declares `^0.32`.

New: `site.info` is callable from any hook (routes, `render.page`, filters, actions, cron, funcs), not only in the transform phase of a run. It needs no permission and returns the same `sdk.SiteInfo`. Outside a run the result is cached per process for up to 60 seconds and a site settings save clears it; inside a run nothing changes. A host that reports 0.32.0 may predate this and refuse the call outside a run with `phase_denied`: a plugin treats `phase_denied` from `site.info` outside a run as "not available" and falls back (for example to UTC or a setting).

## 0.31.0

New: the manifest field `access_provider` and the filter `access.check` (see [Access provider](PLUGIN_API.md#access-provider-sdk-031)). One plugin per site is the access provider; for an entry that requires an access level, Hatamoto asks it whether the visitor may read the full body. The core feature `content.access` reports that the host has the per-entry access level and the cut. Hatamoto implements them from v1.5.1. A plugin that relies on them declares `^0.31`: an older host refuses the unknown field and never calls the filter. A provider that declares a lower range loads on an older host that never calls `access.check`. The host reports `0.31.0`, so declare `"sdk": "^0.31"`.

Behaviour change that needs no new SDK version: a plugin that is not the access provider now reads the teaser, not the full body, of a gated entry through `entities.get` and `entities.list`. Existing plugins are unaffected on public entries.

Also, the entity DTO of a gated entry carries `body_withheld: true` for a plugin that is not the access provider, and such a plugin's write of `content`, `body`, `page_doc` or `page_sections` to a gated entry (`entities.update`, or `changeset.entity.upsert` on a gated entry or a translation of one) is refused with `invalid_argument`. A translation plugin that read the teaser would otherwise stage it as the translation of the whole entry. Public entries are unaffected.

## 0.30.0

New: the permission `data.seal` and the host functions `data.seal` and `data.open`, which seal a plugin's own values (see [Sealed values of a plugin](PLUGIN_API.md#sealed-values-of-a-plugin-sdk-030)). Hatamoto implements them from v1.4.7. A plugin that relies on them declares `^0.30`: an older host refuses the unknown permission, so the plugin never runs where they are missing. The host reports `0.30.0`, so declare `"sdk": "^0.30"`.

## 0.29.0

New: the permission `comments.identity`, the host functions `comments.identity.ensure` and `comments.identity.revoke`, and the `commenter_session` field of a public route response (see [Commenter sign-in by a plugin](PLUGIN_API.md#commenter-sign-in-by-a-plugin-sdk-029)). A plugin that relies on them declares `^0.29`: an older host refuses the unknown permission. The host reports `0.29.0`, so declare `"sdk": "^0.29"`.

## 0.28.1

Additive over 0.28.0. `changeset.entity.upsert` takes `status` (`draft` or `published`, default draft). A create that a standing approval's create rule allows is published with that status; anywhere else it waits for review. It applies only when the upsert creates an entry and is ignored for an entry the key already maps to. A 0.28.0 host refuses the unknown member, so a plugin that sends it declares `^0.28.1`. The host reports `0.28.1`, so declare `"sdk": "^0.28"`, or `^0.28.1` to send `status`.

## 0.28.0

New: the manifest field `standing_approval.create.link_fields` (at most 8 top-level keys of plain `format: uri` fields of the create schemas; in an approved run's automatic creates each may hold one strict `https://` link, and the owner sees the fields on the approval line). A plugin that relies on it declares `^0.28`: an older host ignores the field and its creates with links wait for review.

## 0.27.1

`standing_approval.schemas` and `standing_approval.create.schemas` accept content type slugs (the `entity_schema` rule `^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`) in addition to identifiers, so a run can hold a standing approval on a type such as `calendar-event`. `standing_approval.fields` keeps the identifier rule. A 0.27.0 host refuses such a manifest at load, so a plugin that names a dashed slug declares `"sdk": "^0.27.1"`. Manifests that were valid under 0.27.0 stay valid.

## 0.27.0

New: the manifest fields `page_query` (at most 16 keys handed to `render.page`), `page_path_prefixes` (at most 8 path prefixes that narrow `render.page` like `page_paths`), `entity_schema` + `entity_fields` (the one schema a plugin may write); the permissions `client.key`, `entities.write.own` and `comments.moderate`; the host functions `entities.create|update|delete`, `comments.mark_dead|restore|set_rank|set_viewer|by_author|subtree`; the `comment.updated` action and `comment.draft` filter; `commenter_key`, `addr_key` and `net_key` on `PageContext` and `HTTPRequest`. A plugin that relies on any of them declares `^0.27`: an older host ignores the fields and refuses the new permissions. The `comment.draft` filter, `comment.updated` and `commenter_key` are live, and `entities.create|update|delete` are implemented (`unavailable` there means the host has no database). The four moderation functions `comments.mark_dead|restore|set_rank|set_viewer` are live too, with `rank`, `status` and `include_dead` on `comments.thread` (see [Comment moderation](PLUGIN_API.md#comment-moderation-sdk-027)), and so are `comments.by_author` and `comments.subtree`. `addr_key`, `net_key` and `area_key` are live too, for plugins granted `client.key`. Treat an `unavailable` answer as "feature off", never as a crash. The new manifest fields and permissions validate and install now. `page_query` and `page_path_prefixes` are read by the host: `render.page` receives `query` and runs on pages under the declared prefixes. The SDK repository carries `v0.27.0` (the earlier `v0.27.0-rc.1` differs from it only in doc comments); the host reports `0.27.0`, so declare `"sdk": "^0.27"`.

## 0.26.0

Additive over 0.25. The manifest field `license` (empty or `commercial` for a new install; when loaded, anything but exact `commercial` is a normal plugin). A commercial plugin is installed and run only by a host whose edition holds a plugin key and entitles it. An older host ignores the field, so a commercial plugin declares `^0.26` to keep those hosts from loading it.

## 0.25.0

Additive over 0.24. The actions `comment.created`, `comment.approved`, `comment.spam` and `comment.deleted`, the filter `comment.check` (it may only add to the score, and any failure holds the comment), the host functions `comments.thread` and `comments.counts`, and the permission `comments.read`.

## 0.24.0

New manifest field `page_paths`: a `render.page` plugin declares the exact public paths it acts on (for example `/members`, `/account`) and is then called, and kept out of the page cache, only for those paths. No existing type or wire output changed. An older host ignores the field and calls the filter on every page, so a plugin on a lower `sdk` range must check `p.Path` itself (declare `^0.24` otherwise). See the manifest table in [PLUGIN_API.md](PLUGIN_API.md).

## 0.23.0

Not purely additive. New permission `entities.filter`. A plugin's `entity.before_save` filter is registered only while the owner holds it: the plugin asks for it in `permissions`, and the owner ticks it on the plugin's Permissions tab. This is not purely additive: a plugin built for `^0.22` or older has its `entity.before_save` filter run only with the grant. Authors add `entities.filter` to `permissions` and declare `^0.23`. Plugins that were installed before the permission existed and register the filter keep it: the first start of this version records the installed plugins (whatever their state), and each one is granted `entities.filter` once, when it is next loaded; the owner can revoke it. A plugin installed or updated afterwards is not kept and must ask for the permission. If you roll back to an older release and upgrade again, plugins installed on the older release in between are not kept. An update that widens access or changes the signer clears the plugin's grants, including a kept `entities.filter`, and a plugin whose new manifest does not ask for it cannot get it back until its author ships a manifest that asks. An update that newly asks for it needs the owner's confirmation and clears the grants, like `site.scripts` (a plugin that already holds it, kept from before, is not asked again). A plugin that asks for it declares `^0.23`, because an older host refuses the unknown permission name.

## 0.22.2

The `ui` block gains `"allow": ["camera"]`. When the owner ticks `ui.allow:camera` on the plugin's Permissions tab, the plugin's admin page may call `hatamoto.camera.capture()` and get one photo from the owner's camera. A host older than 0.22.2 ignores the field and the grant, so a plugin that relies on it declares `^0.22.2`. `permissions()` lists `ui.allow:camera` in `requested` (and in `granted` once ticked) for a plugin that asks, so `granted` stays a subset of `requested`. See [Camera](PLUGIN_API.md#camera).

## 0.22.1

`permissions()` gains `"mail": {"recipients_per_hour": N}` for a plugin granted `mail.send`: the number of recipients the plugin may email per hour. The limit is owner-set per plugin (default 360, range 1 to 3600, on the plugin Permissions tab) and the plugin cannot change it. The key is absent without the grant and on hosts older than 0.22.1, so treat a missing `mail` as unknown and assume the default; `granted` and `requested` are unchanged.

## 0.22.0

New filter `request.redirect` and manifest field `redirect_paths`: a plugin declares exact public paths and, for GET and HEAD requests to them, may answer before routing, stored redirects and the page cache with a same-site 302 or 307 and declared cookies, using its declared cookies and the visitor's country. No existing type or wire output changed. See [request.redirect](PLUGIN_API.md#requestredirect).

`standing_approval.create` also arrives in 0.22: it lets an approved run publish new entries by itself (see [Creating content automatically](PLUGIN_API.md#creating-content-automatically)). It needs `^0.22`; an older host ignores it and creates wait for review.

## 0.21.0

New permission `packages.inspect` and host function `packages.inspect`: download a package from an https URL on one of the plugin's `allowed_hosts` and get its kind, name, version, `sha256`, size, manifest summary and whether a given ed25519 key signed it, reported as `problems` and never as an error for a bad package. New helper package `hatamoto.dev/sdk/registry` with the registry index types and `registry.SignIndex`. No existing type, constant or function changed. See **packages.inspect** in [PLUGIN_API.md](PLUGIN_API.md).

## 0.20.0

`entities.get` and each item of `entities.list` carry `terms`, the entity's term assignments as `[{ kind, slug, name }]`, and `entities.list` takes `term: { kind, slug }` to keep only entities carrying that term. Both need `terms.read` (the key is absent without it), and `terms` is returned only to a plugin whose `sdk` range requires 0.20 or later; plugins built for `^0.19` or older get exactly the bytes they got before. See "Terms (SDK 0.20)" in [PLUGIN_API.md](PLUGIN_API.md). `EntityEvent` does not change.

Also in 0.20: an `items` entry of `builder_sources` can declare up to 8 typed `params` (filters), each query loop stores its own values, and the `builder.data` request carries the validated values as `params`. Additive: a source without `params`, and a loop whose values all drop out, produce the same request bytes as before (same `id`, no `params` key). See `builder_sources` in [PLUGIN_API.md](PLUGIN_API.md) and [builder.data](PLUGIN_API.md#builderdata). Rollback floor: a host older than this change refuses a page whose loop stores `params`.

## 0.19.0

The SDK needs Go 1.27 or newer (`hatamoto.dev/sdk` declares `go 1.27`). It uses the JSON v2 packages: `json.RawMessage` is an alias of `jsontext.Value` in Go 1.27, so SDK types that now name `jsontext.Value` (for example the `args` of `guest.OnFunc`) are source compatible, and the bytes exchanged with the host are unchanged. The guest and the host marshal the SDK types and the types you write (call arguments, results, run summaries) with the v1 behaviours pinned (`omitempty`, `time.Duration` as nanoseconds, byte arrays as number arrays, `MarshalJSON` and `MarshalText` methods, repeated member names inside raw JSON), so your tags need no change; the guest reads these types back with the same v1 behaviours (`time.Duration` from nanoseconds, byte arrays, `,string`, names folded by case only, merging into a filled value, so `kv.get` into the struct you stored works); the one difference is that a struct with two fields sharing a JSON name fails to marshal. On the host, a changeset payload that cannot be encoded returns `invalid_argument` instead of staging `{}`, a repeated member in a `plugin.json` list element loads (the last wins), plugin settings validation rejects invalid UTF-8 that v1 replaced, and plugin manifest reads in the admin packages screen, the updater, the settings CLI and at boot use the same decoder as install. No ABI, host function or manifest field changed; `^0.18` plugins keep loading. Additive: `sdk.RemovedPermissions()` returns the sorted list of removed permissions (the five `*.write` names); the release tool copies it into the signed release record as `removed_permissions` so an update can be refused up front when an enabled plugin still declares one.

## 0.18.0

`request_headers` and `csp` in `plugin.json`; `cookies` reach public routes (`HTTPRequest.Cookies`, `HTTPResponse.SetCookies`); `translation_of` on `changeset.entity.upsert`; `caption` and `credit` on `changeset.media.attach`; `changeset.media.alt` (proposal kind `media_alt`); public content reads (`entities.get`, `entities.list`, `entities.translations`, `media.get`, `media.list`) in the run fetch phase, limited to what an anonymous visitor sees (the same visibility rule as public pages; media only when a public page uses the file); and content types shipped as `schemas/<name>.json` without a section template, created when the plugin is enabled.

Needs `^0.18`. A plugin that uses `csp`, `request_headers`, `translation_of`, `changeset.media.alt` or shipped content types must declare `"sdk": "^0.18"`: an older host ignores those fields without an error and the plugin would run without them.

## 0.17.0

Breaking. Content writes move into **runs** and **changesets** (see [Runs and changesets](PLUGIN_API.md#runs-and-changesets) and [ADR 0004](adr/0004-plugin-changesets.md)), shipped with core 1.1.0. The twelve direct write functions are removed with no shim: `entities.create`, `entities.update`, `entities.set_status`, `entities.delete`, `terms.save`, `terms.delete`, `menus.save`, `menus.add_item`, `menus.delete_item`, `media.upload`, `redirects.create` and `redirects.delete`. So are the five permissions `entities.write`, `terms.write`, `menus.write`, `media.write` and `redirects.write`. Replacements: the `changeset.*` functions for content, `media.import_url` with `changeset.media.attach` for media. A manifest that requests a removed permission is refused at load with a message naming the replacement; a call to a removed function returns `unavailable` naming it. New: the `runs` manifest block, the `on_run_step` export, `run.*`, `upload.read`, `buffer.*`, `media.import_url`, `site.info`, `entities.slug_taken`, `changeset.*`, and the error codes `phase_denied` and `not_owned`. The run and changeset functions (`run.*`, `buffer.*`, `upload.read`, `media.import_url`, `site.info`, `entities.slug_taken`, `changeset.*`) reject arguments nested deeper than 32 levels, arrays of more than 10,000 elements and requests of more than 200,000 JSON tokens with `invalid_argument`; the other functions keep their existing limits (a request is at most 1 MiB). Stored grants for a removed permission are left in place and ignored. The changelog entries below are history: they name functions that 0.17 removed. A plugin built for `^0.5` to `^0.16` that never wrote content loads and runs as before. SDK 0.27 brings direct writes back for one case only: `entities.create`, `entities.update` and `entities.delete` under the new permission `entities.write.own`, limited to the one content type the plugin declares in `entity_schema`. The permission `entities.write` stays removed.

## 0.16.0

The `render.site_graph` filter (see [SiteGraph](PLUGIN_API.md#sitegraph)) lets a plugin add keys to the Organization, LocalBusiness and WebSite nodes of the generic site graph and append nodes of its own. Nothing else changes: a plugin built for 0.15 or older loads and runs as before, and on a host older than SDK 0.16 the hook is never called.

## 0.15.0

Locale support for plugins that manage a multi-locale site. `HeadContext` carries `locale` and `segment`, `SitemapURLs` carries `segment` and `file`, entities carry `translation_group`, `entities.create` takes `translation_of` (and, for a plugin declaring 0.15 or later, needs `locale` on a multi-locale site; `entities.create` is removed since 0.17, and `changeset.entity.upsert` with no `locale` takes the site language, or `und` for a shared type on a multi-language site), the `entities.translations` host function lists a translation group (it needs `entities.read`, no new permission), and `entities.get` with a `path` reads a locale-prefixed path in that locale (only for a plugin whose `sdk` range requires 0.15 or later; `^0.14` and older resolve paths as before). All new payload fields are left out when empty, so a one-language site sends the same JSON as before. A plugin built earlier ignores the unknown fields; on a host older than SDK 0.15 they are absent, and `entities.translations` fails with `unknown_function`.

## 0.14.0

`FormSubmittedEvent` carries `attribution` (`first` and `last` touch: `channel`, `source`, `medium`, `campaign`, `landing`), the classified source of the browser tab that submitted the form. It is left out when none was recorded (no-JS posts, API posts, older submissions). It holds no URL, address or identifier. A plugin built earlier ignores the unknown field; on a host older than SDK 0.14 it is absent.

## 0.13.0

Entity payloads carry `locale` (the entity's BCP 47 tag, for example `en` or `fr`): `EntityRef`, `EntityEvent`, `EntitySummary` and the Entity of `entities.get`/`entities.list` have it, `EntityDraft` has it as an optional field (filled on `entity.before_save` from the entity, and empty, so left out of the JSON, on a create that sent no locale, except that it is `und` for a type shared across languages on a multi-language site; the host never reads it back), and `entities.create` / `entities.update` accept `locale` (empty on create means the site language, or `und` for an entity type marked "Shared across languages" on a site with several languages; a locale you send is kept). SDK 0.13 carries it: no rule requires a bump for an additive field, but a published SDK tree cannot change under the same version, and 0.10 and 0.11 shipped additive payload changes as a minor too. A plugin built earlier ignores unknown JSON fields; on a host older than SDK 0.13 the field is absent. On `entity.published` from a scheduled publish the host looks the locale up; if that fails it is `""`.

## 0.12.0

Browser JavaScript needs a grant: the `site.scripts` permission. Without it a plugin's `assets/plugin.js` is not linked on public pages and the `script-src` tags of its `render.head` filter are dropped (see [Public assets](PLUGIN_API.md#packaging)); the same goes for scripts in its `partials/` and `sections/` markup (see [Template functions, partials and sections](PLUGIN_API.md#template-functions-partials-and-sections)). Additive for the manifest, **behaviour-changing for installed plugins**: a plugin that shipped `assets/plugin.js` before 0.12 stops running its script until its author lists `site.scripts` in `plugin.json` and the owner grants it. `plugin.css` is not gated.

## 0.11.0

A page-builder data source: the `builder.data` filter, the `builder.data` permission and the `builder_sources` manifest field (see [builder.data](PLUGIN_API.md#builderdata) and [WIDGET_PACKS.md](WIDGET_PACKS.md)). Purely additive.

## 0.10.0

The entity host functions can build and read trees (see [Host functions](PLUGIN_API.md#host-functions)): `entities.create` / `entities.update` take `parent_id`; an Entity carries `parent_id`, `path` and `url`; `entities.get` also takes `{ "path" }` or `{ "slug", "parent_id", "schema_slug" }`. Purely additive.

## 0.9.0

`render.page` sends slim blocks by default (see [PageContext](PLUGIN_API.md#pagecontext)): `id`, `type`, `title`, `hidden` and a few scalar `fields`, no content; the host puts the original content back by id. Plugins built for an SDK before 0.9 keep receiving whole blocks, and `render_page.full_blocks` in `plugin.json` opts a 0.9 plugin in.

## 0.8.0

`sitemap.urls` is additions-only (see [SitemapURLs](PLUGIN_API.md#sitemapurls)); a host function refused for a missing grant answers `{"code":"capability_denied","capability":"<permission>"}` (was `permission_denied`; `guest.CapabilityDenied(err)` reads it); and `limits.timeout_ms` is replaced by per-hook `limits.hook_timeouts_ms` (see [Sandbox and limits](PLUGIN_API.md#sandbox-and-limits)). A 0.7 plugin that still returns a whole sitemap list adds nothing; one that tests for `permission_denied` must test `capability_denied`; an old `limits.timeout_ms` is ignored (hooks get the defaults).

## 0.7.0

The `locale` JSON field of `HeadContext` and `SitemapURLs` is now `language` (the locale concept is gone; on `HeadContext` it holds the BCP 47 site language, e.g. `en-AU`). Plugins built for `^0.5`/`^0.6` still load but see an empty `locale`; rename the field and rebuild against `^0.7`.

## 0.6.0

Adds capabilities (permissions, host functions, routes, cron, template funcs) and the `form.submitted` and `render.page` hooks.

## 0.5.0

Replaces native Go plugins with sandboxed WebAssembly modules.
