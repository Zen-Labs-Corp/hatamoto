---
title: Why Hatamoto
nav_title: Why Hatamoto
description: What Hatamoto is, who it suits and what it does not do, so you can decide whether it fits your site.
---

What Hatamoto is, who it suits, and what it does not do, so you can decide in five minutes whether it fits your site.

## What it is

Hatamoto is a system for running a website. Editors write pages and posts in an **admin**, the private area where your team manages the site, and build layouts in a visual page builder. Hatamoto builds every page on the server and sends plain HTML to visitors.

It ships as one program, `hatamoto`, plus one **Postgres** database, the database Hatamoto stores everything in. The public site, the admin, the JSON API, the **MCP** endpoint (a standard way for AI tools to read and change your site), background jobs and the plugin runtime all run in that one program. It needs no Node, PHP, Redis, search server or separate worker.

## Is it for you?

A good fit when:

- You want a business site, blog or publication that you own, on your own server or on a host that runs containers for you.
- Editors need a visual builder, and developers want real HTML templates.
- You are leaving WordPress and want to keep every old address.
- You care how AI crawlers and search engines read your site.
- You want updates that are signed, backed up first and rolled back when they fail.

Probably not when:

- You need a large online shop. Core has no commerce. An early first-party Cart plugin (v0.x) sells products with variants, stock and Stripe Checkout, which fits a small shop and not a store with a big catalogue.
- You need a particular WordPress plugin to run as it is. Hatamoto plugins are a different kind of program.
- You only want a headless API behind a JavaScript front end you already have. A public content API exists, but Hatamoto is built to render the site itself.
- You cannot run a server or a container, and do not want a host that does it for you.

## How the parts fit

| Part | What it does | Who touches it |
|---|---|---|
| Admin | Pages, posts, media, menus, forms, users and settings, at a private address only your team knows. | Editors, owners |
| Page builder | A visual editor with a navigator, a live preview and an inspector, per-device styles, reusable blocks and version history. | Editors |
| Content types | Your own kinds of content, such as services or events, each with its own fields, address and archive. Built in, so no custom fields plugin. | Owners |
| Locales | One site in several languages, with linked translations and hreflang links. Built in. | Owners, editors |
| Media library | Uploads with WebP and AVIF copies, folders and private folders. | Editors |
| APIs | A REST API with scoped keys, a read-only public content API and MCP, for every content type. | Developers, AI tools |
| Themes | HTML templates and CSS. A theme can be a single file: anything it leaves out comes from the built-in theme. | Web developers |
| Plugins | WebAssembly modules (small programs in a standard format) that run in a closed space. A plugin gets no file, network or database access until the owner grants each permission. | Developers, owners |
| Kits | Signed packages that set up a whole site in one step: plugins, a theme, content types, pages, menus and a few switches. | Owners |
| Updates | Signed release channels. A process called the supervisor backs up, switches to the new version and rolls back if it fails. | Sysadmins |

Each part is explained in [How Hatamoto works](../concepts/how-hatamoto-works.md).

## Compared with what you might use now

| | Hatamoto | WordPress | Static site and headless CMS |
|---|---|---|---|
| What you run | One program and Postgres, or the same with pages published as static files | PHP, a web server, MySQL, often a cache | A build pipeline, a host and a CMS service |
| Editing | Admin and visual builder | Block editor or a builder plugin | CMS forms, then a rebuild |
| Custom content and fields | Content types and fields in the admin | A post type plugin and a fields plugin such as ACF | The CMS's content model |
| Several languages | Built-in locales | A plugin such as WPML or Polylang | Up to the CMS |
| Extensions | Plugins in a sandbox, with permissions | Plugins that run with the server's own access | Your own code |
| Updates | Signed, backed up first, rolled back on failure | Automatic updates, with limited rollback | Up to you |
| AI crawlers | Built-in reports, `llms.txt` and MCP | Plugins | Up to you |

The other columns describe a typical setup and leave out many exceptions. They show the trade-offs and are not a scorecard.

## The trade-offs

**You need Postgres.** Docker setups create it for you. On your own server you create one database. The project tests against Postgres 16 and 18, and the container image is built for 16.

**A smaller ecosystem.** There are fewer plugins and themes than WordPress has. Kits cover common site types, and the builder covers most layouts.

**Go templates.** Themes use Go's HTML templates, not PHP or JSX. [Build your first theme](../themes/your-first-theme.md) walks you through one.

**Opinionated security.** Plugins cannot reach the network unless the owner allows it. The admin refuses requests that lack the fetch metadata headers browsers send over HTTPS or on localhost, so a plain browser visit from another device over HTTP does not get in. Both are deliberate.

## Try it

- [Quickstart](quickstart.md): run Hatamoto on your computer with Docker.
- [How Hatamoto works](../concepts/how-hatamoto-works.md): the request, the data and the processes.
- [Hatamoto for WordPress users](../coming-from/wordpress.md): the concept map and the import.
