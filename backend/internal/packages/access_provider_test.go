package packages

import (
	"errors"
	"strings"
	"testing"
)

// providerPack is a plugin package that is, or is not, an access provider.
func providerPack(name, version string, provider bool) map[string][]byte {
	flag := ""
	if provider {
		flag = `,"access_provider":true`
	}
	// A widget keeps the package a valid plugin without a wasm module.
	files := widgetPack(name, map[string][4]string{"banner": {wSchema, wHTML, "", ""}})
	files[PluginManifest] = []byte(`{"name":"` + name + `","version":"` + version + `","sdk":"^0.31","permissions":["builder.island"]` + flag + `}`)
	return files
}

func parsedProvider(t *testing.T, name string, provider bool) *Package {
	t.Helper()
	raw, err := PackFiles(providerPack(name, "1.0.0", provider), nil)
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, raw)
}

func providerRow(t *testing.T, name string, provider bool, enabled bool, state string) Row {
	t.Helper()
	p := parsedProvider(t, name, provider)
	return Row{Kind: KindPlugin, Name: name, Manifest: p.Manifest, Enabled: enabled, State: state}
}

func TestAccessProviderConflict(t *testing.T) {
	rows := []Row{
		providerRow(t, "one", true, true, StateInstalled),
		providerRow(t, "plain", false, true, StateInstalled),
	}
	cases := []struct {
		name  string
		rows  []Row
		pack  *Package
		taken string
	}{
		{"second provider", rows, parsedProvider(t, "two", true), "one"},
		{"disabled provider counts", []Row{providerRow(t, "off", true, false, StateInstalled)}, parsedProvider(t, "two", true), "off"},
		{"same plugin updating", rows, parsedProvider(t, "one", true), ""},
		{"uninstalling provider is ignored", []Row{providerRow(t, "gone", true, true, StateUninstalling)}, parsedProvider(t, "two", true), ""},
		{"theme rows are ignored", []Row{{Kind: KindTheme, Name: "skin", Manifest: []byte(`{"access_provider":true}`)}}, parsedProvider(t, "two", true), ""},
		{"not a provider", rows, parsedProvider(t, "two", false), ""},
		{"no provider yet", []Row{providerRow(t, "plain", false, true, StateInstalled)}, parsedProvider(t, "two", true), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := accessProviderConflict(tc.rows, tc.pack)
			if tc.taken == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, ErrAccessProviderTaken) || !strings.Contains(err.Error(), `"`+tc.taken+`"`) {
				t.Fatalf("err = %v, want ErrAccessProviderTaken naming %q", err, tc.taken)
			}
		})
	}
}
