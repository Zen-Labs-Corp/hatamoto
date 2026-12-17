package wpimport

import (
	"fmt"
	"strings"
	"testing"
)

// redirectionItem is one rule as the Redirection plugin's REST API serves it.
func redirectionItem(id int, src, target string, enabled bool, group int) string {
	return fmt.Sprintf(`{"id":%d,"url":%q,"match_url":%q,"match_data":{"source":{"flag_regex":false}},"action_code":301,"action_type":"url","action_data":{"url":%q},"match_type":"url","regex":false,"group_id":%d,"enabled":%t}`,
		id, src, strings.TrimSuffix(src, "/"), target, group, enabled)
}

// Redirection 5.x exports carry "enabled" where older ones had "status"; a
// rule switched off in the plugin must not come back as a live redirect.
func TestParseRedirectsFileReadsEnabledFalse(t *testing.T) {
	file := `{"plugin":{"version":"5.10.1"},"redirects":[` +
		redirectionItem(1, "/on/", "/a/", true, 1) + "," + redirectionItem(2, "/off/", "/b/", false, 1) + `]}`
	f, err := ParseRedirectsFile(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rules) != 2 || !f.Rules[0].Enabled || f.Rules[1].Enabled {
		t.Fatalf("rules = %+v", f.Rules)
	}
}
