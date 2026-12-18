package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// redirectionItem is one rule as the Redirection plugin's REST API serves it.
func redirectionItem(id int, src, target string, enabled bool, group int) string {
	return fmt.Sprintf(`{"id":%d,"url":%q,"match_url":%q,"match_data":{"source":{"flag_regex":false}},"action_code":301,"action_type":"url","action_data":{"url":%q},"match_type":"url","regex":false,"group_id":%d,"enabled":%t}`,
		id, src, strings.TrimSuffix(src, "/"), target, group, enabled)
}

// redirectionSite serves n rules over /redirection/v1/redirect in pages of
// per_page (from 0), and two groups, the second switched off.
func redirectionSite(t *testing.T, n int, hits *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.URL.Path+"?"+r.URL.RawQuery)
		if u, p, _ := r.BasicAuth(); u != "admin" || p != "app pass" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"code":"rest_forbidden","data":{"status":401}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/wp-json/redirection/v1/redirect":
			per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			var items []string
			for i := page * per; i < n && i < (page+1)*per; i++ {
				group := 1
				if i == 1 {
					group = 2
				}
				items = append(items, redirectionItem(i+1, fmt.Sprintf("/old-%d/", i), fmt.Sprintf("/new-%d/", i), i != 2, group))
			}
			fmt.Fprintf(w, `{"items":[%s],"total":%d}`, strings.Join(items, ","), n)
		case "/wp-json/redirection/v1/group":
			fmt.Fprint(w, `{"items":[{"id":1,"name":"Redirections","enabled":true},{"id":2,"name":"Old","enabled":false}],"total":2}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func redirectionSource(t *testing.T, url string) *RESTSource {
	t.Helper()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: url, User: "admin", AppPassword: "app pass", AllowPrivate: true, RatePerSec: 10000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// The rules are read page by page with the application password, a rule that
// is off or in a group that is off stays off, and the origin says where they
// came from.
func TestLoadRedirectionReadsEveryPage(t *testing.T) {
	var hits []string
	srv := redirectionSite(t, 250, &hits)
	d := &Dump{}
	redirectionSource(t, srv.URL).loadRedirection(context.Background(), d)
	f := d.SiteRedirects
	if f == nil {
		t.Fatalf("no rules read; warnings %v", d.Warnings)
	}
	if len(f.Rules) != 250 || f.Origin != OriginRedirectionSite {
		t.Fatalf("rules = %d, origin %q", len(f.Rules), f.Origin)
	}
	pages := 0
	for _, h := range hits {
		if strings.HasPrefix(h, "/wp-json/redirection/v1/redirect?") {
			pages++
		}
	}
	if pages != 2 {
		t.Errorf("read %d pages, want 2: %v", pages, hits)
	}
	if !f.Rules[0].Enabled || f.Rules[1].Enabled || f.Rules[2].Enabled {
		t.Errorf("enabled = %v %v %v, want true false false", f.Rules[0].Enabled, f.Rules[1].Enabled, f.Rules[2].Enabled)
	}
	if f.Rules[0].Source != "/old-0/" || f.Rules[0].Target != "/new-0/" || f.Rules[0].Code != 301 {
		t.Errorf("rule 0 = %+v", f.Rules[0])
	}
}

// A refused read is a warning that names the export file, never a failed scan.
func TestLoadRedirectionRefusedIsAWarning(t *testing.T) {
	var hits []string
	srv := redirectionSite(t, 2, &hits)
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, User: "editor", AppPassword: "x", AllowPrivate: true, RatePerSec: 10000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d := &Dump{}
	src.loadRedirection(context.Background(), d)
	if d.SiteRedirects != nil || len(d.Warnings) != 1 || !strings.Contains(d.Warnings[0], "export file on the Options step") {
		t.Fatalf("rules %v, warnings %v", d.SiteRedirects, d.Warnings)
	}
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

// The scan names the plugin instead of listing it as not imported.
func TestScanReportsRedirection(t *testing.T) {
	d := &Dump{Site: Site{URL: "https://old.example"}, Detect: Detection{Namespaces: []string{"wp/v2", "redirection/v1"}}}
	r := Scan(d, "rest")
	if !strings.Contains(r.Redirection, "export file") || hasString(r.UnsupportedPlugins, "redirection/v1") {
		t.Fatalf("without rules: %q, unsupported %v", r.Redirection, r.UnsupportedPlugins)
	}
	d.SiteRedirects = RedirectsFromRedirectionREST([]any{
		map[string]any{"url": "/a/", "action_type": "url", "action_code": 301.0, "action_data": map[string]any{"url": "/b/"}, "match_type": "url", "enabled": true},
		map[string]any{"url": "^/re/(.*)", "regex": true, "action_type": "url", "action_code": 301.0, "action_data": map[string]any{"url": "/x/"}, "match_type": "url"},
	}, nil)
	r = Scan(d, "rest")
	if r.Redirection != "1 rule read with the app password; it is imported as redirects (1 cannot be, the report lists them)" {
		t.Fatalf("with rules: %q", r.Redirection)
	}
	if !strings.Contains(r.Summary(), "Redirection: 1 rule read") {
		t.Errorf("text report lacks the Redirection line:\n%s", r.Summary())
	}
	if (&Report{}).Redirection != "" || Scan(&Dump{Site: Site{URL: "https://old.example"}}, "rest").Redirection != "" {
		t.Error("Redirection line for a site without the plugin")
	}
}

// The site's rules are used when the run has no file; a file replaces them.
func TestRunnerUsesSiteRedirectsUnlessAFileIsGiven(t *testing.T) {
	site := &RedirectsFile{Origin: OriginRedirectionSite}
	file := &RedirectsFile{Origin: OriginRedirection}
	dump := &Dump{Site: Site{URL: "https://old.example"}, SiteRedirects: site}
	r, err := NewRunner(&Deps{}, nil, dump, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.opts.RedirectsFile != site {
		t.Error("site rules not used without a file")
	}
	r, err = NewRunner(&Deps{}, nil, dump, Options{RedirectsFile: file})
	if err != nil {
		t.Fatal(err)
	}
	if r.opts.RedirectsFile != file {
		t.Error("the file did not replace the site rules")
	}
}
