package wpimport

import (
	"slices"
	"strings"
	"testing"
)

// The namespaces a real WordPress 7.2 site with Astra, Starter Templates,
// Elementor, Beaver Builder, GenerateBlocks, Kadence Blocks, SiteOrigin and
// Spectra lists in its REST index (round 1 user test), Starter Templates'
// "getting-started" helper, plus WooCommerce, The
// Events Calendar and one plugin nothing knows.
var userTestNamespaces = []string{
	"oembed/1.0", "wp/v2", "wp-site-health/v1", "wp-block-editor/v1", "wp-abilities/v1",
	"astra/v1", "bsf-core/v1", "elementor/v1", "elementor-ai/v1", "elementor-mcp-composer/v1.0.22", "elementor-one/v1",
	"fl-controls/v1", "generateblocks/v1", "gutenberg-templates/v1", "kb-design-library/v1", "kb-design-tokens/v1",
	"kb-fluentcrm/v1", "kb-getresponse/v1", "kb-image-picker/v1", "kb-lottieanimation/v1", "kb-mailerlite/v1",
	"kb-vector/v1", "kbp/v1", "mcp", "nps-survey/v1", "one-onboarding/v1", "getting-started/v1", "siteorigin-panels/v1", "sowb/v1",
	"spectra/v1", "uag/v1", "zipwp-images/v1", "zipwp/v1", "redirection/v1",
	"wc/v3", "wc/store/v1", "wc-admin", "tribe/events/v1", "acme-bookings/v1",
}

func TestScanOtherPluginsNamesWhatIsLost(t *testing.T) {
	r := Scan(&Dump{Detect: Detection{Namespaces: userTestNamespaces}}, "test")
	want := []string{"The Events Calendar", "WooCommerce", "acme-bookings"}
	if !slices.Equal(r.UnsupportedPlugins, want) {
		t.Fatalf("UnsupportedPlugins = %q, want %q", r.UnsupportedPlugins, want)
	}
	for _, p := range r.UnsupportedPlugins {
		if strings.Contains(p, "/") {
			t.Errorf("%q is a raw REST namespace", p)
		}
	}
	// Elementor is on, but no item uses it: neither an other plugin nor a page builder.
	if len(r.PageBuilders) != 0 {
		t.Errorf("PageBuilders = %q, want none: no page uses a builder", r.PageBuilders)
	}
	if !strings.Contains(r.Summary(), "Unsupported plugins: The Events Calendar, WooCommerce, acme-bookings\n") {
		t.Errorf("text report:\n%s", r.Summary())
	}
}

func TestScanOtherPluginsOnlyHelpers(t *testing.T) {
	r := Scan(&Dump{Detect: Detection{Namespaces: []string{"wp/v2", "astra/v1", "bsf-core/v1", "nps-survey/v1", "zipwp/v1", "mcp", "kb-vector/v1"}}}, "test")
	if len(r.UnsupportedPlugins) != 0 {
		t.Errorf("UnsupportedPlugins = %q, want none: every namespace is a helper", r.UnsupportedPlugins)
	}
}

func TestScanOtherPluginsSkipsAFormPluginOnTheFormsLine(t *testing.T) {
	d := &Dump{
		Detect: Detection{Namespaces: []string{"fluentform/v1", "wc/v3"}},
		Items:  []Item{{ID: "1", Type: "page", Status: "publish", Content: `[fluentform id="3"]`}},
	}
	r := Scan(d, "test")
	if !slices.Contains(r.Forms, "Fluent Forms") {
		t.Fatalf("Forms = %q, want Fluent Forms", r.Forms)
	}
	if want := []string{"WooCommerce"}; !slices.Equal(r.UnsupportedPlugins, want) {
		t.Errorf("UnsupportedPlugins = %q, want %q", r.UnsupportedPlugins, want)
	}
}
