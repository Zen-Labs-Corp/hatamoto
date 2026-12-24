# Importing a WordPress site

`<admin>` stands for the install's private admin address, the path that `hatamoto admin-url` prints. Tests and the QA scripts pin `HATAMOTO_ADMIN_PATH=/admin`; real installs get a random address.

There are two ways in: the **admin wizard** (Admin, Import from WordPress, owners only) and the
`hatamoto import wordpress` command. Both run the same engine.

`hatamoto import wordpress` copies a WordPress site into Hatamoto and keeps every old URL working.
It reads the site through its **REST API** (an application password adds drafts, private posts,
menus and settings) or from a **WXR export file** (Tools > Export > All content). It can be run again
before cutover to pick up changes: a re-sync updates what it imported and never duplicates.

```sh
# The application password goes in the environment, not on the command line
# (arguments are visible to every user in the process list).
export WP_APP_PASSWORD="abcd efgh ..."

# 1. Look first: nothing is written except a run record.
hatamoto import wordpress --url https://old.example.com --user admin --scan-only

# 2. Import. The audit checks every old URL against the new site (running at --audit-url).
hatamoto import wordpress --url https://old.example.com --user admin \
    --audit-url https://new.example.com

# From a file (no sitemap, media is fetched from the URLs inside the file):
hatamoto import wordpress --wxr old-site.xml

# Continue after an interruption, or re-sync later (same options; the id map skips finished media):
hatamoto import wordpress --url https://old.example.com --user admin --resume <run-id>
```

| Flag | |
|---|---|
| `--url`, `--user` | REST source. The application password comes from `WP_APP_PASSWORD` (preferred) or `--app-password`, which shows in the process list. Create one under Users > Profile > Application Passwords. |
| `--wxr FILE` | WXR source: read as a stream, but the parsed items are kept in memory until the import starts, so memory grows with the content. Refuses files over 512 MB, over 50 000 items, nested deeper than 64 levels or with more than 20 million elements. |
| `--scan-only` | Print the scan report and stop. |
| `--resume RUN` | Run again under an earlier run's id; `--url`/`--user` default to what that run used. |
| `--audit-url URL` | A running Hatamoto site to check every old URL against. Without it the audit is skipped (a running server clears its page cache within seconds of the import, so the pages are not stale). A running site reads new redirects once a minute, so addresses that fail are asked for once more after 65 seconds. The audit target is your own site and may be local; the flag below does not apply to it. |
| `--allow-private-hosts` | Allow a **source** on a private or loopback address. Off by default: the importer uses the same SSRF guard as plugin `http.fetch`. It lifts the guard for every URL the source names (media, sitemaps), so use it only for a site you control. |
| `--no-permalinks` | Keep the post and page URL patterns instead of copying WordPress's; old URLs then redirect. |
| `--keep-edited` | On a re-run, leave alone items you edited in Hatamoto since the last import. Without it they are overwritten and listed. |
| `--restore-deleted` | On a re-run, create again the items and redirects you deleted in Hatamoto since the last import. Without it they stay deleted and are listed (`kept_deleted`). |
| `--no-seo-live` | Do not read the old site's public pages for its global SEO settings (see [Global SEO settings](#global-seo-settings)). The settings file is read with `--seo-file`. |
| `--seo-file FILE` | The SEO plugin's settings export (a Rank Math settings `.json`, a Yoast export or a TSF settings `.json`, up to 1 MiB), the same file as the wizard's settings file field. Read before anything else starts; an unreadable, oversized or unsupported file stops the command. Ignored with `--scan-only`. See [Global SEO settings](#global-seo-settings). |
| `--redirects-file FILE` | A Redirection, Rank Math or Yoast Premium export (`.json` or `.csv`, up to 1 MiB, first 5000 rules) whose redirects are imported. The file is read before anything else starts; an unreadable or oversized file stops the command with a message. Ignored with `--scan-only`. See [Redirects from the old site](#redirects-from-the-old-site). |
| `--no-probe-redirects` | Do not ask the old site about broken internal links (see below). |
| `--form-file FILE` | A WPForms, Ninja Forms or Gravity Forms export whose forms are imported; repeat it for each file (up to 8 of 1 MiB). Each file is read before anything starts, and one that is not a form export stops the command. Ignored with `--scan-only`. |
| `--form-entries` | Also import past form entries, as the wizard's **Also import past entries**. |
| `--no-forms` | Import no forms. |
| `--json` | Print the report as JSON. |
| `--media-concurrency N`, `--max-items N` | Downloads in parallel (default 4); refuse sources bigger than N items. |

The command exits non-zero when anything failed, when a `wp-content` URL is left in imported content,
or when the audit found a URL that does not resolve.

## Empty site or site with content

The importer looks at the target before it writes and the scan report says which mode applies.

- **Empty site**: no published content except the first-boot home page and the setup wizard's starter
  content (recognised by their markers). The WordPress permalink structure becomes the `post`/`page` URL
  patterns (each value is validated like a schema save; one that is not valid is skipped with a warning),
  and the site title, tagline, time zone, language and home page are set.
  When the permalink structure ends in `/`, the import also turns the trailing slash setting on
  (Settings > General > URLs) and says so in the report. `--no-permalinks` leaves the setting alone.
- **Site with content**: the importer never changes a URL pattern, a site setting or the home page. It
  reports where WordPress differs ("site title is X here, Y in WordPress"), and warns when the permalinks end in `/` but the trailing slash setting is off. Imported posts and pages take
  the patterns that exist, and each old WordPress URL that moved gets a 301.

In both modes a **live page always wins**. When an imported item's slug is taken (a WordPress `about` and a
Hatamoto `about`), the imported item is renamed `about-2`. A redirect from the old URL to the renamed item
is written only when no live page answers at the old URL; otherwise the URL is listed as *unresolved* in the
run report and in the audit (`url_conflicts`, `audit.unresolved`) and the command exits non-zero. A redirect
you created yourself for an old URL is never overwritten (also reported). Redirects of an earlier run that
are no longer wanted (the old URL is now live, or the item is gone) are removed on the next run.

Among the imported items, a **published page keeps its WordPress slug**. WordPress gives a draft no slug
until it is published, so a draft gets one from its title; when that slug, or a draft's own slug, is one a
published or scheduled item of the same type holds, the draft takes `slug-2`, `slug-3`, ... instead. A draft
listed before the live page in the source can no longer push the live page, and its URL, to `slug-2`.

## Limits on what a source can make the importer read

Each REST collection (terms, users, media, menu items) is capped at 100 000 items and 2 000 pages;
posts, pages and custom types together at `--max-items` (default 50 000). A site that ignores `?page=`
(a cache plugin) or claims an absurd page count is stopped with an error instead of being read for ever. The
whole read is limited to 2 GiB of REST and sitemap data and 4 hours; sitemaps and WXR files cap their nesting.
WPBakery shortcodes are bounded too: the decoded HTML of one raw HTML block is capped at 256 KiB and all of
them in one body at 1 MiB, containers nest at most 64 deep, and a body is converted for at most 5000 WPBakery
shortcodes. Over a limit the part is dropped (the text around it is kept) and reported.
Elementor is bounded as well: `_elementor_data` is read up to 8 MiB, nesting up to 64 levels and 5000
elements; a rendered page is read up to 2 MiB, and one page becomes at most 1000 builder nodes. Over a
limit the page keeps its text as HTML and the report says so.

## The scan report

Counts (posts, pages, custom post types, drafts, private, media, terms, authors, menus, URLs in the old
sitemap), the permalink structure and whether it becomes a Hatamoto URL pattern, the SEO plugin
(Yoast, Rank Math, SEOPress, All in One SEO, and The SEO Framework in a WXR file), page builders (Elementor, Divi, WPBakery, Avada, Beaver
Builder, Bricks), forms (Contact Form 7, Gravity Forms, WPForms, Ninja Forms, Formidable, Fluent Forms, Forminator, Everest Forms, MetForm, MC4WP, Kadence Blocks, Spectra, and any other form in a body), ACF field groups, multilingual
plugins (WPML, Polylang: every language is imported and tagged where the source says which, and the report counts the items per language), the
other plugins whose content or features do not come across (by name; theme, builder, AI and survey helpers that hold no content are left out), the shortcodes converted to HTML (WPBakery headings, buttons and images, Divi modules, `[caption]` and `[embed]`)
apart from the shortcodes removed from a body (in the JSON report `shortcodes` is the removed ones and
`shortcodes_converted` the converted ones), and **expected fidelity**:
the share of items that import without loss, with each medium or low item and why. A WPBakery item whose only
loss is layout is a small loss ("WPBakery: layout not kept, content converted"); a page with rows shown on one device only is listed with its row count (the rows are kept, see "Body conversion"); with forms, other
shortcodes, unreadable or oversized raw HTML or images missing from the library it needs a look. Elementor
pages get a builder layout: exact from a WXR export, approximated when only the REST API is available.
Widgets without a match keep their text and are listed in the report. Elementor Pro forms in a WXR export
become Hatamoto forms, posts keep clean HTML, and the kit's colours and fonts feed the design profile.
Other page builders always need a look. The percentage is still the share of items with no loss at all. For a WXR file it also
counts the comments found and the pingbacks and trackbacks that will be skipped.

## What is imported and how

| WordPress | Hatamoto |
|---|---|
| Title, tagline, time zone, language | site settings (the time zone matters: `{year}/{month}` are read in it) |
| `/%year%/%monthnum%/%postname%/`, `/%postname%/`, `/blog/%postname%/` ... | the `post` schema's URL pattern (`/{year}/{month}/{slug}`, `/{slug}`, `/blog/{slug}`). Structures with a post id, category or author cannot be patterns: posts keep the schema's pattern and every old URL gets a 301. |
| Language of an item (Polylang term, WPML postmeta, REST `lang`) | the entity `locale`. Every language is imported and tagged with its locale. An item is public once its locale is one of the site's public locales (Settings > Locales), under that locale's address prefix; the import adds no locales itself, so until you add the language the item is stored but not served. Items in languages other than the site language are not linked as translations of the site-language copies, get no redirects from their old addresses, and links to them in other bodies are not rewritten. Over REST only Polylang is read once per language (its language list is read first); WPML over REST is read as one unfiltered pass and an item is tagged only when the response carries its language. Items created by the import with no language take the site language, or, on a site with several languages, all languages (`und`) on a type marked "Shared across languages"; an item that carries a language keeps it. A plain WPML export usually carries no language, so its items take the site language. A script-only code such as `zh-hans` is the site language when the site shares its primary language and script (`zh-CN`); other codes keep their own locale. |
| Pages (nested) | `page` entities with parents; the pattern becomes `/{path}`, so `/services/seo/local` stays |
| The posts page (Blog) | the post archive path and title, not a page |
| Front page | the homepage. A WXR file has no front-page setting: the one published page whose link is the home URL (`wp:base_blog_url`) is taken |
| Posts | `post` entities; categories as hierarchical terms, tags as terms and in `attributes.tags` |
| Custom post types | a schema per type (created when missing) with the type's URL structure and archive. From a WXR file, on a site with pretty permalinks, a type whose published items have no URL of their own (they link as `?post_type=popup&p=12` or `?uncodeblock=footer`: popups, builder templates, theme parts) is not imported, and the report says so. A WXR file does not say whether a type had an archive: a type whose published items all share an address prefix (`/books/<slug>/`) gets its archive there unless a page already uses that address, and the report lists each guessed archive. Over REST, `has_archive` decides, including a custom archive slug |
| Authors | **people** (`person` entities): name, bio and, for an avatar on the site itself, the photo, with the WordPress slug. They are **not public** (no page, sitemap entry or linked byline) until the owner switches Public profile on; posts credit them through the byline. An existing person with that slug is used as it is, never overwritten |
| Media library | media, downloaded through the SSRF guard (size cap = the media limit), deduplicated by content hash; every size (`-300x200`, `-scaled`) maps to the one original. Files keep a random storage name; a document (PDF, Office, OpenDocument, text, CSV, ZIP, EPUB) is served with its original file name as the download name |
| Body | `attributes.content`, sanitised by the rich-text policy |
| SEO title, description, canonical, noindex, nofollow, social image | `meta_title`, `meta_title_exact`, `meta_description`, `canonical_url`, `no_index`, `seo.robots` (`nofollow`; when a page carries several robots tags, the strictest counts), `og_image`. `meta_title_exact` is set when the imported title is the whole page title: a WXR title template without a site-name variable, or a REST rendered title that does not contain the old site title. The page then prints that title as written, without the site name added. When the site name here is the old site title, only titles the owner wrote are stored: a title the new site prints by itself (the item's title template from the imported SEO settings, the home template on the front page, or the item title next to the site name) is not stored, and a title that ends with ` <separator> <old site name>` keeps the part before it, not exact, so the page follows later changes of the separator and the site name. A rendered title is only cut at the separator the new site uses, so it prints the same title after the import; a WXR title (expanded with ` - `) is cut at any separator. When the site name here differs (a site with content of its own, or the organization name from the SEO plugin), an imported title that carries the old site name is stored whole with `meta_title_exact`, so the move changes no title; one without it is stored as read and gets the site name added. `canonical_url` is written only when the canonical names another address: one on the old site keeps its path (`/services/lawn-mowing/`), so it names the new site after the domain moves, and one on another site is kept whole. |
| Global SEO settings (title separator, home, archive and 404 titles, per-type title templates and noindex, social handle and card, verification tags, robots.txt extras, per-type sitemap exclusion, organization name, logo and profiles) | the site's SEO settings, the `post`/type schemas' sitemap setting and the site configuration. See "Global SEO settings" below. |
| Menus | menus with nesting; pages become entity links. An item without a title of its own takes its page's or term's title, as WordPress shows it. The location comes from the WordPress theme locations (REST source keeps all of a menu's locations) or, failing that, from the menu name (header, footer, sidebar). An explicit header location (`primary`, `main_navigation`, `top-menu`, ...) wins the header over name words; a menu that loses it can still take the footer or sidebar from its other locations. The header goes to one menu, an exact name (Main Menu, Primary, Header, ...) before a partial one, the first in the export on a tie; a menu whose name says mobile gets no location; each location goes to one menu. The imported menu takes the location from its previous holder, which is left unassigned. The Menus card opens with "N menus imported, M placed in a theme location." and a table of Menu, Items and Location: the header shows as "Main navigation", with "(was top-menu)" when a WordPress location earned it, "(from an earlier import)" when the menu is left without a location this run but still holds one an earlier import gave it, and "none" with the reason otherwise. Mega-menu plugins: QuadMenu, Max Mega Menu (`_megamenu`) and UberMenu (`_ubermenu_settings`) are recognised in the WXR file; the layout is not rebuilt, the links import as a plain dropdown, layout-only items (QuadMenu and UberMenu columns, rows, widgets, ...) are left out and their links move up, and the report names the plugin. Item settings in a shape the import does not know are imported as plain links and listed in the report. The REST source detects the same plugins only when the site exposes that item meta in the REST API; otherwise there is no claim and the menu imports as a plain dropdown |
| Private, password-protected and draft content | drafts (listed in the report) |
| Contact Form 7 forms (WXR file only) | Hatamoto forms with the WordPress slug (`-2`, `-3` on a clash), created before the content. The first mail's recipient, subject and reply-to come across, the rest of the mail settings do not; quiz, captcha and conditional add-on tags are dropped and listed. See "ACF and Contact Form 7" below. |
| ACF field groups and values (WXR file only) | Fields added to custom types, values written on every item. See "ACF and Contact Form 7" below. |
| Comments (WXR file only, not the REST source) | Comments with their status, threading, dates and commenters; see "Comments" below. **Importing never turns comments on.** |

Body conversion: Gutenberg comments are stripped; YouTube and Vimeo embeds are kept as iframes (also from a
bare URL or an unrendered `wp-block-embed`); form markup and shortcodes are removed and reported (the
text is not guessed), except a Contact Form 7 shortcode of an imported form, which becomes `[form slug=...]`; `[caption]` becomes a figure; responsive-image attributes are dropped; any other
iframe is removed and reported. WPBakery shortcodes are converted, from raw (WXR, edit context) and rendered
REST bodies alike: custom headings become headings, single images become images (found by attachment id in the
media library, so they are imported and rewritten like any other image; an id that is not in the source is
dropped and reported), buttons become links, separators with a title become an `h3` and the others a rule, raw
HTML is decoded and sanitised like the rest of the body (shortcodes inside it are removed and reported), raw
JavaScript and post sliders are removed and reported, and a Google Maps block becomes a "View on Google Maps"
link. Columns, sections and tabs are unwrapped and their content kept in reading order (each column is its own paragraph, and a tab or accordion title becomes an `h3` before its content); a row set to show on one device only (desktop or mobile visibility) is kept inside a wrapper with the `hm-hide-desktop` or `hm-hide-mobile` class, so it stays hidden on the other device (tablet visibility is not mapped). Uncode rows marked `desktop-hidden` or `mobile-hidden` get the same classes. Spacing, icons
and row backgrounds are dropped. **No `wp-content` URL remains in imported content:** images and files are
rewritten to their new media URL, a file that cannot be fetched is removed (an image) or unlinked, and the
run's `wp_content_left` list, which must stay empty, is checked in the database at the end. Internal links
(`/2024/05/hello/`, `?p=12`) become `<a data-entity-id>` links, so they follow later renames.

### Comments

Comments are read from a WXR file only; the REST source does not carry them. Each run applies these rules:

- **Status:** `1` becomes approved, `0` pending, `spam` spam and `trash` trash; a comment on a trashed post (`post-trashed`) becomes trash and any other value becomes pending. The imported status is kept, so a comment with a link that was approved in WordPress stays approved.
- **Threading:** replies follow `comment_parent`. A reply whose parent is missing or skipped becomes top level; one nested deeper than the comment settings' maximum depth (default 5) is attached to the deepest reply allowed. The original dates are kept.
- **Commenters:** one per name and email address. Trust comes from the number of approved comments, capped at *known*; the import never makes anyone *trusted* and never blocks anyone (a commenter already blocked stays blocked). Comments of WordPress users import as ordinary commenters. A comment without a usable email address is skipped and counted.
- **Personal data:** the author's website URL is dropped and never stored. The IP address is stored only as hashes, and the browser user agent is not imported. Emails are stored sealed with the server secret, like live comments.
- **Body:** converted to the comment text format (bold, italic, code, quotes; links become text with the address). A comment that ends up empty or longer than 16 KiB is skipped and counted.
- **Pingbacks and trackbacks** are skipped and listed by post title and comment number, never by the pinging address.
- **Comments stay off.** The import writes the comments but never changes the comments switch or a page's mode; turn comments on in the comment settings when you are ready. Nothing is sent to anyone and no webhook fires.

The server secret is needed. The command reads it from `HATAMOTO_SECRET` (or `JWT_SECRET`), else from `secrets.env` in `HATAMOTO_SECRETS_DIR` (default `./data/secrets`), the file the server writes on first boot. It never creates one. Without a secret no comment is imported and the report carries a warning; supply it and run the import again.

Menu items whose URL is not http, https, mailto, tel, sms or relative (a `javascript:` link) are left out and
reported.

Redirects: wherever the new URL differs from the old (changed pattern, an author or term whose slug
changed, a slug made unique), a 301 from the old path is written. When the pattern is kept, none are needed.
An old author URL (`/author/jane`) is redirected to the person's page only once the person is public; until
then it has no page to go to, so nothing is written. Run the import again after switching them on, or add the
redirect by hand.

### Redirects from the old site

Two things add redirects beyond the ones the importer writes for moved URLs.

**Redirects export file** (`--redirects-file`, or the file field in the wizard). Three exports are read, as JSON
or CSV (up to 1 MiB):

- **Redirection**: Tools > Import/Export > Export, as JSON or CSV.
- **Rank Math**: Redirections > Export (CSV), or Status & Tools > Import & Export > Export settings (JSON, with Redirections ticked).
- **Yoast Premium**: Redirects > Export (CSV).

A file in none of these shapes is refused. Only the first 5000 usable rules are imported; the report says how
many rules over the 5000 limit were not imported. A row of a recognised format whose fields do not fit the
format (an unknown comparison or type, for example) is skipped and counted per format as an unknown shape; it
is never guessed. Redirects whose target is on another site are imported and listed in the report as external
(the first 50). Each rule becomes a redirect in Settings > Redirects, tagged
with the source `wp-import`. A rule that is switched off in WordPress is imported inactive. Rules that cannot
be represented are skipped and listed with the reason:

- regular-expression rules (`regex rule`);
- actions that are not a redirect, such as 404, 410, pass or random (`410 action`, and so on);
- rules that match on more than the URL (login status, agent, referrer, and so on: `login match`, `agent match`);
- sources with a query string (`query match`);
- sources with a `*`, which Hatamoto would read as a wildcard (`wildcard character in source`);
- a rule that points to its own source (`points to itself`).

Matching is case-sensitive, as the redirect resolver is.

A re-run is safe. A rule already imported and unchanged is counted as unchanged and one whose file entry
changed is updated. A rule you edited or deleted in Hatamoto since is left as it is and listed as
`kept: you changed it` or `kept: you deleted it`; a redirect you wrote yourself for the same source is never
overwritten (`kept: you wrote a rule for it`). The import never deletes a redirect it wrote earlier.

**A page and a redirect at the same URL.** The redirect wins. The WordPress page is imported as a **draft** and
the report lists it under *Pages kept as drafts*, with a link to open it. Publishing it later is your choice.

**Old-site check.** On by default when the old site's URL is known (a `--url` source, or the site URL in the
WXR). After the content is imported, links in page bodies that point to the old site but resolve to nothing
here are asked of the old site. When it answers 301 or 308 with a location that resolves to an imported page,
term or archive, a redirect is added. Only the first hop is read. Limits: 500 distinct URLs, 4 at a time,
10 seconds each, 3 minutes in total; every request goes through the same SSRF guard as the other source
requests. Links in menus are not checked. The options page of the wizard shows which address will be asked (the scanned site's); with no usable site address the check is off and skipped. Turn it off with `--no-probe-redirects` or the switch in the wizard.
The report counts the links checked, the redirects added and those not reachable (and not found, not imported
or not checked when there are any).

A Rank Math settings export given as the SEO settings file carries the rules of Rank Math's Redirections module
(its "redirections" list): when the run has no redirects file and read no Redirection rules from the site, those
rules are imported (origin "Rank Math settings file"). When the site's Redirection rules were read, they win and
a warning says the settings file's rules were set aside. Yoast settings exports carry no redirect rules.

The redirects file may also be an Apache `.htaccess` file, such as the "Export to .htaccess" file of Rank Math's
Redirections screen (origin "Apache .htaccess file"). Only two shapes become rules: a `RewriteRule` whose pattern
is a plain path anchored the way Rank Math writes it (`^old\-page/?$`) with an `[R=code]` flag, and a
`Redirect [code] /old /new` line (for the path itself; Apache would also forward the paths below it). Patterns
Rank Math writes for "starts with", "ends with" and "contains", other regular expressions, `RedirectMatch`, rules
behind a `RewriteCond`, internal rewrites and `[G]` are listed as skipped with their reason.

## Design profile

The import also reads the look of the old site, so the new site does not start from a blank theme. This is a
phase of the run (after the media, before the authors and the content) and never fails it: whatever cannot be read appears as a note in the
report's **Design** card.

- **What is read.** With an application password, the active theme's name and, for a block theme only, its
  global styles (palette, font families, layout width). A classic theme's global styles are the WordPress
  defaults, so they are ignored. Without a password, or for what the global styles do not say, the
  homepage markup, its inline `<style>` blocks and up to four same-origin stylesheets (colours, fonts, header
  layout, footer columns, sidebar, container width, button radius). Inline styles and linked ones count in page order, the later one winning (the compatibility styles of WordPress core are skipped). Gaps are filled from a table of known themes (Astra,
  GeneratePress, Kadence, OceanWP, Hello Elementor, Divi, Avada and Twenty Twenty-One to Twenty Twenty-Five); a child theme resolves
  through its parent. Block-theme global styles win over the markup, and the markup wins over the table.
- **Logo and site icon** are copied to the site settings, on an empty site only, and only when none is set
  yet. On a site with content of its own, or when one is set already, nothing is copied and the report says the
  current one was kept. With media off, nothing is copied either: the report says "not found" and notes that
  files are not imported.
- **Fonts** are mapped to the nearest font the starter theme bundles. A font with no free licence, or one served
  by a paid service, is approximated and listed as "Fonts approximated" in the report: the match is the closest
  free font, not the original.
- **Nothing is copied wholesale.** Only values (hex colours, font names, a few layout words and numbers) are kept
  in the run's report; no theme CSS, template or asset is copied.
- **Reading failures** (an unreachable homepage, a stylesheet that moved to another site, global styles that do not
  parse) show as Design notes. Reading goes through the same private-host guard as the rest of the import.
- **Code use.** `Options.NoDesignLive` skips the live read of the homepage and stylesheets, so only the dump
  (global styles, theme name) and the table of known themes are used.

The profile is applied by the last step of the wizard (below) to a theme that declares the settings it maps to:
see [Settings for an imported look](THEMES.md#settings-for-an-imported-look).

## ACF and Contact Form 7

Both come from a WXR file only. The REST source brings neither.

**ACF.** `acf-field-group` and `acf-field` posts in the file are read as definitions. They are never imported as content. Field values are read from the post meta (values over 2048 bytes are kept up to 1 MiB, nested PHP-serialized data up to depth 32). Without definitions the types are guessed from the values and a warning says so.

- On a custom type, each field becomes a schema property, added through the schema service. A property is never removed or retyped. A name clash with another type is skipped and reported.
- Built-in `post` and `page` schemas are never edited (built-in types are read-only except person). Their values are stored as attributes, and the report shows a Partly line.
- Mapping: text, textarea, wysiwyg (rich text), email, url, link (the URL), number, true/false, select, radio and checkbox (choices), date and date time, image, file and gallery (imported media URLs), relationship, post object and page link (entities), group, repeater and flexible content (rows; flexible rows carry a `layout` key). Nested repeaters and nested flexible content become text. Unknown types become text with a warning.
- Relationships are written in a pass after the links are rewritten, so every target exists. A date that cannot be read is kept as `<name>_raw`.
- Not imported: ACF options pages, gallery captions, builder sections for flexible content.

**Contact Form 7.** `wpcf7_contact_form` posts become Hatamoto forms before the items are written. Template tags map to form fields; quiz, captcha and unknown tags are dropped and listed. The tag text is read with bounded sizes. A form that fails is an item error, not a failed run.

**Report.** The result carries `acf`, `forms` and `run_number`. The CLI prints "Custom fields (ACF)" and "Forms (Contact Form 7)" sections with the lines `Mapped`, `Partly`, `Imported` and `Skipped`, and a headline "Run N: X new, Y changed". The admin report shows the same lines.

## Idempotency

Each run is a row of `hatamoto_import_runs` (options without secrets, phase, report). The source id of
everything imported is kept in `hatamoto_import_map` (scoped by site), and entities carry
`metadata.import_key`. A re-run updates the same rows: entities are updated in place (a version snapshot
only when the body changed), terms, menus and redirects are updated, authors that became people are found again by slug (a person you edited is left alone), forms (kind `form`, keyed by the WordPress post id) and added ACF fields (kind `acf_field`, keyed by the field key) are not created again and a re-run reports 0 changed, comments already imported are skipped and never overwritten (a status a moderator changed stays, and a comment deleted here is not recreated), media with the same source
id or the same bytes is reused and not downloaded again. Entities and redirects are scoped by the source
site's host **and path**, so two WordPress sub-sites on one host stay apart.

Content edited in Hatamoto after the import is overwritten by the next sync, so re-sync only before cutover.
The run report lists every such item (`overwritten_edits`); `--keep-edited` leaves them alone
(`kept_edits`). An edit is detected by comparing the entity's `updated_at` with the one the importer left. Categories and tags chosen for an item, and imported redirects changed here, are
compared with what the last import wrote (the hash of the `entity_terms` and `redirect` rows) and treated the same way.

Site settings follow a stricter rule. On an empty site the import writes the site name, tagline, time zone,
language, home page, trailing slash, Additional CSS, logo and favicon, the global SEO settings and the URL
settings of the content types, and records a fingerprint of each value it left (kind `setting`, keyed by the
setting, for example `site.tagline` or `seo.separator`). A re-run refreshes a setting only while it still holds
that value. One changed here is left alone, with or without `--keep-edited`, and listed in `kept_settings` (admin
name, value here, value in WordPress). The first import of a source, a resumed first import included, writes them
all; a source imported before the records existed keeps every setting that differs from WordPress on its next run.

A page, post, custom post type or import redirect an earlier run imported and you deleted here stays deleted on the next run and is listed (`kept_deleted`), with `--keep-edited` or without. `--restore-deleted` (in the wizard: **Bring back items I deleted**) creates it again. A new page whose WordPress parent you deleted is imported at the top level. Forms are not covered yet: a deleted form is created again, and so are deleted terms, media, menus and authors.

`--resume` refuses a run that belongs to another source site.

## URL audit

After the import every URL of the old sitemap (Yoast's `sitemap_index.xml`, WordPress's
`wp-sitemap.xml`, `sitemap.xml` or the one named in `robots.txt`; for a WXR file, the links of the published
items) is requested on the new site without following redirects. It passes when it answers **200**, or
**one 301/308 to a URL that answers 200**; a 302, a chain, a 404 or a redirect to nowhere is a failure listed
in the report. Media files are skipped.

## Global SEO settings

Sources, both optional and combined:

- **Live read** (on by default; `--no-seo-live` or the wizard switch turns it off). It reads the old site's public
  pages, bounded: the home page, one post, one archive and `robots.txt`, all on the source's own host.
  A read that fails is a warning, never an error. The `max-image-preview` and `max-snippet` values of the home
  page's robots tag (Yoast, Rank Math and All in One SEO print `max-image-preview:large, max-snippet:-1` on every
  indexed page) become the site's robots defaults; `max-video-preview` has no Hatamoto setting.
  The same read lists the Google Tag Manager and Google Analytics 4 IDs that the home page and the post load.
  They are not copied: the report names them and links to Settings > Tracking. With the live read off (`--no-seo-live`
  or the wizard switch), or when the home page cannot be read, the report says the tags were not checked. A site
  with none shows no line. `--json` carries them as `analytics`.
- **Settings file** (the wizard's file field, or `--seo-file`): a Rank Math settings `.json`, a Yoast export, an All in One SEO or SEOPress
  settings `.json`, or a TSF settings `.json`; other formats are refused. Yoast shows its export as text, so the
  options page also takes the text pasted into **Or paste the settings text** (same parser, same cap; a file and a
  paste together are refused). The options page names where each plugin keeps its export. All in One SEO and SEOPress nest their
  options: only the paths the mapper uses are read (never a licence or API key), a noindex or nofollow only where it
  differs from the plugin's default, and a SEOPress module that is switched off is skipped. Up to 1 MiB. It is data only, never executed; its values are read, only the mapped values
  are kept and nothing from the file is stored. A **Resume** does not carry it: upload it again (or pass `--seo-file` again).

Plugin option names are matched on a best-effort basis; an option a plugin version renamed is listed as not
mapped rather than guessed.

On an empty site the SEO plugin's organization name replaces the WordPress title as the site name, which page
titles end with; its **Applied** row is labelled "Site name (from the organization name)" and its value names the
WordPress title it replaced, so the owner can change it back under Settings > General.

When the live read finds category, tag or other term archives in the old sitemap, the taxonomy sitemaps
(**Settings > SEO > Sitemap**) are turned on, so those archives stay in the sitemap.

The report's "SEO settings" card lists **Applied** rows on an empty site. On a site with content nothing is
written: the same rows appear as **Would change**, so an existing site's SEO settings never change. **Not mapped**
lists what the owner set that has no Hatamoto equivalent (for example Rank Math's Local SEO, when a value differs from
the plugin's own default). Options the new site needs nothing for are not listed: noindex on date archives and 404
pages (there are no date archives, and a missing page answers 404), the IndexNow key (Settings > SEO makes a new one)
and the defaults of the plugin's redirection module. A value that fails validation is
listed there with the reason.

The organization logo and the default share image usually live in the old site's media library. The SEO step runs
before the media step, so they are set from the imported copies once the media step has run: the share image in the
SEO settings, the logo in the site settings (which the organization graph prints) when the site has no logo yet. With
files switched off they are listed under **Not mapped** with the reason.

## Limits

Languages other than the site language are imported but not linked as translations, get no redirects and are served only once their locale is public (see the language row above); Elementor and Divi layouts become builder pages (Elementor exact from a WXR file, approximated over REST), WPBakery content is converted but its layout is not (rows shown on one device only are kept and hidden on the other), and Avada, Beaver Builder and Bricks keep the text and the page is listed for review;
forms come across from Contact Form 7, Gravity Forms, WPForms and Ninja Forms (read over REST where the plugin exposes them, from an uploaded export file, from the WXR file, or rebuilt from the public page) and from Elementor Pro forms in a WXR file, and Formidable, Fluent Forms, Forminator, Everest Forms, MetForm, MC4WP, Kadence Blocks and Spectra forms, and forms of other plugins, are not converted but reported; ACF comes from a WXR file only; WooCommerce, events and other plugin data are not imported; comments come from a WXR
file only; Rank Math, SEOPress, All in One SEO and Slim SEO data over REST are read from each page's `<head>`
(published items only), Yoast's from its REST field. The SEO Framework's per-item title, description,
canonical, noindex and social image come from a WXR file (`_genesis_*` and `_social_image_url` post meta); its
title gets the site name added unless the editor ticked "Remove the site title". Sites with plain permalinks (`?p=12`) import, and their
old `?p=` and `?page_id=` URLs are forwarded by the server: a redirect rule matches the path only, so `/` with one
of those keys answers a 301 to the entity the import's id map (`hatamoto_import_map`, kind `entity`) names for that
WordPress id. `?cat=` and `?tag_id=` answer a 301 to the archive of the term the map's kind `term_id` names for the
category or tag id (`category:3`), and `?tag=` and `?category_name=` to the term of kind `term` with that slug
(`post_tag:news`). On plain permalinks the importer does not record a term's or author's old link (`/?cat=3`) as
the archive's old path, which is `/`. Other query URLs (`?m=`, `?author=`) show the home page. The scan says so
(`Report.PlainPermalinks`), the sitemap is read from `?sitemap=index`, and the audit fails a query address that
answers 200. Without a sitemap, the REST source audits the links of the published items, as the WXR source does.

The command prints one comments line in its summary.

## Development: the fixture

`test/wpfixture` seeds a real WordPress (nested pages, dated permalinks, Yoast, gallery, YouTube and Vimeo,
Contact Form 7, an ACF field group on the custom post type, a private post, an author with avatar, a custom post type, menus) for the integration tests.
CI runs it in Docker (`test/wpfixture/docker-up.sh`, job `wordpress-importer`); without Docker,
`test/wpfixture/run-local.sh up` downloads a pinned static PHP and WordPress and serves it with `php -S`.

```sh
test/wpfixture/run-local.sh up
set -a; . ~/.cache/hatamoto-wpfixture/site/wpfixture.env; set +a
cd backend && DATABASE_URL=postgres://... go test -tags=integration -run WordPress -v ./app
```

The tests check, against the fixture, the done criteria: every old URL answers 200 or exactly one 301, no
`wp-content` URL remains, imported SEO titles equal the old pages' own `<title>` (100%), and a re-run adds
no row. They run once from the REST API, once from a WXR export, and once with the permalink structure left
alone so every post redirects.

## From code

```go
deps := wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: "./uploads"}, logger)
src, _ := wpimport.NewRESTSource(wpimport.RESTOptions{ClientOptions: wpimport.ClientOptions{URL: u, User: user, AppPassword: pw}})
dump, _ := src.Load(ctx)                                  // or wpimport.ParseWXR(file, wpimport.WXROptions{})
report := wpimport.Scan(dump, "scan")                     // before writing anything
runner, _ := wpimport.NewRunner(deps, wpimport.NewStore(pool, dump.Site.URL), dump, wpimport.Options{
    Progress: progress,
    Purge:    purge,                                      // your func(ctx): clear rendered pages and sitemaps (server process only)
    Audit:    wpimport.HandlerProber{Handler: srv.Handler()},
})
res, err := runner.Run(ctx, uuid.Nil)                     // a run id resumes
```

The admin import wizard is a UI over this engine (see below).

## The admin wizard

`<admin>/settings/import/wordpress`, owners only, linked from the sidebar and from the setup wizard's "Import from
WordPress" choice (which finishes setup and opens the wizard). Six steps, each a plain page that works
without JavaScript:

1. **Source**: the site's address with a username and application password, or an uploaded WXR file (up
   to 256 MB). The password is sealed (AES-256-GCM, bound to the run, key derived from the server secret) in `hatamoto_import_secrets` so a run can be resumed after a restart, and is deleted when the run
   completes. It is never in a run's options or report, never logged, never audit-logged and never sent back
   to the browser (a form that fails validation comes back without it). An uploaded file is kept under the
   system temp directory (`hatamoto-import/`, mode 0600; a directory owned by another user is refused) until
   the run completes. A run that never completes keeps them for 7 days after it last changed: a sweep (at
   start and hourly) deletes the sealed password and the file of older runs, and of uploads that belong to no
   run; scanning a site again also replaces the older runs' stored passwords. After that, resuming asks for
   the password or the file again. The key is derived from the server secret (`HATAMOTO_SECRET`, or `JWT_SECRET` under its old name): if that secret changes, stored
   passwords become unreadable and the wizard asks again.

   Only one import runs at a time on a site: the wizard's jobs and `hatamoto import wordpress` share a
   database lock, so starting a second one (a double click, another tab, the command line) is refused with
   "another import is running". Stopping an import that is still starting wins: it never runs.
2. **Scan report**: counts, permalinks, SEO plugin, builders, forms, languages, unsupported plugins, shortcodes,
   expected fidelity and the pages that will not import without loss, and whether the target is an empty site
   or a site with content, and what that changes (the two modes above). The scan is a background job too:
   a large site is read for minutes.
3. **Options**: which post types, drafts, menus; media on or off (off imports no file and leaves images out
   of the text, so no `wp-content` URL remains); keep this site's URL patterns or copy WordPress's
   structure (a site with content always keeps its own); leave edited pages alone on a re-import.
   An **SEO settings** card shows the detected plugin, a switch for the live read and an optional plugin settings
   file (Rank Math JSON, Yoast export or TSF JSON, up to 1 MiB; the form is multipart).
4. **Run**: a background job on the server process. The page shows the phase and recent activity and updates
   itself by htmx polling every 3 seconds; without JavaScript a `<noscript>` meta refresh reloads it. Stop
   cancels it (what was imported stays). A run that was running when the server restarted shows as
   *interrupted* and has a **Resume** button; resuming skips finished work like `--resume` does.
5. **Report**: per-item errors, warnings, the redirects created, the URL audit (run in process against this
   site's own handler, every old URL with a link), the **SEO settings** (Applied, or Would change on a site with
   content, and Not mapped), the old URLs a live page already answers, edits that were
   overwritten or kept, a **Comments** card (counts by status, commenters created, pingbacks skipped with their
   list, author URLs dropped, with a note that comments remain off), and the pages to review, each linking to its edit screen. **Re-sync** opens the Source
   step prefilled with the address and username (never the password).
   A finished report with media failures has a **Retry failed media** button: it fetches only the files that failed
   (for example after raising the limit in Settings > Media), maps them so a re-sync reuses them, leaves imported
   pages, terms, menus and redirects alone, and updates the report. Alt text and captions of retried library files
   are not restored.
6. **Pick your look**: opens from the report's "Pick your look" button when the run read a design. It shows what
   was matched ("We matched your old site (Astra)": colours, fonts, header, footer and what was approximated)
   and up to four themes as cards: the Starter theme first and preselected ("Matches your old site"), then up to
   three alternatives ranked on the profile (dark or light, blog or business, and themes that declare the
   settings contract). **Preview** opens the home page in an installed theme on this site's own content; a theme that is
   not installed yet shows a link to its public demo instead. Choosing a theme installs it from the registry
   when missing, saves the matched settings if the theme declares them, and only then makes it the live theme,
   so a failure leaves the current theme alone and says why. **Keep current theme** changes nothing. If the
   Starter theme cannot be installed (the registry is unreachable or does not list it), the step says so, keeps
   the current theme and offers the alternatives, if any; the matched look stays saved with the run,
   and **Apply matched look** on the Themes page (a notice shown while a finished import has a saved look)
   opens the same step later.

The wizard cannot lift the engine's private-host guard: the source is fetched through the same SSRF guard as
plugin `http.fetch`, and nothing a request carries can turn it off. `--allow-private-hosts` exists on the
command line only (a site you control on a private address is imported from the CLI).

Every wizard action (scan, start, resume, cancel, completion) is written to `hatamoto_admin_audit` (who, what,
which run, the options) and to the log.

```sh
# The wizard's end-to-end test, against the fixture and a scratch database it migrates itself:
test/wpfixture/run-local.sh up
set -a; . ~/.cache/hatamoto-wpfixture/site/wpfixture.env; set +a
cd backend && DATABASE_URL=postgres://... go test -tags=integration -run WordPressWizard -v ./internal/server
```
