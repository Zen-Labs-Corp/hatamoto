package packages

import (
	"strings"
	"testing"
)

func TestParseThemeCSPHosts(t *testing.T) {
	p, err := themePackage(t, `{"name":"kumo","version":"1.0.0","csp":{"fontHosts":["fonts.gstatic.com"],"styleHosts":["https://fonts.googleapis.com"]}}`, nil)
	if err != nil || p.CSPErr != nil {
		t.Fatalf("valid lists: %v / %v", err, p.CSPErr)
	}
	m, err := p.ThemeMeta()
	if err != nil || len(m.CSP) == 0 {
		t.Fatalf("ThemeMeta().CSP = %q, %v", m.CSP, err)
	}

	for name, c := range map[string]struct{ csp, want string }{
		"font scheme": {`{"fontHosts":["http://x.example.com"]}`, "csp.fontHosts"},
		"style path":  {`{"styleHosts":["x.example.com/a"]}`, "csp.styleHosts"},
		"non-string":  {`{"fontHosts":[1]}`, "csp.fontHosts"},
		"not a list":  {`{"styleHosts":"x"}`, "csp.styleHosts"},
		"wildcard":    {`{"fontHosts":["*.example.com"]}`, "csp.fontHosts"},
	} {
		p, err := themePackage(t, `{"name":"kumo","version":"1.0.0","csp":`+c.csp+`}`, nil)
		if err != nil {
			t.Fatalf("%s: Parse refused: %v", name, err)
		}
		if p.CSPErr == nil || !strings.Contains(p.CSPErr.Error(), c.want) {
			t.Errorf("%s: CSPErr = %v, want it to contain %q", name, p.CSPErr, c.want)
		}
	}

	p, err = themePackage(t, `{"name":"kumo","version":"1.0.0","csp":{"strictScripts":true}}`, nil)
	if err != nil || p.CSPErr != nil {
		t.Errorf("strictScripts only: %v / %v", err, p.CSPErr)
	}
}
