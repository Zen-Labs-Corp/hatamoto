---
title: Translate theme strings
nav_title: Theme strings
description: Declare the words your theme prints in theme.json, read them in templates and let the site owner translate them for each locale.
next: template-funcs.md, package-format.md
---

A theme prints some words of its own: a search label, "Next", a navigation name. If they are typed into the templates, the site shows them in one language only. In this guide you move them into theme strings, so the owner can change each one for every locale of the site without editing the theme.

## Declare the strings

Add a `strings` object to `theme.json`. Each key is a name you choose and each value is the default text, in the language the theme is written in.

```json
{
  "name": "my-theme",
  "version": "1.0.0",
  "strings": {
    "read_more": "Read more",
    "next": "Next",
    "n_results": "{n} results"
  }
}
```

A key is a lower-case letter followed by up to 63 lower-case letters, digits or underscores. A text is 1 to 300 characters of plain text: no `<`, `>` or `&`, and no control characters. A theme holds at most 500 strings. `hatamoto theme check` and packing refuse a broken `strings` block; an installed package is not refused, and the invalid entries are ignored. The full rules are in [Package format](package-format.md#the-manifest).

## Use them in templates

Print a string with `t`, passing the page data first:

```gotemplate
<a class="more" href="{{.URL}}">{{t . "read_more"}}</a>
<p>{{t . "n_results" .Pagination.Total}}</p>
```

`{n}` in a text is replaced by the first argument after the key. No other placeholder is read. The result is plain text and is escaped where it prints, so it is safe in an attribute such as `aria-label`. Put markup around a string in the template, not inside it.

A partial called with `dict` has no page data of its own. Pass the strings in, then use the dict as the first argument:

```gotemplate
{{template "pager" dict "Next" .Pagination.NextURL "Strings" .Strings}}
```

```gotemplate
{{define "pager"}}<a href="{{.Next}}">{{t . "next"}}</a>{{end}}
```

A key that is not declared prints as the key itself, so a typo is easy to spot. Section templates can call `{{t . "key"}}` directly.

## Strings every theme has

A theme is layered over the built-in theme, so it inherits the built-in theme's strings and can declare the same key with its own default. One of them is read by core rather than by a template: `breadcrumb_home`, the first crumb of the breadcrumb trail. Its text is used in the visible trail and in the `BreadcrumbList` JSON-LD, unless the owner saved a home label under Settings > SEO > Breadcrumbs or the page belongs to a locale served under a prefix (then the crumb is the locale's name).

## How the owner translates them

The owner opens **Theme > Strings** (`<admin>/theme/strings`, owners only). On a site with more than one locale there is a tab for each locale; pick one. The page lists every string of the active theme with its key, the theme's default text and a field for the chosen locale. A blank field means "use the default". Saving writes only the filled fields and clears the page cache. On a branch the owner's save goes to the branch instead, one string at a time, and the live site keeps its texts until the branch is merged (see [Prepare changes on a branch](../admin/branches.md)).

The text shown on a public page is the first of these that exists:

1. the owner's text for the page's locale;
2. for the built-in theme only, the text of an installed [language pack](write-a-language-pack.md) for the page's locale, then for its base language (`fr` for `fr-CA`);
3. the owner's text for the site's default locale;
4. the theme's own text from `theme.json`.

A custom theme never gets pack text, not even one that extends the built-in theme: it keeps its own strings and the owner's text.

A theme that extends another theme inherits its strings: a layer's declaration wins over the same key in a layer below it, and the built-in theme is the last layer.

The owner's text is kept per theme and locale. Switching themes does not delete it, and it comes back if the theme is activated again. Keys the active theme no longer declares are ignored.

## What is not translated

Theme strings cover the words in your templates. They do not cover text that does not come from the theme: the page content, the consent banner and its buttons, the words a widget prints, form labels (set in the form) and the script `hm.js`. Each of those has its own setting or is part of the content.

The core's public words (the consent banner, script texts, form messages, widget labels, comment pages and error bodies) are the core catalog. The owner translates them under Settings > Locales > Language texts or with `hatamoto i18n import`. A template prints one with [`tr`](template-funcs.md#tr). Do not read `.Localizer` in a template: it is internal and may change. Use `tr`.

A language pack covers the core catalog and, for the built-in theme only, the theme's own strings, which the pack names `theme.default.<key>`. It does not cover your theme's strings, the page content, form labels and saved form text, the words a widget prints when your template drops its fields, emails, admin screens or the script `hm.js` beyond the texts in the core catalog. To ship pack text, see [Write a language pack](write-a-language-pack.md).

The theme switch button pairs the theme string `theme_toggle_dark` with the core text `core.theme.mode_light`. A theme that renames one should keep both.

### Widget templates you override

Core widgets fill their translated labels as fields. A theme that overrides a widget template must print these fields, or the labels stay English:

- video: `.X.Play` and `.X.Title`.
- PDF: `.X.Text`, `.X.Title` and `.X.CantSee`. `.X.CantSee` is empty unless the owner translated it, so keep the English text in the `else` branch.
- breadcrumbs: `.X.Label`.
- loop pager: `.X.Pager.Label`, `.X.Pager.PrevText` and `.X.Pager.NextText`. Each item in `.X.Pager.Links` has `.Label` beside `.URL`, `.N`, `.Gap` and `.Current`.

### Right-to-left pages

`<html>` gets `dir="rtl"` from `.Site.Dir` on right-to-left locales (see [Layout](layout.md#view-data)). Write CSS with logical properties, such as `margin-inline-start`, `padding-inline-end`, `inset-inline-start`, `text-align: start` and `border-inline-start`, so the theme mirrors. The built-in theme's check does not catch `background-position`, `transform` with `translateX`, `transform-origin` or a 4-value `border-radius`, so check these by hand under `dir="rtl"`. Icons that point, such as arrows and chevrons, need a `[dir=rtl]` flip.

## Related pages

- [Template functions](template-funcs.md#t) for the `t` signature.
- [Layout](layout.md#view-data) for `.Strings` in the view data.
- [Write a language pack](write-a-language-pack.md) to translate the core text and the built-in theme's strings for one language.
- [Package format](package-format.md#the-manifest) for the `strings` rules.
