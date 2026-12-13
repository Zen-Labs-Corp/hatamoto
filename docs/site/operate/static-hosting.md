---
title: Publish your site as static files
nav_title: Static hosting
description: Switch a site to static files served by your web server, a bucket or shared hosting, while forms, search and comments keep working.
next: static-hosting-reference.md, reverse-proxy-tls.md, ../ai-seo/access-log-ingest.md
---

In this guide you switch a running site from pages served by Hatamoto to pages published as plain files, under **Settings > Hosting**. At the end your web server, a bucket behind a CDN or a cPanel account serves the HTML, and the parts that need a server (forms, site search, comments, cookie consent, the pageview beacon and plugin routes) still answer from Hatamoto. Hatamoto keeps running for the admin and for those parts; this is not a way to switch the server off.

## Before you start

- A running Hatamoto site you can sign in to as an owner, with the site address set under **Settings > General**.
- Coming soon, maintenance and password mode switched off. An export is refused while any of them is on.
- A place for the files: a folder on the same server, an S3-compatible bucket (Amazon S3, Cloudflare R2, Backblaze, MinIO or another), or an SFTP account such as cPanel shared hosting.
- For a folder target, a web server (Caddy, nginx or Apache 2.4.52 or newer) that serves the folder and passes a short list of paths to Hatamoto. The Hosting page writes that config for you.
- The scheduler running on this server (it does, unless `HATAMOTO_WORKER=off` is set). Exports run from it.

## Steps

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

::: steps
1. Open **Settings > Hosting** (`<admin>/settings/hosting`). Leave the mode on **Served by Hatamoto** for now.

2. Choose a **Target** and fill in its fields, then press **Save**.

   - **Local directory**: an absolute path such as `/srv/site-static`. Its parent must be writable by the service user. The export is built beside it and swapped in, so a failed run leaves the published folder as it was.
   - **S3-compatible storage**: the service, endpoint, region, bucket, an optional folder prefix, and the access and secret keys. The secret is stored sealed and never shown again. A private or local endpoint is refused unless the server sets `HATAMOTO_STATIC_S3_ALLOW_PRIVATE=1`.
   - **SFTP (cPanel / shared hosting)**: host, port (22), user, a password or an OpenSSH private key without a passphrase, the remote folder (`public_html` by default, relative to the login home) and the **Write .htaccess** switch, which keeps your redirects as real 301s on Apache.

3. For SFTP only, press **Trust host key**. Hatamoto connects, shows the host's SHA256 fingerprint and asks for your password. Compare it with the fingerprint your provider shows (cPanel lists it under SSH access) before you confirm. Nothing is ever published to a host whose key you have not trusted, and a changed key stops the export until you trust it again.

4. Press **Test export**. It writes the whole site to the target without changing what visitors get, so you can look at the files first. The **Last export** line and the run log show pages, size, duration and any errors. Fix what it reports before you go on.

5. Set up what serves the files, from the **Set up your web server** card. Its tabs are **Caddy**, **nginx**, **Apache** and **S3 + CDN**, built from your saved settings, your redirects and the security headers.

   - For a folder on this server, copy the config into your web server and reload it. It serves the folder and passes the island paths (`/forms/`, `/-/`, `/f/`, `/p/`, `/api/`, `/auth/`, `/search`, the admin path and a few more) to Hatamoto on the same address, so there is no second hostname.
   - For a bucket, read the **S3 + CDN** tab. A bucket cannot pass requests on, so open **Advanced: separate live origin** on the Hosting page and enter a second hostname that your proxy sends to Hatamoto. The admin moves to that hostname.
   - For SFTP, your host's web server serves the folder. The **Apache** tab shows the `.htaccess` block the export maintains.

6. Switch the mode to **Static files + live islands**, press **Save** and enter your password. The first export runs at once. From then on, a content, menu, media, redirect, theme or settings change starts a new export about 30 seconds after the last change, and an approved comment does too.
:::

## Check it worked

Open your site in a private window. A page loads from the web server or bucket, and a form on it still submits; the Hosting page lists which islands answer live. **Last export** shows the most recent run as done, with its page count.

If the mode switch is refused, the reason is on the page: the site address is missing, site access is on, or the target is incomplete. If an export fails, a banner appears on the dashboard and the Hosting page, every owner gets one email for the failure (and none for the repeats), and visitors keep seeing the previous files. The first line of the error names the page or upload that failed; the full list of refusals and failures is in the [Static hosting reference](static-hosting-reference.md).

To go back, switch the mode to **Served by Hatamoto** and point your web server at Hatamoto again. The files stay where they were published.
