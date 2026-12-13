---
title: Static hosting reference
nav_title: Static hosting reference
description: What a static export contains and leaves out, the three publishing targets, the live islands, what starts a run, and every refusal and failure.
---

This page lists what the static export of Settings > Hosting does, target by target, and what it never does. To switch a site to static files, follow [Publish your site as static files](static-hosting.md). The full developer description, including the generated web server configs, is in [STATIC_EXPORT.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/STATIC_EXPORT.md) in the repository.

## Overview

An export asks Hatamoto's own router for every public address, as an anonymous visitor, and writes the answers as files: `index.html` for the home page, `blog/my-post/index.html` for a page at `/blog/my-post`, and files with an extension (`feed.xml`, `sitemap.xml`, `media/photo.jpg`) at their own path. Each file is what a visitor gets today, with one change: links to listing pages (`?page=2`) point at the exported `/blog/page/2/`. Exporting adds nothing to the access log, the 404 monitor, the redirect hits or the crawler analytics.

Each run uploads only the files that changed and deletes only files an earlier run wrote, read from its own manifest `.hatamoto-static.json`. The folder or bucket is never listed to decide what to delete, so files that share it are safe. The same export runs from the command line as `hatamoto static export --out <dir>` or `--target s3`; its flags and exit codes are in [CLI.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/CLI.md#static-export) in the repository.

## What is exported

- Every page and archive the site serves, taxonomy pages and form pages linked from content.
- Listing pages 2 to 10000 (`?page=N` with no other query key), written as `<listing>/page/N/index.html`.
- `sitemap.xml` with its child sitemaps and `sitemap.xsl`, `feed.xml`, `atom.xml`, the feed of each content type that has one, `robots.txt`, `llms.txt`, `llms-full.txt`, `ads.txt` and `app-ads.txt` when set, the root icons, the IndexNow key file when it is on, and the knowledge graph at `api/v1/public/knowledge-graph`.
- Theme files and fonts, and the media files and variants a fetched page, stylesheet or sitemap refers to.
- `404.html` (the theme's not-found page), `_redirects` for Netlify and Cloudflare Pages, and a small redirect page for each exact redirect rule, for hosts that read neither.

## What is never exported

- Drafts and scheduled posts.
- Media nothing refers to, form uploads, and media files with an access level (counted as gated media).
- The admin address and anything under it. A run fails if any page body contains the private admin address.
- The age confirmation form. Pages are written as a visitor sees them after confirming, so a static copy does not ask.
- `/auth/`, `/plugin-ui/`, `/-/`, `/api/` (except the knowledge graph file), `/preview/`, `/health`, `/ready`, `/forms/`, `/search`, `/locale`, `/.well-known/` and plugin routes under `/p/`. Plugin asset files are allowed.
- Query addresses other than `?page=N`, such as the knowledge graph's `?schema=`. Each is counted and reported as a warning.

## Targets

| Target | Where the files go | Notes |
|---|---|---|
| Local directory | An absolute path on this server, served by Caddy, nginx or Apache | Built in a hidden sibling folder and swapped in with two renames; the previous output stays as `<dir>.prev`. Refused: `/`, the data or media directory or a parent of either, and a non-empty folder with no manifest. |
| S3-compatible storage | Amazon S3, Cloudflare R2, Backblaze, MinIO or any S3-compatible bucket, with an optional prefix | HTML, feeds and text get `Cache-Control: public, max-age=300`; fingerprinted theme files and fonts one year, immutable; media one day. A private, loopback or link-local endpoint is refused unless `HATAMOTO_STATIC_S3_ALLOW_PRIVATE=1` is set. A target that overlaps the media bucket is refused. Uploads are not atomic: a failed run can leave the bucket partly updated, with no deletes. |
| SFTP (cPanel / shared hosting) | A folder under the SSH login home, `public_html` by default | Password or OpenSSH private key without a passphrase. The host key must be trusted once on the Hosting page, and a changed key stops the export. With **Write .htaccess** on, your redirects are kept as real 301s in a block between `# BEGIN Hatamoto` and `# END Hatamoto`, and every other line of the file is left alone. A private host is refused unless `HATAMOTO_STATIC_SFTP_ALLOW_PRIVATE=1` is set. Plain FTP and FTPS are not offered. |

Credentials are stored sealed with a key derived from the server secret and are never shown again. If the server secret changes, enter them again. Rolling back to a release older than v1.4.7 while an SFTP target is saved makes exports fail with an unknown target: switch the target to a folder or S3 first.

## Live islands

Static mode keeps these parts on the running Hatamoto server. The Hosting page lists them with their status, read from one built-in inventory.

| Island | What happens on a static site |
|---|---|
| Contact form submit | The form posts to Hatamoto; file uploads ride the same request. |
| Comment form | The thread is in the static HTML. The form and its single-use token load from Hatamoto through the small core script `hm-live.js`; without script, a link opens the form on the live server. A new comment appears after the next export, and approving one starts an export. |
| Site search | `/search` and `/<locale>/search` are answered by Hatamoto. There is no client-side search. |
| Consent | The cookie banner's region check and choice. |
| Pageview beacon | `POST /api/v1/track`. |
| Plugin public routes | Everything under `/p/`. |

By default (**Same host**) the web server passes the island paths to Hatamoto on the site address, so there is no second hostname and no cross-origin requests. For a bucket, or any setup where the site address cannot reach Hatamoto, **Advanced: separate live origin** names a second hostname: it answers cross-origin requests for the site address only, redirects page requests back to the static site, and hosts the admin. Themes need no change in either case, because Hatamoto rewrites island links and form actions in the exported pages.

Comment confirmation and unsubscribe links, commenter sign-in, editing or deleting one's own comment, draft previews, private media and form file links, the standalone form page `/f/<slug>`, sign-in, MCP and the agent log ingest stay on Hatamoto and are never part of a static page. The language switcher `/locale` and visitor entry are not exported either, so on a static host the root page is the exported file for everyone.

## What starts an export

With the mode set to static and the scheduler running, an export starts about 30 seconds after the last of these changes, and at most about every 2.5 minutes under constant edits:

- an entry is published, unpublished, scheduled or changed;
- menus, media or redirects change, or a comment is approved;
- the theme or the site settings change, which republishes every file.

Only one export runs at a time. On a served site, or with the scheduler off, nothing runs by itself.

## Buttons

| Button | Does | Asks for your password |
|---|---|---|
| Test export | Writes the site to the saved target with islands rewritten as in static mode, without changing the mode. Disabled in static mode ("In static mode, use Export now."). It sends no failure mail and shows no banner, but it writes real files. | No |
| Export now | Starts an export without waiting. Needs static mode. | No |
| Rebuild all | Republishes every file instead of only the changed ones. Needs static mode. | Yes |
| Trust host key | Connects to the SFTP host, shows its fingerprint and stores it once you confirm. | Yes |

Switching the mode, and any save that changes the target, its fields, a secret or the live origin while the site is static, asks for your password as well.

## Redirects

Exact rules go first, sorted by source, then pattern rules in the order the server tries them. They are written to `_redirects` (Netlify and Cloudflare Pages), to a redirect page per exact rule, and into the Caddy, nginx and Apache configs of the setup card; the SFTP target writes them into `.htaccess`. A plain bucket keeps only the redirect pages, so wildcard rules are lost there. The built-in WordPress legacy redirects and bare-slug redirects have no rule list and are not written; a link that is crawled and answers with a redirect still gets a page.

## Refusals

An export stops before writing anything, records the run as failed, and reports one of these:

| Message or cause | What to do |
|---|---|
| `static export refused: the site access gate is on (Settings > Site access)` | Switch off coming soon, maintenance or password mode. |
| No site address is set | Set it under Settings > General, or `PUBLIC_BASE_URL`. |
| The install is a demo | Demos never export. |
| `another static export is running` | Wait; the run is retried after the next window. |
| `endpoint refused: private or link-local address` | Use a public endpoint, or allow private addresses with the variable above. |
| The SFTP host key is not trusted, or has changed | Press **Trust host key** and compare the fingerprint. |
| The SFTP private key is encrypted | Use a key without a passphrase. |
| The database has pending migrations | Run `hatamoto migrate` first. |

## Failures

A page that answers 5xx, a transport error or a missing required root file fails the whole run, and the CLI prints `static: export failed, <dir> unchanged`. A folder target keeps the published files as they were. An S3 upload that fails after others succeeded prints `partially updated (no deletes)`; run the export again to finish. A link inside a page that answers 404 or 410 is a warning, not a failure, and up to 50 errors are kept per run.

A failed run shows a banner on the dashboard and the Hosting page, and every owner gets one email when a run fails after a run that did not. Each run is recorded with its trigger, target, counts, size, duration and errors, and records older than 90 days are deleted. A run that stops sending its heartbeat for five minutes is marked failed, so a crash does not block the next one.

## Limits

- Hatamoto must keep running. The admin, the islands above and the exports themselves need the server; a bucket on its own loses forms, comments and search.
- Lists filtered on today's date are frozen at export time. Export again to refresh them.
- Security headers are not carried into the files. They come from the web server or CDN config the setup card shows; copy it again after changing the page policy mode.
- `/media/` response headers other than the content type, cache time and attachment disposition are not carried over. Set them at the CDN as the setup card describes.
- A captcha on the comment form of a static page needs the provider's script on that page; this is a known gap.
- A backup restore switches the restored site back to served mode, so a restored copy never publishes into the original site's target.
- AI crawler analytics read Hatamoto's own requests, which a static site does not make. Feed it your web server's access log; see [Access log ingest](../ai-seo/access-log-ingest.md).
