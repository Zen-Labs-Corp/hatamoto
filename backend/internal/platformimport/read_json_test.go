package platformimport

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

func readFixtureJSON(t *testing.T) *Export {
	t.Helper()
	data, err := os.ReadFile("testdata/json/export.json")
	if err != nil {
		t.Fatal(err)
	}
	red, err := os.ReadFile("testdata/json/redirects.json")
	if err != nil {
		t.Fatal(err)
	}
	exp, err := readJSON(data, red, "export.json")
	if err != nil {
		t.Fatal(err)
	}
	return exp
}

func TestJSONReader(t *testing.T) {
	exp := readFixtureJSON(t)
	if exp.Source != SourceGhost || exp.SiteURL != "https://blog.example.test" || exp.Ref != exp.SiteURL || exp.Title != "Field Notes" {
		t.Fatalf("export head = %+v", exp)
	}
	if len(exp.Posts) != 6 || len(exp.Authors) != 2 || len(exp.Tags) != 2 || exp.NeedsAuthor {
		t.Fatalf("counts: posts %d authors %d tags %d", len(exp.Posts), len(exp.Authors), len(exp.Tags))
	}
	byID := map[string]Post{}
	for _, p := range exp.Posts {
		byID[p.ID] = p
	}
	if p := byID["p1"]; p.Access.Level != "public" || p.Status != StatusPublished || p.Kind != KindPost ||
		p.Excerpt != "Measuring twice saves a cut." || p.FeatureImage != "https://blog.example.test/content/images/a.png" ||
		!strings.Contains(p.HTML, `src="https://blog.example.test/content/images/inline.png"`) ||
		strings.Join(p.OldPaths, ",") != "/why-we-measure-twice" {
		t.Errorf("p1 = %+v", p)
	}
	if byID["p2"].Access.Level != "members" || byID["p3"].Access.Level != "paid" || byID["p3"].Status != StatusPublished {
		t.Errorf("access: %+v %+v", byID["p2"], byID["p3"])
	}
	if a := byID["p4"].Access; a.Level != "tiers" || strings.Join(a.Tiers, ",") != "Inner Circle" {
		t.Errorf("tiers = %+v", a)
	}
	if p := byID["p5"]; p.Status != StatusDraft || len(p.OldPaths) != 0 || !p.PublishedAt.IsZero() {
		t.Errorf("draft = %+v", p)
	}
	if p := byID["p6"]; p.Kind != KindPage || p.Status != StatusPublished {
		t.Errorf("page = %+v", p)
	}
	// authors and tags keep sort_order, the internal tag is skipped
	if got := strings.Join(byID["p1"].AuthorIDs, ","); got != "u1,u2" {
		t.Errorf("authors = %s", got)
	}
	if got := strings.Join(byID["p1"].TagIDs, ","); got != "t1,t2" {
		t.Errorf("tags = %s", got)
	}
	if exp.Authors[0].Avatar != "https://blog.example.test/content/images/mara.png" || exp.Authors[0].Bio == "" || exp.Authors[0].OldPath != "/author/mara" {
		t.Errorf("author = %+v", exp.Authors[0])
	}
	if exp.Tags[0].OldPath != "/tag/field-notes" {
		t.Errorf("tag = %+v", exp.Tags[0])
	}
	if len(exp.Redirects) != 2 || exp.Redirects[0] != (Redirect{"/old-field-report", "/paid-field-report"}) || exp.Redirects[1] != (Redirect{"/notebook", "/about"}) {
		t.Errorf("redirects = %+v", exp.Redirects)
	}
	skipped := map[string]int{}
	for _, s := range exp.NotImported {
		skipped[s.What] = s.Count
	}
	if skipped["redirect pattern"] != 1 {
		t.Errorf("not imported = %+v", exp.NotImported)
	}
	if len(exp.Warnings) != 0 {
		t.Errorf("warnings = %v", exp.Warnings)
	}
}

func TestJSONReaderNeverStoresEmail(t *testing.T) {
	raw, _ := os.ReadFile("testdata/json/export.json")
	if !strings.Contains(string(raw), "mara@example.test") {
		t.Fatal("fixture lost its email field")
	}
	if got := fmtExport(readFixtureJSON(t)); strings.Contains(got, "mara@") || strings.Contains(got, "tomas@") {
		t.Fatal("an email address reached the export")
	}
}

func TestJSONReaderEdgeCases(t *testing.T) {
	if _, err := readJSON([]byte(`{"a":1}`), nil, "x.json"); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("not an export: %v", err)
	}
	// numeric ids, tiers without a tier name, no HTML, no site url
	exp, err := readJSON([]byte(`{"db":[{"data":{"posts":[
		{"id":7,"title":"No body","slug":"no-body","type":"post","status":"published","visibility":"tiers","html":"","published_at":"2025-01-01T00:00:00.000Z"}
	],"settings":[{"key":"title","value":"Plain Site"}]}}]}`), nil, "x.json")
	if err != nil {
		t.Fatal(err)
	}
	p := exp.Posts[0]
	if p.ID != "7" || p.Status != StatusDraft || p.Access.Level != "paid" || exp.Ref != "plain-site" || !exp.NeedsAuthor || len(exp.Warnings) != 2 {
		t.Fatalf("post = %+v, ref %q, warnings %v", p, exp.Ref, exp.Warnings)
	}
	exp, err = readJSON([]byte(`{"db":[{"data":{"posts":[]}}]}`), []byte(`[{"from":"/a","to":"https://other.example.test/x"},{"from":"/b/?$","to":"/c"}]`), "x.json")
	if err != nil {
		t.Fatal(err)
	}
	if exp.Ref != "export" || len(exp.Redirects) != 1 || exp.Redirects[0] != (Redirect{"/b", "/c"}) {
		t.Fatalf("export = %+v", exp)
	}
}

func TestJSONRedirectLiterals(t *testing.T) {
	for in, want := range map[string]string{"/a/": "/a", "^/a$": "/a", "^/a/?$": "/a", "/a/b": "/a/b"} {
		if got, ok := literalFrom(in); !ok || got != want {
			t.Errorf("literalFrom(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"^/a/(.*)$", "/a.*", "/a|b", "", "a"} {
		if _, ok := literalFrom(in); ok {
			t.Errorf("literalFrom(%q) accepted", in)
		}
	}
}

func TestRedirectsRejectUnsafeTargets(t *testing.T) {
	for _, to := range []string{`/\x`, `https://blog.example.test//evil/x`, `/%5Cevil`, `//evil.example/x`} {
		exp := &Export{SiteURL: "https://blog.example.test"}
		if err := readRedirects(exp, []byte(`[{"from":"/old","to":`+strconvQuote(to)+`}]`)); err != nil {
			t.Fatal(err)
		}
		if len(exp.Redirects) != 0 {
			t.Errorf("target %q accepted: %+v", to, exp.Redirects)
		}
		if len(exp.NotImported) != 1 || exp.NotImported[0].What != "redirect to another site" {
			t.Errorf("target %q not counted as another site: %+v", to, exp.NotImported)
		}
	}
	exp := &Export{SiteURL: "https://blog.example.test"}
	if err := readRedirects(exp, []byte(`[{"from":"/old","to":"/new"}]`)); err != nil || len(exp.Redirects) != 1 {
		t.Errorf("safe target dropped: %v %+v", err, exp.Redirects)
	}
}

func strconvQuote(s string) string { return strconv.Quote(s) }

func TestJSONUnknownVisibilityIsPaid(t *testing.T) {
	for vis, want := range map[string]string{"": "public", "public": "public", "filter": "paid", "Members-Only": "paid"} {
		exp := &Export{}
		p := jsonToPost(exp, jsonPost{ID: "1", Title: "T", Slug: "t", HTML: "<p>x</p>", Status: "published", PublishedAt: "2025-01-01T00:00:00Z", Visibility: vis},
			func(s string) string { return s }, nil, nil, nil, nil, nil, nil)
		if p.Access.Level != want {
			t.Errorf("visibility %q -> %q, want %q", vis, p.Access.Level, want)
		}
		if warned := len(exp.Warnings) > 0; warned != (want == "paid") {
			t.Errorf("visibility %q: warnings %v", vis, exp.Warnings)
		}
	}
}
