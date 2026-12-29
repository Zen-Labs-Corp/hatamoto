package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// checkPackDir writes the pseudo pack of this core (public strings, plus the
// built-in theme's when withTheme) into a directory; change edits the public
// catalog first.
func checkPackDir(t *testing.T, withTheme bool, change func(*i18n.PackFile)) string {
	t.Helper()
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	if withTheme {
		themeCat, err := i18n.ThemeCatalog(render.BuiltinStrings())
		if err != nil {
			t.Fatal(err)
		}
		pub.Entries = append(pub.Entries, i18ntest.PackFile(themeCat, i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo).Entries...)
	}
	if change != nil {
		change(&pub)
	}
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax, &pub)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runCheck(t *testing.T, arg string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runI18nCheck([]string{arg}, &out)
	return out.String(), err
}

func TestI18nCheckCleanPackExitsZero(t *testing.T) {
	out, err := runCheck(t, checkPackDir(t, true, nil))
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	n := strconv.Itoa(i18n.Public().Len())
	for _, want := range []string{"en-XA (version 1.0.0, format " + strconv.Itoa(i18n.FormatMax) + ")", "public: " + n + " of " + n + " translated", "built-in theme: "} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"missing", "stale", "extra", "not covered"} {
		if strings.Contains(out, bad) {
			t.Errorf("output has %q:\n%s", bad, out)
		}
	}
}

func TestI18nCheckReportsMissingStaleExtra(t *testing.T) {
	var plural, dropped, stale string
	dir := checkPackDir(t, false, func(pub *i18n.PackFile) {
		var kept []i18n.PackEntry
		for _, pe := range pub.Entries {
			switch {
			case len(pe.Plural) > 0 && plural == "":
				plural = pe.ID
				for form := range pe.Plural {
					if form != "other" {
						delete(pe.Plural, form)
						break
					}
				}
			case dropped == "":
				dropped = pe.ID
				continue
			case stale == "":
				stale = pe.ID
				pe.Source = "0000000000000000"
			}
			kept = append(kept, pe)
		}
		pub.Entries = append(kept, i18n.PackEntry{ID: "core.zz.removed", Text: "x"})
	})
	out, err := runCheck(t, dir)
	if exitCode(err) != 2 {
		t.Fatalf("err = %v, want exit 2\n%s", err, out)
	}
	for _, want := range []string{
		"  missing  " + dropped + "\n",
		"  missing  " + plural + " (plural: ",
		"  stale    " + stale + "\n",
		", 1 outdated",
		"  extra    core.zz.removed        (dropped at install)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !(strings.Index(out, "missing") < strings.Index(out, "stale") && strings.Index(out, "stale") < strings.Index(out, "extra")) {
		t.Errorf("lines out of order:\n%s", out)
	}
}

func TestI18nCheckThemeEntriesNotExtra(t *testing.T) {
	dir := checkPackDir(t, false, func(pub *i18n.PackFile) {
		pub.Entries = append(pub.Entries, i18n.PackEntry{ID: "theme.default.breadcrumb_home", Text: "x"})
	})
	out, err := runCheck(t, dir)
	if exitCode(err) != 2 {
		t.Fatalf("err = %v, want exit 2 (theme strings missing)\n%s", err, out)
	}
	if strings.Contains(out, "extra") || !strings.Contains(out, "built-in theme: 1 of ") || !strings.Contains(out, "  missing  theme.default.") {
		t.Errorf("output:\n%s", out)
	}
	out, err = runCheck(t, checkPackDir(t, false, nil))
	if err != nil || !strings.Contains(out, "built-in theme: not covered") {
		t.Errorf("no theme entries: err = %v\n%s", err, out)
	}
}

func TestI18nCheckDirAndFileAgree(t *testing.T) {
	dir := checkPackDir(t, false, func(pub *i18n.PackFile) { pub.Entries = pub.Entries[1:] })
	raw, err := packages.PackDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "p.hmp")
	if err := os.WriteFile(f, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	a, errA := runCheck(t, dir)
	b, errB := runCheck(t, f)
	if a != b || exitCode(errA) != 2 || exitCode(errB) != 2 {
		t.Errorf("dir:\n%s(%v)\nfile:\n%s(%v)", a, errA, b, errB)
	}
}

func TestI18nCheckRefusesOtherKindAndBadFormat(t *testing.T) {
	plugin := writeDir(t, map[string]string{"plugin.json": `{"name":"hello","version":"1.0.0","sdk":"^0.7"}`, "plugin.wasm": "\x00asm"})
	if _, err := runCheck(t, plugin); err == nil || !strings.Contains(err.Error(), "holds a plugin, not a language pack") {
		t.Errorf("plugin dir: %v", err)
	}
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax+1, &pub)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err = runCheck(t, dir)
	if err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), strconv.Itoa(i18n.FormatMax+1)) || !strings.Contains(err.Error(), strconv.Itoa(i18n.FormatMax)) {
		t.Errorf("bad format: %v", err)
	}
}

func TestI18nPackBuildsLanguagePack(t *testing.T) {
	dir := checkPackDir(t, false, nil)
	f := filepath.Join(t.TempDir(), "p.hmp")
	var out, errOut bytes.Buffer
	if err := runI18n(context.Background(), "", []string{"pack", dir, "--out", f}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	p, err := packages.ParseNew(raw, packages.DefaultLimits)
	if err != nil || p.Kind != packages.KindLanguagePack {
		t.Fatalf("kind %v, err %v", p, err)
	}
	if !strings.Contains(out.String(), "UNSIGNED") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestI18nCheckAdminScope(t *testing.T) {
	cat, err := i18n.NewAdminCatalog(
		i18n.Entry{ID: "admin.t.save", Text: "Save"},
		i18n.Entry{ID: "admin.t.cancel", Text: "Cancel"},
	)
	if err != nil {
		t.Fatal(err)
	}
	full := i18ntest.PackFile(cat, i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)

	var out bytes.Buffer
	if checkAdminScope(&out, cat, &full) {
		t.Errorf("full pack reported as bad:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "admin: 2 of 2 translated\n") {
		t.Errorf("full pack output:\n%s", out.String())
	}

	part := full
	part.Entries = nil
	for _, pe := range full.Entries {
		if pe.ID != "admin.t.cancel" {
			part.Entries = append(part.Entries, pe)
		}
	}
	part.Entries = append(part.Entries, i18n.PackEntry{ID: "admin.t.gone", Text: "x"})
	out.Reset()
	if !checkAdminScope(&out, cat, &part) {
		t.Errorf("partial pack reported as clean:\n%s", out.String())
	}
	for _, want := range []string{
		"admin: 1 of 2 translated",
		"  missing  admin.t.cancel\n",
		"  extra    admin.t.gone        (dropped at install)\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestI18nCheckAdminScopeEmptyCatalogUnchanged(t *testing.T) {
	empty, err := i18n.NewAdminCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f := i18n.PackFile{Entries: []i18n.PackEntry{{ID: "a", Text: "x"}, {ID: "b", Text: "y"}}}
	var out bytes.Buffer
	if checkAdminScope(&out, empty, &f) {
		t.Error("empty catalog reported as bad")
	}
	if want := "admin: 2 entries, not measured (core has no admin catalog yet)\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

// An admin pack written against the empty core catalog is now measured against
// the shipped one: its ids are extra and the shipped ones missing, so the check
// fails (exit 2).
func TestI18nCheckAdminScopeShippedCatalogMeasuresOldPack(t *testing.T) {
	total := i18n.Admin().Len()
	if total == 0 {
		t.Skip("core ships no admin catalog")
	}
	f := i18n.PackFile{Entries: []i18n.PackEntry{{ID: "a", Text: "x"}, {ID: "b", Text: "y"}}}
	var out bytes.Buffer
	if !checkAdminScope(&out, i18n.Admin(), &f) {
		t.Errorf("old-style admin pack reported as clean:\n%s", out.String())
	}
	for _, want := range []string{
		fmt.Sprintf("admin: 0 of %d translated\n", total),
		"  missing  admin.language.",
		"  extra    a        (dropped at install)\n",
		"  extra    b        (dropped at install)\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "not measured") {
		t.Errorf("shipped catalog reported as not measured:\n%s", out.String())
	}
}
