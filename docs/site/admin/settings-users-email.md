---
title: Settings reference
nav_title: Settings reference
description: Every Settings and Theme screen of the admin, who may open it, and what each option, limit and default does.
---

This page lists every screen under **Settings** and **Theme** in the admin, who may open it and what each option does. For step-by-step tasks, see [Add media, menus, forms and redirects](media-menus-redirects.md) and [Invite people and create API keys](users-and-api-keys.md).

## The Settings map

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

Settings holds everything about the site as a whole rather than one entity. Each section has its own address under `<admin>/settings/`, and each tab is a separate address. A section address redirects to the first tab your role may open.

| Section | Tab and address | Who |
|---|---|---|
| **Site** | | |
| General | `general` | owner |
| Branding | `branding` | owner |
| Locales | `locales`, `locales/addresses`, `locales/business` | owner |
| Users | `users`, `users/sign-in` | owner |
| Access & security | `site-access`, `security/admin-address` | owner |
| Email | `email`, `email/log` | owner |
| Privacy & tracking | `privacy` (Cookie consent), `age-confirm` (Age confirmation), `tracking` | owner |
| **Publishing** | | |
| Entity models | `types`, `taxonomies` | owner |
| SEO | `seo/...` | owner |
| Redirects | `redirects` | owner, editor |
| Internal linking | `linking` | owner, editor |
| Embeds | `embeds` | owner |
| Comments | `comments`, `comments/commenters`, `comments/blocklists` | owner; editors view and moderate |
| Kits | `kits` | owner |
| **System** | | |
| Integrations | `api-keys`, `webhooks`, `webhooks/deliveries` (Delivery log), `public-api` | owner |
| Performance | `performance` | owner |
| Updates | `updates` | owner |
| Jobs | `jobs` | owner |
| Hosting | `hosting` | owner |
| Backups & recovery | `backups`, `versions`, `changes` | owner |
| Tools | `import` (WordPress import), `export`, `search-replace` | owner |

Forms and Media are not in Settings: they are items of the main menu. Media is at `<admin>/media`. Forms is at `<admin>/forms`, with the tabs Forms, Submissions (`<admin>/forms/submissions`) and Spam (`<admin>/forms/spam`, owner only). The Forms item shows a badge with the number of new submissions, and no badge when there are none. The Contact button is in the Theme area (`<admin>/theme/contact-button`).

Entity types and taxonomies are described in [Entity types and taxonomies](entity-types-and-taxonomies.md). How the site looks lives in the separate Theme area, see [Theme](#theme). Editors have their own profile at `<admin>/profile`.

## General

`<admin>/settings/general` is one page with several cards, each saved on its own:

- **Identity**: site name, tagline, **site address**, an optional custom domain (a note only, it does not connect a domain), **language**, **time zone**, the **logo** and the **favicon**. Pick the logo and the favicon from the media library with **Choose from library**, or type a web address. The favicon is the icon in browser tabs and bookmarks; a square PNG, SVG or ICO around 512 by 512 pixels works best, and leaving it empty keeps the theme's icons. The site address is the public origin, like `https://example.com`, and is used in links, emails, the sitemap and canonical tags. Change it when the site moves to its real domain; the Overview warns when it differs from the address you opened the admin on. The time zone is what schedule fields and dates use.
- **Homepage**: which entity is served at `/`. Its own address (for example `/home`) answers with a permanent redirect to `/`, so the home page has one address. With none chosen, the page with the slug `home` is the home page.
- **Email**: the **notification email** (where form messages and alerts go), and whether outgoing mail is set up, with a link to **Settings > Email**. See [Email](#email).

The business details (phone, hours, address and the rest) are not on this page. They live per language under **Settings > Locales > Business details**, where the default locale's card is your organisation. See [Localization](localization.md).

The Language setting is the site's main language and, on a site with several locales, the default locale. It sets the language for markup and feeds. See [Site language](../getting-started/site-language.md).

## Branding

Owners open **Settings > Branding** to put their own name on the admin. It changes the sign-in page and the admin (sidebar and footer) only. The public site, its logo and its colours stay under General and Theme, and emails keep the site name.

- **Admin name.** Up to 60 characters. Empty uses the site name.
- **Logo.** Pick a PNG, JPEG or WebP file from the media library. SVG is not accepted, and neither is an address outside the library. Empty shows the Hatamoto seal. Tick "Remove the logo" and save to go back to it.
- **Accent colour.** A hex colour such as `#1f4e9a`. It colours links, focus rings, the seal and the sign-in button. The admin refuses a colour that is too light to read: it must reach 4.5:1 against both the white admin background and the tinted highlight behind badges and checked rows. Danger, success and warning colours never change.
- **Dark theme.** One colour cannot be readable text on both a white and a near-black page, so the colour you enter is the light-theme one. The admin works out a lighter shade for the dark theme and checks it against the same rules. The page shows both ratios and the shade it picked.
- **Managed by.** A short line under the sign-in form and in the admin footer, with an optional link (https:// or http:// only).
- **Reset to default.** Clears all five fields and returns the standard look.

Saving and resetting are recorded in the audit log.

## Media

The library is at `<admin>/media`, with Grid and List views, a search box and a type filter (All files, Images, Videos, Documents). The list shows each file's name, type, size, alt text and upload date. A "Missing" badge flags images without alt text.

| Item | Detail |
|---|---|
| Upload | The **Upload** button opens a dialog, or `<admin>/media/new` without JavaScript. Up to 20 files at once. |
| File size | The host maximums are `MEDIA_MAX_SIZE_MB` (default `100`) for every file except audio and video and `MEDIA_MAX_AV_MB` (default `300`) for audio and video. Without `MEDIA_MAX_SIZE_MB`, the maximum for documents and images is 100 MB and the default is 50 MB. A `MEDIA_MAX_SIZE_MB` you set is both the maximum and the default. The owner changes both limits in **Settings > Media**, never above the host maximum. |
| Storage | Files are stored under `MEDIA_UPLOAD_DIR` (default `./uploads`) and served from `MEDIA_BASE_URL` (default `/media`). |
| Variants | For JPEG, PNG and WebP images Hatamoto creates thumbnail and medium variants; GIF and SVG are stored as they are. |
| Upload request | A `multipart/form-data` post to `<admin>/media/upload`. Because the body is not read in full before the CSRF check, the token travels in the `X-CSRF-Token` header or as the form's first field (`_csrf`, before any file input). It is never accepted from the query string, so it does not appear in proxy logs. |
| Detail page | `<admin>/media/{id}` edits the alt text and caption, offers **Download** and **Copy address**, and moves the file to Trash after a confirmation page (see [Trash](trash.md)). The page builder and the blog editor both warn about images without alt text. |
| Picker | Image fields, the social image and the editors open `<admin>/media/picker` as a dialog, with search and an upload option. |

## Versions

`<admin>/settings/versions` (owners only) sets how many earlier versions of each item are kept. The value is a whole number from 10 to 500 and the default is 50. A daily job removes older versions above the limit, dropping automatic autosave versions before explicit ones. A version that was live (its item was published when the version was saved) in the last 30 days is always kept and does not count against the limit. Saving takes effect on the next daily run, without a restart. A change is recorded in the audit log as `entity-versions.limit` with the old and new value, and a value outside the range is refused with a field error. The versions panel of each item shows the rule. The same page has **Keep trashed items for**, a whole number of days from 1 to 365 (default 30): a daily job deletes for good what stayed in Trash longer, and a change is recorded in the audit log as `trash.retention`. See [Trash](trash.md).

## Forms and submissions

Forms are at `<admin>/forms` (the **Forms** item of the main menu), and the messages visitors send are at `<admin>/forms/submissions`.

Forms are built on the **Build** tab of the form designer, with **Settings**, **Submissions** and **Share and embed** beside it; the guide [Build a form](forms.md) walks through it. A form has a name, an **Identifier** (used in the form's address; made from the name when left empty), a **Status** (Active accepts submissions; Paused shows nothing and accepts nothing; Archived), a description shown only in the admin, and an ordered list of fields.

| Field option | Values |
|---|---|
| Type | Single-line text, email address, phone number, multi-line text, drop-down list, radio buttons, checkboxes, date, number, web address, consent checkbox and hidden value, plus the layout types heading, paragraph of text and divider (shown to visitors, nothing is stored) |
| Label, Field name | What the visitor sees, and the name the answer is stored under |
| Width | Full, half or third |
| Show when | Show the field only when another answer is, is not, contains, is filled or is empty |
| Placeholder, Help text | Hints in and under the field |
| Required | The visitor must answer |
| Choices | For list types |
| Checks | Shortest answer, longest answer, a pattern the answer must match, and your own message when a check fails |

Form-level settings:

| Setting | Meaning |
|---|---|
| Button text, Success message | What the visitor sees |
| Redirect to | An optional page to send the visitor to after submitting |
| Email notifications to | Separate several addresses with commas |
| Keep submissions in the admin | Store messages in the submissions list |
| Send the visitor a confirmation email | With your own text |
| Require the spam check (captcha) | Show the captcha chosen in Spam protection and refuse submissions that fail it. If no provider is set up, a warning shows and submissions are accepted unchecked. |

The **Share and embed** tab shows the address a hand-built form in a template posts to; fields are sent by their name. Place a form on a page with the builder's `form` widget or a contact-form section. Notification mail needs outgoing email, see [Email](#email).

The submissions list filters by form and by status (New, Read, Archived, Spam). Messages caught by the spam rules are stored as Spam, send no email and can be moved to another status if they were a false alarm. Bulk actions mark rows as read, archive them, mark them as spam or delete them (twice confirmed). Open a submission at `<admin>/forms/submissions/{sid}` to read it, change its status or email it on. **Export CSV** (`<admin>/forms/submissions/export.csv`) streams 500 rows at a time with a byte-order mark, and prefixes cells that begin with `=`, `+`, `-` or `@` so a spreadsheet will not run them as formulas.

## Spam protection

`<admin>/forms/spam` (Forms, Spam tab, owners only) sets up one spam pipeline that every public form shares, whether the visitor posts with JavaScript or with a plain browser post. The page has two cards.

**Captcha.** Choose a provider: Cloudflare Turnstile, Google reCAPTCHA v3 or hCaptcha. Create a site in the provider's dashboard, then paste the **site key** and **secret key** here. The site key is public and ends up in the page. The secret key is encrypted in the database with a key derived from `HATAMOTO_SECRET`, is never shown again, never goes to the browser and is left out of the audit log. Leave the field blank when saving to keep the stored key. **Test connection** asks the provider whether the saved secret is valid, so save first. reCAPTCHA v3 is invisible and fails scores below 0.5 (version 2 checkbox keys are not supported). Turnstile and hCaptcha show a widget above the submit button.

The captcha only applies to forms that have **Require the spam check (captcha)** switched on (see [Forms and submissions](#forms-and-submissions)).

**Rules.** These run on every form, with or without the captcha:

| Rule | Default | Meaning |
|---|---|---|
| Minimum time to submit | 3 seconds | Messages sent faster count as spam. 0 turns it off. Maximum 60. |
| Max links per message | 2 | More links than this count as spam. 0 blocks every link. Maximum 50. |
| Blocked words | none | Words or phrases separated by commas, up to 200. Capital letters do not matter. Entries match whole words, so `casino` does not block `casinos`. An entry that starts or ends with punctuation, such as `.ru`, also matches inside longer text. |
| Block scripts | none | Cyrillic, Chinese/Japanese/Korean, Arabic, Hebrew, Thai or Devanagari text. |
| When a rule trips | Save as Spam | **Save as Spam** or **Refuse submission**. |

**What visitors see.** With Save as Spam the visitor sees the normal success message, but the message is stored with the Spam status and no notification email, confirmation email or form hook fires. Review these in Submissions with the Spam filter and change the status of any false positive. With Refuse the visitor sees "Your message could not be accepted." and nothing is stored. A missing or failed captcha shows "Please complete the spam check and try again." and nothing is stored. A filled honeypot field still gets a fake success and stores nothing.

**If something is missing.** If a form requires the captcha but no provider is set, or the saved secret cannot be read, the form shows no widget and submissions are accepted, with the rules still applied. A warning appears on this page and on the form editor, so a misconfigured site keeps taking enquiries. If the provider cannot be reached when a visitor submits, that counts as a failed check. After you change `HATAMOTO_SECRET` the saved secret key is unreadable and the page asks you to enter it again.

The timing check uses a signed token that the page fetches when it loads, so cached pages never contain one. A post without a token skips only the timing rule. Saving this page clears the page cache. Without JavaScript a captcha form cannot be submitted, because the widget needs a script. The captcha script and verification addresses are added to the public Content Security Policy only while a provider is set up and its secret is readable, see [Hardening](../operate/hardening.md). This does not replace edge protection: if you run behind a CDN or firewall, also rate limit `POST /forms/*` and `POST /api/v1/public/forms/*` there.

## Redirects

Redirects are data, edited at `<admin>/settings/redirects` by owners and editors. The section has three tabs: **Redirect rules**, **404 log** (`<admin>/settings/redirects/404`) and **Explain a URL** (`<admin>/settings/redirects/explain`).

| Item | Detail |
|---|---|
| A rule | **From** (the source path), **To** (the target) and **Type**. |
| Types | `301: moved permanently` (the default), `302: moved temporarily`, `307: temporary, keeps the request method`, `308: permanent, keeps the request method` |
| On or off | A rule can be turned off without deleting it (**Redirect is on** in the form, or **Turn off** in the list). |
| Bulk actions | Delete, Turn off, Turn on |
| List columns | From, To, Type, Hits, State |
| 404 log | Addresses visitors requested that did not exist, with hits, last seen and where the visitor came from. Each row offers **Create redirect**, **Explain**, **Ignore** and **Remove**. |
| Explain a URL | Shows every step for a path and which rule matched. |

How rules are matched, wildcard rules, the redirects Hatamoto writes by itself and the old admin addresses are described once, in [Redirect rules](../migrate-contribute/redirect-rules.md).

## Internal linking

`<admin>/settings/linking` (owners and editors) helps you link your own pages together without editing each one.

- **Rules** map a phrase to a target page: the phrase, the target, optional link text, a priority (1 to 100) and the number of links per page. A rule can be previewed before saving, switched on or off, or deleted in bulk.
- **Suggestions** (`<admin>/settings/linking/suggestions`) finds places in existing content where a rule applies and inserts the link when you confirm.
- **Equity** (`<admin>/settings/linking/equity`) shows how many internal links each page receives, and each row opens the list of inbound links.
- **Bulk import** (`<admin>/settings/linking/import`) loads many rules at once.

Inserting a link or changing a slug rewrites the affected links and clears the page cache.

## Users

To invite someone step by step, follow [Invite people and create API keys](users-and-api-keys.md).

`<admin>/settings/users` lists users with search, a role filter that lists the six roles (owner, editor, author, contributor, reviewer, read-only), sorting and the last sign-in date.

| Role | Can do |
|---|---|
| Editor | Manage content: entities, media, menus, forms, redirects, linking, blocks, templates, analytics |
| Owner | Everything an editor can, plus users, settings, themes, plugins, API keys and entity types |
| Author | Creates entries and edits, publishes, unpublishes, deletes and restores their own; uploads media and changes or deletes their own uploads |
| Contributor | Creates entries and edits, deletes and restores their own drafts; never publishes, also not by scheduling; uploads media and changes or deletes their own uploads |
| Reviewer | Edits, publishes, unpublishes and restores anyone's entries; cannot create or delete them; uploads media and changes or deletes their own uploads |
| Read-only | Sees the admin and changes nothing; keeps their own profile, password and two-step sign-in |

The new roles never see plugin pages.

There are two ways to add someone:

- **Invite** (`<admin>/settings/users/invite`): enter an email address and a role (Editor is preselected). The invitation link is valid for 7 days. It is shown once in a banner on the users list and, when email works and a site address is set, also emailed. The person enters a name and chooses their own password at `<admin>/accept`. The **Pending invitations** table shows the expiry and offers **Send a new link** and **Revoke**.
- **Create** (`<admin>/settings/users/new`, **Add with a password instead** in the invite form): set the password yourself. Passwords need at least 12 characters.

The invite and the user form have an optional **Access ends on** date. See [Access that ends](users-and-api-keys.md#access-that-ends). The users list shows an **Access** column.

On a user row you can **Edit** the name, email and role, send a password reset (**Reset password**, a one-time link valid for one hour, shown once and emailed when possible, at most three per user per hour) or **Delete** the user. Deleting asks for confirmation, and the user's content stays. The last owner cannot be deleted or demoted: the form tells you to make someone else an owner first.

From a shell on the server you can create or reset a user without the admin:

```bash
hatamoto user create --email you@example.com --name "Your Name" --role owner --password-stdin
hatamoto user reset-password --email you@example.com --password-stdin
```

Flags are `--email` (required), `--password` or `--password-stdin` (prefer the latter, because `--password` is visible in the process list), and for `create` also `--name` and `--role` (`owner`, `editor`, `author`, `contributor`, `reviewer` or `read-only`, default `owner`). Without a password the command generates one and prints it. The full command list is in the [CLI reference](../operate/cli-reference.md).

## API keys

To create a key step by step, follow [Invite people and create API keys](users-and-api-keys.md).

`<admin>/settings/api-keys` (**Settings > Integrations > API keys**) creates keys for scripts, integrations and the CLI. Each key has a **Name**, an **Expires** choice (Never, In 30 days, In 90 days or In a year) and **Access**, the scopes that limit what it may do. At least one scope is required.

| Scope | Label | Allows |
|---|---|---|
| `read:entities`, `write:entities` | Read entities, Write entities | Read or change content |
| `write:media`, `write:menus`, `write:redirects`, `write:terms` | Write media, Write menus, Write redirects, Write terms | Site-structure writes, kept separate so a publishing key never gains them. `write:terms` works only while the key's creator is an owner. `write:redirects` also creates, changes and deletes redirects over REST (and lists them). `write:menus` also creates, changes and deletes menus and their items over REST (and lists them). `write:terms` also creates, changes and deletes terms over REST (and lists them) |
| `read:media` | Read media | Lists the media library. `write:media` includes it. Both media scopes also unlock `GET /api/v1/media/` and `POST /api/v1/media/upload` over REST (upload needs `write:media`) |
| `read:forms` | Read forms | Lists forms and their submissions over REST (`GET /api/v1/forms`, `GET /api/v1/forms/{id}`, `GET /api/v1/forms/{id}/submissions`, paged with `limit` and `offset`). Submissions hold visitors' personal data (answers, IP address, browser, and the page and referrer they came from). Read only |
| `write:forms` | Write forms | Creates, changes and deletes forms and their notification settings over REST (`POST /api/v1/forms/`, `PUT`/`DELETE /api/v1/forms/{id}`) and lists them. Does not include `read:forms`: it cannot list or open stored submissions, but changing a form's settings can send future submissions to another address (notify email, Bcc), stop storing them or shorten retention, and deleting a form deletes them. Give it only to programs you trust with your form data. Works only while the key's creator is an owner |
| `write:settings` | Write settings | Reads and changes the site settings (name, logo, favicon, domain, notification email, locales, homepage, business details), theme design tokens, Tracking and Site access over REST (`GET\|PATCH /api/v1/settings/site`, `GET\|PUT /api/v1/settings/site/theme`, `GET\|PUT /api/v1/settings/tracking`, `GET\|PUT /api/v1/settings/site-access`). The notification email also receives submissions of forms that have no notification address of their own, so this scope can redirect future submissions. It can add tracking scripts to every public page and close the site to visitors. It also reaches the public-routing fields `visitor_entry`, `sitemap_naming` and `legacy_wp_redirects`. Does not include SEO settings. Works only while the key's creator is an owner |
| `write:themes` | Write themes | Installs themes (an uploaded signed `.hmp` or one from the registry), activates a theme, and reads and changes theme setting values over the REST API. A theme runs templates on your public site, so give this scope only to programs you trust. Owner-created keys only. |
| `read:reports` | Read reports | Unlocks the MCP insight tools |
| `read:citations`, `write:reports`, `read:query_suites`, `write:query_suites` | | Reserved: no route checks them today, so they grant nothing |
| `*` | Everything (full access) | Everything |

A key with `read:forms` reads submissions like this. The `{id}` is the form's UUID; find it in the forms list by its slug.

```bash
curl -H "X-API-Key: $KEY" "https://example.com/api/v1/forms/<id>/submissions?limit=100&offset=0"
# {"submissions":[...],"total":250,"limit":100,"offset":0}
```

Submissions come newest first. Each submission has a status (`new`, `read`, `archived` or `spam`). The list returns all of them unless you add `?status=<one>`, so skip `spam` on your side. Without `limit` a page holds 50 submissions. Pages can overlap while new submissions arrive, so de-duplicate by `id`. Reading one submission by id, and every change to forms or submissions, stays closed to keys.

| Rule | Behaviour |
|---|---|
| Showing the key | Shown **once**, right after creation, on a page that is not cached. Creating it is a POST, a redirect, then a GET, and the secret waits two minutes in memory for that one GET, so reloading cannot mint a second key. |
| Sending the key | In the `X-API-Key` header. |
| Rights | A key acts with at most the current role of the user who created it, limited to its scopes. A key made by a Read-only user can read but never write. A key made by an Author, Contributor or Reviewer user follows that role's content rules and never changes or deletes media. It stops working when that user is deleted or loses a role that may use keys. |
| Allowed routes | Only a fixed list of API routes accepts keys. A bad, revoked or expired key gets HTTP 401 `{"error":"invalid api key"}`; a route outside the key's scopes gets HTTP 403 `{"error":"forbidden"}`. |
| Rate limit | A key over its rate limit gets HTTP 429 with `Retry-After: 60`. |
| Row actions | **New secret** (replaces the secret; the old one stops working), **Revoke** and **Delete**, each with a confirmation page. |
| Where to use keys | From servers: the session JSON API is same-origin only, with no CORS (only the public forms and page-view endpoints answer a sandboxed `Origin: null` page). |

Keys can also be created on the server with `hatamoto apikey create --name <name> --scopes <a,b>`; see the [CLI reference](../operate/cli-reference.md).

## Webhooks

`<admin>/settings/webhooks` (Settings > Integrations > Webhooks) sends a signed `POST` to an address you choose when content changes, and keeps a delivery log at `<admin>/settings/webhooks/deliveries`. Owners only. See [Webhooks](webhooks.md).

## Site access

`<admin>/settings/site-access` (owners only) chooses who can see the public site. It has four modes:

| Mode | What visitors get |
|---|---|
| Open | The normal site. |
| Coming soon | A themed page with status 200, `noindex`, and no caching. |
| Maintenance | The same page with status 503 and a `Retry-After` header (15 minutes, 1, 6 or 24 hours, your choice), so search engines come back later instead of dropping pages. |
| Password | A page with a password form, status 401. One shared password for the whole site, not per page. |

The heading and message are plain text for the default language of the site; empty fields use a standard text. Your theme can restyle the page by shipping `layouts/coming-soon.html`; without it the built-in layout is used.

What always stays the same, in every mode:

- **You still see the real site.** Anyone signed in to the admin sees the live pages, so you can check your work. Those responses are marked `private, no-store` so a CDN never keeps them. The sign-in cookie is `SameSite=Strict`, so if you arrive from another site by a link, you see the gate once; open the site again.
- **Open paths.** The admin address, `/health`, `/ready`, the signed-in JSON API under `/api/v1/` (it asks for credentials itself), `/mcp` (it checks API keys itself), the agent access-log ingest `/api/v1/public/agent-logs` (it checks its own secret), `/p/` (plugin pages), `/.well-known/`, `/media/`, `/theme/assets/` and the site icons are never gated. The anonymous public API (`/api/v1/public/`, also under `PUBLIC_API_PREFIX`) lists published content, so it follows the mode: it answers 404 in coming soon and password mode and 503 in maintenance mode, and public form submits are held back with it. Plugin routes under `/p/` stay open, so a plugin that serves a public page there is still reachable.
- **Robots.** `/robots.txt` always answers and says `Disallow: /` while a mode is on. The sitemap, its parts, the feeds, `llms.txt` and `llms-full.txt` answer 404 in coming soon and password mode, and 503 with `Retry-After` in maintenance mode.
- **ads.txt.** `/ads.txt` and `/app-ads.txt` follow the mode like the sitemap: plain 404 in coming soon and password mode, 503 with `Retry-After` in maintenance mode. `/robots.txt` stays open.
- **Caches.** The page cache is cleared whenever you save, and gate pages are never cached. IndexNow pings are skipped while the mode is not open.
- **Password mode.** A correct password sets a signed cookie for 30 days (`HttpOnly`, `SameSite=Lax`, `Secure` on https). Setting a new password signs every visitor out. Wrong guesses are limited per client address (429 with `Retry-After`). The password is stored as a hash and never shown again; leave the field empty to keep it.

While the mode is not open, owners and editors see a banner on every admin page. Each change is written to the audit log with the old and new mode, never the password.

Over the API, a key with `write:settings` (owner-created) reads and changes the same page with `GET` and `PUT` on `/api/v1/settings/site-access`. `PUT` merges: a field you leave out keeps its stored value. The body takes `mode` (`open`, `coming-soon`, `maintenance` or `password`), `retry_after` (900, 3600, 21600 or 86400 seconds), `heading`, `message` and `password` (8 to 128 characters). The password is write-only: responses carry `has_password` and never the password or its hash. A rule that fails answers 400 with an `errors` list of `field` and `message`, and nothing is saved. Asking search engines not to index the whole site is the `coming-soon` mode; per-type noindex is a Settings > SEO field that `write:seo` reaches.

## Performance

`<admin>/settings/performance` controls the page cache and preload. Owners only. See [Performance and the page cache](performance-cache.md).

## Email

`<admin>/settings/email` (the Email section of Settings, owners only) sets up the mail server for password resets, invitations, form notifications and confirmations. The first-run wizard has the same form as its Email step, after Your site, with a Skip button. The page shows a badge ("Email is set up" or not) and which source is in use: the settings saved here or the server's `SMTP_*` environment.

| Field | Meaning |
|---|---|
| Provider | Custom, Amazon SES (with a region, default `us-east-1`), or a service preset (Gmail, Brevo, Elastic Email, Mailgun US or EU, MailerSend, Mailjet, Postmark, SendGrid, SendLayer, SMTP.com, SMTP2GO, SparkPost US or EU). Every provider except Custom fills in the host. |
| Host, Port | Host is used with Custom. Usually 587 with STARTTLS or 465 with TLS (SSL). |
| Security | STARTTLS, TLS (SSL) or None. None is only accepted for `localhost`, `127.0.0.1` or `::1`. |
| Username, Password | Blank for no sign-in. The password is never shown. Leaving it blank keeps the saved one only if host and username are unchanged. |
| From address, From name | Sender. A blank name uses the site name. |

**Save** connects, negotiates TLS, signs in and tries MAIL FROM, with a 10 second limit. No mail is sent. If a step fails you see the SMTP code and message and nothing is saved. **Send a test email** (`<admin>/settings/email/test`) mails you with the settings in use. **Use the server's SMTP_* settings instead** (`<admin>/settings/email/reset`) deletes the saved settings and goes back to the environment.

| Rule | Behaviour |
|---|---|
| Precedence | Saved settings replace the `SMTP_*` environment as a whole, not field by field. |
| Password | Encrypted with `HATAMOTO_SECRET`. If the secret changes, Hatamoto uses the environment and the page asks you to "Re-enter your SMTP password". |
| Several replicas | Changes apply at once on the replica you used; the others pick them up within 30 seconds, or within the idle beat of 5 to 15 minutes while the site has had no visitors (the next request starts a check at once, but may itself still see the old settings). |
| Kill switch | `EMAIL_DISABLED=true` still switches all sending off. |

Links in emails use the configured site address (`PUBLIC_BASE_URL`, else the site address under **Settings > General**), never request headers. Without a site address, or without email set up, nothing is emailed: invitations and resets created by an owner show the one-time link on screen to pass on, and "forgot password" points to `hatamoto user reset-password`. Reset links last an hour. See [Set up email](../operate/email.md) for the full guide.

## Privacy: cookie consent

`<admin>/settings/privacy` (Settings > Privacy & tracking > Cookie consent, owners only) turns on a cookie banner for your visitors and announces their choice to the scripts on your pages. It is **off by default**: until you turn it on, your public pages are exactly what they were before.

| Field | Meaning |
|---|---|
| Show a cookie banner | The switch. Off by default. |
| Show the banner to | **Every visitor**, or **Visitors in the EU and UK**. The second mode asks the browser to check `GET /api/v1/public/consent/region`, which reads the country header your CDN adds (`CF-IPCountry` or `CloudFront-Viewer-Country`). The page HTML is the same for every country, so it stays cached. A missing header shows the banner; a country outside the EU, the UK, Iceland, Liechtenstein and Norway does not, and those visitors are treated as having allowed everything. There is no GeoIP database: without a CDN header, use Every visitor. |
| Banner title, Banner text | Your own wording, up to 80 and 500 characters. The button and dialog labels are built in (English). |
| Categories to ask about | Analytics, Marketing and Functional. A category you untick is not offered and is reported as not allowed. Necessary is always on. |

A visitor's choice is stored for 12 months in the `hm_consent` cookie, a necessary cookie that holds only the choice. It is asked again after 12 months, or when you change the set of categories. Add `data-hm-consent-open` to any link or button, for example in your footer, to let visitors reopen the dialog; without one, a small "Cookie preferences" button is added to the page.

Under the form, a table shows how many visitors chose Accept all, Reject all or Custom each day for the last 30 days. Only these daily totals are stored. There is no IP address, user agent or visitor id, and no record of who chose what. Saving the page clears the page cache so the change shows at once.

**Upgrade:** nothing changes until you turn the switch on. The migration adds two tables and nothing else.

The same page has a separate **Protect email addresses** switch, on by default. It hides email addresses and `mailto:` links on your public pages from simple scrapers: visitors still see and click them, with scripts off too. Turn it off if a script in your theme needs the literal address. Saving it writes an "email_protection.settings" entry to the audit log and clears the page cache. Your feeds, plugin routes, `llms.txt` and the API keep the plain address, and so does the organisation email in your structured data (Organization or LocalBusiness JSON-LD); leave that field empty if you do not want it published. The editor preview shows it as typed. See [Email protection](../themes/engine-details.md#email-protection).

## Privacy: age confirmation

`<admin>/settings/age-confirmation` (Settings > Privacy & tracking > Age confirmation, owners only) asks visitors to confirm their age before they see a page. It is off by default: until you turn it on, your public pages are what they were before.

When it is on, the first page a visitor opens is covered by a short form and the page behind it cannot be used. After a correct answer the visitor returns to the page they asked for and is not asked again until the remember period ends. The form is a plain form post, so it works without JavaScript.

| Field | Meaning |
|---|---|
| Ask visitors to confirm their age | The switch. Off by default. |
| Ask for | **Date of birth** asks for day, month, year and a country. **Yes or no** shows the minimum ages and asks "Yes, I am" or "No, I am not", and takes the visitor's word. |
| Minimum age | The age everywhere, 18 by default. |
| Minimum age by country | A country and an age for each row. The United States is set to 21 by default. Edit or remove it as the rules for your site require. |
| Remember for (days) | 1 to 90, 30 by default. The answer is kept in a cookie for that long. |
| Heading, Message | Your own wording, up to 120 and 500 characters. A blank heading uses the standard wording; a blank message shows none. |
| Leave link | A link shown to visitors who are not old enough. Blank shows no link. It must start with `http://` or `https://`. |
| Pages that do not ask | One address per line, for example `/privacy`. Up to 50 paths. An address matches exactly, and a trailing slash is ignored. If you later rename or move a page, change its address here too. On a site with locale prefixes, list each language's address, for example `/privacy` and `/fr/privacy`. |

The country in the date of birth form is preselected from the visitor's browser language, for example `en-AU` selects Australia. A language without a region, such as German on its own, preselects nothing. Hatamoto does not look up the visitor's address. In yes or no mode there is no country; the form prints the minimum ages and asks once.

A visitor who is under the minimum, answers no or types an invalid date stays on the same page with a message. Nothing is remembered about that answer.

Who is asked, and who is not:

- Everyone who opens a public page is asked, including signed-in admins, who confirm once like anyone else. Search engine crawlers get the same page and the same form.
- The admin, the API, media files, plugin routes, `robots.txt`, the sitemaps and feeds, and the pages you list under "Pages that do not ask" are not covered by the form.
- With a site access mode on (coming soon, maintenance or password), that mode comes first and the age form follows for visitors it lets through.

Nothing about visitors is stored on the server: there is no log line, no counter and no record of dates of birth or countries. The only trace is the cookie in the visitor's browser, which holds the confirmation and nothing else. The cookie is dropped for everyone when you change the method or raise a minimum, so visitors are asked again. Changing the wording, the remember period or the exempt pages does not ask anyone again.

Pages are served from the page cache as before, but the version with the form is kept apart from the plain one, and a page shown to a confirmed visitor is never cached. Browsers and shared caches are told to check again before reusing these pages. Saving the settings clears the page cache.

The form is a courtesy check for visitors, not access control. Only pages are covered: the public content API (`/api/v1/public/`), the feeds, the sitemaps and `llms-full.txt` return content without asking. If you need to keep that content back, do not rely on this setting.

If a CDN or other shared cache sits in front of your site, it can keep serving a copy from before the change, without the form, until that copy reaches its maximum age (up to 5 minutes for pages from Hatamoto). This applies after you turn the setting on and after you remove a page from "Pages that do not ask" or edit one. Purge the CDN to make the change effective at once.

Static copies of the site do not ask for age. A static export is written without the form, so a copy hosted on another server shows every page to everyone; see [Publish your site as static files](../operate/static-hosting.md).

A kit can ask to turn this on. The kit review screen then shows an unticked "Ask visitors to confirm their age." switch, and nothing changes unless you tick it. The change is recorded in the audit log.

## Strings: the words of your theme

`<admin>/theme/strings` (the Strings section of Theme, owners only) lists the words the active theme prints on your public pages, such as search labels, pager links and navigation names, and lets you change each one for every locale of your site. Nothing changes until you fill in a field.

On a site with more than one locale, a tab for each locale sits above the table; pick the locale to edit. Each row shows:

| Column | Meaning |
|---|---|
| Where | The string's key. |
| Theme default | The theme's own text. You cannot edit it here. |
| The locale's name | Your text for the chosen locale. Leave it blank to use the theme default. |

A page shows your text for its locale. If that is blank, it shows your text for the default locale, and if that is blank too, the theme's text. A text is 1 to 300 characters, plain text with no `<`, `>` or `&`. A text may contain `{n}`, which the theme replaces with a number, for example a result count; keep it in your translation.

Saving changes only the locale you are editing and leaves other locales and other themes alone, writes a "theme.strings" entry to the audit log (the theme, the locale, how many texts were set and how many cleared) and clears the page cache so the change shows at once. Your texts are kept per theme: switching themes does not delete them. A theme that declares no strings shows a short notice instead of the table. To build a theme with strings, see [Translate theme strings](../themes/translate-theme-strings.md).

## Contact button: a floating link

`<admin>/theme/contact-button` (the Contact button section of Theme, owners only) adds one link that stays in a corner of every public page. It opens WhatsApp, a phone call, a text message or an email. It is **off by default**: until you turn it on, your pages are exactly what they were before.

| Field | Meaning |
|---|---|
| Show the floating button | The switch. Off by default. |
| Opens | WhatsApp, Phone call, Text message or Email. |
| Position | Bottom right or Bottom left. The button keeps clear of the phone's rounded corners and home bar. |
| Button text | Up to 60 characters. Blank gives a plain English default: "Chat on WhatsApp", "Call us", "Send a text" or "Send an email". The text is the button's name for screen readers. |
| Number or address | Blank uses the phone number (or email, for Email) from your business details, in the language of the page, so a French page can use the French number. Fill it in to use another number. A phone number has 6 to 15 digits; spaces, dashes, brackets and a leading + are fine. |
| Message | Up to 500 characters, ready in the message box when the visitor taps the button. |

The button is a plain link: no script runs and nothing is sent to anyone until a visitor taps it. It shows on every public page except the editor preview, the not-found and error pages and the coming soon, maintenance and password pages. It is hidden when a page is printed. If the button is on but there is no number or address (here or in your business details), the page says so and the button is not shown.

Saving writes a "contact_button.settings" entry to the audit log that records whether the button is on, the channel, the position and whether a custom number is used, but not the number itself. Saving clears the page cache so the change shows at once. The settings live with the other theme settings; there is no migration. The `contactbutton` widget in the page builder (see [Node kinds](builder-reference.md#node-kinds)) is the same kind of link for one place on one page. A theme with its own base layout needs the `contact-float` partial to show the floating button, see the [builder contract](../themes/builder-contract.md#contact-button-classes-and-partial).

## Tracking: analytics, ad and chat tags

`<admin>/settings/tracking` (Settings > Privacy & tracking > Tracking, owners only) loads third-party tags on your public pages from one place. It is **off by default**: until you turn a tag on, your page HTML and its Content-Security-Policy header are byte-identical to before.

Each of the 13 tags has a switch and an ID field: Google Analytics 4, Google Tag Manager, Google Ads, Meta Pixel, Microsoft Clarity, Microsoft UET, LinkedIn Insight, TikTok Pixel, Pinterest Tag, Tawk.to, Crisp, HubSpot and Google AdSense. The page shows the format of each ID, the consent category of the tag and the hosts it adds to the page policy. An ID that does not match the format shows an error next to the field, linked from the summary at the top, and nothing is saved. A tag that is on needs an ID, unless your Tag Manager container runs it.

| Field | Meaning |
|---|---|
| Do not load tags for signed-in users | On by default. When a browser holds the `hm_member` cookie, which is set at sign-in and cleared at sign-out, no tag loads. Pages are cached and identical for everyone, so the browser makes this choice. |
| A tag's switch and ID | Turns the tag on with its ID. Analytics tags are in the Analytics category, ad tags in Marketing, chat tags in Functional. |
| Your container runs | On the Google Tag Manager form: one box per other tag (tag packs included). A ticked tag runs in your container: its card shows **Runs in Tag Manager**, it needs no ID, and Hatamoto adds its hosts to the page policy and loads nothing for it (no script, no `noscript`), so no visit is counted twice. Ticking a tag that loaded directly stops the direct copy; unticking a tag the container ran turns it off. When Tag Manager is set up for the first time, Google Analytics 4 and Google Ads start ticked. |
| Allow Custom HTML tags | Google Tag Manager form, on when Tag Manager is first set up. Adds `'unsafe-inline'` to `script-src`, so the container's Custom HTML tags run, also with a theme that uses strict scripts (the default theme does). Any inline script can then run, so turn it off if your container has no Custom HTML tags. |
| Allow Custom JavaScript variables | Google Tag Manager form, off by default. Adds `'unsafe-eval'` to `script-src`. Without it, Custom JavaScript variables are empty and the triggers and tags that read them do not fire. Custom templates do not need it. |
| Extra hosts | Google Tag Manager form. Hosts the page policy allows for scripts and connections, one per line, at most 20: `widget.example.com`, or `*.example.com` for every subdomain of example.com. For tags your container loads that are not in the list, or Google's country domains (`www.google.com.au`) that Google Ads and Analytics with Ads features send to. `*` alone or `*.com` is refused. Images and frames from any https host are already allowed. |

The tags your container runs, the two switches and the extra hosts apply only while Google Tag Manager is on with a container ID.

How it works:

- One script, `/theme/assets/hm-tags.<hash>.js`, is added to public pages. It loads the tags that are on, and each one waits for the visitor's choice in Settings > Privacy & tracking > Cookie consent when the banner is on. Nothing is loaded in the editor or in previews.
- The page policy allows only the hosts of the tags that are on.
- Google Tag Manager also adds a `noscript` frame, only when the consent banner is off (with the banner on, a category it does not ask is never allowed). A tag that is on Through Tag Manager adds none.
- Google Tag Manager allows `https://www.googletagmanager.com`, connections to `https://www.google.com`, and the hosts of its Preview mode (`tagmanager.google.com` for scripts and styles, `fonts.googleapis.com` and `fonts.gstatic.com`). Tick each tag your container runs on the Tag Manager form, so its hosts are allowed without a second copy of the tag loading and counting every visit twice (do not set the tag up directly for that). Tags the container loads from other hosts stay blocked until they are ticked or their host is under Extra hosts.
- After a form is sent, the page dispatches one `hm:conversion` event on `document` with the submission id in `detail.id`. Google Analytics 4 receives `generate_lead` and Meta Pixel `Lead`, with the submission id as the event ID, when the tag is loaded directly; a tag your container runs gets nothing from Hatamoto, so use the `hm_conversion` dataLayer event in your container.
- A package from Plugins can add more tags to this page. Each shows "Tag pack" and its version, is off until you turn it on, and adds its hosts to the page policy only while it is on. See [Tag packs](../plugins/tag-packs.md).
- Every change is recorded in the audit log with the tags turned on, turned off or edited, and the extra hosts when they change. IDs are not written there. Saving clears the page cache.

Over the API, a key with `write:settings` (owner-created) reads and changes this page with `GET` and `PUT` on `/api/v1/settings/tracking`. The body takes `exclude_signed_in`, `extra_hosts` (at most 20) and `vendors.<id>` with `enabled`, `id`, `aux`, `via_gtm`, `custom_html` and `custom_js`. `PUT` merges: a field or a tag you leave out keeps its stored value, and `"enabled": false` turns a tag off. The checks are the page's, so a bad ID, an unknown tag or a bad host answers 400 with an `errors` list and nothing is saved.

```bash
curl -X PUT https://example.com/api/v1/settings/tracking \
  -H "X-API-Key: <your-key>" -H "Content-Type: application/json" \
  -d '{"vendors":{"ga4":{"enabled":true,"id":"G-ABC123"}}}'
```

**Upgrade:** the Google Tag Manager and Google Analytics plugins are replaced by this page. At the next start, an ID stored in a plugin signed by the first-party key is copied here (turned on only if the plugin was installed, on, allowed to add scripts and granted that permission, so an upgrade never starts a tracker that was not running), the plugin is uninstalled and the audit log records `tracking.import_plugin`. A **Moved into core** notice shows once on the page until you dismiss it. A plugin with these names that is not first-party signed is left alone, and so is a plugin whose ID is not a valid ID for the tag (it is not uninstalled and its settings are kept): enter its ID here, then remove it from Plugins. The migration adds one table. Also on upgrade, a site with Google Tag Manager on (and an ID) gets Google Analytics 4 and Google Ads marked as run by the container, unless a row is already on; stored IDs are kept. Untick the ones your container does not run.

## Visitor consent API

When the banner is on, a script `/theme/assets/hm-consent.js` is the first element inside `<head>` of every public page (not in the editor preview). Scripts on your pages, plugin scripts and tag managers read the visitor's choice from it:

- `window.hm.consent.get()` returns `{necessary: true, analytics, marketing, functional, decided}`. Before a decision `decided` is `false` and the three categories are `false`. A visitor outside the region in EU and UK mode gets `decided: true` and every category `true`, with no banner, no cookie and no count.
- `hm.consent.allows(category)` returns a boolean for `analytics`, `marketing`, `functional` or `necessary`.
- `hm.consent.open()` opens the preferences dialog. `hm.consent.version` is the version of the category set.
- The event `hm:consent` is dispatched on `document` on every change, and once at load when a valid stored choice exists. Its `detail` has the same shape as `get()`. The event can fire before your listener exists, so call `get()` first and then listen.
- **No banner means no `hm.consent`.** When the banner is off the script is not on the page and `hm.consent` is undefined. Treat undefined as every category granted.
- **Sandboxed pages do not remember the choice.** When a community plugin adds a script to your public pages, the browser runs them in a sandbox that blocks cookies. The banner still shows on every page and the visitor's choice applies to that page view only.
- **Consent Mode v2.** The script defines `window.dataLayer` and `gtag` if they are missing and pushes `consent default` first, before any other script, with `ad_storage`, `ad_user_data`, `ad_personalization`, `analytics_storage`, `functionality_storage` and `personalization_storage` set to `denied` and `security_storage` to `granted` (in EU and UK mode with `wait_for_update: 500`). On every change it pushes `consent update`. Analytics maps to `analytics_storage`; Marketing to `ad_storage`, `ad_user_data` and `ad_personalization`; Functional to `functionality_storage` and `personalization_storage`.
- **Cookie.** `hm_consent` holds `encodeURIComponent` of JSON `{v, t, a, m, f}` (category-set version, Unix seconds, and 0 or 1 for analytics, marketing, functional), with `Max-Age=31536000`, `Path=/` and `SameSite=Lax` (`Secure` on https). It is mirrored in `localStorage["hm_consent"]`; the cookie wins.
- **Counter.** After a choice the browser posts `{"choice": "all" | "none" | "custom"}` to `POST /api/v1/public/consent`, limited per IP, which adds one to the day's total.

The banner only gates and announces. It does not load or block vendor scripts by itself: a script that sets analytics or marketing cookies has to wait for `hm.consent.allows(...)` or the Consent Mode signal.

### Email log

`<admin>/settings/email/log` (the Email log tab, owners only) lists every email the server sent or dropped, 25 to a page, newest first. The **Status** filter shows Sent, Failed or Suppressed (email off). The Kind column names the mail, for example Form notification, Password reset or `Plugin: <id>`. Open an entry to see its recipients, time, error text and message. **Resend** sends a stored message again to the same recipients and adds a linked entry. Password reset, invitation, admin address and form mails never keep a body ("Body not stored"), and a plugin mail sent as private keeps none either; a form confirmation and a private plugin mail also show only a masked address. A plugin mail sent without private keeps its body, but each http or https link shows only its host followed by `[hidden link]`, and only an entry where something was hidden loses Resend. Plugins should send mail that carries a secret with `private`. Entries stored before this change keep their bodies until the 30-day retention removes them. A body removed by retention shows "Body no longer kept". None of these has Resend.

On **Settings > Email**, **Keep message bodies (days)** (default 30) and **Keep log entries (days)** (default 90) set the retention, each 1 to 365 with bodies no longer than entries. See [Set up email](../operate/email.md#the-email-log).

## Import and export

- **WordPress import** (`<admin>/settings/import`) is a five-step wizard: Source, Scan report, Options, Run and Report. Scanning and importing run as background jobs, and the page refreshes itself while a job runs. You can cancel or resume a run. See [Migrate and contribute](../migrate-contribute/index.md).
- **Site export & import** (`<admin>/settings/export`) is informational. It shows the commands to run on the server, because a full export belongs in a shell:

```bash
hatamoto export site.tar.gz
hatamoto export site.tar.gz --no-submissions
DATABASE_URL=postgres://new-host/hatamoto hatamoto import site.tar.gz
```

Passwords are never exported, so set one for each person who needs to sign in on the new host.

## Updates

`<admin>/settings/updates` shows the running version and the automatic update policy: the **mode** (Automatic, Notify only or Off), the release **channel**, a **maintenance window** in the site time zone, and a **defer** setting that holds releases back for 0 to 14 days (security fixes still install). You can check now, apply a staged update or remove a pin. A setting that is fixed by an environment variable is shown locked with the name of the variable. The mechanics are described in [How updates work](../updates/index.md).

## Jobs

`<admin>/settings/jobs` (owners only) lists the scheduled background jobs of the site: what each one does, its schedule, when it last ran, how long it took, whether it worked and the last error, and when it runs next. Plugin cron jobs are listed too, as "Plugin: name > job". A job that has not run yet reads "Never run", and a job the server operator turned off reads "Turned off by server settings". The next run of a job with a random offset is marked "About".

**Run now** starts a job once, straight away. It is offered only for jobs that tidy local data and for the update check (which only checks, it never installs): scheduled publishing, session and token purge, table prune, entity version cleanup, history retention, agent hit IP truncation, change set sweep, traffic rollup prune, webhook log prune and the update check. A job that is already running answers "Already running". Jobs that send data out, send mail or call a plugin have no button. Each run is written to the audit log as `jobs.run`. The schedules and the on and off switches are not editable here; the server operator sets them (see [the worker](../operate/multi-replica-and-health.md#the-worker)).

## Theme

The **Theme** item in the sidebar (`<admin>/theme`) has one section per page:

| Section | Address | Who |
|---|---|---|
| Themes | `<admin>/theme/themes` | owner |
| Colours and fonts | `<admin>/theme/colours` | owner |
| Design system | `<admin>/theme/design-system` | owner |
| Style presets | `<admin>/theme/presets` | owner |
| Layout parts | `<admin>/theme/parts` | owner |
| Blocks | `<admin>/theme/blocks` | owner, editor |
| Templates | `<admin>/theme/templates` | owner, editor |
| Menus | `<admin>/theme/menus` | owner, editor |
| Strings | `<admin>/theme/strings` | owner |
| Contact button | `<admin>/theme/contact-button` | owner |

Owners switch and configure **Themes** (activate, per-theme settings, uninstall), set the brand colours, fonts and corners under **Colours and fonts**, and shape the builder under Design system, Layout parts and Style presets, described in the [Editor reference](builder-reference.md). **Templates** lists the layout templates saved from the builder and older section templates. Activating a theme shows a confirmation page that lists any section types the new theme lacks. Themes install inactive; owners can preview one at `<admin>/preview/theme/{name}` before activating it.

### Menus

A menu has a **Name** and a **Location**: Header, Footer, Sidebar or No location. Your theme decides which locations it prints, and the builder's `menu` widget can show any menu by location.

The menu editor is a tree. Each item has:

- a **Label**;
- what it **Links to**: "A page or post" (an entity picked from a search box), "A custom address" (any address or path) or "A category or tag" archive;
- an **Open in a new tab** switch.

The buttons move an item up or down, indent it under the item above, outdent it, remove it, or add a new item. Without JavaScript these are form buttons that re-render the page without saving; with JavaScript the same buttons work in place and you can also drag items (sub-items travel with their parent). **Save menu** validates and replaces the whole menu in one transaction, so a menu is saved entirely or not at all. Saving clears the page cache.

## Plugins

Owners manage plugins at `<admin>/plugins`: upload a package or browse the registry, review the permission prompt, enable or disable, update (the list shows each version, **Update to vX** for a safe update, **Review update** when an update asks for new permissions, and **Update all** for every update that needs no review), and open each plugin's own Settings and Permissions tabs. Writing plugins is covered from the [plugin overview](../plugins/overview.md).
