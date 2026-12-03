package packages

import (
	"regexp"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/config"
)

func TestClassify(t *testing.T) {
	pub, err := ParsePublicKey(config.FirstPartyKey)
	if err != nil {
		t.Fatal(err)
	}
	cfgKey := KeyID(pub)
	tests := []struct {
		name, plugin, key string
		want              Origin
	}{
		{"searchconsole old key", "searchconsole", "a592a1276b3947b1", OriginFirstParty},
		{"searchconsole new key", "searchconsole", "adea8e00f5ac74ca", OriginFirstParty},
		{"searchconsole config key", "searchconsole", cfgKey, OriginFirstParty},
		{"monorepo plugin with an island", "event-calendar", "adea8e00f5ac74ca", OriginFirstParty},
		{"monorepo plugin with site scripts", "popups", "adea8e00f5ac74ca", OriginFirstParty},
		{"folded-in tracking name stays community", "gtm", "adea8e00f5ac74ca", OriginCommunity},
		{"gtm was folded into core and is community now", "gtm", "adea8e00f5ac74ca", OriginCommunity},
		{"google-analytics was folded into core and is community now", "google-analytics", cfgKey, OriginCommunity},
		{"off-list name is community", "fancy-widgets", "adea8e00f5ac74ca", OriginCommunity},
		{"off-list name config key", "fancy-widgets", cfgKey, OriginCommunity},
		{"unsigned list name", "searchconsole", "", OriginSelfBuilt},
		{"unsigned other name", "fancy-widgets", "", OriginSelfBuilt},
		{"other trusted key", "searchconsole", "0123456789abcdef", OriginSelfBuilt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(tt.plugin, tt.key); got != tt.want {
				t.Fatalf("Classify(%q,%q) = %v, want %v", tt.plugin, tt.key, got, tt.want)
			}
			if got := ClassifyRow(Row{Name: tt.plugin, SignerKeyID: tt.key}); got != tt.want {
				t.Fatalf("ClassifyRow = %v, want %v", got, tt.want)
			}
		})
	}
}

// The list file is the monorepo's plugins: clean names, no duplicates, and
// never a name core reserves for itself.
func TestFirstPartyPluginList(t *testing.T) {
	if len(FirstPartyPlugins) < 2 || !slices.Contains(FirstPartyPlugins, "searchconsole") {
		t.Fatalf("list: %v", FirstPartyPlugins)
	}
	seen := map[string]bool{}
	for _, n := range FirstPartyPlugins {
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`).MatchString(n) || seen[n] {
			t.Errorf("bad or duplicate name %q", n)
		}
		seen[n] = true
		switch n {
		case "webhooks", "hello", "gtm", "google-analytics":
			t.Errorf("%s is reserved for core and must not be listed", n)
		}
	}
	if got := parseNameList("# c\n\n a \nb\n"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("parseNameList: %v", got)
	}
}
