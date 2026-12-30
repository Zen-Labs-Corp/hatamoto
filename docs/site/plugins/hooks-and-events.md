---
title: Hooks and events
nav_title: Hooks and events
description: Every event a plugin can react to and every value it can change, with the data each one receives and what happens when it fails.
---

A **hook** is a point where the server calls a plugin. This page lists all fourteen hooks, the data each one receives and the rules for failures. To add your first action and filter, follow [React to events](react-to-events.md).

There are two kinds. An **action** announces that something happened and returns nothing. A **filter** receives a value and returns a possibly modified value. Hook names and payload shapes are part of the SDK's compatibility surface, defined in `backend/pkg/sdk/hooks.go` and `events.go`.

## Export names

A plugin handles a hook by exporting a function named after it: replace `.` with `_` in the hook name and prefix `on_` for an action or `filter_` for a filter. So `entity.published` is `on_entity_published` and `jsonld.enrich` is `filter_jsonld_enrich`. In Go, `sdk.EntityPublished.Export()` returns that name. `//go:wasmexport` must sit on a function in `package main`, so each handled hook needs its own one-line export that calls `guest.Run`. `guest.OnAction` and `guest.OnFilter` take typed hook tokens such as `sdk.EntityPublished`, so the handler receives a decoded payload struct and a filter returns the modified value. The other exports are `http_handle` for routes, `on_cron_<job>` for cron jobs and `func_<name>` for template functions. How the server calls an export is on [The host API](host-api.md#how-calls-work).

## All hooks

| Hook | Kind | Export | Payload | Result |
|---|---|---|---|---|
| `entity.created` | action | `on_entity_created` | EntityEvent | none |
| `entity.updated` | action | `on_entity_updated` | EntityEvent | none |
| `entity.published` | action | `on_entity_published` | EntityEvent | none |
| `entity.deleted` | action | `on_entity_deleted` | EntityEvent | none |
| `import.completed` | action | `on_import_completed` | ImportEvent | none |
| `agent.hit` | action | `on_agent_hit` | AgentHitEvent | none |
| `agent.first_crawl` | action | `on_agent_first_crawl` | AgentFirstCrawlEvent | none |
| `form.submitted` | action | `on_form_submitted` | FormSubmittedEvent | none |
| `form.submission.purged` | action (needs `forms.read`) | `on_form_submission_purged` | FormSubmissionPurgedEvent (ids and `reason` only) | none |
| `form.submit.before` | filter (needs `forms.read`) | `filter_form_submit_before` | FormSubmitBeforeEvent | none (return `guest.Reject(reason)` to refuse) |
| `jsonld.enrich` | filter | `filter_jsonld_enrich` | JSONLDDoc | JSONLDDoc |
| `sitemap.urls` | filter | `filter_sitemap_urls` | SitemapURLs | SitemapURLs |
| `render.head` | filter | `filter_render_head` | HeadContext | HeadContext |
| `render.site_graph` | filter | `filter_render_site_graph` | SiteGraph | SiteGraph |
| `render.page` | filter | `filter_render_page` | PageContext | PageContext |
| `request.redirect` | filter | `filter_request_redirect` | RedirectContext | RedirectContext |
| `entity.before_save` | filter (needs `entities.filter`) | `filter_entity_before_save` | EntityDraft | EntityDraft |
| `builder.data` | filter | `filter_builder_data` | BuilderDataRequest | BuilderDataRequest |
| `comment.created` | action (needs `comments.read`) | `on_comment_created` | CommentEvent | none |
| `comment.approved` | action (needs `comments.read`) | `on_comment_approved` | CommentEvent | none |
| `comment.spam` | action (needs `comments.read`) | `on_comment_spam` | CommentEvent | none |
| `comment.deleted` | action (needs `comments.read`) | `on_comment_deleted` | CommentEvent (ids and `status` only) | none |
| `comment.check` | filter (needs `comments.read`) | `filter_comment_check` | CommentCheck | CommentCheck (`score`, `reasons` only) |
| `answers.rewrite` | filter (needs `answers.rewrite` and `rewrite_provider`) | `filter_answers_rewrite` | AnswersRewriteValue (`locale`, `sentences`) | AnswersRewriteValue (`rewrites` only) |

The Go tokens are `sdk.EntityCreated`, `sdk.EntityUpdated`, `sdk.EntityPublished`, `sdk.EntityDeleted`, `sdk.ImportCompleted`, `sdk.AgentHit`, `sdk.AgentFirstCrawl`, `sdk.FormSubmitted`, `sdk.FormSubmissionPurged`, `sdk.FormSubmitBefore`, `sdk.JSONLDEnrich`, `sdk.SitemapURLsF`, `sdk.RenderHead`, `sdk.RenderPage`, `sdk.EntityBeforeSave` and `sdk.BuilderData`. The host registers a handler for every hook whose export exists and ignores the rest, so handle only what you need.

## Actions and filters

**Actions** run asynchronously after the event, in a background goroutine. The output is ignored and a failure is only logged. Actions must be fast and must not make slow network calls. A slow call holds one of the plugin's instances, and a few traps open the circuit breaker. Core's outgoing webhooks use the right pattern: the action hook only inserts a row and a scheduled job does the sending (see [Webhooks](../admin/webhooks.md) and the patterns in [First-party plugins](first-party-and-other-languages.md#patterns-worth-copying)).

**Filters** run in order on the request path. Plugins run in plugin-name order, and each filter receives the previous filter's result. Unknown fields in a returned value are ignored, and top-level fields a filter leaves out keep their previous value, so a filter may return only what it changed. A field it does return replaces the old one as a whole.

## Failure handling

`comment.check`, described under [Comment hooks](#comment-hooks), and `answers.rewrite`, described under [answers.rewrite](#answers-rewrite), fail closed; every other filter follows the rule below.

A filter that returns non-zero, traps, runs out of memory, exceeds its timeout or returns output that does not decode leaves the value as it was before that plugin. It is logged, the request goes on and the other plugins still run. An empty output from a filter means "unchanged". The instance that failed is discarded, while a guest that only reports an ordinary error (an error message plus non-zero status, no trap) keeps its instance.

A hook that traps or times out three calls in a row is switched off for 5 seconds for that plugin and hook. Each time it fails again right after the pause, the pause doubles, up to 30 seconds, and one successful call resets it. When a request runs several filters under one deadline (page head, JSON-LD, sitemap), each filter gets at most its fair share of the time left, so a slow plugin cannot starve the ones after it.

Output is bounded. One call returns at most `limits.max_output_bytes` (default 1 MiB, up to 4 MiB). `render.head` may add at most 64 tags, `render.site_graph` at most 64 elements per array and 20,000 tokens, and `sitemap.urls` at most 5,000 additions. JSON-LD arrays are capped at 1,000 elements and depth 32. Output over a cap counts as a failure.

Default timeouts are 250 ms for filters and 10 seconds for actions. Override them per hook with `limits.hook_timeouts_ms` (see [The plugin manifest](manifest.md#limits)).

## The one exception: refusing a save

`entity.before_save` runs before an entity is created, updated or restored. It is registered only for a plugin that holds the `entities.filter` permission, because it sees every draft as it is saved: the plugin asks for the permission in its manifest and the owner grants it on the Permissions tab. Plugins that were already installed and used this hook keep it (the owner can revoke it there). To refuse the save, set the error message to `hatamoto:reject:<reason>` and return non-zero. The API client gets HTTP 422 with the reason. Any other failure fails open. In Go, return `guest.Reject("reason")`:

```go
guest.OnFilter(sdk.EntityBeforeSave, func(d sdk.EntityDraft) (sdk.EntityDraft, error) {
	if d.SchemaSlug == "post" && len(d.Name) < 5 {
		return d, guest.Reject("titles need at least five characters")
	}
	return d, nil
})

//go:wasmexport filter_entity_before_save
func filterEntityBeforeSave() int32 { return guest.Run(sdk.EntityBeforeSave.Export()) }
```

`operation` is `create`, `update` or `restore`, and `id` is empty for create. Returning a modified draft changes `name`, `slug` or `attributes` before they are saved; other fields are ignored. The result is validated and sanitised like any save. A page's `page_sections` are derived from `attributes.page_doc`, so to change a page's layout from a hook, edit `attributes.page_doc`. A hook's change to `page_sections` on a page that has a document is discarded, with only a warning in the server log.

## Comment hooks

The four comment actions and the `comment.check` filter exist since SDK 0.25.0 and reach only plugins that hold `comments.read`.

`comment.created` fires when a comment is stored as pending or approved, or confirmed by its author. A comment that is auto-approved also fires `comment.approved`; the two may arrive in either order, so key on the comment `id` and read `status`. `comment.spam` fires when a moderator marks a comment as spam. `comment.deleted` fires when a comment is trashed or deleted. For comments that were once approved it also fires when the retention job purges one, when a comment is deleted with its replies, when an entity is deleted with its comments and when a commenter's data is erased and the comment is deleted with it (a comment never approved is removed without an event, except in an erase, which also announces held comments because they went out with `comment.created`; one kept for its replies is anonymised instead: plugins get `comment.updated` for it, not `comment.deleted`); it carries ids and `status` only, may arrive twice for one comment (trash, then delete) and is not sent for unconfirmed drafts purged after 24 hours. A comment the spam filters store as spam fires nothing, and edits, unapprovals and restoring a trashed comment send no event. Use the comment `id` as the idempotency key.

`comment.check` runs on a new comment before it is stored and may only add to its spam score. The plugin receives `body`, `link_domains` and `body_hash`, and answers with `score` (0 to 100, a negative value counts as 0) and up to 8 `reasons` of 200 bytes, which are prefixed with the plugin name. The host adds the scores of all plugins and maps the sum onto its own scale: 100 alone marks the comment as spam. Unlike other filters it fails closed: any error, trap, timeout, reject, busy plugin or open circuit breaker holds the comment for moderation, so it is not lost. All plugins share one budget of 500 ms, and each call also has the plugin's own timeout (default 250 ms, `limits.hook_timeouts_ms["comment.check"]`). A cold instance may not start within the budget, so the first comment after a restart can be held.

Plugins never receive the commenter's email, hashes of it, the IP address, the user agent, the author's web address, a spam score or reasons in an event, or the raw body in an event.

## Payloads

IDs are UUID strings and timestamps are RFC 3339.

**EntityEvent** (and `EntityRef`, used in JSON-LD) carries `id`, `schema_slug`, `slug`, `locale`, `name`, `status` and `version`. `locale` arrived with SDK 0.13.0; older plugins ignore it.

**ImportEvent** fires once per import batch (the WordPress importer, the archive import, any bulk load), after the rows were stored. Imported rows fire no `entity.*` action, so a plugin that must see imported content reacts here and lists what changed through the host API.

```json
{ "source": "wordpress", "created": 120, "updated": 3, "failed": 1 }
```

**AgentHitEvent** describes one stored AI-crawler hit. It never includes an IP address or a user agent. `entity_id` is empty off entity pages and `status` is `0` when unknown. See [Crawler analytics](../ai-seo/crawler-analytics.md).

```json
{ "agent_id": "string", "operator": "string", "purpose": "string", "verification": "string",
  "method": "string", "path": "string", "entity_id": "string", "source": "string",
  "status": 0, "bytes": 0, "duration_ms": 0, "occurred_at": "2026-01-02T03:04:05Z" }
```

**AgentFirstCrawlEvent** fires once per entity, on the first served AI fetch: `entity_id`, `agent_id`, `operator`, `purpose`, `first_at` and `published_at` (omitted when the entity has no publish time).

**CommentEvent** carries `id`, `entity_id`, `parent_id`, `author_name`, `staff`, `body_html` (sanitised), `status` (`pending`, `approved`, `spam` or `trash`), `locale` and `created_at`; empty optional fields are left out. **CommentCheck** is `body`, `link_domains`, `body_hash` plus the output fields `score` and `reasons`, which arrive empty.

**FormSubmittedEvent** fires after a public form submission was stored. It carries the submitted fields, so it is delivered only to plugins that hold `forms.read`. The visitor's IP address and user agent are never included. `attribution` (`first` and `last` touch with `channel`, `source`, `medium`, `campaign`, `landing`) arrived with SDK 0.14.0; it is left out when none was recorded, and older plugins ignore it.

```json
{ "form_id": "string", "form_slug": "contact", "submission_id": "string",
  "fields": { "email": "a@example.com" }, "source_path": "/contact", "submitted_at": "2026-01-02T03:04:05Z" }
```

## Filters in detail

### jsonld.enrich

Modify and return `doc`, the schema.org document. Keep `entity` and `base_url` as received. The hello plugin adds `x-hello` this way.

```json
{ "entity": { "id": "string" }, "base_url": "https://example.com", "doc": { "@type": "Article" } }
```

### sitemap.urls

The filter is additions only. The host sends `group` (the sitemap file's group slug, `"misc"` for the misc sitemap), `language` (the BCP 47 tag of the locale a per-locale file belongs to, empty on a one-language site), `segment` (that locale's stored URL segment, empty for an unprefixed default locale) and `file` (the full file key such as `xx-misc`; `group` stays the bare name), plus in `add` the entries earlier plugins already added. It never sends the file's own URL list, because decoding and encoding 5,000 URLs costs a Go guest about half a second. Append your entries and return the value. The host adds the ones whose `loc` the file does not already have, so a plugin can neither change nor remove existing entries. At most 5,000 entries in total. Target one file (usually `misc`) when adding site-wide URLs. The result is cached with the sitemap XML, so keep it deterministic.

```json
{ "group": "misc", "language": "en-XX", "segment": "xx", "file": "xx-misc",
  "add": [ { "loc": "https://example.com/a", "lastmod": "2026-01-01", "changefreq": "weekly", "priority": 0.5 } ] }
```

### render.head

The input describes the page and carries no tags: `path`, `language` (the BCP 47 language of the page, such as `en-AU`), `schema_slug` and `entity_id`. On a site with several public locales it also carries `locale` (the page's tag) and `segment` (its stored URL segment, empty for an unprefixed default locale), both left out on a one-language site; they arrived with SDK 0.15.0. The result's `tags` are appended to the page head. The host builds and escapes the markup and drops attributes outside an allowlist per kind (`meta`: `name`, `property`, `content`; `link`: `rel`, `href`, `type`, `hreflang`, `crossorigin`; `script-src`: `src`, `crossorigin`) and unsafe URL schemes. Set `replace_site_graph` when your `jsonld` tags carry their own Organization and WebSite graph.

The filter may run more than once for one render: a page with a paged builder loop renders its head twice and keeps one result. Keep it free of side effects, such as `kv` counters or outbound pings.

```json
{ "tags": [ { "kind": "meta", "attrs": { "name": "robots", "content": "noindex" } } ] }
```

The kinds are `meta`, `link`, `script-src` and `jsonld`. The gtm plugin uses a single `meta` tag.


### render.site_graph

Since SDK 0.16.0. The input has the page's `path`, `language`, `schema_slug` and `entity_id` (and `locale` and `segment` on a site with several public locales) plus `nodes`, the JSON-LD nodes of the generic site graph: the Organization, the per-locale LocalBusiness and the WebSite. A node with the `@id` of a core node may add keys; it cannot change `@id` or `@type` or remove or overwrite a key the core node prints. A node with a new unique `@id` is appended. Arrays are capped at 64 elements at any depth and the result at 20,000 tokens; over the cap counts as a failure. On a failure, a timeout or a panic the graph is printed unchanged and the page is not cached. When a `render.head` result with `replace_site_graph` is accepted, this filter does not run. Like `render.head`, it can run more than once for one render (a paged builder page builds its head twice), so keep it free of side effects.

```json
{ "path": "/", "language": "en-XX", "nodes": [ { "@id": "https://example.test#organization", "@type": "Organization", "slogan": "Added by a plugin" } ] }
```

### render.page

The request-aware filter. It runs for each public view of an entity or listing page, not for 404 and error pages. The payload holds `path`, the `cookies` the plugin declared, the `entity` summary and the page's `blocks`. By default blocks are slim: `id`, `type`, `title`, `hidden` and `fields`, the short scalar values of the content keys `variant`, `anchor` and `label`. There is no `content`, so the call costs well under a millisecond. The host keeps the original content and re-attaches it by id. Set `"render_page": { "full_blocks": true }` to receive whole blocks (slower).

The result may reorder or replace `blocks`, list ids in `hide` to drop them, and add `set_cookies` (each name declared in the manifest, at most 8 cookies and 200 blocks). A result that breaks a rule is dropped whole. In slim mode, return a block as received to keep it, or with `content` to replace that block's content.

```go
guest.OnFilter(sdk.RenderPage, func(p sdk.PageContext) (sdk.PageContext, error) {
	if p.Cookies["unlock"] != "1" {
		p.Hide = append(p.Hide, "members-only")
	}
	return p, nil
})
```

A plugin that declares `page_paths` in its manifest (SDK 0.24; exact public request paths, no trailing slash (except `/`); the request path is matched after the trailing slash is dropped, at most 16, otherwise the same rules as `redirect_paths`, core paths refused) is called only for those paths, and only they are served `Cache-Control: private, no-store` with `Vary: Cookie` and kept out of the page cache. Every other page is cached as if the plugin handled nothing. Without `page_paths`, `page_path_prefixes` or `render_page.sections` the filter runs for every page and no page is shared-cached, so declare the paths whenever the filter only acts on a few pages. Several plugins may declare the same path. An older host ignores `page_paths` and calls the filter on every page, so a plugin that keeps a lower `sdk` range must still return early in its filter unless `p.Path` is one of its paths; declare `^0.24` to rely on the host doing the scoping. `page_paths` are request paths, not pages: a locale-prefixed or alternate URL of the same content is not covered, the plugin is not called there and that response is page-cached, so list every URL the filter must act on.

SDK 0.27 adds `query` to the payload: values are passed as received (escape on output), a plugin without `page_query` gets no `query`, and the query never changes which pages are filtered or cached. A plugin that declares `page_path_prefixes` (SDK 0.27; up to 8, each in the `/x/` form) is called for every public request path under one of them, and those pages are uncached like exact `page_paths`: `Cache-Control: private, no-store`, `Vary: Cookie`, never stored in the page cache. `/item/` matches `/item/<anything>` and not `/item` or `/items/x`. A plugin that declares only prefixes is not site-wide: it is not called on other pages. `/` and prefixes whose first segment core serves (`/p/`, `/api/`, `/uploads/`, `/media/`, `/theme/`, `/-/`, `/admin/`, `/mcp/`, ...) are refused at load and at install. Locale-prefixed URLs are not matched, as for `page_paths`. A URL under a prefix that resolves to no page is a 404 rendered afresh on every request (it is not stored in the 404 cache) and does not call the plugin, unless the plugin declares `page_path_fallback`. `page_query` is a list of query keys (at most 16; declaring `page` is allowed): `render.page` gets `query` with the first value of each declared key present, a value over 256 bytes is dropped (the key is absent, never truncated) and undeclared keys never reach the plugin. A host before this change (including 0.27 hosts that only carry the contract) ignores both fields: it passes no query, and a plugin that declares only `page_path_prefixes` is called on every page there (site-wide, uncached). Declare `^0.27` to rely on them.

A plugin that also declares `page_path_fallback: true` (SDK 0.34, declare `^0.34`) is called for a path under its prefix that has no page, when the prefix without its trailing slash (`/item` for `/item/`) is a page or an entry. The payload then carries `base_path`, the matched prefix as declared (`/item/`), next to `path`, the requested path. Only the owning plugin sees `base_path`. Return `path_found: true` to claim the path; without it, and on an error, a timeout or an invalid result, the visitor gets the site's 404 and the cookies of that call are not set. `title` (one line, at most 200 characters) replaces the page title and `og:title`. Only the owner's `path_found` and `title` count; other plugins still run in the chain's usual order. Canonical and `og:url` name the requested path, and the base page's hreflang, breadcrumb, JSON-LD and comments are left out. One plugin may own a prefix. See [PLUGIN_API.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/PLUGIN_API.md) for every rule.

Declared cookies are namespaced as `hmp_<plugin>_<name>`, so a plugin never sees the session or CSRF cookie. The host forces `HttpOnly`, `SameSite=Lax` and `Secure` on HTTPS. Values are cookie-safe ASCII up to 2 KiB and `max_age` is at most a year.

### request.redirect

Lets a plugin answer a `GET` or `HEAD` request for one of the exact paths it declared in `redirect_paths` (SDK 0.22: declare `"sdk": "^0.22"` in the manifest, also to use its `limits.hook_timeouts_ms` key), before routing, stored redirects and the page cache. The payload holds `path`, the raw `query`, the `cookies` the plugin declared and the visitor's `country` (an ISO code, or empty; never the address). The result may set `redirect` (`{ "status": 302 | 307, "location": "/same-site/path?query" }`) and `set_cookies` (declared names only, namespaced like `render.page`). A redirect is sent with `Cache-Control: no-store`; a cookie-only answer renders the page normally, but that response is `no-store` with `Vary: Cookie` and never enters the page cache. On a declared path every normal response is sent `private` with `Vary: Cookie` (no `s-maxage`), so a CDN or proxy in front of the site cannot bypass the hook; the page cache inside core is still used. An empty answer, an error, a trap, a timeout or a result that breaks a rule leaves the request to normal handling. Core-owned paths (admin, API, `/p/`, assets, `robots.txt`, sitemaps, feeds) cannot be declared, and a path can belong to one plugin only. The country comes from `HATAMOTO_GEOIP_DB`, reloaded when the file changes. The full contract is in [PLUGIN_API.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/PLUGIN_API.md#requestredirect).

### builder.data

Answers the data-source requests that one page render collected for the page builder (SDK 0.11 and later). The filter is registered only for a plugin that declares `builder_sources` in its manifest and holds the `builder.data` permission. The input carries only the requests that name the plugin's own sources (`ext.<plugin>.<name>`), plus `path`, `language`, `schema_slug` and `entity_id`. Return the same object with `results` set, one per request, matched by `id`. Results for ids that were not sent are ignored.

```json
{ "path": "/weather", "requests": [ { "id": "r1", "source": "ext.weather.forecast", "limit": 3 } ],
  "results": [ { "id": "r1", "items": [ { "title": "Monday", "url": "https://example.com/mon", "attrs": { "temp": "21" } } ] } ] }
```

A `value` source answers with `value` (one string); an `items` source answers with `items`, each with optional `title`, `url`, `excerpt`, `image`, `category`, `author`, `author_url`, `published_at` and an `attrs` map. A non-empty `error` marks one request as failed, and it renders empty. URLs and images go through the server's usual URL checks.

The server sends at most two batched calls per render (the page, then once more for sources only the theme's parts name). Caps, where a broken cap drops the whole result: 16 requests per render, 48 items per result, strings of at most 2048 bytes of valid UTF-8, 16 `attrs` keys per item, and output of at most 64 elements per array and depth 6. The default timeout is 250 ms (override with `limits.hook_timeouts_ms["builder.data"]`, up to 10 seconds) inside a 500 ms budget for the whole batch. A failure leaves the affected values empty and keeps that page out of the page cache. The repository's `examples/plugins/datasource-demo` is a working example.

### Form privacy hooks

`form.submission.purged` (SDK 0.39: declare `"sdk": "^0.39"`) fires after stored submissions were removed, with the `form_id`, the `form_slug`, the `submission_ids` and a `reason`: `deleted`, `purged` (the retention period ended) or `form_deleted`. It holds ids only, so a plugin that copied submissions elsewhere can delete its copies. It reaches only plugins that hold `forms.read`.

`form.submit.before` (SDK 0.39) runs after a public submission passed validation and before it is stored. Return `guest.Reject("reason")` to refuse it: the visitor sees HTTP 422 with the reason, nothing is stored or mailed and uploaded files are discarded. Any other failure lets the submission through. The plugin receives the fields and the source path, never an address or user agent, and needs `forms.read`. Core calls the filter only when a plugin registered it.

### answers.rewrite

Offers better wording for the sentences an editor sends from the Answers page (SDK 0.37: declare `"sdk": "^0.37"`). Only the plugin whose manifest sets `rewrite_provider` and that holds the `answers.rewrite` permission is asked, and if two plugins qualify, none is. The plugin receives the `locale` and up to 20 `sentences` (`id`, `text` of at most 600 bytes, `reason` and `phrase`), and answers with `rewrites`, a list of `{ "id", "text" }` of at most 1200 bytes each. Core keeps only rewrites for ids it sent, cleans them to plain text and escapes them when it inserts them, so a rewrite never adds markup. The default timeout is 20 seconds, up to 45 seconds with `limits.hook_timeouts_ms["answers.rewrite"]`. Any failure gives no rewrites, and the Answers page uses a good answer to stage a suggested edit for review.

## Events between plugins

A plugin can publish events of its own and another plugin can react to them. The emitter lists each event in the manifest `emits` with a small schema, and calls `events.emit` from any hook. The receiver lists the event in `subscribes` and exports `on_event_<plugin>_<event>` (dots and dashes become `_`): `shop.purchase` arrives in `on_event_shop_purchase`. A plugin that uses events declares `^0.35`.

An emit takes effect only when the hook call that made it succeeds. Core keeps the event in a queue and calls each receiver at least once, in no fixed order, and retries a failed call after 1, 5, 15 and 30 minutes before it gives up. The handler gets the event's `id`, `name`, `emitter`, `key`, `emitted_at`, `attempt` and `payload`. Properties the schema marks `x-personal` are removed unless the receiver holds the `events.personal` permission. The owner can switch each emitter and receiver link off on the plugin's Events tab. The full rules are in the [plugin API reference](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/PLUGIN_API.md#events-sdk-035).

## Reading more

Outgoing webhooks for `entity.*`, `form.submitted` and `import.completed` are built into core (see [Webhooks](../admin/webhooks.md)), not a plugin. For the host calls a hook handler can make, continue with [The host API](host-api.md).
