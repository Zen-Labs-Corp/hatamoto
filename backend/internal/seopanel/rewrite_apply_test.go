package seopanel

import "testing"

func TestApplyRewritesADRFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		body    string
		old     string
		new     string
		want    string // the whole new body; equals body when not applied
		applied bool
	}{
		{"entity text", `<p>We&#8217;ve helped many teams.</p>`, "We’ve helped many teams.", "Teams trust us.",
			`<p>Teams trust us.</p>`, true},
		{"split by inline tag", `<p>Many <a href="/x">customers</a> use it.</p>`, "Many customers use it.", "Plenty use it.",
			"", false},
		{"attribute untouched", `<p title="Many teams use it.">Many teams use it.</p>`, "Many teams use it.", "Plenty use it.",
			`<p title="Many teams use it.">Plenty use it.</p>`, true},
		{"bytes outside the node", "<!-- c -->\n<h2 class=x id='a'>Head</h2>\n<p data-x=y>One short.</p>\n<p class=\"k\">Edit me now. Keep this.\n<p>Unclosed &amp; open.",
			"Edit me now.", "Done.",
			"<!-- c -->\n<h2 class=x id='a'>Head</h2>\n<p data-x=y>One short.</p>\n<p class=\"k\">Done. Keep this.\n<p>Unclosed &amp; open.", true},
		{"duplicate", `<p>Same words here.</p><p>Same words here.</p>`, "Same words here.", "Other.", "", false},
		{"in nav", `<nav><p>Menu words here.</p></nav><p>Body.</p>`, "Menu words here.", "Other.", "", false},
		{"in faq", `<div class="x faq"><p>Faq words here.</p></div><p>Body.</p>`, "Faq words here.", "Other.", "", false},
		{"escaped insert", `<p>Plain old words.</p>`, "Plain old words.", "<b>x</b> & y",
			`<p>&lt;b&gt;x&lt;/b&gt; &amp; y</p>`, true},
		{"nbsp", "<p>Plain&nbsp;old words.</p>", "Plain old words.", "Other.", "", false},
		{"implicit close", `<p>First one here.<p>Second one here.<div>x</div>`, "Second one here.", "Next.",
			`<p>First one here.<p>Next.<div>x</div>`, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			want := tc.want
			if !tc.applied {
				want = tc.body
			}
			got, applied := ApplyRewrites(tc.body, []Rewrite{{Old: tc.old, New: tc.new}})
			if got != want || applied[0] != tc.applied {
				t.Errorf("ApplyRewrites = %q %v, want %q %v", got, applied, want, tc.applied)
			}
			if spot := RewriteSpots(tc.body, []string{tc.old}); spot[0] != tc.applied {
				t.Errorf("RewriteSpots = %v, want %v", spot, tc.applied)
			}
		})
	}
}

func TestApplyRewritesSeveralInOneNode(t *testing.T) {
	t.Parallel()
	body := `<p>Alpha one here. Beta two here. Gamma three.</p>`
	got, applied := ApplyRewrites(body, []Rewrite{
		{Old: "Beta two here.", New: "B."}, {Old: "Alpha one here.", New: "A."}, {Old: "Gamma three.", New: "  "},
	})
	if want := `<p>A. B. Gamma three.</p>`; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	if !applied[0] || !applied[1] || applied[2] {
		t.Errorf("applied = %v, want [true true false]", applied)
	}
}

func TestApplyRewritesUnchangedWhenNothingPlaces(t *testing.T) {
	t.Parallel()
	body := "<p>Some words.</p>"
	got, applied := ApplyRewrites(body, []Rewrite{{Old: "Missing.", New: "x"}, {Old: "Some words.", New: "Some words."}})
	if got != body || applied[0] || applied[1] {
		t.Errorf("got %q %v, want the body and none applied", got, applied)
	}
}
