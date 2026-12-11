package packages

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fallbackPack is a plugin package that declares page_path_fallback on prefix
// (or only the prefix when fallback is false).
func fallbackPack(name, sdkRange, prefix string, fallback bool) map[string][]byte {
	flag := ""
	if fallback {
		flag = `,"page_path_fallback":true`
	}
	files := widgetPack(name, map[string][4]string{"banner": {wSchema, wHTML, "", ""}})
	files[PluginManifest] = []byte(`{"name":"` + name + `","version":"1.0.0","sdk":"` + sdkRange + `","permissions":["builder.island"],"page_path_prefixes":["` + prefix + `"]` + flag + `}`)
	return files
}

func parsedFallback(t *testing.T, name, prefix string, fallback bool) *Package {
	t.Helper()
	raw, err := PackFiles(fallbackPack(name, "^0.32", prefix, fallback), nil)
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, raw)
}

func fallbackRow(t *testing.T, name, prefix string, fallback, enabled bool, state string) Row {
	t.Helper()
	p := parsedFallback(t, name, prefix, fallback)
	return Row{Kind: KindPlugin, Name: name, Manifest: p.Manifest, Enabled: enabled, State: state}
}

func TestPageFallbackConflict(t *testing.T) {
	owner := fallbackRow(t, "one", "/item/", true, true, StateInstalled)
	cases := []struct {
		name  string
		rows  []Row
		pack  *Package
		taken string
	}{
		{"enabled owner", []Row{owner}, parsedFallback(t, "two", "/item/", true), "one"},
		{"disabled owner counts", []Row{fallbackRow(t, "off", "/item/", true, false, StateInstalled)}, parsedFallback(t, "two", "/item/", true), "off"},
		{"uninstalling owner is ignored", []Row{fallbackRow(t, "gone", "/item/", true, true, StateUninstalling)}, parsedFallback(t, "two", "/item/", true), ""},
		{"same plugin updating", []Row{owner}, parsedFallback(t, "one", "/item/", true), ""},
		{"other declares the prefix without the flag", []Row{fallbackRow(t, "plain", "/item/", false, true, StateInstalled)}, parsedFallback(t, "two", "/item/", true), ""},
		{"different prefix", []Row{owner}, parsedFallback(t, "two", "/people/", true), ""},
		{"candidate without the flag", []Row{owner}, parsedFallback(t, "two", "/item/", false), ""},
		{"theme rows are ignored", []Row{{Kind: KindTheme, Name: "skin", Manifest: owner.Manifest}}, parsedFallback(t, "two", "/item/", true), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := pageFallbackConflict(tc.rows, tc.pack)
			if tc.taken == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, ErrPageFallbackTaken) || !strings.Contains(err.Error(), `"`+tc.taken+`"`) || !strings.Contains(err.Error(), `"/item/"`) {
				t.Fatalf("err = %v, want ErrPageFallbackTaken naming /item/ and %q", err, tc.taken)
			}
		})
	}
}

func TestOtherFallbackPrefixes(t *testing.T) {
	rows := []Row{
		fallbackRow(t, "one", "/item/", true, true, StateInstalled),
		fallbackRow(t, "off", "/off/", true, false, StateInstalled),
		fallbackRow(t, "gone", "/gone/", true, true, StateUninstalling),
		fallbackRow(t, "plain", "/plain/", false, true, StateInstalled),
		fallbackRow(t, "me", "/me/", true, true, StateInstalled),
	}
	got := otherFallbackPrefixes(rows, "me")
	if len(got) != 1 || got["/item/"] != "one" {
		t.Fatalf("otherFallbackPrefixes = %v, want only /item/ -> one", got)
	}
}

func TestInstallPageFallbackManifest(t *testing.T) {
	// A manifest whose sdk range admits 0.31 is refused at parse.
	_, err := PackFiles(fallbackPack("fb", "^0.31", "/item/", true), nil)
	if err == nil || !strings.Contains(err.Error(), `"^0.32"`) {
		t.Fatalf("0.31 range: err = %v, want a refusal naming ^0.32", err)
	}
	// The flag without a prefix is refused.
	files := widgetPack("fb", map[string][4]string{"banner": {wSchema, wHTML, "", ""}})
	files[PluginManifest] = []byte(`{"name":"fb","version":"1.0.0","sdk":"^0.32","permissions":["builder.island"],"page_path_fallback":true}`)
	if _, err := PackFiles(files, nil); err == nil || !strings.Contains(err.Error(), "page_path_prefixes") {
		t.Fatalf("no prefixes: err = %v, want a refusal naming page_path_prefixes", err)
	}
	// A valid one reaches install (the Manager has no store: only the parse path is exercised).
	raw, err := PackFiles(fallbackPack("fb", "^0.32", "/item/", true), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Options: Options{AllowDev: true}}
	if _, err := m.Install(context.Background(), raw, InstallRequest{Source: SourceDev}); err != nil && strings.Contains(err.Error(), "page_path") {
		t.Fatalf("valid fallback refused: %v", err)
	}
}
