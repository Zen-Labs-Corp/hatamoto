---
title: MCP server
nav_title: MCP server
description: Every tool, scope, limit and audit record of the endpoint AI agents use to read, draft and publish on your site.
---

This page lists everything about the Model Context Protocol (MCP) endpoint at `/mcp`: how it authenticates, the scope each tool needs, every tool and its inputs, and the limits and the audit log. To connect your first agent, follow [Connect an AI agent](connect-an-ai-agent.md).

## Overview

Hatamoto serves [MCP](https://modelcontextprotocol.io), a standard way for AI tools to call functions on a server, at `/mcp`. It uses the streamable HTTP transport of the official Go SDK, and accepts `POST`, `GET` and `DELETE`. An AI agent connected to it can read your content, draft and publish entities, upload media, edit menus and redirects, and read crawler analytics, always inside the limits of the API key it presents.

| Item | Value |
|---|---|
| Address | `https://example.com/mcp` |
| Authentication | `Authorization: Bearer <key>` on every request |
| Key format | `nxk_` followed by 64 hex characters |
| Server name and version | `hatamoto`, `1` |
| Idle session timeout | 30 minutes |
| Default rate limit | 1000 requests per hour per key |

The server's instructions to the agent read: "Hatamoto CMS. Create drafts with entities_create, review them, then entities_publish. Read schemas_get first to learn which attributes a content type takes."

## Keys

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

An API key is a secret string a program uses to act on your site. You create one in three ways:

- In the admin at **Settings > Integrations > API keys** (`<admin>/settings/api-keys`), owner only, with **New API key**. The form has a name, the **Access** checkboxes (one per scope) and **Expires**: never, in 30 days, in 90 days or in a year. The key is shown once after **Create key**.
- With `POST /api/v1/api-keys` as an owner. The same owner-only group has `GET /` (list), `GET /scopes`, `GET /{id}`, `PATCH /{id}` (name, description, scopes, rate limit, active), `POST /{id}/revoke`, `POST /{id}/regenerate` and `DELETE /{id}`. The admin cannot change a key's scopes; the API can.
- With the command line, which needs `DATABASE_URL`:

```bash
hatamoto apikey create --name "docs agent" \
  --scopes read:entities,write:entities,read:reports \
  --out ./agent.key
```

| Flag | Default | Meaning |
|---|---|---|
| `--name` | required | The key name. It appears in the audit log and in version history. |
| `--scopes` | required | Comma-separated scopes. An unknown scope is refused with the list of valid ones. |
| `--out` | none | Write the key to this new file with mode `0600`. Refuses to overwrite an existing file. Without it the key alone is printed on standard output, once. |
| `--as` | the oldest owner | Email of the user the key acts as. |
| `--description` | empty | What the key is for. |
| `--rate-limit` | `0` (the default, 1000) | Requests per hour. |

With `--out` the command prints:

```text
created API key <id> (docs agent, scopes read:entities,write:entities,read:reports)
key written to ./agent.key (mode 0600)
```

The plain key is shown once and never stored. In the admin, **New secret** replaces a key's secret (the old one stops working at once), **Revoke** stops a key for good and **Delete** removes it. The list shows each key's prefix, access, last use and status (**Active**, **Revoked** or **Expired**).

## Who a key acts as

A key acts with the authority of the user who created it, never more. Hatamoto looks up that user's current role on every request, and the key stops working if the creator is deleted or their access ends. A key follows that role's content rules: a key made for an Author publishes only its creator's own entries, and a key made for a Contributor can create drafts and edit its own drafts but never publish, schedule or unpublish. See [Roles and permissions](../admin/roles-and-permissions.md). Content written through MCP is attributed to the key's creator, and the version history tags the change with `[mcp:<key name>]`, followed by the optional `change_summary`.

A request with no key, or with an invalid, revoked or expired key, answers `401`.

## Scopes

Every tool needs exactly one scope. A `read:` scope can never call a write tool. A `write:X` scope implies `read:X` (so `write:seo` can also read SEO settings; the one exception is `write:forms`, which does not imply `read:forms`), and `*` allows everything, except that `read:seo`, `write:seo`, `write:terms`, `write:forms`, `write:settings` and `write:themes` (also through `*`) work only while the key's creator is an owner; a key created by an editor does not get them. The media, menu, redirect, term and forms-write scopes are separate: `write:entities` does not grant them, and keys created before they existed do not gain them, except through `*`. A write scope for menus, redirects, terms or forms also lists that resource: `write:menus` passes `menus_list`, `menus_get` and `GET /api/v1/menus/`, `write:redirects` passes `redirects_list` and the redirect `GET` routes, `write:terms` passes `terms_list` and `GET /api/v1/terms/`, and `write:forms` passes `GET /api/v1/forms/` and `/{id}`.

| Scope | Admin label | Tools |
|---|---|---|
| `read:entities` | Read entities | `entities_list`, `entities_get`, `entities_versions`, `entities_version_get`, `search`, `schemas_list`, `schemas_get`, `terms_list`, `menus_list`, `menus_get`, `redirects_list`, `sitemap_preview`, `llms_txt_preview`, `jsonld_validate`, and the builder read tools `builder_kinds`, `builder_stylespec`, `builder_design`, `builder_get`, `builder_validate`, `builder_render`, `builder_templates_list`, `builder_template_nodes` |
| `write:entities` | Write entities | `entities_create`, `entities_duplicate`, `entities_reorder`, `entities_update`, `entities_restore`, `entities_publish`, `entities_unpublish`, `builder_apply_ops` |
| `read:media` | Read media | none over MCP; unlocks `GET /api/v1/media/` |
| `write:media` | Write media | `media_upload`; also unlocks `POST /api/v1/media/upload` and `GET /api/v1/media/` |
| `write:terms` | Write terms | `terms_create`, `terms_reorder`; also unlocks the term routes over REST and lists terms (`terms_list`) |
| `write:menus` | Write menus | `menus_create`, `menus_update`; also unlocks the menu routes over REST and lists menus (`menus_list`, `menus_get`) |
| `write:redirects` | Write redirects | `redirects_create`, `redirects_delete`; also lists redirects (`redirects_list`) |
| `read:forms` | Read forms | none over MCP; unlocks `GET` on `/api/v1/forms`, `/api/v1/forms/{id}` and `/api/v1/forms/{id}/submissions` |
| `write:forms` | Write forms | none over MCP; unlocks `POST /api/v1/forms/`, `PUT` and `DELETE /api/v1/forms/{id}` and the forms `GET` routes; it cannot list or open submissions, but it can redirect, stop storing or delete them, so trust the program; owner-created keys only |
| `write:settings` | Write settings | none over MCP; unlocks `GET\|PATCH /api/v1/settings/site`, `GET\|PUT /api/v1/settings/site/theme`, `GET\|PUT /api/v1/settings/tracking` and `GET\|PUT /api/v1/settings/site-access`; can redirect form submissions sent to the notification email; owner-created keys only |
| `write:themes` | Write themes | none over MCP; unlocks `GET /api/v1/themes/`, `GET\|PUT /api/v1/themes/{name}/settings`, `POST /api/v1/themes/upload`, `POST /api/v1/themes/install` and `POST /api/v1/themes/{name}/activate`; owner-created keys only |
| `read:seo` | Read SEO settings | `seo_get`, `seo_preview`, `seo_analyze`, `seo_404_list` |
| `write:seo` | Change SEO settings | `seo_update` |
| `read:comments` | Read comments | `comments_list` |
| `write:comments` | Moderate comments | `comments_approve`, `comments_spam`, `comments_reply` |
| `read:reports` | Read reports | `analytics_crawler_hits`, `analytics_first_crawls`, `analytics_google`, `analytics_ai_referrals`, `analytics_traffic`, `analytics_conversions` |
| `*` | Everything (full access) | all of the above |

The comment scopes are not owner-only: an editor can create a key that holds them, and `*` includes them. `comments_list` shows pending, approved, spam or trashed comments (never the commenter's email, hashes, IP address or user agent) and returns `has_more` instead of a total. `comments_approve` and `comments_spam` act like the buttons on the Comments screen, and `comments_spam` blocks the commenter and is marked destructive. `comments_reply` adds an approved reply under the name of the user who created the key. Webhooks and plugin events fire from the same transitions as in the admin.

The scope list also contains `read:citations`, `write:reports`, `read:query_suites` and `write:query_suites`. No MCP tool uses them.

`write:settings` has no MCP tool; it unlocks `GET|PATCH /api/v1/settings/site` (including `favicon_url`), `GET|PUT /api/v1/settings/site/theme` (design tokens), `GET|PUT /api/v1/settings/tracking` and `GET|PUT /api/v1/settings/site-access`. `write:themes` has no MCP tool; it unlocks `GET /api/v1/themes/`, `GET|PUT /api/v1/themes/{name}/settings`, `POST /api/v1/themes/upload`, `POST /api/v1/themes/install` and `POST /api/v1/themes/{name}/activate`. `write:terms` also unlocks `POST /api/v1/terms/` and `PUT` and `DELETE /api/v1/terms/{id}`; listing (`GET /api/v1/terms/`) needs `read:entities` or `write:terms`, as `terms_list` does. `read:entities` also unlocks `GET /api/v1/schemas/` and `GET /api/v1/schemas/{id}`; schema writes stay with the owner's signed-in session. `write:menus` also opens `POST /api/v1/menus/`, `PUT` and `DELETE /api/v1/menus/{id}`, `POST` and `PUT /api/v1/menus/{id}/items` (`PUT` replaces every item), `PUT` and `DELETE /api/v1/menus/{id}/items/{itemId}` and `POST /api/v1/menus/{id}/items/reorder`. `write:redirects` also opens `POST /api/v1/redirects/` and `PUT` and `DELETE /api/v1/redirects/{id}`; listing redirects (`GET /api/v1/redirects/` and `GET /api/v1/redirects/explain`) needs `read:entities` or `write:redirects`, as `redirects_list` does. The media scopes also open two REST routes: `GET /api/v1/media/` (list, `read:media` or `write:media`) and `POST /api/v1/media/upload` (`write:media`). The comment scopes are reachable only through MCP. The two SEO scopes also open one REST route, `GET|PATCH /api/v1/settings/seo`. `read:forms` opens `GET` on the forms list, one form and its submissions. `write:forms` opens `POST /api/v1/forms/` and `PUT` and `DELETE /api/v1/forms/{id}`, and lists forms. It cannot list or open stored submissions, but changing a form's settings can send future submissions to another address, stop storing them or shorten retention, and deleting a form deletes its submissions: give it only to programs you trust with your form data. Apart from that, a REST API key reaches only a fixed list of routes: entities and their versions, the theme render preview, internal-link suggestions and inserts, and those media, SEO, site settings, tracking, site access, themes, forms, redirects, menus, terms and schemas routes.

A tool call without the needed scope fails with `forbidden: the API key lacks the <scope> scope`. The call is still written to the audit log.

## Tools

Lists return at most 100 rows. The default page size is 20 for `entities_list` and the analytics tools, 10 for `search`, and 50 for `terms_list` and `redirects_list` (which take `per_page`).

| Tool | Notable inputs | What it does |
|---|---|---|
| `entities_list` | `schema`, `status`, `search`, `page`, `limit` | Newest first, drafts included. `search` matches part of the name. |
| `entities_get` | `id` | One entity with its attributes. |
| `search` | `query`, `page`, `limit` | Full-text search over published content, best match first, as the site search shows it. |
| `entities_create` | `schema`, `name`, `slug`, `locale`, `attributes` | Creates a draft. The slug is made from the name when empty. Nothing is public until `entities_publish`. |
| `entities_update` | `id`, `name`, `slug`, `locale`, `attributes`, `change_summary`, `version`, `merge`, `dry_run`, byline fields | Stores a new version. `attributes` replaces the whole object; `merge: true` changes only the keys sent. `dry_run: true` returns the changes and version without storing anything. |
| `entities_versions` | `id`, `page`, `limit` | Stored earlier versions, newest first, with `current_version`. `limit` defaults to 20 and is clamped to 100; the answer reports the `page` and `limit` used. |
| `entities_version_get` | `id`, `version` | The attributes of one stored version, as stored (`page_doc` included). |
| `entities_restore` | `id`, `version`, `expected_version` | Stores an earlier version as a new version, summary `[mcp:<key name>] Restored from version N`. `expected_version` is optional; if the entity has moved on the call is refused with `conflict:` and nothing is stored. A published entry may be held for review (`pending_review`). |
| `entities_duplicate` | `id` | Copies a page or post into a new draft named `Copy of <name>` in the same language and under the same parent. People and reusable blocks are refused. |
| `entities_reorder` | `id`, `position`, `parent_id`, `clear_parent` | Sets where a page or post sits among its siblings. A move to another parent changes the address (the old one redirects) and counts as an edit. |
| `builder_kinds`, `builder_stylespec`, `builder_design`, `builder_get`, `builder_validate`, `builder_render`, `builder_templates_list`, `builder_template_nodes` | `entity_id`, `ops`, `ids` | Read the visual builder's node kinds, style rules and design settings, read a page's layout, and check or render a change without storing it. |
| `builder_apply_ops` | `entity_id`, `version`, `ops`, `publish` | Applies layout edits (insert, remove, move, set a prop or style, wrap, unwrap, duplicate) and stores one new version. `publish: true` also publishes a page that is not yet live, through the same status change as `entities_publish`, so the same role rules apply. |
| `entities_publish`, `entities_unpublish` | `id`, `version` | Publish puts the entity at its URL, in the sitemap and in `llms.txt`. Unpublish returns it to draft. |
| `schemas_list`, `schemas_get` | `slug` | Content types, their JSON Schema and URL settings. Read `schemas_get` first to learn which attributes a type takes. |
| `terms_list`, `terms_create` | `kind` (`tag` or `category`), `name`, `slug`, `search` | Tags and categories with usage counts. A listed term carries its `seo` when one is saved, but `terms_create` takes none: a term's search appearance is edited on its admin page only. |
| `menus_list`, `menus_get`, `menus_create`, `menus_update` | `id`, `slug` or `location` (`header`, `footer` or `sidebar`); `name`, `slug`, `items` | Menus and their nested items. `menus_create` makes an empty menu; fill it with `menus_update`. If another menu already holds the `location`, the older menu keeps it until you move it in the admin. |
| `redirects_list`, `redirects_create`, `redirects_delete` | `source_path`, `target_url`, `status_code`, `id` | Redirect rules. Status is `301` (default), `302`, `307` or `308`. Whole-segment `*` and a trailing `**` are wildcards. |
| `media_upload` | `filename`, `data_base64`, `alt_text`, `caption` | Adds a file to the media library. |
| `sitemap_preview` | `sub` | The sitemap XML as crawlers get it now, or one child sitemap, with counts of `<url>` and `<sitemap>` entries. |
| `llms_txt_preview` | none | The `/llms.txt` text as crawlers get it now. |
| `jsonld_validate` | `entity_id` | Renders and checks a page's JSON-LD and the content type's JSON-LD annotations. See [JSON-LD](json-ld.md#the-checker). |
| `analytics_crawler_hits` | `from`, `to`, `entity_id`, `limit` | AI crawler fetches per page and agent. With `entity_id`, also that page's last fetch per agent, first crawl, and `search_first_crawl_at` (first search engine crawl). |
| `analytics_first_crawls` | `from`, `to`, `limit` | Pages first crawled in the range, which agent, and how long after publishing. |
| `analytics_google` | `from`, `to`, `filter`, `limit` | Googlebot crawling: crawls, verified share, pages crawled of published, median publish to first crawl, and per-page rows. `filter` is `all`, `not-crawled`, `errors` or `stale`. |
| `analytics_ai_referrals` | `from`, `to` | Visits sent by AI assistants, per day, with `total_visits`. |
| `analytics_traffic` | `from`, `to`, `by`, `limit` | Visits, pageviews and engaged share by `channel`, `source`, `campaign`, `page`, `device` or `country`. Counts only; no visitor, IP or user agent fields. See [Crawler analytics](crawler-analytics.md). |
| `analytics_conversions` | `from`, `to`, `touch`, `by`, `limit` | Form submissions (leads) by `channel`, `source`, `campaign`, `page` or `form`, for the `first` (default) or `last` touch of the submitter's tab, with `total_leads` and `unattributed_leads`. Spam is not counted. Counts only: no submitter emails or field values. |

The analytics tools take dates as `YYYY-MM-DD`, inclusive and in UTC. The default range is the 30 days ending today; with only `to`, `from` is 29 days before it. `from` after `to`, or a range longer than 366 days, is refused.

Seven tools are marked destructive in their annotations, so well-behaved clients ask before running them: `entities_update`, `entities_restore`, `entities_unpublish`, `builder_apply_ops`, `menus_update`, `redirects_delete` and `comments_spam`. All tools that only read are marked read-only.

## How the tools behave

- **Same services as the API.** Tools call the internal services directly, not the HTTP API, so validation, slug rules, rich-text sanitising, plugin `before_save` hooks and cache invalidation behave the same way.
- **Page documents.** `attributes.page_doc`, the node tree of the visual builder, can be sent to create and update. It is validated and its component content sanitised. An invalid document fails with `invalid page_doc: ...`. Sending a changed `page_sections` for a page that already has a document fails with `page_sections can no longer change a page that has a page_doc; send attributes.page_doc (docs/BUILDER.md)` (REST: 422 `page_sections_removed`, so match on that `code` rather than the message); sending the stored or derived value back is accepted, and a page without a document that is sent `page_sections` is converted to a document once. Omitting `page_doc` on update keeps the stored one. `entities_update` replaces `attributes` as a whole, so read the entity, change it and send it back, or set `merge: true` to change only the keys you send (`null` removes a key, nested objects merge, arrays replace whole; `page_doc: null` keeps the stored document).
- **Stale versions.** `entities_restore` is the exception: its `version` is the version to restore, and the optional `expected_version` carries the check. `version` is optional on `entities_update`, `entities_publish` and `entities_unpublish`. Send the `entity.version` that `entities_get` returned: if the entity has changed since, the call is refused with `conflict: stale version X; current version is Y (re-read with entities_get)` and nothing is stored. The check is atomic with the write. Without `version` the call works as before. The version counts attribute (content) versions: changes to the name, slug, locale, the separate `metadata` column, parent, byline and status do not advance it, so two such changes holding the same `version` can both succeed. `version` works the same with `merge: true`; without it a merge can overwrite a concurrent change to another attribute.
- **Bylines.** The byline is separate from `attributes`: use `byline_person_id` (an entity of the person type), `byline_org` (`true` credits the site organisation, `false` clears it) or `clear_byline`. Omit all three to leave it alone. Once an entity is credited, `attributes.author` and `attributes.author_name` are overwritten with the credited name on update, so a stale copy cannot revert the credit.
- **Media.** `media_upload` takes standard base64. The encoded size is checked against the documents and images limit (Settings > Media; at most `MEDIA_MAX_SIZE_MB`, for every type) before decoding. The type is sniffed from the bytes and must match the file extension: jpg, png, gif, webp, pdf, mp4 and webm are accepted, and so are docx, xlsx, pptx, odt, ods, odp and zip (sent as downloads), SVG never. Larger audio and video go through the admin uploader or the REST API, which allow the audio and video limit (Settings > Media; at most `MEDIA_MAX_AV_MB`, default 300).
- **Menus.** `menus_create` makes an empty menu from `name` (optional `slug` and `location`); set its items with `menus_update`. If another menu already holds that `location`, the older menu keeps it and keeps rendering until it is moved in the admin; the new menu does not take it over. `PUT /api/v1/menus/{id}/items` takes the same `items` list over REST. `menus_update` with `items` replaces every item; without `items` the items are left alone. Items are a flat list with `key` and `parent_key`, and a parent must come before its children. Each item has a `label` and a `link_type` (`entity` with `entity_id`, `external` or `custom` with `url`, or `archive` with `schema_slug`). The list is validated first, then everything is written in one transaction, so a bad item leaves the live menu untouched. The result is the saved menu plus a `warnings` list (always present, empty when all is well): an item with no target, such as an `entity` item without `entity_id`, is saved and renders as plain text, and each one is named there.
- **Previews are real.** `sitemap_preview` and `llms_txt_preview` fetch the real route in process, with the user agent `hatamoto-mcp-preview` and the host of `PUBLIC_BASE_URL`. Output over 64 KB is cut and flagged with `truncated`. `sub` may hold only lowercase letters, digits, `-` and `_`, up to 64 characters.
- **Locale.** Entity results carry a `locale` (a BCP 47 tag such as `en` or `fr`). `entities_create` takes an optional `locale` and stores the site language when it is empty; `entities_update` keeps the stored one when it is omitted. A slug is unique per schema and locale. The public site serves an entry when its locale is a public locale in Settings > Locales (the default locale at the root unless you give it a prefix too, other locales under their address prefix) or when it is shared (`und`); an entry in a locale the site does not list is stored but not served.
- **Errors.** Known errors (not found, slug taken, validation failed, a bad parent, a rejected redirect pattern, a file too large) keep their text. Anything else is logged on the server and the agent sees `internal error`.

## Rate limit and sessions

- **Rate limit.** Each key has an hourly request limit, `1000` by default (a value that is not positive is treated as the default). A token bucket also smooths bursts, allowing about a tenth of the hourly limit at once, with a floor of ten. The limit applies to every HTTP request to `/mcp`, including `initialize`, list and ping calls. Over the limit the answer is `429` with `Retry-After: 1`.
- **Sessions.** The `initialize` answer carries an `Mcp-Session-Id` header; send it back on later requests. Idle sessions close after 30 minutes.
- **Request size.** A request body may hold a base64 upload of the largest allowed media file plus 1 MiB.

## Origin check

A request that carries an `Origin` header, which means a browser, must come from the site's own origin (taken from `PUBLIC_BASE_URL`) or from an origin listed in `HATAMOTO_MCP_ALLOWED_ORIGINS`, a comma-separated list. Anything else is refused with `403 Forbidden: origin not allowed`. Without `PUBLIC_BASE_URL`, every browser origin not on the list is refused. Agents and command-line clients send no `Origin` header and are not affected.

```bash
HATAMOTO_MCP_ALLOWED_ORIGINS=https://tools.example.com,https://app.example.com
```

Behind a reverse proxy on the same host, such as Caddy, nginx or Apache, nothing else is needed for access. MCP answers with a stream, so nginx and Apache must pass it on unbuffered; the files in [Reverse proxy and TLS](../operate/reverse-proxy-tls.md) already do. The SDK's loopback `Host` check is switched off, because every request already needs a secret bearer key. See the [configuration reference](../operate/configuration-reference.md) for the variable.

## Audit log

Every tool call, allowed or refused, writes a row to the `hatamoto_mcp_audit` table: time, key id and name, tool, success, error text and the arguments. Strings longer than 200 bytes are shortened, and arguments over 4 KB are replaced by a note with their size, so a base64 upload never lands whole. Each call is also written to the server log as `mcp tool call`. A failed audit insert is logged and never fails the call. The calls also appear on the admin Audit log as source Agent. The worker deletes audit rows older than 90 days unless the owner raises the period under Audit log, Keep entries for.

```sql
SELECT at, api_key_name, tool, ok, error
FROM hatamoto_mcp_audit
ORDER BY at DESC
LIMIT 20;
```

## Good practice

Give each agent its own key with the fewest scopes it needs. A research agent needs `read:entities` and perhaps `read:reports`. `write:entities` includes `entities_publish` and `entities_unpublish` as well as `entities_create`, `entities_update` and `entities_restore`. What the key may publish depends on the role of the account it is made for. A key made by an owner, editor or reviewer can, with Review off, put pages live or take them down with no human step. For an agent that drafts but never publishes or unpublishes, make its key for a Contributor account: `hatamoto apikey create --name "drafts agent" --scopes read:entities,write:entities --as contributor@example.com --out ./agent.key`. It can create drafts and edit its own drafts, and a person with publish rights decides what goes live, with Review on or off. Keys made in the admin belong to the owner, so this key is made on the server. Other ways to keep a person in the loop: do not give an agent `write:entities`, or turn Review on and make its key as an Editor or Author (publishing is held, unpublishing is not). Set an expiry, replace secrets with **New secret** in the admin, and watch the audit table. To keep changes reviewable and undoable, follow [Edit your site with AI safely](edit-your-site-with-ai-safely.md).
