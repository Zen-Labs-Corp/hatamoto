package app

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/gallery"
)

func TestParseGalleryArgs(t *testing.T) {
	t.Run("build defaults", func(t *testing.T) {
		a, err := parseGalleryArgs([]string{"build", "demo@1.2.0", "--package", "p.zip", "--bundle", "b", "--out", "o"})
		if err != nil {
			t.Fatal(err)
		}
		if a.theme != "demo" || a.version != "1.2.0" || a.baseURL != defaultGalleryBaseURL ||
			a.limits.Timeout != 120*time.Second || a.limits.MaxFiles != 5000 || a.limits.MaxBytes != 50<<20 {
			t.Fatalf("unexpected args: %+v", a)
		}
	})
	t.Run("build flags after the ref", func(t *testing.T) {
		a, err := parseGalleryArgs([]string{"build", "demo@1.0.0", "--package", "p", "--bundle", "b", "--out", "o",
			"--timeout", "5s", "--max-files", "10", "--max-bytes", "2MB", "--base-url", "http://localhost:9/"})
		if err != nil {
			t.Fatal(err)
		}
		if a.limits.Timeout != 5*time.Second || a.limits.MaxFiles != 10 || a.limits.MaxBytes != 2<<20 || a.baseURL != "http://localhost:9" {
			t.Fatalf("unexpected args: %+v", a)
		}
	})
	t.Run("list and gc", func(t *testing.T) {
		if a, err := parseGalleryArgs([]string{"list", "--theme", "x", "--failed", "--limit", "5"}); err != nil || !a.failed || a.theme != "x" || a.listLimit != 5 {
			t.Fatalf("list: %+v %v", a, err)
		}
		if a, err := parseGalleryArgs([]string{"gc", "x", "--out", "o"}); err != nil || a.keep != 3 {
			t.Fatalf("gc: %+v %v", a, err)
		}
	})
	t.Run("build-kit", func(t *testing.T) {
		a, err := parseGalleryArgs([]string{"build-kit", "hotel@1.2.0", "--out", "o", "--grant", "a,b:c"})
		if err != nil {
			t.Fatal(err)
		}
		if a.theme != "hotel" || a.version != "1.2.0" || a.kitRef != "hotel@1.2.0" || a.kitFile != "" ||
			a.limits.Timeout != 300*time.Second || a.limits.MaxFiles != 5000 || a.baseURL != defaultGalleryBaseURL ||
			len(a.grants) != 2 || a.grants[0] != "a" || a.grants[1] != "b:c" {
			t.Fatalf("unexpected args: %+v", a)
		}
	})
	t.Run("build-kit file", func(t *testing.T) {
		for _, in := range []string{"./x@y.hmp", "kits/hotel.hmp", "hotel.hmp", "Hotel@1"} {
			a, err := parseGalleryArgs([]string{"build-kit", in, "--out", "o", "--timeout", "9s"})
			if err != nil || a.kitFile != in || a.kitRef != "" || a.limits.Timeout != 9*time.Second {
				t.Fatalf("%s: %+v %v", in, a, err)
			}
		}
	})
	t.Run("kit publish and gc", func(t *testing.T) {
		if a, err := parseGalleryArgs([]string{"publish", "x@1", "--kit", "--out", "o"}); err != nil || !a.kit || a.theme != "x" {
			t.Fatalf("publish: %+v %v", a, err)
		}
		if a, err := parseGalleryArgs([]string{"gc", "x", "--kit", "--out", "o"}); err != nil || !a.kit {
			t.Fatalf("gc: %+v %v", a, err)
		}
	})
	bad := [][]string{
		{},
		{"build-kit", "hotel@1"},
		{"build-kit", "--out", "o"},
		{"build-kit", "a", "b", "--out", "o"},
		{"build-kit", "hotel@1", "--out", "o", "--max-files", "0"},
		{"frob"},
		{"build", "demo", "--package", "p", "--bundle", "b", "--out", "o"},
		{"build", "@1.0.0", "--package", "p", "--bundle", "b", "--out", "o"},
		{"build", "demo@", "--package", "p", "--bundle", "b", "--out", "o"},
		{"build", "a@b@c", "--package", "p", "--bundle", "b", "--out", "o"},
		{"build", "demo@1.0.0", "--bundle", "b", "--out", "o"},
		{"build", "demo@1.0.0", "--package", "p", "--out", "o"},
		{"build", "demo@1.0.0", "--package", "p", "--bundle", "b"},
		{"build", "demo@1.0.0", "--package", "p", "--bundle", "b", "--out", "o", "--base-url", "https://h/path"},
		{"build", "demo@1.0.0", "--package", "p", "--bundle", "b", "--out", "o", "--base-url", "ftp://h"},
		{"build", "demo@1.0.0", "--package", "p", "--bundle", "b", "--out", "o", "--max-bytes", "lots"},
		{"build", "demo@1.0.0", "--package", "p", "--bundle", "b", "--out", "o", "--max-files", "0"},
		{"publish", "demo@1.0.0"},
		{"gc", "demo"},
		{"gc", "demo@1.0.0", "--out", "o"},
		{"gc", "demo", "--out", "o", "--keep", "0"},
		{"list", "extra"},
	}
	for _, args := range bad {
		if _, err := parseGalleryArgs(args); err == nil {
			t.Errorf("%q: expected an error", strings.Join(args, " "))
		}
	}
}

func TestParseGallerySize(t *testing.T) {
	for in, want := range map[string]int64{"1024": 1024, "1KB": 1 << 10, "50MB": 50 << 20, "2g": 2 << 30} {
		if got, err := parseGallerySize(in); err != nil || got != want {
			t.Errorf("%q = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-1", "MB", "9999999999999GB"} {
		if _, err := parseGallerySize(in); err == nil {
			t.Errorf("%q: expected an error", in)
		}
	}
}

func TestSameDatabase(t *testing.T) {
	if !sameDatabase("postgres://u@h:5432/db", "postgres://v@H:5432/db?sslmode=disable") {
		t.Error("same host and database must match")
	}
	if sameDatabase("postgres://u@h:5432/a", "postgres://u@h:5432/b") || sameDatabase("postgres://u@h/a", "") {
		t.Error("different database or unset must not match")
	}
}

func TestCheckPGURLQueryRefusesDatabaseOverride(t *testing.T) {
	for _, raw := range []string{
		"postgres://u@h/?dbname=site", "postgres://u@h/x?DBNAME=site", "postgres://u@h/?database=site", "postgres://u@h/?service=s",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if checkPGURLQuery(u) == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	u, _ := url.Parse("postgres://u@h/?sslmode=require")
	if err := checkPGURLQuery(u); err != nil {
		t.Errorf("sslmode refused: %v", err)
	}
}

func TestThrowawaySecretIgnoresTheSiteSecret(t *testing.T) {
	t.Setenv(secretEnv, "site-secret")
	t.Setenv(legacySecretEnv, "site-secret")
	a, err := throwawaySecret()
	if err != nil || a == "" || a == "site-secret" {
		t.Fatalf("secret = %q, %v", a, err)
	}
	if b, _ := throwawaySecret(); a == b {
		t.Fatal("secret is not random")
	}
}

type noRowLedger struct{ gallery.NopLedger }

func (noRowLedger) Published(context.Context, string, string, time.Time) error {
	return fmt.Errorf("gallery ledger published: %w", gallery.ErrNoBuiltRow)
}

func TestPublishGalleryWithoutLedgerRowWarns(t *testing.T) {
	folder := gallery.Folder{Root: t.TempDir()}
	staged, err := folder.Stage("demo", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := folder.Commit(staged, "demo", "1.0.0", gallery.Result{Status: gallery.StatusBuilt}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := publishGallery(t.Context(), folder, noRowLedger{}, "demo", "1.0.0", &out); err != nil {
		t.Fatalf("publish failed after moving current: %v", err)
	}
	if cur, ok, _ := folder.Current("demo"); !ok || cur != "1.0.0" || !strings.Contains(out.String(), "warning") {
		t.Fatalf("current = %q %v, output %q", cur, ok, out.String())
	}
}
