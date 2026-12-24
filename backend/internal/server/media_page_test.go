package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/s3/s3test"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/urlpattern"
)

const mediaPageID = "2e0b8f2a-0903-4817-a21f-ed8a69a1e6f3"

// mediaPageRig mounts the real media handler next to the page routes. The page
// fixture answers every page address with "Media page".
func mediaPageRig(t *testing.T, s *Server) (*renderFixture, http.Handler) {
	t.Helper()
	f := newRenderFixture(t)
	f.next = okPage("Media page")
	mux := http.NewServeMux()
	r := httpx.NewGroup(mux, "")
	mountOpsRoutes(r, stub("health"), stub("ready"), s.handleServeMedia)
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"), fonts: stub("fonts"), preview: stub("preview"),
		subSitemap: stub("sub"), llms: stub("llms"), llmsFull: stub("llmsFull"), feed: stub("feed"), xsl: stub("xsl"), formPost: stub("form"),
		mediaPage: &s.mediaPage,
	})
	return f, mux
}

// A page called Media, and the pages under it, open; uploads keep working.
func TestPagesUnderMedia(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{mediaPageID + "/a.png": gatedPNG, "press": "a file without extension", "p.png": gatedPNG, "folder/b.png": gatedPNG} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chk := &stubMediaChecker{}
	s := &Server{mediaService: media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.Default()), mediaGate: testGate(chk)}
	_, h := mediaPageRig(t, s)
	for _, p := range []string{"/media", "/media/kit", "/media/kit/2024", "/media/folder"} {
		if w := getPath(h, p); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Media page") {
			t.Errorf("%s = %d %.80q, want the page", p, w.Code, w.Body)
		}
	}
	if w := getPath(h, "/media/"+mediaPageID+"/a.png"); w.Code != 200 || w.Body.String() != gatedPNG {
		t.Errorf("upload = %d %q", w.Code, w.Body)
	}
	if w := getPath(h, "/media/press"); strings.Contains(w.Body.String(), "Media page") {
		t.Errorf("a stored file must win over a page: %d %.80q", w.Code, w.Body)
	}
	for _, p := range []string{"/media/missing.png", "/media/" + mediaPageID, "/media/" + mediaPageID + "/x"} {
		if w := getPath(h, p); w.Code == 200 || strings.Contains(w.Body.String(), "Media page") {
			t.Errorf("%s = %d %.80q, want the media error", p, w.Code, w.Body)
		}
	}
	if w := getPath(h, "/media/p.png"); w.Code != http.StatusForbidden {
		t.Errorf("members-only file = %d, want 403", w.Code)
	}
}

func s3ServiceFor(t *testing.T, endpoint string) *media.Service {
	t.Helper()
	store, err := media.NewS3Store(media.S3Target{Endpoint: endpoint, Region: s3test.Region, Bucket: s3test.Bucket,
		Prefix: "site/", AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/media", nil)
	if err != nil {
		t.Fatal(err)
	}
	return media.NewService(nil, media.Config{UploadDir: t.TempDir(), MaxSizeMB: 1, Store: store}, slog.Default())
}

// With object storage a page opens when no object is stored at the address;
// a storage error is never answered with a page.
func TestPagesUnderMediaObjectStorage(t *testing.T) {
	fake := s3test.NewServer(t)
	s := &Server{mediaService: s3ServiceFor(t, fake.URL)}
	_, h := mediaPageRig(t, s)
	fake.Put("site/stored", []byte("bytes"), nil)
	if w := getPath(h, "/media/press"); w.Code != 200 || !strings.Contains(w.Body.String(), "Media page") {
		t.Errorf("page = %d %.80q", w.Code, w.Body)
	}
	if w := getPath(h, "/media/stored"); strings.Contains(w.Body.String(), "Media page") {
		t.Errorf("a stored object must win: %d %.80q", w.Code, w.Body)
	}
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	_, h = mediaPageRig(t, &Server{mediaService: s3ServiceFor(t, down.URL)})
	if w := getPath(h, "/media/press"); w.Code < 500 {
		t.Errorf("storage down = %d, want a server error", w.Code)
	}
}

// A page under /media is behind the site password like any other page; the
// files stay reachable, as the password page itself needs them.
func TestPagesUnderMediaFollowTheSitePassword(t *testing.T) {
	x := newGateFixture(t)
	x.set.Mode = siteaccess.ModePassword
	for path, open := range map[string]bool{"/media": false, "/media/": false, "/media/press": false, "/media/press/": false, "/media/" + mediaPageID + "/a.png": true, "/media/a.png": true} {
		before := x.reach
		w := x.do(http.MethodGet, path, "")
		if got := x.reach > before; got != open {
			t.Errorf("%s passes the gate = %v (%d), want %v", path, got, w.Code, open)
		}
	}
}

// urlpattern.ServerOwned must say what the routes do: a page there is never
// reached. /admin and /auth are kept by the admin address layer, not by these routes.
func TestServerOwnedMatchesTheRoutes(t *testing.T) {
	_, h := mediaPageRig(t, &Server{})
	for _, p := range []string{"/api", "/api/docs", "/health", "/ready", "/preview/sale", "/fonts/serif",
		"/health/tips", "/ready/x", "/preview", "/preview/a/b", "/fonts", "/fonts/a/b", "/media", "/media/press", "/theme", "/forms", "/forms/x", "/f", "/p", "/feed", "/sitemap", "/uploads", "/about"} {
		page := strings.Contains(getPath(h, p).Body.String(), "Media page")
		if owned := urlpattern.ServerOwned(p, false); owned == page {
			t.Errorf("%s: ServerOwned = %v, a page answers = %v", p, owned, page)
		}
	}
}
