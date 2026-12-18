package wpimport

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// The "Export to .htaccess" file of Rank Math's Redirections screen, in the
// shape Rank Math 1.0.285 writes it (includes/modules/redirections/class-export.php).
func TestParseRedirectsRankMathHtaccess(t *testing.T) {
	data, err := os.ReadFile("testdata/redirects/rankmath-apache.htaccess")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseRedirectsFile(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if f.Origin != OriginApache || len(f.Rules) != 2 || len(f.Skipped) != 0 {
		t.Fatalf("file = %+v", f)
	}
	want := []RedirectRule{
		{Source: "/spring-mowing-tips", Target: "https://old.example/start-mowing-spring/", Code: 301, Enabled: true, Origin: OriginApache},
		{Source: "/old-lawn-care", Target: "https://old.example/services/lawn-mowing/", Code: 301, Enabled: true, Origin: OriginApache},
	}
	for i, w := range want {
		if f.Rules[i] != w {
			t.Errorf("rule %d = %+v, want %+v", i, f.Rules[i], w)
		}
	}
}

// Only plain paths become rules; every other line is skipped with its reason.
func TestParseRedirectsHtaccessShapes(t *testing.T) {
	in := `RewriteEngine On
RewriteBase /
RewriteRule ^old\.html$ /new/ [R=301,L]
RewriteRule ^promo [R=302,L]
RewriteRule ^promo2 /sale/ [R=302,L]
RewriteRule ^(.*)winter(.*)$ /seasons/ [R=301,L]
RewriteRule ^blog/([0-9]+)/?$ /posts/$1 [R=301,L]
RewriteRule ^gone-page/?$ - [G]
RewriteCond %{QUERY_STRING} ^p=12$
RewriteRule ^index\.php$ /about/ [R=301,L]
RewriteCond %{HTTP_HOST} ^old\.example$
RewriteRule ^host-only/?$ /x/ [R=301,L]
RewriteRule ^internal/?$ /index.php [L]
Redirect 301 /contact-us /contact/
Redirect permanent /team https://new.example/people/
Redirect /temp-page /later/
Redirect gone /retired
RedirectMatch 301 ^/shop/(.*)$ /store/$1
# RewriteRule ^commented/?$ /x/ [R=301,L]
`
	f, err := ParseRedirectsFile(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range f.Rules {
		got[r.Source] = r.Target + " " + map[int]string{301: "301", 302: "302"}[r.Code]
	}
	wantRules := map[string]string{"/old.html": "/new/ 301", "/contact-us": "/contact/ 301", "/team": "https://new.example/people/ 301", "/temp-page": "/later/ 302"}
	for k, v := range wantRules {
		if got[k] != v {
			t.Errorf("rule %s = %q, want %q (all %v)", k, got[k], v, got)
		}
	}
	if len(f.Rules) != len(wantRules) {
		t.Errorf("rules = %+v", f.Rules)
	}
	reasons := map[string]int{}
	for _, s := range f.Skipped {
		reasons[s.Reason]++
	}
	for reason, n := range map[string]int{SkipUnknownShape: 1, "start match": 1, "contains match": 1, SkipRegex: 2, "410 action": 2, SkipQuery: 1, "conditional match": 1, "rewrite action": 1} {
		if reasons[reason] != n {
			t.Errorf("skipped %q = %d, want %d (all %v)", reason, reasons[reason], n, f.Skipped)
		}
	}
}

func TestParseRedirectsHtaccessWithoutRedirects(t *testing.T) {
	for _, in := range []string{"RewriteEngine On\nOptions -Indexes\n", "<IfModule mod_rewrite.c>\n</IfModule>\n"} {
		if _, err := ParseRedirectsFile(strings.NewReader(in)); !errors.Is(err, ErrRedirectsFileFormat) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

// A Rank Math settings export carries the Redirections module's rules.
func TestSEOFileRankMathCarriesRedirections(t *testing.T) {
	in := `{"titles":{"title_separator":"-"},"modules":["redirections"],"redirections":[
	{"id":"1","sources":"a:1:{i:0;a:3:{s:6:\"ignore\";s:0:\"\";s:7:\"pattern\";s:13:\"old-lawn-care\";s:10:\"comparison\";s:5:\"exact\";}}","url_to":"https://old.example/services/lawn-mowing/","header_code":"301","status":"active"},
	{"id":"2","sources":[{"pattern":"spring-tips","comparison":"exact","ignore":""}],"url_to":"https://old.example/start-mowing-spring/","header_code":"301","status":"inactive"}]}`
	f, err := ParseSEOFile(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if f.Redirects == nil || f.Redirects.Origin != OriginRankMathSettings || len(f.Redirects.Rules) != 2 {
		t.Fatalf("redirects = %+v", f.Redirects)
	}
	if r := f.Redirects.Rules[0]; r.Source != "/old-lawn-care" || r.Code != 301 || !r.Enabled {
		t.Errorf("rule 0 = %+v", r)
	}
	if f.Redirects.Rules[1].Enabled {
		t.Error("an inactive Rank Math rule came across switched on")
	}
	if f, _ := ParseSEOFile(strings.NewReader(`{"modules":[],"titles":{"title_separator":"-"},"redirections":[]}`)); f == nil || f.Redirects != nil {
		t.Errorf("no redirections: %+v", f)
	}
}

// The settings file's redirections are used when the run has no redirects
// file and the old site gave no Redirection rules; when it did, they are set
// aside with a warning.
func TestRunnerUsesSettingsFileRedirections(t *testing.T) {
	inFile := &RedirectsFile{Origin: OriginRankMathSettings, Rules: []RedirectRule{{Source: "/a", Target: "/b", Code: 301}}}
	seo := &SEOFile{Plugin: "rankmath", Redirects: inFile}
	dump := &Dump{Site: Site{URL: "https://old.example"}}
	r, err := NewRunner(&Deps{}, nil, dump, Options{SEOFile: seo})
	if err != nil {
		t.Fatal(err)
	}
	if r.opts.RedirectsFile != inFile || len(r.res.Warnings) != 0 {
		t.Errorf("settings file rules not used: %+v %v", r.opts.RedirectsFile, r.res.Warnings)
	}
	own := &RedirectsFile{Origin: OriginRedirection}
	if r, _ = NewRunner(&Deps{}, nil, dump, Options{SEOFile: seo, RedirectsFile: own}); r.opts.RedirectsFile != own {
		t.Error("the redirects file did not win")
	}
	site := &RedirectsFile{Origin: OriginRedirectionSite}
	dump.SiteRedirects = site
	r, _ = NewRunner(&Deps{}, nil, dump, Options{SEOFile: seo})
	if r.opts.RedirectsFile != site || len(r.res.Warnings) != 1 || !strings.Contains(r.res.Warnings[0], "The 1 redirections in the Rank Math settings file were not imported") {
		t.Errorf("site rules with settings rules: %+v %v", r.opts.RedirectsFile, r.res.Warnings)
	}
}
