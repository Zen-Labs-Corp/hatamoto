package wpimport

import "strings"

// namespacePlugins names the plugins behind common REST namespaces, keyed by the
// namespace's first segment ("wc" for "wc/v3"). An empty name marks a
// namespace that holds no content of the site: a theme or block library
// helper (its pages are imported as they render), a design or template
// library, an AI, onboarding or survey helper, or admin tooling. Those are
// left out of the scan's "Other plugins" line, which lists what does not
// come across.
var namespacePlugins = map[string]string{
	// Content or features the import does not bring across.
	"wc": "WooCommerce", "wc-admin": "WooCommerce", "wc-analytics": "WooCommerce", "wccom-site": "WooCommerce", "woocommerce": "WooCommerce",
	"tribe": "The Events Calendar", "tec": "The Events Calendar", "jetpack": "Jetpack", "wpcom": "Jetpack", "buddypress": "BuddyPress",
	"edd": "Easy Digital Downloads", "ldlms": "LearnDash", "llms": "LifterLMS", "learnpress": "LearnPress",
	"mailpoet": "MailPoet", "fluentform": "Fluent Forms", "frm": "Formidable Forms", "mec": "Modern Events Calendar",

	// Themes and theme frameworks: the design step reads the theme itself.
	"astra": "", "bsf-core": "", "kadence": "", "generatepress": "", "neve": "", "blocksy": "", "oceanwp": "",
	// Page builders and block libraries: their pages are imported as they
	// render and named under Page builders.
	"fl-controls": "", "generateblocks": "", "gutenberg-templates": "", "kbp": "", "siteorigin-panels": "",
	"sowb": "", "spectra": "", "uag": "", "ast-block-templates": "", "otter": "", "stackable": "",
	// AI, onboarding, surveys, telemetry and admin tooling.
	"mcp": "", "nps-survey": "", "zipwp": "", "zipwp-images": "", "one-onboarding": "", "getting-started": "", "google-site-kit": "",
	"akismet": "", "wordfence": "", "litespeed": "", "wp-rocket": "", "updraftplus": "", "wp-mail-smtp": "",
	"wp-statistics": "", "jetpack-boost": "", "starter-templates": "", "astra-sites": "",
}

// namespaceFamilies are namespace prefixes shared by one plugin's helpers.
var namespaceFamilies = []struct{ prefix, name string }{
	{"kb-", ""},        // Kadence Blocks: design library, image picker, mail list connectors
	{"elementor-", ""}, // Elementor AI, onboarding and MCP helpers (Elementor itself is a page builder)
	{"zipwp", ""},      // ZipWP AI site builder
	{"wc-", "WooCommerce"},
	{"jetpack-", ""}, // Jetpack add-ons such as Boost and Protect
}

// namespacePlugin returns the name the scan shows for a REST namespace nothing
// maps, and false when the namespace holds no site content. An unknown
// namespace is shown by its first segment, without the version ("acme" for
// "acme/v1").
func namespacePlugin(ns string) (string, bool) {
	seg, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(ns)), "/")
	if seg == "" {
		return "", false
	}
	if name, ok := namespacePlugins[seg]; ok {
		return name, name != ""
	}
	for _, f := range namespaceFamilies {
		if strings.HasPrefix(seg, f.prefix) {
			return f.name, f.name != ""
		}
	}
	return seg, true
}
