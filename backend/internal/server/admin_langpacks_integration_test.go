//go:build integration

package server

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
)

// The owner's language pack screens against a real store: install, update,
// the downgrade confirmation, remove and the audit trail.
func TestAdminLangPacks(t *testing.T) {
	ctx := context.Background()
	e := newWireEnv(t, nil)
	s, _ := e.server(t, "/admin")
	t.Cleanup(func() {
		_, _ = e.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_packages WHERE kind = 'language-pack'`)
	})
	if err := s.packages.SetAllowUnsigned(ctx, true, nil, ""); err != nil {
		t.Fatal(err)
	}
	pa := &packageAdmin{s: s}

	build := func(version string, format int, edit func(*i18n.PackFile)) []byte {
		t.Helper()
		pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, "nl", i18ntest.Pseudo)
		pub.Format = format
		if edit != nil {
			edit(&pub)
		}
		files, err := i18ntest.Files("nl", version, format, &pub)
		if err != nil {
			t.Fatal(err)
		}
		if format != i18n.FormatMax {
			return zipOf(t, files) // PackFiles refuses it, as the install must
		}
		raw, err := packages.PackFiles(files, nil)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	list := func() []admin.LanguagePackInfo {
		t.Helper()
		got, err := pa.LanguagePacks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	audit := func(action string) int {
		t.Helper()
		var n int
		err := e.db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = $1 AND target = 'language-pack:nl'`, action).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	v1 := build("1.0.0", i18n.FormatMax, nil)
	sum, err := pa.InspectLanguagePack(ctx, v1)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Updating || sum.Confirm != nil || sum.Problem != "" || sum.Public.Percent != 100 {
		t.Fatalf("inspect before install = %+v", sum)
	}
	if err := pa.InstallLanguagePack(ctx, v1, false); err != nil {
		t.Fatal(err)
	}
	got := list()
	if len(got) != 1 {
		t.Fatalf("after install: %d rows", len(got))
	}
	want := admin.LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.0.0", Loaded: true, Public: admin.PackText{Present: true, Available: true, Used: true, Percent: 100}}
	if got[0] != want {
		t.Fatalf("row = %+v, want %+v", got[0], want)
	}

	v11 := build("1.1.0", i18n.FormatMax, nil)
	if sum, err = pa.InspectLanguagePack(ctx, v11); err != nil {
		t.Fatal(err)
	}
	if !sum.Updating || sum.InstalledVersion != "1.0.0" || sum.Confirm != nil {
		t.Fatalf("inspect update = %+v", sum)
	}
	if err := pa.InstallLanguagePack(ctx, v11, false); err != nil {
		t.Fatal(err)
	}
	if got = list(); len(got) != 1 || got[0].Version != "1.1.0" {
		t.Fatalf("after update = %+v", got)
	}

	if sum, err = pa.InspectLanguagePack(ctx, v1); err != nil {
		t.Fatal(err)
	}
	if sum.Confirm == nil || !sum.Confirm.Downgrade {
		t.Fatalf("inspect downgrade = %+v", sum)
	}
	var ref *admin.Refusal
	if err := pa.InstallLanguagePack(ctx, v1, false); !errors.As(err, &ref) {
		t.Fatalf("downgrade without confirm = %v, want a refusal", err)
	}
	if err := pa.InstallLanguagePack(ctx, v1, true); err != nil {
		t.Fatal(err)
	}
	if got = list(); len(got) != 1 || got[0].Version != "1.0.0" {
		t.Fatalf("after downgrade = %+v", got)
	}

	stale := build("1.2.0", i18n.FormatMax, func(f *i18n.PackFile) { f.Entries[0].Source = "0000000000000000" })
	if sum, err = pa.InspectLanguagePack(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if sum.Public.Outdated != 1 {
		t.Fatalf("outdated = %d, want 1", sum.Public.Outdated)
	}

	var fe *i18n.FormatError
	if err := pa.InstallLanguagePack(ctx, build("3.0.0", 3, nil), false); !errors.As(err, &fe) || fe.Got != 3 {
		t.Fatalf("format 3 install = %v, want a FormatError", err)
	}
	if got = list(); len(got) != 1 || got[0].Version != "1.0.0" {
		t.Fatalf("after refused format = %+v", got)
	}

	if err := pa.RemoveLanguagePack(ctx, "nl"); err != nil {
		t.Fatal(err)
	}
	if got = list(); len(got) != 0 {
		t.Fatalf("after remove = %+v", got)
	}
	if err := pa.RemoveLanguagePack(ctx, "nl"); !errors.Is(err, admin.ErrLanguagePackNotFound) {
		t.Fatalf("second remove = %v", err)
	}

	// A policy check that fails on the store (here: a cancelled context, with the unsigned opt-in
	// read from the store) is an error for the log, not a sentence for the owner.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if sum, err := pa.InspectLanguagePack(gone, v1); err == nil || errors.As(err, &ref) {
		t.Fatalf("inspect with a failing store = %+v, %v; want a plain error", sum, err)
	}

	// One row per Manager call: a duplicated audit write (say, in the admin layer) must fail here.
	if n := audit("package.install"); n != 1 {
		t.Errorf("install audit rows = %d, want 1", n)
	}
	if n := audit("package.update"); n != 2 { // v1.1.0, then the confirmed downgrade
		t.Errorf("update audit rows = %d, want 2", n)
	}
	if n := audit("package.uninstall"); n != 1 {
		t.Errorf("uninstall audit rows = %d, want 1", n)
	}
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
