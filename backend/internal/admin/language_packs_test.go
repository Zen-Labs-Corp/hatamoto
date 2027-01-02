package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestFormatSentence(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		e    i18n.FormatError
		want string
	}{
		{i18n.FormatError{Got: 3, Min: 1, Max: 1}, "This pack is written for catalog format 3. This core reads format 1."},
		{i18n.FormatError{Got: 3, Min: 1, Max: 2}, "This pack is written for catalog format 3. This core reads formats 1 to 2."},
	} {
		if got := formatSentence(adminEnglish(), &c.e); got != c.want {
			t.Errorf("formatSentence(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

func TestPackError(t *testing.T) {
	t.Parallel()
	msg, ok := packError(adminEnglish(), fmt.Errorf("x: %w", &i18n.FormatError{Got: 3, Min: 1, Max: 1}))
	if !ok || msg != "This pack is written for catalog format 3. This core reads format 1." {
		t.Errorf("format error = %q, %v", msg, ok)
	}
	msg, ok = packError(adminEnglish(), &Refusal{Msg: "signer not trusted"})
	if !ok || msg != "Signer not trusted." {
		t.Errorf("refusal = %q, %v", msg, ok)
	}
	if msg, ok = packError(adminEnglish(), errors.New("db")); ok {
		t.Errorf("plain error = %q, %v; want not ok", msg, ok)
	}
}

// fakeLanguagePacks is a LanguagePackAdmin that records what the handlers ask of it.
type fakeLanguagePacks struct {
	packs      []LanguagePackInfo
	listErr    error
	sum        LanguagePackSummary
	inspectErr error
	installErr error
	removeErr  error
	installs   []bool // the confirm flag of each install
	removed    []string
}

func (f *fakeLanguagePacks) LanguagePacks(context.Context) ([]LanguagePackInfo, error) {
	return f.packs, f.listErr
}

func (f *fakeLanguagePacks) InspectLanguagePack(context.Context, []byte) (LanguagePackSummary, error) {
	return f.sum, f.inspectErr
}

func (f *fakeLanguagePacks) InstallLanguagePack(_ context.Context, _ []byte, confirm bool) error {
	f.installs = append(f.installs, confirm)
	return f.installErr
}

func (f *fakeLanguagePacks) RemoveLanguagePack(_ context.Context, name string) error {
	if f.removeErr == nil {
		f.removed = append(f.removed, name)
	}
	return f.removeErr
}

func packsFixture(t *testing.T, packs ...LanguagePackInfo) (*ownerRig, *fakeLanguagePacks) {
	t.Helper()
	g, _ := localeFixture(t)
	fake := &fakeLanguagePacks{packs: packs}
	g.a.deps.Growth.LanguagePacks = fake
	return g, fake
}

func localesBody(t *testing.T, g *ownerRig) string {
	t.Helper()
	rec := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("locales = %d", rec.Code)
	}
	return rec.Body.String()
}

func TestLocalesLanguagePacksCard(t *testing.T) {
	t.Parallel()
	g, _ := packsFixture(t,
		LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.2.0", Signed: true, Signer: "Custom signer k1", Loaded: true, Public: PackText{Present: true, Available: true, Percent: 100, Outdated: 3}, Admin: PackText{Present: true, Available: true, Used: true, Percent: 40}},
		LanguagePackInfo{Name: "pt", Tag: "pt", Version: "1.0.0", Loaded: true, Admin: PackText{Present: true}},
		LanguagePackInfo{Name: "es-mx", Tag: "es-MX", Version: "0.1.0", Loaded: false})
	body := localesBody(t, g)
	for _, want := range []string{"In use", "40% of the admin text", "Not used", "None of its admin text matches this version."} {
		if !strings.Contains(body, want) {
			t.Errorf("admin-text cell lacks %q", want)
		}
	}
	for _, gone := range []string{"Kept for later", "The admin is in English for now."} {
		if strings.Contains(body, gone) {
			t.Errorf("body still has %q", gone)
		}
	}
	for _, want := range []string{
		"Language packs", "Dutch", "Custom signer k1", "100%", "3 outdated", "Unsigned", "Not loaded", "English is used instead.",
		"Owner texts you edited still win over a pack. Packs are plain text. English is used for anything a pack does not cover.",
		`href="/admin/settings/locales/packs/install"`, "Install a pack",
		"/admin/settings/locales/packs/remove/nl", "/admin/settings/locales/packs/install?name=nl",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	a11yOK(t, body)
}

func TestLocalesLanguagePacksEmpty(t *testing.T) {
	t.Parallel()
	g, _ := packsFixture(t)
	if body := localesBody(t, g); !strings.Contains(body, "No language packs") {
		t.Error("the empty card lacks its empty state")
	}
}

func TestLocalesNoLanguagePacksDep(t *testing.T) {
	t.Parallel()
	g, _ := localeFixture(t)
	if body := localesBody(t, g); strings.Contains(body, `id="language-packs"`) {
		t.Error("the card shows without a language pack admin")
	}
}

func TestLocalesLanguagePacksError(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.listErr = errors.New("db down")
	body := localesBody(t, g)
	if !strings.Contains(body, "The language packs could not be read.") || strings.Contains(body, "db down") {
		t.Error("the card lacks the read error callout, or leaks the cause")
	}
	if !strings.Contains(body, `href="/admin/settings/locales#language-packs"`) || !strings.Contains(body, ">Retry<") {
		t.Error("the read error callout lacks its Retry link")
	}
	// A failed read is not an empty list: no table, no empty state, no install footer.
	for _, bad := range []string{"No language packs", "language-packs-table", "Install a pack"} {
		if strings.Contains(body, bad) {
			t.Errorf("the failed card still shows %q", bad)
		}
	}
}

const packInstallPath = "/admin/settings/locales/packs/install"

func postPack(g *ownerRig, parts ...importPart) *httptest.ResponseRecorder {
	g.t.Helper()
	return postImport(g.rig, packInstallPath, "owner-token", nil, append([]importPart{{"_csrf", "", csrfValue}}, parts...)...)
}

func filePart(body string) importPart { return importPart{"file", "pack.hmp", body} }

func TestLanguagePackInstallOK(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.2.0"}
	rec := postPack(g, filePart("x"))
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/settings/locales#language-packs" {
		t.Fatalf("install = %d %s: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if f := savedFlash(rec); !strings.Contains(f, "Language pack “Dutch” 1.2.0 installed.") {
		t.Errorf("flash = %s", f)
	}
	if len(fake.installs) != 1 || fake.installs[0] {
		t.Errorf("installs = %v, want one without confirm", fake.installs)
	}
}

func TestLanguagePackInstallFormatError(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.inspectErr = fmt.Errorf("package: %w", &i18n.FormatError{Got: 3, Min: 1, Max: 2})
	rec := postPack(g, filePart("x"))
	body := rec.Body.String()
	if rec.Code != 422 || !strings.Contains(body, "This pack is written for catalog format 3. This core reads formats 1 to 2.") {
		t.Fatalf("install = %d: %s", rec.Code, body)
	}
	if len(fake.installs) != 0 {
		t.Errorf("a refused pack was installed: %v", fake.installs)
	}
	a11yOK(t, body)
	compareGolden(t, "pages/settings-language-pack-install.html", normalizePage(body))
}

func TestLanguagePackInstallRefusal(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0"}
	fake.installErr = &Refusal{Msg: "unsigned packages are not allowed"}
	rec := postPack(g, filePart("x"))
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Unsigned packages are not allowed.") {
		t.Fatalf("install = %d: %s", rec.Code, rec.Body.String())
	}
	fake.installErr = nil
	fake.sum.Problem = "signer not trusted"
	if rec = postPack(g, filePart("x")); rec.Code != 422 || !strings.Contains(rec.Body.String(), "Signer not trusted.") {
		t.Fatalf("problem = %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.installs) != 1 {
		t.Errorf("installs = %v, want only the first attempt", fake.installs)
	}
}

func TestLanguagePackInstallNoFile(t *testing.T) {
	t.Parallel()
	g, _ := packsFixture(t)
	if rec := postPack(g); rec.Code != 422 || !strings.Contains(rec.Body.String(), "Choose a language pack file.") {
		t.Fatalf("no file = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLanguagePackInstallTooLarge(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	// Just over the cap, and well over it (past the form overhead): both get the inline sentence.
	for _, n := range []int{maxLanguagePackUpload + 1, maxLanguagePackBody + 1} {
		rec := postPack(g, filePart(strings.Repeat("a", n)))
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "hatamoto package install") {
			t.Fatalf("%d bytes = %d: %.200s", n, rec.Code, rec.Body.String())
		}
	}
	if len(fake.installs) != 0 {
		t.Errorf("installs = %v", fake.installs)
	}
}

func TestLanguagePackInstallAtCap(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0"}
	if rec := postPack(g, filePart(strings.Repeat("a", maxLanguagePackUpload))); rec.Code != 303 {
		t.Fatalf("a pack of the allowed size = %d: %.200s", rec.Code, rec.Body.String())
	}
}

func TestLanguagePackUpdateWrongTag(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.0.0", Loaded: true})
	fake.sum = LanguagePackSummary{Name: "fr-fr", Tag: "fr-FR", Version: "1.0.0"}
	rec := postPack(g, importPart{"name", "", "nl"}, filePart("x"))
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "This file is a pack for") {
		t.Fatalf("wrong tag = %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.installs) != 0 {
		t.Errorf("installs = %v", fake.installs)
	}
}

func TestLanguagePackInstallConfirm(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0", Updating: true, Confirm: &ConfirmInfo{Downgrade: true, OldVersion: "1.2.0", NewVersion: "1.0.0"}}
	rec := postPack(g, filePart("x"))
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Version 1.0.0 is not newer than the installed 1.2.0.") || len(fake.installs) != 0 {
		t.Fatalf("confirm step = %d installs=%v: %s", rec.Code, fake.installs, body)
	}
	m := regexp.MustCompile(`name="staged" value="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no staged id in %s", body)
	}
	confirmPath := "/admin/settings/locales/packs/confirm"
	rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {m[1]}}, nil)
	if rec.Code != 422 || len(fake.installs) != 0 || !strings.Contains(rec.Body.String(), "Tick the box to replace the installed pack.") {
		t.Fatalf("without the box = %d installs=%v: %s", rec.Code, fake.installs, rec.Body.String())
	}
	m = regexp.MustCompile(`name="staged" value="([^"]+)"`).FindStringSubmatch(rec.Body.String())
	if m == nil {
		t.Fatal("the pack was not kept for another try")
	}
	rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {m[1]}, "confirm": {"1"}}, nil)
	if rec.Code != 303 || len(fake.installs) != 1 || !fake.installs[0] {
		t.Fatalf("confirmed = %d installs=%v", rec.Code, fake.installs)
	}
	if f := savedFlash(rec); !strings.Contains(f, "Language pack “Dutch” updated to 1.0.0.") {
		t.Errorf("flash = %s", f)
	}
	if rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {m[1]}, "confirm": {"1"}}, nil); rec.Code != 410 {
		t.Errorf("a used id = %d, want 410", rec.Code)
	}
}

func TestLanguagePackInstallServerError(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	fake.inspectErr = errors.New("db down")
	if rec := postPack(g, filePart("x")); rec.Code != 500 || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("server error = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLanguagePackInstallFormUpdate(t *testing.T) {
	t.Parallel()
	g, _ := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.0.0", Loaded: true})
	rec := g.do("GET", packInstallPath+"?name=nl", "owner-token", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Update the Dutch language pack") || !strings.Contains(rec.Body.String(), `name="name" value="nl"`) {
		t.Fatalf("update form = %d: %s", rec.Code, rec.Body.String())
	}
	if rec = g.do("GET", packInstallPath+"?name=zz", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown pack = %d, want 404", rec.Code)
	}
}

func TestLanguagePackRemoveConfirmPage(t *testing.T) {
	t.Parallel()
	g, _ := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.0.0", Loaded: true})
	rec := g.do("GET", "/admin/settings/locales/packs/remove/nl", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, removePackWarning(adminEnglish(), "nl")) || !strings.Contains(body, `action="/admin/settings/locales/packs/remove/nl"`) {
		t.Fatalf("confirm page = %d: %s", rec.Code, body)
	}
	a11yOK(t, body)
}

func TestLanguagePackRemove(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.0.0", Loaded: true})
	rec := g.do("POST", "/admin/settings/locales/packs/remove/nl", "owner-token", url.Values{}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/settings/locales#language-packs" {
		t.Fatalf("remove = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if f := savedFlash(rec); !strings.Contains(f, "Language pack “Dutch” removed.") {
		t.Errorf("flash = %s", f)
	}
	if len(fake.removed) != 1 || fake.removed[0] != "nl" {
		t.Errorf("removed = %v", fake.removed)
	}
}

func TestLanguagePackRemoveUnknown(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.0.0", Loaded: true})
	for _, method := range []string{"GET", "POST"} {
		var form url.Values
		if method == "POST" {
			form = url.Values{}
		}
		if rec := g.do(method, "/admin/settings/locales/packs/remove/zz", "owner-token", form, nil); rec.Code != 404 {
			t.Errorf("%s unknown = %d, want 404", method, rec.Code)
		}
	}
	if len(fake.removed) != 0 {
		t.Errorf("removed = %v", fake.removed)
	}
}

// confirmStep uploads a downgrade for the installed nl pack (updating when
// update is set) and returns the staged id of its confirmation step.
func confirmStep(t *testing.T, g *ownerRig, fake *fakeLanguagePacks, update bool) string {
	t.Helper()
	fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0", Updating: true, Confirm: &ConfirmInfo{Downgrade: true, OldVersion: "1.2.0", NewVersion: "1.0.0"}}
	parts := []importPart{filePart("x")}
	if update {
		parts = append([]importPart{{"name", "", "nl"}}, parts...)
	}
	m := regexp.MustCompile(`name="staged" value="([^"]+)"`).FindStringSubmatch(postPack(g, parts...).Body.String())
	if m == nil {
		t.Fatal("no confirmation step")
	}
	return m[1]
}

func TestLanguagePackConfirmKeepsUpdateContext(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.2.0", Loaded: true})
	confirmPath := "/admin/settings/locales/packs/confirm"
	staged := confirmStep(t, g, fake, true)
	// Unticked box: the confirmation card comes back with the pack name.
	rec := g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "name": {"nl"}}, nil)
	body := rec.Body.String()
	if rec.Code != 422 || !strings.Contains(body, `name="name" value="nl"`) {
		t.Fatalf("unticked = %d, lacks the name: %s", rec.Code, body)
	}
	staged = regexp.MustCompile(`name="staged" value="([^"]+)"`).FindStringSubmatch(body)[1]
	// A refused install re-renders the Update form: its title and the same-language field.
	fake.installErr = &Refusal{Msg: "signer revoked"}
	rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "name": {"nl"}, "confirm": {"1"}}, nil)
	body = rec.Body.String()
	if rec.Code != 422 || !strings.Contains(body, "Update the Dutch language pack") || !strings.Contains(body, `<input type="hidden" name="name" value="nl">`) {
		t.Fatalf("refused install lost the update context = %d: %s", rec.Code, body)
	}
}

func TestLanguagePackConfirmRefusalIsInline(t *testing.T) {
	t.Parallel()
	g, fake := packsFixture(t)
	staged := confirmStep(t, g, fake, false)
	// The staged bytes are no longer a pack this route takes (a plugin's staged id, say).
	fake.inspectErr = &Refusal{Msg: "this is a plugin, not a language pack"}
	rec := g.do("POST", "/admin/settings/locales/packs/confirm", "owner-token", url.Values{"staged": {staged}, "confirm": {"1"}}, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "not a language pack") {
		t.Fatalf("refused inspect = %d: %.300s", rec.Code, rec.Body.String())
	}
}
