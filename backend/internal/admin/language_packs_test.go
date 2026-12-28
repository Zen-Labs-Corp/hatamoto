package admin

import (
	"context"
	"errors"
	"fmt"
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
		if got := formatSentence(&c.e); got != c.want {
			t.Errorf("formatSentence(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

func TestPackError(t *testing.T) {
	t.Parallel()
	msg, ok := packError(fmt.Errorf("x: %w", &i18n.FormatError{Got: 3, Min: 1, Max: 1}))
	if !ok || msg != "This pack is written for catalog format 3. This core reads format 1." {
		t.Errorf("format error = %q, %v", msg, ok)
	}
	msg, ok = packError(&Refusal{Msg: "signer not trusted"})
	if !ok || msg != "Signer not trusted." {
		t.Errorf("refusal = %q, %v", msg, ok)
	}
	if msg, ok = packError(errors.New("db")); ok {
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
		LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.2.0", Signed: true, Signer: "Custom signer k1", Loaded: true, Public: PackText{Present: true, Available: true, Percent: 100, Outdated: 3}},
		LanguagePackInfo{Name: "es-mx", Tag: "es-MX", Version: "0.1.0", Loaded: false})
	body := localesBody(t, g)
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
}
