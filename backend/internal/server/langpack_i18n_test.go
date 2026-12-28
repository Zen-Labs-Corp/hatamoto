package server

import (
	"context"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

func TestWireLanguagePacksHook(t *testing.T) {
	var opts packages.Options
	s := &Server{i18n: i18nstore.NewStatic(i18n.Public(), nil)}
	s.wireLanguagePacks(&opts)
	if opts.OnLanguagePacks == nil {
		t.Fatal("hook not set")
	}
	opts.OnLanguagePacks(context.Background()) // a static store ignores it

	(&Server{}).wireLanguagePacks(&opts)
	opts.OnLanguagePacks(context.Background()) // no store: must not panic
}

func TestBuiltinThemeStringsFormACatalog(t *testing.T) {
	if got := render.BuiltinStrings()["breadcrumb_home"]; got != "Home" {
		t.Errorf("breadcrumb_home = %q", got)
	}
	if _, err := i18n.ThemeCatalog(render.BuiltinStrings()); err != nil {
		t.Fatal(err)
	}
}
