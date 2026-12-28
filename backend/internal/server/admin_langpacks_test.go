package server

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
)

func TestInspectLanguagePackFormatRefusal(t *testing.T) {
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", 3, &pub)
	if err != nil {
		t.Fatal(err)
	}
	// PackFiles parses what it packs and would refuse this pack, so zip it directly.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	_, err = developerRegistryRig(t, packages.Options{}).InspectLanguagePack(context.Background(), raw)
	var fe *i18n.FormatError
	if !errors.As(err, &fe) || fe.Got != 3 || fe.Max != i18n.FormatMax {
		t.Fatalf("err = %v, want a *i18n.FormatError for format 3", err)
	}
}

// The Manager has no pool, so reaching Install or the store would panic: the
// kind check comes first.
func TestInstallLanguagePackRefusesOtherKinds(t *testing.T) {
	rig := developerRegistryRig(t, packages.Options{})
	for name, raw := range map[string][]byte{"theme": themePackage(t), "plugin": pluginPackage(t)} {
		_, err := rig.InspectLanguagePack(context.Background(), raw)
		assertNotAPack(t, name+" inspect", err)
		assertNotAPack(t, name+" install", rig.InstallLanguagePack(context.Background(), raw, false))
	}
}

func assertNotAPack(t *testing.T, what string, err error) {
	t.Helper()
	var ref *admin.Refusal
	if !errors.As(err, &ref) || !strings.Contains(ref.Msg, "not a language pack") {
		t.Errorf("%s: err = %v, want a refusal saying it is not a language pack", what, err)
	}
}

func TestInspectLanguagePackPolicy(t *testing.T) {
	raw, key := signedLanguagePack(t)
	sum, err := developerRegistryRig(t, packages.Options{Trust: trustedBy(t, key), OnlySigners: []string{"someone-else"}}).InspectLanguagePack(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Problem != packages.ErrSignerNotAllowed.Error() {
		t.Errorf("Problem = %q, want %q", sum.Problem, packages.ErrSignerNotAllowed.Error())
	}
}
