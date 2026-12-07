package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlatformImportPath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path, source, rest string
		ok                 bool
	}{
		{"/admin/settings/import/platforms", "", "", true},
		{"/admin/settings/import/platforms/x", "", "x", false},
		{"/admin/settings/import/feed", "feed", "", true},
		{"/admin/settings/import/ghost/abc/start", "ghost", "/abc/start", true},
		{"/admin/settings/import/substack/abc/report.json", "substack", "/abc/report.json", true},
		{"/admin/settings/import/nope/abc", "", "", false},
		{"/admin/settings/import/wordpress/abc", "", "", false},
		{"/admin/settings/import", "", "", false},
		{"/other/settings/import/feed", "", "", false},
	} {
		source, rest, ok := platformImportPath(c.path, "/admin")
		if ok != c.ok || (ok && (source != c.source || rest != c.rest)) {
			t.Errorf("platformImportPath(%q) = %q, %q, %v", c.path, source, rest, ok)
		}
	}
}

func TestPlatformImportBodyLimits(t *testing.T) {
	t.Parallel()
	h := limitImportBody("/admin")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, c := range []struct {
		path string
		size int64
		want int
	}{
		{"/admin/settings/import/platforms", 300 << 20, http.StatusRequestEntityTooLarge},
		{"/admin/settings/import/platforms", 100 << 20, http.StatusNoContent},
		{"/admin/settings/import/feed/x/resume", 100 << 20, http.StatusNoContent},
		{"/admin/settings/import/feed/x/start", 1 << 20, http.StatusRequestEntityTooLarge},
		{"/admin/settings/import/feed/x/cancel", 1 << 10, http.StatusNoContent},
	} {
		req := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader("x"))
		req.ContentLength = c.size
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("POST %s declared %d bytes = %d, want %d", c.path, c.size, rec.Code, c.want)
		}
	}
}
