package designprofile

import (
	"slices"
	"testing"
)

var presetSlugs = []string{
	"astra", "generatepress", "kadence", "oceanwp", "hello-elementor", "divi", "avada",
	"twentytwentyone", "twentytwentytwo", "twentytwentythree", "twentytwentyfour", "twentytwentyfive",
}

func TestPresetsLoadAndAreSane(t *testing.T) {
	if got := len(loadPresets()); got != len(presetSlugs) {
		t.Fatalf("%d presets, want %d", got, len(presetSlugs))
	}
	var contractHeaders []string
	for _, k := range Contract() {
		if k.Key == "header_layout" {
			contractHeaders = k.Enum
		}
	}
	colorKeys := []string{"primary", "accent", "text", "background", "header_bg", "footer_bg"}
	for _, slug := range presetSlugs {
		p, ok := PresetFor(slug)
		if !ok {
			t.Errorf("%s: missing", slug)
			continue
		}
		if p.Name == "" || p.Profile.Theme != p.Name || p.Profile.ThemeSlug != slug {
			t.Errorf("%s: identity %+v", slug, p.Profile)
		}
		if !slices.Contains(contractHeaders, p.Profile.Header) {
			t.Errorf("%s: header %q is not a contract value", slug, p.Profile.Header)
		}
		if n := p.Profile.FooterColumns; n < 1 || n > 4 {
			t.Errorf("%s: footer_columns %d", slug, n)
		}
		if p.Profile.ContainerPx <= 0 {
			t.Errorf("%s: no container width", slug)
		}
		for key, vars := range p.Vars {
			if !slices.Contains(colorKeys, key) || len(vars) == 0 {
				t.Errorf("%s: vars key %q", slug, key)
			}
		}
		for _, c := range []string{p.Profile.Colors.Primary, p.Profile.Colors.Accent, p.Profile.Colors.Text, p.Profile.Colors.Background} {
			if c != "" && NormalizeHex(c) != c {
				t.Errorf("%s: colour %q is not #rrggbb", slug, c)
			}
		}
	}
}

func TestPresetForLookup(t *testing.T) {
	if _, ok := PresetFor("unknown"); ok {
		t.Error("unknown slug must not match")
	}
	if p, ok := PresetFor(" Astra "); !ok || p.Name != "Astra" {
		t.Errorf("lookup is case-insensitive and trimmed: %+v %v", p, ok)
	}
}
