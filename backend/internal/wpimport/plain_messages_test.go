package wpimport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A staging host puts its own password in front of the whole site. The scan
// blamed a security plugin and advised an export file, whose pictures the same
// password then refuses.
func TestScanOfASiteBehindAServerPasswordSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Staging"`)
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<html><head><title>401 Authorization Required</title></head><body></body></html>"))
	}))
	defer srv.Close()
	for name, got := range map[string]string{"signed in": scanErr(t, srv, "admin", "app pass"), "visitor": scanErr(t, srv, "", "")} {
		if !strings.Contains(got, "password in front of the whole site") || !strings.Contains(got, "Switch it off while you import") {
			t.Errorf("%s: %s", name, got)
		}
		if strings.Contains(got, "security plugin") || strings.Contains(got, "import an export file instead") || strings.Contains(got, "<html") {
			t.Errorf("%s: wrong advice: %s", name, got)
		}
	}
}

func TestScanListsProtectedAndPrivatePagesForReview(t *testing.T) {
	d := &Dump{Items: []Item{
		{ID: "1", Type: "page", Status: wpPublish, Title: "Open", Content: "<p>a</p>"},
		{ID: "2", Type: "page", Status: wpPublish, Title: "Price list", Protected: true, Content: "<p>a</p>"},
		{ID: "3", Type: "page", Status: wpPrivate, Title: "Staff", Content: "<p>a</p>"},
	}}
	got := map[string]string{}
	rep := Scan(d, "")
	for _, n := range rep.LowFidelity {
		got[n.Title] = n.Reason
	}
	if len(got) != 2 || !strings.Contains(got["Price list"], "had a password in WordPress") || !strings.Contains(got["Staff"], "was private in WordPress") {
		t.Errorf("pages to review: %v", got)
	}
	if text := rep.Summary(); strings.Count(text, `"Price list"`) != 1 {
		t.Errorf("the command line lists the page more than once:\n%s", text)
	}
}

func TestExportFileSaysCategorySEOIsMissing(t *testing.T) {
	cat := []Term{{Taxonomy: "category", Slug: "news", Name: "News"}}
	seo := []Item{{ID: "1", Type: "post", Status: wpPublish, Meta: map[string]string{"_yoast_wpseo_title": "x"}}}
	for name, c := range map[string]struct {
		d    *Dump
		want bool
	}{
		"plugin and categories": {&Dump{RawBodies: true, Terms: cat, Items: seo}, true},
		"no SEO plugin":         {&Dump{RawBodies: true, Terms: cat, Items: []Item{{ID: "1", Type: "post"}}}, false},
		"no categories":         {&Dump{RawBodies: true, Items: seo}, false},
	} {
		detectFromMeta(c.d)
		if got := strings.Contains(strings.Join(c.d.Warnings, "\n"), "search titles, descriptions and noindex settings of categories and tags"); got != c.want {
			t.Errorf("%s: said %v, want %v: %v", name, got, c.want, c.d.Warnings)
		}
	}
}

func TestSEOTokensThatDifferAreOneLineEach(t *testing.T) {
	f := &SEOFile{Plugin: "yoast", Values: map[string]any{"title-post": "%%title%% %%page%%", "title-page": "%%title%% %%page%%"}}
	p := buildSEOPlan(f, nil, func(s string) (string, bool) { return s, true }, "yoast")
	if len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "%%page%%") || strings.Contains(p.Notes[0], "approximated") ||
		!strings.Contains(p.Notes[0], "post") || !strings.Contains(p.Notes[0], "page") {
		t.Errorf("notes %q", p.Notes)
	}
}
