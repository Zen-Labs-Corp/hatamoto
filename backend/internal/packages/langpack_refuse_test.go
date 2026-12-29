package packages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestInstallRefusesALanguagePackBeforeAnyPolicyOrStore(t *testing.T) {
	raw, _ := signedPack(t, i18ntest.PseudoTag, newKey(t))
	// A zero Manager has no store and no trust: reaching either would panic or
	// refuse with another error.
	m := &Manager{}
	for _, src := range []Source{SourceUpload, SourceRegistry, SourceURL} {
		if _, err := m.Install(context.Background(), raw, InstallRequest{Source: src}); !errors.Is(err, ErrLanguagePackNotInstallable) {
			t.Fatalf("%s: err = %v, want ErrLanguagePackNotInstallable", src, err)
		}
	}
}

func TestInstallLanguagePackOptInReachesPolicy(t *testing.T) {
	raw, _ := signedPack(t, i18ntest.PseudoTag, newKey(t))
	// An empty trust set refuses the signer: the opt-in lifted the language
	// pack refusal and the policy ran.
	_, err := (&Manager{}).Install(context.Background(), raw, InstallRequest{Source: SourceUpload, AllowLanguagePack: true})
	if !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("err = %v, want ErrUntrustedKey", err)
	}
}

func TestInstallLanguagePackOnlySigners(t *testing.T) {
	k := newKey(t)
	raw, _ := signedPack(t, i18ntest.PseudoTag, k)
	m := &Manager{Options: Options{Trust: trust(t, k), OnlySigners: []string{"other"}}}
	_, err := m.Install(context.Background(), raw, InstallRequest{Source: SourceUpload, AllowLanguagePack: true})
	if !errors.Is(err, ErrSignerNotAllowed) {
		t.Fatalf("err = %v, want ErrSignerNotAllowed", err)
	}
}

func TestLanguagePackAuditDetail(t *testing.T) {
	detail := map[string]any{}
	addLanguagePackDetail(detail, []byte(lpManifest("en-XA", "1.0.0", 1)))
	if detail["tag"] != "en-XA" || detail["format"] != 1 {
		t.Fatalf("detail = %v", detail)
	}
	detail = map[string]any{}
	addLanguagePackDetail(detail, []byte("{"))
	if len(detail) != 0 {
		t.Fatalf("an unreadable manifest added %v", detail)
	}
}

func TestInspectLanguagePackIsAProblem(t *testing.T) {
	k := newKey(t)
	raw, _ := signedPack(t, i18ntest.PseudoTag, k)
	res := Inspector{}.Inspect(raw, k.Public)
	if res.Kind != "" || res.Name != "" || res.Version != "" || res.SignatureOK {
		t.Fatalf("result = %+v, want no kind, name or version", res)
	}
	if !hasProblem(res.Problems, "language pack") {
		t.Fatalf("problems = %v", res.Problems)
	}
	if res.Size != int64(len(raw)) || res.SHA256 == "" {
		t.Fatalf("size and digest not filled: %+v", res)
	}
}

func buildLangIndex(t *testing.T, raw []byte, k Key) Entry {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "en-xa-1.0.0"+Extension), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := BuildIndexWith(dir, "packages/", k, time.Now(), 24*time.Hour, BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ParseIndex(doc, trust(t, k), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Packages) != 1 {
		t.Fatalf("entries: %+v", idx.Packages)
	}
	return idx.Packages[0]
}

func TestBuildIndexListsALanguagePack(t *testing.T) {
	k := newKey(t)
	raw, _ := signedPack(t, i18ntest.PseudoTag, k)
	e := buildLangIndex(t, raw, k)
	if e.Kind != KindLanguagePack || e.Name != "en-xa" || e.Tag != "en-XA" || e.Completeness["public"] != 100 {
		t.Fatalf("entry = %+v", e)
	}
}

func TestBuildIndexLanguagePackPartialCompleteness(t *testing.T) {
	k := newKey(t)
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	pub.Entries = pub.Entries[1:]
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax, &pub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := PackFiles(files, &k)
	if err != nil {
		t.Fatal(err)
	}
	want := i18n.Public().CheckPack(&pub).Percent()
	e := buildLangIndex(t, raw, k)
	if got := e.Completeness["public"]; got != want || got >= 100 {
		t.Fatalf("completeness = %d, want %d (< 100)", got, want)
	}
}
