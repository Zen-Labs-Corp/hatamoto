---
title: Hatamoto documentation
nav_title: Documentation
description: Install Hatamoto, run your site, build themes and plugins, and keep the server updated and backed up.
---

Hatamoto is an open-source system for running a website: you write pages and posts in the admin, and Hatamoto shows them to your visitors. It is one program plus a Postgres database, the database where Hatamoto stores everything. These docs take you from a first try to a production server.

To try it on your computer in about five minutes, follow the [Quickstart](start-here/quickstart.md):

```bash
docker compose up -d
```

Not sure it fits? Read [Why Hatamoto](start-here/why-hatamoto.md).

## Pick your path

- **Site owner.** [Build your first site](start-here/build-your-first-site.md): pages in the builder, a menu, a contact form and your own colours, with no code.
- **Web developer.** [Build your first theme](themes/your-first-theme.md) or [Build the hello plugin](plugins/hello-plugin.md): HTML templates with a live preview, or a sandboxed plugin.
- **Sysadmin.** [Deploy with systemd](operate/deploy-systemd.md): run it on a Linux server, then add HTTPS and backups.

## Coming from somewhere else

Using WordPress? [Hatamoto for WordPress users](coming-from/wordpress.md) shows what maps to what and how an import keeps every old address working.

## Privacy and licence

Hatamoto is licensed under Apache-2.0. It checks for updates on its own: one request for a signed list of current releases, and you can turn it off. [How updates work](updates/overview.md) explains what the check does and how to stop it. Once setup is finished it also sends **install stats**, a daily report about the install (among other things its random ID, version, site address, platform, theme, plugins, which features are on and error counts), never about your content or your visitors. They are on by default and one switch turns them off: see [Install stats](operate/install-stats.md). [Outbound connections](operate/outbound-connections.md) lists every call the server makes.

## Getting help

Every page of these docs is a Markdown file in the project repository, and each one is checked against the code. If something is wrong or unclear, you can propose a fix: [Contributing](migrate-contribute/contributing.md) explains how to send a change.
