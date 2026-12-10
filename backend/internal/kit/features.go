package kit

import "slices"

// KnownFeatures are the core feature names a kit may require (docs/KITS.md).
var KnownFeatures = []string{"comment.identity", "comment.policy", "comment.rank", "comment.signin", "content.access", "forms.prefill", "kit.forms", "plugin.entity-write", "schema.feed"}

// present lists the features this build has. A name is added only by the change
// that makes it work: comment.identity is a plugin holding comments.identity
// signing visitors in as email-less commenters (SDK 0.29); comment.policy is the per-type community policy (Settings >
// Comments > Content types), which a kit turns on through Deps.SchemaComments;
// comment.rank is the rank sort of a comment type (order "rank"), which orders
// every sibling level by the rank a plugin writes; comment.signin is the
// standalone comment sign-in and sign-out pages (/-/comments/signin);
// content.access is the per-entry access level, the cut and the access
// provider (SDK 0.31); forms.prefill is a visible form field starting with a
// value from a query parameter of the page (prefill.param); kit.forms is kit.json forms[]: forms created through the form service on apply; plugin.entity-write is a plugin writing entries of the one content type it
// owns (entities.write.own); schema.feed is settings.feed on a content type with an
// archive_path, which serves <archive_path>/feed.xml and atom.xml.
var present = []string{"comment.identity", "comment.policy", "comment.rank", "comment.signin", "content.access", "forms.prefill", "kit.forms", "plugin.entity-write", "schema.feed"}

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
