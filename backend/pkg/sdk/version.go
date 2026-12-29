package sdk

// Version is the SDK semantic version. 0.5.0 replaced native Go plugins with
// sandboxed WASM modules; 0.6.0 adds capabilities (permissions, host
// functions, routes, cron, template funcs) and the form.submitted and
// render.page hooks; 0.7.0 renames the HeadContext and SitemapURLs
// per-site field to `language`; 0.8.0 makes sitemap.urls additions-only,
// turns the denied-capability error into
// {"code":"capability_denied","capability":"<name>"} and replaces
// limits.timeout_ms with per-hook limits.hook_timeouts_ms (see
// docs/PLUGIN_API.md); 0.9.0 slims the render.page payload (blocks by id,
// the host re-attaches content; `render_page.full_blocks` opts back in);
// 0.10.0 grows the entities host functions: `parent_id` on create and update,
// `parent_id`/`path`/`url` on the Entity, and entities.get by `path` or by
// `parent_id` + `slug`.
//
// 0.11.0 adds the builder.data filter, the builder.data permission, the
// builder_sources manifest field (plugin data sources for the page builder)
// and the builder.island permission (a widget pack that ships island.js).
//
// 0.12.0 adds the site.scripts permission: a plugin's browser JavaScript
// (assets/plugin.js) is only served and injected once the permission is granted.
//
// 0.13.0 adds the content `locale` field to the entity payloads (EntityRef,
// EntityEvent, EntitySummary, EntityDraft). Purely additive.
//
// 0.14.0 adds `attribution` (first and last touch) to FormSubmittedEvent.
// Purely additive.
//
// 0.15.0 adds locale support for plugins that manage a multi-locale site:
// `locale` and `segment` on HeadContext, `segment` and `file` on SitemapURLs,
// `translation_group` on the entity payloads, `translation_of` on
// entities.create, the entities.translations host function and locale-prefixed
// paths in entities.get (read only for plugins whose range requires 0.15 or
// later). Additive for plugins built for 0.14 or older; a plugin
// declaring 0.15 or later must also pass `locale` to entities.create on a
// multi-locale site (older plugins keep the site language as the default).
//
// 0.16.0 adds the render.site_graph filter (SiteGraph): a plugin adds keys to
// the Organization, LocalBusiness and WebSite nodes of the generic site graph
// and appends nodes. Purely additive.
//
// 0.17.0 moves content writes into runs and is a break for plugins that write
// content. The 12 direct write functions (entities.create, entities.update,
// entities.set_status, entities.delete, terms.save, terms.delete, menus.save,
// menus.add_item, menus.delete_item, media.upload, redirects.create,
// redirects.delete) and the five *.write permissions are removed: a manifest
// that requests one is refused at load, and a call to a removed function
// returns `unavailable`. A plugin now declares a `runs` block, exports
// on_run_step, collects data in a fetch phase (run.*, upload.read, buffer.put,
// media.import_url, http.fetch) and stages content in a transform phase
// (buffer.get, buffer.list, site.info, entities.slug_taken, changeset.*) into
// a changeset the owner reviews and publishes. Calls outside their phase fail
// with `phase_denied`; changing an object the owner or another source owns
// fails with `not_owned`. Plugins that never wrote content are unaffected and
// keep loading.
//
// 0.18.0 is additive over 0.17 and adds eight things first-party plugins need:
// `request_headers` and `csp` in plugin.json, declared cookies on public routes
// (HTTPRequest.Cookies, HTTPResponse.SetCookies), `translation_of` on
// changeset.entity.upsert, `caption` and `credit` on changeset.media.attach,
// the changeset.media.alt proposal, public content reads in the run fetch phase
// (entities.get, entities.list, entities.translations, media.get, media.list),
// and content types shipped as schemas/<name>.json in a plugin package.
//
// 0.19.0 moves the SDK to the JSON v2 packages and raises its Go floor to 1.27.
// `json.RawMessage` is an alias of `jsontext.Value` in Go 1.27, so the public
// types that now name `jsontext.Value` stay source compatible. The bytes
// exchanged with the host are unchanged, including those of plugin-author types
// the guest marshals (call arguments, results, run summaries): the guest pins
// the v1 behaviours (omitempty, Duration, byte arrays, method calls, repeated
// member names in raw JSON) and reads them back with the v1 behaviours
// (Duration, byte arrays, `,string`, case-only name folding, merging). The one difference left is that a struct with two
// fields sharing a JSON name fails to marshal. It also exports
// RemovedPermissions, the sorted list of permissions the SDK refuses, which the
// release tool copies into the signed release record (additive).
//
// 0.20.0 is additive over 0.19. For a plugin whose sdk range requires 0.20 and
// that holds terms.read, entities.get and entities.list return each entity's
// `terms` ({kind, slug, name}), and entities.list accepts a `term` filter
// ({kind, slug}) that keeps only entities carrying exactly that term. Every
// other plugin sees the same bytes as before. It adds the EntityTerm and
// EntityTermFilter types that describe these shapes. An items builder source
// may also declare up to 8 typed `params`, and its builder.data request then
// carries the loop's sanitized `params` (absent when none).
//
// 0.21.0 is additive over 0.20. It adds the packages.inspect host function and
// its packages.inspect permission: core downloads an https Hatamoto package,
// checks it and returns an InspectResult (kind, name, version, sha256, size,
// manifest facts, and whether the signature matches the given signer key)
// without ever returning the package body. It adds the InspectRequest and
// InspectResult types and the sdk/registry helper for signing a registry index.
//
// 0.22.0 is additive over 0.21. It adds the request.redirect filter and the
// redirect_paths manifest field: a plugin declares up to 16 exact public paths
// and, for GET and HEAD requests to them, may answer before routing, stored
// redirects and the page cache with a same-site 302 or 307 and declared
// cookies, using its declared cookies and the visitor's country. It adds the
// RedirectContext and Redirect types. Every failure leaves the request to
// normal handling.
//
// 0.22.1 is additive over 0.22. The permissions host function result gains
// `mail` ({recipients_per_hour}) for a plugin granted mail.send: the owner-set
// number of recipients the plugin may email per hour. It adds the
// PermissionsResult and MailQuota types.
//
// A run's standing_approval may also carry an optional `create` ({schemas,
// max_per_hour}) that lets an approved run publish new entries on its own.
//
// 0.22.2 is additive over 0.22.1: the AdminUI manifest block gains `allow`
// ("camera" is the only value). When the owner grants it, the plugin's admin
// page may call hatamoto.camera.capture(), which core's own dialog answers
// with one JPEG data URL. It adds AdminUI.Allow, UIAllowCamera, PermUICamera,
// ValidGrant and Manifest.Asked.
//
// 0.23.0 adds the entities.filter permission. It is not purely additive: a
// plugin's entity.before_save filter is registered only while the owner holds
// it, whatever range the plugin declares. A plugin that asks for it declares `^0.23`, because older hosts refuse
// the unknown permission name.
//
// 0.24.0 is additive over 0.23: the manifest field page_paths (at most 16
// exact public paths) narrows a plugin's render.page filter to those paths.
// Only they are served private and uncached; every other page is page-cached.
// An older host ignores the field and calls the filter on every
// page, so a plugin that keeps a lower range must still check p.Path itself;
// it declares ^0.24 to rely on the host doing the scoping.
//
// 0.25.0 is additive over 0.24: the comment.created, comment.approved,
// comment.spam and comment.deleted actions (CommentEvent), the comment.check
// filter (CommentCheck; it may only add to the score and any failure holds the
// comment), the comments.thread and comments.counts host functions and the
// comments.read permission.
//
// 0.26.0 is additive over 0.25: Manifest.License ("" or "commercial" for a new install; when loaded,
// anything but exact "commercial" is a normal plugin, and a non-string value
// reads as LicenseNotString instead of failing to decode). A
// commercial plugin is installed and run only by a host whose edition holds a
// plugin key and entitles it. An older host ignores the field, so a commercial
// plugin declares ^0.26 to keep those hosts from loading it.
//
// 0.27.0 is additive over 0.26: the manifest fields page_query (at most 16 keys
// handed to render.page), page_path_prefixes (at most 8 path prefixes that narrow
// render.page like page_paths), entity_schema + entity_fields (the one schema a
// plugin may write); the permissions client.key, entities.write.own and
// comments.moderate; the host functions entities.create|update|delete,
// comments.mark_dead|restore|set_rank|set_viewer|by_author|subtree; the
// comment.updated action and comment.draft filter; commenter_key, addr_key and
// net_key on PageContext and HTTPRequest. A plugin that relies on any of them
// declares ^0.27: an older host ignores the fields and refuses the new permissions.
//
// 0.27.1 is additive over 0.27.0: standing_approval.schemas and
// standing_approval.create.schemas accept content type slugs (the entity_schema
// rule, dashes allowed, at most 40 bytes) as well as identifiers; fields keep
// the identifier rule. A
// 0.27.0 host refuses such a manifest, so a plugin that names a dashed slug
// there declares ^0.27.1.
//
// 0.28.0 is additive over 0.27: standing_approval.create.link_fields (at most 8
// top-level keys of plain uri fields) lets an approved run's new entries carry one
// https link in each. A plugin that relies on it declares ^0.28: an older host
// ignores the field and such creates wait for review.
//
// 0.28.1 is additive over 0.28.0: EntityUpsert.Status ("", draft or published)
// asks for the status a new entry gets (ignored for an entry the key already
// maps to). A create rule of a standing approval may
// publish a published create on its own; anywhere else it waits for review. A
// 0.28.0 host refuses the unknown member, so a plugin that sends it declares
// ^0.28.1.
//
// 0.29.0 is additive over 0.28: the comments.identity permission, the
// comments.identity.ensure and comments.identity.revoke functions and the
// commenter_session field of a public route response let a plugin sign visitors
// in as commenters it vouches for, without an email. A plugin that uses them
// declares ^0.29: an older host refuses the unknown permission.
//
// 0.30.0 is additive over 0.29: the permission data.seal and the host functions
// data.seal and data.open, which seal a plugin's own values with a key derived
// from the server secret. Hatamoto implements them from v1.4.7. A plugin that
// relies on them declares ^0.30: an older host refuses the unknown permission.
//
// 0.31.0 is additive over 0.30: the manifest field access_provider marks the
// plugin as the site's access provider, and the access.check filter asks it
// whether a visitor may read an entry that requires an access level (members,
// paid or named tiers). A plugin that relies on them declares ^0.31, which an
// older host refuses. A provider that declares a lower range loads on an older
// host that never calls access.check.
//
// 0.32.0 adds plugin-facing names of the 0.32 contract (see
// docs/SDK_CHANGELOG.md). Purely additive.
//
// 0.33.0 is additive over 0.32: the access.gate filter (sdk.AccessGate,
// AccessGateValue, GatePlan, MaxGate* limits) lets the access provider supply
// plans, prices, trial, the viewer's plan and checkout/signup actions for the
// gate. A provider that relies on it declares ^0.33, which an older host
// refuses.
//
// 0.34.0 is additive over 0.33: the manifest field page_path_fallback and the
// render.page members base_path, path_found and title let a plugin answer a
// path under its page prefix that has no page. A plugin that relies on them
// declares ^0.34; a manifest that declares the field and admits 0.33 is refused.
//
// 0.35.0 is additive over 0.34: the manifest fields emits and subscribes, the
// host function events.emit, the permission events.personal, the
// on_event_<plugin>_<event> export and the manifest field uses_types. A plugin
// that relies on them declares ^0.35; a manifest that uses them and admits
// 0.34 is refused.
//
// 0.36.0 is additive over 0.35: the optional private member of mail.send
// (MailSendArgs.Private), which keeps the body out of the site's email log and
// masks the recipients there. A plugin that sends it declares ^0.36: an older
// host refuses the unknown member.
//
// 0.37.0 is additive over 0.36: the answers.rewrite filter (AnswersRewriteF,
// AnswersRewriteValue, the MaxRewrite* limits), the permission answers.rewrite
// and the manifest field rewrite_provider let one plugin offer better wording
// for the sentences an editor sends from the Answers page. Its hook timeout key
// has its own range, 1 to 45000 ms, default 20000. A plugin that relies on
// them declares ^0.37; a manifest that uses them and admits an older version
// is refused.
//
// 0.38.0 is additive over 0.37: the optional private member of
// changeset.media.attach (MediaAttach.Private), which stores the file in the
// private media store from the start. It needs the media.private permission.
// A plugin that sends it declares ^0.38: an older host refuses the unknown
// member, and this host refuses it from a manifest that admits 0.37.
//
// 0.39.0 is additive over 0.38: the form.submission.purged action
// (FormSubmissionPurged, FormSubmissionPurgedEvent), which names the ids of
// stored form submissions that were deleted, purged after their retention
// period or removed with their form, and the form.submit.before filter
// (FormSubmitBefore, FormSubmitBeforeEvent), which lets a plugin refuse a
// validated submission with guest.Reject before it is stored. Both reach only
// plugins granted forms.read; the filter is called only when a plugin
// registered it. A plugin that relies on them declares ^0.39.
const Version = "0.39.0"

// CompatibleWith lists earlier versions whose plugins this SDK still serves.
// Caret ranges before 1.0 stop at the next minor, so a purely additive minor
// lists its predecessors here. 0.4 plugins were native Go.
var CompatibleWith = []string{"0.5.0", "0.6.0", "0.7.0", "0.8.0", "0.9.0", "0.10.0", "0.11.0", "0.12.0", "0.13.0", "0.14.0", "0.15.0", "0.16.0", "0.17.0", "0.18.0", "0.19.0", "0.20.0", "0.21.0", "0.22.0", "0.22.2", "0.23.0", "0.24.0", "0.25.0", "0.26.0", "0.27.0", "0.27.1", "0.28.0", "0.28.1", "0.29.0", "0.30.0", "0.31.0", "0.32.0", "0.33.0", "0.34.0", "0.35.0", "0.36.0", "0.37.0", "0.38.0"}
