package wpimport

import "testing"

func TestNamespacePlugin(t *testing.T) {
	for _, tc := range []struct {
		ns, name string
		shown    bool
	}{
		{"wc/v3", "WooCommerce", true},
		{"wc-analytics", "WooCommerce", true},
		{"wc-telemetry", "WooCommerce", true},
		{"jetpack/v4", "Jetpack", true},
		{"wpcom/v2", "Jetpack", true},
		{"jetpack-boost/v1", "", false},
		{"Elementor-AI/v1", "", false},
		{"kb-mailerlite/v1", "", false},
		{"zipwp-images/v1", "", false},
		{"acme/v1", "acme", true},
		{"acme", "acme", true},
		{" ", "", false},
	} {
		name, shown := namespacePlugin(tc.ns)
		if name != tc.name || shown != tc.shown {
			t.Errorf("namespacePlugin(%q) = %q, %v, want %q, %v", tc.ns, name, shown, tc.name, tc.shown)
		}
	}
}
