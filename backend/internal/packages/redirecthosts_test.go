package packages

import (
	"slices"
	"strings"
	"testing"
)

// hostsPack is a plugin package declaring the given hosts in both
// allowed_hosts and redirect_hosts.
func hostsPack(name, version string, hosts ...string) map[string][]byte {
	list := `"` + strings.Join(hosts, `","`) + `"`
	if len(hosts) == 0 {
		list = ""
	}
	files := widgetPack(name, map[string][4]string{"banner": {wSchema, wHTML, "", ""}})
	files[PluginManifest] = []byte(`{"name":"` + name + `","version":"` + version + `","sdk":"^0.32","permissions":["builder.island"],"allowed_hosts":[` + list + `],"redirect_hosts":[` + list + `]}`)
	return files
}

// An update that adds a redirect host is widened access, even when the host
// was already in allowed_hosts; the same hosts are not.
func TestNewRedirectHosts(t *testing.T) {
	both := []string{"checkout.example.com", "pay.example.com"}
	p := parse(t, mustPackPaths(t, hostsPack("payer", "1.1.0", both...)))
	tests := []struct {
		name string
		old  string
		want []string
	}{
		{"none installed", `{"name":"payer","version":"1.0.0","sdk":"^0.22"}`, both},
		{"one installed", `{"name":"payer","redirect_hosts":["checkout.example.com"]}`, []string{"pay.example.com"}},
		{"allowed only", `{"name":"payer","allowed_hosts":["checkout.example.com","pay.example.com"]}`, both},
		{"superset", `{"name":"payer","redirect_hosts":["pay.example.com","checkout.example.com","x.example.com"]}`, nil},
		{"undecodable", `{`, both},
	}
	for _, tc := range tests {
		if got := newRedirectHosts([]byte(tc.old), p); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
