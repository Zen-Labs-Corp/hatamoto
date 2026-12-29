package server

import (
	"bytes"
	"context"
	"io/fs"
	"maps"
	"testing"
	"testing/fstest"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/themestrings"
)

const stringsExtra = `{"colors":{},"themeStrings":{"st":{` +
	`"en":{"hello":"Hello override","bye":"Bye override"},` +
	`"fr":{"hello":"Bonjour"}},"other":{"fr":{"hello":"nope"}}}}`

func TestThemeStringOverridesChain(t *testing.T) {
	extra := []byte(stringsExtra)
	cases := []struct {
		name, theme, locale string
		want                map[string]string
	}{
		{"locale over default", "st", "fr", map[string]string{"hello": "Bonjour", "bye": "Bye override"}},
		{"default locale page", "st", "en", map[string]string{"hello": "Hello override", "bye": "Bye override"}},
		{"single-locale install: empty locale is the default tag", "st", "", map[string]string{"hello": "Hello override", "bye": "Bye override"}},
		{"locale without overrides falls to the default tag", "st", "es", map[string]string{"hello": "Hello override", "bye": "Bye override"}},
		{"other theme is not mixed in", "none", "fr", nil},
	}
	for _, c := range cases {
		if got := themeStringOverrides(extra, c.theme, c.locale, "en"); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if got := themeStringOverrides(nil, "st", "fr", "en"); got != nil {
		t.Errorf("no extra: %v", got)
	}
}

func TestDefaultStringsTag(t *testing.T) {
	multi, err := entity.NewLocaleSet("fr", []entity.LocaleEntry{{Tag: "fr", Segment: "fr"}, {Tag: "es", Segment: "es"}}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := defaultStringsTag(multi, "es"); got != "fr" {
		t.Errorf("multi: %q", got)
	}
	if got := defaultStringsTag(&entity.LocaleSet{}, "es"); got != "es" {
		t.Errorf("single: %q", got)
	}
	if got := defaultStringsTag(nil, "not a tag"); got != "not a tag" {
		t.Errorf("fallback: %q", got)
	}
}

// The overrides reach rendered pages of every kind the engine draws, through
// the same PageView field applyStrings fills.
func TestStringOverridesRenderOnEveryPageKind(t *testing.T) {
	theme := fstest.MapFS{
		"theme.json":        {Data: []byte(`{"name":"st","version":"1.0.0","strings":{"hello":"Hello default","bye":"Bye default"}}`)},
		"layouts/base.html": {Data: []byte(`{{t . "hello"}}/{{t . "bye"}}`)},
	}
	e, err := render.New(render.Options{Layers: []fs.FS{theme}})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.ThemeName(); got != "st" {
		t.Fatalf("ThemeName = %q", got)
	}
	extra := []byte(stringsExtra)
	kinds := map[string]func(v *render.PageView, b *bytes.Buffer) error{
		"page":      func(v *render.PageView, b *bytes.Buffer) error { return e.RenderPage(b, v) },
		"not found": func(v *render.PageView, b *bytes.Buffer) error { return e.RenderNotFound(b, v) },
		"error":     func(v *render.PageView, b *bytes.Buffer) error { return e.RenderError(b, v, 500) },
		"access":    func(v *render.PageView, b *bytes.Buffer) error { return e.RenderAccess(b, v, 401) },
	}
	for name, draw := range kinds {
		for locale, want := range map[string]string{"fr": "Bonjour/Bye override", "": "Hello override/Bye override"} {
			v := &render.PageView{BaseURL: "https://example.test", Path: "/", Locale: locale}
			v.StringOverrides = themeStringOverrides(extra, e.ThemeName(), v.Locale, "en")
			var buf bytes.Buffer
			if err := draw(v, &buf); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if buf.String() != want {
				t.Errorf("%s locale %q: %q, want %q", name, locale, buf.String(), want)
			}
		}
	}
}

func TestStringsThemeFollowsPreview(t *testing.T) {
	ctx := context.Background()
	if got := stringsTheme(ctx, "active"); got != "active" {
		t.Errorf("no preview: %q", got)
	}
	if got := stringsTheme(withPreviewTheme(ctx, "other"), "active"); got != "other" {
		t.Errorf("preview: %q", got)
	}
}

func TestParsedStringOverridesParsesOncePerConfig(t *testing.T) {
	s := &Server{}
	cfg := &siteconfig.Config{ThemeExtra: []byte(stringsExtra)}
	first := s.parsedStringOverrides(cfg)
	if first.For("st", "fr")["hello"] != "Bonjour" {
		t.Fatalf("parsed: %v", first)
	}
	// Same snapshot: served from the memo, whatever the bytes say now.
	cfg.ThemeExtra = nil
	if got := s.parsedStringOverrides(cfg); got.For("st", "fr")["hello"] != "Bonjour" {
		t.Error("same config snapshot was parsed again")
	}
	if got := s.parsedStringOverrides(&siteconfig.Config{}); len(got) != 0 {
		t.Errorf("a new snapshot must be re-read: %v", got)
	}
}

// themePackLocalizer is the localizer for tag over generated packs that hold
// theme.default texts (locale -> key -> text).
func themePackLocalizer(t *testing.T, tag string, texts map[string]map[string]string) i18n.Localizer {
	t.Helper()
	cat, err := i18n.ThemeCatalog(render.BuiltinStrings())
	if err != nil {
		t.Fatal(err)
	}
	var files []*i18n.PackFile
	for locale, kv := range texts {
		f := &i18n.PackFile{Format: i18n.FileFormat, Scope: i18n.ScopePublic, Locale: locale}
		for k, v := range kv {
			f.Entries = append(f.Entries, i18n.PackEntry{ID: i18n.ThemeNamespace + k, Text: v})
		}
		files = append(files, f)
	}
	return i18n.NewPackResolver(i18n.Public(), nil, i18n.CompilePacks(i18n.Public(), cat, files)).For(tag)
}

func TestChainThemeStringsPackLayers(t *testing.T) {
	const key = "breadcrumb_home"
	ov := themestrings.ParseOverrides([]byte(`{"themeStrings":{"default":{"en":{"breadcrumb_home":"Default locale home"},"en-XA":{"breadcrumb_home":"Owner xa home"}}}}`))
	def := func() string { return "en" }
	packs := map[string]map[string]string{
		"en-XA": {key: "[xa] Home & co"},
		"fr":    {key: "[fr] Home"},
	}
	cases := []struct {
		name, theme, locale string
		ov                  themestrings.Overrides
		want                string
	}{
		{"owner text for the locale beats the pack", packages.DefaultTheme, "en-XA", ov, "Owner xa home"},
		{"pack text, & kept", packages.DefaultTheme, "en-XA", nil, "[xa] Home & co"},
		{"fr-CA falls to the fr pack over the default-locale override", packages.DefaultTheme, "fr-CA", ov, "[fr] Home"},
		{"no pack for the locale: default-locale override", packages.DefaultTheme, "es", ov, "Default locale home"},
		{"custom theme gets no pack layer", "ct", "en-XA", nil, ""},
	}
	for _, c := range cases {
		got := chainThemeStrings(c.ov, themePackLocalizer(t, c.locale, packs), c.theme, c.locale, def)
		if got[key] != c.want {
			t.Errorf("%s: %q, want %q", c.name, got[key], c.want)
		}
	}
	// An English install: nothing applies and the default tag is not computed.
	english := i18n.NewPackResolver(i18n.Public(), nil, nil).For("")
	if got := chainThemeStrings(nil, english, packages.DefaultTheme, "", func() string { t.Fatal("default tag computed"); return "" }); got != nil {
		t.Errorf("english: %v", got)
	}
}
