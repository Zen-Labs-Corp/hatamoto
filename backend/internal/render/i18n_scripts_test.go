package render

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
)

// scriptsDoc has a lightbox image and a form widget, so the page carries both
// core islands.
func scriptsDoc(t *testing.T) *builder.Doc {
	t.Helper()
	d := imageDoc(map[string]any{"lightbox": true})
	d.Nodes = append(d.Nodes, loadWidgetDoc(t, "form").Nodes...)
	return d
}

func renderScriptsPage(t *testing.T, l i18n.Localizer) string {
	t.Helper()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	v := minimalView()
	v.Doc, v.Localizer = scriptsDoc(t), l
	var buf strings.Builder
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// consentLikeServer returns a hook that localizes the tag the way the server does.
func consentLikeServer(t *testing.T) {
	t.Helper()
	SetConsent(func(_ context.Context, locale string) (ConsentConfig, bool) {
		c := testConsentConfig()
		if locale == "fr" {
			c.Locale = "fr"
		}
		return c, true
	})
	t.Cleanup(func() { SetConsent(nil) })
}

func frScriptOverrides() i18n.Overrides {
	return i18n.Overrides{"fr": {
		"core.consent.accept":   "[fr] Accept all",
		"core.gallery.close":    "[fr] Close",
		"core.form.sent":        "[fr] Sent",
		"core.theme.mode_light": "[fr] Light",
	}}
}

func TestEnglishPathNoOverrideSameBytes(t *testing.T) {
	consentLikeServer(t)
	plain := renderScriptsPage(t, i18n.Localizer{})
	free := renderScriptsPage(t, i18n.NewResolver(i18n.Public(), nil).For("en"))
	withFr := renderScriptsPage(t, i18n.NewResolver(i18n.Public(), frScriptOverrides()).For("en"))
	if plain != free || plain != withFr {
		t.Error("English output differs between the zero, override-free and fr-override localizers")
	}
	if !strings.Contains(plain, "hm.js?v=") || !strings.Contains(plain, "hm-consent.js?v=") || !strings.Contains(plain, "/builder/lightbox.") || !strings.Contains(plain, "/builder/form.") {
		t.Fatal("the page lacks a script this test is about")
	}
	for _, tag := range scriptTagRE.FindAllString(plain, -1) {
		if strings.Contains(tag, "data-hm-") || strings.Contains(tag, "&amp;l=") {
			t.Errorf("English script tag carries owner text: %s", tag)
		}
	}
}

// scriptTagRE matches every opening <script> tag.
var scriptTagRE = regexp.MustCompile(`(?i)<script(\s[^>]*)?>`)

func TestScriptStringsOnFrenchPage(t *testing.T) {
	consentLikeServer(t)
	out := renderScriptsPage(t, i18n.NewResolver(i18n.Public(), frScriptOverrides()).For("fr"))
	for _, want := range []string{
		`&amp;l=fr"`,
		`data-hm-i18n="lightbox" data-hm-close="[fr] Close"`,
		`data-hm-i18n="form" data-hm-sent="[fr] Sent"`,
		` data-hm-sent="[fr] Sent"`,
		` data-hm-mode-light="[fr] Light"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "data-hm-previous") || strings.Contains(out, "data-hm-not-accepted") {
		t.Error("printed an attribute that is not overridden")
	}
	for _, tag := range scriptTagRE.FindAllString(out, -1) {
		if !strings.Contains(tag, "src=") && !strings.Contains(tag, "ld+json") && !strings.Contains(tag, "speculationrules") {
			t.Errorf("inline script: %s", tag)
		}
	}
}
