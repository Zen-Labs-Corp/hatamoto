# Themes: server-rendered public site

Compatibility promises for everything on this page: [STABILITY.md](../STABILITY.md).

Hatamoto can render the public site itself. The Go binary reads stored pages,
builds a `PageView` and renders it through an `html/template` theme. The result
is a complete HTML document with a small, stable set of `data-hm-*` markers so
an editor (the admin canvas) can map every visible piece of text back to the
JSON field it came from.

Rendering is always on in the `hatamoto` binary: the root HTML routes are
registered at boot next to the JSON API.

- [Directory layout](#directory-layout)
- [Per-schema layouts and entity data](#per-schema-layouts-and-entity-data)
- [Template funcs reference](#template-funcs-reference)
- [Template hierarchy](#template-hierarchy)
- [Installing and activating themes](#installing-and-activating-themes)
- [Section schemas](#section-schemas)
- [Marker contract v1](#marker-contract-v1)
- [Theme endpoint](#theme-endpoint)
- [Preview endpoint](#preview-endpoint)
- [Plugins](#plugins)
- [Writing and submitting a theme](#writing-and-submitting-a-theme)
- [Interactivity](#interactivity)
- [Static mode](#static-mode)
- [Headless mode](#headless-mode)
- [Known gaps](#known-gaps)

## Directory layout

```
my-theme/
  theme.json            name, version, settings_schema, optional screenshot
  layouts/
    base.html           the document shell; defines blocks
    page.html           defines "content"; the last fallback of every kind
    single.html         optional: a single entity; single-<schema>.html for one schema
    home.html           optional: the homepage
    archive.html        optional: a schema archive; archive-<schema>.html for one schema
    archive-release.html  shipped in the default theme: the changelog, see below
    taxonomy.html       optional: a category/tag page; taxonomy-<kind>.html for one kind
    author.html         optional: an author page
    search.html         optional: /search
    404.html            defines "content" for not-found
    comment-confirm.html  optional: the page behind the comment confirmation link, see Comments
    comment-signin.html   optional: the comment sign-in and sign-out page, see Comments
    error.html          defines "content" for 5xx
  partials/
    head.html header.html nav.html footer.html section.html scripts.html
    plugin-assets.html  optional: the plugin-head / plugin-body slots (default theme has them)
    comments-list.html comments-item.html comments-form.html
                        optional: the comment thread, one comment and the comment form;
                        each is overridden on its own, see Comments
  sections/
    hero.html           defines "section-hero"
    faq.html            defines "section-faq"
    ...
  schemas/
    hero.json           JSON Schema (subset) for the section's content
    ...
  assets/
    css/base.css        bundled first, then every other css/*.css (wp-compat.css, blog.css, docs.css), then css/sections/*.css
    css/sections/hero.css
    js/hm.js
    comments.css        optional: styles of the comment partials, see Comments
    sitemap.xsl         (optional) stylesheet for /sitemap.xml
    screenshot.webp     (optional) the preview image named by theme.json "screenshot"
```

Rules the engine enforces when it loads a theme (a theme that breaks them is
rejected; the previous good version keeps serving):

- `layouts/base.html`, `page.html`, `404.html`, `error.html` (the embedded default theme supplies the rest), and the partials `head`, `header`,
  `nav`, `footer`, `section`, `scripts` must exist.
- **Smoke render.** An installed theme that loads is also trial-rendered
  against a fixture view of every layout kind (page, single, home, archive,
  taxonomy, author, search, 404, error). If any of those fails to execute (a
  partial called with the wrong argument, a missing field), the error is logged
  and the engine serves the embedded **default theme** instead of returning a
  500 on every page. Installing or activating a theme runs the same check up front
  and refuses one that fails it, so this is only a safety net. Files that
  fail to *parse* still reject the theme as above.
- A file in `layouts/` that is not a layout name (an old `layouts/<schema>.html`)
  is logged as a warning and ignored.

**Partial contract (compatibility).** The default partials `nav`, `nav-items`
and `nav-link` accept both call styles, so overrides written for either keep
working: `{{template "nav" .Site.Nav}}` / `{{template "nav-link" .}}` (a
`[]NavItem` / `NavItem`) and `{{template "nav" dict "Items" .Site.Nav "Path" .Path}}`
/ `{{template "nav-link" dict "Item" . "Path" $.Path}}`. The dict form marks the
link for the current path `aria-current="page"`. In an override use the
`navctx` and `navlink` funcs to normalise either shape.
- Every `sections/<type>.html` must `{{define "section-<type>"}}`. `<type>` is
  `[a-z][a-z0-9_]*`. A section type is available when its template exists;
  its schema is `schemas/<type>.json`.
- Templates are `html/template`: values are escaped for their context. Do not
  build `data-hm-*` attributes by hand; use the helper funcs below.

A section template receives the prepared section as dot:

| Field | Meaning |
| --- | --- |
| `.Content` | the section's `content` map, sanitised, with `x-hm-alias` names mapped to canonical names |
| `.ID`, `.Type`, `.Title` | stored section identity |
| `.Page` | `.Forms` (form definitions by slug), `.Path`, `.Submitted`, `.FormError`, `.PageNum`, `.Params`, `.Strings`, `.Links`, `.Site` (the site details layouts read as `.Site`, menu in `.Site.Nav`), `.Kind` (the resolved page kind: `single`, `home`, `archive`, `taxonomy`, `author`, `search`, `notfound` or `page`; a view without a kind resolves to `single` for an entry and `page` otherwise, so it can differ from a layout's raw `.Kind` there) |

Template funcs available to every theme: `hmsec`, `hmf`, `hment` (markers),
`cta`/`safeurl`/`safeHref` (validated hrefs; `http`, `https`, `mailto`, `tel`,
`sms` and relative only), `telHref`, `imgsrc`, `embedAllowed`, `dict`, `list`,
`seq`, `join`, `default`, `hasPrefix`, `year`, `heading`, plus `sanitisedHTML`,
`formatDate` and `readingTime` (see
[Per-schema layouts and entity data](#per-schema-layouts-and-entity-data)),
the arithmetic, string and JSON funcs, `sanitisedSectionHTML`, `pageNum`, `queryParam`,
`query` and `attrValues` (see [Template funcs reference](#template-funcs-reference)).

## Schema impact scan

Before an owner saves a change that removes, renames or retypes a content type's field, or makes one required, the type editor lists the template lines that read that field, and `hatamoto schema impact` prints the same list ([CLI.md](CLI.md#schema-impact)). The owner has to tick a box to save a change like that.

The scan reads every `*.html` file of the built-in theme, the installed themes and the installed plugins, and looks for:

- `.Attrs.<name>` and `index .Attrs "<name>"`. In `layouts/single-<slug>.html` and `layouts/archive-<slug>.html` these belong to that type, and the report says the template **uses** the field. In any other file the type is unknown, and the field is listed as **may use**, only for a breaking change.
- `attrValues "<slug>" "<name>"`, and a query on one line that has `"schema" "<slug>"` with `"attr" "<name>"` or `"order" "attr:<name>"`.

It is a text scan, not a template parse. It does not follow variables: after `{{$a := .Attrs}}` the line `{{$a.venue}}` is not found. Files over 1 MiB are skipped. To keep a line out of the report, put `hm:schema-impact ignore` on it, in a comment such as `{{/* hm:schema-impact ignore */}}`; to keep a whole file out, put `hm:schema-impact ignore-file` anywhere in it.

## Per-schema layouts and entity data

A theme can render an entity from its own data instead of from
the page's sections, for example a blog post.

**Layout selection.** See [Template hierarchy](#template-hierarchy). A
schema-specific layout is `layouts/single-<schema-slug>.html` (the old
`layouts/<schema-slug>.html` is no longer read). The name must match
`[a-z][a-z0-9_-]*`; it must `{{define "content"}}` like the other layouts, and a
broken one rejects the theme version like any layout. A schema slug that is not
a valid name falls back down the chain. The slug is only used as a lookup key,
never to build a path.

**Layout data.** Besides the fields above, layouts of entity pages see:

| Field | Meaning |
| --- | --- |
| `.Attrs` | `map[string]any` deep copy of the entity's attributes, without `page_sections` (already in `.Sections`). Numbers are `float64`. Strings are plain text: the template escapes them. Missing keys read as empty |
| `.SchemaSlug` | the entity's schema slug |
| `.PublishedAt`, `.UpdatedAt` | `time.Time`; zero when unknown |
| `.Related` | `func(limit int) []RelatedItem`, see below |
| `.Series` | `func() *SeriesView`, see Series below |
| `.PostsByAuthor` | `func(limit, page int) PostsPage`, see Posts by author below |
| `.Forms` | `map[string]FormView` by form slug: every active form (inactive and archived forms are absent), so a layout can embed one without a contact_form section, e.g. `{{with index .Forms "listing-enquiry"}}...{{end}}`. Same shape as section `.Page.Forms`. Forms load only when a base, partial, layout or theme section (other than contact_form, which loads its own form) mentions `.Forms`; a section that reads `.Page.Forms` gets the same map |
| `.PageNum` | `int`: the request's `?page=N`, 1 when absent or not a positive integer, clamped to 1..1000 |
| `.Comments` | `*CommentThread`: the public thread of this entity; nil when comments are off, hidden or in a preview, and the theme then prints nothing. See [Comments](#comments) |
| `.CommentCount` | `int`: approved comments on this entity |
| `.CommentsOpen` | `bool`: the form is shown (the entity is open, not closed) |
| `.CommentForm` | `*CommentForm`: the form values; nil when the entity is closed. See [Comments](#comments) |

Authors: `.Entity.Author` is the entity's **byline**: the person it credits
(`byline_person_id`, an entity of the `person` type; see Authors below), the
site organisation (`byline_org`: `.IsOrg`, `.Name` is the site name, no `.URL`),
else a plain `.Attrs.author` / `.Attrs.author_name` string (no link, no bio); it
is never the account that created the entity. `.Entity.Author.URL` is set only
when the person has made their profile public and the entity's schema has an
archive (see Routes), otherwise the name is shown unlinked. `author_entity_slug`
stays raw; core does no lookup.
Drafts never reach `.Attrs` on the public site; the admin preview fills it from
the posted attributes. The preview of a draft with no public route still sets
`.Entity` (title, schema, excerpt, image, attributes and dates from the posted
draft), but without `.Terms`, `.Author` or `.URL`, so guard those.

**Funcs.**

- `sanitisedHTML v`: rich text (a TipTap body such as `.Attrs.content`) run
  through the rich-text sanitiser, with `data-hm-*` stripped. This is the only
  way attribute HTML is emitted unescaped. A missing or non-string value gives
  an empty string.
- `formatDate t layout`: `t` is a `time.Time`, `*time.Time` or an
  RFC3339 / `2006-01-02` string; `layout` is a Go time layout
  (`"2 January 2006"` gives `13 October 2026`). Zero or unparseable values give
  `""`. Month and weekday names are English: Go has no localised names.
  Dates print in the value's own zone, which is UTC for stored timestamps, so
  a post published at 22:00Z on the 13th prints the 13th. Pass an optional
  IANA zone as a third argument to convert first:
  `formatDate .PublishedAt "2 January 2006" "Australia/Sydney"` gives
  `14 October 2026` (an unknown zone is ignored). Use this to match
  `toLocaleDateString('en-AU')` output in a browser or server set to Sydney time.
- `readingTime v`: whole minutes (200 words per minute) of an HTML string's
  text, at least 1 for any text and 0 for none. Add your own " min read".

**Related.** `{{range call .Related 3}}...{{end}}` lists other published
entities of the same schema, newest first, excluding the current page. The limit
is clamped to 1..12. It runs lazily: pages that do not call it run no query, and
the result is cached with the page. Each item is a `RelatedItem`, the card view
shared by `recent`, `related`, `query`, `refs` and the archive, taxonomy, author and
search listings: `ID` (the entity id; empty on scheduled items and on items from a plugin data source), `Title` (`attributes.title`, else the entity name), `Name` (the
entity's own name), `URL`, `Excerpt`, `Image`, `Category` (strings),
`PublishedAt` (`time.Time`), `Author` and `AuthorURL` (set by listings and
`query`; empty on `related`), `WordCount` and `ReadingTime` (of
`attributes.content`, counted like `readingTime`; 0 without content) and `Attrs`
(a read-only `map[string]any` copy of the entity's attributes **without**
`content` and `page_sections`, so a card stays light; numbers are `float64`,
strings are plain text the template escapes).
`.Related` is never nil in a layout: it
returns nothing on archive, 404, error and unsaved-preview views, so `call` is
always safe, including in a partial shared with those layouts. The query runs
at most once per render, however many times or with whatever limit it is
called. If it fails, the page is served without the block but is not cached.

- *Staleness.* Rendered pages are cached for `HATAMOTO_PAGE_CACHE_TTL` (default
  5 minutes, or the lifetime saved in Admin > Settings > Performance) and every cached page is cleared on entity create, update,
  publish, unpublish and delete, including a scheduled publish by the worker, so
  the list is current as soon as the change is saved (see
  [Page cache](#page-cache)).
- *Scope.* The list is not filtered beyond the schema (and its aliases): it
  suits schemas such as blog posts.

**Series.** `{{with call .Series}}...{{end}}` returns the editorial series
named by the entity's `series_slug` attribute, or nil (no `series_slug`, or no
such posts). It holds what a series listing
returned: `Slug`, `Name` (the `series` attribute), `Total` (the `series_total`
attribute: numbered parts, the index not counted), `IndexURL` (empty until the
index is published) and `Parts` ordered by part number. Each part has `Title`,
`URL`, `Part`, `Index` (part 0, the series index page), `Published` and
`PublishDate` (`time.Time`). Published **and scheduled** posts of the entity's
schema (and aliases) are listed so an index can show what is coming, but only
published parts have a `URL`: guard links with `{{if .Published}}`, never link
a part with an empty `URL`. Same laziness, memoisation and failure rule as
`.Related` (a failed query serves the page uncached). Never nil in a layout.

**Posts by author.** `{{with call .PostsByAuthor 12 .PageNum}}...{{end}}` on a
team-member entity page lists one page of published `blog` posts (schema and
aliases) written by that member, newest first. `limit` is clamped to 1..100 and
`page` to 1..1000; pass `.PageNum`. It returns `Items` (`RelatedItem`s, same
fields and rules as `.Related`; `Author` and `AuthorURL` are empty), `Total`
(all matches), `Page` and `Pages` (at least 1). A post is by the member when
its `author_entity_slug` equals the entity's slug; else when `author` is an
object whose `slug` equals the slug or `name` equals the entity's name; else
(no author object) when `author` is a string, or `author_name`, equals the
entity's name. Pagination links are yours to build (`?page=2`); in a static export a link whose only query key is `page` is mapped to the exported listing page. It is lazy and
memoised per (limit, page) per render; a failed query serves the page uncached.
A page past the last one gets empty `Items`. Only the call whose
page is the request's own `.PageNum` (2 or more) makes `?page=N` a cache key,
and a `.PageNum` past the last page is a quiet 404, as for a paged `query`
loop; a constant page (a sidebar) never does.
Without an entity slug it returns an empty page.

```gotemplate
{{define "content"}}<article>
  <h1>{{.Attrs.title}}</h1>
  <time>{{formatDate .PublishedAt "2 January 2006"}}</time>
  {{readingTime .Attrs.content}} min read
  {{sanitisedHTML .Attrs.content}}
  {{range call .Related 3}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
</article>{{end}}
```

### Comments

When an owner turns comments on, entity pages carry `.Comments`, `.CommentCount`,
`.CommentsOpen` and `.CommentForm`. Nothing is added to a page when comments are
off, so a theme that never mentions them renders exactly as before. The default
theme prints the form first and the thread below it, newest first by default.
It works with JavaScript off: the form is a plain `POST`.

**Partials.** Three partials, each in its own file and each overridable on its
own (a theme file with the same name wins over the embedded default):

| File | Defines | Data |
| --- | --- | --- |
| `partials/comments-list.html` | `comments/list`: the count, the `<ol id="hm-comments-list">` and the older/newer pager | the page data |
| `partials/comments-item.html` | `comments/item`: one comment and, recursively, its replies | `dict "Item" <CommentItem> "Strings" $.Strings` |
| `partials/comments-form.html` | `comments/form`: the notice or error, the form, or the "closed" line | the page data |

`CommentThread` has `Items` (top-level `CommentItem`s, each with `Replies`),
`Total`, `Page`, `Pages`, `PrevURL`, `NextURL`, `Notice`, `Error` and `Newest`.
`CommentItem` has `ID`, `Author`, `IsSiteAuthor`, `Body` (already sanitised HTML,
print it as is), `CreatedAt`, `Depth`, `Replies`, `ReplyURL` (empty at the
maximum depth), `Own`, `Editable`, `EditAction`, `DeleteAction` and `Dead`.
`Dead` is true for a comment a plugin marked dead. Unless the viewer may read it,
`Author` and `Body` are empty, so an override prints the `comment_dead` string
(default `[dead]`) instead of the name and text, adds the class
`hm-comment--dead` to the item and offers no `ReplyURL`; its `Replies` still render.
When the viewer may read it, `Author` and `Body` are filled and `Dead` stays
true, so show the text with the `comment_dead` marker.
`Notice` is a code, `check_email` or `posted`. `Error` is a code, `body_empty`,
`body_long`, `name`, `email`, `email_domain` or `closed`. The theme maps the codes
to its own text; the default strings are the `comment_*` and `comments_*` keys of
`theme.json` `strings`.

**Putting the section in a layout.** The default `article` partial already
includes the section. A theme whose own layout does not call `article` adds it
where the thread should go:

```gotemplate
{{with .Comments}}<section id="hm-comments">
  <h2>{{t $ "comments_title"}}</h2>
  {{template "comments/form" $}}
  {{template "comments/list" $}}
</section>{{end}}
```

**The `ago` func.** `ago t` gives a coarse age as `{Unit, N}`: `Unit` is `now`,
`min`, `hour`, `day` or `date` (older than 30 days: print the date yourself),
and `N` is the count for the first three. The theme chooses the words.

**Form contract.** The server fills the form per visitor, so a theme overriding
`comments/form` must keep these rules or posting stops working:

- Keep the attribute `data-hm-cform` on the `<form>`. It marks the form for the
  server; without it the form keeps the cached placeholders and a post is
  silently dropped.
- Print `.Token`, `.Body`, `.Name`, `.Email` and `.Honeypot` of `.CommentForm`
  verbatim. `.Token` is the value of the hidden field `hm_ct`. The other four
  are the field names, and they change on every page view: use each one as both
  `id` and `name`, and point the `<label for>` at it. The field `parent` is
  static and carries `.ParentID`.
- Keep the honeypot field (`.Honeypot`) in the form, hidden from people.
- Keep `{{block "comments/form-extra" .}}` between the body field and the
  submit button. The default block holds the reply opt-in checkbox, named
  `.Extra` (use it as both `id` and `name`; it changes on every page view like
  the other field names). A theme may override the block or drop it, but then
  nobody can opt in to reply mail. Inside the block `$` is the `CommentForm`,
  so `t` prints the theme's default text for `comment_notify_replies`.
- `.BodyValue`, `.NameValue`, `.EmailValue` and `.Notify` of `.CommentForm` are
  optional and set only when a fixable error sends the form back. Print
  `.NameValue` and `.EmailValue` verbatim as the input's `value` attribute and
  `.BodyValue` verbatim as the textarea content, each only when set
  (`{{with .NameValue}} value="{{.}}"{{end}}`), and add `checked` to the reply
  opt-in when `.Notify` is true. They hold placeholders that the server swaps
  for the HTML-escaped values, so they are safe only inside a double-quoted
  attribute value or as element text (the textarea); never print them
  unquoted, in a script or in a URL. A theme that omits them still works; its form comes
  back blank.
- Never add a website or URL field. Comments have none.
- **Locked form.** When a plugin fixes the commenter name (`.CommentForm.Locked`),
  the form shows a state line instead of the name and email inputs. Keep the
  three lines and the body switch of the default partial; the server swaps
  each slot per visitor, and exactly one line is visible:
  `__hmcf_hnamed__` (line shown when signed in with a known name),
  `__hmcf_hin__` (signed in, no name known yet), `__hmcf_hout__` (not signed in)
  sit in attribute-name position and become `""` or `hidden`; `__hmcf_boff__`
  sits on the textarea and becomes `""` or `disabled`; `__hmcf_who__` sits in
  text position (inside the named line) and becomes the HTML-escaped name.
  Never print them anywhere else. `.CommentForm.SignInURL`
  (`/-/comments/signin`) is the sign-in and sign-out page; a theme may link to
  it from anywhere. A theme without these slots shows no state lines.
- `.Comments.Error` also has `sign_in` (the visitor is not signed in) and
  `draft` (the plugin refused or could not supply a name). For `draft` print
  `.Comments.ErrorText` when set (plain text from the plugin, escaped by
  `html/template`) and the theme's own text otherwise.
- `data-hm-captcha` marks where a captcha widget goes when the owner enabled one
  (`.CommentForm.Captcha` is set).

**The confirmation page.** The link in the confirmation email opens a page
rendered with `layouts/comment-confirm.html`, which defines `content` and reads
`.CommentConfirm` with `Invalid` (the link expired or was used), `EntityTitle`
and `Action`. Keep the `<form method="post" action="{{.Action}}">` with a
submit button: a GET never confirms anything. The page is `noindex`, sent
`no-store` with `Referrer-Policy: no-referrer`, and runs no page scripts, so do
not add any.

**The sign-in page.** `/-/comments/signin` is rendered with
`layouts/comment-signin.html`, which defines `content` and reads
`.CommentSignIn`: `State` is `form` (ask for the email: input named
`.EmailName`, prefilled with `.Email`, `.Error` set after a bad address),
`sent`, `in` (a sign-out button), `out`, `link` (the mailed link opened: a
sign-in button) or `invalid` (expired link). The states with a button post to
`.Action` and carry `.Token` as the hidden field `hm_ct` when set. The page is
`noindex` and runs no page scripts, so do not add any.

**Styles.** The default theme loads `/theme/assets/comments.css` from the
section, so the comment styles cost nothing on pages without comments. A theme
can ship its own `assets/comments.css` (it replaces the default) or style the
`hm-comments*` and `hm-comment*` classes in its own bundle.

**Own comments.** A visitor sees their own comments that are not public yet, and
their own approved comments for 15 minutes with `Editable` set. The default
item partial then shows an edit form (a `body` field posted to `.EditAction`) and
a delete form (posted to `.DeleteAction`).

## Template funcs reference

Every func is generic (nothing here knows a site, a language or a schema) and
fail-open: bad input gives a zero value, never a failed render. None returns
trusted markup except `sanitisedHTML`, `sanitisedSectionHTML`, `hl`, `hlrich` and
`heading`, so `html/template` escapes every other result.

**`heading level text`** returns `text` as an `<hN>` element: `heading 2 .Content.title`
gives `<h2>Title</h2>`. The level is clamped to 1-6 (a missing or non-numeric level
is 1), the text is HTML-escaped, and a value that is not a string gives an empty
heading. A rich-text value (`template.HTML`, as a `richtext` or `html` field gives) is
reduced to plain text first. The only markup is the fixed tag, with no attributes, so
the canvas shows no inline-edit marker for it; write the tag by hand when a heading
must be editable in place. Use it for a heading
level that comes from a variable or a field, instead of `<{{$tag}}>` (which
`html/template` escapes into visible text) or an `if`/`else` chain. It is for element
context only; inside an attribute `html/template` strips the tags.

**Arithmetic** (integers; arguments may be ints, floats (truncated) or numeric
strings, anything else counts as 0; operands are clamped to about ±2·10⁹ so a
result never wraps): `add a b`, `sub a b`, `mul a b`, `div a b` (truncates
toward zero), `mod a b`. **`div` and `mod` by zero give 0.**

**Strings.** The subject comes first, like `hasPrefix`. Numbers are accepted
where a string is expected; other values (`nil`, maps) read as `""`.

| Func | Result |
| --- | --- |
| `lower s`, `upper s` | case-mapped string |
| `trim s` | surrounding whitespace removed |
| `trimPrefix s p`, `trimSuffix s p` | `s` without the prefix / suffix when present |
| `contains s sub`, `hasSuffix s p` | `bool` (`hasPrefix s p` already exists) |
| `replace s old new` | every `old` replaced by `new` |
| `split s sep` | `[]string`, at most 1000 parts (an empty `sep` splits into characters) |
| `atoi v` | `int` from a string, number or `nil`; anything unparseable is `0` |

**`fromJSON s`** decodes a JSON string (for example the text a plugin template
func returns, which is always a string) into `map[string]any`, `[]any`,
`string`, `float64`, `bool` or `nil`. Input over 1 MiB, empty input and invalid
JSON give `nil`. `{{with fromJSON (plugin_x_rows .Path)}}{{range .}}...{{end}}{{end}}`.

**`localeURL page path`** gives a site-relative link the page's locale prefix:
`{{ localeURL . "/contact" }}` prints `/fr/contact` on a page of the locale
served under `/fr`, and `/contact` on a one-locale site or on a locale served
without a prefix. The page comes first, like `t`: pass `.` in a layout or a
page-level partial, and `$.Page` (or the page you were passed) inside a section
partial, where `.` is the section. A dict with a `Segment` key also works, but it only knows that one segment: it
skips the shared-path check (`/media/...` would get a prefix) and the other
locales' segments. Pass the page when you can. The
result goes through the same URL check as `cta`, so a `javascript:` or `//host`
value prints `#`. Anything else for the page prints the path unchanged.

| Input | Result on a page under `/fr` |
| --- | --- |
| `/contact` | `/fr/contact` |
| `/contact?x=1#a` | `/fr/contact?x=1#a` (query and fragment kept) |
| `/` | `/fr` |
| `https://example.org/a`, `//example.org`, `#top`, `mailto:a@example.org`, `tel:+100`, `?q=1`, an empty or relative value | unchanged |
| `/fr/contact`, `/es/contact` (already starts with any configured locale segment) | unchanged |
| a shared path: a route of its own (`/media/...`, `/api/...`, sitemap files) or a path that only locale-neutral schemas serve | unchanged |

Rich-text bodies are not rewritten: link them with the locale in the editor.

**`pageNum .`** is the request's `?page=` as an `int`: 1 by default, clamped to
1..1000, on every view (pass `.` or `$`; inside a section pass its own `.`, which
carries the page number too). Pair it with `query`:
`query (dict "schema" "blog" "page" (pageNum .))`. A request whose only query
is `?page=N` (N 2..1000) is cached per page when a paged `query` or
`.PostsByAuthor` reads it; any other query string is never served from or
stored in the page cache. Tracking parameters (`utm_*`, `gclid`, `fbclid`,
`mc_cid`, `mc_eid`, `msclkid`, `dclid`, `_ga`, `_gl`, in any case) are removed
first, so `?utm_source=x` shares the page's cache entry and
`?utm_source=x&page=2` that of `?page=2`.

**`queryParam . "name"`** is the first value of the request's query parameter
`name` as a string, cut to 200 bytes, `""` when absent. It works on every view
and, with the section's `.`, inside sections. It is only read: a request with a
query string is never served from or stored in the page cache, so a theme can
branch on it (for example `?days=7`) without a cache key. Tracking parameters
return `""`: the browser reads attribution, not the server. Never put the value
in markup unescaped (html/template escapes it).

**`query dict`** lists published entities on any view (an archive is not
required) and returns `{Items []RelatedItem, Total, Page, Pages, Limit int}`.
Only `schema` is required:

| Key | Meaning |
| --- | --- |
| `schema` | schema slug (its aliases are included) |
| `attr` + `eq` | `attributes[attr]` equals `eq`: a string, or a number or boolean spelled the same (`"eq" "3"` matches `3`). `attr` without an `eq` key requires the attribute to exist. With an `eq` key the test is always equality: `"eq" ""` matches the empty string only, `"eq" true` the JSON boolean, and a nil `eq` (for example `.Attrs.missing`) matches nothing, so guard optional values with `{{with}}`. An attribute holding a list (for example checkbox choices) matches when the list contains the value: `{{query (dict "schema" "post" "attr" "topics" "eq" "news")}}`. Keys are `[A-Za-z0-9_-]`, at most 64 |
| `ref` + `ref_to` | entries whose reference attribute `ref` (a list or a single value) holds the entry id `ref_to`: `{{query (dict "schema" "episode" "ref" "guests" "ref_to" .EntityID)}}` on a page (`PageView` has no `ID`), or `.ID` inside a `range` over cards. Combines with `attr`/`eq`. A nil or empty `ref_to`, a missing `ref`, or `ref` without `ref_to` gives an empty result (never an unfiltered one). The id is compared in its canonical lowercase form, so ids stored in another spelling (for example uppercase) do not match |
| `author` | person slug (a `person` entity; see Authors). A person who is not public matches nothing |
| `term` | `"<kind>:<slug>"`, e.g. `"category:news"` |
| `order` | `-published_at` (default), `published_at`, `name`, `-name`, `attr:<key>`, `-attr:<key>`, `popular_7`, `popular_30`, `popular_90` (most pageviews over that many UTC days, today included, the newest filling the gap; see `popular` below; only the first 100 rows of the list are served; a failed lookup gives the newest and the page is not cached), `manual` (the position set on the Reorder page, ties by creation date then id; opt-in, the default is unchanged). Positions count among siblings of one type, parent and language, so `manual` is only meaningful within one of those sets: combine it with a `parent` or term filter, since a mixed list interleaves the sets. Attribute order sorts numeric values as numbers (so part 2 precedes part 10), then other text; entities without the attribute come last |
| `range_attr` + `range_min` / `range_max` | keep entities whose numeric attribute `range_attr` is at least `range_min` and below `range_max` (either bound may be omitted); entities whose value is not a number never match. `range_attr` follows the key rules of `attr`; an invalid key gives an empty result |
| `limit` | 1..100, default 12 |
| `status` | `published` (default) or `published+scheduled`: scheduled items are listed for a "Publishing <date>" row and carry only `Name`, `Title`, `Schema`, `PublishedAt` and, in `Attrs`, just the `attr` filter key and the `attr:<key>` order key (so a series part number is available). `URL`, `Excerpt`, `Image`, `Category`, `Author`, `AuthorURL`, `WordCount`, `ReadingTime` and every other attribute are empty, so embargoed content never leaks. Drafts and archived items never appear; any other value means `published` |
| `page` | 1..1000 and at most `Pages`: a page past the end returns the last page |

An unknown `author`, a `term` that does not exist or is malformed, an invalid
`attr` key and an unknown schema give an empty result (never an unfiltered
one), with `Page` and `Pages` 1. Items are base published rows only (never
drafts, archived or variant rows; scheduled ones only with `status`) and carry the `RelatedItem` fields above,
including `Author`. Cost: one `COUNT`, one `SELECT` of the page, one batched
author lookup and, only for schemas whose URL pattern uses `{path}` or
`{parent}`, one batched ancestor lookup, whatever the limit (no query per item).
A section that calls `query` runs it on each of the section's two executions,
and the result is not memoised per render: call it once and keep it in a
variable (`{{$r := query ...}}`) rather than repeating the same call. A failed
ancestor lookup counts as a failed query.
Attribute filters use a JSONB containment test, which the GIN index on
`attributes` serves. A failed or timed-out query returns no items and the page
is served but not cached. The result is not cached beyond the page cache.

```gotemplate
{{with .Attrs.series_slug}}
{{$r := query (dict "schema" "post" "attr" "series_slug" "eq" . "order" "attr:series_part" "limit" 20 "page" (pageNum $))}}
{{range $r.Items}}<a href="{{.URL}}">{{.Attrs.series_part}}. {{.Title}} ({{.ReadingTime}} min)</a>{{end}}
{{if lt $r.Page $r.Pages}}<a href="?page={{add $r.Page 1}}">Next</a>{{end}}
{{end}}
```

**`attrValues schema attr limit`** is the distinct non-empty string values of an
attribute across a schema's published entities, as `[]{Value string; Count int}`
sorted by value (`limit` 1..500). Entities where the attribute is missing, empty
or not a string are ignored. One aggregate query.
`{{range attrValues "post" "category" 50}}{{.Value}} ({{.Count}}){{end}}`.
Arguments are converted like `query`'s (a number from JSON works as the limit).

**`sanitisedSectionHTML v`** runs an HTML string through the policy html
sections are sanitised with on save, and emits it unescaped. Use it for markup
a plugin func built (`sanitisedHTML`, the rich-text policy, drops `id`, `style`,
`aria-*` and `data-*`, which such fragments need). It keeps `class`, `id`,
`role`, `style` (rejected when it holds `expression()`, `javascript:`,
`@import`, a non-image `url()` ...), a fixed set of `aria-*`, `data-*`, the
section element set (containers, `details`, `button`, inline `svg`) and
links with `http`, `https`, `mailto`, `tel`, `sms` or relative targets. It
removes `script`, `style` blocks, forms, event handlers, `javascript:` URLs,
`data-hm-*` (renderer markers; content must not spoof them) and iframes off the
allowlist below. A non-string gives `""`.

**Iframe embed hosts.** Both sanitiser policies (rich text and html sections,
on save and in `sanitisedHTML` / `sanitisedSectionHTML`) and `embedAllowed`
keep an `<iframe src>` only for https URLs on an allowed host.
The allowed players come from the providers switched on in Settings > Embeds.
`HATAMOTO_EMBED_HOSTS` is a comma-separated list of host names (no scheme,
port or wildcard) that **adds** hosts on top of them; it no longer replaces
anything. The editor's embed tool produces the player addresses of the enabled
providers. A provider's player keeps its path restriction and any other listed
host may be embedded at any path.
Invalid entries are logged and ignored, and a list with no valid entry adds
nothing, so a typo never opens the policy. The host must be followed by `/`
in the URL, so userinfo (`host@evil`), ports and look-alike suffixes
(`host.evil.test`) do not match. Security reasoning: an iframe is the one
element that can run third-party script inside the page, so the allowlist is
the only gate; it is operator configuration (environment), not editable content,
and it applies at the write boundary and again at render time. `embedAllowed`
additionally accepts Google Maps and OpenStreetMap embeds. Add a map host to the
env list to let editors paste it in content. Changing the variable needs a
restart; content saved earlier is not rewritten, but it is re-sanitised at
render when emitted through the funcs above.

**`navPos items path`** locates a page in a menu tree:
`func(items []NavItem, path string) NavPosition`. `NavPosition` has `.Trail`
(the ancestors, root first, without the page), `.Current`, `.Prev` and `.Next`
(`*NavItem`, nil when absent). Neighbours follow depth-first menu order and skip
items without an `Href`. Paths and hrefs compare after dropping a scheme and
host, the query, the fragment and a trailing `/`. A path not in the menu, or an
empty menu, gives the zero value, so layouts need no guard beyond `with`.

```
{{$pos := navPos (menu "sidebar") .Path}}
{{range $pos.Trail}}{{.Label}} / {{end}}{{with $pos.Current}}{{.Label}}{{end}}
{{with $pos.Next}}<a rel="next" href="{{.Href}}">{{.Label}}</a>{{end}}
```

**`docBody body`** takes the already sanitised `.Body` and returns a `DocBody`:
`.HTML` (the body with a unique `id` on each `h2` and `h3`) and `.TOC`, a list of
`TOCItem` with `.ID`, `.Text` (plain text, escaped by the template) and `.Level`
(2 or 3). Ids are a lowercase ASCII slug of the heading text; repeats get `-2`,
`-3`; an empty slug becomes `section`; `main-content`, `toc` and `top` are never
used. An `id` the heading already has is kept. Empty input gives the zero value.

```
{{$b := docBody .Body}}
<div class="hm-prose">{{$b.HTML}}</div>
<ol>{{range $b.TOC}}<li><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ol>
```

The ids are added when the page renders and are never stored: the rich-text
sanitiser still drops `id` on save, and only layouts that call `docBody` emit
them.

### Text, list and pager helpers

All of these are pure and fail-open: bad input gives the zero value, never an error. None returns `template.HTML` except the `html` key of `toc`, which only accepts `template.HTML` (like `docBody`), so `html/template` still escapes every other result.

**`excerpt s n`** returns the plain text of `s` (script and style blocks dropped, tags replaced by a space, entities decoded, whitespace collapsed) cut to at most `n` characters at a word boundary, with `...` appended when it was cut. `n <= 0` gives `""`.

```
<p>{{excerpt .Body 160}}</p>
```

**`plainText s`** returns the plain text of `s`: tags removed (block tags such as `<p>` become a space, inline tags leave no gap), entities decoded, whitespace collapsed, and `""` when nothing is left. It keeps at most 100,000 characters (longer text is cut, without `...`), and returns a plain string, so `html/template` escapes it for its context.

```
{{$t := plainText .Body}}{{if $t}}<meta name="x" content="{{$t}}">{{end}}
```

**`initial s`** returns the first letter of `s`, upper-cased, or `""` when it has none.

```
<span class="avatar">{{initial .Author.Name}}</span>
```

**`isBlankHTML s`** is true when `s` shows nothing: no text (non-breaking spaces count as blank, script and style are ignored) and no `img`, `iframe`, `video`, `audio`, `embed`, `object`, `svg`, `picture` or `canvas`. Empty input is blank.

```
{{if not (isBlankHTML .Body)}}<div class="hm-prose">{{.Body}}</div>{{end}}
```

**`toc body`** takes a `template.HTML` value such as `.Body` (a plain string fails the render, so untrusted text is never promoted to markup), gives its `h2` headings an id and returns a map with two keys: `html` (the body with the ids) and `items` (a list of `{ID, Text}`). Ids follow the `docBody` rules (slug, `-2`, `-3`, reserved ids skipped, an existing id kept). Only `h2` counts, and headings inside `pre` or `code` are ignored. Empty input gives `html` `""` and no items.

```
{{$t := toc .Body}}
<ol>{{range $t.items}}<li><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ol>
<div class="hm-prose">{{$t.html}}</div>
```

**`groupBy items attr`** groups a slice in first-seen order and returns a list of `{Key, Items}`. `Items` is a slice of the input's own type, so `.Title` still works. `attr` is looked up per element as a map key, then an exported struct field, then an entry of the struct's `Attrs`. The match is exact and case-sensitive (`"Category"` is the field of a listing item, `"order"` an `Attrs` key), and fields promoted from an embedded struct are not looked up. The key is the value as text (`""` when missing). Only the first 1000 elements are used; anything that is not a slice gives no groups.

```
{{range groupBy .Items "Category"}}<h3>{{.Key}}</h3>{{range .Items}}<a href="{{.URL}}">{{.Title}}</a>{{end}}{{end}}
```

**`sortBy items attr ...`** returns a stably sorted copy of a slice (the input is untouched), with the same lookup as `groupBy`. Extra arguments are further sort keys. Two numbers compare as numbers, two times chronologically, anything else as text (a bool is `false` or `true`, so false sorts first), and elements missing the attribute come last. Only the first 1000 elements are used; anything that is not a slice gives nil.

```
{{range sortBy .Items "order" "Title"}}{{.Title}}{{end}}
```

**`pager .Pagination`** returns rows `{Kind, Page, Href, Current}` for a pagination control. `Kind` is `prev`, `page`, `gap` or `next`: the first page, the last page and the current page plus or minus 1 are `page` rows, a `gap` row (no `Page` or `Href`) marks skipped pages, and `prev` and `next` are left out on the first and last page. `prev` and `next` rows carry the target page in `Page` and its URL in `Href`; `Current` is true only on the `page` row of the current page. Like `paginate`, it takes a `*Pagination`; one page, nil or another type give no rows.

```
<nav>{{range pager .Pagination}}{{if eq .Kind "gap"}}<span>...</span>{{else}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{if eq .Kind "page"}}{{.Page}}{{else}}{{.Kind}}{{end}}</a>{{end}}{{end}}</nav>
```

**`videoID url`** returns the id of a YouTube (`watch?v=`, `youtu.be/`, `/embed/`, `/shorts/`, `/live/`, also the `youtube-nocookie.com` host) or Vimeo (`vimeo.com/<digits>`, `player.vimeo.com/video/<digits>`) http or https URL, and `""` for anything else. It does not check the embed host allowlist.

```
{{with videoID .Attrs.video}}<iframe src="https://www.youtube-nocookie.com/embed/{{.}}"></iframe>{{end}}
```

**`percent a b`** returns `a / b` as a whole percent, rounded half up (`percent 2 3` is 67). A zero `b` gives 0.

```
<progress value="{{percent .Done .Total}}" max="100"></progress>
```

**`ago t`** returns `{Unit, N}`, the coarse age of a `time.Time`: `Unit` is
`now` (under a minute), `min`, `hour`, `day` (up to 30 days) or `date`, and `N`
counts minutes, hours or days. Pair it with `t` strings for the wording; see
[Comments](#comments).

## Long-form block classes

The blog editor writes long-form blocks as plain HTML with these classes. The
sanitiser keeps them, and no JavaScript is needed to show them.

| Class | Element | Purpose |
|---|---|---|
| `.hm-fn-ref` | `sup` holding `a#fnref-N` | Footnote marker in the text, linking to the note |
| `.hm-footnotes` | `ol` of `li#fn-N` | The list of notes at the end of the body |
| `.hm-fn-back` | `a` inside a note | Link from a note back to its marker |
| `.hm-pullquote` | `blockquote` | Pull quote, set apart from the running text |
| `.hm-gallery` | `figure` of `figure > img + figcaption` | Image gallery |
| `.hm-gallery--2`, `.hm-gallery--3`, `.hm-gallery--4` | modifier on `.hm-gallery` | Number of columns |
| `.hm-audio` | `figure` holding `audio[controls][src]` | Audio player |
| `.hm-file` | `p` holding `a` and `span` | Download link; the `span` holds `(TYPE, SIZE)`, for example `(PDF, 2.4 MB)` |

The default theme styles them in `assets/css/longform.css`, with design tokens
only. A theme may restyle them in its own stylesheet.

## Device visibility classes

A row or block that should show on one device only carries one of these classes.
They are a public contract: the importer writes them (authors may also add them
to hand-written HTML), and core supplies their rules on every theme.

| Class | Purpose |
|---|---|
| `.hm-hide-desktop` | Hidden above 640px wide (shown on phones) |
| `.hm-hide-mobile` | Hidden at 640px wide and below (shown on larger screens) |

Core adds the rules to the page `<head>` only when the page uses one of the
classes, so a page without them is unchanged. A theme needs nothing. The rules
use `display:none!important`, because imported rows can carry their own display
styles, so a theme that wants to change them must use `!important` too, with a more
specific selector (for example `body .hm-hide-desktop`) and the same media query: core's
rules come after the theme stylesheet, so an equal-specificity rule loses. Site custom
CSS, which loads last, can use the same selector. The rules are not applied inside the page builder canvas, so the
owner can still see and edit a hidden row.

## Template hierarchy

The engine picks the first layout that exists, trying the candidates in order:

| View | Candidates |
| --- | --- |
| entity page | `single-<schema>` then `single` then `page` (a `doc` entity uses `single-doc`) |
| homepage | `home` then `page`; the page chosen as the homepage, when `home` leaves it out: `single-page` then `single` then `page` (see below) |
| schema archive (`/blog`) | `archive-<schema>` then `archive` then `page` |
| term archive (`/category/x`, `/tag/x`, `/genre/x/y`) | `taxonomy-<kind>` (`category`, `tag` or a custom kind) then `taxonomy` then `page` |
| author (`/author/x`) | `author` then `page` |
| search (`/search?q=`, optional `&type=<schema slug>`) | `search` then `page` |
| not found / error | `404` / `error` |

When a page is chosen as the homepage (Settings > General, or a WordPress import of a site with a static front page) and has a body or sections, `/` shows that page whatever the theme. The engine runs the `content` block of the theme's `home` layout with and without a page body and a section; when the output is the same, the layout leaves the page out (a blog front page), and `/` renders through the entity page candidates with `.Kind` `single`. The answer is cached per theme version and theme settings. A `home` layout that prints the page (`{{template "page-body" .}}`, `.Body` or `.Blocks`), always or under one of its settings, keeps `/`.

The default theme ships `archive-release.html`, a changelog layout for a schema
with slug `release` and an `archive_path`. It lists entries inline (not the
12-per-page archive), newest first by the numeric `version_sort` attribute, each
as `<section id="{version}">`. Without `archive_limit` and `archive_groups` it
lists up to 100. With `archive_limit` it lists that many, followed by an "All
releases" line and an "Older releases" list linking every group page. On a group
page (`.Archive.Group` set) it prints the breadcrumb, the group title and
description, a "Jump to" list of the versions (anchors), the other groups and a
link to the archive ("Latest"), then every release of the group by a `query`
with `range_attr`, `range_min` and `range_max`. Attributes: `version`,
`version_sort`, `released_at` (`YYYY-MM-DD`), `channel`, `yanked`, `summary`
and the string arrays `features`, `fixes`, `docs`, `chores` (`docs` and
`chores` share one "Docs / Chores" heading). A group saved as a single string
is rendered as sanitised rich text instead of a list.

An `archive-<schema>` layout for a schema with `archive_groups` serves both the
archive and its group pages: branch on `.Archive.Group`. Group pages resolve to
the same layout candidates, with `.Kind` `archive`.

A theme may omit any of them. Lookup tries all candidates in the highest
layer of the [lookup chain](#installing-and-activating-themes) (the active
theme) before moving to the next layer, ending at the embedded default theme,
which ships every layout. So a theme that only ships `page.html` renders posts
and archives through its own `page.html`, not the default's `single.html`.

**View data.** Every layout receives the fields above plus:

| Field | Meaning |
| --- | --- |
| `.Kind` | `single`, `home`, `archive`, `taxonomy`, `author`, `search`, `notfound` (404 pages) or `page` |
| `.Entity` | entity pages: `.Title`, `.Slug`, `.URL`, `.Schema`, `.Excerpt`, `.Image`, `.Attributes` (same as `.Attrs`), `.Terms` (plus `.Categories`, `.Tags`), `.Author`, `.PublishedAt`, `.UpdatedAt`. Nil on listings |
| `.Body` | `attributes.content` sanitised with the rich-text policy **at render time** (stored content is never trusted); empty when there is none. A post with only `attributes.content` renders from this |
| `.Blocks` | the prepared sections of the page, derived from its `page_doc` (a page without a doc: its legacy `page_sections`) |
| `.Items` | listings: cards with `.Title`, `.URL`, `.Excerpt`, `.Image`, `.Category`, `.PublishedAt`, `.Author`, `.AuthorURL`. An excerpt falls back to the first 200 characters of the content |
| `.Archive` | capped or grouped archives (`archive_limit` / `archive_groups`; the zero value on any other page): `.Limit` (the cap, 0 on a group page: list up to 100), `.Path` (the archive's own URL, localised), `.Group` (the group page being rendered, nil on the archive page: `.N`, `.Label`, `.URL`, `.Attribute`, `.Min`, `.Max` for a `range_attr` query), `.Groups` (every non-empty group, newest first: `.N`, `.Label`, `.URL`, `.Count`, `.Newest`). Such pages have no `.Pagination` |
| `.Pagination` | listings: `.Page`, `.TotalPages`, `.Total`, `.HasPrev`, `.HasNext`, `.PrevURL`, `.NextURL`, `.URL n` |
| `.Term`, `.Author`, `.Query`, `.SearchType` | taxonomy (`.Kind`, `.Slug`, `.Name`, `.URL`, `.Description`, `.Parent`), author (`.Name`, `.Slug`, `.URL`, `.Avatar`, `.Bio`, `.JobTitle`, `.IsOrg`, `.SameAs`, a list of profile links) and search views (`.SearchType` is the schema slug a search is limited to, empty for the whole site) |
| `.Site` | `.Name`, `.Tagline`, `.LogoURL`, `.Language` (the site setting `language`, BCP 47, default `en`; on a site with several public locales it is the locale of the page being rendered, per request; also `<html lang>` and JSON-LD `inLanguage`), `.Phone`, `.Hours` and `.Address` (`.Street`, `.City`, `.State`, `.PostalCode`, `.Country`; the site settings, also emitted in the Organization JSON-LD), `.Settings` (the theme settings object), `.Nav`, `.FooterNav`, `.SocialLinks` |
| `.Business` | the resolved local business of the page's locale (on a one-locale site, the default business when its office switch is on): `.ID` (the locale segment, or the site language on a one-locale site, used in the JSON-LD `@id`), `.Type`, `.Name`, `.TaxID`, `.Phone`, `.Fax`, `.Email`, `.Hours` (the free-text hours note), `.Address` (`.Street`, `.City`, `.State`, `.PostalCode`, `.Country`), `.POBox`, `.Lat`, `.Lng`, `.MapURL`, `.GBPURL`, `.ContactPoints` (`.Type`, `.Phone`, `.Email`), `.OpeningHours` (`.Days`, `.Opens`, `.Closes`), `.SpecialHours` (`.From`, `.To`, `.Closed`, `.Opens`, `.Closes`), `.AreaServed`, `.Currency`, `.PriceRange`, `.GeoRegion`, `.SameAs`, `.Rating` (`.Value`, `.Count`, `.Best`, `.Worst`, `.CountType`), `.VATID`, `.Description`, `.Image` and `.CountryName`; and the extended details: `.Naics`, `.Isic`, `.Duns`, `.Lei`, `.Gln` (identifier codes, strings), `.Founders` and `.Memberships` (lists of `.Name`, `.URL`), `.ParentOrg` (`.Name`, `.URL`; an empty `.Name` means none), `.Brands`, `.PaymentMethods`, `.KnowsAbout`, `.Awards` (string lists), `.BookingURL`, `.OrderURL`, `.MenuURL`, `.ServiceRadiusKm` (a decimal string in kilometres), `.Services` (`.Name`, `.Description`, `.URL`, `.Price`), `.Amenities` (`.Name`, `.Value`; the fixed presets that are set, then custom rows) and `.AcceptsReservations`, `.PublicAccess`, `.FreeEntry` (pointers to a bool: nil is unset, so `{{if .PublicAccess}}` tests whether it is set, and `false` is an explicit no); a contact point also has `.Name`, `.AreaServed` and `.AvailableLanguage`. Each field, including the extended details, is the locale's own value, else the site-wide one (a list replaces the site-wide list as a whole), except the address, which is the locale's whole block. Nil on shared pages and on locales without an office, so test `{{if .Business}}` first. `.Site.Phone`, `.Site.Hours` and `.Site.Address` keep meaning the site-wide values on every page |
| `.GeoRegion` | the geo region of the page's locale, else the site-wide one, on a site with several public locales; empty on shared pages and on a one-locale site. The default theme prints it as `geo.region` through the head data (`.Meta`), see below |
| `.Segment`, `.LocaleName` | the URL segment of the page's locale (empty when the locale is served without a prefix, and on a one-locale site) and its display name (same rule as `.Alternates[].Name`; empty on a one-locale site and on shared pages). `.Segment` is what `localeURL` prefixes |
| `.PathFallback` | true when a plugin's `page_path_fallback` rendered this page from the base page's template for a path under its prefix that has no page of its own. `.Path` is the requested path and `.Page.Name` stays the base page's, so style the plugin's blocks by section type |
| `.Locale`, `.Alternates`, `.XDefaultHref` | the page's locale tag and, on a site with several public locales, one entry per configured locale in the order of the locale list (empty otherwise): `.Locale`, `.Lang` (the hreflang value), `.Href` (absolute), `.Current` (the page's own locale), `.Missing` (no live copy: `.Href` is that locale's home), `.Default` and `.Name` (the locale's display name: the name saved on Settings > Locales, else the English name of the language, else the tag). Use it for a language switcher. Listing pages with a page number have none. `.XDefaultHref` is the absolute URL of the hreflang `x-default` entry (empty when there is none) |

**Hreflang.** The default theme's `head` partial prints one
`<link rel="alternate" hreflang="..." href="...">` per live copy in the
alternates, then an `x-default` link, from the head data the host passes to it
(`.Alt`). A custom theme that overrides the `head` partial must range over
`.Alt` itself, otherwise its pages carry no hreflang. A plugin `render.head`
link that duplicates a computed hreflang is dropped. A site with one locale
has no alternates and prints no hreflang.

**Geo region.** On every page of a locale whose card sets a geo region (else the
site-wide one), whether or not the locale has an office or an address of its own, the default theme's
`head` partial prints `<meta name="geo.region" content="...">` from the head data
(`.Meta`). A custom theme that overrides the `head` partial must range over
`.Meta` itself, otherwise its pages print no geo region. Nothing prints on shared
pages, on a site with one locale or when no region is set.

A custom `head` partial that prints both takes these two lines from the default
theme's `head` partial (`.Alt` ends with the `x-default` entry, so no extra
line is needed for it; `.Meta` holds the `geo.region` entry among the other
meta tags):

```html
{{range .Alt}}<link rel="alternate" hreflang="{{.Lang}}" href="{{.Href}}">
{{end}}
{{range .Meta}}<meta name="{{.Key}}" content="{{.Content}}">
{{end}}
```

**Authors** are people (the built-in `person` content type: name, job title,
bios, photo, links), not accounts. An entity credits one through
`byline_person_id`, or the site organisation through `byline_org`; saving an
entity whose `attributes.author` (else `author_name`) text names nobody creates
a person from it (not public, no login), and text equal to the site name credits
the organisation. A person's page is its own entity page, by default at
`/author/{slug}` (the type's `url_pattern`), and renders with the `author`
layout: the profile and their published posts (a profile with no posts still
renders). A person is hidden everywhere public (page, sitemap, llms.txt, search,
`query`) until they switch **Public profile** on; their byline then shows the
name without a link. No account email or login is ever exposed: only the
person's own `public_email` is. Renaming a person rewrites the plain byline on
their posts. `hatamoto_authors` and `author_id` are kept only so a rollback
still renders bylines; nothing reads them to render.

**Person pages.** The person's entity page renders with the `author` layout and
`.Kind` `author`. `.Entity` is the person (their own `.Attrs`, including any
field the site added to the `person` type, such as `.Attrs.pronouns`); `.Author`
is their `AuthorView`: `.Name`, `.Slug`, `.URL` (the page itself, from the
type's `url_pattern`), `.Avatar` (the `photo`), `.JobTitle`, `.Bio` (the
`short_bio`, else the first 2000 characters of `bio` as plain text; a byline
card on a post gets 300), `.SameAs`
(website, LinkedIn, X, GitHub in that order, empty ones left out). `.Items` and
`.Pagination` list their published posts, limited to schemas with an archive,
12 per page; there are no Page Builder sections. The person's address, archive
title and breadcrumb label are the type's settings (Admin > Settings > Entity
types > Person), for example `/team/{slug}`.

**Team listings.** `on_team` is a boolean field of the person type. A theme lists
the team with `query`; people who are not public are never listed, so the filter
only has to say who is on the team:

```
{{$team := query (dict "schema" "person" "attr" "on_team" "eq" true "order" "name" "limit" 50)}}
{{range $team.Items}}<a href="{{.URL}}">{{.Title}}</a> {{.Attrs.job_title}}{{end}}
```

`eq` must be the boolean `true`, not the string (see the `attr` row above). A
byline card on a post uses `.Entity.Author` (the same fields, plus `.IsOrg`).

**Breadcrumb section label.** The breadcrumb above an entry and the
BreadcrumbList JSON-LD name the section with the schema's `archive_crumb_label`,
else its `archive_title`, else the type name.

**Locale-rooted breadcrumb.** On a site with several public locales, a page of
a locale served under a prefix starts its `.Breadcrumb` (and the BreadcrumbList
JSON-LD, which lists the same crumbs) with the locale's display name linking to
the locale home (`/fr`) instead of a separate Home crumb; the saved home label
does not apply there. A one-locale site and the locale served without a prefix
keep the Home trail. The positional rule stays: `HideHome` hides the first
crumb, so on a prefixed locale it hides the locale crumb.

**Terms** are hierarchical and their kinds are free. A term has an optional
`parent_id` (same kind, no cycles, at most 8 levels) and a `description`.
`tag` and `category` are built in; any other lower-case kind (`genre`,
`series`; 1-16 characters of `a-z0-9_-`, starting with a letter, not one of the
reserved words `author`, `search`, `api`, `admin`, `p`, `feed`, `health`,
`ready`, `static`, `media`, `mcp`, `sitemap`, `robots`, `llms`, `preview`,
`page`, `theme`, `forms`, or anything starting with `auth`, which the proxy
sends elsewhere) exists as soon as its first term does, with no registry. Its archive is
`/{kind}/{path}`: the slugs of the term's ancestors then its own
(`/genre/fiction/noir`, `/category/news/local-news`); only that canonical path
serves. A theme sees `.Term.Kind`, so `taxonomy-genre.html` styles one kind.

**Funcs** (besides the ones above). All are fail-open: an error or timeout
gives no items and the page still renders.

- `recent "post" 5`: newest published entities of a schema (and its aliases).
- `popular "post" 5 30`: the published entities of a schema (and its aliases)
  with the most pageviews over the last 7, 30 or 90 days (any other value, or
  none, means 30; limit 1..50). It is `query` with the `popular_<days>` order.
  Views are the pageview beacons of the daily traffic rollup (visitors without script and bots are not counted), summed per entity over UTC days including today; only the 100 busiest pages of each day are kept, so a small page on a busy site can have no views. A landing path counts for the entity it serves: a trailing slash, a locale prefix and upper case add up (stored paths are lower case, so a slug with capitals or non-ASCII letters is never ranked). Entities without views follow, newest first, so the list is always full. The ranking refreshes about once a minute, and no count is ever shown.
- `related . 3`: other published entities of the page's schema (same as
  `call .Related 3`; pass `$` inside a `range`). Limits are clamped to 1..50.
- `terms "category" 10`: terms of a kind (any kind) with published entities,
  most used first (`.Name`, `.URL`, `.Count`, `.Description`, `.Parent`).
  A third argument `"manual"` (`terms "category" 10 "manual"`) lists them in the
  order set under Settings > Taxonomies instead, then by name.
- `menu "header"`: the items of the menu at a location, like `.Site.Nav`.
- `paginate .Pagination`: page links `{N, URL, Current, Gap}` for the first,
  last and current-±2 pages, with gaps.
- `refs value` / `ref value`: turn a stored reference (for example
  `.Attrs.guests`, a list of values, or one string) into published entries.
  Each value is an entry id or a slug: a value shaped like an id is looked up
  by id only (32 hex digits and `urn:uuid:` or braced forms count as ids, so a slug of that shape never matches), every other value is a slug. A slug shared by several entries
  resolves to the most recently published one. `refs` returns cards (see
  Related) in the stored order, each entry once, for at most the first 50
  values; drafts, scheduled, archived, deleted and hidden entries are skipped.
  `ref` returns the first of them, or nothing when none resolves, so use
  `{{with ref .Attrs.venue}}{{.Title}}{{end}}`. A call runs one lookup for the
  ids, one more only when slugs are present, and one batched URL and author
  lookup; it is not memoised, so keep the result in a variable. A failed
  lookup gives nothing and the page is not cached. A cached page refreshes
  when any entry changes. In a smoke or sample render `refs` is empty. The
  reverse direction is `query` with `ref` and `ref_to`.
  A value whose entry no longer exists renders nothing and logs one warning,
  `render: refs: missing entry`. Drafts and private entries are skipped silently,
  as before, and a past date gives no warning. A reference in a theme setting is
  indexed when its field in `settings_schema` is an array declared with
  `x-entity-schema`; the entry's **Used in** card then lists the theme.
  A footer can show a fact from an entry chosen in a theme setting
  (`hours_entry`, declared in `settings_schema` with `x-entity-schema`):
  `{{with ref .Settings.hours_entry}}<p>Friday: {{.Attrs.hours.friday}}</p>{{end}}`.
  `ref` and `refs` are template funcs; `ref_to` is only a key of the `query`
  dict, not a func.
- `query dict`, `attrValues schema attr limit`, `pageNum .`, `queryParam . name`: see
  [Template funcs reference](#template-funcs-reference).
- `srcset .Entity.Image`: `"/media/a_medium.jpg 300w, ..., /media/a.jpg 3000w"`
  from the 300, 1024, 1600 and 2400 px copies narrower than the original, then
  the original (the square thumbnail is skipped); `""` for
  remote URLs and files with no copies.

**Routes.** Archives live at the schema's `archive_path`; the built-in
`/category/{path}`, `/tag/{path}`, `/{kind}/{path}` (a custom term kind),
`/author/{slug}` and `/search` are fallbacks, tried only after redirects, schema URL patterns and archives found
nothing, so **an entity or archive at one of those paths always wins** and the
built-in page is unreachable there. Pagination is `?page=N` (page 1 has no
parameter): the canonical URL carries `?page=N` from page 2, with
`rel="prev"`/`rel="next"` in the head. A page past the end shows the last
page. 12 items per page. A person page (by default `/author/{slug}`, the `person` type's `url_pattern`) lists
the published entities that credit them, limited to schemas that have an
archive (posts and the like; never pages); a person who is not public is a 404, one with
nothing to list still renders their profile. Search uses Postgres full-text search (`simple`
configuration, no stemming) over name, excerpt and the first 200 000 characters
of content (longer bodies are indexed truncated so writes never hit the
tsvector size limit); query syntax is `websearch_to_tsquery`. `?type=<schema slug>`
limits a search to one schema and its aliases (lower-cased and trimmed, it must
match `^[a-z][a-z0-9_-]*$`); an unknown or malformed type is a normal page with
no results, never a site-wide search, and the type is kept in the pagination
links. The default `search.html` adds a hidden `type` input only when
`.SearchType` is set. `?q=` is cleaned
(invalid UTF-8 and control characters removed, at most 200 characters), a query
with only negated terms matches nothing, and the route is rate limited per
client. Results are `noindex` and exclude every entity the sitemap excludes
(`metadata.no_index`, `attributes.no_index`, `attributes.seo.robots` containing
`noindex`). An archive without `archive_title` is headed by its menu label
(the menu item linking to the archive), else the schema name pluralised.
Archives are cached like pages; taxonomy, author and search views are never
cached. A page rendered while a `recent`, `popular`, `terms`, `menu`, `srcset`, `query` or `attrValues` lookup
failed, or while a plugin template func or render-time plugin filter failed, timed out or was
skipped by its circuit breaker, is served but not cached. Cached single pages embed term and author
names and `terms` widgets; term changes clear the page cache like any other
content change.

**Short shared-cache lifetime.** A page whose rendered HTML contains the attribute `data-hm-directory` (for example on the root of a theme's registry listing) is sent with `Cache-Control: public, max-age=60, s-maxage=60` instead of the usual `s-maxage=300`, on fresh renders, page-cache hits and 304s.

**Default theme.** Ships every layout above, `blog.css` (cards, article,
pagination), `wp-compat.css` (core Gutenberg block classes in rich-text
bodies: `alignwide`/`alignfull`, image captions, quotes, tables, columns,
buttons, responsive embeds, colour and size classes), dark mode through
`prefers-color-scheme` (the inline token `<style>` carries only values the
owner changed from the stock defaults, so an untouched site follows the OS
setting; colours the owner set win), and accessible navigation (skip link, labelled `nav`, `aria-current` on
the current link, `:focus-visible` outlines).

### Docs layout

The default theme ships `layouts/single-doc.html`, picked for entities of a
schema with the slug `doc`. It uses the whole viewport (no `hm-container`):
the sidebar sits in a 16rem column at the left edge, the "On this page" list
(built by `docBody`) in a 14rem column at the right edge, and the article is
centred in the middle column at about 46rem (breadcrumb, title, text, pager
and card grids share one left edge; card grids may extend to the right, up to 60rem wide). A page
without headings gives the article the third track, except from `90rem` wide, where the empty
track stays so the article stays centred. Blocks of a builder page are
still rendered after the body.

- **Sidebar.** The site's `sidebar` menu as a tree. Each top-level item with
  children is a `<details>`; only the one holding the current page has `open`
  (compared by `Href`). Its summary is the section name and the section's own
  link is the first entry inside, labelled "About" plus the section name (so it is never a second "Overview"). The current page carries
  `aria-current="page"`. The partial `doc-nav` (in `partials/doc.html`) takes
  `Nav` (a `[]NavItem`), `Cur` (the current item's `Href`) and `Open` (the `Href`
  of the top-level item that starts open); `doc-tree` and `doc-item` render the
  levels below.
- **Group labels.** A menu item without a link (a `custom` item with an empty
  URL, which the renderer gives the `Href` `#`) is a label: it renders as a
  `<span class="hm-doc-nav__group">`, never a link, followed by its children.
  The docs tool uses this for "Guides" and "Reference". Labels are skipped in
  the breadcrumb and as previous or next page.
- **Search box.** The partial `doc-search` is a plain GET form to `/search`
  at the top of the sidebar (both copies), with the page's `.SchemaSlug` as the
  hidden `type`, so results are limited to the same kind of page. It has no
  `id` because the sidebar is in the page twice.
- **Cards.** On a section index (a page whose menu item has children) and on
  the landing page (a page that is the parent path of the top-level items) the
  layout appends card grids (`doc-cards`): one grid for direct children (headed "Sections" on the landing page), then a
  heading and a grid per group label. Each card is the item's link plus the
  excerpt of the matching entity (its `description` attribute), read from two
  `query` calls (100 rows each; page 2 only when page 1 reports more pages) made only on those pages; a
  page without a description shows its title only. Article pages show no cards.
- **Next steps.** CSS styles a list of class `hm-next-steps`, or the list right
  after a heading with the id `next-steps`, as a row of cards at the end of a
  guide.

- **Breadcrumb.** The root crumb is the schema's archive crumb from
  `.Breadcrumb` (the item between Home and the page), so it follows the
  schema's `archive_path`. A schema without an archive path has no root crumb.
- **Menu.** Create a menu at the location `sidebar`, nested by section and page.
  A page that is not in the menu still renders, without trail or prev/next.
- **Mobile.** The sidebar (with its search box) is rendered twice. Below `60rem` the `<details>`
  copy (closed by default) shows and the aside and the TOC are hidden; from
  `60rem` the aside and TOC are sticky columns (each scrolls inside itself when taller than the window) and the `<details>` is hidden.
  No JavaScript is involved. The article comes first in the source (the
  stylesheet places the columns) so the skip link lands on it, not on the menu.
- **Styles.** `assets/css/docs.css` holds the `hm-doc` rules (the cards use `hm-doc-cards` and `hm-doc-card`, apart from the blog `hm-card`), bundled with the
  other `assets/css/*.css` files, using only `--hm-*` tokens.
- **Headings.** `docBody` adds the ids at render time only for this layout.

## Installing and activating themes

Themes are packages (`.hmp`, see [PACKAGES.md](PACKAGES.md)) stored in Postgres.
There is no theme directory and no environment variable to point at one:
`HATAMOTO_THEME_DIR` and `HATAMOTO_SITE_THEME_DIR` are gone, and the server
refuses to boot while either is set (the message names the replacement).

**Admin > Theme > Themes** lists the built-in default theme and every
installed one.

- **Install** from the registry (`HATAMOTO_REGISTRY_URL`, default
  `https://hatamoto.dev/registry.json`; signed index) or by uploading a `.hmp`.
  Installing never changes the site. A package must be signed by a key in
  `HATAMOTO_TRUSTED_KEYS`, unless the owner allowed unsigned packages under
  Settings > Plugins (a warned, explicit opt-in).
- **Preview** renders the real site with any installed theme, whatever is
  active, for the signed-in owner or editor only. The admin mints a signed
  one-hour token; the public site turns it into an `HttpOnly` cookie
  (`hm_theme_preview`). Preview responses are `private, no-store`, never enter
  the HTML cache, and a visitor without the cookie never sees them.
  `/?hm_theme_preview=off` ends it. The token is a bearer link: anyone given it
  can view that theme's design over published content for the hour, and the
  cookie outlives a logout; it never exposes drafts.
- **Activate** first lists the section types your content uses that the theme
  does not render (a count per type); you can still activate. The theme then
  serves every visitor at once, no restart. The theme chain is
  `[active theme package, embedded default]`: a theme may be partial, and every
  file it lacks comes from the default. Switching back to the built-in theme is
  the same action. An active theme cannot be uninstalled.
- **Settings.** A theme's `settings_schema` (JSON Schema in `theme.json`) becomes
  a form on the theme's card. Values are stored per theme (kept across updates)
  and reach templates as `.Settings` (see below).
- **Colours and fonts** (primary colour, fonts, corner radii) are the site's
  design tokens, applied by whatever theme is live.
- **Owner fonts.** Fonts the owner uploads or downloads (Theme > Colours and fonts > Fonts) are injected by core
  into `<head>` as `@font-face` rules, whatever theme is live, and the body font is preloaded. A theme must not
  define its own `@font-face` for owner fonts. `--hm-font` and `--hm-font-heading` carry the chosen stacks.
- **Builder fonts.** The builder's Font style key (`ff`) is a closed choice that compiles to theme variables, so a
  theme controls the typefaces: `body` is `var(--hm-font,inherit)`, `heading` is
  `var(--hm-font-heading,var(--hm-font,inherit))` and `mono` is
  `var(--hm-font-mono,ui-monospace,SFMono-Regular,Menlo,Consolas,monospace)`. A theme that defines `--hm-font`,
  `--hm-font-heading` and `--hm-font-mono` (the default theme does) restyles every node that uses them.

The content hash of the effective files is the theme `version`; it keys the HTML
cache, so a theme change never serves stale markup. The HTML cache is off
unless `PUBLIC_BASE_URL` is set (canonical URLs would otherwise follow the
request `Host`). See [Page cache](#page-cache) for the TTL and what clears it.

**Developing a theme.** Make a directory with the layout above and run

```sh
hatamoto theme dev ./mytheme       # pushes it as an unsigned dev package and again on every change
```

A running server (not `ENVIRONMENT=production`) applies each push within a
second; the first push also activates the theme (`--no-activate` to skip). The
command refuses to run against a production environment, and a production
server never loads dev packages. When it is ready:

```sh
hatamoto keys generate --name mykey                     # once; keep mykey.key secret
hatamoto theme pack ./mytheme --key mykey.key           # mytheme-1.0.0.hmp
hatamoto package install mytheme-1.0.0.hmp              # or upload it in the admin
```

**Moving from `HATAMOTO_THEME_DIR`.** Pack the directory (`hatamoto theme pack`,
signed or not), install it (`hatamoto package install`, after allowing unsigned
packages in Settings > Plugins if it is unsigned), activate it in the admin,
then unset the variable. The site keeps rendering with the built-in theme in
between.

**`.Settings`.** Layouts and partials read the active theme's settings as
`{{.Settings.accent}}`; section templates (whose dot is the prepared section)
read the same map as `{{.Settings.accent}}` too. Schema defaults are merged in, so a key with a `default` is always present. It
is a read-only `map[string]any`; strings are escaped by `html/template` like any
other value. (`.Site.Settings` is something else: the extras of the site's
design tokens object.)

The owner's Additional CSS is served as `/theme/assets/custom.<hash>.css` and linked last in `<head>`, after the theme bundle; a theme does not link it.

CSS is bundled: `assets/css/base.css`, the other `assets/css/*.css` files
(such as `blog.css` and `docs.css`, sorted) plus `assets/css/sections/*.css`
(sorted) become one fingerprinted file `/theme/assets/theme.<hash>.css`
(immutable cache). `assets/js/hm.js` is served at `/theme/assets/hm.js`. Other
files under `assets/` are served from `/theme/assets/...`. A `.css` file anywhere
else (`assets/site.css`, `assets/css/extra/a.css`, a top-level `styles/`) is not
bundled; `theme check` warns about it unless a template links it by its path.

The default theme's stylesheets are part of the lookup chain, so they are
bundled after a theme's own. `"defaultCSS": false` in `theme.json` builds the
bundle from the theme's own layers only; the default theme's templates still
serve as fallbacks. An empty file with the same name leaves out one file.

## Settings for an imported look

A WordPress import reads the old site's design (colours, fonts, header layout, footer columns, width, button
radius) into a design profile and can apply it to the theme the owner picks (see
[Design profile](IMPORT-WORDPRESS.md#design-profile)). A theme takes part by declaring these keys in its
`settings_schema`, with exactly these names, types and values. A theme supports the look only when it declares
**all** of the keys below. A theme that declares none, or only some, is still offered and is activated, but
nothing is configured on it. Core applies only the values it detected on the old site and keeps the stored
value of every other key.

| Key | Type | Values | Default |
|---|---|---|---|
| `color_mode` | string | `light` `dark` `auto` | `light` |
| `header_layout` | string | `logo-left` `centered` `topbar` `transparent` | `logo-left` |
| `footer_columns` | integer | 1 to 4 | 3 |
| `blog_sidebar` | boolean |  | false |
| `color_primary` | string | `#rrggbb` or empty | empty (theme default) |
| `color_accent` | string | `#rrggbb` or empty | empty |
| `color_text` | string | `#rrggbb` or empty | empty |
| `color_background` | string | `#rrggbb` or empty | empty |
| `color_header_bg` | string | `#rrggbb` or empty | empty |
| `color_footer_bg` | string | `#rrggbb` or empty | empty |
| `font_heading` | string | `system` `inter` `roboto` `open-sans` `lato` `montserrat` `poppins` `source-sans-3` `nunito` `raleway` `work-sans` `merriweather` `playfair-display` `lora` `libre-baskerville` | `system` |
| `font_body` | string | same list | `system` |
| `container_width` | string | `narrow` (960) `normal` (1200) `wide` (1400) | `normal` |
| `button_radius` | string | `square` `soft` `round` | `soft` |
| `density` | string | `comfortable` `compact` | `comfortable` |

An empty colour means the theme's own default. Fonts are the theme's to bundle (self-hosted, free licences);
core maps any font it finds on the old site to the nearest name in this list and reports the ones it had to
approximate. The logo and site icon are not theme settings: they go to the site settings.

## Past dates

Viewing the site on a past date renders it with the theme version and the theme
settings that were active then, in a separate engine; today's engine is never
changed for it. Every installed theme version is kept (see
[Uninstall and your data](PACKAGES.md#uninstall-and-your-data)), also after the
theme is uninstalled. The page carries a notice naming the theme and its
version.

When the old version cannot be used, the page is shown in today's theme and the
notice says why:

| Reason | Meaning |
|---|---|
| revoked | the version or its developer was revoked |
| not trusted | its signer is no longer trusted, or developer packages are off |
| not kept | the version was installed before versions were kept |
| cannot be loaded | it does not parse or compile in this release, or a page fails to render with it |

Facts follow the date too. A fact in rich text or a Fact block shows the
value its entry had on that date, because the page reads the entry through the
same dated view as the rest of the page and entry attributes are shadowed.

String overrides are site settings, so they follow the date like the rest of
the site's settings. Limits: plugins always run today's code and any plugin
output is today's, so a past page is not always pixel-exact.

## Preview sites

A shared preview site (Admin > Preview sites) renders through the same theme and templates as the live site, and never reads or writes the page cache. Under a preview, `hatamoto_entities` reads see draft and scheduled entries as published, so a theme needs no change to show them. Archived entries stay hidden.

## Page cache

Rendered public pages (and archives, feeds and sitemaps) are kept in an
in-process HTML cache. It is keyed by theme version and path, never used for
requests with a query string, previews, pages that failed to render fully, or
when `PUBLIC_BASE_URL` is unset.

**TTL.** `HATAMOTO_PAGE_CACHE_TTL` is a Go duration (`90s`, `15m`, `6h`). The
default is `5m`; the allowed range is `30s` to `720h` (30 days). A value that does not
parse or is out of range is ignored: the default is used and a warning is
logged at boot. A longer TTL means more visits are served from memory (a cached
page answers in a few milliseconds, a cold render costs tens to a hundred), which
matters most on low-traffic pages that would otherwise expire between visits.
The cache lives in the process and is empty after a restart or deploy.

**Admin controls.** Owners manage the cache in Admin > Settings > Performance,
live and without a restart: switch it on or off (off bypasses reads and writes
and clears the cache once), set the lifetime (a value saved there wins over
`HATAMOTO_PAGE_CACHE_TTL`), cap its size in MB (the oldest pages are evicted
first), clear it, and preload it. Preload renders the sitemap URLs (only the missing ones by default, or all of them; optionally again shortly after a content change) through the
same public page handler a visitor reaches, so a preloaded page is byte for
byte what a visit would store; it writes no analytics or 404 log rows.

**Purge at the CDN.** Saving an entry purges at the CDN every published page that
uses it. When a menu or a theme setting uses the entry, the purge covers everything.

**What clears it.** Because a long TTL makes a missed purge visible for hours,
everything that can change public HTML clears the whole page cache (and the
sitemaps) at once, not at TTL expiry:

- entities: create, update, publish, unpublish, delete, from the admin, REST API
  keys, MCP and published plugin changesets; a **scheduled publish** by the
  worker, so the page and every listing change the moment its time comes;
  imports;
- terms (create, edit, delete, assignment), authors, media (alt text, caption,
  delete), menus, forms, schemas (URL patterns), site settings and design
  tokens, setup and starter content;
- themes and plugins: install, update, uninstall, enable, disable, activate a
  theme, theme settings and plugin settings. Menus and terms clear it whoever
  writes them (admin, REST, MCP or a plugin through `menus.*` / `terms.*`);
  inserting a link from the linking suggestion panel, and the link rewrite that
  follows a slug or parent change, clear it too.

**Comments.** A comment change (a new approved comment, an approval, an edit,
a spam mark or a delete) drops only the cached copies of that one entity, not the
whole cache, so a busy site does not lose its warm pages to a comment. Listings do
not show comment counts, so they are not dropped. Turning comments on or off, or
changing the comment settings, drops every page. These requests are never cached:
any page with a query other than the canonical `?page=N` (`?cpage`, `?creply`,
`?cnotice`, `?cerror`, `?cposted`, `?cedited`, `?cdeleted`, `?cform`, a tracking
tag), and any page that shows the visitor's own comments that are not public yet
(the visitor is recognised by a signed `hm_c` cookie; a forged cookie gets the
normal cached page). The redirect after a posted, confirmed, edited or deleted
comment carries such a query, so the commenter sees the change at once.

A page with an open comment form carries a fresh single-use token and fresh field
names for every visitor, so the cached page holds a shell instead: a placeholder
(`data-hm-live-form`) and the `hm-live.js` loader. The loader fetches the form
from `/-/comments/form/{id}` on the same origin, with cookies, when the placeholder
nears the viewport, and swaps it in. The shell has no token and no form, so the
page keeps its normal policy: public pages are sent `public` with `ETag` and 304
support, gated pages keep their gated policy, and a CDN may serve the shared copy
for up to `s-maxage`. Without JavaScript the placeholder's link opens `?cform=1`,
a personal view. A personal view (any query but `?page=N`, a preview, a signed-in
admin) gets the form filled in the page itself and is sent
`Cache-Control: private, no-cache, no-store`, without `ETag` or `Last-Modified`.

A form that carries a captcha box (`data-hm-captcha`) is never replaced by the
shell: `hm.js` mounts the captcha when the page loads, and a form swapped in later
would not get it. A page with a captcha form is therefore always the personal,
private view, and a CDN does not store it.

After the swap the loader dispatches a bubbling `hm:formloaded` event on each
swapped-in element. A theme that sets up a form at load time can listen for it and
set up the new form too. A page with comments off, or closed to new comments, has
no form and is sent as any other page.

A page that is being rendered at the moment of a purge is served to its visitor
but not stored, so a purge is never undone by a render that read the data
before the change.

**Other processes.** The cache itself is per process, but every write to
entities, menus and menu items (from the admin, the API, the worker, a `hatamoto`
CLI command such as `entity create --publish`, an import, another replica) adds
one row to a change log in the database, once per transaction, in that transaction
(a statement that changes no rows, such as the worker's check for due posts, adds
nothing, and a rolled-back transaction adds nothing). Each server polls the log
every 3 seconds (every second outside production) and clears its own cache when a
new committed row appeared. An isolated change from another process shows on the
next request within about one poll interval (3 seconds). Purges are coalesced:
while writes keep arriving (an import) the cache is cleared at most once per 5
polls, so a change can take up to about 15 seconds to show, and one final purge
runs on the first poll with no new change once the writes stop. The writing process clears at once and again at its next poll (a second
clear up to one poll later), which is harmless. Not covered: changes to settings, terms, authors, media, forms, schemas,
themes and plugins made in another process; with several replicas those still show
on the others when the TTL expires, so keep the TTL short there. Cost: one
insert into an append-only table per writing transaction (no shared row is
locked, so writers do not wait for each other) and one small read per server per
poll; old log rows are deleted after a day. If the migration is not applied
the poller logs a warning and switches itself off.

Redirects need no purge: they are checked on every request, before the cache, so
a redirect created over a cached page wins at once and removing it brings the
page back.

**Plugin data.** Output a plugin puts on a page (template funcs such as
`plugin_<name>_<func>`, `render.page` and `render.head` filters, including data
a func reads from `kv` or `db` or fetches over `http.fetch`) is cached **with the
page for the TTL**. It changes on the page only after the TTL expires or another
purge above happens. A plugin cannot clear the page cache itself (there is no
`cache.invalidate` host function); keep the data a func shows tolerant of a
delay of one TTL, or save an entity or the plugin's settings to force a purge.
A page whose plugin func fails, times out or is skipped by its breaker is served
but never cached, and a `render.page` filter that handles a request makes that
page uncached (only the paths it declares in `page_paths` when it declares
any, otherwise every page).

### Gated entries and the cut

An entry can require an access level (`members`, `paid` or a list of tiers). The editor marks where the public part ends with a cut, `<hr class="hm-cut">`. The cut is never part of `.Body`: core removes it and splits the body there, once per entry (the first cut counts). Which reader gets what:

- **Public entry:** the body as written, with the cut removed.
- **Granted reader** (the access provider said yes for this visitor): the part before the cut, then the part after it inside `<div class="hm-gated">`. Style or script `.hm-gated` if the theme needs to tell the two parts apart.
- **Any other reader:** the part before the cut and no `hm-gated` element. At the cut core renders the gate section of the access provider: type `<plugin>_gate` (template `section-<plugin>_gate`, file `sections/<plugin>_gate.html`), for example `members_gate`. Its content has `entity_id`, `level` and, for tiers, `tiers`, plus the keys listed below. The active theme's definition of that section type wins over the plugin's; with no definition only the teaser shows. An entry with no cut shows a teaser of its excerpt or first words; without an excerpt, a body so short that those words would be most of it shows no teaser, only the title and the gate.

Gate section content. Every refused view with a provider has `remainder_minutes`, an integer: the reading time in minutes of the part after the cut (of the whole body when there is no cut), 0 when unknown. When the provider answers the `access.gate` filter (see [Access provider](PLUGIN_API.md#access-provider-sdk-031)) the content also has:

- `plans`, a list. Each plan has `id`, `name`, `free` (bool), `trial_days` (int), `features` (a list of strings, possibly empty) and `recommended` (bool), and, when the provider gave them, `summary`. A plan that is not free has `currency` (upper case) and, for each interval it offers, `monthly` or `yearly` as integer minor units. For the same plan core adds display strings in the currency's own decimals: `monthly_major`, `yearly_major` and `yearly_per_month_major` (the yearly price divided by 12, rounded down), for example `"7.50"` or `"90"`. A plan may offer only one interval, so either price can be absent: test it with `with`. `yearly_months_free` is a whole number of months, present only when the plan has both prices and the yearly one saves at least one whole month (it is never 0).
- `signed_in`, true when the provider knows the visitor; the key is absent otherwise.
- `viewer_plan`, the `id` of the visitor's own plan, when the provider named a listed one.
- `checkout_action` and `signup_action`, paths under `/p/<plugin>/` that a form can post to, when the provider gave them.

Without an answer (no provider, an older provider, an error, a timeout) these keys are absent and the section shows what it showed before, so wrap the picker in `{{with .Content.plans}}` and fall back to the plain gate:

```
{{define "section-members_gate"}}
{{with .Content.plans}}
<ul class="plans">
  {{range .}}<li{{if .recommended}} class="best"{{end}}>
    <h3>{{.name}}</h3>
    {{if .free}}<p>Free</p>{{else}}<p>{{.currency}} {{with .monthly_major}}{{.}} / month{{else}}{{.yearly_major}} / year{{end}}</p>{{end}}
  </li>{{end}}
</ul>
{{else}}
<p>Keep reading, {{.Content.remainder_minutes}} minutes left. Sign in to continue.</p>
{{end}}
{{end}}
```

The 403 page of a gated media file has its own gate content (`media_id`, `level`, `tiers`) and none of the keys above.

A gated entry's JSON-LD gets `isAccessibleForFree: false` and a `hasPart` with `cssSelector` `.hm-gated`. Feeds, `llms.txt` files, search, listing cards and the plugin entity API carry the teaser only.

**Cache.** A request that carries the access provider's session cookie (`hmp_<plugin>_s`) is rendered for that visitor alone, with `Cache-Control: private`, and is never stored in the page cache. Every other request, including one that carries only another cookie of the provider, gets the teaser, sent `private, no-cache` with `Vary: Cookie` and never stored in the page cache. See [Access provider](PLUGIN_API.md#access-provider-sdk-031).

## Section schemas

`schemas/<type>.json` describes a section's `content`. It drives the admin
form (via [`GET /api/v1/render/theme`](#theme-endpoint)) and tells the renderer
which strings to sanitise.

Supported JSON Schema subset: plain structural keywords (`type`, `properties`,
`items`, `enum`, `default`, `title`, `description`, `required`, and numeric or
length bounds). The admin form cannot render `$ref`, `oneOf`, `anyOf`, `allOf`
or `patternProperties`, so a schema using any of them is rejected when the
theme loads, as is an unknown `x-hm-field` kind or an `x-hm-section.example` that is not an object, names a property the schema does not have, or has a value of the wrong type or outside an `enum`.

Extensions:

| Keyword | Where | Meaning |
| --- | --- | --- |
| `x-hm-section` | top level | `{ "title", "description", "icon", "example" }`: `title`, `description` and `icon` are shown in the section picker. `example` is optional: the `content` stored when an editor inserts the section, so it does not start empty. It is checked when the theme loads: it must be an object whose keys are top-level property names, with values of the declared JSON types and, for an `enum`, one of its values. Load checks only keys, JSON types and `enum` values: the example must also meet the field's other constraints (`maxLength`, `pattern`, `format`, bounds), otherwise editors see validation errors after inserting. Older cores ignore it |
| `x-hm-field` | string property | field kind: `plaintext`, `richtext`, `html`, `url`, `image`, `code`, `css`. `richtext` and `html` strings are sanitised at render time (and `data-hm-*` is stripped from them); `plaintext` and `code` are escaped by the template (`code` is edited in a monospace textarea and rendered through `hl`, see below). `css` is edited like `code` but is for a theme's own `<style>` element: at render time every `<` that could start a tag (one followed by `/`, `!`, `?` or an ASCII letter, or the last character of the value) becomes the CSS escape `\3c ` (so values joined in one `<style>` can never form `</style>`; other `<`, as in `@media (width < 600px)`, and `>` are left alone so range syntax and child combinators work). A value containing `<!--` is kept, with that `<` escaped. A value containing `@import`, `expression(`, `javascript:`, `behavior:` or `-moz-binding` (case-insensitive) becomes empty, but that deny-list is best-effort only and can be bypassed with CSS escapes (for example `\40import`); do not rely on it. The only guaranteed property is that the value cannot leave the `<style>` element. Emit it only inside a top-level `<style>` element, as `<style>{{.Content.css}}</style>`, never inside `<svg>` and never in an attribute or elsewhere. Stored content is not rewritten |
| `x-hm-alias` | top-level property | alternative stored names, e.g. `form_slug` with alias `formSlug`; the renderer maps the alias to the canonical name before the template runs |
| `x-hm-item-label` | array property | the noun in the Add button of a repeater, e.g. `"slide"` gives "Add slide"; without it the button reads "Add <title> item" |
| `x-hm-keep-blank` | string array property | `true` keeps blank items in place when the admin form saves, so a cleared cell stays an empty string and later items do not shift (for positional lists such as one value per column); without it blank items are dropped |

```json
{
  "x-hm-section": {
    "title": "Call to action",
    "description": "Heading and one button",
    "example": { "heading": "Ready to start?", "buttonText": "Get started", "buttonUrl": "#" }
  },
  "type": "object",
  "properties": {
    "heading":    { "type": "string", "title": "Heading", "x-hm-field": "plaintext" },
    "buttonText": { "type": "string", "title": "Button text", "x-hm-field": "plaintext" },
    "buttonUrl":  { "type": "string", "title": "Button link", "x-hm-field": "url" }
  }
}
```

**Locale links in sections.** When the site setting **Keep visitors in their
locale** (Settings > Locales, off by default) is on, every `x-hm-field: "url"`
string of a section on a page of a prefixed locale is rendered through the same
rule as `localeURL`, including fields inside arrays (`ctas[].url`): `/contact`
prints `/fr/contact`, absolute URLs, anchors and shared paths stay. Templates do
not change, and with the setting off nothing is rewritten. Stored values are
never touched, and the page editor shows them as saved. Rich-text fields,
builder-page (`page_doc`) nodes and the `mapEmbedUrl` field are not rewritten;
a theme with a link field of another kind can call `localeURL` itself.

`theme.json` may carry a `settings_schema` (same subset) for theme-level
settings; it is returned as-is by the theme endpoint.

An unknown section type renders as an HTML comment
`<!-- unknown section type: name -->`, with no marker. Sections with
`isVisible: false` are skipped; the rest are ordered by `sort_order`.

### `code` fields and the `hl` function

`code` marks a string that holds source text. Templates render it with
`{{hl "go" .code}}`, which HTML-escapes the source first and then wraps strings,
comments and a small keyword set in `<span class="hm-tok hm-tok--k|s|c">`.
Output is built only from escaped input. Shared partials: `section-head`
(eyebrow, heading, subheading) and `code-panel` (framed `<pre>` plus optional
output strip), with `.hm-frame`, `.hm-code`, `.hm-outs` in `base.css`.

Rich-text code blocks (see [Code highlighting in rich text](#code-highlighting-in-rich-text-codehighlight))
use the same span shape with the classes `k` (keyword), `s` (string), `c` (comment),
`n` (number) and `f` (function call). The default theme colours all five, in
light and dark, in `base.css`.

### Section library of the default theme

| Type | Fields (camelCase) | Notes |
| --- | --- | --- |
| `features` | `eyebrow, heading, subheading, variant (cards\|list\|bento), columns, features[{title, description, number, category, tags, badge}]` | `bento` is the framed grid with numbered cells |
| `content` | `layout (stack\|essay), eyebrow, asideGlyph, asideText, headline, body` | `essay` adds a sticky aside; `stack` is unchanged |
| `process_steps` | `eyebrow, heading, subheading, layout (list\|cards), steps[{number, title, description, code}]` | `cards` shows a code box per step and lifts the width cap |
| `entry_list` | `heading, subheading, schema, filterAttr, filterValue, term, order (newest\|oldest\|title\|menu_order), limit (1..24, default 6), display (cards\|rows), showImage, showExcerpt, showDate, moreLabel, moreUrl, emptyText` | published entries of one content type through `query`; the filter needs both `filterAttr` and `filterValue` and matches a value or a list containing it; `menu_order` is the Reorder page order and is refused on save for a type that cannot be reordered; a stored `limit` outside 1..24 is clamped and an unknown `order` falls back to newest |
| `pricing` | `heading, subheading, variant (cards\|table), tiers[{name, description, price, currency, billingPeriod, prices[{period, price, note}], features[{text, included, tooltip}], ctaText, ctaLink, isPopular, badgeText}], periods[{key, label, saving}] (2..3), matrix{heading, rows[{feature, group, values[]}]}` | periods switch without JavaScript; a missing period price falls back to `price`; `values` has one entry per tier, text, `yes` or `no`; a table |
| `tag_strip` | `label, items[]` | label plus a row of short items (`items.N` markers) |
| `split` | `eyebrow, heading, lede, footnote, layout, ratio, rowsStyle (definitions\|chips-grid), rows[{term, description}], panel{title, meta, code, language}, outputs[{label, value}]` | text column plus code panel |
| `card_columns` | `eyebrow, heading, subheading, columnCount, columns[{label, title, description, items[]}], notes[{title, text}]` | markers `columns.N.items.M` |
| `comparison` | `eyebrow, heading, subheading, sides[{tag, title, tone (negative\|positive), items[]}]` | glyphs are CSS pseudo-elements, never content |
| `hero` | adds optional `panel`, `commandChip` | code panel shows with `layout: split` and no image |

Each type has `sections/<type>.html`, `schemas/<type>.json`,
`assets/css/sections/<type>.css`, a fixture and a golden file.

## Marker contract v1

The markers are the interface between the rendered page and an editor that
embeds it. They are isolated in `render/markers.go` and versioned.

| Attribute | On | Value |
| --- | --- | --- |
| `data-hm-contract` | `<html>` | contract version, currently `1`. Bumped on incompatible change. |
| `data-hm-entity` | `<main>` | id of the entity being rendered |
| `data-hm-section` | `<section>` | the stored section `id` |
| `data-hm-type` | `<section>` | the section `type` |
| `data-hm-field` | any element whose text is one stored field | canonical JSON path inside the section's `content` |
| `data-hm-kind` | with `data-hm-field` | the field's kind when it is not plain text: `richtext` (sanitised rich text) or `html` (raw html section body) |
| `data-hm-preview` | `<html>` | `true` only in [preview](#preview-endpoint) output |
| `data-hm-needs-live` | any element inside `<main>`; core also sets it on the `<section>` (via `hmsec`) of a section whose type belongs to a plugin that registers `render.page`, once the `render.page` chain ran on the page | set by a theme template or partial, or a plugin template section, on markup that only works on a live site (a cart, an account panel) and has no `<form>`; a kit export puts a notice above the section (widget-pack output may not set it: pack markup is sanitized and `data-hm-*` attributes are dropped) (see [Notices in kit exports](STATIC_EXPORT.md#notices-in-kit-exports)). No value. |

A section whose id is a short lower-case slug (`[a-z][a-z0-9_-]*`, up to 64 characters, not `main`, `content`, `nav`, `top`, `header`, `footer` or `hm-*`) is also rendered with `id="<section id>"`, so `/#quickstart` links to it. Other ids (UUIDs, upper case) get no `id` attribute.

`data-hm-field` path grammar: segments separated by `.`; a segment is a
property name or an array index. `headline`, `faqs.2.answer`,
`address.postal_code`, `ctas.0.text`. Paths are always canonical (alias names
are resolved), so they can be used as keys into the content of the matching section (`page_doc` component props; for a page that still has only legacy `page_sections`, `attributes.page_sections[i].content`).

```html
<section data-hm-section="s3" data-hm-type="faq" class="hm-section hm-section--faq">
  ...
  <h3 data-hm-field="faqs.0.question">Why?</h3>
</section>
```

Authoring in a theme: `<section {{hmsec .}}>` is added by the engine's
`section` partial (themes do not repeat it). A theme that needs a different
wrapper element ships its own `partials/section.html` and puts `{{hmsec .}}` on
that element, keeping the `.Comment` branch and `{{template "section-dispatch" .}}`
(see `docs/site/themes/sections.md`, "Change the section wrapper"). Inside section templates write
`<h2 {{hmf "heading"}}>` or `{{hmf "faqs" $i "answer"}}`.

**Save-time sanitising needs a theme.** `richtext`/`html` fields are also
sanitised when content is saved (every string under such a field, whatever
shape the client sent). That pass reads the active theme's schemas, so it runs
only while Go theme rendering is on; with rendering off (no theme) saves skip
it, and the content is sanitised at render time once a theme is enabled.

**Trust rule.** Tenant content is untrusted HTML. Everything the sanitiser lets
through from `richtext` and `html` fields has all `data-hm-*` attributes
**removed**, so content cannot forge a section, field or entity marker. Markers
that appear on the body wrapper itself (`.hm-html-body` for `html` fields,
`.hm-prose` for `richtext` fields) come from the theme; markers on its
descendants never do. A consumer can therefore trust
`data-hm-section`/`data-hm-field` on any element that is not inside a `richtext`
or `html` body. Text inside such a body is edited as a whole through its
wrapper's `data-hm-field` and `data-hm-kind` (`richtext` or `html`).

Section elements are omitted for hidden sections, unknown types, blank
`content` sections and sections that fail to render (those leave an
`<!-- section render failed: type -->` comment), so the number of
`data-hm-section` elements is at most the number of visible known sections.

A page with a failed section is still served, but with `Cache-Control:
private, no-cache, no-store` and never written to the HTML cache, since the
failure may be transient. Each section is currently executed twice per
uncached render (a trial pass, then the page), so plugin template funcs must
be side-effect free.

### Menu declaration (`menu`)

`theme.json` may carry a `"menu"` object that tells the menu editor which presets the theme styles. Every key is
optional and a malformed entry is dropped, so a typo never stops the theme from loading.

| Key | Entries | Notes |
|---|---|---|
| `styles`, `colors`, `badges` | `{ "id", "label", "class" }`; colours also need `"swatch": "#rrggbb"` | `id` is `[a-z0-9-]` up to 32 characters, `class` is one or more space separated class names. |
| `icons` | `{ "id", "label" }` | No class; the id reaches the template as `Icon`. |
| `classes` | list of class names | Suggested for the free `css_classes` field. |

At most 24 presets per list and 64 classes are kept. Items store the preset id, not the class, so switching themes
never leaves a stale class behind; an id the active theme does not declare is kept and not shown. The default theme
declares styles, colours, badges, icons and suggested classes in its `theme.json`.

**`NavItem` fields.** Menus reach templates as `[]NavItem` (`.Site.Nav`, `menu "header"`, `Children` for the tree):

| Field | Meaning |
|---|---|
| `Label` | Visible text. |
| `Href` | Link address; `"#"` for an item without a link. |
| `Target` | `_blank` or empty. |
| `Children` | Child `[]NavItem`. |
| `Class` | The item's own classes joined with the theme's style, colour and show-on classes. |
| `ID`, `Title`, `AriaLabel` | The `id`, `title` and `aria-label` attributes. |
| `Rel` | Space separated `rel` tokens (`nofollow`, `sponsored`, `ugc`, `me`). |
| `Badge`, `BadgeClass` | Badge text and the theme's class for the chosen badge. |
| `Icon` | Icon preset id the theme declares. |
| `Show` | `desktop`, `mobile` or empty (all devices). |
| `NoLink` | True for an item with no link. |

**Show on.** An item limited to one device gets the class `hm-show-desktop` or `hm-show-mobile` in `Class`. The theme
hides the other device with CSS, so a theme that wants the feature must style both classes. The default theme hides
`hm-show-desktop` below `48rem` and `hm-show-mobile` from `48rem` up.

**No-link items.** A no-link item has `NoLink` true and `Href "#"`. The sentinel keeps a theme that ignores `NoLink`
rendering a harmless link; a theme that honours it renders text instead of an `<a>`. When such an item has children,
make it a disclosure so keyboard and screen reader users can open it: the default theme renders
`<span tabindex="0" role="button" aria-haspopup="true" aria-expanded="false">` and its `hm.js` keeps `aria-expanded`
in step with hover and focus on wide screens (the sub-list opens by CSS the same way) and sets it to `true` where the
sub-list is always shown. A no-link item without children is a plain `<span>`. An item of type `entity`, `archive` or
`custom` saved without a target is rendered the same way.

### Menu locations (`menus`)

`theme.json` may carry a `"menus"` object that declares the menu locations the theme renders. It is not the `menu`
key above: `menu` lists the style presets of menu items, `menus` lists locations (and optional default items).
A declared location appears in the admin Location picker under the theme's name, and the theme can seed a menu for it.

```json
{
  "name": "kumo",
  "version": "1.0.0",
  "menus": {
    "header": { "title": "Main navigation", "default": [
      { "label": "Home", "url": "/" },
      { "label": "Blog", "archive": "post" }
    ] },
    "follow": { "title": "Follow us", "default": [
      { "label": "Mastodon", "url": "https://social.example/@kumo" }
    ] },
    "legal": {}
  }
}
```

| Part | Rule |
|---|---|
| Location name (the key) | `^[a-z][a-z0-9_-]{0,31}$`. The core locations `header`, `footer` and `sidebar` may be declared too. |
| Locations | At most 12. |
| Location keys | Only `title` and `default`; anything else is an error. |
| `title` | Optional, 1 to 40 characters, no control characters. Without it the capitalised name is shown. |
| `default` | Optional array of at most 24 items. Without it the location is only listed in the picker and no menu is seeded. |
| Item | `label` (required, 1 to 60 characters, no control characters) and exactly one of `url` or `archive`. No other keys. |
| `url` | A site path starting with a single `/`, or an `http(s)` URL with a host, up to 2048 characters. |
| `archive` | A schema slug, `^[a-z][a-z0-9_-]{0,63}$`. It resolves to that schema's archive path when the page renders, so the link follows the site's URL patterns. The seeded item also stores the path it resolved to, which only a downgrade to an older release uses. |

Items are flat; use the admin to nest them afterwards.

**Checking.** `hatamoto theme check` and `theme pack` (with or without `--registry`) refuse a theme whose `menus` breaks
any rule, with a message that names the field, for example `theme.json: menus.follow.default[0]: set either url or archive, not both`.
An installed theme with an invalid block still loads: the block is ignored when the site renders, and a warning is logged
when the theme is activated or updated.

**Seeding.**

- Activating a theme creates, for each declared location that has default items and that no menu holds yet, a menu titled
  like the location with the location name as its slug.
- Updating the active theme seeds only locations the previous version did not declare; updating a theme that is not
  active seeds nothing.
- A theme that declares `header` or `footer` with no default items still leaves the site its core Header and Footer
  (created empty when setup runs); declared defaults win where they exist.
- Seeding never changes or deletes a menu. A menu the owner deleted comes back only when the theme is activated again.
  Switching to another theme leaves every menu alone.

A menu is the only source of navigation: a location with no menu, or an assigned menu with no items, renders nothing,
and there is no automatic page list any more. Use `menu "follow"` in a template to read a location (see the
[template functions](site/themes/template-funcs.md)); `.Site.Nav` is the `header` menu.

### Design tokens (`builder.tokens`)

`theme.json` may carry `"builder": {"tokens": true}`. A theme that sets it gets the site's design tokens as CSS
custom properties in the builder style block (`:root{--hm-space-4:1.25rem;...}`, only values that differ from the
defaults) and the `fs` style as `var(--hm-fs-<name>,<literal>)`. A theme may define or override the same variables
in its own CSS (`--hm-surface`, `--hm-muted`, `--hm-accent`, `--hm-space-0` to `--hm-space-12`, `--hm-fs-xs` to
`--hm-fs-4xl`, `--hm-shadow-sm|md|lg`) as defaults; a value the owner sets in Settings wins when the block comes
later in the head. Without the flag nothing changes. See [BUILDER.md](BUILDER.md#design-system).

### Strict script policy (`csp.strictScripts`)

`theme.json` may carry `"csp": {"strictScripts": true}`. Public pages of a theme that sets it are served with
`script-src 'self'` (plus the captcha provider's origins when one is configured) instead of
`script-src 'self' 'unsafe-inline'`; every other directive is unchanged. By opting in the theme promises that it
emits no inline executable `<script>`, no `on*=` attribute and no `javascript:` URL on public pages. `<script src>`,
`type="module"` islands and `application/ld+json` data blocks are fine. The default theme opts in; a theme without
the key keeps the previous policy byte for byte. There is no nonce: public HTML is shared through the page cache, so
a per-request nonce would go stale. `style-src` still allows `'unsafe-inline'` (tokens, builder CSS, `style=` in
content). The admin preview and canvas responses keep the previous policy (the canvas bridge is an inline script).

### Font and style hosts (`csp.fontHosts`, `csp.styleHosts`)

`theme.json` may list the hosts its pages load web fonts and stylesheets from:
`"csp": {"fontHosts": ["fonts.gstatic.com"], "styleHosts": ["fonts.googleapis.com"]}`.
Public pages of the theme then send `font-src 'self' https://fonts.gstatic.com` and
`style-src 'self' 'unsafe-inline' https://fonts.googleapis.com`. Nothing else changes, and a theme
without the keys keeps the previous policy byte for byte. An entry is a host name or `https://` plus
a host name, with no path, port, IP address or wildcard, and each list holds at most 8. `theme check`
and `theme pack` refuse a malformed list; an installed theme drops invalid entries. The keys apply to
public pages and to the access, comment sign-in and confirmation notices. The admin preview and canvas
ignore them.

`theme check` prints a `warning:` line for every `@font-face` URL, `@import`, `<link rel="stylesheet">`
or `<link rel="preload" as="font">` on a host the policy would block, and still passes. Self-hosting the
files under `assets/fonts/` needs no key and avoids a third-party request.

### Link prefetch (`prefetch`)

Public pages carry one `<script type="speculationrules">` block before `</head>`. It asks the browser to prefetch
(never prerender) same-site links on hover, at moderate eagerness, so the next page is often already fetched when the
visitor clicks. The block is a data block, not an executable script. It skips the admin address `/admin`, the
non-page routes (`/p/`, `/api/`, `/plugin-ui/`, `/forms/`, `/auth/`, `/preview/`, `/media/`, `/theme/`, `/fonts/`,
`/.well-known/`, `/-/`, health, sitemap and feed paths), anything with `logout` in its path, links with a query
string, and `.xml`, `.pdf`, `.zip`, `.txt` and `.ico` files. A custom admin address is never printed on public
pages. If a theme already prints its own `speculationrules` block, the core adds none.

`theme.json` may carry `"prefetch": false` to switch the block off; absent or `true` keeps it. There is no admin
setting. Editor frames (preview and canvas) and access notices carry no block. The strict policy
(`csp.strictScripts`) allows the block with the `'inline-speculation-rules'` keyword in `script-src`, which permits
speculation rules only, never an executable inline script; the default policy already allows inline script and is
unchanged.

### Preloading fonts and images (`preload`)

`theme.json` may carry `"preload": ["fonts/body.woff2", "img/hero.webp"]`: names of files under `assets/`, with or
without the `/theme/assets/` prefix. Every public page gets one `<link rel="preload">` per usable entry before
`</head>`, so the browser fetches the file while it is still downloading the stylesheet that names it, instead of
after. Fonts (`.woff2`, `.woff`, `.ttf`, `.otf`) are preloaded with `as="font"`, their MIME type and `crossorigin`;
images (`.avif`, `.webp`, `.png`, `.jpg`, `.jpeg`, `.svg`) with `as="image"`. The `href` is the versioned address
(`?v=<hash>`, see `asset`), which is the address the stylesheet bundle uses for the same file, so the preloaded
response is reused. Entries of another type, names that are not a file in the theme and duplicates are skipped, and
at most 4 are used. Preload only what every page shows above the fold, typically the body font: a preloaded file that
a page does not use costs bandwidth and the browser warns about it. The default theme preloads nothing.

### Code highlighting in rich text (`code.highlight`)

`theme.json` may carry `"code": {"highlight": true}`. Entry bodies (single, blog, docs, pages and previews) of a
theme that sets it get `span.hm-tok.hm-tok--k|s|c|n|f` inside every `pre > code` whose `class` has a `language-x`
word. The work is done on the server; no script is involved. Languages and their aliases: `bash` (`sh`, `shell`,
`zsh`), `json`, `yaml` (`yml`), `go`, `js` (`javascript`, `ts`, `typescript`, `tsx`, `jsx`), `html` (`htm`, `xml`),
`css` and `sql`. An unknown or missing language stays plain. Only plain-text code is highlighted: a `code` element
with child tags is left alone. Caps: 64 KB of code text per block, and 256 KB of highlighted output per entry body (per `hlrich` call);
over either, the block stays as it was.

Escaping guarantee: the code text is decoded, tokenised, and every piece is HTML-escaped again; the only markup the
pass adds is the span. Bytes outside code elements are unchanged. A theme without the key renders exactly as before,
and released versions that do not know the key ignore it. The default theme opts in.

`hlrich v` does the same for theme-owned rich text, with or without the flag. A `template.HTML` value is highlighted
as it is; a string is sanitised with the rich-text policy first. Feeds, `llms.txt` and section rich text are not
highlighted; call `hlrich` in a section template to do it there.

### Layout parts (`builder.parts`)

`theme.json` may list the slots the theme lets the site build in the builder:
`"builder": {"parts": ["header","footer","single","archive"]}` (unknown names are ignored). A slot is **active**
when the theme opted in, the owner assigned a part (Theme > Layout parts, stored in
`theme_extra.builder.parts`), and the part is a `theme_part` entity of that slot with a valid doc. Themes that did not
opt in render exactly as before, whatever is assigned.

Wrapper contract (nothing to write in the theme; authors never use a `.Part` field):

- `header` and `footer`: the part replaces the theme's `header` / `footer` partial.
- `single` and `archive`: the part replaces the `content` block of the layouts `single`, `single-<schema>`, `archive`
  and `archive-<schema>` (a theme whose entity pages use the `single` layout, as the default theme does, wraps pages too; the `home` layout is never wrapped). The part holds one `slot`; the theme's own content is rendered at the slot, so the part
  adds markup before and after it. The `home`, `taxonomy`, `author` and `search` layouts are never replaced.
- An `archive` part whose `slot` has `replace` set prints only its own markup before and after the slot: the theme's
  `content` block (its listing) is not drawn. Pair it with a `loop` of `from: "archive"` to build the archive in the
  builder. `replace` in any other part is `422 part_slot`; a `single` part is never replaced.
- The theme's original partial or block stays available and is the fallback: a part that is missing, of another
  slot, unparsable, has no slot (or two), or fails to render is ignored for that request and the theme's own markup is
  used.
- The part's CSS joins the page's `hm-builder-css`; the head must call `plugin-head` as for builder pages.

See [BUILDER.md](BUILDER.md#reuse).

### Builder pages (`page_doc`)

A page whose `attributes.page_doc` is a [builder](BUILDER.md) tree renders its layout nodes natively; the
theme's `section` partial renders v1-shaped nodes and is the only wrapper a `component` gets. The
`section` partial **must** print `.Comment` when set (the default partial does), because native nodes are
passed through it that way; a partial that ignores it wraps native nodes in a section. The head must
call `plugin-head`: the per-page `<style id="hm-builder-css">` is appended to it (the engine splices it before
`</head>` when the theme never prints it). Native nodes carry `class="hm-n-<id>"`. The `data-hm-node` marker
exists only in canvas output (`canvas: true` previews) and never on public pages.

Element settings (see [BUILDER.md](BUILDER.md#element-settings-builder-e6)) add markup a theme should style or leave alone:

* An image with a caption is `figure.hm-w-fig` with `figcaption.hm-w-cap`; a linked or lightbox image is `a.hm-w-imglink`
  (around the image, or the outermost element without a caption); a container with a link is `a.hm-c--link`. The core
  writes the default rules (`figure{margin:0}`, `.hm-w-cap`, block links, colour inherited, no underline) only on pages
  that use them; a theme overrides them with its own selectors. Images with a library `src` carry `width` and `height`
  attributes: keep `height:auto` in the theme CSS so the box scales.
* A page with a lightbox loads the core island `/builder/lightbox.<sha8>.js` and the dialog CSS (`.hm-lb`, class-only).
  The island builds a native `dialog` at click time; a theme can restyle the `.hm-lb*` classes but must not depend on them.
* Anchors are public `id` attributes chosen by authors. The core refuses, on save, ids the page itself uses: `main-content`,
  `toc`, `top`, `main`, `content`, any id starting `hm-`, any ending `-strip-label`, and the id of a node of the same page.
  A theme that prints its own ids should keep to the `hm-` prefix so authors cannot collide with them; the default theme is
  checked by a test that scans its templates. `scroll-behavior` and `scroll-margin-top` (a sticky header) are theme CSS:
  the core adds no scroll script.

## Theme endpoint

`GET /api/v1/render/theme` returns what the admin needs to build section forms.
Requires an authenticated `owner` or `editor`.

```json
{
  "name": "default",
  "version": "d316c2f6629b",
  "sections": [
    { "type": "hero", "title": "Hero", "description": "Headline and buttons", "schema": { "type": "object", "properties": {} } }
  ],
  "settings_schema": { "type": "object", "properties": {} }
}
```

`sections` is sorted by `type`; `version` changes whenever any theme file does.

## Preview endpoint

`POST /api/v1/render/preview` renders **unsaved** attributes as a full HTML
document. It never writes to the database or the cache.

Request (`application/json`, max 4 MiB, else `413`):

```json
{
  "entity_id": "optional uuid (puts data-hm-entity on <main>)",
  "schema": "page",
  "attributes": { "meta_title": "Draft", "page_sections": [ { "id": "s1", "type": "hero", "sort_order": 1, "content": {} } ] },
  "path": "optional local path, default /",
  "banner": "optional: draft | unsaved"
}
```

`banner` is additive: `draft` adds a "this draft is not published" note at the
top of the body, `unsaved` an "unsaved changes, not live yet" note. Absent or
unknown, the output is unchanged.

Response: `200 text/html`. Posted section content is sanitised exactly like
stored content (scripts removed, `data-hm-*` stripped from rich text). The
document is `noindex`, carries `data-hm-preview="true"`, and uses the live site
chrome (name, navigation, forms).

Headers: `Cache-Control: no-store`, `X-Frame-Options: SAMEORIGIN`,
`Content-Security-Policy: ... frame-ancestors 'self'`, `X-Robots-Tag: noindex`.

Access: `owner` or `editor`. `401` without credentials, `403` for other roles.
With cookie auth on (`ENABLE_COOKIE_AUTH`), the session-bound CSRF check
applies to unsafe methods: send the `csrf_token` from the login response body in
`X-CSRF-Token` (it is bound to the API session cookie; no CSRF cookie is set).
The request must also be same-origin. Bearer-token callers are exempt.

Canvas flag: with `"canvas": true` the response additionally carries the
editor bridge script (`<script id="hm-canvas-bridge">`, injected before the last
`</body>`, embedded in the Go binary). Nothing else differs from the same
request without the flag. The admin canvas editor uses it; see
`backend/web/admin/js/canvas/protocol.js` for the postMessage protocol v1; protocol v2 (any node,
in-place patching) is in [CANVAS.md](CANVAS.md). `data-hm-t` (section type or widget kind) is a canvas-only marker like
`data-hm-node`: it never appears in public output.

Fonts: `/theme/assets/*` responses carry `Access-Control-Allow-Origin: *`,
because an opaque-origin (sandboxed) iframe loads fonts in CORS mode.

Embedding: the preview HTML contains tenant-authored content and the theme's
inline scripts, so it must **never** run in the admin's origin. Do not use a bare
`<iframe srcdoc>`: a `srcdoc` document inherits the parent's origin and could
act with the editor's session. Fetch the HTML with the request above and embed
it as `<iframe sandbox="allow-scripts" srcdoc="...">` **without**
`allow-same-origin`; the document then runs in an opaque origin, with no access
to the admin's cookies, storage or DOM. (Its own `/theme/assets/hm.js` still
loads and runs.) The admin host intercepts link clicks if navigation is not
wanted. Pointing the iframe at a same-origin URL instead is only acceptable when
that response carries its own `Content-Security-Policy: sandbox allow-scripts`.

## Writing and submitting a theme

`theme.json` may carry `"screenshot": "assets/screenshot.webp"`, a preview image
under `assets/`. It is optional for a package you install yourself and required
for the registry. The file must be a PNG, WebP or JPEG (never SVG) of at most
2 MiB, 640 to 2560 pixels wide and 360 to 1600 high, at most 4,200,000 pixels
in total; the extension must match the format. Installing or loading a package
ignores a screenshot that breaks these rules. Only `theme check --registry`,
`theme pack --registry` and the registry build require it and check it
strictly. Check a theme directory with:

```sh
hatamoto theme check ./my-theme               # the same checks as pack, writes nothing, needs no key
hatamoto theme check ./my-theme --registry    # also the registry rules: a valid screenshot is required, "default" is refused
```

`theme check` also prints a `warning:` line (the exit code stays 0) for four template
mistakes that otherwise render wrong without an error:

- a `.css` file that is not bundled, unless a template links it by its path;
- `range` over a `query` result (`{{range $r}}` or `{{range query ...}}`): a query returns `{Items, Total, Page, Pages, Limit}`, so range over `$r.Items`;
- a dynamic tag name such as `<{{$tag}}>`, which `html/template` escapes into text: use `{{heading $level .Content.title}}`;
- in `sections/<type>.html`, a `.Content.<key>` that is neither a property nor an `x-hm-alias` of `schemas/<type>.json` (skipped when the section has no schema or the schema has no properties), a `.Page.<Field>` that a section's `.Page` does not have, or a dot field the section does not have.

These are advisory. The check is a text scan, not a template parser: in a section it reads only the
section's own dot, so a bare `.X` inside `range`, `with` or `block` or in another `define` is not
checked, and it does not follow variables such as `{{$c := .Content}}{{$c.key}}`.

To publish a theme, see [THEMES_WRITE_AND_SUBMIT.md](THEMES_WRITE_AND_SUBMIT.md#part-2-publish-your-theme).

## Plugins

Plugins built against SDK `0.2.0` or later can extend the renderer. A plugin
built against `^0.1` keeps working; it simply has no template or head
extensions.

**Template funcs** – `Deps.TemplateFunc(name, fn)` registers `plugin_<plugin>_<name>`
for every theme template. A `-` in the plugin name becomes `_` (plugin `acme-seo`,
func `badge` is `plugin_acme_seo_badge`; partials likewise: `plugin/acme_seo/badge`).
A registration the host rejects (bad name, trusted return type, duplicate) fails
the plugin's wiring with that error. `fn` returns a value or `(value, error)` of `string`,
`bool`, a number, or a slice/map of those. Funcs returning `template.HTML`,
`template.JS`, `template.URL`, `template.CSS`, `template.HTMLAttr` or
`template.Srcset` are rejected at registration: plugin output is always
escaped for its context, never trusted.

**Partials** – `Deps.TemplatePartial(name, src)` registers an `html/template`
source as the partial `plugin/<plugin>/<name>`; a theme includes it with
`{{template "plugin/acme/banner" .}}`. A partial that fails to parse is skipped
with a warning; the page still renders.

**Site graph**: the generic JSON-LD graph in the head holds an Organization, a WebSite and, on a site with several public locales, a LocalBusiness for the page's locale. Every new key prints only when its setting is filled in, so a one-language site prints the same graph as before. On locale pages of a site with two or more locales the Organization also prints `areaServed` (one `Country` per locale) and a `contactPoint` per locale with a phone plus the site-wide points (an object for one point, a list for several). The Organization `address` and `telephone` follow the site setting "Organisation address on locale pages" (Settings > Locales > Business details): the site address on every page (the default), the locale's office with none when it has no office, or the locale's office with the site address as the fallback. Shared pages and one-locale sites always use the site address. The logo prints as an `ImageObject` with `width` and `height` only when "Print the logo with its width and height" is on and the image size is known; otherwise it stays a plain URL. The LocalBusiness prints `url` (the locale home), `image`, `description`, `legalName` (the card's business name), `geo` as numbers, one opening-hours block as an object and several as a list, and `specialOpeningHoursSpecification` for special hours. The extended details print only when set: identifiers, founders, a parent organisation, brands, knowledge areas, awards, memberships, services and booking and order links on the Organization (site-wide values) and on the LocalBusiness (the locale's values); payment methods, service radius, public access, free entry and amenities on the LocalBusiness only, and reservations and the menu address only on a food business type (`Restaurant`, `BarOrPub`, `Bakery`, `CafeOrCoffeeShop`, `Winery`, `Brewery`, `Distillery`, `IceCreamShop`, `FastFoodRestaurant`). Place and worship types (`Museum`, `PlaceOfWorship`, `Church`, ...) print no `priceRange`, `currenciesAccepted` or `paymentAccepted`. Plugins can add keys and nodes with the `render.site_graph` filter (see [PLUGIN_API.md](PLUGIN_API.md#sitegraph)).

**Head tags** – the `render.head` filter (`sdk.RenderHead`) receives the page
(`Path`, `Language`, `SchemaSlug`, `EntityID` and, on a site with several public
locales, `Locale` and `Segment`: the page's locale tag and its URL prefix
segment, the latter empty for a locale served without a prefix) and appends structured tags. A
plugin never supplies raw HTML:

| `Kind` | Allowed `Attrs` |
| --- | --- |
| `meta` | `name`, `property`, `content` |
| `link` | `rel`, `href`, `type`, `hreflang`, `crossorigin` |
| `script-src` | `src`, `crossorigin` |
| `jsonld` | `JSONLD` document (emitted as `application/ld+json`) |

Other attributes and unsafe URL schemes (`javascript:`, `data:`, ...) are
dropped, and values are attribute-escaped. The filter has a 2 s deadline and is
fail-open: a panic, error or timeout leaves the head without the plugin's tags.

## Feeds, internal links and plugin asset slots

**Feeds.** When the site has a `post` schema, `/feed.xml` (RSS 2.0) and
`/atom.xml` (Atom 1.0) list the 20 newest published posts with their sanitised
bodies, absolute links and the author attribute. The default `head` partial
advertises both with `<link rel="alternate">` (`.Feeds` in the head view); a
theme with its own `head.html` should range over `.Feeds` to keep that. A type
with `settings.feed` and an `archive_path` also publishes `<archive_path>/feed.xml`
and `atom.xml` (see [URL patterns](URL_PATTERNS.md)); its archive page (every
`?page=N`, not group pages) adds two `.Feeds` entries titled `<site name>: <plural>`,
so a theme that ranges over `.Feeds` needs no change.

**Internal links.** The editor stores links to other entities as
`<a data-entity-id="UUID" href="...">`. At render time every such link in
section rich text, `html` fields and the post body (`.Body`) gets the target's
current public path, resolved in one query for the page, so a slug or URL
pattern change cannot leave a stale link. Targets that are not published keep
their stored href. Themes need to do nothing.

**Plugin asset slots.** `layouts/base.html` calls `{{template "plugin-head" .}}`
just before `</head>` and `{{template "plugin-body" .}}` just before `</body>`
(defined in `partials/plugin-assets.html`). The host fills `.PluginHead` with
`<link rel="stylesheet">` and `.PluginBody` with `<script defer>` tags for every
loaded plugin whose package ships `assets/plugin.css` and/or `assets/plugin.js`
(served at `/p/<plugin>/assets/...`; see [PACKAGES.md](PACKAGES.md)). The slots
render nothing while no plugin ships them. A theme with its own `base.html`
must call both partials to receive plugin assets.

## Interactivity

The default theme works with JavaScript off:

- Forms post `application/x-www-form-urlencoded` to `POST /forms/{slug}/submit`
  and the server answers `303` back to the page with `?submitted=1` (success
  banner) or `?form_error=1`; a form set to go to a page after sending answers
  `303` to that page instead (`.SuccessURL` on the form view). A hidden honeypot field (`hm_website`) silently
  drops bots. The endpoint is rate limited per IP.
- Navigation is a `<details>` element.

`/theme/assets/hm.js` (~70 lines, no dependencies) upgrades this: it submits
forms as JSON to `/api/v1/public/forms/{slug}/submit` and shows the success
message in place (or, when the form has a success redirect URL, goes there
after the `hm:conversion` event), falling back to the native post on any failure; Escape closes
the menu. A theme may replace or drop `hm.js`.

A theme that builds its own form markup gets two more things on the form view.
Each field has `.Autocomplete`, the HTML autofill words to use (the owner's
setting, or one inferred for email, phone and a few exact names such as
`full_name`); render it as `autocomplete="{{.}}"` on the input, textarea or
select when it is not empty, and leave the attribute out otherwise. And the
success message is `<p class="hm-form__success" role="status" tabindex="-1"
autofocus>`: `autofocus` moves focus to it when the page loads after a plain
post (`?submitted=1`), and `hm.js` focuses the message it inserts in place, so
keyboard and screen reader users land on the confirmation. Do the same in your
own markup and scripts.

Comments work the same way. The comment form posts with a plain `POST` and the
server answers `303`. The default form also carries `hx-post`, `hx-target` and
`hx-swap` attributes: a theme that loads [htmx](https://htmx.org) gets the answer
as a fragment (the form, with the new comment inserted at the top of
`#hm-comments-list`) without a page reload. Core only adds the attributes; the theme
ships htmx as its own asset, which keeps a strict script policy intact (see
[Strict script policy](#strict-script-policy-cspstrictscripts)). Without htmx the
attributes do nothing.

## Static mode

With static hosting on, the engine renders pages for a static host (see [STATIC_EXPORT.md](STATIC_EXPORT.md)). Hatamoto rewrites the rendered pages, so a theme changes nothing:

- Double-quoted `action`, `formaction` and `hx-post` values, and `<a href>` values, that point at an island path are changed to point at the live origin (for example `https://live.example.net`).
- The comment form becomes a placeholder that the core script `hm-live.js` fills from the live origin; without JavaScript it is a link to the form there.
- `<meta name="hm-live-origin" content="https://live.example.net">` is inserted first in `<head>`.
- The JSON-LD `SearchAction` points at the live search.

A theme with its own JavaScript must prefix island calls with the content of that meta tag, and match form actions with `new URL(action, location.href)` instead of a regular expression on the raw attribute.

A hand-built `?page=N` link in `<a href>` or `<link rel="prev|next">` is rewritten to the exported listing page (`/blog/page/2/`), so use `page` as the only query key. An `hx-post` island may send these htmx request headers to the live origin: `HX-Request`, `HX-Current-URL`, `HX-Target`, `HX-Trigger`, `HX-Trigger-Name`, `HX-Boosted`, `HX-Prompt`.

If the static host sets a Content Security Policy, it must allow the live origin in `connect-src`, `form-action` and `script-src`. On the same host, island URLs point at the site address, and the policy needs the live origin only for a separate live origin (see [Hosting setups](STATIC_EXPORT.md#hosting-setups)).

Search results on the live origin link to the static site. The static export renders requests that are marked as export: no redirect, and links stay relative.

## Site icons

`assets/icons/` holds the site icons. Go serves them at the site root
(`/favicon.ico`, `/favicon-16.png`, `/favicon-32.png`, `/apple-icon.png`,
`/icon-192.png`, `/icon-512.png`) with a 30 day cache; the default theme ships a
set, and a theme overrides any of them by shipping a file of the same name.

## Headless mode

The public JSON page endpoints are gone: the Go renderer is the only public
front end. The remaining `/api/v1/public/...` routes are forms, sitemaps,
`llms.txt`, the knowledge graph, taxonomy archives and the read-only content
API (`/content/{schema}`, `/terms/{kind}`, off by default). The API is a second
output of the same data, not a second renderer. The same binary serves
the admin. See `docs/deploy/caddy-hatamoto.md`.

## Known gaps

- **`related_articles` deferred.** The section is not in the default theme.
- **Archive listing is minimal.** Archive URLs render the heading and
  description; a full item listing and pagination are not in the default theme.

> Widgets shipped by a theme package are not supported: a theme package cannot hold `widgets/`. Page-builder widgets come from plugin packages, see [WIDGET_PACKS.md](WIDGET_PACKS.md).
