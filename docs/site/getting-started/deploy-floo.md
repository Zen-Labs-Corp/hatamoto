---
title: Deploy on Floo
nav_title: Deploy on Floo
description: Run Hatamoto on Floo with your agent: Floo creates the app and its managed Postgres database, and you create your owner account from the deploy log.
next: first-run.md, ../operate/email.md, ../operate/configuration-reference.md
---

In this guide you deploy Hatamoto on **Floo**, a hosting platform your agent manages for you through an API and an MCP server, so you need no server of your own and no deploy dashboard of your own. You connect your agent to Floo, ask it to run the signed Hatamoto image from `ghcr.io/zen-labs-corp/hatamoto` together with a managed Postgres database, where Hatamoto stores everything. When you finish, your site answers on a public address and you have created your owner account.

Floo does not use a Hatamoto blueprint file like Render, or a one-click template like Railway. The deploy is a short conversation with your agent, which creates the app, the database and the settings below, then shows you the deploy log. Floo offers a 7-day free trial.

## Before you start

- A Floo account and a Floo API key. Your agent connects to the Floo MCP server at `https://api.getfloo.com/mcp` with that key (sent as `Authorization: Bearer` with the key in the `FLOO_KEY` environment variable). See the [Floo MCP guide](https://getfloo.com/docs/guides/mcp).
- An agent that can use MCP servers, connected to Floo.
- Optional: a domain name you control, if you want the site on your own address instead of a Floo one.
- Optional: the details of an email service (SMTP), so Hatamoto can send password resets and invitations. You can also add them later in the admin.

## Steps

### Ask your agent to deploy Hatamoto

1. Connect your agent to the Floo MCP server above, so it can create and manage apps on Floo.
2. Ask it to create a Hatamoto app on Floo from the signed image `ghcr.io/zen-labs-corp/hatamoto`, with a managed Postgres database, persistent storage mounted at `/data`, the health check path `/health`, and the environment variables in the table below.
3. Floo creates the app, starts the database, then starts Hatamoto. The first start takes a minute or two: Hatamoto prepares the database and creates its own server secret.

Ask for persistent storage at `/data`, storage that is kept when the app restarts or is redeployed. Uploads, the server secret, backups and downloaded updates live there. Without it, Hatamoto makes a new secret on every start and loses uploaded files, the same trade-off described for DigitalOcean App Platform in [Deploy on Render or DigitalOcean](deploy-render-digitalocean.md).

### Environment variables

An **environment variable** is a named setting that Floo passes to Hatamoto when it starts. Ask your agent to set these on the app, and to show you the values it used:

| Variable | Value | What it does |
|---|---|---|
| `DATABASE_URL` | the Floo Postgres connection string | Where the database is. Floo fills it in from the managed database it created. Required; leave it. |
| `ENVIRONMENT` | `production` | Turns on secure cookies, HSTS and structured logs. Required. |
| `API_HOST` | `0.0.0.0` | Listen on every network address, so Floo can reach the site. Required. |
| `API_PORT` | `8090` | The port Hatamoto listens on. Required. |
| `PORT` | `8090` | The port Floo sends traffic to. Hatamoto does not read it, so it must equal `API_PORT`. |
| `PUBLIC_BASE_URL` | the public address Floo gives the app | The public address of your site, used in links, sitemaps and emails. Change it when you add your own domain. |
| `MEDIA_UPLOAD_DIR` | `/data/uploads` | Where uploaded files go. Keep it on the persistent storage. |
| `SMTP_HOST` | empty | Optional. Your email server, for example `smtp.example.com`. |
| `SMTP_PORT` | `587` | Optional. The email server's port. |
| `SMTP_USERNAME` | empty | Optional. The email account's user name. |
| `SMTP_PASSWORD` | empty | Optional. The email account's password or API key. |
| `SMTP_FROM` | empty | Optional. The sender address, for example `hello@example.com`. |
| `SMTP_FROM_NAME` | empty | Optional. The sender name, for example your site's name. |

One more you may add yourself:

- `HATAMOTO_SETUP_CODE` to choose your own setup code: at least 12 letters or digits. Without it Hatamoto makes a random one.

Every other setting is in the [Configuration reference](../operate/configuration-reference.md). After you change a variable, ask your agent to redeploy the app; Hatamoto restarts with the new value.

### Create your owner account

Your admin is at a private address made for your install, for example `/k7qm-x2rf-9tdc`, not at `/admin`. The deploy log tells you where it is.

1. Ask your agent to show you the app's logs from Floo.
2. Search the log for `Setup`. You see a line like this:

   ```text
   Setup: open https://example.com/k7qm-x2rf-9tdc/setup and enter code K7M2-RT9P
   ```

   The **setup code** is a one-time code, printed only in the log, so only someone with access to your Floo project can create the first owner.

3. Open the link, enter the code and create your owner account. [First run](first-run.md) walks through the rest of the wizard.
4. Bookmark your admin address: the link without `/setup` at the end.

### Use your own domain

1. Ask your agent to attach your domain to the app on Floo, and create the DNS records it gives you at your domain provider.
2. Set `PUBLIC_BASE_URL` to `https://` followed by your domain, for example `https://example.com`, and redeploy the app.

## Check it worked

- The app shows as running on Floo. Floo checks the address `/health` before it sends traffic, so a running app is a healthy one.
- The public address opens the starter home page.
- You can sign in at your admin address with the owner account you created.

If the deploy fails, read the app log. A line naming `DATABASE_URL` means the database is not running or the variable was changed. If the site works but links point at the wrong address, check `PUBLIC_BASE_URL`.

Hatamoto updates itself: it installs signed updates in place, on the `/data` storage, and rolls back an update that fails its health check, so you do not need to redeploy for new versions. See [How updates work](../updates/index.md).
