package packages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestBuildIndexRefusesALanguagePack(t *testing.T) {
	k := newKey(t)
	raw, _ := signedPack(t, i18ntest.PseudoTag, k)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "en-xa-1.0.0"+Extension), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := BuildIndexWith(dir, "packages/", k, time.Now(), 24*time.Hour, BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "language packs") {
		t.Fatalf("err = %v, want a refusal naming language packs", err)
	}
}
