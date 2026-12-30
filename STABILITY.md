# Stability and compatibility

Hatamoto core is at v1; its plugin SDK (`hatamoto.dev/sdk`) is still pre-1.0. Until the SDK reaches 1.0,
every covered surface, product and SDK alike, follows the pre-1.0 rules below. This document says which parts of Hatamoto you can build on, how long old
plugins keep working, and how a breaking change is announced. It is written for plugin and theme
authors and for people who run their own server. Where a promise is backed by a test or a script,
the name is given. Where it is project policy only, the text says so. Paths in code spans, such as
`docs/THEMES.md`, are files in the Hatamoto core repository.

## Versions at a glance

| Thing | Scheme | Today |
|---|---|---|
| Product (the `hatamoto` binary) | `vX.Y.Z`, git tag `vX.Y.Z` | `v1.1.0` |
| Go module for the product source | `hatamoto.dev/core`, git tag `backend/vX.Y.Z`, created by `scripts/tag-release.sh` | follows the product |
| Plugin SDK (`hatamoto.dev/sdk`) | semantic, git tag `vA.B.C` in the public `Zen-Labs-Corp/hatamoto-sdk` repository, exported from this repository by `scripts/publish-sdk.sh` | `0.38.0` |
| Plugin manifest | the `sdk` range in `plugin.json` | follows the SDK |
| Theme contract | `data-hm-contract` on `<html>` | `1` |
| HTTP API | `/api/v1` path prefix | `v1` |

## What is covered

The table lists every public surface, how stable it is, which rule governs a change, and the document
that defines it. The rules are in the sections after the table.

Levels:

- **stable (pre-1.0 rules)**: you can build on it. A change follows the rule named in the third column,
  and the rules in "What the pre-1.0 rules mean" apply until the SDK reaches 1.0.
- **experimental**: may change without notice. The one planned experimental surface is the content delivery API,
  which is not yet shipped. Anything marked experimental in its own documentation gets this level.
- **not covered**: no promise.

| Surface | Level | Change rule | Authoritative doc |
|---|---|---|---|
| Go SDK `hatamoto.dev/sdk` and `hatamoto.dev/sdk/guest` | stable (pre-1.0 rules) | SDK rule | the SDK `README.md`, `docs/PLUGIN_API.md` |
| `plugin.json` manifest | stable (pre-1.0 rules) | SDK rule | `docs/PLUGIN_API.md`, [`docs/site/plugins/manifest.md`](https://hatamoto.dev/docs/plugins/manifest) |
| Host functions, the `hm_call` envelope, error codes and payload schemas | stable (pre-1.0 rules) | SDK rule | `docs/PLUGIN_API.md` (Host functions, Payload schemas) |
| Hook names (actions, filters, export naming) | stable (pre-1.0 rules) | SDK rule | `docs/PLUGIN_API.md` (Hooks and exports) |
| Permissions | stable (pre-1.0 rules) | permission rule | `docs/PLUGIN_API.md` (Permissions), `docs/SECURITY_MODEL.md` |
| Plugin database (`db.query`, `db.exec`, the `plugin_<name>` schema): PostgreSQL 16+ SQL | stable (pre-1.0 rules) | SDK rule; the PostgreSQL floor rises only in a major SDK | "Plugin database" below, `docs/PLUGIN_API.md` (Own data) |
| Theme contract: required layouts and partials (`base.html`, `page.html`, `404.html`, `error.html`, and the partials `head`, `header`, `nav`, `footer`, `section`, `scripts`; see `docs/THEMES.md`), optional layouts, `data-hm-contract`, `theme.json`, template functions, `PageView` fields, section schemas | stable (pre-1.0 rules) | product rule | `docs/THEMES.md` |
| Widget packs | stable (pre-1.0 rules) | product rule | `docs/WIDGET_PACKS.md` |
| Builder data sources | stable (pre-1.0 rules) | SDK rule for the plugin side, product rule for the widget side | `docs/WIDGET_PACKS.md` (Data sources), `docs/BUILDER.md` |
| REST `/api/v1` (the route table is pinned by `routes.golden`) | stable (pre-1.0 rules) | product rule; `/api/v1` is kept at least 12 months after `/api/v2` ships | `docs/PLUGIN_API.md` for plugin routes, route table in `backend/internal/server/routes_table.go` |
| MCP tools and scopes | stable (pre-1.0 rules) | product rule | `docs/MCP.md` |
| Content `locale` field (REST `/api/v1`, MCP, webhooks, delivery JSON once it ships; SDK payloads) | stable (pre-1.0 rules) | product rule for REST, MCP, webhooks and delivery JSON (once it ships); SDK rule for SDK payloads | `docs/URL_PATTERNS.md` (Locale), `docs/MCP.md`, `docs/WEBHOOKS.md` |
| CLI commands and flags | stable (pre-1.0 rules) | product rule | `docs/CLI.md`, [`docs/site/operate/cli-reference.md`](https://hatamoto.dev/docs/operate/cli-reference) |
| Environment variables and configuration | stable (pre-1.0 rules) | product rule | [`docs/site/operate/configuration-reference.md`](https://hatamoto.dev/docs/operate/configuration-reference) |
| `.hmp` package format | stable (pre-1.0 rules) | product rule | `docs/PACKAGES.md` |
| Registry index format (signed envelope, `version: 1`) | stable (pre-1.0 rules) | product rule | `docs/PACKAGES.md` (Registry), `registry/README.md` |
| Release and update protocol: channels, signed manifests, ramp, yanks, rollback floor | stable (pre-1.0 rules) | schema rules and product rule | `docs/UPGRADES.md`, [`docs/site/updates/upgrade-rules-and-support.md`](https://hatamoto.dev/docs/updates/upgrade-rules-and-support), [`docs/site/updates/trust-and-signing.md`](https://hatamoto.dev/docs/updates/trust-and-signing) |
| Content delivery API (read-only content JSON for headless sites; not yet shipped) | experimental | none: no stability promise before its v1 | none yet; it is announced before it ships |
| The admin URL (per install, printed by `hatamoto admin-url`; use the delivery API and REST keys instead) | not covered | none | "What is not covered" below, `docs/UPGRADES.md` |
| Admin UI HTML, internal Go packages (`backend/internal/**`), log lines and error text, plugin runtime internals (wazero) | not covered | none | "What is not covered" below |

One language per install; multilingual UI not yet. Every content entity carries a `locale` (BCP 47),
slugs are unique per schema and locale, and public pages serve only the site language.

The SDK is bumped to 0.13.0 for `locale`, to 0.14.0 for the form attribution and to 0.15.0 for the locale support, and to 0.16.0 for the site graph filter although no rule here requires it for an additive field
(plugins ignore unknown JSON fields, and no permission is involved), because a published SDK tree cannot
change under the same version (`scripts/publish-sdk.sh` refuses to retag a different tree) and 0.10 and
0.11 set the precedent of shipping additive payload changes as a minor.

The 0.22.0 bump is additive over 0.21: the `request.redirect` filter and the `redirect_paths` manifest field, with the `RedirectContext` and `Redirect` types, and a standing approval `create` rule (see `version.go`). A plugin that uses them, or the `request.redirect` key of `limits.hook_timeouts_ms`, must declare `^0.22`: an older host would ignore the field and the redirects would silently stop.

The 0.23.0 bump adds the `entities.filter` permission. A plugin's `entity.before_save` filter is registered only while the owner holds it; there is no host function. This is not purely additive: a plugin built for `^0.22` or older has its `entity.before_save` filter run only with the grant. Authors add `entities.filter` to `permissions` and declare `^0.23`. Plugins that were installed before the permission existed and register the filter keep it: the first start of this version records the installed plugins (whatever their state), and each one is granted `entities.filter` once, when it is next loaded; the owner can revoke it. A plugin installed or updated afterwards is not kept and must ask for the permission. If you roll back to an older release and upgrade again, plugins installed on the older release in between are not kept. An update that widens access or changes the signer clears the plugin's grants, including a kept `entities.filter`, and a plugin whose new manifest does not ask for it cannot get it back until its author ships a manifest that asks. An update that newly asks for it needs the owner's confirmation and clears the grants, like `site.scripts` (a plugin that already holds it, kept from before, is not asked again). A plugin that asks for it declares `^0.23`, because an older host refuses the unknown permission name. Nothing else changed.

The 0.24.0 bump is additive over 0.23: the `page_paths` manifest field (at most 16 exact public request paths, no trailing slash except `/`; the request path is matched after the trailing slash is dropped) narrows a plugin's `render.page` filter to those paths; only they are served private and uncached, every other page is page-cached. An older host ignores the field and calls the filter on every page, so a plugin that keeps a lower range must still check `p.Path` in its filter to stay correct there; declare `^0.24` to rely on the host doing the scoping. They are request paths, not pages: a locale-prefixed or alternate URL of the same content is not covered and is page-cached, so list every URL the filter must act on.

The 0.25.0 bump is additive over 0.24: the `comments.read` permission (a new permission for a new capability, not a warning permission), the `comment.created`, `comment.approved`, `comment.spam` and `comment.deleted` actions with the `CommentEvent` type, the `comment.check` filter with the `CommentCheck` type and `CommentCheckMaxScore`, and the `comments.thread` and `comments.counts` host functions with `CommentItem`, `CommentThread` and `CommentCounts`. Nothing is delivered or registered without the grant, so existing plugins are unaffected. A comment event carries no email, hash, IP address, user agent, spam score or raw body. `comment.check` receives `body`, `link_domains` and `body_hash` and may only add to the spam score: `score` is 0 to 100 (negative counts as 0), the host maps the sum onto its own scale, and any failure holds the comment for moderation. A plugin that asks for `comments.read` declares `^0.25`, because an older host refuses the unknown permission name. There is no write function for comments.

The 0.26.0 bump is additive over 0.25: the `license` manifest field (`""` or `"commercial"`; a new install refuses any other value, while an installed plugin that carries one, even a non-string, keeps loading as a normal plugin), the `License` type and the `LicenseCommercial` constant. Existing plugins are unaffected. A host whose edition registered a plugin key installs and loads a commercial plugin only when the key signed it and the edition entitles it by plugin name; the trusted keys, the unsigned opt-in, the developer index and the plugin directory never admit one, and any failure refuses the plugin. A host older than 0.26 ignores the field, so a commercial plugin declares `^0.26` or later and install refuses a range that admits an older host.

The 0.39.0 bump is additive over 0.38: the `form.submission.purged` action (`sdk.FormSubmissionPurged`, `FormSubmissionPurgedEvent`), which names the ids of stored form submissions that were deleted, purged after their retention period or removed with their form, and the `form.submit.before` filter (`sdk.FormSubmitBefore`, `FormSubmitBeforeEvent`), which lets a plugin refuse a validated submission before it is stored. Both reach only plugins granted `forms.read`, and the filter is called only when a plugin registered it. A plugin that relies on them declares `^0.39`; an older host never calls the exports. Existing plugins are unaffected.

The 0.38.0 bump is additive over 0.37: the optional `private` member of `changeset.media.attach` (`sdk.MediaAttach.Private`), which stores the attached file in the private media store from the start, with no public URL. It needs the `media.private` permission. A plugin that sends it declares `^0.38`; a host below 0.38 refuses the unknown member, and a manifest that admits an older version is refused at call time. Existing plugins are unaffected.

The 0.37.0 bump is additive over 0.36: the `answers.rewrite` filter, the permission `answers.rewrite` and the manifest field `rewrite_provider`, which let one plugin offer better wording for the sentences an editor sends from the Answers page. Its hook timeout key has its own range, 1 to 45000 ms. A plugin that relies on them declares `^0.37`; a host below 0.37 ignores the field, and a manifest that uses them and admits an older version is refused. Existing plugins are unaffected.

The 0.36.0 bump is additive over 0.35: the optional `private` member of `mail.send` (`sdk.MailSendArgs.Private`), which keeps the body out of the site's email log and masks the recipients there. A plugin that sends it declares `^0.36`; a host below 0.36 refuses the unknown member. Existing plugins are unaffected.

The 0.35.0 bump is additive over 0.34: the manifest fields `emits` and `subscribes`, the host function `events.emit`, the permission `events.personal` and the `on_event_<plugin>_<event>` export, which let one plugin publish events that other plugins receive. A plugin that relies on them declares `^0.35`; a host below 0.35 ignores the fields, and a manifest that uses them and admits 0.34 is refused. Existing plugins are unaffected.

The 0.34.0 bump is additive over 0.33: the manifest field `page_path_fallback` and the `render.page` members `base_path`, `path_found` and `title`, which let a plugin answer a path under its page prefix that has no page. A plugin that relies on them declares `^0.34`; a host below 0.34 ignores the field, and a manifest that declares it and admits 0.33 is refused. Existing plugins are unaffected.

The 0.33.0 bump is additive over 0.32: the `access.gate` filter (`sdk.AccessGate`, `AccessGateValue`, `GatePlan`, the `MaxGate*` limits), which lets the access provider supply plans, prices, trial, the viewer's plan and the checkout and signup actions for the gate. A provider that relies on it declares `^0.33`, which an older host refuses. Existing plugins are unaffected.

The 0.32.0 bump is additive over 0.31: the permission `forms.files.link`, the host function `forms.file_link` and the optional `headers` member of `mail.send` (`List-Unsubscribe`, `List-Unsubscribe-Post`). A plugin that relies on them declares `^0.32`, which an older host refuses. Existing plugins are unaffected.

The 0.31.0 bump is additive over 0.30: the optional manifest field `access_provider`, which marks a plugin as the site's access provider, and the `access.check` filter, which asks that plugin whether a visitor may read an entry that requires an access level. A plugin that relies on them declares `^0.31`, which an older host refuses. A provider that declares a lower range loads on an older host that never calls `access.check`. Existing plugins are unaffected.

The 0.30.0 bump is additive over 0.29: the permission `data.seal` (not a warning permission) and the host functions `data.seal` and `data.open`, which seal a plugin's own values with a key derived from the server secret. Hatamoto implements them from v1.4.7. A plugin that relies on them declares `^0.30`: an older host refuses the unknown permission, so the plugin never runs where they are missing. Existing plugins are unaffected.

The 0.29.0 bump is additive over 0.28: the permission `comments.identity` (a warning permission; the manifest must also hold `comments.read` and declare `entity_schema`), the host functions `comments.identity.ensure` and `comments.identity.revoke`, and the `commenter_session` field of a public route response, which let a plugin sign visitors in as commenters it vouches for (an account of its own, no email). A plugin that relies on them declares `^0.29`: an older host refuses the unknown permission. Existing plugins are unaffected.

The 0.28.0 bump is additive over 0.27: the manifest field `standing_approval.create.link_fields` (at most 8 top-level keys of plain `format: uri` fields of the create schemas; in an approved run's automatic creates each may hold one strict `https://` link, and the owner sees the fields on the approval line). A plugin that relies on it declares `^0.28`: an older host ignores the field and its creates with links wait for review. Existing plugins are unaffected.

The 0.28.1 bump is additive over 0.28.0: `EntityUpsert.Status` (`""`, `draft` or `published`) on `changeset.entity.upsert`. A create that a standing approval's create rule allows is published with that status; anywhere else it waits for review. It applies only when the upsert creates an entry and is ignored for an entry the key already maps to. Any other value is `invalid_argument`. A 0.28.0 host refuses the unknown member, so a plugin that sends it declares `^0.28.1`. Existing plugins are unaffected.

The 0.27.0 bump is additive over 0.26: the manifest fields `page_query` (at most 16 keys handed to `render.page`), `page_path_prefixes` (at most 8 path prefixes that narrow `render.page` like `page_paths`), `entity_schema` + `entity_fields` (the one schema a plugin may write); the permissions `client.key`, `entities.write.own` and `comments.moderate` (all three warning permissions); the host functions `entities.create|update|delete`, `comments.mark_dead|restore|set_rank|set_viewer|by_author|subtree`; the `comment.updated` action and `comment.draft` filter; `commenter_key`, `addr_key` and `net_key` on `PageContext` and `HTTPRequest`. A plugin that relies on any of them declares `^0.27`: an older host ignores the fields and refuses the new permissions. A host that reports 0.27.0 implements all of them; an `unavailable` answer from one of them means the feature is off on that host (for example, no database), and a plugin must treat it so. The SDK repository carried `v0.27.0-rc.1` so plugins could build against the contract before the release; the final `v0.27.0` differs from it only in doc comments. A 0.27 plugin that declares `page_path_prefixes` or `page_query` on an older host behaves as if they were absent: a `render.page` filter with only prefixes runs unscoped and uncached, as the `page_paths` rule says.

The 0.27.1 bump is additive over 0.27.0: `standing_approval.schemas` and `standing_approval.create.schemas` accept content type slugs (the `entity_schema` rule: dashes, no underscores, at most 40 bytes) as well as identifiers (what 0.27.0 accepted, for example `calendar_event`); `fields` keep the identifier rule. A plugin that names a dashed slug declares `^0.27.1`, because a 0.27.0 host refuses the manifest. Manifests that were valid under 0.27.0 stay valid.

The 0.22.2 bump is additive over 0.22.1: the `ui` manifest block gains `allow` (`camera`), the owner grant `ui.allow:camera` and the page call `hatamoto.camera.capture()`, with `AdminUI.Allow`, `UIAllowCamera`, `PermUICamera`, `ValidGrant` and `Manifest.Asked`. The result shape (`ok`, `image`, `width`, `height`) and the error codes `cancelled`, `denied` and `unavailable` are stable. A host older than 0.22.2 ignores the field and the grant. Only plugins that ask for the camera see a change: `ui.allow:camera` can appear in `permissions[]` and `granted[]` of `/api/v1/plugins`, and in `requested` and `granted` of the `permissions()` host call. Nothing else changed.

The 0.22.1 bump is additive over 0.22.0: `permissions()` gains `mail` (`recipients_per_hour`) for a plugin granted `mail.send`, with the `PermissionsResult` and `MailQuota` types. No existing output changed.

The 0.21.0 bump is additive over 0.20: the `packages.inspect` permission and host function, the `hatamoto.dev/sdk/registry` package and `guest.PackagesInspect` (see `version.go`).

The 0.20.0 bump is additive over 0.19: entity terms and a term filter on `entities.get` and `entities.list`, and typed `params` on items builder sources, sent on the `builder.data` request (see `version.go`).

The 0.19.0 bump raises the Go floor of the SDK module to 1.27 and moves it to the JSON v2 packages. Wire bytes are unchanged (also for plugin-author types the guest marshals and reads back; only a struct with two fields sharing a JSON name now fails), and `json.RawMessage` is an alias of `jsontext.Value` in Go 1.27, so the source change is compatible.

The 0.18.0 bump is additive over 0.17 (eight items, listed in `version.go`).

The 0.17.0 bump is not additive: it removes the direct content write permissions and functions in favour of runs and changesets, shipped with core 1.1.0 (see the one-time exception below).

## What the pre-1.0 rules mean

- A patch release (`0.N.x` of the SDK, `1.N.x` of the product) never breaks a covered surface, except a security exception (see "Security
  exception"), which says so in its release note and advisory.
- A minor release (`0.N.0` of the SDK, `1.N.0` of the product) may change the behaviour of a covered surface, but only through the
  deprecation process below. Until the SDK reaches 1.0, "minor" is where breaking changes live, so read the release
  notes of every minor.
- For the updater a minor release (such as `1.N.0`) is a minor: it installs automatically under the owner's update
  policy, and its migrations may only expand the schema. A change that contracts the schema (drop,
  rename, retype) needs a major release. See "Release and update protocol".
- Once the SDK reaches 1.0, the usual semantic versioning applies to every covered surface: no breaking
  change inside a major version.

### One-time exception: core 1.1.0 and SDK 0.17

Core 1.1.0 and SDK 0.17 make one deliberate hard break: the direct content write
functions of the plugin API are removed in favour of changesets, with no
compatibility shim. This is a one-time exception granted by the owner, so it
ships as a minor release of core and the SDK. It is tracked by
[ADR 0004](docs/adr/0004-plugin-changesets.md) and is not a precedent.

The change rules in the table are:

- **SDK rule**: the deprecation notice for an SDK change appears in one SDK minor, and the change
  itself lands in a later SDK minor, with a release note.
- **Permission rule**: see "Permissions".
- **Product rule**: at least two product minors and at least 90 days between the notice and the
  removal, whichever is later.

### Exception: the registry directory sections

The minor release after core 1.4.6 removes, without the notice period of the product rule, these parts of the
theme contract: the `plugin_directory` and `theme_directory` section schemas, the optional `registry` layout
(the `/plugins/<name>` and `/themes/<name>` detail pages) and the `PageView` fields `Registry`, `PluginDirectory`
and `ThemeDirectory`. The owner granted this because the project's own site, the one known user, has moved to a
plugin. Pages that still use the sections render nothing visible. A theme template that reads the removed fields fails at execution, so a theme should delete such templates. It is not a precedent.

## SDK versions and `CompatibleWith`

The `sdk` range in `plugin.json` is the handshake between a plugin and a host. A host serves its own
SDK version (`sdk.Version`) and every version in `sdk.CompatibleWith`, and refuses a plugin whose range
matches none of them.

- Every 0.x SDK minor from 0.5 stays served until SDK 1.0. Today `Version` is `0.38.0` and
  `CompatibleWith` is `0.5.0` to `0.37.0`. Dropping an entry is a breaking change and is announced like
  any other.
- A newer host serves older ranges. An older host refuses a newer range: a host that serves 0.22 refuses
  a plugin that declares `^0.23`. Declare the oldest range your plugin needs.
- Three tests pin this in `backend/pkg/sdk`: `TestVersionPinned` (the version constant),
  `TestCompatibleWithPinned` (the exact list, sorted, without the current version) and
  `TestCompatibleWithOldHost` (a host that reports 0.12.0 refuses `^0.13` and accepts `^0.12`,
  `^0.11`, `^0.10` and `^0.5`). Changing the version or the list means changing those tests in the same commit.
- Load and install both report a refusal through `pluginhost.SDKRefusal` in
  `backend/internal/pluginhost/compat.go`, a core helper that is not part of the SDK. The message
  names the plugin, the range it asked for, the host's SDK version and the minors the host serves.
  `TestSDKRefusalOldHost` checks its wording, but the wording is not part of the contract.
- Update preflight compares a plugin with the SDK of the release you are updating to, and blocks the
  update when the plugin would be refused there.

## Permissions

- A new permission for a new capability is additive and ships in an SDK minor.
- Gating an existing capability behind a permission is a behaviour change. It needs an SDK minor bump,
  a release note and, unless it is a security exception, a deprecation notice first.
- Removing the direct content write permissions in SDK 0.17 is the one-time exception described under
  "What the pre-1.0 rules mean", not a precedent.
- A permission is never granted automatically: the owner grants it under Plugins > Permissions. An
  update that widens reach (new allowed hosts, `http.fetch.any`, `builder.island`, `site.scripts`) also
  needs the owner's confirmation before it installs (`ConfirmationRequired` in
  `backend/internal/packages`, for example `NewScripts`). An update that asks for another permission,
  such as `kv`, installs without a prompt and the permission stays ungranted until the owner grants it.
- `Manifest.Validate` accepts any known permission under any `sdk` range; the range does not gate a
  permission. A plugin that declares `site.scripts` under `^0.11` is valid, and a host that predates the
  permission rejects it as unknown. `^0.12` only says "built for SDK 0.12".

## Plugin database (`db`)

The plugin data contract is PostgreSQL. A plugin granted `db` writes PostgreSQL 16+ SQL and runs it
through `db.exec` and `db.query`, in its own schema `plugin_<name>` (see `docs/PLUGIN_API.md`, Own data).

- **Covered:** the PostgreSQL 16+ dialect, `db.exec` and `db.query`, and the `plugin_<name>` schema.
- **Not covered:** the SQL guard. It is defence in depth, not the boundary, and it may tighten in any
  release. A statement it refuses answers `blocked`.
- **The floor.** The minimum PostgreSQL version rises only in a major SDK release.
- **No portable layer.** There is no promise that plugin SQL runs on any other database, and SQLite is
  not supported (`docs/ROADMAP.md`). Optional portable helpers (for example a table or a queue) may
  come after SDK 1.0, as an addition next to `db`.
- **Managed PostgreSQL.** Creating plugin roles needs `CREATEROLE`, which the application role should
  not hold. On a managed cluster, run `deploy/sql/role-admin-bootstrap.sql` once with the provider's
  admin role (`NOSUPERUSER CREATEROLE CREATEDB`); see
  [`docs/site/operate/managed-postgresql.md`](https://hatamoto.dev/docs/operate/managed-postgresql).
  Without it, `db.*` answers `unavailable` and everything else keeps working.

## The `site.scripts` drift

Enforcement of `site.scripts` shipped in v0.30.0, whose SDK version is 0.11.0. The SDK version moved to
0.12.0 afterwards. The permission gates something plugins could already do (browser JavaScript, script
tags added through `render.head`, scripted sections and partials), so under the permission rule above it
needed an SDK minor bump, a release note and a deprecation notice first. It had none of them when it
shipped. We count that as a mistake we are correcting, not as precedent.

When it shipped, plugin JavaScript ran with the privileges of whoever loaded the page, including
signed-in admins. Today the admin is sealed against page scripts (`docs/SECURITY_MODEL.md`, Admin
isolation). Gating it kept the permission boundary true, so the change would have fit the security
exception below. It was not labelled as one when it shipped, and we do not claim the exception after the fact. From now on a change
that relies on the exception says so in its release note and advisory, or it follows the normal window.
The release notes for v0.31.0 describe the change and the version it belongs to.

## Deprecation

- **SDK surfaces** (Go SDK, manifest, host functions, hooks, permissions): the deprecation is announced
  in one SDK minor, in the SDK README and in the release notes. The change lands in any later SDK
  minor, and the release notes say that it happened.
- **Product surfaces** (REST `/api/v1`, MCP tools and scopes, CLI, environment variables and
  configuration, the theme contract, widget packs, the `.hmp` and registry formats, the release and
  update protocol): at least two product minors and at least 90 days pass between the notice and the
  removal, whichever is later.
- **`/api/v1`** keeps working for at least 12 months after `/api/v2` ships.
- A notice is a release note headed "Deprecated" plus a note in the documentation of the surface.
- After SDK 1.0 nothing is removed inside a major version.

## Security exception

A change may skip the windows above, and may land in a patch release, only when it is needed to keep
a guarantee in `docs/SECURITY_MODEL.md` true (the plugin sandbox and permission boundary, signature and trust checks,
SSRF and SQL guards, authentication, output escaping), or when it fixes a vulnerability reported under
`SECURITY.md`. Convenience, performance and cleanup are never a security exception.

An exception has to say so:

- the release record carries the security flag (`Record.Security` in `backend/internal/release`);
- a GitHub security advisory names the affected and the fixed versions (`SECURITY.md`);
- the release note says what broke and why.

A change without those three is not a security exception, whatever its reason.

## Release and update protocol

- **Channels.** `stable`, `edge`, `canary` and `lts` (`release.Channels`). The default is `stable`, and
  `HATAMOTO_UPDATE_CHANNEL` selects another. `lts` follows a long-term support line (security fixes
  for 18 months, see the release process). Each channel has its own signed manifest, and moving
  between channels needs no migration.
- **What a server is offered.** `Decide` in `backend/internal/updater/decide.go` picks the newest
  release of the same major version that is not yanked, not halted, not on the box's bad list, and
  whose ramp already includes this install. Which day a release reaches which percentage is release
  tooling convention, not a promise.
- **Yanks.** A yanked release is never offered again. A server running one moves to the replacement
  when there is one, else to a newer release if one is offered, else it rolls back to its previous
  release. The rollback (`yankBack` in the
  same file) is refused when there is no previous release, when it is older than the `rollback_floor`,
  when it is yanked too, or when it is on the bad list.
- **Schema.** Migrations are forward-only. Release N's schema keeps release N-1's binary working, which
  `scripts/n-1.sh` checks, and `scripts/check-migrations.sh` lints the migrations. A rename or drop
  takes two releases and a contract marker, and contraction is reserved for major releases. Each record
  names a `rollback_floor`. The details are in `docs/site/updates/upgrade-rules-and-support.md`. The
  release tooling runs these checks locally and in CI where CI is enabled.
- **Trust.** Release records and channel manifests are signed, and the client refuses an unsigned
  record or an expired manifest (`docs/site/updates/trust-and-signing.md`).
- **Support.** The latest minor of the current major gets every fix. After 1.0 the previous major gets
  security fixes for six months after the next major ships (`SECURITY.md`).

## Where breaking changes are announced

- `docs/RELEASE_NOTES.md`, which ships in each release's source.
- The GitHub release notes of each tag. The signed release record's `notes_url` points there.
- The Versioning section of the SDK `README.md`, for SDK changes.
- GitHub security advisories, for security exceptions.

The `/changelog` page lists merged changes. It is not where deprecation notices go.

## What is not covered

- The admin URL. It is per install: a fresh install gets a private random address, an upgraded one keeps
  `/admin` until its owner changes it, and `hatamoto admin-url` prints it. Do not build on it. The
  delivery API and REST keys are the contract.
- The body of `/health` and `/ready` (the plain `ok` answer to anyone, and the JSON detail that needs a
  session or key), and the name of the admin session cookie.
- Admin UI markup, CSS class names and JavaScript.
- Anything under `backend/internal/`. The server is not a library: do not import its packages.
- Identifiers that are not exported, and the database schema (table and column names, indexes).
  Use the API, the CLI, the MCP tools or the export format instead.
- Log lines, metric names and error text, including the compatibility refusal message and the updater
  messages.
- The plugin runtime internals (wazero, Extism) and performance characteristics. The behaviour a plugin
  sees is covered, the runtime that produces it is not.
- Third-party plugins and themes, and the tooling of the hatamoto-plugins repository.
- Anything documented as experimental.

## Reporting a break

A change to a covered surface that was not announced as described here is a bug. For a break in the
SDK, the manifest, a hook or a permission, open an issue on the public SDK repository,
https://github.com/Zen-Labs-Corp/hatamoto-sdk/issues, with the versions before and after. Once the
Hatamoto core repository is public, you can open it there instead. Report a security problem to
security@hatamoto.dev, as `SECURITY.md` describes.
