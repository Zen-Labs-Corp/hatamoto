package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/wpimport"
)

// lookPackagesBroken is the fake package manager with knobs for the failures the
// fake cannot make on its own: a download, a check or a settings call that fails
// without a refusal, and a package the checker reports a problem with.
type lookPackagesBroken struct {
	*fakePackages
	fetch, inspect, readSettings, saveSettings error
	rejected                                   string
}

func (p *lookPackagesBroken) Fetch(ctx context.Context, kind, name string) ([]byte, error) {
	if p.fetch != nil {
		return nil, p.fetch
	}
	return p.fakePackages.Fetch(ctx, kind, name)
}

func (p *lookPackagesBroken) Inspect(ctx context.Context, data []byte) (PackageSummary, error) {
	if p.inspect != nil {
		return PackageSummary{}, p.inspect
	}
	if p.rejected != "" {
		return PackageSummary{Problem: p.rejected}, nil
	}
	return p.fakePackages.Inspect(ctx, data)
}

func (p *lookPackagesBroken) ThemeSettings(ctx context.Context, theme string) (map[string]any, error) {
	if p.readSettings != nil {
		return nil, p.readSettings
	}
	return p.fakePackages.ThemeSettings(ctx, theme)
}

func (p *lookPackagesBroken) SaveThemeSettings(ctx context.Context, theme string, v map[string]any) (schemaform.Errors, error) {
	if p.saveSettings != nil {
		return nil, p.saveSettings
	}
	return p.fakePackages.SaveThemeSettings(ctx, theme, v)
}

func pseudoLookRig(t *testing.T) (*rig, *lookPackagesBroken, *fakeImport, map[string]string) {
	t.Helper()
	g, pk, f, u := lookRig(t)
	pseudoDefault(t, g)
	broken := &lookPackagesBroken{fakePackages: pk}
	g.a.deps.Growth.Packages = broken
	return g, broken, f, u
}

// flashError is the inline error of a 422 look step.
func flashError(body, text string) bool {
	return strings.Contains(body, `<div class="hm-flash hm-flash--error" role="alert">`+text+`</div>`)
}

// Not parallel: one case installs a process-wide authorizer.
func TestImportLookFollowsUserLanguage(t *testing.T) {
	P := i18ntest.Pseudo

	g, pk, f, u := pseudoLookRig(t)
	pk.themes = append(pk.themes, ThemeInfo{Name: "sumi", Version: "1.0.0", Active: true})
	pk.registry.Entries[1].Homepage = "https://demo.example.com/komorebi"
	body := g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	atEsc(t, body, "<title>", "Pick your look", " · Hatamoto</title>")
	atEsc(t, body, "<h1>", "Pick your look", "</h1>")
	atEsc(t, body, `<p class="hm-muted">`, "Choose how your imported site looks. You can change the theme and its settings later.", "</p>")
	atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import progress", `"`)
	for _, step := range []string{"Source", "Scan report", "Options", "Run", "Report"} {
		atEsc(t, body, `<span class="hm-steps__label">`, step, `<span class="hm-visually-hidden"> (done)</span>`)
	}
	atEsc(t, body, `<span class="hm-steps__label">`, "Pick your look", "</span>")
	atEsc(t, body, `id="look-matched-title">`, "We matched your old site ({theme})", "</h2>", i18n.A("theme", "Astra"))
	atEsc(t, body, `<legend class="hm-field__label">`, "Pick your look", "</legend>")
	atEsc(t, body, `<span class="hm-muted">`, "Matches your old site. {description}", "</span>", i18n.A("description", "A flexible starter."))
	atEsc(t, body, `<span class="hm-badge__dot" aria-hidden="true"></span>`, "Active", "</span>")
	atEsc(t, body, "<span>", "Preview {theme}", "</span>", i18n.A("theme", "Sumi"))
	atEsc(t, body, "<span>", "Demo of {theme}", "</span>", i18n.A("theme", "Komorebi"))
	atEsc(t, body, `<p class="hm-muted">`, "Preview opens your home page in that theme.", "</p>")
	atEsc(t, body, "<span>", "Keep current theme", "</span>")
	atEsc(t, body, "<span>", "Use selected theme", "</span>")
	for _, english := range []string{"<h1>Pick your look</h1>", ">Use selected theme<", ">Keep current theme<", ">Active<"} {
		if strings.Contains(body, english) {
			t.Errorf("English left under the pack: %s", english)
		}
	}

	// No theme name from the old site: the title has no parentheses; no profile lines: the nothing-read line.
	f.runs[fixedID(4)].Result.Design = &wpimport.DesignResult{}
	body = g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	atEsc(t, body, `id="look-matched-title">`, "We matched your old site", "</h2>")
	atEsc(t, body, `<p class="hm-muted">`, "No colours, fonts or layout could be read from the old site.", "</p>")
	f.runs[fixedID(4)].Result.Design = lookProfile()

	// The registry does not answer: the starter cannot be offered.
	pk.registry = RegistryView{Err: "registry unreachable"}
	body = g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	atEsc(t, body, `<div class="hm-callout__body">`, "{theme} can't be installed right now. Your matched look is saved and your site keeps its current theme. Use Apply matched look on the Themes page to try again later.", "</div>", i18n.A("theme", "Starter"))

	// A failed apply: the same reassurance without the theme, beside the reason.
	g, pk, _, u = pseudoLookRig(t)
	pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
	pk.activateErr = errors.New("nope")
	body = g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil).Body.String()
	atEsc(t, body, `<div class="hm-callout__body">`, "Your matched look is saved and your site keeps its current theme. Use Apply matched look on the Themes page to try again later.", "</div>")

	// Without theme.manage the step only shows what was matched.
	g, _, _, u = pseudoLookRig(t)
	authzstate.Set(denyAction{authz.ActionThemeManage})
	t.Cleanup(authzstate.Reset)
	body = g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	atEsc(t, body, `<div class="hm-callout__body">`, "Your matched look is saved. Ask someone who can manage themes to apply it from the Themes page.", "</div>")
	if strings.Contains(body, P("Use selected theme")) {
		t.Error("the apply button is hidden without theme.manage")
	}
}

func TestImportLookRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	tail := func(reason string) string {
		return escaped("{reason} Your site keeps its current theme.", i18n.A("reason", reason))
	}
	apply := func(g *rig, u map[string]string, theme string) (string, int) {
		rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {theme}}, nil)
		return rec.Body.String(), rec.Code
	}
	title := "Starter"

	t.Run("unlisted theme", func(t *testing.T) {
		g, _, _, u := pseudoLookRig(t)
		body, code := apply(g, u, "nope")
		if code != http.StatusUnprocessableEntity || !flashError(body, escaped("Choose one of the listed themes.")) {
			t.Errorf("%d: %s", code, firstLines(body, 3))
		}
	})

	for _, tc := range []struct {
		name  string
		setup func(pk *lookPackagesBroken, f *fakeImport, u map[string]string)
		want  func() string
	}{
		{"undo record", func(_ *lookPackagesBroken, f *fakeImport, _ map[string]string) { f.lookErr = errors.New("ledger down") },
			func() string { return tail(pl.T(msgImportLookUndoFail)) }},
		{"download", func(pk *lookPackagesBroken, _ *fakeImport, _ map[string]string) { pk.fetch = errors.New("down") },
			func() string { return tail(pl.T(msgImportLookDownloadFail, i18n.A("theme", title))) }},
		{"check", func(pk *lookPackagesBroken, _ *fakeImport, _ map[string]string) { pk.inspect = errors.New("bad") },
			func() string { return tail(pl.T(msgImportLookCheckFail, i18n.A("theme", title))) }},
		{"package problem", func(pk *lookPackagesBroken, _ *fakeImport, _ map[string]string) {
			pk.rejected = "Not a theme package."
		},
			func() string { return tail("Not a theme package.") }},
		{"needs confirmation", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.fetchAs = map[string]string{u["starter"]: "theme-old:" + u["starter"]}
		}, func() string { return tail(pl.T(msgImportLookNeedsConfirm, i18n.A("theme", title))) }},
		{"install", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.installErrs = map[string]error{"theme:" + u["starter"]: errors.New("disk")}
		}, func() string { return tail(pl.T(msgImportLookInstallFail, i18n.A("theme", title))) }},
		{"refusal", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.fetchFails = map[string]string{u["starter"]: "registry unreachable"}
		}, func() string { return tail("registry unreachable") }},
		{"settings read", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
			pk.readSettings = errors.New("read")
		}, func() string { return tail(pl.T(msgImportLookSettingsReadFail)) }},
		{"settings save", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
			pk.saveSettings = errors.New("write")
		}, func() string { return tail(pl.T(msgImportLookSettingsSaveFail)) }},
		{"settings rejected", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
			pk.themeSettings = map[string]map[string]any{u["starter"]: {"accent": "bad"}}
		}, func() string { return tail(pl.T(msgImportLookSettingsRejected)) }},
		{"switch on", func(pk *lookPackagesBroken, _ *fakeImport, u map[string]string) {
			pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
			pk.activateErr = errors.New("nope")
		}, func() string { return tail(pl.T(msgImportLookSwitchFail, i18n.A("theme", title))) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, pk, f, u := pseudoLookRig(t)
			tc.setup(pk, f, u)
			body, code := apply(g, u, u["starter"])
			if code != http.StatusUnprocessableEntity || !flashError(body, tc.want()) {
				t.Errorf("%d, want %s in %s", code, tc.want(), firstLines(body, 3))
			}
		})
	}

	// A success says so in the pack, with and without the matched look.
	for _, tc := range []struct {
		name, en string
		setup    func(pk *lookPackagesBroken, u map[string]string) string
	}{
		{"matched look", "{theme} is now live with your matched look.", func(pk *lookPackagesBroken, u map[string]string) string {
			pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
			return u["starter"]
		}},
		{"plain", "{theme} is now live.", func(*lookPackagesBroken, map[string]string) string { return "komorebi" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, pk, _, u := pseudoLookRig(t)
			theme := tc.setup(pk, u)
			rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {theme}}, nil)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("apply: %d", rec.Code)
			}
			name := "Starter"
			if theme == "komorebi" {
				name = "Komorebi"
			}
			if got, want := flashOfRedirect(t, g.a, rec), i18n.Format(i18ntest.Pseudo(tc.en), i18n.A("theme", name)); got != want {
				t.Errorf("flash %q, want %q", got, want)
			}
		})
	}
}
