# ADR 0018: Language packs

Status: accepted (2026-12-17)

Extends: [ADR 0003](0003-public-locales.md) (public locales). It does not
reverse anything: [`docs/ROADMAP.md`](../ROADMAP.md) section 4 invariant 8
("Locales are data, not code") is the rule this design follows, and the
section 8 line "Machine translation stays out of core" stays.

## Context

ADR 0003 gave an install several public locales, translation groups, hreflang
and per-locale theme strings. Three kinds of text are still English only and
have no way to change:

- the admin interface;
- the words core prints on public pages itself: the consent banner and its
  defaults, the text of `hm.js` and the lightbox, form validation messages,
  the comment, age-gate and contact output, and the home crumb
  `breadcrumb_home` in its fallback form;
- the messages core sends back to visitors from public handlers.

[Localization](../site/admin/localization.md) says so in two lines: "Admin
language: English only" and "Machine translation: not provided". A French
site served from one install therefore has a French theme and a French page
body next to an English cookie banner, English "This field is required"
errors and an English admin. [Translate theme strings](../site/themes/translate-theme-strings.md)
ends with a list of what it does not cover, and that list is this ADR's scope.

What exists is `internal/themestrings`: a theme declares up to 500 keys in
`theme.json`, the owner overrides them per locale, and the template function
`t` resolves owner text for the page's locale, then for the default locale,
then the theme's own text. `{n}` is the one placeholder. Texts are 1 to 300
characters of plain text with no `<`, `>` or `&`, and the result is escaped
where it prints. That machinery is per theme and has no plural forms, so it
cannot carry the admin.

How many strings are hard-coded today (counted on `main` at the time of
writing, with `codemap find` to confirm there is no existing catalog or i18n
package, then `rg` and a throwaway scanner over the HTML text nodes, the Go
AST and the JS literals; the sentence-like Go and JS counts are heuristic and
include some log and internal text, so read them as upper bounds):

| Area | Count |
|---|---|
| Admin templates (`backend/web/admin`, 312 HTML files, 198 with visible text) | 1,216 text nodes and 171 attribute texts (`placeholder`, `title`, `aria-label`, `alt`, `label`); 1,018 unique |
| Admin JavaScript (`backend/web/admin/js`, 178 files) | 483 unique sentence-like literals |
| Admin Go (`internal/admin`, 221 files) | 3,216 unique sentence-like literals, among them 416 `SetFlash` calls and 379 `http.Error` calls |
| Public core output | about 200: 16 in the consent defaults and validation, 3 in `hm_consent.js`, 4 in the theme's `hm.js`, 2 in the lightbox, 17 form validation patterns in `form/validate.go`, about 110 in public handlers in `internal/server`, 35 in `internal/render` (comments, age gate, contact), about 10 in widget and default theme templates |
| Default theme (`theme.json`) | 163 strings, already translatable through theme strings |

The admin total is about 4,700 before the overlap between the three counts is
removed. The Go figure is the loosest, and the extractor of phase 1 replaces
all of these with exact numbers. The order of magnitude does not change the
design: the admin has thousands of strings and the public core has a few
hundred, so the public core is the cheap first step and the admin is the long
one.

Two constraints from the existing rules shape the options. The binary is one
file of about 72 MB with size and allocation budgets (`make budgets`), and
`scripts/check-neutral.sh` rejects hard-coded locale and country codes in
shipped files. Shipping every language inside core would hit both.

## Decision

Core gets a string catalog, a resolver and a new package kind `language-pack`.
Translations are data, installed like a theme, and core ships English only.

- **Catalog and IDs.** Every user-facing string has a stable ID chosen by the
  developer, for example `admin.locales.add_title` or `core.consent.accept`.
  IDs are never derived from the English text, so rewording English does not
  orphan a translation. A catalog entry holds the source text, an optional
  context note for translators and the names of its placeholders. The English
  source catalog is generated, not hand-written, by `hatamoto i18n extract`,
  and is committed so a diff shows added and removed strings in review.
- **Placeholders.** `{n}` keeps its meaning from the `t` function. A pack may
  also use named placeholders (`{name}`, `{count}`) that the source entry
  declares. A translation must use exactly the placeholders of its source
  entry, in any order. Nothing else in the text is interpreted. The theme `t`
  function and its rules do not change.
- **Plurals.** An entry with a count holds one text per CLDR plural category:
  `zero`, `one`, `two`, `few`, `many`, `other`. The source catalog states which
  placeholder selects the category. A pack must give every category its
  language uses (Arabic six, Polish `one`, `few`, `many` and `other`, Hindi
  `one` and `other`) and always `other`. The category comes from
  `golang.org/x/text/feature/plural`, which is already a dependency family
  of core (`golang.org/x/text`), so no rule is written by hand.
- **Two scopes.** The catalog has a `public` scope (what visitors see) and an
  `admin` scope (the interface). A pack may carry either or both, and
  completeness is reported per scope.
- **Package kind.** A `language-pack` is a `.hmp` with one manifest,
  `language-pack.json`, next to `catalog/public.json` and `catalog/admin.json`.
  The manifest holds the BCP 47 tag (validated with `x/text/language`, one
  pack per tag), `version` and `format`, the catalog format version the pack
  was written for. Core reads a stated range of formats and bumps the number
  only when it removes IDs or changes the file layout, so a pack keeps working
  across many core releases. A pack with a format outside the range is refused
  at install with a message that names both numbers. Signing, the trust
  rules, the unsigned opt-in, the registry index and the developer index in
  [`docs/PACKAGES.md`](../PACKAGES.md) apply unchanged. Registry entries of the
  new kind carry the tag and the completeness percentages as hints; core
  recomputes completeness from the catalog it has installed against the English
  catalog of the running binary and shows its own figure. Clients that predate
  the kind ignore such entries, as they do for `kit`.
- **Resolution order.** For public text: the owner's override for the page's
  locale, the installed pack for that locale, the pack for its base language
  (`fr-CA` to `fr`), then English. The theme string chain of ADR 0003 is
  unchanged for keys a theme declares. For keys of the built-in theme, which a
  pack may translate under a `theme.default` namespace, the pack layer sits
  after the owner's text for the page's locale and before the owner's text for
  the default locale, because a French page should not fall back to a Japanese
  default-locale override when a French pack exists. Custom themes keep
  translating through theme strings.
- **Owner overrides.** A new table keyed by `(locale, string id)` holds the
  owner's text for core strings. A screen under Settings > Locales edits them
  with the English text and the current pack text beside each field. The
  consent banner's existing title and text fields count as an override for any
  locale that has none of its own.
- **Admin language.** The admin resolves in the same order with the `admin`
  scope. Each user has a language preference (a nullable column; empty means
  the site default) and the site has an admin default (`en` until set). Only
  installed packs with an admin catalog are offered. The hard-coded
  `Lang: "en"` in the admin renderer becomes the resolved language, and
  `<html lang>` and `dir` follow it.
- **Delivery to scripts.** Strings a script needs are rendered by the server
  into `data-*` attributes on the element the script owns, limited to the IDs
  that script declares. No inline script and no extra request is added, so the
  existing CSP tests keep holding. Scripts read them with `dataset` and write
  them with `textContent`.
- **Template access.** Public core output and the admin use a new function
  `tr` with a localizer from the view data, for example `{{tr . "admin.x"}}`.
  `t` stays as it is for theme strings, so the two namespaces never collide.
- **Tooling and the static check.** `hatamoto i18n extract` walks the admin
  templates (the parse tree, not a regex), the Go AST for calls that carry a
  message (`SetFlash`, `http.Error`, `ui.FieldError`, the render and form
  validators) and the declared script strings, and writes the English
  catalog. `hatamoto i18n check <pack>` validates a pack against it and reports
  missing, stale and extra IDs. A static test in
  `backend/internal/admin/designcheck`, in the style of the flash copy lint,
  fails on a user-facing literal that bypasses the catalog. For the admin it
  runs as a ratchet: a baseline file of allowed literal counts per directory
  may only shrink, like `backend/testdata/budgets`. For the public core and for
  every new file it has no allowance. Both use one scanner library, so the
  extractor and the check cannot disagree.
- **Right to left.** Core derives the direction from the language script (Arabic,
  Hebrew, Thaana, Syriac, N'Ko and Adlam are right to left), not from a stored
  field. Public pages print `<html dir>` for the page's locale and the view data
  gains `.Site.Dir`. The built-in theme and the admin CSS move to logical
  properties (`margin-inline-start` and similar) and a design check fails on new
  physical left and right properties. Editor content areas take the direction
  of the entry's locale. `hatamoto theme check` warns on physical properties in
  a theme.
- **Neutral and testable.** Core ships no non-English text. Tests use a
  generated pseudo-locale pack (a private-use tag such as `qps-ploc`, expanded
  and accented text, plus a mirrored variant for right to left), so
  `check-neutral.sh` needs no exemption and the real languages live in their
  own repository.
- **Not in this ADR:** per-locale catalogs shipped inside a theme package.
  Themes keep theme strings with owner overrides, and the question returns once
  packs exist.
- **Not in core:** machine translation (as ADR 0003 and the roadmap say), a
  translation editor with workflow, locale-aware date, number and currency
  formats, Accept-Language negotiation and plugin or module strings. Core
  emails are an open question below.

### Phases

Tracked as [#790](https://github.com/Zen-Labs-Corp/hatamoto/issues/790) (phase 1), [#791](https://github.com/Zen-Labs-Corp/hatamoto/issues/791) (phase 2) and [#792](https://github.com/Zen-Labs-Corp/hatamoto/issues/792) (phase 3).

Every phase is additive and N-1 safe, and an install in English with no pack
stays byte-identical.

1. **Public core strings.** The catalog and `i18n extract` for the public
   scope; the resolver and `tr`; the override table and its screen; the
   consent banner, `hm.js`, lightbox, form validation, comment, age-gate and
   contact text moved to catalog IDs; `<html dir>`; the static check, strict
   for the public scope. There is no pack format yet, so an owner translates by
   hand through the override screen, and a `hatamoto i18n import` reads a
   catalog file for the same table.
2. **Pack format and installer.** The `language-pack` kind, its manifest and
   validation, install and update in Settings and the CLI, registry listing
   with completeness, compatibility check against the core range, the
   `theme.default` namespace, `hatamoto i18n check`, the pseudo-locale pack in
   the test suite and a first small set of languages from the pack repository.
3. **Admin strings.** Extraction of the admin templates, Go messages and
   admin scripts, converted directory by directory under the ratchet; the
   per-user preference and the site default; the admin `Lang` and `dir`; logical
   CSS in the admin with its design check; the line in the localization guide
   changes from "English only" to the real behaviour.

## Alternatives considered

- **Embed every language in the binary.** One file works offline and a fresh
  install is complete. It couples every translation to a core release, so a
  fix to a Polish word waits for a version. It adds the text of dozens of
  languages to a 72 MB binary under a size budget (at about 4,700 admin and 200
  public strings of roughly 60 bytes, each language is a few hundred kilobytes
  before compression), and it puts locale-named files and non-English text into
  the repository that `check-neutral.sh` and invariant 8 keep free of them.
  Rejected. Embedding English only is what this ADR does.
- **gettext `.po` files.** Mature tools and many translators know the format.
  The msgid is the English text, so rewording English breaks every
  translation until it is redone. Plural rules are expressions evaluated per
  language, where CLDR categories are data we can validate. There is a new
  dependency, and `.po` has no notion of signed distribution, compatible range
  or completeness. Rejected as the format; a `.po` to catalog converter is
  welcome outside core, since the catalog is plain JSON.
- **One plugin per language.** It reuses distribution. A plugin is code in a
  WASM sandbox with grants, and a translation needs none of that. A language
  pack that is a plugin would ask owners for permission decisions about text and
  would carry the code trust model for data. A dedicated kind has a smaller
  manifest, smaller review and no runtime. Rejected.
- **Grow theme strings to cover everything.** The keys, 300-character limit and
  500-string cap are per theme, translations would live inside the theme, and
  a theme switch would lose the admin language. Plural forms and named
  placeholders would be added to a mechanism designed for a footer label.
  Rejected; theme strings stay for what a theme prints.
- **Owner overrides only, no packs.** This is phase 1 and it works for a few
  hundred public strings. For the admin, every owner would translate thousands
  of strings alone. Rejected as the end state.
- **Machine translation at runtime or install.** Out of core by the roadmap. A
  pack produced by any means, including a machine, is data an author signs.

## Consequences

- Core gains one package (`internal/i18n`: catalog, plural
  selection through `x/text`, resolver) and a generator, and loses nothing.
  `docs/DEPENDENCIES.md` needs no new row.
- A pack is compiled to an immutable in-memory map when it is installed or at
  boot, and a lookup is a map read. English resolves to the source text
  without a lookup, so the allocation budgets for the English path hold.
- The English catalog becomes a reviewed file. A rewording keeps its ID and
  its translations; a change of meaning needs a new ID, and the reviewer of
  that diff is the one who decides which it is.
- Translators get stale detection: a pack stores a hash of the source text it
  translated, core shows a changed English text as outdated in the completeness
  figure and keeps showing the old translation rather than dropping to English.
- The admin templates carry about 1,200 text nodes to convert, and the Go
  messages carry the rest. Phase 3 is large and runs under the ratchet, so
  half-converted directories are normal and visible.
- Plugin and module admin pages are not translated by this ADR. A plugin that
  prints English in an admin page keeps doing so.
- Documentation: the localization guide, the theme strings guide (the "What is
  not translated" list), `docs/PACKAGES.md` and a new guide for writing a
  language pack change per phase.
- Third-party themes that print their own words keep working. A theme that
  hard-codes physical left and right CSS looks wrong on an Arabic page until it
  is updated; the `theme check` warning is the notice.

### Migration and back-compat

- An install with one language and no pack takes the source text for every
  string. Public HTML, the admin HTML, feeds, sitemaps and llms.txt are the
  same bytes as before, which the existing golden tests assert. A new locale
  list entry changes only the strings of that locale.
- Migrations are forward-only and N-1 safe. The override table is new and the
  user preference is a nullable column. A previous binary ignores both.
- A pack installed and then rolled back is ignored by a previous binary: the
  package row for an unknown kind is not loaded, as with `kit`. The package
  format check that requires exactly one known manifest refuses to install a
  pack on a binary that predates it, with its usual error.
- Texts already saved in the consent settings keep winning over pack text, and
  apply to every locale that has no override of its own, so a multi-locale
  site's banner does not change on upgrade.
- The theme string chain, `breadcrumb_home` precedence and the `t` function are
  unchanged for installs without a pack.
- The static check ratchet means the admin baseline starts at today's count, so
  it fails nothing on day one.

## Security

- A pack is data. It holds no template, script, markup or executable code, and
  nothing in it is parsed as anything but JSON. Strict decoding rejects
  unknown fields and duplicate keys.
- Limits at install: at most 8 MB per pack, 20,000 entries, 1,000 characters
  per text, and plain text only: no `<`, `>` or control characters. `&` is
  allowed, unlike in theme strings, because every place a pack text prints
  escapes it (`html/template`, `textContent`, JSON encoding); a test prints each
  catalog string through each of those paths with `&` in place.
  IDs not in the running binary's English catalog are dropped. A text whose
  placeholders differ from its source is dropped and counted as missing. A text
  is checked against its category set for plurals.
- Escaping is the same as for theme strings: a translated text is plain text
  and is escaped by `html/template` where it prints, written with
  `textContent` in scripts and JSON-encoded in JSON-LD. Markup stays in the
  templates around the string, so a translator cannot add a link or an event
  handler. Named placeholders receive escaped values.
- A pack is signed and verified like any package; an unknown signer or a bad
  signature is always refused, and the unsigned opt-in follows its existing
  time limits. Installing, updating and removing a pack is an owner action that
  goes to the admin audit log with the tag and the version.
- Data cannot run code, but it can mislead. A wrong "Delete" label on a
  confirmation or a changed warning in the recovery screen is a risk with no
  technical fix. The mitigations are the signing trust rules and the English
  fallback of the placeholder-mismatch rule. The sign-in, two-factor and
  recovery screens are translated like every other screen, under the same
  trust rules, with no special case for first-party packs.
- A pack cannot override a string outside its scope, change a locale list, set
  the owner overrides or read the site. One pack per tag stops a second signer
  from shadowing the first without an uninstall.

## Open questions

Decided during review and recorded above: the manifest carries a catalog
format version, `&` is allowed in pack text, authentication screens follow the
normal trust rules, and theme-shipped catalogs are out of scope.

- Where first-party packs and their translation workflow live, who reviews a
  language the maintainers cannot read, and the bar for a registry listing.
  Discussion: [#760](https://github.com/Zen-Labs-Corp/hatamoto/discussions/760).
- Admin text is longer than 300 characters in places (help paragraphs). The
  1,000-character pack limit is a guess to be checked by the extractor in
  phase 1.
- Core emails (invitations, recovery, form and comment notifications) are
  printed by core to staff and to visitors, so they need their own review.
  Issue: [#762](https://github.com/Zen-Labs-Corp/hatamoto/issues/762).
- A catalog host function for plugins, so a plugin's admin page can use the
  resolver. That is an SDK change and gets its own ADR.
  Issue: [#761](https://github.com/Zen-Labs-Corp/hatamoto/issues/761).
- Dates, numbers and currencies in the admin follow the language only through
  `x/text`; a separate decision covers adopting them with phase 3.
  Issue: [#763](https://github.com/Zen-Labs-Corp/hatamoto/issues/763).
- Whether the static check scans the public site's JavaScript in themes
  (the default theme's `hm.js`) with the same scanner or a narrower one.
