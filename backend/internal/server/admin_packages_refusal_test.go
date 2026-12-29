package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
)

// A community grant refusal on install or update is a readable refusal, not a
// 500 for the owner.
func TestRefusalCommunityGrant(t *testing.T) {
	err := refusal(fmt.Errorf("install fancy: %w", packages.ErrCommunityScripts))
	var r *admin.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("got %T %v, want *admin.Refusal", err, err)
	}
	if r.Msg == "" {
		t.Fatal("empty refusal message")
	}
}

// A restricted-origin refusal of tag packs or of csp script hosts reads as a
// refusal with its own sentence, not a 500.
func TestPackageInstallRefusalForCommunityTags(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"tags", fmt.Errorf("package: %w", packages.ErrCommunityTags), "tracking tags"},
		{"csp", packages.ErrCommunityCSP, "image hosts"},
	} {
		var r *admin.Refusal
		if err := refusal(c.err); !errors.As(err, &r) || !strings.Contains(r.Msg, c.want) {
			t.Errorf("%s: got %v, want a refusal containing %q", c.name, err, c.want)
		}
	}
}

// The developer-trust refusals are readable refusals (422), never a 500, and
// the client-view text reaches the owner.
func TestRefusalDeveloperTrust(t *testing.T) {
	off := &packages.DeveloperError{Name: "capa", KeyID: "abcd", Err: packages.ErrDeveloperOff}
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"off", fmt.Errorf("install capa: %w", off), "Allow developer packages"},
		{"key mismatch", &packages.DeveloperError{Name: "capa", KeyID: "aaaa", WantKeyID: "bbbb", Err: packages.ErrDeveloperKeyMismatch}, "bbbb"},
		{"signer changed", &packages.DeveloperError{Name: "capa", Version: "2", KeyID: "aaaa", WantKeyID: "bbbb", Err: packages.ErrDeveloperSignerChanged}, "installed version"},
		{"revoked", fmt.Errorf("capa: %w: leaked", packages.ErrRevoked), "revoked"},
	} {
		err := refusal(c.err)
		var r *admin.Refusal
		if !errors.As(err, &r) {
			t.Fatalf("%s: got %T %v, want *admin.Refusal", c.name, err, err)
		}
		if !strings.Contains(r.Msg, c.want) {
			t.Errorf("%s: message %q lacks %q", c.name, r.Msg, c.want)
		}
	}
}

// The plugin header and list star only a listed first-party plugin: the
// registry key also signs community plugins.
func TestFirstPartyRow(t *testing.T) {
	reg := packages.FirstPartyKeyIDs[0]
	for _, c := range []struct {
		name, signer string
		want         bool
	}{
		{"searchconsole", reg, true},
		{"fancy", reg, false},
		{"searchconsole", "0123456789abcdef", false},
		{"searchconsole", "", false},
	} {
		if got := firstPartyRow(packages.Row{Name: c.name, SignerKeyID: c.signer}); got != c.want {
			t.Errorf("%s signed by %q: got %v, want %v", c.name, c.signer, got, c.want)
		}
	}
}

// Enabling a plugin whose redirect path another plugin holds is a refusal that
// names the path and the other plugin, not the "Plugin not found" page.
func TestEnableRefusalRedirectPathTaken(t *testing.T) {
	err := enableRefusal(fmt.Errorf("%w: %q is declared by plugin %q", packages.ErrRedirectPathTaken, "/go", "other"))
	var r *admin.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("got %T %v, want *admin.Refusal", err, err)
	}
	for _, want := range []string{"/go", "other", "another plugin"} {
		if !strings.Contains(r.Msg, want) {
			t.Errorf("message %q lacks %q", r.Msg, want)
		}
	}
	if strings.HasPrefix(r.Msg, "package:") {
		t.Errorf("message %q keeps the internal prefix", r.Msg)
	}
	other := errors.New("db down")
	if got := enableRefusal(other); got != other {
		t.Errorf("an unrelated error was changed: %v", got)
	}
}

// A commercial plugin the site may not use reads as a refusal, never a 500.
func TestRefusalCommercial(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("audit-x: %w", packages.ErrCommercialNotEntitled),
		fmt.Errorf("audit-x: %w", packages.ErrCommercialSigner),
	} {
		var r *admin.Refusal
		if got := refusal(err); !errors.As(got, &r) || !strings.Contains(r.Msg, "commercial plugin") {
			t.Errorf("%v: got %v, want a refusal containing %q", err, got, "commercial plugin")
		}
	}
}

// Turning a commercial plugin on without the entitlement is a refusal too.
func TestEnableRefusalCommercial(t *testing.T) {
	var r *admin.Refusal
	err := enableRefusal(fmt.Errorf("audit-x: %w", packages.ErrCommercialNotEntitled))
	if !errors.As(err, &r) || !strings.Contains(r.Msg, "commercial plugin") {
		t.Errorf("got %v, want a refusal containing %q", err, "commercial plugin")
	}
}

// A second plugin declaring a page_path_fallback prefix is a refusal that names
// the prefix and the other plugin, on install and update (refusal) and on
// enable (enableRefusal).
func TestRefusalPageFallbackTaken(t *testing.T) {
	taken := fmt.Errorf("%w: prefix %q is declared by plugin %q", packages.ErrPageFallbackTaken, "/item/", "other")
	for name, got := range map[string]error{"install": refusal(taken), "enable": enableRefusal(taken)} {
		var r *admin.Refusal
		if !errors.As(got, &r) {
			t.Fatalf("%s: got %T %v, want *admin.Refusal", name, got, got)
		}
		for _, want := range []string{"/item/", "other"} {
			if !strings.Contains(r.Msg, want) {
				t.Errorf("%s: message %q lacks %q", name, r.Msg, want)
			}
		}
		if strings.HasPrefix(r.Msg, "package:") {
			t.Errorf("%s: message %q keeps the internal prefix", name, r.Msg)
		}
	}
}

func signedLanguagePack(t *testing.T) ([]byte, packages.Key) {
	t.Helper()
	key, err := packages.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax, &pub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := packages.PackFiles(files, &key)
	if err != nil {
		t.Fatal(err)
	}
	return raw, key
}

func trustedBy(t *testing.T, key packages.Key) packages.TrustSet {
	t.Helper()
	ts, err := packages.ParseTrustSet(key.Public)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// A language pack shows in the upload preview as a problem, without a store
// read (the Manager has no pool: reaching the store would panic).
func TestInspectLanguagePackShowsProblem(t *testing.T) {
	raw, key := signedLanguagePack(t)
	sum, err := developerRegistryRig(t, packages.Options{Trust: trustedBy(t, key)}).Inspect(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Kind != "language-pack" || sum.Name != "en-xa" || !sum.Signed || !strings.Contains(sum.Problem, "hatamoto package install") || sum.Description != "Language pack en-XA" {
		t.Fatalf("summary = %+v", sum)
	}
}

// The signer and policy problem shows ahead of the language-pack problem.
func TestInspectLanguagePackShowsPolicyFirst(t *testing.T) {
	raw, key := signedLanguagePack(t)
	sum, err := developerRegistryRig(t, packages.Options{Trust: trustedBy(t, key), OnlySigners: []string{"someone-else"}}).Inspect(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Problem != packages.ErrSignerNotAllowed.Error() {
		t.Fatalf("Problem = %q, want %q", sum.Problem, packages.ErrSignerNotAllowed.Error())
	}
}

// A posted install is refused before any policy or store access (a zero
// Manager has neither).
func TestInstallLanguagePackFromAdminIsRefusal(t *testing.T) {
	raw, _ := signedLanguagePack(t)
	err := (&packageAdmin{s: &Server{packages: &packages.Manager{}}}).Install(context.Background(), raw, "upload", nil, false)
	var r *admin.Refusal
	if !errors.As(err, &r) || !strings.Contains(r.Msg, "hatamoto package install") {
		t.Fatalf("err = %T %v, want *admin.Refusal naming the command", err, err)
	}
}

func TestRefusalLanguagePack(t *testing.T) {
	err := refusal(fmt.Errorf("install: %w", packages.ErrLanguagePackNotInstallable))
	var r *admin.Refusal
	if !errors.As(err, &r) || r.Msg == "" {
		t.Fatalf("got %T %v, want *admin.Refusal", err, err)
	}
}
