# Kits

The `kit.json` format (version 1) is fixed here, together with how a kit is
applied: from the command line (`hatamoto kit apply`) or from Settings > Kits,
and how a registry lists kits.

## What a kit is

A kit is a signed package that sets up a site in one step: plugins, a theme,
content types, pages, menus and a few switches. It holds no code, no SQL and
asks for no permissions of its own.

A kit is **applied and recorded**, not stored as a package row. Core keeps one
record per applied kit in the table `hatamoto_applied_kits`. There is no
uninstall in version 1: what a kit created is ordinary site content that the
owner edits or deletes like any other.

## Package

- Kind `kit`, manifest file `kit.json`, packed as a zip and signed like any
  other package (see [PACKAGES.md](PACKAGES.md)).
- A package holds exactly one of `plugin.json`, `theme.json`, `kit.json` or `language-pack.json`.
- Registry index entries may have kind `kit`. Older clients ignore a kind they
  do not know.

## Example

```json
{
  "name": "community",
  "version": "1.0.0",
  "kit": 1,
  "sdk": "^0.27",
  "title": "Community",
  "description": "A community site with ranked stories and threaded comments.",
  "requires": ["comment.identity", "comment.policy", "comment.rank", "plugin.entity-write", "comment.signin"],
  "plugins": [{"name": "example-board", "range": "^1", "grant": "all"}],
  "themes": [{"name": "example-theme", "range": "^1", "activate": false}],
  "schemas": [
    {
      "slug": "story",
      "name": "Stories",
      "schema": {"type": "object", "properties": {}},
      "settings": {
        "url_pattern": "/item/{slug}",
        "comments": {
          "mode": "open",
          "order": "rank",
          "policy": {"enabled": true, "max_depth": 32, "edit_window_minutes": 120, "slow_mode_seconds": 30}
        }
      }
    }
  ],
  "pages": [
    {
      "slug": "latest",
      "name": "Latest",
      "schema": "page",
      "blocks": [{"type": "rich-text", "props": {}}],
      "homepage": false
    }
  ],
  "menus": [
    {"location": "header", "name": "Header", "items": [{"label": "Latest", "url": "/latest"}]}
  ],
  "switches": {"comments": true, "comment_policy": ["story"], "homepage": "latest"}
}
```

## Fields

| Key | Type | Limit | Default |
| --- | --- | --- | --- |
| `name` | string | package name rule `^[a-z][a-z0-9-]{1,39}$` | required |
| `version` | string | semver | required |
| `kit` | integer | the format version, `1` | required |
| `sdk` | string | a semver range, as in `plugin.json` | required |
| `title` | string | short text | the `name` |
| `description` | string | short text | empty |
| `requires` | array of string | feature names (see Rules) | none |
| `plugins` | array of `{name, range, grant}` | at most 8 (plugins and themes each) | none |
| `plugins[].name` | string | a registry plugin name | required |
| `plugins[].range` | string | a semver range | required |
| `plugins[].grant` | string | `"all"`, or a list of permission names | none (the owner ticks each permission) |
| `themes` | array of `{name, range, activate}` | at most 8 | none |
| `themes[].name` | string | a registry theme name | required |
| `themes[].range` | string | a semver range | required |
| `themes[].activate` | boolean | needs the owner's tick | `false` |
| `schemas` | array of `{slug, name, schema, settings}` | at most 16 | none |
| `schemas[].slug` | string | the package schema slug rule `^[a-z]([a-z0-9]\|-[a-z0-9]){0,39}$` | required |
| `schemas[].name` | string | display name | required |
| `schemas[].schema` | object | a JSON Schema object | required |
| `schemas[].settings` | object | `url_pattern` and `comments` (see Rules) | none |
| `pages` | array of `{slug, name, schema, parent, blocks, page_doc, homepage}` | at most 32; each page document at most 64 KiB | none |
| `pages[].slug` | string | the page slug rule | required |
| `pages[].name` | string | display name | required |
| `pages[].schema` | string | the content type slug, normally `page` | `page` |
| `pages[].parent` | string | slug of an earlier page of this kit; the page is created as its child. One level (the parent has no parent), same content type, not the homepage; the content type must be a kit schema whose `url_pattern` has `{path}` or `{parent}` (the built-in `page` type is kept as the site has it, `/{slug}`) | none |
| `pages[].blocks` | array of `{type, props}` | within the 64 KiB page document | none |
| `pages[].page_doc` | object | a builder document (v2, see BUILDER.md), stored as the page's `page_doc` as written; may hold plugin sections (components of a plugin's section type) and plugin widgets; not with `blocks`; at most 64 KiB; needs `kit.page-doc` in `requires` | none |
| `pages[].homepage` | boolean | a request, needs the owner's tick | `false` |
| `menus` | array of `{location, name, items}` | at most 24 items each | none |
| `menus[].location` | string | a menu location of the active theme | required |
| `menus[].items` | array of `{label, url}` | at most 24 | none |
| `forms` | array of `{slug, name, fields, settings}` | at most 12 | none |
| `forms[].slug` | string | the kit slug rule; the form's address | required |
| `forms[].name` | string | display name | required |
| `forms[].fields` | array | the form designer's field JSON; ids are kept as written, so logic references resolve; a field may carry `prefill` or `autocomplete` | required |
| `forms[].settings` | object | the designer's settings JSON. `notify_email` is refused: the form notifies the site's admin email. `success_redirect_url` is a path on this site. `retention_days` is one of the values Forms allows | none |
| `theme_settings` | object `{"<theme>": {"<key>": value}}` | each theme must be in `themes`; needs `kit.theme-settings` in `requires` | none |
| `theme_settings.<theme>.<key>` | any JSON value but null | a setting the theme declares in its `settings_schema`, of the declared type; secret (`writeOnly`) settings are refused | none |
| `plugin_settings` | object `{"<plugin>": {"<key>": value}}` | each plugin must be in `plugins`; needs `kit.plugin-settings` in `requires` | none |
| `plugin_settings.<plugin>.<key>` | any JSON value but null | a setting the plugin declares in its `settings_schema`, of the declared type; secret (`writeOnly`) settings are refused | none |
| `plugins[].force_settings`, `themes[].force_settings` | array of strings | keys the kit sets for that package in `plugin_settings` or `theme_settings`; needs `kit.plugin-settings` in `requires` | none |
| `switches` | object | `comments`, `comment_policy`, `homepage`, `age_confirm` | all off |
| `switches.comments` | boolean | needs the two comment warnings | `false` |
| `switches.comment_policy` | array of string | schema slugs from `schemas` | none |
| `switches.homepage` | string | a page slug from `pages` | none |
| `switches.age_confirm` | boolean | needs `"site.age-confirm"` in `requires`; the owner's tick | `false` |

A form with one text field and a year of retention:

```json
"forms": [
  {
    "slug": "enquiry",
    "name": "Enquiry",
    "fields": [{"id": "message", "type": "text", "name": "message", "label": "Your message", "required": true}],
    "settings": {"retention_days": 365}
  }
]
```

## Rules

- A schema `url_pattern` must end in `{slug}` or `{path}` (see
  [URL_PATTERNS.md](URL_PATTERNS.md)). A pattern ending in `{id}` is refused.
- Unknown top-level keys refuse the kit.
- Limits: at most 16 schemas, 32 pages (each page document at most 64 KiB),
  24 items per menu, 12 forms, and 8 plugins and 8 themes. Child pages count
  toward the 32 pages.
- A kit with forms must list `kit.forms` in `requires`, and also `forms.prefill`
  when one of its form fields uses `prefill`, and `forms.autocomplete` when one
  uses `autocomplete`; otherwise the kit is refused.
- A kit with `theme_settings` must list `kit.theme-settings` in `requires`;
  otherwise the kit is refused.
- A kit with `plugin_settings` or any `force_settings` must list
  `kit.plugin-settings` in `requires`; otherwise the kit is refused. A
  `force_settings` key must be one the kit sets for that package.
- A kit with a page that has `page_doc` must list `kit.page-doc` in `requires`;
  otherwise the kit is refused.
- A page has `blocks` or `page_doc`, not both.
- An older Hatamoto refuses a kit with `page_doc` as an unknown key, which is why the kit must require `kit.page-doc`.
- When `pages[].schema` names a kit content type, `page_doc` puts sections and
  widgets on that entry's page. The theme's single layout renders the sections
  or the page document.
- Only the entries the kit creates get a `page_doc`. Entries the owner adds
  later start empty.
- A widget's island script still needs the owner's `builder.island` tick,
  which a grant cannot give.
- Page slugs are unique in the whole kit, also between a parent and its
  children.
- A kit that uses `pages[].parent` is refused by an older Hatamoto with an
  unknown key `parent`, before its `sdk` range is read. Declare an `sdk` range
  the new core serves (for example `^0.30`) to record the requirement.
- A kit that uses `forms` is refused by an older Hatamoto with an unknown key
  `forms`, before its `sdk` range is read. Declare an `sdk` range the new core
  serves (for example `^0.32`).
- A kit that uses `theme_settings` is refused by an older Hatamoto with an
  unknown key `theme_settings`, before its `sdk` range is read.
- A kit that uses `plugin_settings` or `force_settings` is refused by an older
  Hatamoto with an unknown key, before its `sdk` range is read. Do not use them
  until v1.5.12 is the kit's minimum core: no kit may use them before that.
- A `range` is checked against the single version the registry lists for that
  name. A mismatch refuses the kit.
- `grant: "all"` grants every permission in the plugin's manifest **except**
  every permission the install prompt marks "Handle with care" (for example
  `site.scripts`, `builder.island`, `http.fetch.any`, `entities.filter`,
  `client.key`) and `ui.allow:*`. Those are separate ticks on the review
  screen, and a `grant` list cannot grant them either.
- `switches` are requests, applied only with the owner's ticks:
  `comments: true` needs the two comment warnings; `homepage` and a theme's
  `activate` are separate ticks and default to off; `age_confirm: true` is
  an unticked switch too, and needs `site.age-confirm` in `requires`. On an existing site a kit
  only adds; it never changes what is already there.
- `requires` lists core feature names. Core publishes the list of features it
  has; the names are `comment.identity`, `comment.policy`, `comment.rank`,
  `comment.signin`, `content.access`, `forms.autocomplete`, `forms.prefill`, `kit.forms`, `kit.page-doc`, `kit.plugin-settings`, `kit.theme-settings`,
  `media.access`, `media.private`, `plugin.entity-write`, `plugin.page-sections`, `plugin.suggest-edits`,
  `schema.feed` and `site.age-confirm`. If a required feature is missing, the apply is refused
  and the message names the missing features. A `switches.comment_policy` entry
  for a feature not listed in `requires` is skipped, with a message.

A child page is declared after its parent:

```json
{"slug": "shop", "name": "Shop", "schema": "nested"},
{"slug": "details", "name": "Details", "schema": "nested", "parent": "shop"}
```

With a `nested` schema whose `url_pattern` is `/{path}`, the second page is
served at `/shop/details`.

A page of a kit content type can carry a builder document with a plugin section:

```json
{"slug": "first", "name": "First", "schema": "event",
 "page_doc": {"v": 2, "nodes": [
   {"id": "s1", "t": "container", "p": {"tag": "section", "v1": true}, "c": [
     {"id": "k1", "t": "component", "p": {"type": "acme_slots", "content": {"n": 1}}}]}]}}
```

## Ownership of a content type

When a kit plugin declares `entity_schema` with the slug of a kit `schemas`
entry, the plugin's package creates the content type and the kit applies only
that entry's `settings`.

## Apply

Apply is ensure-by-key: a schema by its slug, a page by its slug and parent, a menu by
its location. A kit never overwrites something the owner edited. The order is fixed:

1. Resolve and inspect all packages first.
2. Plugins.
3. Plugin settings.
4. Schemas.
5. Forms. Before pages, so a page that names a kit form shows it on first view.
6. Menus. They come before the theme: activating a theme seeds its default
   menus only at locations no menu holds, so the kit's menus stay.
7. Theme.
8. Theme settings.
9. Pages.
10. Switches.
11. Record the kit in `hatamoto_applied_kits`.
12. Write the audit entry `kit.apply` (an owner-only action).
13. Invalidate the cache once.

### Apply in detail

- **Ensure by key.** A content type is found by its slug, a page by its slug
  and parent (inside its content type), a menu by its location. Missing: created. Present:
  **kept**, which means left exactly as the owner has it; nothing is
  overwritten, reordered or republished. A child page is looked up under its
  kit parent: if the owner deleted the parent, it is created again and the
  child is created under it; a child the owner moved elsewhere is created again
  under the kit parent, as a deleted page is. Content types that exist but lack some
  of the kit's `settings` are kept as they are; the exception is a content type
  created by a kit plugin (`entity_schema`), see below.
- **Forms.** Ensure by key: a form by its slug. An existing form is kept as
  is, never updated. Removing a kit deletes no form.
- **Plugin settings and theme settings.** Values in `plugin_settings` and
  `theme_settings` are checked against the package's `settings_schema` before
  anything changes (an unknown setting, a value of the wrong type, a secret
  setting, or a plugin that declares no settings refuses the kit). On apply, a
  plugin's values are checked again against the installed plugin, after the
  plugins are installed. They are stored whether or not a theme's activation is
  ticked. There is no tick: the review screen lists the settings the kit sets
  and the ones it replaces. Each key follows one rule:
  - The site has no stored value: the kit's value is stored.
  - The stored value equals the kit's: nothing is written, and the output says
    `Plugin settings unchanged` or `Theme settings unchanged`.
  - The stored value is what the kit last wrote (a new kit version changed the
    value and the owner never touched it): the new value is stored.
  - The stored value differs from both, so the owner changed it on the site
    (also one saved unchanged from the Settings tab after the kit set another):
    it is kept, and a note names the keys.
  - The key is in `force_settings` and the stored value differs: the kit's value
    is stored, whoever set the old one.

  A site that never recorded the kit's settings (a kit applied before this
  rule) keeps every stored value, as before. An owner who sets a value back to
  exactly what an older kit wrote cannot be told from an owner who never edited
  it, so the next kit version replaces it. When a plugin or theme does not accept
  a value, or the plugin's sealed values cannot be opened with this server's
  secret, the settings are left off with a note and nothing is written.
- **Plugins and themes** that are already installed are kept, at the installed
  version. Only a name the registry lists, at a version that satisfies `range`,
  is installed. A plugin a kit asks for is installed with the permissions the
  kit's `grant` names (see Rules) plus the ones the owner ticks.
- **Fresh site.** A site is fresh when it runs the default theme and still has
  the home page created at first start. On a fresh site the theme's `activate`
  and the `homepage` switch are applied without an extra tick; on any other
  site they are applied only when the owner ticks them (`--activate-theme` and
  `--homepage` on the command line). Separately from that, the untouched home
  page from first start is replaced in place by the kit page that is the kit's
  homepage when it has the same slug: same page, new name and content, and
  the earlier content stays in the page history. This happens whether or not
  the `homepage` switch is ticked, and also when the site is no longer fresh
  (for example when an earlier run stopped after the theme was switched), as
  long as that page is still the site's home page. "Untouched" means word for
  word as first start wrote it: a home page whose text, sections or settings
  the owner changed is kept, and so is the old one-section starter page. A page that was edited while the apply ran is
  kept too.
- **Menu locations.** A menu is created at a core location or at one the
  active theme or the kit's theme declares; for the kit's theme only when it
  is marked `activate`. The kit's menus are written before its theme is
  installed, and also when the owner leaves the theme's activation unticked.
  An untouched new-site menu is replaced; when the location is already held by
  another menu, or no theme declares it, the menu is skipped and listed with
  a message.
- **Comments.** `switches.comments` turns comments on only with the owner's
  accept of both warnings and only when the site has an address (Settings >
  General, or `PUBLIC_BASE_URL`). Without an address the apply is refused
  before anything is changed. The owner can leave the switch off and turn
  comments on later in Settings > Comments.
- **Age confirmation.** `switches.age_confirm` turns the age form on only with
  the owner's tick, which is never pre-ticked, not even on a fresh site. A site
  that already has it on is left as it is, with its saved wording and minimums;
  the kit sets only the on switch. The change is recorded as `age_confirm.settings`.
- **Comment order and community policy.** `settings.comments.order` and
  `settings.comments.policy` are written through the same code as Settings >
  Comments > Content types, with its limits: reply depth 1 to 32, edit window
  1 to 1440 minutes, slow mode 0 to 86400 seconds, and a known order (newest,
  oldest or rank). A bad value refuses the kit before anything changes.
  Order `rank` sorts every sibling level by the rank a plugin writes, then
  newest first; until a plugin supplies ranks all comments tie and threads
  read newest first.
  `policy.enabled` in `kit.json` is ignored: the policy goes on only for the
  types in `switches.comment_policy`, with the owner's accept of its warning
  ("Are you sure? With the community policy on, comments with links and first
  comments on this content type are posted at once, without review. Spam
  checks, blocked commenters, duplicates, captcha and surge mode still hold
  comments."). A type whose policy is already on is kept. Each type a kit turns
  on is recorded as `comments.policy`.
- **Content type owned by a plugin.** When the plugin that creates a content
  type (`entity_schema`) is part of the kit, the content type gets only the
  settings it lacks (including the comment order and policy numbers when it
  has none stored); a type the owner or an earlier apply created is kept as is. When the slug belongs to another
  plugin, the kit is refused.
- **Interrupted runs.** An apply is not one transaction. Every step can be run
  again, and the record is written last, so running the same command again
  finishes what a failed run left. A run that changes nothing reports
  `already applied: nothing to change`.
- **No uninstall.** Nothing a kit created is tracked for removal; delete it in
  the admin like any other content.
- **Visibility.** The command line cannot load a plugin into a running server
  or clear its caches: the server loads a new plugin within a few seconds, and
  a `url_pattern` is visible once the server has refreshed its URL registry.

## The applied record

Table `hatamoto_applied_kits`, one row per kit name:

| Column | Meaning |
|---|---|
| `name` | the kit name (primary key) |
| `version` | the version last applied |
| `applied_by` | who applied it: an owner's email, or `cli` |
| `applied_at` | when (UTC) |
| `summary` | JSON: counts of what was created, filled, kept and skipped, and `settings` |

`summary.settings` holds, per package (`plugin:<name>`, `theme:<name>`) and key, a
short hash of the value the kit last wrote or found in place. It never holds a
value. The hash is how a later apply tells the kit's own value from an owner's edit.

Applying again updates the row only when something changed, the version is
new, or the recorded hashes changed. The audit log gets one `kit.apply` entry per apply that did work (an
owner-only action; the target is `kit:<name>`). Turning comments on from a kit
also writes `comments.enable`; each content type whose community policy a kit
turns on writes `comments.policy`.

## Features

Core knows a fixed list of feature names a kit may put in `requires`:
`comment.identity`, `comment.policy`, `comment.rank`, `comment.signin`,
`content.access`, `forms.autocomplete`, `forms.prefill`, `kit.forms`, `kit.page-doc`, `kit.plugin-settings`, `kit.theme-settings`, `media.access`, `media.private`,
`plugin.entity-write`, `plugin.page-sections`, `plugin.suggest-edits`, `schema.feed` and
`site.age-confirm`. `kit.Features()` (package `internal/kit`)
returns the ones this build has. This build has all of them. `content.access` means entries
carry an access level, a cut marks where the public part ends, and an access provider
plugin decides who reads the rest (SDK 0.31; see
[Access provider](PLUGIN_API.md#access-provider-sdk-031)). A kit that ships a site with
gated entries lists it in `requires`. `media.access` means a media item can carry an access
level that `/media/` enforces through the same provider (SDK 0.32; see
[Gated media](PLUGIN_API.md#gated-media-sdk-032)). `media.private` means a media folder can be
private: its files have no public address and are served only through expiring links that a
plugin holding the `media.private` permission mints (SDK 0.32; see
[Private media links](PLUGIN_API.md#private-media-links-sdk-032)). `kit.forms` means a kit's
`forms[]` are created on apply, `kit.page-doc` means a kit page's `page_doc` is stored on apply, `kit.theme-settings` means a kit's `theme_settings` are stored on apply, `kit.plugin-settings` means a kit's `plugin_settings` and `force_settings` apply: values for its plugins' and themes' settings, updated only where the site still holds what the kit last wrote, `forms.autocomplete` means a form field can carry an `autocomplete` token, and `forms.prefill` means a visible form field can start with a
value from a query parameter of the page. `plugin.page-sections` means a plugin's `render.page`
also runs on any page holding one of its own section types (SDK 0.32). `site.age-confirm` means
the site can ask visitors to confirm their age before they see it (`switches.age_confirm`).
`comment.identity` means a plugin with
`comments.identity` can sign visitors in as email-less commenters (SDK 0.29). `plugin.suggest-edits` means a plugin run can suggest edits to entries it does not own, and the owner accepts or declines them on the review screen (SDK 0.32; see [Suggested edits](PLUGIN_API.md#suggested-edits-sdk-032)). `schema.feed`: a content type with `settings.feed` and an `archive_path` publishes
`<archive_path>/feed.xml` and `atom.xml`. A name is added
only by the change that makes the feature work. `hatamoto kit check` prints a note for each
required name this build does not have yet ("needs a newer Hatamoto") and for
each name it does not know at all.

## Command line

```
hatamoto kit check <dir|file> [--package F] [--expect-name N]
hatamoto kit pack <dir> --key F [--out F] [--expect-name N]
hatamoto kit apply <name|file|url> [--accept-comment-warnings] [--grant P,P] [--activate-theme] [--homepage] [--dry-run] [--dev]
hatamoto kit list
```

- `check` validates a kit directory or a packed file without a key, a database
  or the network, and prints `kit <name> <version>: ok`. `--package F` names a
  packed `.hmp`; `--expect-name N` refuses a kit with another name (registry
  builders use both).
- `pack` builds a signed `.hmp` from a directory. `--out` defaults to
  `<name>-<version>.hmp`.
- `apply` takes a registry name, an `https` URL or a file. It prints the
  signer, what it resolved, both comment warnings (when the kit asks for
  comments), then each step, and records the kit. `--accept-comment-warnings`
  accepts the warnings and turns comments and the community policy on (the
  policy warning is printed too); without it the command says `comments left off`. `--grant P,P`
  names permissions beyond what the kit's `grant` gives, as `<plugin>:<permission>`
  (a bare name works only when one plugin of the kit asks for it); those
  "Handle with care" permissions and `ui.allow:*` are granted only when named here. `--dry-run` prints the steps
  and changes nothing. The plan checks each content type the kit would create
  with the same validation as creating it; a kit that fails is refused before
  anything is installed (the review screen, `apply` and `--dry-run` alike). `--dev` allows an unsigned dev kit (never in
  production). A refused kit prints each reason, changes nothing and exits 1.
  Running the command again prints `kit <name> <version> is already applied:
  nothing to change`.
- `list` shows the applied kits, then the kits the registry offers (marking the
  applied ones). When the registry cannot be read it prints
  `registry: unavailable`.

`package install` refuses a kit file and points to `kit apply`.

## In the admin

Settings > Kits lists the applied kits and the kits the registry offers, each
with a review screen that shows the same steps and the same ticks (comment
warnings, homepage, theme, age confirmation, extra permissions). The setup wizard offers the same
choice once on a fresh site. A Forms block lists each form the kit would
create with its own switch, on by default; a form left unticked is not
created. A form the site already has is listed as kept, with the reason.
Notifications go to the site's admin email and are changed in Forms. Applying is an owner action, `kit.apply`.

## In the registry

A registry lists a kit as an entry of kind `kit`; older clients ignore it.
The registry builder reads one manifest per kit, `manifests/kits/<name>.json`
in the plugins repository:

| Field | Meaning |
|---|---|
| `name` | the kit name (also the file name) |
| `title`, `about` | display name and one line |
| `features` | the names the kit lists in `requires`, for the listing |
| `repo`, `commit`, `subdir` | where the kit directory lives, pinned to a commit |
| `author`, `license` | shown in the listing |
| `archive_grant` | permission to keep a copy of the archive |
| `homepage` | optional link |

The built file is `<name>.kit.hmp`, so a kit and a plugin may share a name. A
release is tagged `kit-<name>/v<version>`. Kits are never mirrored: the
registry signs the pinned build and nothing else.
