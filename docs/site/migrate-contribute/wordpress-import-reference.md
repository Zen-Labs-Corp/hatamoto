---
title: WordPress import reference
nav_title: WordPress importer
description: Every option of the WordPress import, what it converts, how repeated runs and the address check behave, and its limits.
---

This page lists everything the WordPress importer does: the `hatamoto import wordpress` command and its flags, the two site modes, what is converted, how re-runs work, the URL audit, the admin wizard's details and the limits. To run an import from the admin, follow [Import from WordPress](wordpress-import.md).

## Overview

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

There are two front doors to the importer: the admin wizard at `<admin>/settings/import/wordpress` (owners only) and the `hatamoto import wordpress` command. Both run the same engine, so a scan, an import and a re-sync behave the same way. Only one import runs at a time per site; the wizard and the command share the lock, and a second start fails with a message that one is already running.

The importer reads the source in one of two ways:

- Through the WordPress **REST API**. An application password (created in WordPress under Users, Profile, Application Passwords) lets it also read drafts, private posts, menus and settings.
- From a **WXR export file** (in WordPress: Tools, Export, All content). Media is fetched from the addresses inside the file.

## The command line

The command runs on the server and needs `DATABASE_URL`, like every operator command, and `MEDIA_UPLOAD_DIR` (default `./uploads`) for downloaded media. It applies pending database migrations first.

Put the application password in the environment, not on the command line, because arguments are visible to every user in the process list.

```bash
export WP_APP_PASSWORD="abcd efgh ijkl mnop"

# 1. Look first. Nothing is written except a run record.
hatamoto import wordpress --url https://old.example.com --user admin --scan-only

# 2. Import, then check every old URL against the new site.
hatamoto import wordpress --url https://old.example.com --user admin \
    --audit-url https://new.example.com

# From a file: media is fetched from the URLs inside it.
hatamoto import wordpress --wxr old-site.xml

# Continue after an interruption, or re-sync later.
hatamoto import wordpress --url https://old.example.com --user admin --resume <run-id>
```

Exactly one of `--url` and `--wxr` is required, unless `--resume` names an earlier run. The SEO plugin settings file is read with `--seo-file`, the same file the wizard takes.

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--url` | URL | none | REST source: the WordPress site address. |
| `--user` | text | none | WordPress user for the application password. |
| `--app-password` | text | `WP_APP_PASSWORD` | The application password. It shows in the process list, so prefer the `WP_APP_PASSWORD` environment variable. |
| `--wxr` | file | none | WXR source file. Cannot be combined with `--url`. |
| `--scan-only` | switch | off | Print the scan report, store a run record and stop. |
| `--resume` | run id | none | Run again under an earlier run id; finished work is not repeated. `--url` and `--user` default to what that run used. A run that read a file needs `--wxr` again. |
| `--audit-url` | URL | none | A running Hatamoto site to check every old URL against. Without it the audit is skipped. Addresses that fail are asked for once more after 65 seconds, because a running site reads new redirects once a minute. The audit target may be a private or loopback address. |
| `--allow-private-hosts` | switch | off | Allow a source on a private or loopback address. Off by default, because the importer uses the same guard against requests to internal addresses as the plugin `http.fetch` function. Use it only for a site you control. |
| `--no-permalinks` | switch | off | Keep this site's URL patterns instead of copying the WordPress permalink structure. Old URLs then redirect. |
| `--keep-edited` | switch | off | On a re-run, leave alone items you edited in Hatamoto since the last import, and list them as kept. |
| `--restore-deleted` | switch | off | On a re-run, create again items and redirects you deleted in Hatamoto since the last import. Without it they stay deleted and are listed as kept deleted. |
| `--no-seo-live` | switch | off | Do not read the old site's public pages for its SEO settings (verification tags, social handle, `robots.txt` lines, organization details). |
| `--seo-file` | file | none | The SEO plugin's settings export, the same file as the wizard's **Plugin settings file**: a Rank Math, All in One SEO, SEOPress or TSF settings `.json`, or a Yoast export (the text of Yoast's export box saved as a file), up to 1 MiB. Read before anything else starts; an unreadable or unsupported file stops the command. Ignored with `--scan-only`. Not kept: pass it again with `--resume`. |
| `--redirects-file` | file | none | A redirect export from the Redirection plugin, Rank Math or Yoast Premium (`.json` or `.csv`), or Rank Math's `.htaccess` export, up to 1 MiB, first 5000 rules, whose rules are imported. Ignored with `--scan-only`. |
| `--no-probe-redirects` | switch | off | Do not ask the old site about internal links that no longer answer there. |
| `--form-file` | file | none | A WPForms, Ninja Forms or Gravity Forms export whose forms are imported, as under **Add form exports** in the wizard. Repeat the flag for each file, up to 8 files of 1 MiB. A file that is not a form export stops the command before anything is imported. Ignored with `--scan-only`. |
| `--form-entries` | switch | off | Also import past form entries, as **Also import past entries** in the wizard. |
| `--no-forms` | switch | off | Import no forms. Cannot be combined with `--form-file` or `--form-entries`. |
| `--json` | switch | off | Print the final report (or the scan report with `--scan-only`) as JSON. Standard output then carries only the JSON; the progress lines go to standard error. |
| `--media-concurrency` | number | `4` | Parallel media downloads. |
| `--max-items` | number | `50000` | Refuse sources with more posts, pages and custom post items together than this. |

The command exits non-zero when anything failed, when a `wp-content` URL is left in imported content, when an old URL could not be redirected because a live page or the server itself answers there, or when the audit found a URL that does not resolve. That makes it safe to use in a script. A failed run prints the `--resume` command to continue it.

## Empty site or site with content

The importer inspects the target before writing, and the scan report states which mode applies. A site that holds only what earlier imports of the same WordPress site brought in is still treated as empty; the scan report calls that run a re-sync of the earlier import.

- **Empty site.** There is no published content except the first-boot home page and the setup wizard's starter content. The WordPress permalink structure becomes the `post` and `page` URL patterns, and the site title, tagline, time zone, language and home page are set. Each pattern is validated like a schema save, and an invalid one is skipped with a warning. When the permalink structure ends in `/`, the import also turns on the trailing slash setting (Settings > General > URLs) and says so in the report. The `--no-permalinks` option leaves it alone. The first import also turns on **Forward old WordPress addresses** (same card, the `legacy_wp_redirects` setting), so old feeds, page numbers and dated addresses answer with a 301; a later import leaves that switch as you set it. When WordPress shows a static page on the front and nobody has edited the first-boot home page, the WordPress front page takes its place: same page, now with the WordPress title, text and address, so the site has one home page and no leftover "This site is up and running" page at `/home/`. An edited first-boot page is yours and stays; the front page is then imported beside it (as `home-2` when both use `home`). When WordPress shows the posts on a page of their own (Settings, Reading, "Posts page"), that page's address becomes the blog's address instead of an empty page. A WXR file does not say which page that is, so a file import asks the old site's public REST API; when the old site no longer answers, the page is imported as an ordinary page.
- **Site with content.** The importer never changes a URL pattern, a site setting or the home page. It reports where WordPress differs, such as "site title is X here, Y in WordPress". Imported items take the patterns that exist, and each old URL that moved gets a 301. If the permalinks end in `/` and the trailing slash setting is off, the report warns you and changes nothing. The same goes for **Forward old WordPress addresses**: when it is off, the report says where to turn it on. The wizard does not offer the URL structure choice in this mode.

In both modes a **live page always wins**. If an imported item's slug is taken (a WordPress `about` and a Hatamoto `about` in the same language), the imported item becomes `about-2`. A redirect from the old URL to the renamed item is written only when no live page answers at the old URL. Otherwise the URL is listed as unresolved in the run report and the audit, and the command exits non-zero. A redirect you created yourself is never overwritten. Redirects from an earlier run that are no longer wanted are removed on the next run. The rules every redirect follows are in [Redirect rules](redirect-rules.md).

The server keeps a few addresses for itself: everything under `/api`, `/admin`, `/auth` and `/plugin-ui`. On a site without the trailing slash also `/health`, `/ready`, `/mcp` and the addresses directly under `/preview` and `/fonts`. A WordPress page there could never be opened, so it gets a free address: `/api/` becomes `/api-page/`, a post becomes `/api-post/`, and the pages under it move along. Links and menus on the site point at the new address. No redirect can work from the old one, so the scan names both addresses and the report lists each old address with the new one: change the links to it on other sites. A custom type whose addresses start with one of these words is imported but cannot be opened until you change its URL pattern; the report lists its items. A page called Media keeps its address: `/media/` and pages such as `/media/press/` open next to the uploaded files.

A Hatamoto slug holds only the letters a to z, digits and hyphens. A WordPress slug in another script, such as a Chinese or Cyrillic title, keeps none of them, so the item takes its type and WordPress id as its slug (`post-54`, `page-7`) and its old address gets a 301. A category or tag named only in another script gets its kind and a short code (`tag-fede1630`). A title longer than 255 characters is shortened to 255, and the report lists each one. You can rename any of them in the editor afterwards; the old address follows.

## The scan report

A scan lists counts (posts, pages, custom post types, drafts, private items, media, terms, authors, menus and URLs in the old sitemap) and the permalink structure, including whether it can become a Hatamoto pattern. It also names:

- The SEO plugin (Yoast, Rank Math, SEOPress, All in One SEO, Slim SEO over the site's address, and The SEO Framework in a WXR file, whose per-page title, description, canonical, noindex and social image come across too).
- Page builders (Elementor, Divi, WPBakery, Avada, Beaver Builder, Bricks), and the layout blocks of SiteOrigin Page Builder, Kadence Blocks, Spectra and GenerateBlocks.
- Form plugins (Contact Form 7, Gravity Forms, WPForms, Ninja Forms, Formidable, Fluent Forms, Forminator, Everest Forms, MetForm, MC4WP, Kadence Blocks and Spectra forms), and any other form in a page body.
- WooCommerce product blocks and shortcodes in a page (new products, on sale, `[products]`), read from the site's address. The picture, name and link of each product are imported; prices, sale badges, ratings, stock and cart buttons are taken out.
- Multilingual plugins (WPML, Polylang). Every language is imported and tagged with a locale, but items in a language that is not a public locale of your site stay off the public site, and the import never adds locales itself. Over REST only Polylang is read once per language; the free Polylang plugin sends no language with an item, so the import reads it from the item's address (`/fr/...` or `?lang=fr`), and an item without one is in the site language; WPML over REST is one unfiltered pass and items are tagged only when the response carries their language. A plain WPML export usually carries no language, so its items take the site language. A script-only code such as `zh-hans` is the site language when the site shares its primary language and script (`zh-CN`).
- The Redirection plugin. With an application password of an administrator its rules are read over the REST API and imported as redirects, with no file; a rule switched off in the plugin stays switched off, and regex, query and wildcard rules are listed as skipped. Without the password, or when the read fails, the scan asks for the plugin's export file instead. A redirects file given to the run replaces the rules read from the site.
- Rank Math's Redirections module. Its rules are in the settings export (**Status & Tools > Import & Export > Export Settings**): given as the plugin settings file in the wizard or with `--seo-file`, they are imported when the run has no redirects file and read no Redirection rules from the site. Its **Export to .htaccess** file works as a redirects file; only plain-path rules come across, the others are listed as skipped.
- Other plugins whose content or features do not come across, by name (WooCommerce, The Events Calendar, Jetpack; an unknown plugin by its REST name such as `acme-bookings`), and every shortcode left in a body. Plugins that hold no content of their own are left out: theme helpers (Astra), block and page builder helpers (their pages are imported as they render), design libraries, AI, onboarding and survey helpers.
- Over the site's address, what only an export file brings: the number of published comments, Advanced Custom Fields values (the items that carry them in the REST API, or the plugin when it is active and the application password can see the plugin list), and the entries of a post type the REST API does not show (a type registered with "Show in REST API" off, which the old sitemap still lists, such as `wp-sitemap-posts-testimonial-1.xml`). Each is a warning that says to import an export file to keep them, and the URL audit gives such a type's old addresses that reason.

The report ends with the expected fidelity: the share of items that import without loss, with each medium or low item and the reason. A page builder other than WPBakery makes an item low fidelity; removed shortcodes, forms or embeds, and private or password-protected status, make it medium. A WPBakery item is converted: if layout is its only loss it is a small loss, a row shown on one device only is kept and hidden on the other (the page is listed with its row count), and if forms, other shortcodes, dropped embeds or images missing from the library come on top, it is low fidelity.

## What is imported

| WordPress | Hatamoto |
|---|---|
| Title, tagline, time zone, language | Site settings. The time zone matters because `{year}` and `{month}` are read in it. |
| Permalink structure such as `/%year%/%monthnum%/%postname%/` | The `post` schema's URL pattern. Structures with a post id, category or author cannot be patterns, so posts keep the schema pattern and every old URL gets a 301. The structure is read from the posts' links: when their first segments differ and each is one of the post's categories (or its author), it is `%category%` (or `%author%`). A site that files every post under one category keeps that category as a fixed prefix, such as `/news/{slug}`, so its addresses stay the same. A structure that ends in `/` also turns on the trailing slash setting on an empty site. A WordPress that lives in a directory, such as `https://example.com/wp`, moves to the root: the structure, the posts page and custom type addresses are read without `/wp`, and every old address under `/wp`, the home page too, gets a 301. |
| Pages (nested) | `page` entities with parents, so `/services/seo/local` stays. |
| Posts | `post` entities. Categories become hierarchical terms and tags become terms. |
| Custom taxonomies | Terms of a custom kind. Over the site's address the kind takes the archive base WordPress gives the taxonomy, so WooCommerce's product categories stay at `/product-category/bikes/` and a CPT UI taxonomy with the rewrite slug `region` stays at `/region/coast/`. A taxonomy keeps its own name as its kind (with a 301 from each old address) when its base is more than one segment, longer than 16 characters, an address the site uses itself (such as `/feed/` or `/page/`), or the kind of a category, a tag or another taxonomy; an export file holds no term addresses, so a file import gives WooCommerce's product categories and tags the bases WooCommerce ships with (`product-category`, `product-tag`; check **Settings > Permalinks** in WordPress if you changed them) and names every other kind after its taxonomy. Terms an earlier import made keep their kind on a re-run. A taxonomy whose name cannot be a kind is reported once. |
| Custom post types | A schema per type, created when missing, with its URL structure and archive. The post types in which form plugins keep their forms, settings and entries (Contact Form 7, WPForms, Ninja Forms entries, Formidable, Everest Forms, Forminator, MetForm, MC4WP, Kadence Blocks) are not content and are left out. |
| Authors | People (`person` entities), **not public** until the owner switches Public profile on. |
| Media library | Media, downloaded through the internal-address guard and deduplicated by content hash. Every size variant maps to the original. Word, Excel and PowerPoint files (`.docx`, `.xlsx`, `.pptx`), OpenDocument files and ZIP archives come across too, and links to them keep working; a file of a type the media library does not take (such as an old `.doc`) is not copied, its links become plain text, and the report names it under the items that failed. |
| Body | The `content` attribute, sanitised by the rich-text policy. |
| Excerpt | The excerpt written in WordPress, or none. With an application password the import reads the excerpt as written; without one the REST API gives only the teaser WordPress cuts from the body, and that is imported. |
| SEO title, description, canonical, noindex, nofollow, social image | `meta_title`, `meta_title_exact`, `meta_description`, `canonical_url`, `no_index`, `seo.robots` (`nofollow`, the SEO panel's **Do not follow links**), `og_image`. When your site name here is the old site title, only titles you wrote in the SEO plugin are stored. A page whose title came from the plugin's template gets no SEO title, so it follows the title templates and the site name here. A title you wrote that ends with the old site name keeps only your part, and the site name is added again, so a later change of the separator or the site name reaches it. When your site name here is different, a title that ends or starts with the old site name is kept as the old site printed it, with **Use this title exactly as written** ticked, so the move changes no title; untick it on a page to let it follow the site. `meta_title_exact` is set when the imported title is the whole page title (its template has no site-name variable, or the rendered title does not contain the old site title); the page then prints it as written, without the site name added. A canonical address that names another page shows in the SEO panel under **Advanced > Canonical address**: one on the old site keeps only its path, such as `/services/lawn-mowing/`, so it points at the new site once the domain moves, and one on another site is kept as it is. A canonical that is the page's own address is not copied. |
| Menus | Menus with nesting. Pages become entity links. On a block theme (Twenty Twenty-Five and the other themes edited under **Appearance > Editor**), the menu of the header's Navigation block becomes the header menu, with its submenus, page lists and home link; search boxes and social icons in it are left out and named in the report. Classic menus (**Appearance > Menus**), which a block theme does not show, come across without a location. On a classic theme the block theme menus are not imported. An export file does not say which theme is active: the menu changed last takes the header, and a warning names both menus so you can swap them under **Theme > Menus**. |
| Private, protected and draft content | Drafts, listed in the report. |
| Comments (WXR file only) | Status kept (approved, pending, spam, trash), threading from `comment_parent` (deeper than the maximum depth attaches to the deepest allowed reply), original dates, and commenters from name and email with trust capped at *known*. Author website URLs are dropped, IP addresses are stored only as hashes and the user agent is not imported. Bodies become comment text; empty or over-16 KiB comments, comments without a usable email, and pingbacks and trackbacks are skipped and listed or counted. Re-runs skip comments already imported. **Importing never turns comments on.** |
| Comments closed on an item | The item is closed for comments here too; one without comments shows no comment section. A setting the item already has is kept |
| Contact Form 7 forms (WXR file only) | Hatamoto forms with the WordPress slug (`-2`, `-3` added when the slug is taken). See [Forms](#forms-contact-form-7). |
| ACF field groups and values (WXR file only) | New fields on custom types, and values on every item. See [Custom fields (ACF)](#custom-fields-acf). |

Body conversion strips Gutenberg comments, keeps YouTube and Vimeo embeds, removes form markup and shortcodes (and reports them rather than guessing; a Contact Form 7 shortcode of an imported form is replaced by `[form slug=...]` instead), turns `[caption]` into a figure and drops any other iframe. Over the site's address, where WordPress sends the classic media shortcodes as players, an `[audio]` player keeps its file, a `[playlist]` becomes a player for each track, and a `[video]` player or video block, which a page cannot show, becomes a "Play the video" link to the imported file and the page is listed for review; YouTube and Vimeo players sit in a frame that fits the column. From an export file `[audio]`, `[video]` and `[playlist]` are removed and listed. A classic `[gallery]` is rebuilt as a gallery from the attachments in the file: the pictures its `ids` name, in that order, or without `ids` the images attached to the post, as WordPress shows them; `columns`, `exclude`, `orderby`, `order` and `link="none"` are followed, and each picture links to its file. A picture the file does not hold (an export of posts only carries no attachments) is named on the page's line in the report. No `wp-content` URL remains in imported content: images and files are rewritten to their new media URL, and the run checks the database at the end. Internal links such as `/2024/05/hello/` or `?p=12` become entity links, so they follow later renames. A synced pattern (reusable block) is copied into each page and post that uses it, from a WXR file as over REST; the copies are not linked to each other, and the report lists each pattern.

In the wizard, switching **Download images and files** off copies no file, and images and attachments are left out of the text.

## Custom fields (ACF)

A WXR file from a site with Advanced Custom Fields carries the field group definitions and the values. The importer reads both. A live (REST) import brings no ACF values, and ACF options pages are not imported.

Each field is mapped like this:

| ACF type | Hatamoto field | Stored value |
|---|---|---|
| Text, password, colour picker | Text | The string. |
| Textarea | Long text | The string. |
| WYSIWYG | Rich text | HTML with `wp-content` URLs rewritten, sanitised by the rich-text policy. |
| Email | Text (email format) | The string. |
| URL, oEmbed | Text (URL format) | The string. |
| Link | Text (URL format) | The link's URL. Only the URL is kept; the link title and target are not imported. |
| Number, range | Number | The number. An unreadable value is kept as `<name>_raw`. |
| True / false | Switch | True or false. |
| Select, radio, button group | Text with fixed choices | The chosen key. A value outside the choices is kept as `<name>_raw`. |
| Multi select, checkbox | List of text | The chosen keys. |
| Date picker | Date | `YYYY-MM-DD`. An unreadable value is kept as `<name>_raw`. |
| Date time picker | Date and time | RFC 3339, read in the site time zone from the export (UTC when it has none). |
| Time picker | Text | The raw time, such as `14:30:00`. |
| Image, file | File URL | The URL of the imported media file. |
| Gallery | List of file URLs | The URLs of the imported files. Captions are not carried. |
| Relationship, post object, page link | List of entries | The imported entries, linked in a second pass once every item exists. |
| Group | Group of fields | An object. |
| Repeater | Repeating rows | A list of rows. |
| Flexible content | Repeating rows | A list of rows, each with a `layout` key that names its layout. |
| Repeater or flexible content inside a row | Long text | Readable text. The report lists it as Partly. |
| Message, tab, accordion | None | These only lay out the editor. |
| Any other type | Text | The raw string, with a warning that names the type. |

What to know:

- Fields are added to custom types only. An existing field is never removed or retyped. A field whose name clashes with an existing field of another type is skipped and reported.
- A field that you deleted in Hatamoto after an import is not added back by a re-run.
- Built-in types cannot gain fields. On posts and pages the values are kept as data on the entry, and the report shows a Partly line such as "values kept as data". They show in exports and templates but have no editor field.
- Flexible content becomes a list of rows with a `layout` key. Page builder sections are not created from it.
- Names are cleaned to letters, digits and underscores. A name that clashes with a core field, such as `content` or `title`, gets an `acf_` prefix.
- Schemas have a size limit. When a type would pass it, the remaining fields are left out and listed.
- Without field group definitions in the export, field types are guessed from the values, and a warning says so.

## Forms (Contact Form 7)

Each Contact Form 7 form in a WXR file becomes a Hatamoto form, created before the content, with its WordPress slug. The form is active.

| Contact Form 7 | Hatamoto |
|---|---|
| text, email, url, tel, number, date, textarea | The matching field type. `tel` becomes phone. A `*` marks the field required. |
| select, radio, checkbox | A choice field with the same options. |
| file | A file field. Allowed types and the size limit are read from the tag and clamped to what Hatamoto allows. |
| acceptance | A consent field. |
| hidden | A hidden field with a fixed value. |
| submit | The submit button text. |
| The "sent" message (Messages tab) | The success message visitors see once the form is sent. |
| quiz, captcha, other tags | Dropped, and listed in the report. |

The first mail template sets the notification. Its recipient comes across when it is a fixed address; the site admin tag sends to the site admin. Field tags in the subject become `{{name}}` and other tags are removed, and a reply-to that names an email field is kept. A custom mail body and Cc or Bcc are not carried. Mail (2), the receipt to the visitor, is not carried either: Hatamoto's receipt (**Email the visitor a copy** in the form's settings) has its own text, and the report line says to switch it on. The report line of each form says where its notifications go and what was left out: check the recipient under Forms. Conditional add-on rules are dropped and listed. A form that cannot be built is reported as an error, and the rest of the import goes on.

## The status lines

The report groups ACF and form results under "Custom fields (ACF)" and "Forms (Contact Form 7)". Each line has a status:

| Status | Meaning |
|---|---|
| Mapped | A field or form was created as it was in WordPress. |
| Partly | It came across with a loss, such as values kept as data or a nested repeater turned into text. |
| Imported | Values or forms were written. |
| Skipped | Nothing was written, for example a field that clashes with an existing one. |

The first line reads "Run N", where N counts the runs of this source. A run that finds nothing to do reads "Run N: nothing new, 0 changed".

## Re-runs and re-sync

Running the import again changes nothing that is already up to date. Each run is a row of `hatamoto_import_runs`, and the id of everything imported is kept in `hatamoto_import_map`, scoped by site. A re-run updates the same rows. Entities are updated in place, media with the same source id or bytes is reused, and a person you edited is left alone.

Forms and ACF fields are kept in the same map, by kind `form` (keyed by the WordPress post id) and `acf_field` (keyed by the ACF field key). A re-run creates no form and adds no field, and reports 0 changed. A form you deleted in Hatamoto is created again. A form you edited is never overwritten. A field you deleted is not added back.

A re-run of an import into an empty site stays in that mode, but a re-sync does not set the site up again over your changes. The import records what it left in each site setting it writes: the site name, tagline, time zone, language and home page, the trailing slash setting, the Additional CSS, the logo and favicon, the global SEO settings and the address patterns of the content types. A re-sync takes the WordPress value only for a setting that still holds what the import left there. A setting you changed here since then stays as you set it, and the report lists it under **Settings changed here** by the name the admin gives it (for example "Tagline (Settings > General)"), with your value and the one WordPress has. This happens with or without `--keep-edited`: a setting has no earlier versions to go back to. A site imported before this record existed has none, so its first re-sync keeps every setting that differs from WordPress and lists it; from then on the rule above applies. Resuming an interrupted first import still sets everything up, because no import of that site has finished yet.

Content edited in Hatamoto after the import is overwritten by the next sync, so re-sync only before cutover. The report lists every overwritten item. With `--keep-edited` (in the wizard: **Keep my edits on re-import**) those items are left alone and listed as kept. An edited item whose page has a builder layout (a page changed in the page builder, or an Elementor or Divi layout edited here) is left alone and listed as kept either way: the page shows that layout in place of its body, so a new body under it would change nothing visible.

The categories and tags of an item (kind `entity_terms`) and the target of an imported redirect are compared with what the last import wrote. If you changed them, `--keep-edited` keeps them; without it they are replaced and listed. A redirect that a published page now answers for is removed either way, and one you switched off stays off.

A page, post or redirect an earlier run imported and you deleted in Hatamoto stays deleted on the next sync and is listed as kept deleted. With `--restore-deleted` (in the wizard: **Bring back items I deleted**) the sync creates it again.

## The URL audit

After the import, every URL of the old sitemap is requested on the new site without following redirects. The sitemap is read from the site address WordPress reports, which can differ from the address you typed (WordPress in its own directory), and on plain permalinks from `?sitemap=index`. A URL passes when it answers 200, or answers one 301 or 308 to a URL on the same site that answers 200. A 302, a chain, a 404, a redirect to another host or a redirect to nowhere fails and is listed. An old address that names its page in the query (`?p=12`, `?page_id=7`, `?cat=3`) fails even when it answers 200, because the new site ignored the query and showed another page. Media files (`wp-content` paths) are skipped. An address the old sitemap lists for a form plugin's own records (a MetForm, Everest Forms, Forminator, MC4WP or Kadence Blocks form, for example) belongs to content the import leaves out on purpose: when it answers 404 it is listed apart as left out on purpose, not as a failure. For a WXR file, or a site without a sitemap, the links of the published items are used.

## The admin wizard

The wizard lives at `<admin>/settings/import/wordpress`. It has five plain pages that work without JavaScript:

1. **Source**: the site address with a username and application password, or an uploaded WXR file up to 256 MB.
2. **Scan report**: the same report as above, run as a background job.
3. **Options**: which post types, drafts and menus, media on or off, whether to keep this site's URL patterns, and whether to keep items edited since the last import.
4. **Run**: a background job with live progress. **Stop the import** cancels it and keeps what was imported, and a run interrupted by a restart offers Resume.
5. **Report**: errors, warnings, redirects, the audit and the pages to review, each linking to its edit screen.

The application password is sealed (encrypted) in the database so a run can resume after a restart, and it is deleted when the run completes. Unfinished runs keep it, and their uploaded file, for 7 days at most. The wizard cannot lift the private-host guard, so a source on a private address must be imported from the command line with `--allow-private-hosts`.

## Limits and errors

| Limit or message | Meaning |
|---|---|
| WXR file over 512 MB (command) or 256 MB (wizard) | Refused. Export fewer content types, or import from the site's address. |
| More than 50 000 items, or `--max-items` | Refused before anything is written. |
| WXR nested deeper than 64 levels or with more than 20 million elements | Refused as malformed. |
| `use --url or --wxr, not both` | Pass one source only. |
| `--resume: the run was a file import; pass --wxr again` | Give the file again when resuming a file import. |
| `WordPress refused to show its content to the import (HTTP 401)` | A security plugin or a host setting lets only signed-in users read the REST API (Disable REST API, Solid Security and others do). Scan again with a username and application password, or import an export file. WordPress's own message is quoted after it, and usually names the plugin. |
| `WordPress refused the import even with your application password (HTTP 403)` | A security plugin blocks the REST API for every request, such as the "Disallow unauthorized REST requests" option of All-In-One Security. Switch it off while you import, or import an export file. |
| `import finished with N problems (run ID)` | The report above lists the failures, leftover `wp-content` URLs, unresolved URLs and audit failures. |

What is not imported or reproduced:

- Languages other than the site language (WPML, Polylang) are imported with their locale, but they are not linked as translations of the site-language pages, get no redirects from their old addresses, and are served only once their locale is public under Settings > Locales. See [What does not come across](wordpress-not-imported.md).
- Elementor and Divi layouts become builder pages (Elementor exact from a WXR file, approximated over REST). A section, row or module switched off in Divi is left out, as WordPress shows it to nobody. WPBakery content (headings, images, buttons, raw HTML, map links) is converted and only the layout is lost, and rows shown on one device only stay hidden on the other. For Avada, Beaver Builder, Bricks, SiteOrigin Page Builder, Kadence Blocks, Spectra and GenerateBlocks the text is kept and the page is listed for review: their columns, grids and button styles are not rebuilt.
- Forms come across from Contact Form 7, Gravity Forms, WPForms and Ninja Forms (over REST where the plugin exposes them, from an export file you upload, from the WXR file, or rebuilt from the public page) and from Elementor Pro forms in a WXR file. Formidable, Fluent Forms, Forminator, Everest Forms, MetForm, MC4WP, Kadence Blocks and Spectra forms, and forms of other plugins, are not converted: they are removed and reported. Of the mail settings only the first notification's recipient, subject and reply-to come across, and past entries come from Gravity Forms, and from Ninja Forms forms whose export file is added, when the site is read with the application password.
- WooCommerce orders and coupons are not imported, and comments come from a WXR file only. Products are an ordinary custom type: they come across as plain pages (text and images, no prices, cart or stock). Events of The Events Calendar are pages with their date, time, place and cost at the top of the text. Over the site's address they are read from the plugin's own REST route, which also lists the events that are over. The calendar views, the further dates of repeating events, tickets, maps and organizers are not imported.
- Sites with plain permalinks (`?p=12`) import, and pages, posts, categories and tags get this site's addresses. Their old `?p=`, `?page_id=`, `?cat=` and `?tag=` addresses answer with a 301 to the new page or archive, found by the WordPress id or slug the import recorded. Other query addresses (`?m=`, `?author=`) show the home page; the URL audit lists them.

See [Redirect rules](redirect-rules.md) for what happens to old URLs at cutover, including the `legacy_wp_redirects` setting.
