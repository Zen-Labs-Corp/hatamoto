---
title: How Hatamoto works
nav_title: How Hatamoto works
description: The mental model in one page: what runs, how a page reaches a visitor, where data lives and what extends it.
---

The mental model in one page: what runs, how a page reaches a visitor, where your data lives and what extends it. Each part links to a page that goes deeper.

## One program, one database

Hatamoto is the program `hatamoto` and a Postgres database. Everything else runs inside that one program:

| Role | Parts |
|---|---|
| Answers | The public site, the admin (at a private address), the JSON API at `/api/v1`, the MCP endpoint at `/mcp` for AI tools, plugin routes at `/p/<plugin>/...` |
| Does the work | The theme engine, the page cache, redirects, background jobs, the plugin sandbox (WebAssembly) |
| Keeps it running | The supervisor, the update agent, backups before updates |
| Stores | Postgres, the uploads folder (or an S3-compatible bucket), the data directory (secrets and state) |

There is no Node runtime, no Redis, no search server and no separate worker. To restore a site you need the database, the uploads and the data directory: [Find where your data lives](../architecture/where-your-data-lives.md) shows what each one holds.

## How a page reaches a visitor

Every request goes through the same stages, in this order:

1. **Security headers and a request id.** Every response gets security headers and an `X-Request-ID` header. A reverse proxy can set it, so one id follows a request through both servers.
2. **A route is picked** from a table that is fixed at start-up: API, admin, MCP, plugin, or the catch-all for public pages.
3. **The page cache.** A cached public page is sent straight away.
4. **Redirects.** Redirect rules are checked before any content, so an old address always forwards.
5. **Content match.** The address is matched to a published page, post or listing.
6. **Render.** The theme's templates build the HTML on the server. It is sent, and cached when that is safe.

[Follow a page request through the server](../architecture/how-a-page-is-served.md) shows each stage with `curl`.

## Content: entities, types and terms

| Word | Meaning |
|---|---|
| Entity | Any piece of content: a page, a post, a person, a room, a story. Every save increments its version and keeps a history. |
| Content type | Decides an entity's fields and its address, for example a post archive at `/blog`. Kits and plugins can add types. |
| Terms | Groups such as categories and tags, or any kind you name. Each has its own archive page. |
| Page document | What the builder saves: a tree of elements and sections that the theme renders. |

## Three ways to extend it

| | What it changes | How |
|---|---|---|
| Themes | The look | HTML templates, partials, sections and CSS. Missing files fall back to the built-in theme. |
| Plugins | The behaviour | WebAssembly modules in a sandbox. They use hooks, a host API and their own data, and each needs a permission from the owner. |
| Kits | A whole site | A signed bundle of plugins, a theme, content types, pages and menus, applied in one step. |

A **section** is a block an editor can place on a page. A theme supplies it as a template plus a **schema**, the list of fields the editor fills in. A **hook** is a point where a plugin joins in: an action runs when something happens, a filter changes a value before it is used.

## Updates you can undo

The **supervisor** (`hatamoto supervise`) starts the server as a child process and watches it. When a signed release arrives on your **channel**, the stream of releases you follow, it takes a backup, switches to the new version and checks that it starts and answers. If the check fails, it rolls back. You can pin a version or turn updates off. See [See how updates work](../updates/overview.md).

## Go deeper

These commands run on the server. With Docker, put `docker compose exec hatamoto` in front of `hatamoto`.

```bash
# what is running, and which version
hatamoto version --json
# every address the server answers
hatamoto routes | head
# is it up?
curl -i http://127.0.0.1:8090/health
# can it reach the database?
curl -i http://127.0.0.1:8090/ready
```

`/health` answers `ok` to anyone. `/ready` also checks the database connection.

- [See how Hatamoto is put together](../architecture/overview.md)
- [Find where your data lives](../architecture/where-your-data-lives.md)
- [Plugin runtime](../architecture/plugin-runtime.md)
- [Stack and package map](../architecture/package-map.md)
