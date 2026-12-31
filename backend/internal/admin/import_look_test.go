package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/designprofile"
	"hatamoto.dev/core/internal/wpimport"
)

// lookProfile is the old site of the client view: an Astra look.
func lookProfile() *wpimport.DesignResult {
	return &wpimport.DesignResult{
		Source: "static+preset", Logo: "imported",
		Profile: designprofile.Profile{
			Theme: "Astra", ThemeSlug: "astra",
			Colors:      designprofile.Colors{Primary: "#1e6fd9", Accent: "#f59e0b", Text: "#1f2937"},
			HeadingFont: designprofile.Font{Family: "Merriweather", Provider: "google"},
			BodyFont:    designprofile.Font{Family: "Inter", Provider: "google"},
			Header:      "logo-left", FooterColumns: 3, SiteType: "blog",
		},
	}
}

// lookRig is the import rig with a finished run that has a design profile, a package
// manager whose registry lists the starter and four other themes, and the starter's
// contract schema.
func lookRig(t *testing.T) (*rig, *fakePackages, *fakeImport, map[string]string) {
	t.Helper()
	g, f, ids := importRig(t)
	f.runs[ids["done"]].Result.Design = lookProfile()
	schema, err := os.ReadFile("../designprofile/testdata/contract-schema.json")
	if err != nil {
		t.Fatal(err)
	}
	starter, _ := designprofile.Starter()
	shot := "https://registry.example.com/shots/"
	pk := &fakePackages{
		themes:  []ThemeInfo{{Name: "default", Builtin: true, Active: true}},
		schemas: map[string][]byte{starter: schema},
		registry: RegistryView{Host: "registry.example.com", Entries: []RegistryEntry{
			{Kind: "theme", Name: starter, Title: "Starter", Description: "A flexible starter.", Tier: "first-party", Screenshot: shot + "starter.png"},
			{Kind: "theme", Name: "komorebi", Title: "Komorebi", Description: "Blog first.", SiteType: "blog", Tier: "first-party", Screenshot: shot + "komorebi.png"},
			{Kind: "theme", Name: "sumi", Title: "Sumi", Description: "Editorial.", SiteType: "blog", Screenshot: shot + "sumi.png"},
			{Kind: "theme", Name: "kaze", Title: "Kaze", Description: "Business.", SiteType: "business"},
			{Kind: "theme", Name: "yama", Title: "Yama", Description: "Docs.", SiteType: "docs"},
			{Kind: "theme", Name: "dev", Title: "Dev", Developer: true},
		}},
	}
	g.a.deps.Growth.Packages = pk
	return g, pk, f, map[string]string{"look": "/admin/settings/import/wordpress/" + ids["done"].String() + "/look", "report": "/admin/settings/import/wordpress/" + ids["done"].String(), "failed": "/admin/settings/import/wordpress/" + ids["failed"].String() + "/look", "interrupted": "/admin/settings/import/wordpress/" + ids["interrupted"].String() + "/look", "starter": starter}
}

func TestImportLookPreselectsStarter(t *testing.T) {
	g, pk, _, u := lookRig(t)
	rec := g.do("GET", u["look"], "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`value="` + u["starter"] + `" checked`, "Starter", "Matches your old site.", "We matched your old site (Astra)", "#1e6fd9", ">Use selected theme<",
		`href="` + u["report"] + `"`, ">Keep current theme<", `src="https://registry.example.com/shots/starter.png" alt=""`} {
		if !strings.Contains(body, want) {
			t.Errorf("look step lacks %q", want)
		}
	}
	if n := strings.Count(body, `type="radio"`); n != 4 {
		t.Errorf("%d radios, want the starter and 3 alternatives", n)
	}
	if strings.Contains(body, `value="dev"`) {
		t.Error("a developer-index theme is never recommended")
	}
	if strings.Count(body, " checked") != 1 {
		t.Error("exactly one card is preselected")
	}
	if len(pk.installed)+len(pk.saved) > 0 || pk.activated != "" {
		t.Error("looking at the step changes nothing")
	}

	// A theme that is installed can be previewed on the imported content.
	pk.themes = append(pk.themes, ThemeInfo{Name: "komorebi", Version: "1.0.0"})
	body = g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `href="/admin/preview/theme/komorebi"`) || strings.Contains(body, `/admin/preview/theme/`+u["starter"]) {
		t.Errorf("only an installed theme has a preview link: %s", body)
	}
	body = normalizePage(g.do("GET", u["look"], "owner-token", nil, nil).Body.String())
	compareGolden(t, "pages/import-look.html", body)
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
}

func TestImportLookUseStarterInstallsSavesActivates(t *testing.T) {
	g, pk, _, u := lookRig(t)
	rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/theme/themes" {
		t.Fatalf("use the starter: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(pk.installed) != 1 || pk.installed[0].source != "registry" || pk.installed[0].data != "theme:"+u["starter"] {
		t.Errorf("installed %+v", pk.installed)
	}
	if len(pk.savedFor) != 1 || pk.savedFor[0] != u["starter"] || pk.activated != u["starter"] {
		t.Errorf("saved for %v, activated %q", pk.savedFor, pk.activated)
	}
	saved := pk.saved[0]
	if saved["color_primary"] != "#1e6fd9" || saved["font_body"] != "inter" || saved["footer_columns"] != 3 {
		t.Errorf("saved %v", saved)
	}

	// Already installed: no download, same save and switch.
	g, pk, _, u = lookRig(t)
	pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
	if rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("installed starter: %d", rec.Code)
	}
	if len(pk.fetched) != 0 || len(pk.installed) != 0 || pk.activated != u["starter"] || len(pk.saved) != 1 {
		t.Errorf("fetched %v installed %v activated %q saved %d", pk.fetched, pk.installed, pk.activated, len(pk.saved))
	}
}

// Applying a look records the previous live theme and the theme settings before it
// changes anything; when the record cannot be written, nothing is installed or switched.
func TestImportLookRecordsUndoFirst(t *testing.T) {
	g, pk, f, u := lookRig(t)
	pk.themes = []ThemeInfo{{Name: "sunrise", Version: "1.0.0", Active: true}, {Name: u["starter"], Version: "1.0.0"}}
	if rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("apply: %d", rec.Code)
	}
	if len(f.looks) != 1 || len(f.looks[0]) != 2 {
		t.Fatalf("RecordLook calls = %+v, want one with two rows", f.looks)
	}
	active, settings := f.looks[0][0], f.looks[0][1]
	if active.Kind != wpimport.LedgerThemeActive || active.Target != u["starter"] || string(active.Before) != `{"theme":"sunrise"}` {
		t.Errorf("theme_active row = %+v (before %s)", active, active.Before)
	}
	if settings.Kind != wpimport.LedgerThemeSettings || settings.Target != u["starter"] {
		t.Errorf("theme_settings row = %+v", settings)
	}

	g, pk, f, u = lookRig(t)
	f.lookErr = errors.New("ledger down")
	rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Undo could not be prepared.") {
		t.Fatalf("record failure: %d", rec.Code)
	}
	if len(pk.fetched)+len(pk.installed)+len(pk.saved) > 0 || pk.activated != "" {
		t.Errorf("a failed undo record still changed the theme: %+v", pk)
	}
}

func TestImportLookKeepChangesNothing(t *testing.T) {
	g, pk, _, u := lookRig(t)
	body := g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `href="`+u["report"]+`"`) {
		t.Fatal("no way back to the report")
	}
	if rec := g.do("GET", u["report"], "owner-token", nil, nil); rec.Code != 200 {
		t.Fatalf("report: %d", rec.Code)
	}
	if len(pk.fetched)+len(pk.installed)+len(pk.saved) > 0 || pk.activated != "" {
		t.Errorf("keeping the theme touched the packages: %+v", pk)
	}
}

// The submit installs the card the owner picked, so its label names no theme. It read
// "Use Starter" whichever card was selected: an owner who picked another card was told
// the starter would be installed.
func TestImportLookButtonNamesNoTheme(t *testing.T) {
	g, _, _, u := lookRig(t)
	body := g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `<button type="submit" class="hm-btn hm-btn--primary"><span>Use selected theme</span></button>`) {
		t.Error("the step has no Use selected theme button")
	}
	if strings.Contains(body, "Use Starter") {
		t.Error("the submit names the starter, though the owner can pick another card")
	}
}

func TestImportLookRegistryUnreachableKeepsTheme(t *testing.T) {
	g, pk, _, u := lookRig(t)
	pk.registry = RegistryView{Err: "registry unreachable"}
	rec := g.do("GET", u["look"], "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Apply matched look") || !strings.Contains(body, "Starter can&#39;t be installed right now") && !strings.Contains(body, "Starter can't be installed right now") {
		t.Errorf("the callout is missing: %d %s", rec.Code, body)
	}
	if strings.Contains(body, `type="radio"`) || strings.Contains(body, "Use selected theme") {
		t.Error("no starter card without a registry")
	}
	norm := normalizePage(body)
	compareGolden(t, "pages/import-look-unreachable.html", norm)
	if issues := a11y.Check(norm, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}

	// The registry answers but the download is refused: 422, nothing changes, the profile stays.
	g2, pk, f, u := lookRig(t)
	pk.fetchFails = map[string]string{u["starter"]: "registry unreachable"}
	rec = g2.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "registry unreachable") || !strings.Contains(rec.Body.String(), "Apply matched look") {
		t.Errorf("refused download: %d %s", rec.Code, rec.Body.String())
	}
	if pk.activated != "" || len(pk.saved) > 0 || len(pk.installed) > 0 {
		t.Errorf("a failed install changed the site: %+v", pk)
	}
	run, err := f.Get(context.Background(), fixedID(4))
	if err != nil || run.Result.Design == nil {
		t.Errorf("the profile must stay on the run: %v", err)
	}
}

func TestImportLookRejectedSettingsLeavesThemeAlone(t *testing.T) {
	g, pk, _, u := lookRig(t)
	pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
	pk.themeSettings = map[string]map[string]any{u["starter"]: {"accent": "bad"}} // the fake rejects this value
	rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "did not accept the matched look") {
		t.Errorf("rejected settings: %d %s", rec.Code, rec.Body.String())
	}
	if pk.activated != "" {
		t.Errorf("activated %q after the settings were rejected", pk.activated)
	}
}

func TestImportLookRefusesAThemeThatIsNotListed(t *testing.T) {
	g, pk, _, u := lookRig(t)
	for _, name := range []string{"", "dev", "nope"} {
		rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {name}}, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("theme %q: %d", name, rec.Code)
		}
	}
	if len(pk.fetched)+len(pk.installed) > 0 || pk.activated != "" {
		t.Errorf("an unlisted theme reached the package manager: %+v", pk)
	}
}

func TestImportLookNeedsACompletedRunWithProfile(t *testing.T) {
	g, pk, f, u := lookRig(t)
	for _, p := range []string{u["failed"], u["interrupted"]} {
		rec := g.do("GET", p, "owner-token", nil, nil)
		if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/settings/import/wordpress/") || strings.HasSuffix(rec.Header().Get("Location"), "/look") {
			t.Errorf("GET %s: %d %s", p, rec.Code, rec.Header().Get("Location"))
		}
		if rec := g.do("POST", p, "owner-token", url.Values{"theme": {u["starter"]}}, nil); rec.Code != http.StatusSeeOther {
			t.Errorf("POST %s: %d", p, rec.Code)
		}
	}
	f.runs[fixedID(4)].Result.Design = nil
	if rec := g.do("GET", u["look"], "owner-token", nil, nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != u["report"] {
		t.Errorf("no profile: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if pk.activated != "" || len(pk.installed) > 0 {
		t.Error("nothing is applied without a profile")
	}
}

// Names and text from the old site and from the registry are text: they never become
// markup or an unsafe link on the look step.
func TestImportLookEscapesHostileStrings(t *testing.T) {
	g, pk, f, u := lookRig(t)
	const evil = `<script>alert(1)</script>`
	d := f.runs[fixedID(4)].Result.Design
	d.Profile.Theme = evil
	d.Profile.BodyFont.Family = evil
	d.Notes = []string{evil}
	pk.registry.Entries = append(pk.registry.Entries, RegistryEntry{Kind: "theme", Name: "evil", Title: evil, Description: evil, SiteType: "blog",
		Screenshot: "javascript:alert(1)", Homepage: "javascript:alert(1)"})
	body := g.do("GET", u["look"], "owner-token", nil, nil).Body.String()
	if strings.Contains(body, evil) {
		t.Error("an unescaped <script> reached the page")
	}
	for _, bad := range []string{`href="javascript:`, `src="javascript:`} {
		if strings.Contains(body, bad) {
			t.Errorf("the page carries %s", bad)
		}
	}
}

// denyAction keeps every built-in answer except one action, which nobody holds.
type denyAction struct{ action authz.Action }

func (d denyAction) Can(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
	if a == d.action {
		return false, nil
	}
	return authz.Default().Can(ctx, s, a, o)
}

// Installing and activating a theme needs theme.manage, not only import.run.
// Not parallel: it installs a process-wide authorizer.
func TestImportLookNeedsThemeManage(t *testing.T) {
	g, pk, _, u := lookRig(t)
	authzstate.Set(denyAction{authz.ActionThemeManage})
	t.Cleanup(authzstate.Reset)

	rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("apply without theme.manage = %d, want 403", rec.Code)
	}
	if len(pk.fetched)+len(pk.installed)+len(pk.saved) > 0 || pk.activated != "" {
		t.Errorf("the theme changed: fetched %v installed %v saved %d activated %q", pk.fetched, pk.installed, len(pk.saved), pk.activated)
	}

	rec = g.do("GET", u["look"], "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "#1e6fd9") || !strings.Contains(body, ">Keep current theme<") {
		t.Fatalf("the step still shows the matched summary and Keep current: %d", rec.Code)
	}
	if strings.Contains(body, `type="radio"`) || strings.Contains(body, "Use selected theme") {
		t.Error("the apply controls are hidden without theme.manage")
	}
}

// Keys the old site did not show keep the value the owner has stored; detected keys are replaced.
func TestImportLookKeepsStoredSettingsForUndetectedKeys(t *testing.T) {
	g, pk, _, u := lookRig(t)
	pk.themes = append(pk.themes, ThemeInfo{Name: u["starter"], Version: "1.0.0"})
	pk.themeSettings = map[string]map[string]any{u["starter"]: {"density": "compact", "color_header_bg": "#000000", "color_primary": "#222222", "extra": 7}}
	if rec := g.do("POST", u["look"], "owner-token", url.Values{"theme": {u["starter"]}}, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("apply: %d", rec.Code)
	}
	if len(pk.saved) != 1 {
		t.Fatalf("saved %d times", len(pk.saved))
	}
	saved := pk.saved[0]
	if saved["density"] != "compact" || saved["color_header_bg"] != "#000000" || saved["extra"] != 7 {
		t.Errorf("undetected keys were reset: %v", saved)
	}
	if saved["color_primary"] != "#1e6fd9" || saved["font_body"] != "inter" {
		t.Errorf("detected keys were not applied: %v", saved)
	}
}
