<p align="center"><img src="docs/images/logo.svg" width="72" height="72" alt="Hatamoto"></p>

<h1 align="center">Hatamoto</h1>

<p align="center"><strong>Stand close. Serve well.</strong></p>

<p align="center">
The batteries-included CMS for the agentic era: builder, content types, localization, SEO, caching, forms,
comments, redirects, AI analytics, auto linking, schema, a media library, a REST API and MCP in one Go binary plus Postgres.<br>
Open source, no plugin stack, no PHP, no Node, install stats on by default, one switch to turn them off.
</p>

<p align="center">
  <a href="https://github.com/Zen-Labs-Corp/hatamoto/actions/workflows/ci.yml"><img src="https://github.com/Zen-Labs-Corp/hatamoto/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/Zen-Labs-Corp/hatamoto/releases/latest"><img src="https://img.shields.io/github/v/release/Zen-Labs-Corp/hatamoto?sort=semver&label=release" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-Apache--2.0-blue" alt="Licence: Apache-2.0"></a>
</p>

<p align="center">
  <a href="https://hatamoto.dev">Website</a> ·
  <a href="https://hatamoto.dev/docs">Docs</a> ·
  <a href="docs/README.md">Docs in this repo</a> ·
  <a href="docs/site/getting-started/index.md">Get started</a> ·
  <a href="https://hatamoto.dev/plugins">Plugins</a> ·
  <a href="https://hatamoto.dev/themes">Themes</a> ·
  <a href="docs/ROADMAP.md">Roadmap</a> ·
  <a href="SECURITY.md">Security</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/builder-dark.webp">
    <img src="docs/images/builder.webp" width="900" alt="The visual page builder: the layers of the home page on the left, the page on a canvas with desktop, tablet and phone sizes, and the selected headline's settings on the right.">
  </picture>
</p>

## Get started

**On a server** (a Linux VPS with a domain):

```sh
curl -fsSL https://hatamoto.dev/install.sh | sudo sh
```

It sets up Postgres, Hatamoto under systemd and Caddy for automatic HTTPS, with nightly backups and signed
automatic updates. [Install on a VPS](docs/site/getting-started/install-vps.md) shows how to verify the script first.

**Try the demo:** [demo.hatamoto.dev](https://demo.hatamoto.dev), a public demo site that resets every hour.

**Docker** (starts Postgres too):

```sh
git clone https://github.com/Zen-Labs-Corp/hatamoto.git && cd hatamoto
docker compose up
```

`docker-compose.yml` runs the signed release image `ghcr.io/zen-labs-corp/hatamoto:v1.5.2`:

```yaml
    image: ghcr.io/zen-labs-corp/hatamoto:v1.5.2
```

Replace the tag with the [latest release](https://github.com/Zen-Labs-Corp/hatamoto/releases/latest). Check its
signature: [Verify a download](docs/site/updates/verify-a-download.md). To build from this checkout instead:
`docker compose -f docker-compose.yml -f docker-compose.build.yml up --build`.

**Or the binary** (Linux or macOS, Intel or ARM), pointed at your own Postgres:

```sh
OS=$(uname -s | tr A-Z a-z); ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fL "https://github.com/Zen-Labs-Corp/hatamoto/releases/latest/download/hatamoto-$OS-$ARCH.tar.gz" | tar -xz --strip-components=1 "hatamoto-$OS-$ARCH/hatamoto"
DATABASE_URL=postgres://user:pw@localhost:5432/hatamoto?sslmode=disable ./hatamoto serve
```

The server prints a setup address in its log (`docker compose logs hatamoto`). Open it to create
your account and site. The admin lives at a private address of its own, which `hatamoto admin-url`
prints at any time. More: [Install with Docker](docs/site/getting-started/install-docker.md),
[Install the binary](docs/site/getting-started/install-binary.md), [First run](docs/site/getting-started/first-run.md),
[Trust and signing](docs/site/updates/trust-and-signing.md).

## Hosting

[![Host on hatamoto.io](https://img.shields.io/badge/Host_on-hatamoto.io-111111?style=for-the-badge)](https://app.hatamoto.io/signup)

hatamoto.io is our own managed hosting for Hatamoto sites.

Prefer to host it yourself? Deploy on a cloud platform: [Deploy on Render or DigitalOcean](docs/site/getting-started/deploy-render-digitalocean.md).
On a plain server: `curl -fsSL https://hatamoto.dev/install.sh | sudo sh`
DigitalOcean droplet image: see [deploy/digitalocean/README.md](deploy/digitalocean/README.md) (Packer template).

> **Status: v1, plugin SDK v0.** It runs [hatamoto.dev](https://hatamoto.dev) in production. The plugin SDK
> can still change between its minor versions. What stays stable, and for how long: [STABILITY.md](STABILITY.md).

## A look around

Every screenshot below is a real Hatamoto server with a seeded demo site, captured by
[`scripts/homepage-shots`](scripts/homepage-shots/README.md) (`SHOTS_SET=readme`), so they are regenerated
when the admin changes.

### Write and build pages

Posts get a writing editor with SEO checks, scheduling and suggested internal links. Pages get the visual
builder above: sections and blocks you rearrange on a canvas, previewed at desktop, tablet and phone sizes,
with undo, history and keyboard shortcuts. [Page editor](docs/site/admin/page-editor.md),
[Builder reference](docs/site/admin/builder-reference.md)

![The post editor: a post with a heading selected and the formatting toolbar, and the publish, schedule, slug and featured image settings in the side panel](docs/images/editor.webp)

### Build your own content types, no custom fields plugin

Pages, posts and people come built in. For anything else (services, team members, case studies, events,
products to show), an owner makes a content type in the admin under **Settings > Entity models > Entity types**
and adds its fields from a list: one-line and multi-line text, rich text, HTML, numbers, whole numbers, yes/no,
a choice from a list, images, web addresses, tags, links to other entries and repeating groups. Fields can be
dragged into order, grouped under headings and marked required, and the edit form is built from them.

Each type has its own address pattern, archive page, sitemap group and JSON-LD type. On WordPress this takes a
post type plugin plus a custom fields plugin such as ACF; here it is part of core, and ACF fields come across
in a WordPress import. [Entity types and taxonomies](docs/site/admin/entity-types-and-taxonomies.md),
[URL patterns](docs/site/ai-seo/url-patterns.md)

### An API for every content type

A content type is usable from other programs the moment you save it. No code to write and nothing to generate:

- **REST API** (`/api/v1/entities`, `/api/v1/schemas`, `/api/v1/media`, ...) with API keys limited by scope.
  Every write is checked against the type's fields, and `If-Match` stops two writers overwriting each other.
  [API keys](docs/site/admin/users-and-api-keys.md)
- **Public content API**, read-only and off until the owner turns it on: the published entries of any type at
  `/api/v1/public/content/{type}`, with paging and caching. [Public content API](docs/site/admin/public-content-api.md)
- **MCP**, with tools to list types and read, write and publish their entries. [MCP](docs/site/ai-seo/mcp.md)

### See who reads your site, people and AI

The overview shows what changed this week and what needs a review. Analytics are cookieless and count AI
assistants as a channel of their own. The crawler report shows which AI agents fetch which pages, checks that
each one is who it claims to be, and lets you allow or block a whole purpose (training, search, user fetches).
[AI and SEO](docs/site/ai-seo/index.md), [Crawler analytics](docs/site/ai-seo/crawler-analytics.md)

<table>
  <tr>
    <td width="50%"><img src="docs/images/overview.webp" alt="The admin overview: published pages, drafts, new form submissions, AI-referred visits and missing pages, then site health and the pages AI crawlers fetch most."></td>
    <td width="50%"><img src="docs/images/ai-analytics.webp" alt="AI analytics overview: AI fetches, AI-referred visits and AI share of traffic, with both plotted per day."></td>
  </tr>
</table>

![AI crawlers: fetches by purpose and every agent with its verification status and an Allow or Block switch per purpose](docs/images/ai-crawlers.webp)

### Let agents publish through MCP

Hatamoto is an MCP server. An agent connects with an API key and gets tools for content, the page builder,
media, SEO and analytics, limited to the scopes on its key as set by the admin. This session is real: the agent drafts a post,
publishes it, and the page is live. [MCP](docs/site/ai-seo/mcp.md), [Connect an AI agent](docs/site/ai-seo/connect-an-ai-agent.md)

<table>
  <tr>
    <td width="50%"><img src="docs/images/mcp.webp" alt="A real MCP session: an agent connects with an API key, lists the tools, creates a draft post and publishes it, and the new page answers 200."></td>
    <td width="50%"><img src="docs/images/api-keys.webp" alt="Creating an API key: a name, one switch per scope such as read and write entities, media, redirects and SEO, and an expiry."></td>
  </tr>
</table>

### A media library that makes images light

Upload up to 20 files at once. JPEG, PNG and WebP uploads get resized copies plus WebP and AVIF versions,
kept only when they are smaller and served in a `<picture>` element, and **Rebuild copies** applies new settings
to older images. Files go in folders, and a private folder gives its files no public address. **Replace file**
keeps the address, so pages keep working. SVG uploads are cleaned of scripts, location tags are removed from
photos, images with no alt text get a **Missing** badge, and the library can live on local disk or S3-compatible
object storage. [Media](docs/site/admin/media-menus-redirects.md),
[Media object storage](docs/site/operate/media-object-storage.md)

### Move from WordPress without losing a URL

Point the importer at a WordPress export and it reports what it found before anything changes: content,
permalinks and the URL pattern that keeps them, the SEO plugin, page builders and forms it detected, and how
much will come across unchanged. Every old address that moves gets a permanent redirect.
[Move your site](docs/site/migrate-contribute/wordpress-import.md)

<table>
  <tr>
    <td width="50%"><img src="docs/images/wordpress-import.webp" alt="The WordPress import scan report: posts, pages, media, terms, authors and menus found, how the old permalinks map to a URL pattern, which plugins and page builders were detected, and the expected fidelity per item."></td>
    <td width="50%"><img src="docs/images/redirects.webp" alt="Redirect rules with from, to, type, hits and an on or off state."></td>
  </tr>
</table>

### Plugins and updates you can trust

Plugins and themes are signed WebAssembly packages. Before you install one you see who signed it and every
permission it asks for, and the risky ones are off until you switch them on. Updates are signed too: they
install in your maintenance window, and a release that fails its health check rolls back on its own.
[Plugins](docs/site/plugins/index.md), [Updates](docs/site/updates/index.md)

<table>
  <tr>
    <td width="50%"><img src="docs/images/plugins.webp" alt="Installing the gtm plugin: signed by a key, what it will and will never be able to do, and its JavaScript switched off until you allow it."></td>
    <td width="50%"><img src="docs/images/updates.webp" alt="Settings, Updates after a failed update: the new version failed its health check, so the site went back to the previous version on its own, with the reason and a Retry button."></td>
  </tr>
</table>

<details>
<summary><strong>More: forms, menus, internal links, URL patterns, caching</strong></summary>
<br>

<table>
  <tr>
    <td width="50%"><img src="docs/images/forms.webp" alt="Form submissions for the Contact form, with unread ones marked, a 30-day activity strip and an Export CSV button."><br><sub>Forms with a spam filter and CSV export. <a href="docs/site/admin/forms.md">Forms</a></sub></td>
    <td width="50%"><img src="docs/images/menus.webp" alt="The menu editor: the Header menu's items, reordered by dragging or with the buttons, nested by indenting."><br><sub>Menus, edited and previewed in the admin. <a href="docs/site/admin/media-menus-redirects.md">Menus</a></sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/linking.webp" alt="Internal linking rules: phrases, the page each one links to, a priority and an on or off state."><br><sub>Internal linking rules that turn phrases into links. <a href="docs/site/admin/settings-users-email.md">Settings</a></sub></td>
    <td width="50%"><img src="docs/images/url-patterns.webp" alt="A content type's address pattern, archive address, archive title and structured data type."><br><sub>Addresses are patterns you set per content type. <a href="docs/site/ai-seo/url-patterns.md">URL patterns</a></sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/cache.webp" alt="Page cache settings: on, how long pages are kept, a size limit and compressed responses."><br><sub>A page cache and compression built in. <a href="docs/site/admin/performance-cache.md">Performance</a></sub></td>
    <td width="50%"><img src="docs/images/site.webp" alt="The public blog archive of the demo site in the built-in theme."><br><sub>The built-in theme, light and dark. <a href="docs/site/themes/index.md">Themes</a></sub></td>
  </tr>
</table>

</details>

### Themes

Themes are signed packages too. Install one, then change its colours, fonts and layout parts from the admin
without touching code. [Browse themes](https://hatamoto.dev/themes), [Write a theme](docs/THEMES_WRITE_AND_SUBMIT.md)

![Four themes: Hanshi, a journal; Hearth, an advisory firm; Kaizen, a dark journal; and Nagi, a quiet journal](docs/images/themes.webp)

## Features

- A fast, server-rendered site with a good default theme, a blog and pages.
- A proper **blog editor** and a visual **page editor**. [Admin guide](docs/site/admin/index.md)
- A **content type builder**: your own types and fields in the admin, so no custom fields plugin is needed. [Entity types](docs/site/admin/entity-types-and-taxonomies.md)
- **Localization** built in: several locales on one site, linked translations, hreflang and per-locale sitemaps. [Localization](docs/site/admin/localization.md)
- A **REST API**, a read-only **public content API** and **MCP** for every content type, with nothing to generate. [Public content API](docs/site/admin/public-content-api.md)
- A **media library** with WebP and AVIF copies, folders, private folders and object storage. [Media](docs/site/admin/media-menus-redirects.md)
- **WordPress import** that keeps every old URL working, with a URL audit. [Move your site](docs/site/migrate-contribute/wordpress-import.md)
- **AI-crawler analytics** (which AI read which page, and did it send visitors), `llms.txt`, JSON-LD and a knowledge graph. [AI and SEO](docs/site/ai-seo/index.md)
- **Comments**, built into core and off until an owner turns them on in **Settings > Comments**. Comments with links and first comments wait in a moderation queue; trust levels, blocklists, reply emails and per-type or per-entry controls are built in, and posting works without JavaScript. [Comments](docs/COMMENTS.md)
- Sandboxed one-click **plugins** and **themes** (WebAssembly), nothing to compile. [Plugins](docs/site/plugins/index.md), [Themes](docs/site/themes/index.md)
- An **MCP server**, so AI agents can write and publish through the CMS. [MCP](docs/site/ai-seo/mcp.md)
- Signed releases with automatic updates you control. [Updates](docs/site/updates/index.md), [docs/UPGRADES.md](docs/UPGRADES.md)

## Roles and permissions

Every account has one of six roles. By default:

| Role | Publish | Edit others' work | Review | Users and settings |
|---|---|---|---|---|
| Owner | Yes | Yes | Decides, publishes without review | Yes |
| Editor | Yes | Yes | Decides; held when review is on | No |
| Author | Own entries | No | Sends own entries for review | No |
| Contributor | No | No | Sends own entries for review | No |
| Reviewer | Yes | Yes | Decides, publishes without review | No |
| Read-only | No | No | No | No |

API keys act within the creator's role. [Roles and permissions](docs/site/admin/roles-and-permissions.md)

## Localization

Localization is built into core, with no translation plugin. One site, one or more locales:

- The site language sets the feeds and, on a one-locale site, `<html lang>` and JSON-LD.
- **Settings > Locales**: add a locale, switch it on when it is ready. Each locale has its own address prefix,
  such as `/fr/about`.
- **Translations**: each locale has its own copy of a page, linked to the others, with hreflang links and
  per-locale sitemaps. A content type can also be shared by all languages.
- **Business details** per locale, used in structured data.
- **Visitor entry** sends visitors to the locale that suits them (off by default).
- **Theme strings**: translate the theme's own text per locale.
- Convert region page trees into locales once; addresses stay the same.

The admin itself is in English. [Localization](docs/site/admin/localization.md)

## How it fits together

One program, `hatamoto`, and one Postgres database. The site, the admin, the JSON API, the MCP endpoint,
background jobs and the plugin runtime all run in that one process: no Node, no Redis, no search server,
no separate worker. [Architecture](docs/site/architecture/overview.md)

```mermaid
flowchart LR
  V[Visitors and crawlers] --> S
  E[Editors] --> S
  A[AI agents over MCP] --> S
  subgraph S[hatamoto, one Go binary]
    direction TB
    R[Site and page cache]
    AD[Admin]
    API[JSON API and MCP]
    J[Background jobs]
    P[Plugins in a WebAssembly sandbox]
  end
  S --> DB[(Postgres: content, settings, plugins, themes)]
  S --> F[(Media folder)]
  U[Signed release channel] -. updates .-> S
```

## Run it in production

| Topic | Read |
| --- | --- |
| Hardening (HTTPS, HSTS, CSP, secrets, SMTP) | [Hardening](docs/site/operate/hardening.md) |
| Every environment variable | [Configuration reference](docs/site/operate/configuration-reference.md) |
| Every `hatamoto` command | [CLI reference](docs/site/operate/cli-reference.md) |
| Reverse proxy and TLS (Caddy, nginx, Apache) | [Reverse proxy and TLS](docs/site/operate/reverse-proxy-tls.md) |
| systemd or Docker | [Deploy with systemd](docs/site/operate/deploy-systemd.md), [Deploy with Docker](docs/site/operate/deploy-docker.md) |
| Backups and updates | [Backups](docs/site/operate/backups.md), [Updates](docs/site/updates/index.md) |

Install stats are on by default and one switch turns them off. The install report is sent once setup is finished unless an owner turns off the **Share usage stats with Hatamoto** switch in Settings > Updates, and `HATAMOTO_TELEMETRY=off` rules it out. Every connection the server makes, with the switch that turns it off, is listed in
[Outbound connections](docs/site/operate/outbound-connections.md). Updates can stop entirely: set `HATAMOTO_UPDATES`
to `off` (no network call at all).

## Contribute

Go is the only toolchain: `make build`, `make check`, and `go test ./...` from `backend/`.
Read [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](.github/CODE_OF_CONDUCT.md), and report security
problems privately as described in [SECURITY.md](SECURITY.md). Write a plugin: [plugin guide](docs/PLUGINS_WRITE_AND_SUBMIT.md);
write a theme: [theme guide](docs/THEMES_WRITE_AND_SUBMIT.md).

## Licence

[Apache-2.0](LICENSE). Copyright Zen Labs Corporation; third-party components in [NOTICE](NOTICE).
"Hatamoto" and its logo are trademarks of Zen Labs Corporation: forks must use a different name.
See [TRADEMARKS.md](TRADEMARKS.md).
