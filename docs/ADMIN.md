# The Go admin

The admin is server-rendered Go: `html/template` pages from `backend/web/admin`,
[htmx](https://htmx.org) for interactivity, no Node build. The binary serves all of
`<admin>/*` itself; the Next.js admin it replaced is deleted (v1-15).

This page writes the admin address as `<admin>`. Tests and the QA scripts pin `HATAMOTO_ADMIN_PATH=/admin`; real installs get a random address (`hatamoto admin-url`).

```
backend/web/admin/        layouts/ partials/ pages/ css/ js/   (embedded in the binary)
backend/web/assets/       htmx, SortableJS, Tiptap, pinned by vendor.json
backend/internal/admin/   handlers (never imports internal/server)
  ui/                     typed shapes of the partials
  schemaform/             JSON Schema -> HTML form -> JSON
  starter/                the setup wizard's starter content
  a11y/                   the no-browser accessibility checker used by tests
backend/internal/server/admin_mount.go   the only server -> admin edge
```

## Navigation and URL scheme

The sidebar has five primary items: **Content** (`<admin>/entities`), **Theme**
(`<admin>/theme`), **AI analytics** (`<admin>/analytics`), **Plugins**
(`<admin>/plugins`; it never has children) and **Settings** (`<admin>/settings`). Theme and
Settings are shown when the signed-in role can reach at least one of their tabs. The footer holds an avatar link to `<admin>/profile`
and two icon buttons, theme (`POST <admin>/theme`) and sign out (`POST <admin>/logout`), each
a real form with an `aria-label` and a tooltip. Sign-in lands on `<admin>/entities`. When a compiled-in module has registered sign-in providers, the login page lists each as a "Continue with <name>" button below the password form; a standard build shows none. A top bar above the page holds one toggle that hides the sidebar (remembered in the browser) and the breadcrumb. Below 768
pixels the sidebar becomes a top bar and the toggle goes; below 640 the section list becomes a horizontal scroller of links. Every nav and template icon name must exist in the icon map
(`icons.go`); an unknown name is a render error.

**People** (`<admin>/people`) sits under Content (the Content list has a People button, and the
Content item stays active there). It lists every `person` entity (search, `?team=yes|no`,
sort), has **Add person** (a dialog, or `<admin>/people/new` without JS) and a **Possible
duplicates (N)** button to `<admin>/people/duplicates`, where each group's Merge form posts to
`POST <admin>/people/merge` (owner and editor). A person is edited in the normal
entity form, so fields a site adds to the type show there. The profile page
(`<admin>/profile`) edits the signed-in user's own person: name, photo, job title, short bio,
LinkedIn and the **Public profile** switch. For users who can see the Overview,
the page also has an **Overview items** card that lists the items they dismissed or turned off and puts them back (it says "Nothing hidden" when there are none).

Merging keeps the kept person's `public` and `on_team` choices. The dropped person's profile
fields fill the gaps in the kept person, except when the kept person is public and the dropped
one was hidden: then nothing is copied, so a hidden person's details never become public.

**Complete your profile.** `RequireProfile` runs after `RequireSession` on every admin
route. A user whose person has no name, or is public without a photo, is sent to
`<admin>/profile/complete`
(a GET carries `next=`, an htmx request gets `HX-Redirect`, a POST is redirected without
`next`). Exempt: `<admin>/profile*`, `logout`, `assets`, `media/upload`, `media/picker`,
`theme` (that exact path only: it is the colour-scheme switch, and the Theme pages under
`<admin>/theme/...` are gated). "Complete" is derived from the person (`person.Complete`), nothing is stored.
A hidden person needs no photo: the site shows a person who is not public as a name only.

The main menu lists Overview, then Site (Content, Media, Forms, Analytics) and Customize
(Plugins, Theme, Settings). Forms and Media are main-menu items at `<admin>/forms` and
`<admin>/media`, not Settings sections. The Forms item carries a badge with the number of
new submissions (hidden at zero, the same for every role that sees Forms; spam is not
counted). The Forms page (`<admin>/forms`) has no tabs row. It shows a stat strip (submissions in 30 days, unread, spam caught, active forms and a 14 day
sparkline), a table with a 30 day count and sparkline, an unread count and a "Used on" cell per form,
and the five latest submissions across forms, each linking to that form's Submissions tab with
the drawer open. The header has **New form**, which opens a dialog with six templates (Blank,
Contact, Quote request, Newsletter signup, Event RSVP and Job application; `<admin>/forms/new` is
the no-JavaScript fallback), and, for owners, a **Spam protection** button to `<admin>/forms/spam`,
which keeps its own tabs. A form made from a template starts Paused. Media is one plain
page with no secondary sidebar.

**HEIC and HEIF.** The media library accepts HEIC/HEIF photos and stores them as uploaded: no
resized copies and no preview in the admin, and the image picker does not offer them. A public
HEIC keeps its location tags (only JPEG, PNG and WebP are stripped). Use JPEG for images shown on pages.

**AVIF originals.** The media library accepts still AVIF images (not AVIF sequences or animations)
and keeps the file as uploaded. Resized copies are AVIF, with WebP copies when they are smaller, and
the image picker offers them. An AVIF original has no fallback for browsers that cannot show AVIF;
upload JPEG or PNG when older browsers matter. Location and other metadata are not removed from AVIF
files, so strip them before upload.

**Private folders.** A media folder has a settings page (`<admin>/media/folder?name=`, owners only)
with a **Private** switch. Files of a private folder are stored outside what `/media` serves, have
no public address and are hidden from the picker, the REST media reads, sitemaps and exports.
Turning the switch on for a folder that holds files first shows a confirm step with the number
of files and the pages that use them; after it, the old `/media/` addresses answer 404. Turning
it off moves the files back under new public addresses. A media item in a private folder shows
"Private. No public address." in place of its address, and its preview goes through a short-lived
signed link. A plugin needs `media.private` to share these files by link. Private folders are
unavailable on object storage with an empty media prefix; the settings page says so.

Moving a single file out of a private folder into a public or new folder does not publish it
by itself. The admin shows a confirm step first, and until you confirm the file stays private.
Over the REST API, `PUT /api/v1/media/{id}` answers 409 with the code `make_public_required`
until the body carries `"make_public": true`. A bulk move confirms only the private files and
moves the others at once; the confirm page also reports how many files were skipped or failed.

**Share tab.** `<admin>/forms/design/{id}/share` lists where the form is used (pages with the form
element or a `[form slug="..."]` shortcode, with views, submissions and conversion per page over
30 days; a theme part or block is named by its area, with no path), and gives the shortcode, the
hosted link `/f/{slug}`, the endpoint and generated HTML, each with a Copy button. The link and
the endpoint use the public base URL. A form that is not Active says its link is paused.

**Submissions tab.** `<admin>/forms/design/{id}/submissions` is the one place to read a form's
submissions. It shows stat cards (new, total, last 30 days, conversion), a search box (it looks in
the answers), a status filter, a table with a checkbox per row, and bulk actions (mark read, spam,
delete; a bulk delete asks to confirm). **Export CSV** exports what the search and
filter show, not the whole form. A row opens a drawer with the answers and details (`?s={sid}`):
opening a new submission marks it read, `j` and `k` move to the next and previous row, `Esc`
closes it. A file answer shows as a name and size with a Download link (see **File upload** below). The drawer offers Reply (a `mailto:` link to the email answer, when the form has one),
Mark as spam / Not spam, Mark unread (on a read submission), Delete (asks first) and, in its More
actions menu, Archive and Forward by email (only when the server can send mail). Status, email-forward and delete actions return to the tab with the search, filter and
page kept; the result of an email-forward is a flash on the tab (303 back to it), not an error page.
Conversion is the submissions divided by the visits that landed on the pages the form was sent
from, over the last 30 days; it is not every page view, and shows "Not available" when there is no
analytics or no visits. `<admin>/forms/submissions` and `<admin>/forms/submissions/{sid}` redirect
to the form's tab (the old list and detail pages are gone); the export, bulk, status, email and
delete routes under `<admin>/forms/submissions/` stay, plus `GET <admin>/forms/submissions/{sid}/files/{field}`, the download of an uploaded file (signed-in owners and editors only). Pure logic: `scripts/admin-qa/unit/forms-submissions.test.mjs`; browser check: `scripts/admin-qa/forms-submissions.mjs`.

**Form designer.** A form opens on `<admin>/forms/design/{id}` (Build), with the tabs Settings
(`.../settings`, on the same editor bar as Build: name, status, Undo, Redo and Save; it saves through the
JSON `PUT` below with the same version check and needs JavaScript, there is no plain POST; recipients are
chips and are stored as one comma-separated string; **Duplicate form** makes a paused "Copy of" form at
`POST .../design/{id}/duplicate`), Submissions
(`.../design/{id}/submissions`) and Share and embed (`.../share`). The old
`<admin>/forms/edit/{id}` answers 303 to Build. Build needs JavaScript (there is no
no-JS field editor); without it the page says so. It has a palette (click or drag a type), a
canvas (the form as visitors see it; the label is edited in place), an inspector (Content,
Choices, Layout, Rules, Advanced) and an Edit | Try it switch with Desktop, Tablet and Phone
widths. Try it runs the same rules a visitor meets, in the browser (`js/forms/validate.js`,
held equal to the server by `internal/form/testdata/validation_cases.json`) and sends nothing.
Edits are ops on a command log, so undo and redo cover every change. Shortcuts, when the focus
is not in a text control: Alt+Up/Down move the field, Ctrl/Cmd+D duplicates, Delete removes it
(a toast offers Ctrl/Cmd+Z), Up/Down select, Esc deselects, Ctrl/Cmd+Z, Ctrl/Cmd+Shift+Z and
Ctrl+Y undo and redo, `?` lists them; Ctrl/Cmd+S saves from anywhere. Save is explicit (the
Save button or Ctrl/Cmd+S); changing tab or pressing the back arrow saves first and stays on
the page if the save fails. A version conflict shows "This form was changed in another tab"
with a Reload link. A form's status is stored as `active`, `inactive` or `archived`; the admin
calls `inactive` Paused. `?qa=1` on Build exposes `window.__hmForms` for the admin-qa script
`forms-designer.mjs`.

**Form fields and logic.** A form field is one of the input types (text, email, phone, url,
number, date, textarea, select, radio, checkbox, and the ones below) or a layout type. Layout types
are `heading`, `paragraph` and `divider`: they show content and submit nothing, store nothing,
add no CSV column and no notification email row. `hidden` stores a value the server resolves
from the request (`param` is a query parameter of the submitting page, `page` its address,
`referrer` the referrer, `static` a fixed value); a value posted for it is ignored. `consent`
is a checkbox that is always required and stored as `Yes`; its optional `link` is a path
starting with `/` or an `http(s)` address. An email field with `block_free_email` refuses
addresses of common free providers ("must be a work email address"). A field with
`in_email: false` is left out of the notification email (absent means included). A field has a
width of `full`, `half` or `third`.

A visible field (text, email, phone, number, date, url, textarea, select, radio, or a checkbox
without options) can start with a value from a link parameter: it is stored as
`prefill: {param}` and shown in the designer as "Start with a value from the link". The value is
checked against the field's own rules and dropped when it would be refused. The names `page`,
`submitted` and `form_error` are reserved. It works with the default theme's form section and the
form widget (a theme that overrides the section must output the field's `.Value`). A page whose
address has a query is never page cached, so each visitor sees their own value;
tracking parameters such as `utm_source` never prefill a field; static exports
show no prefill. The values come from the link, so anyone can craft one; the visitor still sees
them and can change them before sending. Do not prefill a consent-like checkbox, such as a
newsletter opt-in.

**File upload.** A `file` field takes one file from the visitor. In the designer's inspector
(Advanced) **Allowed files** lists the extensions it accepts and **Largest file (MB)** its size
limit (default 10, at most 25; saved as `validation.accept` and `validation.max_mb`). The accept
list may only hold: pdf, png, jpg, jpeg, gif, webp, heic, heif, txt, csv, md, json, docx, xlsx, pptx, zip.
Web-executable types (svg, html, js, xml) and programs (exe) cannot be allowed. The server checks
the extension, the size and the file's real content (a `.pdf` that is really an executable or an
HTML page is refused), and answers 400 with the field's message; nothing is stored on a refusal.
A form with a file field posts as `multipart/form-data` (the form element, shortcode, hosted
page and generated HTML all do this, with or without JavaScript); a file named in a JSON or
urlencoded post is refused. Files are kept in the data directory under
`private/form-uploads/<form id>/` under a generated name, never in the media folder and never at
a public address. The submission keeps only `{id, name, size, type}`; the CSV, the notification
and forwarded emails and the table print `name (size)`, with no link and no attachment. An owner
or editor downloads the file from the drawer; it is sent as an attachment with
`X-Content-Type-Options: nosniff` and `Cache-Control: no-store`, and a file that is no longer on
disk answers "That file does not exist.". The file is deleted with its submission (single, bulk,
REST), with the form, and by the retention purge, spam submissions included. A form that does not
store submissions discards the bytes. Uploads are not part of backups or the export (see
`docs/BACKUPS.md`).

A field's `logic` (`field_id`, `op`, `value`) shows it only when the condition holds. The ops
are `is`, `is_not`, `contains`, `filled` and `empty`. A field hidden by logic is never
required and its posted value is dropped. A field whose logic source is itself hidden sees an
empty source. A rule that refers to its own field, to a missing field id or that forms a cycle
is refused on save. `internal/form/testdata/validation_cases.json` is the shared rule table.

**JSON save.** `PUT <admin>/forms/{id}/definition` saves a whole form definition:
`{version, name, status, description?, fields, settings}` with the `X-CSRF-Token` header.
`version` is the value the form was loaded with: the time it was last saved (RFC 3339 with
fractional seconds). Success is `200 {ok:true, version, saved_at}`; use the new `version` for
the next save. A stale version is `409 {conflict:true, version, error}` where `version` is the
current one. A bad definition is `422 {ok:false, error, errors:[{field_id, message}]}`; a
problem with the form itself uses `name` or `settings.<key>` as the key. The REST and MCP endpoints do not check a version: the last write wins, and any of them
changes the version, so a designer holding an older one gets the 409.

Settings and Theme each have a secondary sidebar, built by one component (`settings_nav.go`:
an `adminArea` with `For(role)`; `SettingsFor` and `ThemeFor` are the two areas). A section
URL (`<admin>/settings/{entity-models,backups-recovery,tools}`) answers 302 to the first tab
the role can reach (the pre-v1-26 IDs `content-model`, `seo` and `team` still
answer, as does `?section=` with them), and `GET <admin>/settings` redirects to the first
reachable section. `GET <admin>/theme` does the same for Theme (`?section=` picks one). The old
`appearance`, `menus` and `menus-forms` sections moved to Theme: `<admin>/settings?section=` with
them lands on the Theme section that replaced them. Each tab is its own URL:

There are 15 sections in three groups (paths under `<admin>/settings/`):

| Section | Tabs | Who |
| --- | --- | --- |
| **Site** | | |
| General | `general` (identity, homepage, language, contact, email badge on one page) | owner |
| Locales | `locales`, `locales/addresses`, `locales/business` | owner |
| Users | `users`, `users/sign-in` | owner |
| Access & security | `site-access`, `security/admin-address` | owner |
| Email | `email` (SMTP settings, test, reset), `email/log` | owner |
| Privacy & tracking | `privacy` (Cookie consent), `age-confirm` (Age confirmation), `tracking` | owner |
| **Publishing** | | |
| Entity models | `types`, `taxonomies` | owner |
| SEO | `seo/general`, `seo/titles`, and the other SEO tabs | owner |
| Redirects | `redirects` | owner, editor |
| Internal linking | `linking` | owner, editor |
| **System** | | |
| Integrations | `api-keys`, `webhooks`, `webhooks/deliveries` (Delivery log), `public-api` | owner |
| Performance | `performance` (page cache: on/off, lifetime, size limit, clear, preload) | owner |
| Updates | `updates` | owner |
| Backups & recovery | `backups`, `versions`, `changes` | owner |
| Tools | `import` (WordPress import), `export` (informational, see EXPORT.md), `search-replace` | owner |

Theme has eleven sections, one tab each (paths under `<admin>/theme/`):

| Section | Path | Who |
| --- | --- | --- |
| Themes | `themes` (install, preview, activate, settings, uninstall) | owner |
| Colours and fonts | `colours` (the brand colour, fonts, corners) | owner |
| Design system | `design-system` (B5 tokens) | owner |
| Style presets | `presets` (B5) | owner |
| Layout parts | `parts` (B6 slot assignment) | owner |
| Components | `blocks` (B6 list: name, used by, edit, delete, **New block**) | owner, editor |
| Templates | `templates` | owner, editor |
| Menus | `menus` | owner, editor |
| Strings | `strings` (the active theme's words, translated per locale) | owner |
| Additional CSS | `additional-css` (the site's own CSS, served as its own stylesheet) | owner |
| Contact button | `contact-button` (the floating contact link on public pages) | owner |

Content does not list the built-in `block` and `theme_part` types (rows, counts, type tabs,
Create menu, New chooser, parent and link pickers); they are managed under Theme, and their
`<admin>/entities/{id}/edit` URLs still open the builder. A site's own non-built-in type
named `block` stays in Content.

Roles are the gates the screens had before the move; the move changed no access. AI analytics
is an area with its own sub-sidebar (like Settings and Theme): Overview (`<admin>/analytics`),
Crawlers, Content, Referrals and Health, plus a page per agent (`<admin>/analytics/agents/{id}`,
Crawlers stays current). Owners and editors reach all of it; only owners change the robots policy.
The old `?tab=` URLs and `/pageviews` redirect to the new sections.

Every page has a width, `narrow`, `compact`, `wide` or `full` (`data-width` on the layout): forms are
narrow, lists wide, `compact` is narrow that stays narrow inside Settings (beside a subnav, narrow pages use the wide column and wide and full pages fill the space), the page and blog editors full (they use their own layout, without the
sidebar).

## Routes

| Path | Served by |
| --- | --- |
| `<admin>/login`, `logout`, `forgot`, `reset`, `accept`, `setup/*`, `profile` | Go (v1-10) |
| `<admin>/login/provider/{id}/start`, `<admin>/login/provider/{id}/callback` (GET only, signed out, rate limited) | Go: shown only when a sign-in provider is registered and available (single sign-on is, once an owner turns it on); see [ADR 0010](adr/0010-sign-in-providers.md) |
| `POST <admin>/settings/users/sign-in/oidc` (owner, sudo) and `POST <admin>/settings/users/sign-in/oidc/test` (owner) | Go: save the single sign-on settings, and check that the issuer answers; the Sign-in page has a Single sign-on (OIDC) card with the redirect URL to give the identity service; see [Single sign-on](SSO.md) |
| `<admin>/forms*` (list, `new`, `design/{id}` (Build), `design/{id}/settings`, `design/{id}/share`, `edit/{id}` (303 to Build), `delete/{id}`, `PUT {id}/definition` (JSON save), `design/{id}/submissions` (the tab), `submissions*` (redirects to the tab, bulk, CSV export, per-submission actions, `{sid}/files/{field}` file download), `spam*`) and `<admin>/media*` (library, upload, formats) | Go (main menu since the Settings regroup) |
| `<admin>/entities*`, `media/{upload,picker,{id}}`, `pick/{entities,terms}` | Go (v1-11, v1-14) |
| `<admin>/theme/*`: `themes*` (activate, settings, uninstall, install), `colours`, `design-system*`, `presets*`, `parts`, `blocks`, `templates*`, `menus*` (including `POST menus/preview`, the editor's live preview), `strings` (`GET ?locale=<tag>`, `POST`), `contact-button` | Go (the Theme area; the screens date from v1-10 to B6) |
| `<admin>/settings/*`: `general` and `api-keys*`, `types*` (the type editor has a **Shared across languages** switch, `locale_neutral`, which only takes effect on a site with several languages, read-only on built-in types; the New form of a type with several languages offers **All languages (shared)**), `taxonomies*`, `redirects*` (rules, 404 log, explain), `linking*` (rules, suggestions, equity, import), `users*`, `import*` (WordPress wizard, `docs/IMPORT-WORDPRESS.md`), `export`, `performance*` (page cache) | Go (v1-23a; the screens date from v1-10 to v1-22b) |
| `<admin>/analytics` (Overview), `/crawlers`, `/content`, `/referrals`, `/health`, `/agents/{id}`; `POST /crawlers/robots`; `data/{overview,agents,agent,pages,first-crawls,referrals,errors,robots}.json` (all take `from`, `to` and `compare=1`) | Go (v1-14, v1-23a, AI analytics redesign) |
| `<admin>/plugins*` (list, install, update, enable, uninstall, upload), `plugins/{name}/app`, `/settings` and `/permissions` (plugin pages), `/plugin-ui/*` (their sandboxed documents), `preview/theme/{name}` | Go (v1-18) |
| every old admin path (`schemas*`, `taxonomies*`, `menus*`, `redirects*`, `sections*`, `linking*`, `users*`, `import*`, `settings/{forms*,submissions*,spam*,media*,site,contact,email,api,themes*,sections*,menus*,appearance,...}`, `analytics/agents`) | Go: 301 (GET, HEAD) or 308 (other methods) to the new path (`docs/REDIRECTS.md`) |
| `<admin>/entities/{id}/edit` | the builder for pages and every entity with Page Builder sections; Go blog editor (v1-13) for the post types (`post`, `article`, `blog_post`, `blog`) |
| `<admin>/entities/{id}/edit` (a page with a parseable `page_doc`) | Go builder editor (B3), see "Builder editor (B3)"; `POST` is its no-JS outline form |
| `<admin>/entities/{id}/builder/{stage,component,save,paste}`, `GET <admin>/builder/stylespec` | Go: builder JSON endpoints (B3; `paste` validates clipboard nodes, [BUILDER.md](BUILDER.md#copy-paste-and-the-paste-endpoint)) |
| `<admin>/assets/*` | Go: fingerprinted CSS/JS, vendored modules, `tokens.css` |
| every other `<admin>/*` | Go: a 404 page for a signed-in user, the login page otherwise |
| `GET /auth/*` (the old Next sign-in at `/auth/login`, `/auth/register`) | Go: 302 to `<admin>/login` |

The mux picks the most specific pattern, so a screen only registers its own
patterns. The legacy redirect table runs in the `<admin>` fallback, after the real routes
(which win) and before the session check, so an old URL with no real route never
reaches it. `GET <admin>/analytics` is a real route (the Overview; `?section=` is the no-JS section select, 303). Caddy (or any proxy) forwards everything to the one port; see
`docs/deploy/caddy-hatamoto.md`.

## Content screens (v1-11)

`entities`, `schemas`, `taxonomies` and `media` are served by `internal/admin`
from the services in `Deps.Content` (`ContentDeps`: interfaces for
`entity.Service`, `taxonomy.Service`, `media.Service` and the author store, so
handler tests run on in-memory fakes; the real services are exercised by
`content_integration_test.go`, build tag `integration`, `DATABASE_URL`).

* **Content**: a secondary sidebar (like Settings and Plugins) lists "All
  entities" and one entry per entity type with its entry count, then, for
  owners, "Manage entity types"; below 640px it is a horizontal scroller of links. `?type=<slug>` shows that type with its plural as the title,
  one "New <type>" button and no Type column; an unknown slug shows All. The
  list keeps its filters (`q`, `type`, `status`, `author`,
  `term` with descendants, `from`/`to` updated dates, `sort`, `dir`, `page`) in
  the URL. Bulk actions post the checked ids to `<admin>/entities/bulk`; delete
  is answered with a confirmation page first (`confirmed=1` completes it; with
  JavaScript the bulk button opens `#hm-confirm`). The edit form is one POST:
  name, slug, status, schedule (typed in the site time zone), parent (only when
  the schema's URL pattern uses `{path}` or `{parent}`), author, terms, the
  SEO panel and the type's own fields through schemaform with the prefix
  `attr.`. SEO values live in the attributes (`meta_title`, `meta_description`,
  `canonical_url`, `og_image`, `og_title`, `og_description`, `no_index`, `meta_title_exact`), the keys the public site reads, and
  are removed from the schemaform output so a field is not shown twice. On the SEO tab the switch "Use this title exactly as written" stores `meta_title_exact`: the page title is printed as typed, without the site name added (it needs an SEO title: saving with the switch on and no SEO title shows a field error and saves nothing).
  Structural buttons (`_add.`, `_move.`, `_remove.`) re-render without saving.
  Scheduling is `entity.Service.ScheduleEntity` (status `scheduled`,
  `published_at` set; `worker.PublishWorker` publishes it when due).
* **SEO view**: `?view=seo` on the entity list swaps the columns for the SEO title,
  description, focus keyword (post-style types only) and a noindex switch, each an
  editable cell with a server-rendered counter and the resolved template as placeholder.
  A field saves when it loses focus (`@hm/seobulk`, `POST <admin>/entities/{id}/seo`, JSON
  when asked for it); without JavaScript the row's Save button posts and redirects back.
  Only changed fields are written; a field changed elsewhere since the row loaded shows the
  "Changed elsewhere" state with the current value. The taxonomy list has the same view
  (`?kind=<kind>&view=seo`, owners, `POST <admin>/settings/taxonomies/terms/{id}/seo`).
* **Translations** (multi-locale sites only): an entry's Details gains a Translations tab with the
  copy count (`1/3`) and a Locale select (never the shared locale; a clash with another copy in the
  group is refused). `GET <admin>/entities/{id}/translations` lists the copies by language, a
  field-by-field grid and the hreflang list. Owners and editors can link a page (`POST .../translations/link`,
  picker from `GET .../translations/candidates`), make a copy the original (`POST .../translations/original`)
  and unlink one (`GET`/`POST .../translations/unlink`, a confirmation page without JavaScript). A copy
  edited before its original shows "Out of date". Each change is audited and purges the page cache.
  A language with no copy has a Create button: it opens a dialog (a page at
  `GET .../translations/new?locale=<tag>` without JavaScript) and `POST .../translations/copy` makes the
  copy, a draft unless Publish now is on. Start from picks the original's content, this page's content or an
  empty page. A copy keeps the attributes, metadata, author, byline and categories and tags of what it starts
  from, with each term replaced by its own copy in the new language when there is one; it drops the canonical
  address, and the title and address are its own (an address already taken is retried once as `<slug>-<tag>`
  only in bulk and Start with). A page whose parent has no copy yet can also get drafts of the missing parents
  (`Also create drafts of the missing parents`), outermost first; if the copy then fails they are removed
  again. People, blocks, layout parts and shared pages are never copied. Each copy is audited as
  `entity.create_copy`. The entries list adds "Create drafts in <tag>" bulk actions for owners and editors
  (pages that already have a copy are skipped). In the page builder, pages on a multi-locale site get a
  Translations drawer (`GET <admin>/entities/{id}/builder/translations`, 404 elsewhere).
* **Schemas** (owners): the editor builds the JSON Schema from field rows
  (`field` carries each row's key in document order; a drag only moves the row,
  so nothing is renumbered). Properties the builder cannot express are kept
  as they are (`custom` rows). Postgres `jsonb` does not keep key order, so the
  chosen order is stored in a root `x-hm-order` list that `schemaform` and the
  editor honour. A property may carry `x-hm-group` (a heading string): the
  entity form lists ungrouped properties first, then each group under its
  heading in order of first appearance, keeping `x-hm-order` inside a group.
  Settings keep keys the form does not edit (overrides). The
  address pattern preview is `GET <admin>/settings/types/preview-pattern`.
  Besides the address and archive settings (`url_pattern`, `archive_path`,
  `archive_title`, `archive_description`, `archive_crumb_label`, the sitemap group and the JSON-LD
  type, an Editor select: Form, or Post editor to edit the type like a blog post, and a
  checkbox "Publish an RSS and Atom feed of this type" under the archive address, whose hint shows the two
  addresses `<archive>/feed.xml` and `<archive>/atom.xml`), `archive_crumb_label` is the section label in an entry's breadcrumb
  (falls back to `archive_title`, then the type name; the BreadcrumbList JSON-LD uses it).
  The editor no longer has fields for sitemap priority, change frequency or leaving the type out
  of the sitemap: it links to Settings > SEO > Sitemap instead. Storage is unchanged (`settings.sitemap`
  with `priority`, `changefreq` and `exclude`), a schema save leaves that object as it is, and the
  **Sitemap group** field (`sitemap_group`) stays in the editor.
  Built-in types are read-only **except `person`**: its editor can add fields and
  change every setting above, but the core fields (`job_title`, `short_bio`, `bio`,
  `photo`, `public`, `public_email`, `website`, `linkedin`, `x`, `github`,
  `expertise`, `on_team`) show locked (no remove, name and kind fixed), the name and
  description stay, and the type cannot be deleted. The same rule is enforced in
  `entity.Service.UpdateSchema` (and so for the REST schema API); a refusal is
  `ErrCannotModifyBuiltin`. **Changing the address pattern of a type** (for example person
  from `/author/{slug}` to `/team/{slug}`) writes a 301 from each published entity's old path to
  the new one. A redirect that already exists at an old path is never changed or removed,
  a move that would loop is skipped, and a person who is not public gets none (no page, so
  nothing to redirect).
* **Taxonomies** (owners): kinds are tabs, terms a tree (`terms_tree.go`);
  merge moves entities and reports the old archive path to the move observer.
  A term's edit page carries a **Search appearance** card, the shared SEO panel
  without body checks (`seo_panel.go`, meta-only mode); the values live in the term's
  `seo` column and shape the public archive head (see the user guide's taxonomies section).
* **Media**: the library is `<admin>/media` (a main-menu item); the detail page, upload and picker are under `<admin>/media/` too. Uploads are `multipart/form-data` to `POST <admin>/media/upload`. The form field `folder` names the target: an existing folder or a new valid name; an invalid one is refused with 422 before any file is stored. With `?json=1` the answer holds `files`, `errors` and `results` (one entry per file part, in order: `name`, `ok`, `id`, `error`, `note`). A lost answer after the server stored a file can make a retry upload it twice (there is no idempotency key). A public document file (PDF, Office, OpenDocument, text, CSV, ZIP, EPUB) answers with `Content-Disposition: inline; filename*=` set to the uploaded name; images, video and audio carry none. A file served straight from object storage or a CDN address does not go through this route and keeps its stored name.
  The CSRF check never parses a whole multipart body (it runs before the
  session check), so an upload carries the token in the `X-CSRF-Token` header
  (htmx, fetch) or as the form's FIRST field, a hidden `_csrf` input placed
  before every file input (the no-JavaScript path; the check reads a bounded
  peek of the body). The token is never accepted from the query string. The
  WordPress import's multipart forms do the same; `TestUILintMultipartFormsPutCSRFFirst`
  fails when a form puts `_csrf` anywhere else. The picker
  (`<admin>/media/picker`, a fragment) is opened by `content.js` for every
  `[data-hm-media-picker]` button, which schemaform's image field and the
  SEO social image render hidden until the script runs.
* **Roles**: entities and media are for owners and editors; schemas and
  taxonomies are owner-only, like the API. Editors cannot create terms from the
  entity form.

## Page editing and the shared editors

Every page-editor entity (the page type and every entity that has sections, except posts and persons) opens the
builder at `GET <admin>/entities/{id}/edit` ([Builder editor](#builder-editor-b3)). The v1 section form editor (B1 to
B9: `page_editor.go` handlers, `pagesections.go`, `pageedit.html`, `js/pageeditor.js`) is gone, and so are its
section-form save and the save-as-template buttons. `POST <admin>/entities/{id}/edit` is now only the builder's
no-JavaScript outline form: a classic section-form post carries no `doc`, is redirected and writes nothing. A
form-mode `POST /edit/render` is `415` (JSON only) and `POST /edit/preview` of a page is `404`.

* **No write on GET.** A page that only has `page_sections` opens on its **in-memory** conversion
  (`entity.LegacyPageDoc`); nothing is stored and no version is added. The first builder save persists the doc
  through the normal write path.
* **A stored `page_doc` that cannot be parsed** shows a recovery screen (what happened, a link to Versions to
  restore an earlier version, a link to the entity details form) instead of a form.
* **Kept.** `POST <admin>/entities/{id}/edit/render` (JSON node fragments) and `GET <admin>/builder/stylespec`
  ([CANVAS.md](CANVAS.md)), and `POST <admin>/entities/{id}/edit/preview`, which the blog editor still uses.
* **Rich-text editors.** `js/editors.js` (`@hm/editors`) is the loader that every screen with a `data-hm-editor`
  textarea gets through the markup hooks (`internal/admin/render.go`): it calls `enhanceEditors` from
  `js/editor/mount.js` and loads the Tiptap kit on demand. `js/editor/` is the shared kit (`kit.js`: `mountRichText`,
  `mountHtmlSection`, `mountProseRegion`; `extensions.js`, `entitylink.js`, `links.js`, `htmlblocks.js`,
  `htmlfields.js`/`fieldsview.js`, `prose.js`) and `js/canvas/` the canvas host (`host.js`, `protocol.js`, `layout.js`).
  The blog editor reuses `mountRichText` (see below), which takes `opts.extensions` and `opts.toolbar(specs)`. Every
  editor enhances a textarea and writes back to it (`input` events), so the no-JavaScript form is the same form.
* **Tests.** `go test ./internal/admin` (handlers, goldens, a11y checker, asset closure); `node --test
  scripts/admin-qa/unit` (including `editors-mount.test.mjs`); by-hand lists in [QA.md](QA.md).

## Builder editor (B3)

Every page opens the builder at `/edit` (the choice is in `handleEntityEditor`); a page without a doc opens on its
in-memory conversion. User-facing behaviour, saves and shortcuts are in [BUILDER.md](BUILDER.md#editor). The top bar carries the device switch, the Fit ▾ zoom menu and Preview; shortcuts live in the ⋯ menu; `/` opens a section popover at the selection and `A` the Insert tab.

Bindable props show a **Bind** button beside the control. It opens a "Bind to" select of the sources valid for that
prop (`loop.item.*` only inside a loop; the list is boot data from `builder.BindSources`, the server stays the
authority). Picking one is a single undo step and the field shows a chip with the source and an **Unbind** button; an
attribute source asks for its path. A loop's props use the generic controls (`datalist:schemas`, `datalist:terms`,
enums, numbers), and a loop without one gets **Add empty state**. Outline rows of bound nodes read "(bound)". The
no-JS outline has a source select per bindable prop (`n.<id>.b.<key>`, path in `n.<id>.bp.<key>`), decoded to
`setBind` ops by the same decoder.

Routes (all in the session and CSRF group; each answers 404 for an entity the builder does not own):

| Route | Purpose |
| --- | --- |
| `POST /entities/{id}/edit/render` with `Content-Type: application/json` | node fragments for a posted doc and ops ([CANVAS.md](CANVAS.md#json-doc-mode-the-builder)); form posts keep the B2 mode |
| `POST /entities/{id}/builder/stage` | `{doc}` -> `{url}` of the staged canvas page |
| `POST /entities/{id}/builder/component` | `mode=form` -> `{html}`; `mode=decode` -> `{content, errors, structural, html?}` through `decodeComponent`; `mode=text` (`path`, `index`, `expect`, `value`) -> `{content}` with one text node of the html field at `path` replaced, 409 `stale_text` when it no longer reads `expect` |
| `POST /entities/{id}/builder/save` | version-checked autosave, save and publish; an optional `seo` object (`title`, `description`, `canonical`, `og_image`, `og_title`, `og_description`, `no_index`) is written into the page's attributes by the same single update |
| `GET /entities/{id}/builder/seo` | the shared SEO panel (inputs, tabs, checks) for the SEO drawer; a bare fragment for an htmx-style request (`HX-Request` and `HX-Target` headers), pages only |
| `POST /entities/{id}/builder/analyze` | the panel's live checks for the posted draft (`doc` form field plus the `seo_*` fields): the draft is rendered through the preview and only its `<main>` is analysed; writes nothing |
| `POST /entities/{id}/builder/paste` | clipboard envelope -> `{nodes, missingBlocks}`: validated, sanitised, fresh ids; writes nothing |
| `GET /builder/stylespec` | the StyleSpec table (shared with B2) |
| `POST /entities/{id}/edit` | no-JS outline form (`_op`: `up down after into add del save publish`) |

Server files are `internal/admin/builder_{editor,render,component,save,outline,stylespec}.go`. The page ships a boot
block, `<script type="application/json" id="hm-builder-boot">` with `{doc, version, status, name, kinds, sections, urls}`
built by `json.Marshal` (data, so the CSP does not apply). The outline sits in `<noscript>`; `?outline=1` makes it the
page. The builder page opts out of the markup hooks, so it does not load `@hm/editors`.

First paint and lazy chunks. **`builder.html`'s modules block lists first-paint modules only; lazy modules are reached by
`import()`, never `modulepreload`.** The page loads `builder`, `builder/screen` and `canvas/host` with their static
closure. The section-form widgets (`repeater`, `content`, plus `editor/mount` and the Tiptap kit) load
when a component form is adopted (`builder/fields.js`) and are then started explicitly with `init(form)` (their
`init` is idempotent: it marks what it has bound). The Style tab body (`builder/style`) loads through `builder/lazy.js`
(`lazy()` memoises; browsers cache a failed module fetch, so the panel tells the user to reload) and is prefetched with `import()` when the browser
is idle; its busy text shows only after 150 ms. The helpers the shell needs at first paint (`BP_NAME`, `NAMES`, the
hide helpers) live in `builder/bp.js`. A core module must never import a lazy one statically: the
`editor_js_first_gzip` budget test fails if it does. New files go at most one directory deep (`js/builder/<name>.js`), a
deeper path is not served. Dynamic specifiers are literal strings, or the budget walk cannot see them.

JS modules (`web/admin/js/builder/`, imported as `@hm/builder/<name>`; one directory level, lowercase names):

| Module | Role |
| --- | --- |
| `screen` | entry: boot, wiring, top bar, selection |
| `store` | immutable doc tree, ops, inverse log, undo/redo (pure) |
| `bridge` | op -> canvas bridge messages and render ids (pure) |
| `sync` | render queue, stage, save, autosave, recovery |
| `navigator` | the ARIA tree: multi-select, inline rename, fold caret (first paint; `pickSelection` is pure) |
| `keymap` | key -> action table (first paint, pure) |
| `keys` | the shortcut sheet and its rows (a lazy chunk, prefetched when idle) |
| `inspector` | tabs and native props (first paint) |
| `fields` | component form fetch and decode post (a lazy chunk, prefetched when idle) |
| `style` | StyleSpec controls (a lazy chunk, loaded through `lazy`) |
| `controls`, `controlsui`, `boxmodel`, `presetsrc` | the Style tab's control model (unit probing from the table pattern, split/join of values, box-model rings, row state, palette; pure, node-tested), the row chrome (set-here dot, source label, reset), and the value a preset gives a key (lazy chunks, imported by `style`) |
| `presetpanel`, `designops` | the Style tab's Preset fieldset, and the preset and copy / paste op builders (lazy chunks; `design` keeps drift, the cascade and the clipboard at first paint) |
| `reusecore`, `reuse` | palette items for templates and blocks (first paint, pure); the save-as-template UI and the ref panel (a lazy chunk, loaded at start when the site has reuse) |
| `bp` | breakpoint names and hide helpers (first paint, pure) |
| `lazy` | memoised `import()` loader (a rejection clears the memo), idle prefetch |
| `palette` | the inline add panel |
| `drag` | drop-target maths and the pointer shield for drag and drop (a lazy chunk, imported by `screen` right after first paint; a handle press before it arrives is replayed) |
| `banners` | the save-conflict and unsaved-copy banners (a lazy chunk; `screen` falls back to a plain line) |
| `ctxmenu` | the element actions menu: `menuItems` availability model and `openMenu` popover (a lazy chunk) |
| `clipops` | multi-selection ops (wrap, delete, duplicate), the clipboard envelope, copy, cut and paste through the paste endpoint, select siblings (a lazy chunk; the first half is pure and node-tested) |
| `picker` | the "+" layout picker: `LAYOUTS` and `openPicker` (a lazy chunk) |
| `history` | the history panel: `historyRows` and `openHistory` (a lazy chunk) |
| `dom` | the `h()` element helper |

`js/editor/mount.js` holds `enhanceEditors` and the Tiptap kit loader, shared by the blog editor and `js/editors.js`. `canvas/host.js` gained `setSelectedNode`, `nodeRect`, `nodes` and
`onLayout`. The styles are `css/pages/builder.css`.

Budget: `TestBudgetBuilderScreenJS` measures `gzip -9` per file over the screen's first-party modules (Tiptap kit
included; vendored libraries excluded) as two metrics: `editor_js_first_gzip` (the static closure, the modulepreload
set; cap is the baseline + 2 KiB and never above 117 KiB) and `editor_js_total_gzip` (static + `import()`; cap
220 KiB). Baselines are in docs/BUILDER.md. Pure modules have
`node --test` suites in `scripts/admin-qa/unit/builder-*.test.mjs`.

### Inspector controls for widgets

The palette groups kinds by Layout, Content, Media, Interactive and Data and inserts structural kinds with their
seeded children as one undo step. The Content tab builds a control per prop from the schema hint: rich text (the
Tiptap kit), a media field (text input and the media picker button), a textarea for lines, code and plain long text,
a datalist for form slugs and menu locations. An image has an alt field with a "Decorative" checkbox and a warning
while neither is set. The Style tab shows enum keys as button groups (direction, wrap, justify, align, align-self),
grid columns, rows and span as presets 1 to 4 plus a bounded number input, a "Reset <name>" button where the node has its own
value at the active device, a set-here dot, a source label ("Local", "Preset <name>" or "Inherited from ..."), and a Visibility group with "Hide on"
Desktop, Tablet and Phone plus "Display". The groups are Layout, In its parent, Spacing, Size, Position, Typography,
Background, Border, Effects, Transform, Filter, Transition and Visibility. Each is a disclosure button with a set-here dot; the open state is kept in `localStorage["hm.builder.style.groups"]`. Lengths are a number, a unit select probed from the table pattern, and a slider; a colour key is a swatch opening a `popover` palette (Tab wraps inside it, Escape returns to the swatch) fed by `boot.design.palette`; Spacing is a linked box model. A slider or colour drag commits through one explicit `setStyle` session, so it is one undo step. Hidden nodes show a badge in the structure tree; the `h` key toggles
hide at the active device (under a wider hide it writes the element's natural `display` to show it).

### Design system (B5)

Theme has two more tabs (owner only): **Design system** (`<admin>/theme/design-system`: colours,
spacing, type scale and shadows, plus "Reset to defaults"; a notice shows when the active theme has not turned on
`builder.tokens`) and **Style presets** (`<admin>/theme/presets`: one section per preset with a grid of
style keys by Desktop, Tablet and Phone, add, and a delete confirmation). Both are plain forms, validated by the
`builder` package, and purge the page cache on save. `POST <admin>/builder/presets` (owner or editor, CSRF) creates a
preset from the editor. The editor boot JSON carries `design` (`tokens`, `presets`, `canCreate`) and `urls.presets`.

The Style tab gets a Preset panel (select, drift list with Reset, Detach to custom, Save as preset) and the
inspector header has Copy style and Paste style buttons (`aria-disabled` until something is copied). Shortcuts
`Ctrl/Cmd+Alt+C` and `Ctrl/Cmd+Alt+V` work from the structure tree and the page, never inside a text control. The tree
row text ends with the preset note. Code: `web/admin/js/builder/design.js` (pure helpers, node-tested).
See [BUILDER.md](BUILDER.md#design-system).

### Reuse (B6)

Theme tab **Templates** (was Section templates, `<admin>/theme/templates`) lists both kinds: "Layout"
templates saved from the builder and the older section templates with their section type. Tab **Layout parts**
(`<admin>/theme/parts`, owner only): one row per slot (header, footer, single, archive) with a select of the
site's parts of that slot ("None" uses the theme's own), **Create <slot> part** (opens the builder on a new part) and
**Edit**; slots the active theme does not support show "Your theme does not use this part". Saving purges the page
cache.

The builder Insert tab has groups **Templates** and **Blocks** (boot data, searched with the rest) and a foot with
**Save as template…**, **Save page as template…** and **Save as block…** (each opens a small name dialog, no browser dialogs). A selected `ref` shows the block name or "Missing block", **Edit block** (new tab), **Detach** and **Used on
N pages**; the Navigator row reads "Block: <name>". A block or part opens the same builder with **Save block** / **Save
part**, no autosave, no Publish, and (blocks) a "Used on N pages" disclosure. Routes (session, CSRF, owner or editor):
`POST <admin>/entities/drafts` (`type=block` or `type=theme_part&slot=...`), `POST <admin>/entities/{id}/builder/block`,
`POST <admin>/entities/{id}/builder/template`, `GET <admin>/builder/blocks[/{id}[/usage]]`,
`GET <admin>/builder/templates/{id}`. Code: `web/admin/js/builder/reuse.js` and `reuseops.js` (pure, node-tested).
See [BUILDER.md](BUILDER.md#reuse).

### Where an entry is used

An entry that other content points at shows a **Used in N places** card in the side column of the Details form and the blog editor. A use is a reference field of another entry, a menu item that links to the entry, or a theme settings field declared with `x-entity-schema`. Builder loop blocks are not indexed. Each row names the kind (Page, Menu or Theme), links to the user and marks drafts with a **Draft** badge. The card lists the first 5 and puts the rest behind **Show all N**. An unused entry shows no card.

* **Save confirmation.** Saving an entry that live pages show opens a dialog first. It lists the published pages that change, or "Every page" when a menu or a theme setting uses the entry, and adds a line when the save unpublishes it. Without JavaScript the form posts directly, and autosave never asks. The visual builder does not ask yet.
* **Delete and unpublish.** The confirmation for **Delete** and **Unpublish** starts with the same "Used in N places" sentence. Bulk actions say how many of the selected entries are used.
* **Live data only.** The index follows the stored content. **View site on a date** does not change it.
* **Upkeep.** Saves update the index in the same transaction. A daily job (`entry_refs_rebuild`) and `hatamoto refs rebuild` ([CLI.md](CLI.md#refs-rebuild)) rebuild it, for example after a bulk SQL change or an import.

### Branches

A branch holds edits away from the live site. It is a `kind = 'edit'` changeset with no expiry, linked from a row in `hatamoto_branches`, and [ADR 0023](adr/0023-branches.md) gives the reasons. The guide for editors is [Prepare changes on a branch](site/admin/branches.md).

* **Routes.** `GET <admin>/branches` lists the branches, `GET <admin>/branches/{id}` is the Branch page, `POST <admin>/branches` creates one and `POST <admin>/branches/switch` switches to a branch or back to Live. All of them need the permission `branch.use` (Owner and Editor), and no API key can hold it.
* **Session.** The chosen branch is stored in `hatamoto_sessions.branch_id`. `RequireSession` looks it up on every request. A branch that is no longer open, or a user who lost `branch.use`, clears the choice and the request goes on as Live.
* **Guard.** On a branch, GET, HEAD and OPTIONS pass. Any other request must match the allow-list in `branch_guard.go`, which covers the entry, term, menu, redirect and media alt-text saves, the four settings saves (`POST <admin>/settings/general/identity`, `<admin>/theme/colours`, `<admin>/theme/strings` and `<admin>/theme/themes/{name}/settings`) and the two branch routes. Everything else answers 409 "Switch to Live to change this.". New uploads go live.
* **Saves.** Each store is wrapped by a decorator that writes the item to the branch changeset instead of the live table, and reads show the saved item over the live one. The forms post the item version as `hm_branch_item`; the four settings forms post one token per key as `hm_branch_items` and save one `site_settings` or `theme_settings` item per key, so a field that nobody else touched never conflicts, and `hm_branch_reset` drops one item to put the field back to live. A second writer gets a 409 with the name of the person who saved first. A branch save never calls the review flow, the usage index or the live service writes.
* **Settings.** Saving the four settings screens on a branch needs the same permission as on Live (`settings.manage` or `theme.manage`, Owner only), so an Editor on a branch still gets 403. The allowed site keys are a fixed list in `siteconfig/branchkeys.go`, and a key outside it is refused when the item is staged and again when it is applied. The rest of Settings stays live-only.
* **Marks.** The lists of entries, terms, menus and redirects badge the rows that the open branch changes, adds or deletes.
* **View site.** `GET /-/branch?branch=<id>&next=/path` (same-site navigations only) sets the `hm_branch` cookie, and `branch=off` clears it. The cookie is signed with a key derived from the server secret and holds the branch, the user and an expiry 2 hours out. Every request that carries it checks the signature, a live admin session of the same user with `branch.use` (Owner and Editor) and an open branch. Any failure serves the live site without an error. A request without the cookie does only a substring check on the `Cookie` header.
* **Source.** A branch view renders through a content source that replaces the entity, term, menu, menu item and redirect tables with relations over the branch items, so the site code reads them as usual. Only the tables the branch has items for are replaced. Pages are never cached in this view. Site and theme settings are not part of it yet.
* **Preview link.** `POST <admin>/branches/{id}/preview-link` makes a preview site (see [Shared preview sites](SECURITY_MODEL.md#shared-preview-sites)) that shows the branch. It needs `preview_site.manage` and a user who owns the branch or has the Owner role. `Deps.BranchViewLink` builds the address behind **View site** in the strip; nil hides the button.
* **Conflicts.** No flag or count is stored. Each item records the content type fingerprint and the time it was first based on live (`schema_fp` and `based_at`, two nullable columns), and the Branch page compares the item with live on every open. The four badges are "Changed on live since {date}", "Deleted on live", "URL taken on live" and "Content type changed on live". `POST <admin>/branches/{id}/items/{item}/keep` re-bases the item on live as it is now, so the branch values replace the live ones. `POST <admin>/branches/{id}/items/{item}/take-live` drops the item. Both need the permission that saves the kind: `term.manage`, `menu.manage`, `redirect.manage`, `media.update`, `theme.manage`, the settings permission of the key's own screen, and `entity.publish` for entries. The forms post the item version as `token`, and a stale one answers 409. The audit actions are `branch.conflict_keep` and `branch.conflict_take_live`. The Conflicts column of `GET <admin>/branches` checks each open branch with 4 workers and a 500 ms budget, and shows "?" for a branch that fails or runs out of time.
* **Merge.** `POST <admin>/branches/{id}/merge` and `POST <admin>/branches/{id}/undo` need `branch.merge` (Owner only, no API key scope) and a fresh password confirmation (`RequireSudo`). Merge refuses while any item conflicts. It calls `changeset.Engine.PublishWhole`, which applies every item in one transaction and rolls back on the first failure, and then marks the branch `merged` with `merged_at` and `merged_by` in the same transaction. A second call on a merged branch changes nothing. The branch gets no history reason column: the label `Merged branch <name>` is in the `detail` of the `branch.merge` audit row, next to the kind counts and, after a review, `requested_by`. The history of each entry names the merging user as the actor.
* **Item check.** Merge, the final approval and undo run the caller's save check on every item inside the publish transaction, after the changeset lock: `entity.publish` for entries (`entity.delete` for a deleted one), `menu.manage`, `term.manage`, `redirect.manage`, `media.update`, `theme.manage` and the settings permission of the key's own screen. A refusal answers 403 and changes nothing. Keep branch on a deleted entry needs the delete permission too.
* **Review.** With the review switch on and an entry in the branch that needs a reviewer, merge answers 409 and the branch goes to review as one request: `POST <admin>/branches/{id}/review` sets the status `in_review` (a state of `hatamoto_branches` next to `open`, `merged` and `discarded`) and stores `review_requested_by`, `review_requested_at` and the stage chain of the entry items; menus, terms, redirects, media and settings are not reviewed on their own. `POST .../review/approve` records a stage decision and the last stage merges like Merge, with the approver as actor; `.../review/send-back` (comment required) and `.../review/withdraw` reopen the branch and clear stages and decisions. The requester cannot approve. A change to a branch object on live after the request makes approval answer 409 until the branch is sent back and settled. The branch flow never calls `PublishReviewed` or `reviewflow.Flow.Withdraw`. Reviewers find requests on the Branches list.
* **Undo.** Undo is allowed for 30 days after `merged_at` (`branch.UndoWindow`), once: it reverts the changeset with `Revert`, which keeps every object changed on live since the merge and reports their number, and sets `undone_at`. The Branch page counts them before the confirm. After 30 days it answers 409.
* **Discard.** `POST <admin>/branches/{id}/discard` is open to the branch owner and to `branch.merge`. It deletes the items, clears the review state and ends the preview links. The branch row and its audit entries stay. Merged and discarded branches are read-only and hidden in the list unless **Show merged and discarded** is ticked.
* **Caches.** After a merge or an undo that touched a kind other than entries, the server drops the rendered pages and queues a purge of every page, because entry events already reach the CDN on their own.
* **Audit.** `branch.merge`, `branch.undo`, `branch.discard`, `branch.review_request`, `branch.review_send_back` and `branch.review_withdraw` join `branch.create`, `branch.conflict_keep` and `branch.conflict_take_live`. Approval has no entry of its own: the stage decision is recorded with the changeset, and the merge writes `branch.merge`.
* **Cap.** A site has at most 20 active branches, open or in review. Creating a branch writes the audit entry `branch.create`; switching is not audited.

## Blog editor (v1-13)

`GET|POST <admin>/entities/{id}/edit` for the post types (`blog_editor.go`, `seo_panel.go`,
`js/blogeditor.js`). One form: inline title (`name`), body (`content` textarea, rich text
with JavaScript), and a sidebar: status and schedule, slug, featured image and excerpt,
categories and tags (owners can create a term inline), author, search and social (focus
keyword, SEO title and description, canonical, social image, noindex, include in
`/llms.txt`). Without JavaScript the textarea is the HTML body and every field saves.

* **What it owns.** `attributes.content`, `excerpt`, `featured_image`, the SEO keys of v1-11,
  `seo.focus_keyword` and `seo.include_in_llms_txt` (stored only when switched off). Every
  other attribute is kept as it is. Title and slug are entity fields. Status, schedule,
  terms and author go through the v1-11 helpers (`afterSave`, `resolveAuthor`).
* **Author.** The sidebar picker lists the people and the site organisation. Picking one
  sets `byline_person_id` (or `byline_org`); typing a new name makes a person that is not
  public and has no login (the same rule as a plain `attributes.author` text), and text equal
  to the site name credits the organisation. The post's old `author_id` is kept in step for
  rollback. A person never opens in the Page Builder: its edit link goes to the entity form,
  whatever is stored under `page_sections` or `page_doc`.
* **Buttons.** A draft has *Save draft* (`_op=save`, status from the select, so *Scheduled*
  plus a time schedules it) and *Publish* (`_op=publish`); a published post has *Update*.
  Saves are version-checked like the page editor: a stale form is 409 with the draft
  re-rendered at the current version, validation errors are 422 and keep the posted version.
* **Autosave.** `POST .../edit/autosave` (urlencoded, `X-CSRF-Token`) writes only name, body,
  excerpt and featured image of a **draft**, checked against `version`: 200
  `{ok, version}`, 409 `{conflict:true, version, error}` when somebody saved since, 409
  without `conflict` for a post that is no longer a draft (the browser says the changes are
  not saved and keeps the leave-page warning), 422 for a rejected value. A request that
  omits excerpt or featured image keeps the stored value; `slug_auto=1` (a hidden field
  until the slug is edited by hand) keeps the slug following the title. A run of one
  person's autosaves within 5 minutes keeps a single revision (summary "Autosaved in the
  blog editor"), so history holds checkpoints; Save, Publish and Update always add one, and
  the nightly prune drops autosave revisions before any explicit one. The browser
  (`editor/autosave.js`) is a true debounce: a save 3 s after the last keystroke, at least
  10 s between saves, at most 30 s of continuous typing without one; one request in flight
  and one follow-up for what was typed meanwhile. The form's `version` follows every
  response, and Save draft / Publish / Update wait for a save in flight. It retries with
  backoff and, on a conflict, waits for *Overwrite with my version* or *Reload*. Published
  and scheduled posts are never autosaved; unsaved work on a published or scheduled post is kept
  as a recovery copy on the server (`internal/recovery`), one per user and post, written by
  `POST /entities/{id}/edit/recovery` (the builder uses `/builder/recovery`; each has a
  `/discard` twin, so four POST routes in `recovery_handlers.go`). Drafts rely on autosave
  instead. The editor page carries the copy (`#hm-be-recovery`; the builder boot JSON's
  `recovery`), compared with the page after normalising the HTML (the sanitiser escapes
  quotes) and offered only when it really differs. A copy survives sign-out and follows the
  user to another device. It is deleted by that user's own save, publish or update, by
  Discard, after 30 days (a prune job), and by cascade when the post or user is deleted.
  Copies that older versions kept in `localStorage` (`hm:blog:` keys) are removed when the
  admin loads and are never restored. The SEO panel's refresh runs
  the checks only; the AI-crawler card and author/term lists load with the page.
* **Slash menu, bubble menu, shortcuts.** `editor/slash.js` (commands: text, headings 2-4,
  lists, quote, code block, table, library image, upload image, embed (a link from any
  provider in Settings > Embeds), divider, callout, FAQ block, html block, footnote, pull
  quote, gallery, audio, file), `editor/bubble.js` (bold, italic, link, inline code),
  Markdown input rules from StarterKit, `Ctrl/Cmd+S` (flush autosave), `K` (link), `Shift+F`
  (focus mode). They are Tiptap extensions passed in `opts.extensions`; the toolbar gets
  Callout, FAQ, Video and Upload through `opts.toolbar`; `opts.image` swaps in the captioned
  image (`<figure><img><figcaption>`, plain `<img>` without a caption).
* **Blocks and what the server keeps.** Callout `div.callout`, FAQ
  `div.faq > div.faq-item > h3.faq-q + div.faq-a`, embed `div.embed > iframe` and the html
  block `div.html-block` all survive the rich-text sanitiser (classes on div, an allowlisted
  iframe). Embeds take a link from any provider in Settings > Embeds and rewrite it to that
  provider's player address (`editor/embed.js`; the server's `iframeSrcAllowlist` is the
  authority). The html block's source is cleaned to the sanitiser's tag set and shown as
  source, never rendered in the admin.
* **Imported markup is kept.** `editor/keephtml.js` reads a stored body for `mountRichText` block by
  block and compares what the schema would write with the source. A block that loses nothing
  parses as usual (class and id are kept on paragraphs, headings and lists). A wrapper (div,
  figure, details, `h1`, ...) becomes a `RawContainer` whose text is edited in place, a table with
  a header group, classes or a caption keeps its own markup, and anything else is one `RawHtml` block or, inside
  a line, a `rawInline`. Read the value with the controller's `getHTML()`, never
  `editor.getHTML()`. Browser check: `scripts/admin-qa/editor-keeps-html.mjs`.
* **Long-form blocks.** The sanitiser also keeps: footnote markers `sup.hm-fn-ref >
  a#fnref-N` with the list `ol.hm-footnotes > li#fn-N` and back links `a.hm-fn-back`; pull
  quote `blockquote.hm-pullquote`; gallery `figure.hm-gallery.hm-gallery--2..4 > figure >
  img + figcaption`; audio `figure.hm-audio > audio[controls][src]`; file
  `p.hm-file > a + span`. Footnote numbers follow marker order, and deleting a marker
  renumbers the rest. Ids are kept only on `a` and `li`, and only in the form `fn-N` or
  `fnref-N`. The library accepts MP3, M4A, OGG and WAV audio (M4A is served as `video/mp4`,
  Ogg as `application/ogg`). Theme classes: see [THEMES.md](THEMES.md#long-form-block-classes).
* **Settings > Embeds.** Owner only. Each provider has a name, a link pattern, a player
  address and an On switch. The link pattern and player address take placeholders such as
  `{id}`. The player must be https, on its own host, with a path. A default list of
  providers ships and can be switched off or edited. `HATAMOTO_EMBED_HOSTS` adds hosts on
  top of the enabled providers.
* **Images.** Paste or drop an image: `editor/upload.js` posts it to
  `<admin>/media/upload?json=1` (the media service; the CSRF token in the header; the
  answer is `{files:[{id,url,name}], errors}`), shows a progress bar in the text, inserts
  the image and focuses its description field. Alt text and caption are inputs under the
  picture.
* **Paste clean-up.** `editor/paste.js` (`transformPastedHTML`): Google Docs wrapper and
  style-based bold/italic/underline/strike, Word `Mso` list paragraphs to real lists,
  comments, `o:*` tags, classes, styles and ids removed, `h1` to `h2`, only the sanitiser's
  tags and URL schemes kept. A convenience: the server sanitiser still runs on every save.
* **Search and answer panel.** `seo_panel.go` is pure: search-result preview with title (50 to 60)
  and description (120 to 160) checks; focus keyword in title, first paragraph, description,
  slug, a subheading and its density; heading order, image descriptions, internal and
  external links, length, readability; answer checks (question headings, short direct
  answers under them, a short opening summary, FAQ block, `llms.txt` inclusion); and the
  JSON-LD the public page will emit, built by `entity.GenerateJSONLDWithFAQ`. The panel is
  server-rendered on load and refreshed by htmx (`POST .../edit/analyze`, 1.5 s after the
  last input, answers the `hm/seopanel-fragment`, the shared SEO panel also used by the entity form). FAQ blocks reach the public page as
  `FAQPage` (`entity.ExtractFAQItems`, used by `public_pages_loader.go`). Once published, the
  *AI crawlers* card reads `agents.EntityActivity` (`ContentDeps.Crawlers`).
* **Preview.** `POST .../edit/preview` with `X-HM-Stage: 1` stages the posted draft under a frame
  ticket and answers `{url}`; the iframe (`sandbox="allow-scripts"`, never
  `allow-same-origin`) loads it at 1100 px or 390 px. The URL carries a one-time ticket valid
  60 seconds, bound to the signed-in session and to the entity (`frameticket.go`); a request
  without one, with a reused or expired one, or from another session gets the admin 404. Tickets are stored in the database (`hatamoto_frame_tickets`, 60 seconds, deleted on first use), so any replica can serve the frame. Without JavaScript the button posts the
  form and the server answers the rendered page (`formtarget=_blank`).
* **Tests.** `go test ./internal/admin` (render goldens `blogedit`, saves, conflicts, publish,
  schedule, autosave, panel checks, preview, JSON upload), `go test -tags integration
  ./internal/admin -run BlogEditor` (write, autosave, schedule, publish, update and restore on
  Postgres). The slash menu, paste clean-up, autosave, blocks and upload scripts are checked
  by hand: `docs/QA.md` "Blog editor".

## Preview site comments

A preview site can take comments from the people who hold its link. The pieces:

* The share dialog and the top-bar popover have an **Allow comments** switch, on by default. It is stored as `allow_comments` on `hatamoto_preview_sites`. When it is on, the preview bar shows a **Comment** button and loads `/-/preview/pin.js`. Under an as-of cookie the bar is not drawn, so neither appears.
* `<admin>/preview-sites/{id}/comments` lists the pins of one site, behind `preview_site.manage` (Owner and Editor). A segmented control switches between Open (the default) and Resolved, with counts. Each row has **Open at pin** and **Resolve** (**Reopen** on the Resolved tab). The list is reached from the **Comments** action on a row of **Preview sites**. Resolve and Reopen write the audit actions `preview_pin.resolve` and `preview_pin.reopen`.
* **Open at pin** is `GET /-/preview/open?pin=<id>`. It needs a signed-in user with `preview_site.manage` and a top-level navigation. It sets the same `hm_preview` cookie the link sets and redirects to the pin's page with `#hm-pin=<id>`. Anyone else gets 404, and a site that has ended gets 410.
* The creator gets one mail per hour at most. The first pin with `last_notified_at` empty or older than an hour mails at once and stamps the site. Later pins set `notify_pending`, and the hourly job `preview_pin_digest` sends one digest and clears it. A site whose creator is gone, or an install without mail, sends nothing.
* Pins sit in `hatamoto_preview_pins` and are deleted by cascade with the site row. They are not public comments and use none of the comment tables.

Code: `internal/previewpin` (store and notify claims), `internal/server/preview_pin_*.go` (routes and the embedded layer `preview_pin.js`), `internal/admin/preview_pins.go`.

## Review

With review on, a change to published content waits for a reviewer instead of going live. The behaviour is the same on every admin screen; the REST, MCP and CLI side is in the API docs.

* **Switch.** Settings > Publishing > Entity models > Review (`<admin>/settings/review`, owners). One switch, off by default. With it off nothing on this page applies and every screen behaves as before.
* **Who waits.** Authors, Editors and Contributors. Owners and Reviewers publish directly. A compiled-in review policy may change this ([ADR 0011](adr/0011-review-policy.md)). Blocks and theme parts are not reviewed. A Contributor's publish with review off stays unavailable: the disabled button gives its reason.
* **Sending.** In the classic entity form, the blog editor and the builder, the publish action reads "Send for review" for someone who waits. The change is staged; the live entry and the public page stay as they are. The editor shows "Waiting for review since 10:42. Your change goes live when approved." until a decision. A scheduled publish by such a person is staged the same way. One change waits per entry: the same person sending again replaces it; another person's change to that entry is refused while one waits.
* **Queue.** Review in the sidebar (owners, editors and reviewers; the marker is the number waiting) opens `<admin>/review`: entry, requester, waiting since. A row opens `<admin>/review/{id}`, which shows what would change (field, live now, after approval) and a Preview button (`<admin>/review/{id}/preview`). A change with several stages, or a renamed stage, shows "Stage n of m: Name" under the entry, and the change page says which group it waits for. With a compiled-in group resolver, only members of the stage's group who also hold the decide right see and decide that stage.
* **Deciding.** "Approve and publish" publishes through the changeset engine. "Send back" needs a comment; the requester sees it in the editor and can send a new version, which replaces the old one. Nobody decides their own change, whatever their role. Only holders of `entity.review.decide` can decide: the routes check it on the server, not only in the template. The requester can withdraw a waiting change; a reviewer can discard it.
* **Stale changes.** If the live entry changed after the request, approving refuses with a message and nothing is written; the requester sends the change again from the current version.
* **Mail and audit.** The requester gets a "Review decision" mail on approve and send back (visible in the email log). The audit log labels the steps: change sent for review, decision, published, discarded, and the review setting.

### Suggested edits

A plugin run can suggest edits to entries the plugin does not own. They show on the review screen of the run's changeset, in a "Suggested edits" card: the entry, the plugin, and for each field the current and the suggested value, with an Accept or Decline choice. The usual save button records the choices, and publishing needs every suggestion decided. Accepting changes only the fields shown, over the entry as it is now, and the entry stays owned by whoever owned it. Declining leaves it untouched. Automatic updates never publish a suggested edit, so a run that suggests always waits here.

## Security model

* **JSON API origin**: the session-authenticated JSON API is same-origin only
  (no CORS headers, `OPTIONS` is not answered). Use API keys from servers;
  browser JavaScript on another origin cannot call it. The one exception is the
  public delivery API (form token, form submit and page-view track): it answers
  `Origin: null` (a sandboxed page) with `Access-Control-Allow-Origin: null`,
  never with credentials, and never any other origin.
* **Session**: the session cookie, `__Host-s` (`s` when `ADMIN_COOKIE_SECURE` is off; formerly `hatamoto_session`) (HttpOnly, SameSite=Strict) and the
  session store the JSON API uses; independent of `ENABLE_COOKIE_AUTH`. 30 days
  absolute, 7 days idle: an idle session is revoked, not just refused. The Go
  admin never rotates a session (parallel htmx requests would race). `Secure`
  is on when the connection is TLS, when a trusted proxy says so with
  `X-Forwarded-Proto: https`, or when `ADMIN_COOKIE_SECURE` (default on in
  production) asks for it: the setting is a minimum, never switched off by a
  missing header. Signing in revokes the session the browser presented.
* **Trusted proxies**: `X-Forwarded-*` is believed only from
  `HATAMOTO_TRUSTED_PROXIES` (comma-separated CIDRs; default loopback only;
  Docker deployments set the bridge gateway). From anyone else it is just a client-chosen string.
* **Emailed links** (password reset, invitation) use only the configured site
  address (`PUBLIC_BASE_URL`, else Settings > General), never request headers.
  Without one nothing is emailed: the owner sees a banner asking for the address
  and the one-time link on screen, and the server logs why.
* **CSRF**: a token bound to the session (the admin sets no CSRF cookie; a pre-session `hm_pre` cookie covers the
  sign-in forms). A form carries
  `_csrf` (partial `hm/csrf`); htmx requests send `X-CSRF-Token` from
  `<meta name="csrf-token">`. Cross-site `Origin` / `Sec-Fetch-Site` is refused.
* **CSP**, on every Go admin response, replacing the global one: no
  `unsafe-inline`, nonce on every inline `<script>`/`<style>`,
  `frame-ancestors 'self'`. So: no `style=""`, no `onclick=`, no `hx-on:*`, no
  `hx-vals='js:'`, `allowEval:false`. The a11y checker fails the build on them.
* Login failures read the same for a wrong password, an unknown address and a
  locked account; `next` is a path under `<admin>` only. Reset and invite tokens
  are single use, stored hashed, sent in the query string with
  `Referrer-Policy: no-referrer` and never logged.
* First run: `<admin>/setup` needs the setup code from the server log (or
  `HATAMOTO_SETUP_CODE`), and the owner is created under an advisory lock.

## Navigation and htmx conventions

1. **Real page loads.** Links and forms are ordinary navigation. The admin does not use
   `hx-boost` or `hx-history` anywhere, nor any attribute htmx 4 removes (`hx-vars`,
   `hx-params`, `hx-prompt`, `hx-ext`, `hx-inherit`, `hx-disinherit`, `hx-request`);
   `TestNoHxBoost` fails on any of them. Every mutation is a real
   `<form method="post">`, answered with 303 and a flash, or 422 and the re-rendered page,
   so the whole admin works without JS and with CSRF and cookies the simple way.
2. **Cross-document View Transitions.** `partials/sidebar.css` opts in with
   `@view-transition { navigation: auto; }`. The sidebar and the Settings subnav carry a
   `view-transition-name`, so only the main area animates (120 ms); `prefers-reduced-motion`
   turns it off. It is CSS only: no script, no CSP change.
3. **Speculation Rules.** Shell pages (not the sign-in and setup pages) carry an inline
   `<script type="speculationrules" nonce>` built in Go (`speculation.go`) that prerenders
   same-site `<admin>/*` links on hover (`eagerness: moderate`). It excludes logout, theme,
   assets, login and setup, previews, plugin `settings`, `ui` and `bridge`, every `.../delete` and
   `export.csv` URL. The tag uses the request nonce like the import map, so `script-src` is
   unchanged. Admin HTML stays `Cache-Control: no-store`: that blocks the back/forward cache
   (back re-fetches the page; the browser still restores scroll) but not prerender.
4. **htmx is for in-page updates only**: the entities filter form, media upload, the parent
   search, SEO analysis in the blog editor, schema field reordering and the import progress
   poll. Each long-running request names an `hx-indicator` element (`.hm-indicator`, shown
   while the request runs; htmx's own indicator CSS is off because of the CSP). A template
   test fails on an `hx-get` or `hx-post` without one unless it is on its allow-list.
5. **Fragments.** `IsHTMX(r)`; `Render` returns the whole document normally and only the
   `main` block for a fragment request: htmx 2 sends an `HX-Target`, htmx 4 sends
   `HX-Request-Type: partial`. A htmx 4 full request (`HX-Request-Type: full`) gets the whole
   page. Responses carry `Vary: Cookie, HX-Request, HX-Target, HX-Request-Type`.
6. Validation errors re-render in place with **422** (`admin.js` makes htmx swap
   it). Other failures: an error page, or for fragment requests an
   `HX-Trigger` toast plus `HX-Reswap: none`.
7. Success: 303 for plain requests, `HX-Redirect` for htmx (`admin.Redirect`).
   Messages across a redirect use the signed `hm_flash` cookie (`SetFlash`) and
   render as an inline `role=status` banner, which `components.js` turns into an
   auto-dismissing toast (errors stay until closed); without JS the banner stays.
   Toasts from htmx use `HX-Trigger: {"hm:toast": {...}}` (`admin.Toast`).
8. Tables keep their state in the URL (`?q&sort&dir&page`); a table is
   `hx-target`/`hx-select` on its own id, and the filter form is a real GET form that
   works without JS. htmx 4 stops inheriting attributes, so every htmx attribute sits on the element
   that makes the request, never on a wrapper. A designcheck test enforces this for
   `hx-target`, `hx-indicator` and `hx-include`: it fails on a template tag that carries one
   without a request verb, or on a requester that would have inherited one. A dialog Close button that only closes uses
   `command="close" commandfor="<dialog id>"` instead of a click listener (Esc closes
   everywhere; there is no JS fallback).
9. Destructive actions never fire on one click and never use `hx-confirm`: a
   table `ui.Action` with `Confirm` is a link to a confirmation page (the no-JS
   path) that `components.js` upgrades to the native `<dialog>` `#hm-confirm`.
10. Pages that show a secret once (API key, invite link, reset link) are
    `no-store` and the secret is never in a later response. A new API key is
    shown by POST, 303, GET: the secret waits two minutes in memory for that one
    GET, so reloading the page cannot mint or rotate another key.
11. **Per-page modules.** `admin.js` is the core only: htmx CSRF and config, the theme and
    sign-out submit hooks, and `components`. A page that needs more declares it,
    `{{define "modules"}}@hm/menutree{{end}}`, and `layouts/head` emits a
    `<script type="module">` (with SRI) and a preload for each. A plain list page loads no
    editor code. An unknown module name is a render error. Module boot code runs on
    `DOMContentLoaded` (or at once when the document is already loaded) and again on
    `htmx:afterSettle`.

## Components

Partials are `{{define "hm/<name>"}}` files in `web/admin/partials`, called with a
dict (`{{template "hm/field" dict "ID" "email" ...}}`) or a typed struct from
`admin/ui`. Main partials: `button card-start/-end card-foot field select dialog-start/-end
callout-start/-end flash empty stat steps table tabs badge searchselect parentselect`
(the rest are in the directory). `hm/select` wraps a native select that `@hm/select`
upgrades; the native element stays the source of truth. `hm/callout` is a standing notice, `hm/flash`
with `Inline` an action result, toasts are transient (rules in `ADMIN_UI_RULES.md`). One CSS file per partial in `web/admin/css/partials`, class prefix
`hm-`. Extra attributes go through `attrs`, a whitelist (`hx-*` minus inline
code, `data-*`, `aria-*`, `form*`, a few plain ones): anything else is a render
error. `hm/button` with `IconOnly` requires `AriaLabel`; `hm/field` requires `ID`
and `Name`. Each partial state has a golden in `internal/admin/testdata/golden`
(`go test ./internal/admin -update` to refresh).

To add a screen: a page template in `web/admin/pages/<area>/<name>.html`
(`{{template "layouts/shell" .}}` plus `{{define "main"}}`), a handler that builds
a view with `a.NewView` and renders with `a.Render`, route registration in a
`mountXxx` that `mountScreens` calls, a line in
`internal/server/testdata/admin_routes.golden`, and an a11y test (the guard
`TestEveryPageTemplateIsExercised` fails for a page without one).

## Design tokens (the plugin contract)

`<admin>/assets/tokens.css` serves `web/admin/css/tokens.css` alone, with CORS and
a short cache, so a plugin page can `<link>` it and inherit light and dark.
Names are a contract (`TestTokensContract`): add freely, never rename.

* Neutrals `--color-shiro --color-paper --color-kasumi --color-kinu
  --color-nezumi --color-hai --color-sumi-soft --color-sumi`; accent and status
  `--color-accent(-soft) --color-success|warning|danger(-soft) --admin-accent`;
  `--border-control` (a 3:1 border for checkboxes and switches, unlike the hairline `--color-nezumi`); `--border-field` (the soft
  resting border of text inputs, selects and textareas; hover uses `--color-hai`
  and focus the accent ring, both keep 3:1); `--segment-ring` and `--segment-bevel`
  (the selected segment's ring and bottom bevel, lifted in dark);
  `--btn-edge-primary` and `--btn-edge-danger` (the darker bottom edge of the ink
  and danger buttons, themed); `--space-px` (1px, so a 1px border can be offset
  in padding).
* Radii `--radius-sm|md|lg|xl|full` (6, 8, 12, 24 px and a pill) and
  `--radius-nav`, a kept alias of `--radius-md`; sizes `--control-h
  --control-h-sm --control-h-xs --sidebar-w --content-max --page-pad-x|y` (kept for plugins); spacing `--space-1..8` plus the
  half steps `--space-0-5|1-5|2-5`; stacking `--z-raised|sticky|header|popup|tooltip|
  skip|toast|shield`; type `--text-xs..2xl` plus `--text-title` (18 px) and
  `--text-metric` (28 px); fonts `--font-ui --font-mono --font-serif`.
* Elevation `--shadow-1|2|3`, with their own dark values (a 1px light ring plus a
  deeper drop); chart palette `--chart-1..6` (light and dark) with `--chart-bar-soft`
  and `--chart-stack-*`. Partial CSS uses these tokens, not literals.
* Aliases for the design handoff vocabulary: `--bg --surface --text --text-muted
  --border`. Dark values apply under `:root[data-admin-theme="dark"]`, set from
  the `hm_theme` cookie on `<html>` (no flash, no inline script).
* Density: the `hm_density=compact` cookie sets `data-admin-density="compact"` on
  `<html>`, and the compact values live in `tokens.css`. Plugin UIs are sandboxed
  iframes, so they do not follow it yet and stay at Comfortable sizes.

Values are the live admin's, so the Go admin looks like the one it replaces; the
handoff's dimensions and rules (36 px controls, 232 px sidebar, one primary
action) are adopted. `go test ./internal/admin/a11y` checks WCAG contrast of the
declared pairs in both themes.

## Assets and vendoring

`make vendor` (network, Go only) refreshes `web/assets`; `make vendor-verify`
(offline, part of `make check`) proves the committed bytes match `vendor.json`.
URLs must be pinned to `@x.y.z`; changed upstream bytes fail unless `--update`.
Tiptap is a crawled, deduplicated ES module graph (`backend/tools/vendor/README.md`
has the spike outcome). The import map maps `@tiptap/*` and `@hm/<name>` (the
fingerprinted `web/admin/js/*.js`). Dev loop: `HATAMOTO_ADMIN_DIR=backend/web/admin`
reloads templates, CSS and JS per request.

## Site and growth screens (v1-14)

Their services reach the admin through one struct, `Deps.Growth` (`growth.go`), whose
interfaces are filled by `server/admin_growth_mount.go`; a nil member answers a 503 page.

* **Editors that are plain forms.** The menu tree posts every row as
  `i.N.*` fields plus an `_op` button (`up.N`, `down.N`, `indent.N`, `outdent.N`,
  `remove.N`, `dup.N`, `moveto.N`, `add`, `save`). The server applies the edit and re-renders
  (200, not saved); `save` validates and stores. Structural buttons carry `formnovalidate`,
  so an unfinished row can still be moved. The form designer is not one of these: it needs
  JavaScript and has no plain-form fallback (the Settings and Share tabs are plain forms).
* **Menu editor (JavaScript on).** Without JavaScript the page is the plain form above. With
  it, `menutree.js` applies the same buttons in the page, with the pure operations of
  `menulogic.js` (which a shared parity fixture keeps equal to the server's `applyMenuOp`),
  so the tree and a no-JS save agree. SortableJS is no longer used for menus.
  * **Layout.** From a wide screen the editor is two columns: the tree on one side, the
    inspector and the live preview on the other. Rows are compact: a kind icon, the label
    and chips for what the item links to, its badge and its problems (a generic chip such
    as "without a link" or "to fix" opens the inspector on the item). Depth shows as guide
    lines, and the row actions appear on hover, on focus and on the selected row. The save
    bar stays on one line from 80rem (1280 px); between 80rem and 90rem the words of the
    save state give way to its dot.
  * **Add popover** (`menuadd.js`, module `@hm/menuadd`): the Add button opens a popover to
    tick one or more pages, type an address, add a heading or add the archive. The rows join
    the tree in the page as one undo step, from a blank item the server renders into a
    template, and the server still checks the saved tree. Without JavaScript the button
    stays hidden and the select with Add item keeps working.
  * **Undo and redo** keep a stack of structure steps (move, indent, outdent, duplicate,
    move to, remove, drag). Ctrl or Cmd+Z undoes, with Shift redoes; the save bar Undo
    steps back through all of them. Text typed in a field is not rolled back. Discard
    reloads the page from the saved menu.
  * **Pointer drag** (`menudrag.js`, mouse, pen and touch): press the grip, move; the
    pointer height picks the gap and its sideways travel the level, and a drop line labelled
    "inside X" or "top level" shows where the item and its sub-items land. Escape or a
    cancelled pointer leaves the tree alone. The grip has `touch-action: none`, so a plain
    scroll elsewhere still scrolls.
  * **Keyboard** (`menukeys.js`): each row is one tab stop; Up, Down, Home and End move
    between rows; Alt+Up or Down moves the item with its sub-items, Alt+Right indents,
    Alt+Left outdents; Enter or F2 renames; Delete removes; Ctrl or Cmd+D duplicates;
    Alt+N adds an item; Ctrl or Cmd+S saves; Left and Right collapse and expand a parent;
    `?` opens the shortcut list.
  * **Selection, filter, collapse.** Click selects a row; Ctrl, Cmd or Shift+click selects
    several (Shift takes a range). The filter box and the collapse buttons only change what
    is shown, never the tree; a match keeps its parents visible.
  * **Inspector** (`menuinspector.js`): a side panel that edits the selected item through
    the item's own form fields, so a save posts exactly what a no-JS save posts. With one
    item it shows the label, what it links to (page, address, archive or no link), open in
    a new tab, style, colour, badge, icon, where it shows, CSS classes (typed, or picked as
    chips from the classes the theme declares, checked as the server checks them), an
    Advanced group (HTML id, title, accessible name, link relations) and an Output line
    with the link as the site would write it.
    Style is picked from tiles (`hm/segmented`, radio mode) and colour from swatches
    (`hm/swatches`, a radio group of dots drawn in the theme's colours). When the server
    refuses a save, its text for the selected item shows in the inspector as well as on the
    row. With several items selected it shows the
    count and acts on all of them (indent, outdent, remove, and the shared fields).
  * **Live preview** (`menupreview.js`): the editor form is posted to
    `POST <admin>/theme/menus/preview` with a same-origin iframe as its target. The server
    renders the menu as the active theme draws it, for the tree as it is now, saved or not,
    and stores nothing. The frame carries `sandbox="allow-same-origin"` (no scripts), so
    the editor page can read it: it sets the light or dark scheme on the frame and turns a
    click on a link into a selection of the matching row. When page rendering is off the
    route answers 503 and the preview card stays hidden.
  * **Without JavaScript** the editor is the plain form described above: the single column
    of rows with their fields open, the select and Add item button, and the server's
    errors beside each field. Every addition for the script is hidden or inside a
    `<template>` until `menutree.js` runs.
* **Menus** save through `menu.ReplaceMenu`, one transaction: all items or none.
* **`hm/searchselect`** is the minimal combobox behind menu items, linking rules and the
  homepage (`<admin>/pick/*` returns JSON). Typed text without JS is resolved on save by
  exact name or slug. v1-11's entity and media pickers replace it.
* **Dashboards.** One builder per view feeds the page's server-rendered tables and the JSON under
  `data/*.json` that the SVG charts (`js/aia/*`, entry `@hm/aia`) draw from, so a chart cannot disagree
  with its table. The chart stays blank without JS and the table does not. With `compare=1` the JSON adds a
  `previous` series for the preceding period of the same length. The range is `?from&to` (UTC, at most
  366 days, default 30). There is no charting library: Chart.js is no longer shipped.
* **CSV export** streams a page of 500 submissions at a time, with a BOM, and prefixes cells
  that start with `= + - @` so a spreadsheet does not run them.
* **Destructive actions** (menu, form, redirect, rule, section deletes and every bulk
  delete) go through the confirmation page; a bulk delete posts twice (`confirm=1`).

## WordPress import (v1-22b)

`Deps.Import` is `importjob.Manager`: scan and import are background jobs on the server process, their state in
`hatamoto_import_runs`. A page that shows a running job carries `View.Refresh` (a `<noscript>` meta refresh in
`layouts/shell`) and polls itself with htmx (`hx-get ...?poll=<state>`, `hx-select` on its own id); a poll that
finds the run in another state answers `HX-Redirect`, so the page moves on by itself. `limitImportBody` caps an
import form's body before the CSRF check reads it. The Options step is multipart: it carries an optional SEO plugin settings file (1 MiB cap, parsed in memory, never stored) or the same settings pasted as text (`seo_text`, for Yoast's text export; a file and a paste together are refused, a refused paste is sent back on its box), and an optional Redirection, Rank Math or Yoast Premium redirects export (.json or .csv) or Rank Math's .htaccess export (1 MiB cap, first 5000 rules, same handling) whose rules become redirects. A disclosure under each field lists where each plugin keeps the export (`seoExports`, `redirectExports` in `import.go`), and the detected plugin's menu path is named next to "Detected plugin", plus a switch (on by default) that checks broken internal links on the old site. The switch's help names the host it asks (the scanned site's address, `importOptionsData.ProbeHost`) and says the check is off when the scan found no usable address. The private-host override is not reachable from here.

## Packages and themes (v1-18)

Services reach the admin through `Deps.Growth.Packages` (`PackageAdmin`, `packages.go`), filled by
`server/admin_packages.go` over `internal/packages`; a nil member answers a 503 page.

* **Install flow.** A plugin goes fetch/upload, then a **permission prompt** page (the package is
  held in memory for ten minutes, per user, at most eight at a time), then confirm with the ticked
  permissions. Themes install straight away and stay inactive. Refusals the owner should read
  (`*admin.Refusal`: bad signature, untrusted signer, unsigned while not allowed, a theme that does
  not render) come back as a 422 page with the reason.
* **Activation** is a GET confirmation page listing missing section types, then a POST. Uninstalling
  a plugin is a page with the keep-or-delete-data choice; a theme uses the generic confirm page.
* **Uploads** are multipart posts, so the CSRF token travels in the `X-CSRF-Token` header or as the form's first `_csrf` field (the admin never parses a whole multipart body before the session check, and never reads the token from the query string).
* **Unsigned opt-in** lives on the Package security page (`<admin>/plugins/security`, owner only),
  reached from the Plugins page header menu. The form (`POST <admin>/plugins/unsigned`) has four gates,
  all checked on the server in this order: the acknowledgement, the site address typed exactly, a
  duration (1 hour, 24 hours, until turned off) and the owner's password (an owner without a password
  is told to set one first). The cheap gates run before the password so a wrong address never costs a
  password attempt. While the opt-in is on, a banner on the Plugins page says so and when it ends,
  with a one-click "Turn off now" (`POST <admin>/plugins/unsigned/off`, no other gate). A timed
  allowance is evaluated when it is read, so it lapses without a job. Turning it on or off is audited.
* **Developer packages** are plugins and themes published by registered developers, listed in a
  separate developer index (`HATAMOTO_DEVELOPER_REGISTRY_URL`; `off` removes it). Hatamoto checks who
  signed them but does not review their code. The Package security page has a "Developer packages" row
  with an On/Off badge. "Allow developer packages…" opens `<admin>/plugins/security/developer`
  (owner only), whose form (`POST <admin>/plugins/developer`) has these gates, checked on the server in
  this order: the acknowledgement, the site address typed exactly and the owner's password. There is
  no duration. While it is on, a notice on the Plugins and Theme pages says so, with a one-click "Turn
  off" (`POST <admin>/plugins/developer/off`, no other gate); packages already installed keep running.
  Browse lists developer entries with a "Developer" badge and the words "Not reviewed by Hatamoto", and
  the tier filter has a Developer choice. While the switch is off, installing a developer package is
  disabled. A developer package the developer index revokes is disabled, not deleted, and shows
  "Disabled: revoked by the registry" with the reason when there is one. The public plugin and theme
  directories show developer entries too (see `docs/site/themes/sections.md`).
* **Plugins subnav.** Every `<admin>/plugins*` page sits in a secondary sidebar built like the Settings
  one (`plugins_nav.go`, `partials/pluginsnav.html`): "All plugins", then one entry per installed plugin
  (linking straight to the plugin's first tab, `/app` or `/settings`), read from the plugin registry so a new install adds an entry.
  A plugin that is off or uninstalling is muted with an "Off" marker; a failed or blocked one with
  "Failed". At 640px and below it is a horizontal scroller of links. The route `<admin>/plugins/go?plugin=<name>` stays for old links (a GET, 303 to that plugin; an empty value is the list, an unknown name
  lands on the role's home), so a plugin named `go` has no bare `<admin>/plugins/go` shortcut; its `/go/settings` still works. An editor sees only the plugins whose UI admits editors, and no "All plugins".
* **Plugin list.** `<admin>/plugins` (owner) is one line per plugin: name, description, status badge
  (Active, Disabled, Failed, Blocked, Uninstalling) and a "Settings" link. The header has Browse
  plugins and Upload, and a menu with "Check for updates" and "Package security"; an
  unsigned-packages banner and the update strip sit above the list when they apply.
* **Browse.** `<admin>/plugins/browse` shows the registry as cards with search, facets and paging;
  `<admin>/plugins/<name>/about` is the detail page, shown in a side panel when script is on.
* **Plugin pages.** The owner gets the header (status, "Update to X", Turn on/off) and link tabs. A
  plugin with an admin UI has its own screen as the first tab, `<admin>/plugins/{name}/app`, labelled
  `ui.title` (the plugin name when empty): an `<iframe sandbox="allow-scripts">`, full width, whose
  height follows the page through the `bridge.js` height message (clamped 320-20000 px);
  `pluginframe.js` relays `postMessage` to `POST <admin>/plugins/{name}/bridge`. The **Settings** tab
  (`<admin>/plugins/{name}/settings`) holds only the settings form. The **Permissions** tab
  (`<admin>/plugins/{name}/permissions`) holds the grants, hosts, routes, cron, cookies, functions, the
  signature and Uninstall. An editor in `ui.roles` is sent from `/settings` to `/app` and sees just the
  frame. `<admin>/plugins/{name}` redirects (302) to `/app` when the user may open the screen, else to
  `/settings`; the old `<admin>/plugins/{name}/ui` redirects (302) the same way. The sidebar and the
  plugins subnav link to that same first tab. The sandboxed document is served
  outside `<admin>` (`/plugin-ui/{plugin}/{file}`) with its own strict CSP; see PLUGIN_API.md "Admin page".
  The document URL carries a one-time ticket (`?t=`, 60 seconds, bound to the session and the
  file) minted when the page renders (stored in the database, `hatamoto_frame_tickets`, 60 seconds, deleted on first use, so any replica can serve the frame); scripts, styles and images stay public. A page that
  navigates itself or reloads in its frame is blanked and shows the "Plugin page disconnected" notice.
* **Theme preview** is `GET <admin>/preview/theme/{name}` (owner or editor), which redirects to the
  public site with a signed token; see THEMES.md.

## Overview and Audit log

`GET <admin>` is the Overview: one column with an **Inbox** and, for owners, a **Health** tab (`?view=health`).
The Inbox lists only what needs the signed-in user, in two groups: "Needs a decision" and "When you have a
minute". Items come from the health checks that are not OK (they clear themselves when the check passes),
drafts untouched for 14 days, new form submissions, comments waiting for moderation, missing pages with at
least 100 hits (all-time hits of pages seen in the last 7 days), the launch checklist and the page protection prompt. A garden picture shows
one plant per item; a ticked item flowers. With nothing pending the page shows "Nothing to tend". Editors see
only the items they may act on and have no Health tab. The Health tab lists the health checks in groups
(with a **Media storage** row, "Object storage, reachable" or "Object storage: bucket unreachable", only when
`MEDIA_STORAGE=s3`; it never shows the endpoint or credentials), and a failing value links to the fix. Stats
and activity are in Analytics, which the page footer links to. Layout rules are in `ADMIN_UI_RULES.md`,
"Dashboard".

The page protection item has a primary **Turn on protection** button (`POST <admin>/security/page-protection/enforce`)
next to "Learn more". `POST <admin>/security/page-protection/hide` and `POST <admin>/launch-checklist/hide` stay as routes, but
nothing on the Overview posts to them any more: the garden tick replaces "Not now" and "Hide checklist".

Every Inbox row has a `[...]` menu with **Dismiss 90 days** and **Turn off for me**. A tick, a dismissal and a
turn-off are stored per user. `POST <admin>/overview/mark` takes `key` and `do` (`done`, `reopen`, `dismiss` or
`off`, and `snooze`, kept for pages opened before this release) with the usual CSRF token and answers 303 to the
Overview. The server rebuilds the item for the signed-in user and stores a fingerprint of its facts; a key the
user cannot see changes nothing. A dismissed item is hidden for 90 days whatever changes, and a turned-off item
stays hidden for that user until they turn it on; neither depends on the fingerprint, and the item is hidden
whether or not it clears itself. Only self-clearing health items can be snoozed and only the other items can be
ticked. A tick or a snooze lapses when the facts change (a new submission, a different value), and a tick of an
earlier day hides the item. A dismissal is removed when its 90 days are over. If one source fails, only its items
are missing from the page.

When something is hidden, the Inbox footer shows "N hidden", linking to the **Overview items** card on the
profile page (`<admin>/profile#overview-items`). The card lists the viewer's dismissed items (with the date they
return) and turned-off items, each with a **Restore** or **Turn on** button. Both post to
`POST <admin>/profile/overview/restore` (`key`), which deletes only the signed-in user's own mark and works for an
item that is no longer there. The Health tab always lists every check.

**Audit log** (`GET <admin>/audit`, owner only, read-only, 25 rows a page) lists admin actions
(`hatamoto_admin_audit`) and agent tool calls (`hatamoto_mcp_audit`) together, newest first:
when, who, source, action, target and result. Source is Admin, API, Agent, CLI or System; an
agent call shows the key name as who, the tool as the action and "Refused" when the call was
turned down (an error starting `forbidden:`), "Failed" for any other error. The page searches
the actor, action, target and details (`q`, case-insensitive, `%` and `_` match literally) and
filters by source, actor, action and a From/To date range (site time zone, To included).
A search always has a date range: without From it covers the 30 days before To (or today), and
a range wider than 366 days is narrowed to 366. Filters without a search need no range. Paging is
keyset: the **Older** button follows an opaque cursor, so rows never repeat or skip while new
ones arrive; a cursor that does not parse shows the first page. Agent arguments are searched, and
only the target taken from them (slug, path, id or name) is shown. The page exists only when the host wires `Deps.AuditLog`; without it the route is a
404. There is no sidebar link: open it at `<admin>/audit`.

**Retention** (`GET`/`POST <admin>/audit/retention`, owner only, linked from the page's more
menu as "Keep entries for"): how long the daily cleanup keeps admin entries (default 1 year) and
agent calls (default 90 days), each 90 days, 180 days, 1 year, 2 years or 3 years. A shorter
period deletes older entries at the next run. If the saved period cannot be read, the cleanup
skips the audit tables for that run. Saving is recorded as `audit.retention`.

Actions are named by `auditLabel`, falling back to the raw action. Recorded: `entity.publish`,
`entity.unpublish`, `entity.archive`, `entity.update`, `entity.schedule`, `entity.delete`,
`entity.restore_version` (explicit saves and status changes, never autosaves, draft
auto-creates or unsaved builder changes), plus backups, email, cache, spam, update and audit retention
settings actions. Automatic updates and CLI actions appear under their own actor ("Auto update", "cli").
Also recorded:

- **Sign-ins.** `session.sign_in` (method password, totp, recovery, passkey, provider, reset or invite; the actor is the user's email),
  `session.sign_in_failed` (reason credentials, locked or second_factor) and `session.sign_out`.
  A failed sign-in stores the typed address only as `email-hash:...`, an HMAC under the server
  secret, for known and unknown addresses alike; never the address, the password or a code. A
  failed sign-in adds one row each, kept like the other rows (1 year). A failure with no user and
  no typed address (a forged provider state, a passkey with no ceremony) writes no row.
- **Users, invites and API keys.** Creating, changing, removing, inviting and revoking, and the
  API key actions (`api_key.created|updated|revoked|regenerated|deleted`). A key's secret is
  never stored.
- **Settings.** `settings.updated` with its target (general, locale, design, theme, SEO and
  so on). Values are never stored, only the names of the fields that changed. Webhook, content
  type, template and link rule actions are recorded the same way; a webhook secret or URL is not.
- **Content.** `entity.create`, `entity.publish_scheduled` (kind system, actor "system
  (scheduler)"), and the term, menu, redirect and media actions (`term.created`, `menu.created`,
  `redirect.created`, `media.uploaded`, and their update, delete and reorder siblings).
- **API and MCP entity writes.** `entity.create|update|publish|unpublish|archive|schedule|delete`
  from the REST API or an MCP key, with the actor `api-key:<name>` (kind `api_key`, the key id
  kept) or the signed-in user, written in the same transaction as the change. Term, menu,
  redirect and media writes through the API or MCP are recorded the same way.

Admin entity saves and publishes are written in the same transaction as the change. A
registered audit sink can refuse a row, and the page then shows the save error and that
write is not kept. Each write is refused on its own: a save followed by a publish is two
writes, so a refused publish leaves the saved content in place. A scheduled publish waits while a registered sink refuses its row.

Not recorded: forms and form submissions, people, connection tests (email, off-site, spam,
webhook test), autosaves and draft auto-create.

Every shell page ends with a colophon at the bottom right of the content area: the running
version ("Hatamoto v1.4.2", or "dev build" for an unstamped or between-tags build) linking to
hatamoto.dev. Update status lives on Settings > Updates and in the update banner; see
`ADMIN_UI_RULES.md`.

### History

`GET <admin>/history` (owners only, like the Audit log) lists the published changes to the site, newest first,
50 a page, with kind and date filters. A change is a set of edits made together by the same person. Each row
has **View site here**, which opens the public site as it was at that moment in a new tab. A note on the page
says where history starts: nothing earlier is recorded.

Owners also get **View site on a date** in the top bar. Pick a date and, optionally, a time (in the site time
zone); the site opens in a new tab as it was then. A past-view bar at the top of every page shows the moment,
steps to the **Previous change** and **Next change**, and has **Back to today**. The view is read-only: forms and
comments are off, search shows today's results, and the pages are not indexed. It lasts a short while, kept in a
signed short-lived cookie, and **Back to today** ends it.

How long published history is kept is set in Settings > Backups & recovery > Versions: **Keep published history**
Forever or For N years. Draft versions of an item are kept separately by the draft rule on the same page.

## Settings, users and email

Users and settings are owner-only (editors have `<admin>/profile`). The six built-in roles are
owner, editor, author, contributor, reviewer and read-only. Author, contributor, reviewer and
read-only can read the admin and keep their own profile, password and two-step sign-in. Read-only
changes nothing else. The other three change content within their own rules: an author creates
entries and edits, publishes, unpublishes, deletes and restores their own; a contributor creates
entries and edits, deletes and restores their own drafts but never publishes, scheduling
included; a reviewer edits, publishes, unpublishes and restores any entry but cannot create or
delete. All three upload media and change or delete only the media they uploaded. "Own" means
the user who created the entry, not the byline; an entry without a known creator (created by
the CLI without `--as`, imported, or by a user since deleted) is changed only by owners,
editors and reviewers. They never see
plugin pages. The per-screen owner and editor columns in this file do not list them; the roles table is in `docs/site/admin/settings-users-email.md`. A key made
for a user acts with at most that user's role. The last owner
cannot be deleted or demoted (enforced in the repository, race-safe). Email is
set up in Settings > Email (`<admin>/settings/email`, with `/test` and `/reset`) or by the
server's `SMTP_*` environment; saved settings replace the environment as a whole, Save checks
connect, TLS, sign-in and MAIL FROM first (10s) and stores nothing on failure, and the password
is sealed with `HATAMOTO_SECRET`. Settings > General only shows a badge. The setup wizard has an
Email step after Your site, with Skip. Without email, invitations
and resets show a one-time link for the owner to pass on, and "forgot password"
points to `hatamoto user reset-password`.

### Locales

Settings > Locales (`<admin>/settings/locales`, owner only) has three tabs. Locales lists the
site's locales with Add locale (a new locale starts hidden unless Public is on), edit, reorder,
remove (after a confirm page; the default locale and the search engine default stay) and a Public switch; a hidden locale is not served and is left out of sitemaps and hreflang.
The table has a **Countries** column. **Edit** has a Countries field: two-letter country codes separated by commas (for example `FR, DE`), saved upper-case. A country can belong to one locale; a code that is not two letters or is already on another locale is refused on the field. A row menu action (Public, Move) never changes it.

Below the table, on a site with two or more locales, the **Visitor entry** panel (`POST /settings/locales/entry`) holds the switch **Send visitors of / to their locale**, the switch **Keep visitors in their locale**, the **entry paths**, and an optional **Old cookie name**. The entry redirect is off by default and nothing changes on the site until it is on. **Keep visitors in their locale** is a separate switch, also off by default: when on, link fields of type URL in a page's sections (such as a hero button) get the page's locale prefix when the page renders, so `/contact` becomes `/fr/contact`; stored values do not change (see [Themes](THEMES.md#section-schemas)). Each entry path is a bare path such as `/contact-form`; **Add path** and **Remove** change the list of inputs without saving, and **Save** validates and stores. A path may not be `/`, start with a locale segment, be a reserved route or `/locale`, be under the API prefix or be listed twice, and at most 50 are kept. Saving the locale list (the table, or the API) is refused when a locale segment equals or starts a stored entry path. The panel also shows the switcher link `/locale?l=<segment>&to=<path>`. The settings are kept, and ignored, if the site goes back to one locale. An owner also reads and writes them over the API: `GET` and `PATCH /api/v1/settings/site` carry `visitor_entry` (`enabled`, `keep_locale`, `paths`, `legacy_cookie`; a `PATCH` replaces the whole object, so send every key you want kept) and a `countries` list on each locale entry, both additive and validated like the form. How visitors are sent is described in [Locales](URL_PATTERNS.md#locale).
Addresses and search engines (`/addresses`) holds the default-locale prefix switch, the
search engine default and Sitemap file names (Group: `sitemap-xx-blog.xml`; Legacy: `sitemap-xx.xml`, the names a site used before locales; the names of the other layout redirect to the sitemap index). Saving clears the cached sitemaps. A locale segment of `index` or `misc` is refused. Business details (`/business`) holds one card per locale, and every locale is its own business, the default locale included. The business type list shows readable labels and includes the food, medical, worship and place types.

The default locale's card comes first. It is your organisation and the fallback for the others, and it edits the full schema: legal name, phone, hours note, the address and the logo option, plus the VAT ID, description, image and country name, and contact points with a name, area served and language. Its address group has the switch **This locale has an office**. With it on and a street or a city filled in, the default locale's pages print a local business next to the organisation. The default card has no "no office" choice and no inherit-again controls. A site with one language shows only this card.

The other cards sit under it. A field left empty on one of them uses the default locale's value, shown as grey placeholder text. A field that the upgrade or a change of default locale marked as deliberately empty reads "Not inherited, empty"; the switches **use the default locale's value**, grouped above the card's fields, clear that marker so the field inherits again, and saving a value in the field replaces the marker.

Changing the Language in Settings > General swaps the roles on a site with several locales. The new default locale's card becomes the default business. The previous default's own details (address, office switch, name, country name, image, business type, coordinates, and every inheritable field the new default overrides) are saved as its card, so its pages keep their local business, and the fields the new default had overridden are copied down so that no other locale's pages change. A leftover card under the old default's tag (one the tab never showed) is replaced by the old business. If the new default had no card, it has no office until you give it an address; it never prints the old default's address. On a site with one language there is no page for such a card, so the business stays as it is. Cards saved in the same request as a language change are applied after that change. If a request drops the old default from the locale list while it switches the default, no card is kept for it, but the new default still does not print its address.

Above the cards, an owner-only form (`POST /settings/locales/organisation`) sets which address the Organization prints on locale pages: one of three choices: the default locale's address on every page (the default); the locale's office, and no address on a locale without one; or the locale's office with the default locale's address as the fallback when it has none. It applies to sites with two or more locales.

The locales table shows **Organisation** in the Business column of the default locale's row.

The default card also holds the organisation's description, alternate name, slogan, founding date, staff size, VAT ID and the logo option "Print the logo with its width and height", and the rating's best and worst values and count type. The Services group also holds the catalogue name (empty prints "Services"), a provider choice (Yes, No or Not stated; Yes adds the Organization as each service's provider) and, per service, Price from, Price to and Unit next to the single price; a service's web address may be a path such as `/services/seo`, which opens under the page's locale. The Additional properties group takes a Name, Value, Lowest, Highest and Unit per row and prints them on the Organization. On a locale card an empty catalogue name or property list inherits the site-wide one, and a provider of Not stated inherits. The same details are available to an owner over the API: `GET` and `PATCH /api/v1/settings/site` carry `business_profile` and `locale_profiles` (`catalog_name`, `service_provider`, `services[].price_min`, `services[].price_max`, `services[].unit_text` and `additional_properties[].name`, `.value`, `.min_value`, `.max_value`, `.unit_text`), and the `phone`, `business_hours` and `address` settings always replace the profile's phone, hours note and address, even when empty; see [Site language](site/getting-started/site-language.md). Every write goes through one validated save that clears rendered pages.

Settings > General edits neither the locale list nor the business details.

Add locale also offers Start with once the site has entries, also on a site that has one language so far (adding the second is its main use): draft copies of the home page and of the
pages in the header menu are made in the new language (default-locale pages only, nothing is published). A
page that cannot be copied is logged and counted, and never undoes the added locale.

On a multi-locale site a taxonomy term has a Languages block (`<admin>/settings/taxonomies/terms/{id}`).
Its Locale select (`POST .../terms/{id}/locale`) says which language the term is for; it changes nothing on
the public site yet. Copies are made from `GET .../copy/new?locale=<tag>` and `POST .../copy`, an existing term
is linked with `POST .../link` (only while the term has no copies) and removed from the group with
`POST .../unlink`. All of these are owner only, and a single-locale site shows none of them.

### SEO

Settings > SEO (owner-only) has twelve tabs: General, Titles & meta, Social, Schema, Knowledge graph, AI files, Robots, Verification, Sitemap, Breadcrumbs, IndexNow and 404 monitor. General (`<admin>/settings/seo/general`) lists the
built-in variables (`%title%`, `%sitename%`, `%sep%` and so on), holds up to 20 custom
variables, used as `%cv_name%`, and sets the kind of organisation the knowledge graph prints (Organisation by default). Titles & meta (`<admin>/settings/seo/titles`) sets the separator,
the homepage, archive, author, search and not-found titles, the date archive title (the public site has no date archive pages yet, so only the preview uses it), a title and description
template per content type and a title template per term kind. A title or description written on
an entry always wins over a template; with the defaults, pages render exactly as before. The
archive title and description of a type are the same values as in the type's settings. Saving
merges only the keys a tab owns, writes one `seo.settings` audit entry and clears the page
cache. Update preview resolves a sample page of each kind through the same function the public
head uses, without saving.

Social (`<admin>/settings/seo/social`) sets what link previews show. It holds the default share
image, the X handle (`@name`), the X card (large image or summary), the Facebook app id and page
address, a social title template and image per content type, and a social title template per term
kind. Two switches, both off by default, add tags: "Add site name and locale tags"
(`og:site_name`, `og:locale` as `ll_CC`, so `en-US` becomes `en_US` and `en` stays `en`) and
"Mark posts as articles" (`og:type` article with `article:published_time` and
`article:modified_time`, for posts only). `twitter:site`, `fb:app_id` and `article:publisher`
appear only when filled. The share image of a page is its own social image, then its featured
image, then the type's default image, then the site default, then the site logo (not an SVG);
a default image is written as an absolute address. The logo keeps the summary card. A social title template changes `og:title` and `twitter:title` only, never
the `<title>`. Without a social title, `og:title` and `twitter:title` are the page's `<title>`,
site name included. The Social tab saves only its own keys, so saving Titles & meta keeps it and the
other way round.

An entry's SEO panel, on its Social tab, also takes a social title and a social description
(attributes `og_title` and `og_description`). They win over the template and the meta
description, and an empty value removes the key. The tab shows a share card preview built the
way the public head builds it. The entity form, the blog editor and the Builder SEO drawer carry
the fields; term panels do not.

Schema (`<admin>/settings/seo/schema`) sets the structured data type of each content type. A row
per type offers the allowed schema.org types, with "Default" as the first option: choosing it
stores nothing and the page keeps the markup it has today. Types whose Article-family type is
chosen also offer a subtype (Article, BlogPosting or NewsArticle), and a switch turns off the
FAQ data taken from a page's content (on by default). Pages and Posts, though built in, are
editable like any other type, and saving writes only these SEO settings, never the type's shape.
The type select is read-only for Person (its markup is built in), for a type whose schema is
annotated with a schema.org type, and for a type whose markup comes from a plugin, because the
type cannot take effect there; the FAQ switch, and the subtype when the type is an Article, stay
editable on those rows.
Precedence, highest first: a plugin's builder, the type's schema annotation, the type chosen
here, then the built-in markup. Changing a type changes only `@type`; the `@id` and the other
fields keep the shape of the generated markup. A type whose markup comes from a plugin ignores
the override. Saving patches only the rows that changed.

Knowledge graph (`<admin>/settings/seo/knowledge-graph`) is read-only. It shows the site's
Organization and WebSite data the public head emits (name, logo, profile links, and the locales
with their own business details) and the kind of organisation, and links to where each value is edited (Locales >
Business details; SEO > General for the kind of organisation; General holds only identity, homepage and the notification email) and previews the resulting JSON-LD, built by the same code as the public site.

AI files (`<admin>/settings/seo/ai-files`) is the card "Files for AI tools". It has a switch for
`llms.txt` and one for `llms-full.txt` (both on by default; off answers 404), a summary override
(up to 300 characters; empty uses the site tagline, then the business profile description) and
the number of posts listed in `llms.txt` (default 20, at most 200). A third switch, Serve
crawler versions (off by default), lets AI crawlers receive a plain Markdown fact sheet of posts
whose Crawler version switch is on. Below, a Files table shows
when each file was last updated, with the size of `llms-full.txt` and a View link, and "Recently
changed" lists the five newest changes to pages, people and the summary. Both read the state
stored when a file is built, so they move when the file is next fetched after a change. The size
cap of `llms-full.txt` has no field; set `full_cap_kb` through the SEO API.

Titles & meta also decides what search engines may index. Each content type has a Search
engines select (Index or Noindex), each term kind has an index switch, and so do author pages,
the content archive and search results (search results stay noindex until you switch them on).
A noindex type or view gets `noindex,follow` in its head. A noindex type also leaves the sitemap,
the feeds, `llms.txt` and the site search, and so do its archive page and its author pages (for
the Person type). Switching off author pages or the content archive keeps them out of the
sitemap too. This is a behaviour change: `llms.txt` used to ignore noindex and
now omits every noindex entry and type. Saving Titles & meta never touches the Robots or
Verification settings. The page has no switch for date archives, which the public site does not
serve yet.

Robots (`<admin>/settings/seo/robots`) sets the site-wide default robots directives (maximum
snippet length, maximum image preview, no archive, no snippet) and extra lines for `/robots.txt`.
With nothing set, an indexed page prints `index,follow,max-image-preview:large`; `nofollow` on the
entry replaces `follow`, and a site or entry image preview replaces `large`. Noindex, preview and
staging pages are unchanged.
An entry's own `seo.robots` value wins over these defaults; it is stored token by token, so
unknown directives survive a save. The panel's Advanced section (entity form and blog editor)
edits nofollow, noarchive, nosnippet, the snippet length and the image preview next to noindex.
A legacy `noindex, nofollow` value now renders as written instead of `noindex,follow`; a plain
noindex still renders `noindex,follow`. Extra lines are appended after the generated rules and
accept only `User-agent`, `Allow`, `Disallow`, `Crawl-delay`, `Sitemap` (an http(s) address) and
`#` comments, at most 50 lines of 200 characters, with no control characters and no line that
names the admin address. The page previews the resulting `/robots.txt`, built by the same code
as the public route, and shows the AI crawler rules from Analytics. `/robots.txt` is cached for
60 seconds, so a saved change can take up to a minute to appear.

Verification (`<admin>/settings/seo/verification`) holds site ownership codes that the head emits
as meta tags: `google-site-verification`, `msvalidate.01`, `yandex-verification`,
`baidu-site-verification`, `p:domain_verify` and `facebook-domain-verification`, plus up to 10
custom tags (name of lowercase letters, digits and `:._-`, content up to 300 characters).
Empty fields emit nothing.

Sitemap (`<admin>/settings/seo/sitemap`, owner only) controls what `/sitemap.xml` lists. The Output
card has switches for **Author sitemap** (on: people who wrote entries are listed), **Taxonomy
sitemaps** (off: when on, each taxonomy with published entries gets a `taxonomy-<kind>` child file
listing its term archives; a term marked no-index, or a taxonomy kind the site's SEO settings keep out of search, is left out), **Include images** (off: an entry's `og_image` and `featured_image`, and a person's
`photo`, are listed as image entries, at most ten per URL, relative paths made absolute) and
**Output priority and change frequency** (on). It also has **Max URLs per file** (default and
maximum 50,000: a longer group continues in numbered files, `<group>-2`, `<group>-3`, and the index
lists each) and an optional **Default priority** and **Default change**. A blank default keeps each
type's own value; a filled one replaces the built-in value of every type, and a type's own
setting in the table below still wins. With nothing saved the sitemap is the same as before the
tab existed. One card per content type has **In sitemap**, **Priority** and **Change**; they edit the
type's `sitemap` setting (`exclude`, `priority`, `changefreq`) that the schema editor used to show,
and only changed rows are written. Exclude paths takes one address per line: an exact path, or a
prefix when the line ends in `*` (`/legal/*` also matches `/legal`); at most 100 lines, each
starting with `/`. Excluded addresses are left out of the sitemap only; the pages stay reachable.
A saved change clears the cached sitemap and the page cache.

Breadcrumbs (`<admin>/settings/seo/breadcrumbs`, owner only) shapes the trail on public pages: the
home label (empty means "Home"), a separator from a fixed list (empty keeps the theme's), switches to
show the home crumb and the current page, and **Show term** to add an entry's primary term to its trail.
With nothing saved the trail is unchanged. Hiding the home or current crumb and the separator change
only the visible trail. The home label, the primary term and an entry's breadcrumb title also apply to
the structured-data `BreadcrumbList` and the public JSON API. On an entry, the Advanced tab of the SEO
panel (entity form and blog editor) has **Breadcrumb title** (attribute `breadcrumb_title`, at most
120 characters; replaces the entry's last crumb, empty uses its name) and **Primary term** (attribute
`primary_term`; picks which of the entry's terms is the term crumb, automatic when empty).

IndexNow (`<admin>/settings/seo/indexnow`, owner only) pings a search engine when a published entry
changes. It is off by default. The first time it is switched on a key is generated and served at
`/<key>.txt`; **New key** replaces it. The engine is picked from a fixed list. Pings are only
reported in the server log; the key is never written to the audit log or flash messages.

404 monitor (`<admin>/settings/seo/404-monitor`, owner only) controls the 404 log that Settings >
Redirects keeps. Logging is on by default, entries are kept 90 days and no path is ignored. **Keep
entries for** takes 30, 90, 180 or 365 days; the daily prune removes older entries (an unknown
value keeps 90). **Never log these paths** takes one pattern per line (at most 50): `*` matches any
text anywhere, the query string is ignored and matching is case-sensitive, so `/wp-admin/*` and
`*.php` both work. A new pattern stops future logging only; entries already logged are kept. The
tab shows how many addresses are logged and links to the log. A path over 2048 bytes is not logged,
the referrer and user agent are cut to 512 bytes, and the log holds at most 50,000 addresses (known
addresses keep counting hits). **Delete all…** in the Danger zone
opens a confirm page that needs the typed phrase `delete 404 log`, empties the log and writes the
audit entry `404log.cleared` with the number of deleted entries only, never the paths. On Settings
> Redirects > 404 log, **Show** limits the list to All, People or Bots, judged by the last user
agent of each address (so it is approximate: an address both people and bots request shows the
latest visitor), and a **Last visitor** column says Person or Bot.

An entry's SEO panel has a Schema tab. The two fields below are on the entity form and the blog
editor; the Builder SEO drawer and the term panels show the tab with its preview only, without the
fields. Schema type overrides the type of that entry's structured data (attribute `schema_type`;
empty removes it). Custom JSON-LD (attribute `custom_jsonld`) is a JSON object, or an array of
objects, each with `@context` and `@type`, at most 16 KB, added next to the generated data and
never merged into it; it is escaped so it cannot close the script tag. The
`Accept: application/ld+json` response carries the schema type override, but not the custom
block.

The Advanced tab of the same panel on the entity form and the blog editor has **Hide from sitemap
(page stays indexable)** (attribute `hide_from_sitemap`, stored as `true`, removed when off). It
keeps the entry out of `/sitemap.xml` only: the page's robots output and indexing are untouched,
unlike the no-index switch. Editors can set it. The Builder SEO drawer and the term panels do not
show it, and saving there keeps the stored value.

### Performance

Settings > Performance (`<admin>/settings/performance`, owner only) controls the
in-process page cache without a restart. The page has two cards, Page cache and
Preload, each with a row per setting (name and help on the left, the control on
the right; On or Off is a segmented control):

* **Page cache** on or off. Off bypasses every read and write, clears the
  rendered pages and sitemaps once, and pauses preload; the other controls are
  disabled and keep their stored values. Turning it on again starts cold.
* **Keep pages for** (30 seconds to 30 days; presets 5 minutes, 15, 30 minutes,
  1, 2, 6, 12, 24, 48 hours, 5 days and 30 days). Edits made in this
  admin clear the cache at once. Changes made elsewhere (another app instance,
  the CLI or direct database writes, plugin data that changes without an edit)
  only show after the lifetime ends or after Clear cache, so long lifetimes suit
  mostly static sites with one instance.
  The value saved here wins over `HATAMOTO_PAGE_CACHE_TTL`; the page shows
  whether the lifetime is "set here" or the server default (environment or
  built-in 5 minutes).
* **Max cache size** in MB (1 to 102400, empty means automatic: about 10% of the memory limit, at least 8 MiB, or 64 MiB when there is no memory limit). Over the limit
  the oldest pages are evicted first; a single page larger than the limit is
  not stored. Applied at boot and on save; lowering the limit evicts on the
  next cache write, not at once.
* **Cached right now**: page count and approximate size, with **Clear cache**
  (every page is rebuilt on its next visit; Clear never starts a preload).

The Preload card builds pages ahead of visitors:

* **Preload** on or off (scheduled and after-change runs).
* **Pages to build**: **Only missing** (the default) skips pages that are
  already cached and unexpired, so it does not refresh them; **Refresh all**
  re-renders every page, overwrites the cached copies and keeps plugin data
  fresh.
* **After content changes** (on by default): when an edit, menu or settings
  change empties the cache, a preload starts about 2 minutes after the last
  change (never later than 10 minutes after the first one in a burst), using
  the chosen mode. Clear cache and switching the cache off do not trigger it.
* **Preload every** (15 minutes to 30 days; 15, 30 minutes, 1, 2, 6, 12, 24,
  48 hours, 5 days, 30 days; the page pre-selects the shortest one that is not
  below the page lifetime). The first scheduled run is one interval after
  saving.
* **Preload now** re-renders the sitemap URLs under `PUBLIC_BASE_URL` in the
  background (2 at a time, one run at a time). A run stops early when the size
  limit starts evicting pages. The last result (time, pages, pages already
  cached, errors, duration) is kept in memory only. Failed pages are named
  ("Failed: /a (500) · /b (panic)", up to 10, then "and N more").

Settings > Performance > Memory (owner only, read-only) shows where the
server's memory goes: the Go runtime (live and total heap, memory limit, GC
share, goroutines), the page cache, and one row per loaded plugin. A plugin's
Wasm memory counts its idle (pooled) instances only; Compiled code is the size
of its module. Plugin instances that sit unused for 5 minutes are closed, down
to one warm instance per plugin; the window is fixed. The pool reuses the
most recently returned instance first, so under steady low traffic (calls that do not overlap) the extra
instances go idle and are closed. A closed instance starts
again on demand when traffic returns, so the next call after a quiet period can
be slower. The tab states the policy and "Closed since start: N", which counts
the instances closed this way and resets on restart.

The cache lives in the server process; each app instance has its own. Without
a fixed site address (`PUBLIC_BASE_URL` or the Site address in Settings)
nothing is cached and preload is refused. With
`HATAMOTO_WORKER=off` there is no scheduler, so only **Preload now** works.
Saves, clears and manual preloads are written to the admin audit log as
`cache.settings`, `cache.clear` and `cache.preload`.
