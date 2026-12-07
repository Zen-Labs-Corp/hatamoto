//go:build integration

package platformimport

import (
	"bytes"
	"context"
	"crypto/tls"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// cdnStandIn serves a distinct PNG for every path except those ending in
// missing.png (404), and returns a client that reaches it whatever the host.
func cdnStandIn(t *testing.T) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "missing.png") {
			http.NotFound(w, r)
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		var sum uint8
		for _, c := range []byte(r.URL.Path) {
			sum += c
		}
		img.Set(0, 0, color.RGBA{sum, uint8(len(r.URL.Path)), 90, 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}}
}

func TestImportRun_MediaRehost(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	exp := readFixtureZip(t)
	picked := e.pickedPerson(t, SourceSubstack)
	o := Options{AuthorID: &picked, Drafts: true, Client: cdnStandIn(t)}

	res := e.run(t, exp, o)
	noErrors(t, res)
	if res.MediaImported != 3 || len(res.MediaFailed) != 1 || res.MediaFailed[0].URL != "https://cdn.example.test/img/missing.png" {
		t.Fatalf("media = imported %d failed %+v", res.MediaImported, res.MediaFailed)
	}
	var rehosted, kept int
	for _, p := range exp.Posts {
		content, _ := e.row(t, keyOf(SourceSubstack, KindPost, p.ID)).Attrs["content"].(string)
		for _, n := range []string{"1", "2", "3"} {
			if strings.Contains(p.HTML, "img/"+n+".png") {
				if strings.Contains(content, "cdn.example.test/img/"+n+".png") || !strings.Contains(content, "/media/") {
					t.Errorf("post %s: image %s not rewritten: %s", p.ID, n, content)
				}
				rehosted++
			}
		}
		if strings.Contains(p.HTML, "img/missing.png") {
			if !strings.Contains(content, "https://cdn.example.test/img/missing.png") {
				t.Errorf("post %s: the failed image lost its address: %s", p.ID, content)
			}
			kept++
		}
	}
	if rehosted == 0 || kept == 0 {
		t.Fatalf("fixture check: rehosted %d kept %d", rehosted, kept)
	}
	n := e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE 'substack:%' AND kind = 'media'`)
	if n != 3 {
		t.Errorf("media map rows = %d, want 3", n)
	}

	res = e.run(t, exp, o)
	noErrors(t, res)
	if res.MediaImported != 0 || res.MediaReused != 3 || len(res.MediaFailed) != 1 {
		t.Errorf("second run media = imported %d reused %d failed %d", res.MediaImported, res.MediaReused, len(res.MediaFailed))
	}
	if m := e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE 'substack:%' AND kind = 'media'`); m != 3 {
		t.Errorf("media map rows after the second run = %d", m)
	}
}

func TestImportRun_MediaRehostJSON(t *testing.T) {
	e := newTestEnv(t, SourceGhost)
	exp := readFixtureJSON(t)
	res := e.run(t, exp, Options{Drafts: true, Client: cdnStandIn(t)})
	noErrors(t, res)
	if res.MediaImported != 4 || len(res.MediaFailed) != 0 {
		t.Fatalf("media = imported %d failed %+v", res.MediaImported, res.MediaFailed)
	}
	p1 := e.row(t, "ghost:post:p1")
	if f, _ := p1.Attrs["featured_image"].(string); f == "" || strings.HasPrefix(f, "http") {
		t.Errorf("featured_image = %q", f)
	}
	var photo string
	_ = e.pool.QueryRow(t.Context(), `SELECT attributes->>'photo' FROM hatamoto_entities WHERE metadata->>'import_key' = 'ghost:author:u1'`).Scan(&photo)
	if photo == "" || strings.HasPrefix(photo, "http") {
		t.Errorf("photo = %q", photo)
	}
}
