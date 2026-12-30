---
title: Template functions
nav_title: Template functions
description: Every function you can call from a theme template, with what it returns and how it behaves on bad input.
---

This page lists every function you can call from a theme template, grouped by what it does: editor markers, safe links and images, lists and numbers, text, dates, HTML, navigation, content queries and plugin functions. To see several of them at work in one section, follow [Add a section](add-a-section.md).

## Behaviour

Every function here is generic (nothing in it knows a site, a language or a schema) and fail-open: bad input gives a zero value, never a failed render. The one exception is `dict`, which returns an error for an odd number of arguments or a non-string key. None returns trusted markup except `sanitisedHTML`, `sanitisedSectionHTML`, `hl`, `hlrich` and `heading`, so `html/template` escapes every other result. This page was checked against the function maps in `backend/internal/render/funcs.go`, `funcs_extra.go` and `datafuncs.go`.

## Markers

Never write `data-hm-*` attributes by hand. The `section` partial already adds `<section {{hmsec .}}>`, so section templates do not repeat it. A theme that ships its own `section` partial puts `{{hmsec .}}` on its own element (see [Change the section wrapper](sections.md#change-the-section-wrapper)).

- `hmsec .` prints `data-hm-section` and `data-hm-type`, an `id` with the section id when that id is a short slug (so `/#quickstart` scrolls to it), and `data-hm-needs-live` for a section that only works on a live site (one a plugin placed).
- `hmf "heading"` prints `data-hm-field="heading"`. Path segments are joined with dots, so `{{hmf "faqs" $i "answer"}}` gives `faqs.2.answer`.
- `hment id` prints `data-hm-entity` and is used on `<main>` in `base.html`.

See [Builder contract](builder-contract.md) for what the editor does with them.

## URLs and media

`cta`, `safeurl` and `safeHref` are the same function: they validate an href and allow only `http`, `https`, `mailto`, `tel`, `sms` and relative targets. Anything else becomes `#`. `telHref` builds a `tel:` link, keeping digits and a leading `+`. A `mailto:` link from these functions is encoded after the page is rendered (see [Email protection](engine-details.md#email-protection)), so a theme must not compare the rendered HTML against the literal address.

`imgsrc` allows http, https, relative and raster `data:` image URLs and returns `""` otherwise. `embedAllowed` reports whether an iframe address is on the allowed list, and additionally accepts Google Maps and OpenStreetMap embeds. `srcset .Entity.Image` returns `"/media/a_medium.jpg 300w, ..., /media/a.jpg 3000w"` built from the 300, 1024, 1600 and 2400 px copies of a stored media file that are narrower than the original, then the original (the square thumbnail is skipped). It returns `""` for remote URLs and for files with no copies. It lists only copies in the original format. `picturesources .Entity.Image "100vw"` (the second argument is the `sizes` attribute) returns the `<source>` elements (AVIF, then WebP) for the same file, or `""` when there are none; put it inside `<picture>` before the `<img>`: `<picture>{{picturesources .Entity.Image "100vw"}}<img src="..." srcset="{{srcset .Entity.Image}}" sizes="100vw"></picture>`.

`asset "js/site.js"` returns the address of a file under the theme's `assets/` folder with its content version attached, for example `/theme/assets/js/site.js?v=0123456789ab`. Use it for scripts, images and fonts a layout or partial links by hand: a request that carries the file's current version is cached for a year (`immutable`), and the address changes as soon as the file does. A name that matches no file comes back without the version.

### Iframe embed hosts

Both sanitiser policies (rich text and html sections) and `embedAllowed` keep an `<iframe src>` only for https URLs on an allowed host. `HATAMOTO_EMBED_HOSTS` is a comma-separated list of host names, with no scheme, port or wildcard. The list adds hosts on top of the providers switched on in Settings > Embeds (by default YouTube, Vimeo and six more, each with its own player path). The editor's embed tool produces the player addresses of the enabled providers. Invalid entries are ignored, and changing the variable needs a restart.

## Collections and arithmetic

`dict k1 v1 k2 v2 ...` builds a map, `list a b c` a slice, `seq n` the integers 0 to n minus 1 (at most 1000), `join slice sep` joins values, and `default fallback value` returns the fallback for an empty value. `year` returns the current year.

Arithmetic works on integers. Floats are truncated, numeric strings are parsed, anything else counts as 0, and operands are clamped to about plus or minus 2 billion so a result never wraps.

| Func | Result |
| --- | --- |
| `add a b`, `sub a b`, `mul a b` | integer result |
| `div a b` | truncates toward zero; division by zero gives 0 |
| `mod a b` | remainder; modulo by zero gives 0 |

## Strings

The subject comes first, like `hasPrefix`. Numbers are accepted where a string is expected, and other values (`nil`, maps) read as `""`.

| Func | Result |
| --- | --- |
| `lower s`, `upper s` | case-mapped string |
| `trim s` | surrounding whitespace removed |
| `trimPrefix s p`, `trimSuffix s p` | `s` without the prefix or suffix when present |
| `contains s sub`, `hasPrefix s p`, `hasSuffix s p` | `bool` |
| `replace s old new` | every `old` replaced by `new` |
| `split s sep` | `[]string`, at most 1000 parts (an empty `sep` splits into characters) |
| `atoi v` | `int` from a string, number or `nil`; anything unparseable is `0` |

## Dates, reading time and JSON

`formatDate t layout [zone]` takes a `time.Time`, `*time.Time` or an RFC 3339 or `2006-01-02` string, and a Go time layout (`"2 January 2006"` gives `13 October 2026`). Zero or unparseable values give `""`, and month names are English. Dates print in the value's own zone (UTC for stored timestamps). Pass an IANA zone as a third argument to convert first: `formatDate .PublishedAt "2 January 2006" "Australia/Sydney"`. An unknown zone is ignored.

`readingTime v` returns whole minutes (200 words per minute) of an HTML string's text: at least 1 for any text, 0 for none.

`fromJSON s` decodes a JSON string (plugin functions always return strings) into `map[string]any`, `[]any`, `string`, `float64`, `bool` or `nil`. Input over 1 MiB, empty input and invalid JSON give `nil`:

```gotemplate
{{with fromJSON (plugin_acme_rows .Path)}}{{range .}}<li>{{.title}}</li>{{end}}{{end}}
```

To show a value that changes often, such as a price, have the plugin keep it in its own store and print it with `{{ plugin_<name>_<func> ... }}`. The result is escaped as text and needs no approval. A plugin that must change content itself can ask the owner for an approval on its **Automatic updates** tab; see [Data, routes and cron](../plugins/data-routes-cron.md#update-content-on-a-schedule-standing-approvals).

## HTML helpers

**`sanitisedHTML v`** runs rich text, such as a TipTap body in `.Attrs.content`, through the rich-text sanitiser with `data-hm-*` stripped, and emits it unescaped. A missing or non-string value gives an empty string.

**`sanitisedSectionHTML v`** applies the policy html sections are sanitised with on save, and emits it unescaped. Use it for markup a plugin function built, because the rich-text policy drops `id`, `style`, `aria-*` and `data-*`, which such fragments need. It keeps `class`, `id`, `role`, a vetted `style`, a fixed set of `aria-*` and `data-*`, and links with allowed schemes. It removes `script`, `style` blocks, forms, event handlers, `javascript:` URLs, `data-hm-*` and iframes off the allowlist.

**`hl lang source`** highlights source text for `code` fields. It HTML-escapes the source first, then wraps strings, comments and a small keyword set in `<span class="hm-tok hm-tok--k|s|c">`, so the output is built only from escaped input. `#` comments are highlighted for every language except `go`, `js`, `javascript` and `html`.

**`hlrich v`** highlights code blocks in rich text for a theme that owns the markup. A `template.HTML` value is highlighted as it is; a string is sanitised with the rich-text policy first. Inside `pre > code` with a `language-x` class it wraps keywords, strings, comments, numbers and function calls in `<span class="hm-tok hm-tok--k|s|c|n|f">`, and every piece of code text is HTML-escaped again. Only plain-text code is touched, a block over 64 KB stays as it was, and so does any block that would take one entry body (one `hlrich` call) past 256 KB of highlighted output, and anything that is not a string or `template.HTML` gives an empty string. The `code.highlight` key in `theme.json` does the same for entry bodies.

**`heading level text`** returns `text` as an `<hN>` element, for example `heading 2 .Content.title` gives `<h2>Title</h2>`. The level is clamped to 1-6 and the text is HTML-escaped, so the only markup is the fixed tag. A rich-text value (`template.HTML`) is reduced to plain text first. The output has no attributes, so the canvas shows no inline-edit marker for it. Use it for a heading level held in a variable, because `<{{$tag}}>` is escaped into text by `html/template`. It is for element context only.

## Navigation helpers

**`menu "header"`** returns the items of the menu at a location, like `.Site.Nav`, for example `menu "footer"` or a location the theme declares such as `menu "follow"`. A location with no menu, or a menu with no items, returns an empty list. Each `NavItem` has `Label`, `Href`, `Target` and `Children`.

**`navctx` and `navlink`** normalise the two call styles of the default navigation partials (a plain `[]NavItem`, or a `dict` with `Items` and `Path`).

**`paginate .Pagination`** returns page links `{N, URL, Current, Gap}` for the first page, the last page and the current page plus or minus 2, with gaps.

**`navPos nav path`** locates a path in a menu tree and returns a `NavPosition`:

| Field | Meaning |
| --- | --- |
| `.Trail` | ancestors of the current item, root first, excluding the current item (parents without an `Href` may appear) |
| `.Current` | the matching `NavItem`, or nil |
| `.Prev`, `.Next` | the depth-first neighbours that have an `Href`, or nil. A menu item without a link has the `Href` `#`, which counts as no link, so group labels are never a neighbour |

The walk is depth-first, parents before children, and the path is matched after removing the query string, fragment and trailing slash. A missing path, an empty menu or nil input returns the zero value.

```gotemplate
{{$pos := navPos (menu "sidebar") .Path}}
{{with $pos.Prev}}<a rel="prev" href="{{.Href}}">{{.Label}}</a>{{end}}
{{with $pos.Next}}<a rel="next" href="{{.Href}}">{{.Label}}</a>{{end}}
```

**`docBody .Body`** takes the already-sanitised body and returns a `DocBody` with two fields: `.HTML`, the body with an `id` on every `h2` and `h3`, and `.TOC`, a list of `{ID, Text, Level}` items where `Level` is 2 or 3. Ids are a lower-case ASCII slug of the heading text, an empty slug becomes `section`, collisions are suffixed `-2`, `-3`, the ids `main-content`, `toc` and `top` are never used, and a heading that already has an id keeps it. An empty body returns the zero value, and TOC text is escaped by `html/template`. Nothing runs unless a layout calls it.

```gotemplate
{{$b := docBody .Body}}
<div class="hm-prose">{{$b.HTML}}</div>
{{range $b.TOC}}<a href="#{{.ID}}">{{.Text}}</a>{{end}}
```

## Text, list and pager helpers

All of these are pure and fail-open: bad input gives the zero value, never an error. None returns `template.HTML` except the `html` key of `toc`, which only accepts `template.HTML` (like `docBody`), so `html/template` still escapes every other result.

**`excerpt s n`** returns the plain text of `s` (script and style blocks dropped, tags replaced by a space, entities decoded, whitespace collapsed) cut to at most `n` characters at a word boundary, with `...` appended when it was cut. `n <= 0` gives `""`.

```gotemplate
<p>{{excerpt .Body 160}}</p>
```

**`plainText s`** returns the plain text of `s`: tags removed (block tags such as `<p>` become a space, inline tags leave no gap), entities decoded, whitespace collapsed, and `""` when nothing is left. It keeps at most 100,000 characters (longer text is cut, without `...`), and returns a plain string, so `html/template` escapes it for its context.

```gotemplate
{{$t := plainText .Body}}{{if $t}}<meta name="x" content="{{$t}}">{{end}}
```

**`initial s`** returns the first letter of `s`, upper-cased, or `""` when it has none.

```gotemplate
<span class="avatar">{{initial .Author.Name}}</span>
```

**`isBlankHTML s`** is true when `s` shows nothing: no text (non-breaking spaces count as blank, script and style are ignored) and no `img`, `iframe`, `video`, `audio`, `embed`, `object`, `svg`, `picture` or `canvas`. Empty input is blank.

```gotemplate
{{if not (isBlankHTML .Body)}}<div class="hm-prose">{{.Body}}</div>{{end}}
```

**`toc body`** takes a `template.HTML` value such as `.Body` (a plain string fails the render, so untrusted text is never promoted to markup), gives its `h2` headings an id and returns a map with two keys: `html` (the body with the ids) and `items` (a list of `{ID, Text}`). Ids follow the `docBody` rules (slug, `-2`, `-3`, reserved ids skipped, an existing id kept). Only `h2` counts, and headings inside `pre` or `code` are ignored. Empty input gives `html` `""` and no items.

```gotemplate
{{$t := toc .Body}}
<ol>{{range $t.items}}<li><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ol>
<div class="hm-prose">{{$t.html}}</div>
```

**`groupBy items attr`** groups a slice in first-seen order and returns a list of `{Key, Items}`. `Items` is a slice of the input's own type, so `.Title` still works. `attr` is looked up per element as a map key, then an exported struct field, then an entry of the struct's `Attrs`. The match is exact and case-sensitive (`"Category"` is the field of a listing item, `"order"` an `Attrs` key), and fields promoted from an embedded struct are not looked up. The key is the value as text (`""` when missing). Only the first 1000 elements are used; anything that is not a slice gives no groups.

```gotemplate
{{range groupBy .Items "Category"}}<h3>{{.Key}}</h3>{{range .Items}}<a href="{{.URL}}">{{.Title}}</a>{{end}}{{end}}
```

**`sortBy items attr ...`** returns a stably sorted copy of a slice (the input is untouched), with the same lookup as `groupBy`. Extra arguments are further sort keys. Two numbers compare as numbers, two times chronologically, anything else as text (a bool is `false` or `true`, so false sorts first), and elements missing the attribute come last. Only the first 1000 elements are used; anything that is not a slice gives nil.

```gotemplate
{{range sortBy .Items "order" "Title"}}{{.Title}}{{end}}
```

**`pager .Pagination`** returns rows `{Kind, Page, Href, Current}` for a pagination control. `Kind` is `prev`, `page`, `gap` or `next`: the first page, the last page and the current page plus or minus 1 are `page` rows, a `gap` row (no `Page` or `Href`) marks skipped pages, and `prev` and `next` are left out on the first and last page. `prev` and `next` rows carry the target page in `Page` and its URL in `Href`; `Current` is true only on the `page` row of the current page. Like `paginate`, it takes a `*Pagination`; one page, nil or another type give no rows.

```gotemplate
<nav>{{range pager .Pagination}}{{if eq .Kind "gap"}}<span>...</span>{{else}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{if eq .Kind "page"}}{{.Page}}{{else}}{{.Kind}}{{end}}</a>{{end}}{{end}}</nav>
```

**`videoID url`** returns the id of a YouTube (`watch?v=`, `youtu.be/`, `/embed/`, `/shorts/`, `/live/`, also the `youtube-nocookie.com` host) or Vimeo (`vimeo.com/<digits>`, `player.vimeo.com/video/<digits>`) http or https URL, and `""` for anything else. It does not check the embed host allowlist.

```gotemplate
{{with videoID .Attrs.video}}<iframe src="https://www.youtube-nocookie.com/embed/{{.}}"></iframe>{{end}}
```

**`percent a b`** returns `a / b` as a whole percent, rounded half up (`percent 2 3` is 67). A zero `b` gives 0.

```gotemplate
<progress value="{{percent .Done .Total}}" max="100"></progress>
```

## Content queries

All of these are fail-open: an error or timeout gives no items and the page still renders. Limits for `recent`, `popular`, `related` and `terms` are clamped to 1 to 50.

- `recent "post" 5` returns the newest published entities of a schema.
- `popular "post" 5 30` returns the published entities of a schema with the most pageviews over the last 7, 30 or 90 days (default and fallback 30), the newest filling any gap. Views are the pageview beacons of the daily traffic rollup (visitors without script and bots are not counted), summed per entity over UTC days including today; only the 100 busiest pages of each day are kept, so a small page on a busy site can have no views. A landing path counts for the entity it serves: a trailing slash, a locale prefix and upper case add up (stored paths are lower case, so a slug with capitals or non-ASCII letters is never ranked). Entities without views follow, newest first, so the list is always full. The ranking refreshes about once a minute, and no count is ever shown.
- `related . 3` is the same as `call .Related 3`; pass `$` inside a `range`.
- `terms "category" 10` returns terms of a kind with published entities, most used first (`.Name`, `.URL`, `.Count`, `.Description`, `.Parent`).

### pageNum and queryParam

`pageNum .` is the request's `?page=` as an `int`: 1 by default, clamped to 1 to 1000, on every view. Inside a section pass its own `.`, which carries the page number too.

`queryParam . "name"` is the first value of the query parameter `name` as a string, cut to 200 bytes, or `""`. A request with a query string is never cached, so a theme can branch on it (for example `?days=7`) without a cache key, except for tracking parameters (`utm_*`, `gclid`, `fbclid` and similar), which are removed first so the page keeps its cache entry. `queryParam` returns `""` for them; attribution is read in the browser.

### t

`t . "key"` returns the theme's text for `key`, in the language of the page. `t . "n_results" .Total` also replaces every `{n}` in the text with its first extra argument. Pass the page data as the first argument: `.` in a layout, partial or section, or `$` inside a `range`. A partial called with `dict` has no page data of its own, so hand it the strings: `{{template "pager" dict "Strings" .Strings}}`, then `{{t . "next"}}` inside it. Without `Strings` the partial prints the theme's default text, not the page language's.

A key the theme did not declare returns the key itself, so a typo shows up on the page. The result is plain text and `html/template` escapes it where it prints, in an attribute as well as in the body. Keys are declared in `theme.json` and translated in the admin, see [Translate theme strings](translate-theme-strings.md).

```gotemplate
<a href="{{.Pagination.NextURL}}">{{t . "next"}}</a>
<p>{{t . "n_results" .Pagination.Total}}</p>
```

### tr

`tr . "core.consent.accept"` returns a public core string, such as a word of the consent banner, in the language of the page. The owner's text for the page's locale comes first, then the text for the site's default language, then the English text of the core. The IDs are the `core.*` entries of the core catalog. Theme strings are a separate set, read with `t`.

Name and value pairs fill the placeholders of the text: `tr . "core.form.required" "label" .Label` replaces `{label}`. A leading integer is the count: `tr . "core.x" 3` picks the plural form for 3 and fills `{n}`. An ID the core does not declare returns the ID itself, so a typo shows up on the page.

Pass the page data as the first argument, as with `t`: `.` in a layout, partial or section, or `$` inside a `range` or `with`. A partial called with `dict` needs a `"Localizer"` entry, for example `{{template "pager" dict "Localizer" .Localizer}}`. Any other value as the first argument prints the English text.

```gotemplate
<button>{{tr . "core.consent.accept"}}</button>
<p>{{tr . "core.form.required" "label" .Label}}</p>
```

`tr` is new after v1.5.10. A core that old has no `tr`, so a template that calls it fails to parse there with `function "tr" not defined`. A theme has no minimum-core field. If it uses `tr`, state the oldest core it supports in its description or readme, or leave `tr` out of themes that must run on older cores.

### trData

`trData . "core.form.sent"` returns the owner's text for the page's locale with the placeholders unfilled, or an empty string when the English text applies. Use it for a `data-*` attribute that a script reads, so English pages print no attribute and the script keeps its English default:

```gotemplate
<script src="{{.JSHref}}"{{with trData . "core.form.sent"}} data-hm-sent="{{.}}"{{end}} defer></script>
```

`trData` needs a core release after v1.5.10, like `tr`: an older core fails to parse a template that calls it with `function "trData" not defined`. State the oldest core your theme supports, or leave `trData` out.

The default `hm.js` reads four attributes from its own script tag: `data-hm-sent` (`core.form.sent`), `data-hm-not-accepted` (`core.form.not_accepted`), `data-hm-captcha-retry` (`core.form.captcha_retry`) and `data-hm-mode-light` (`core.theme.mode_light`). A theme that overrides `partials/scripts.html` without them keeps the English text in those messages.

### query

`query dict` lists published entities on any view and returns `{Items []RelatedItem, Total, Page, Pages, Limit int}`. Only `schema` is required.

| Key | Meaning |
| --- | --- |
| `schema` | schema slug (its aliases are included) |
| `attr` and `eq` | `attributes[attr]` equals `eq`: a string, or a number or boolean spelled the same. `attr` without `eq` requires the attribute to exist. A nil `eq` matches nothing, so guard optional values with `{{with}}`. Keys are `[A-Za-z0-9_-]`, at most 64 |
| `ref` and `ref_to` | entries whose reference attribute `ref` (a list or a single value) holds the entry id `ref_to`. Combines with `attr`. A nil or empty `ref_to`, or a missing `ref`, gives an empty result. The id is compared in lowercase, so ids stored in another spelling do not match |
| `author` | person slug; a person who is not public matches nothing |
| `term` | `"<kind>:<slug>"`, such as `"category:news"` |
| `order` | `-published_at` (default), `published_at`, `name`, `-name`, `attr:<key>`, `-attr:<key>` |
| `limit` | 1 to 100, default 12 |
| `status` | `published` (default) or `published+scheduled`, which adds scheduled items with only name, title, schema, date and the filter and order attributes, so embargoed content never leaks |
| `page` | 1 to 1000, and a page past the end returns the last page |

An unknown author, a missing or malformed term, an invalid `attr` key or an unknown schema gives an empty result, never an unfiltered one. It costs one `COUNT`, one `SELECT` and one batched author lookup, whatever the limit. Call it once and keep the result in a variable: a section that calls it runs it on each of its two executions.

```gotemplate
{{$r := query (dict "schema" "post" "attr" "series_slug" "eq" .Attrs.series_slug "order" "attr:series_part" "limit" 20 "page" (pageNum $))}}
{{range $r.Items}}<a href="{{.URL}}">{{.Attrs.series_part}}. {{.Title}}</a>{{end}}
{{if lt $r.Page $r.Pages}}<a href="?page={{add $r.Page 1}}">Next</a>{{end}}
```

**`attrValues schema attr limit`** returns the distinct non-empty string values of an attribute across a schema's published entities as `[]{Value, Count}`, sorted by value, with `limit` 1 to 500. It is one aggregate query: `{{range attrValues "post" "category" 50}}{{.Value}} ({{.Count}}){{end}}`.

### refs and ref

**`refs value`** turns a stored reference, such as `.Attrs.guests` (a list, or one string), into published entries. Each value is an entry id or a slug: a value shaped like an id is looked up by id only, and every other value is a slug (32 hex digits and `urn:uuid:` or braced forms count as ids, so a slug of that shape never matches; a slug shared by several entries gives the most recently published one). It returns `RelatedItem` cards in the stored order, each entry once, for at most the first 50 values. Drafts, scheduled, archived, deleted and hidden entries are skipped.

**`ref value`** returns the first of those cards, or nothing when none resolves, so wrap it in `{{with}}`.

Inside a `range` over cards use `.ID` instead of `.EntityID`; a card `ID` is empty on scheduled items and on items from a plugin data source.

A call runs one lookup for ids, one more only when slugs are present, and one batched URL and author lookup. It is not memoised, so keep the result in a variable. A failed lookup gives nothing and the page is not cached; cached pages refresh when any entry changes.

```gotemplate
{{range refs .Attrs.guests}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
{{with ref .Attrs.venue}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
{{range (query (dict "schema" "episode" "ref" "guests" "ref_to" .EntityID)).Items}}{{.Title}}{{end}}
```

A footer can show a fact from an entry chosen in a theme setting. Here `hours_entry` is a setting declared with `x-entity-schema`:

```gotemplate
{{with ref .Settings.hours_entry}}<p>Friday: {{.Attrs.hours.friday}}</p>{{end}}
```

`ref` and `refs` are template funcs. `ref_to` is only a key of the `query` dict, not a func.

## Plugin functions

A plugin registers `plugin_<plugin>_<name>`, with `-` in the plugin name becoming `_`: plugin `acme-seo`, function `badge`, template `plugin_acme_seo_badge`. Results are strings, bools, numbers or slices and maps of those, and are always escaped. Plugin partials are included with `{{template "plugin/acme_seo/badge" .}}`.
