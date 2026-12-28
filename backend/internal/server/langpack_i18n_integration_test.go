//go:build integration

package server

import (
	"context"
	"slices"
	"testing"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// An installed language pack reaches pages and standalone text without a
// restart, and goes away again with the pack, also when the change was made by
// another process (the CLI).
func TestLanguagePackServedWithoutRestart(t *testing.T) {
	ctx := context.Background()
	e := newWireEnv(t, nil)
	if _, err := e.db.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET language='en',
		locales='[{"tag":"en","segment":""},{"tag":"en-XA","segment":"xa"}]'::jsonb`); err != nil {
		t.Fatal(err)
	}
	s, _ := e.server(t, "/admin")
	t.Cleanup(func() {
		_, _ = e.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_packages WHERE kind = 'language-pack'`)
	})
	if err := s.packages.SetAllowUnsigned(ctx, true, nil, ""); err != nil {
		t.Fatal(err)
	}

	themeCat, err := i18n.ThemeCatalog(render.BuiltinStrings())
	if err != nil {
		t.Fatal(err)
	}
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	th := i18ntest.PackFile(themeCat, i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	pub.Entries = append(pub.Entries, th.Entries...)
	adm := i18ntest.PackFile(i18n.Admin(), i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax, &pub, &adm)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := packages.PackFiles(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := packages.InstallRequest{Source: packages.SourceUpload, AllowLanguagePack: true}

	const id = "core.page.not_found"
	english, _ := i18n.Public().Lookup(id)
	pseudo := i18ntest.Pseudo(english.Text)
	pseudoHome := i18ntest.Pseudo("Home")
	const admID = "admin.language.title"
	admEnglish, _ := i18n.Admin().Lookup(admID)
	check := func(step string, wantPack bool) {
		t.Helper()
		text := english.Text
		if wantPack {
			text = pseudo
		}
		// Packs compile in the background after a change: requests keep the
		// previous ones until the swap.
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if s.i18n.Get(ctx).For(i18ntest.PseudoTag).T(id) == text {
				break
			}
		}
		v := &render.PageView{Locale: i18ntest.PseudoTag}
		s.applyStrings(ctx, v)
		if got := v.Localizer.T(id); got != text {
			t.Errorf("%s: page text %q, want %q", step, got, text)
		}
		if got := v.StringOverrides["breadcrumb_home"]; wantPack != (got == pseudoHome) {
			t.Errorf("%s: theme string %q, want the pack text: %v", step, got, wantPack)
		}
		if got := s.visitorLocalizer(ctx, "/xa/").T(id); got != text {
			t.Errorf("%s: visitor text %q, want %q", step, got, text)
		}
		admText := admEnglish.Text
		if wantPack {
			admText = i18ntest.Pseudo(admEnglish.Text)
		}
		if got := slices.Contains(s.i18n.AdminLocales(ctx), i18ntest.PseudoTag); got != wantPack {
			t.Errorf("%s: admin locales %v, want en-XA offered: %v", step, s.i18n.AdminLocales(ctx), wantPack)
		}
		if got := s.i18n.AdminLocalizer(ctx, i18ntest.PseudoTag, "").T(admID); got != admText {
			t.Errorf("%s: admin text %q, want %q", step, got, admText)
		}
		en := &render.PageView{Locale: "en"}
		s.applyStrings(ctx, en)
		if got := en.Localizer.T(id); got != english.Text {
			t.Errorf("%s: en page text %q", step, got)
		}
	}

	check("before install", false)
	if _, err := s.packages.Install(ctx, raw, req); err != nil {
		t.Fatal(err)
	}
	check("after install", true)

	if err := s.packages.Uninstall(ctx, packages.KindLanguagePack, "en-xa", packages.UninstallOpts{}); err != nil {
		t.Fatal(err)
	}
	check("after uninstall", false)

	cli := packages.NewManager(packages.Options{Pool: e.db.Pool()})
	if _, err := cli.Install(ctx, raw, req); err != nil {
		t.Fatal(err)
	}
	s.packages.Reconcile(ctx)
	check("after an install by another manager", true)

	if rec := get(s, "/"); rec.Code >= 500 {
		t.Errorf("GET /: %d", rec.Code)
	}
}
