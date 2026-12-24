---
title: Sections and schemas
nav_title: Sections
description: How section templates and their field lists work, the supported schema rules, every field kind, and the sections the built-in theme ships.
---

A section is a reusable block that an editor adds to a page: a hero, a list of features, a contact form. A theme defines which sections exist by shipping two files per type, a template in `sections/<type>.html` and a JSON Schema in `schemas/<type>.json`. There is no central registry: a type is available when its template exists, and the schema drives the admin form and tells the renderer which strings to sanitise. To build your first section step by step, follow [Add a section](add-a-section.md).

## The template

A section template must define `section-<type>`, where `<type>` matches `[a-z][a-z0-9_]*`. It receives the prepared section as dot:

| Field | Meaning |
| --- | --- |
| `.Content` | the section's `content` map, sanitised, with `x-hm-alias` names mapped to canonical names |
| `.ID`, `.Type`, `.Title` | stored section identity |
| `.Page` | page context: `.Forms` (form definitions by slug), `.Path`, `.Submitted`, `.FormError`, `.PageNum`, `.Params`, `.Strings`, `.Links`, `.Site` (the site details layouts read as `.Site`, menu in `.Site.Nav`), `.Kind` (the resolved page kind: `single`, `home`, `archive`, `taxonomy`, `author`, `search`, `notfound` or `page`; a view without a kind resolves to `single` for an entry and `page` otherwise, so it can differ from a layout's raw `.Kind` there) |
| `.Settings` | the active theme's settings, the same map layouts read |

A breadcrumb or title band can be a section: read `{{.Page.Site.Name}}` or `{{range .Page.Site.Nav}}`. The access notice shows no menu, so `.Page.Site.Nav` is empty there.

The engine wraps the output in `<section>` for you (through the `section` partial), so a template starts directly with its content. This is the call to action section from the default theme:

```gotemplate
{{define "section-cta"}}{{$c := .Content}}
<div class="hm-container hm-cta hm-cta--{{default "plain" $c.backgroundStyle}}{{if eq $c.layout "split"}} hm-cta--split{{end}}">
  <h2 class="hm-cta__headline" {{hmf "headline"}}>{{$c.headline}}</h2>
  {{with $c.subheadline}}<div class="hm-cta__subheadline" {{hmf "subheadline"}} data-hm-kind="richtext">{{.}}</div>{{end}}
  {{with $c.buttonText}}<p class="hm-cta__actions"><a class="hm-btn" href="{{cta $c.buttonUrl}}" {{hmf "buttonText"}}>{{.}}</a></p>{{end}}
</div>
{{end}}
```

Three habits make a section editable on the canvas. Put `{{hmf "path"}}` on every element whose text is exactly one stored field. Pass every link through `cta` so only safe schemes are emitted. Print rich text that the editor stores as `richtext` with `data-hm-kind="richtext"` on its wrapper. The functions are described in [Template functions](template-funcs.md).

Sections with `isVisible: false` are skipped, and the rest are ordered by `sort_order`. An unknown section type renders as the HTML comment `<!-- unknown section type: name -->`, with no marker. A section whose template fails to execute leaves `<!-- section render failed: type -->`, and the page is then served with `Cache-Control: private, no-cache, no-store` and not stored in the HTML cache, since the failure may be transient. Each section runs twice per uncached render, so template functions called from a section must be free of side effects.

### Change the section wrapper

The default `section` partial prints `<section class="hm-section hm-section--<type>">` around every section. A theme that reuses CSS written for other markup (for example child selectors such as `.content-area > h1`) can replace that element by shipping its own `partials/section.html`:

```gotemplate
{{define "section"}}{{if .Comment}}{{.CommentHTML}}{{else}}<div class="content-area" {{hmsec .}}>{{template "section-dispatch" .}}</div>{{end}}{{end}}
```

Keep three things from the default partial:

- `{{hmsec .}}` on exactly one element per section. It prints the `data-hm-section` and `data-hm-type` markers the editor uses to select a section on the canvas, and the section's anchor `id`. Without it click-to-edit stops working for every section.
- The `.Comment` branch. Native builder nodes and unknown section types pass through the partial as `.Comment`, and must be printed as they are.
- `{{template "section-dispatch" .}}` for the body. It picks the `section-<type>` template; calling `section-dispatch` from a layout instead of going through the partial drops the markers.

The element can be any tag, and it does not have to carry the `hm-section` classes. Your section templates then sit directly inside it.

## The schema

`schemas/<type>.json` describes the section's `content`. The supported JSON Schema subset is plain structural keywords: `type`, `properties`, `items`, `enum`, `default`, `title`, `description`, `required` and numeric or length bounds. The admin form cannot render `$ref`, `oneOf`, `anyOf`, `allOf` or `patternProperties`, so a schema using any of them is rejected when the theme loads, as is an unknown `x-hm-field` kind or an `x-hm-section.example` that is not an object, names a property the schema does not have, or has a value of the wrong type or outside an `enum`. The checks walk nested properties and array items.

Hatamoto adds three extensions:

| Keyword | Where | Meaning |
| --- | --- | --- |
| `x-hm-section` | top level | `{ "title", "description", "icon", "example" }`: `title`, `description` and `icon` are shown in the section picker. `example` is optional: the `content` stored when an editor inserts the section, so it does not start empty. It is checked when the theme loads: it must be an object whose keys are top-level property names, with values of the declared JSON types and, for an `enum`, one of its values. Load checks only keys, JSON types and `enum` values: the example must also meet the field's other constraints (`maxLength`, `pattern`, `format`, bounds), otherwise editors see validation errors after inserting. Older cores ignore it |
| `x-hm-field` | string property | the field kind, listed below |
| `x-hm-alias` | top-level property | alternative stored names, for example `form_slug` with alias `formSlug`; the renderer maps the alias to the canonical name before the template runs |

A complete schema:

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

### Field kinds

The legal values of `x-hm-field` are `plaintext`, `richtext`, `html`, `url`, `image`, `code`, `css` and `lines`.

- `lines` goes on an array of strings and edits it as a textarea with one item per line (the default is a comma separated tag list). Use it when an item can contain a comma, such as `htmx admin, no Node`.
- `plaintext` and `code` are escaped by the template. `code` is edited in a monospace textarea and rendered with `{{hl "go" .code}}`.
- `richtext` and `html` strings are sanitised at render time, and `data-hm-*` is stripped from them. They are sanitised again when content is saved, which reads the active theme's schemas.
- `url` and `image` hold addresses; print them through `cta` and `imgsrc`.
- `css` is edited like `code` and is for a theme's own `<style>` element. At render time every `<` that could start a tag (one followed by `/`, `!`, `?` or an ASCII letter, or the last character of the value) becomes the CSS escape `\3c `, so values joined in one `<style>` can never form `</style>`. A value containing `@import`, `expression(`, `javascript:`, `behavior:` or `-moz-binding` (case-insensitive) becomes empty. That deny-list is best-effort and can be bypassed with CSS escapes, so do not rely on it. The one guaranteed property is that the value cannot leave the `<style>` element. Emit it only inside a top-level `<style>` element, as `<style>{{.Content.css}}</style>`, never inside `<svg>` or an attribute.

Tenant content is untrusted HTML, which is why the sanitiser strips every `data-hm-*` attribute from `richtext` and `html` fields. See [Builder contract](builder-contract.md) for the trust rule.

`theme.json` may carry a `settings_schema` in the same subset for theme-level settings. The theme endpoint returns it as is.

### Code fields and shared partials

`{{hl "go" .code}}` HTML-escapes the source and wraps strings, comments and a small keyword set in `<span class="hm-tok hm-tok--k|s|c">`. The default theme ships two shared partials for this: `section-head` (eyebrow, heading and subheading) and `code-panel` (a framed `<pre>` plus an optional output strip), with `.hm-frame`, `.hm-code` and `.hm-outs` in `base.css`.

## Section library of the default theme

The default theme ships 24 section types: `card_columns`, `client_logos`, `comparison`, `contact_form`, `contact_info`, `content`, `cta`, `entry_list`, `faq`, `features`, `hero`, `html`, `link_directory`, `logo_strip`, `overview`, `pricing`, `process_steps`, `split`, `stats`, `sticky_sidebar`, `tag_strip`, `team`, `testimonials` and `value_proposition`. Each type has `sections/<type>.html`, `schemas/<type>.json` and `assets/css/sections/<type>.css`. Fields use camelCase.

The `entry_list` section lists published entries of one content type, for example the latest `post` entries under a "Latest news" heading. A theme overrides it with its own `sections/entry_list.html` (it must define `section-entry_list` and reads the same props); without one the default renders it. The empty text falls back to the theme string `entry_list_empty` and the link label to `entry_list_more`. Publishing an entry clears the page cache, so a listing never shows stale entries. The `menu_order` order follows the manual order set on the Reorder page; for a type with nested entries, positions are per parent, so entries of different parents interleave.

The `pricing` section can show a billing period switch (`periods`, two or three entries), a price per period on each tier (`prices`, falling back to the tier `price`) and a comparison table (`matrix`). The switch is made of radio buttons and CSS, so it works without JavaScript. A page without `periods` renders as before. A theme override with its own `sections/pricing.html` ignores the new keys and keeps its own markup. The theme strings are `pricing_periods_legend`, `pricing_compare`, `pricing_feature`, `pricing_yes` and `pricing_no`.

The `contact_form` section renders a form chosen in the editor. When that form has the spam check switched on and a captcha provider is set up, the section adds a `hm-form__captcha` element (with `data-hm-captcha` and `data-sitekey` attributes) right above the submit button, and `hm.js` fills it with the provider's widget. A theme's own contact form needs the same element. See "Spam protection" in [Settings reference](../admin/settings-users-email.md).

| Type | Fields | Notes |
| --- | --- | --- |
| `features` | `eyebrow, heading, subheading, variant (cards\|list\|bento), columns, features[{title, description, number, category, tags, badge}]` | `bento` is the framed grid with numbered cells |
| `content` | `layout (stack\|essay), eyebrow, asideGlyph, asideText, headline, body` | `essay` adds a sticky aside |
| `process_steps` | `eyebrow, heading, subheading, layout (list\|cards), steps[{number, title, description, code, where, whereUrl}]` | `cards` shows a code box per step; the cards stay inside the container width; `where` shows a small line under the step (for example where to find the setting), linked when `whereUrl` is set |
| `cta` | `headline, subheadline, buttonText, buttonUrl, backgroundStyle (plain\|tinted\|dark\|kasumi), layout (centered\|split)` | `kasumi` is the soft tinted band; `split` puts the text on the left and the button on the right, and stacks them on narrow screens |
| `entry_list` | `heading, subheading, schema, filterAttr, filterValue, term, order (newest\|oldest\|title\|menu_order), limit (1..24, default 6), display (cards\|rows), showImage, showExcerpt, showDate, moreLabel, moreUrl, emptyText` | published entries of one content type through `query`; the filter needs both `filterAttr` and `filterValue` and matches a value or a list containing it; `menu_order` is the Reorder page order and is refused on save for a type that cannot be reordered; a stored `limit` outside 1..24 is clamped and an unknown `order` falls back to newest |
| `pricing` | `heading, subheading, variant (cards\|table), tiers[{name, description, price, currency, billingPeriod, prices[{period, price, note}], features[{text, included, tooltip}], ctaText, ctaLink, isPopular, badgeText}], periods[{key, label, saving}] (2..3), matrix{heading, rows[{feature, group, values[]}]}` | periods switch without JavaScript; a missing period price falls back to `price`; `values` has one entry per tier, text, `yes` or `no`; a table |
| `tag_strip` | `label, items[]` | a label plus a row of short items |
| `split` | `eyebrow, heading, lede, footnote, layout, ratio, rowsStyle (definitions\|chips-grid), rows[{term, description}], panel{title, meta, code, language}, outputs[{label, value}], panelHeight (auto\|match)` | text column plus code panel; `match` stretches the panel to the height of the text column above 960px (the code panel grows, outputs sit at the bottom) |
| `card_columns` | `eyebrow, heading, subheading, columnCount, columns[{label, title, description, items[]}], notes[{title, text}]` | markers such as `columns.N.items.M` |
| `comparison` | `eyebrow, heading, subheading, sides[{tag, title, tone (negative\|positive), items[]}]` | glyphs are CSS pseudo-elements, never content |
| `hero` | includes optional `panel`, `commandChip`, `stripLabel`, `stripItems[]` and `backdrop (none\|grid)` | the code panel shows with `layout: split` and no image; `stripLabel` plus `stripItems` show a row of short items between the actions and the media (the label needs items to render); `backdrop: grid` draws a faint grid behind a taller hero |

Read the files under `backend/internal/render/themes/default/schemas/` for the remaining types; each schema is the authoritative field list.

## Checking coverage

Before you activate a theme, the admin lists the section types your content uses that the theme does not render, with a count per type. A package replacing the active theme asks for confirmation when it would drop section types in use. From the CLI, `hatamoto theme activate <name>` refuses while sections are missing unless you pass `--force`. Because a theme may be partial, you can also leave a section out on purpose and let the default theme render it: only the files you ship override the chain.

## Theme endpoint

The admin builds its section forms from `GET /api/v1/render/theme`, which requires an authenticated `owner` or `editor`:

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

`sections` is sorted by `type`, and `version` changes whenever any theme file does. The other render endpoint, which draws unsaved pages, is described in [Preview API](preview-api.md).
