package kit

import "slices"

// KnownFeatures are the core feature names a kit may require (docs/KITS.md).
var KnownFeatures = []string{"comment.identity", "comment.policy", "comment.rank", "comment.signin", "content.access", "forms.autocomplete", "forms.prefill", "kit.forms", "kit.page-doc", "kit.plugin-settings", "kit.theme-settings", "media.access", "media.private", "plugin.entity-write", "plugin.page-sections", "plugin.suggest-edits", "schema.feed", "site.age-confirm"}

// present lists the features this build has. A name is added only by the change
// that makes it work: comment.identity is a plugin holding comments.identity
// signing visitors in as email-less commenters (SDK 0.29); comment.policy is the per-type community policy (Settings >
// Comments > Content types), which a kit turns on through Deps.SchemaComments;
// comment.rank is the rank sort of a comment type (order "rank"), which orders
// every sibling level by the rank a plugin writes; comment.signin is the
// standalone comment sign-in and sign-out pages (/-/comments/signin);
// content.access is the per-entry access level, the cut and the access
// provider (SDK 0.31); forms.autocomplete is a form field's autocomplete token (fields[].autocomplete); forms.prefill is a visible form field starting with a
// value from a query parameter of the page (prefill.param); kit.forms is kit.json forms[]: forms created through the form service on apply; kit.page-doc is kit.json pages[].page_doc: a builder document stored as the page's page_doc on apply; kit.plugin-settings is kit.json plugin_settings and force_settings: kit values for its plugins' and themes' settings, updated only where the site still holds what the kit last wrote; kit.theme-settings is kit.json theme_settings: values for the kit's themes' settings, stored on apply where the site has none; media.access is a media item's access level, honoured by /media/ through the access provider (access.check with media, SDK 0.32); media.private is a private media folder whose files are served only through links a plugin with the media.private permission mints (media.sign, media.bundle, SDK 0.32); plugin.entity-write is a plugin writing entries of the one content type it
// owns (entities.write.own); plugin.page-sections is render_page.sections: a plugin's render.page also runs on any page holding one of its own section types, served private and uncached (SDK 0.32); plugin.suggest-edits is runs[].suggests: a run stages suggested edits to entries it does not own, which the owner accepts or declines on the review screen (SDK 0.32); schema.feed is settings.feed on a content type with an
// archive_path, which serves <archive_path>/feed.xml and atom.xml; site.age-confirm is the age gate (Settings > Privacy & tracking > Age confirmation) and switches.age_confirm.
var present = []string{"comment.identity", "comment.policy", "comment.rank", "comment.signin", "content.access", "forms.autocomplete", "forms.prefill", "kit.forms", "kit.page-doc", "kit.plugin-settings", "kit.theme-settings", "media.access", "media.private", "plugin.entity-write", "plugin.page-sections", "plugin.suggest-edits", "schema.feed", "site.age-confirm"}

// Features returns the feature names this core has.
func Features() []string { return slices.Clone(present) }

// Missing returns the names in requires that this core does not have, in the
// order given.
func Missing(requires []string) []string {
	var out []string
	for _, r := range requires {
		if !slices.Contains(present, r) && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}
