//go:build integration

package server

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/previewsite"
)

// A type feed requested under an hm_preview cookie stays live-only: no draft in
// the body, none in the shared feed cache, and the response is private.
func TestPreviewSiteTypeFeedStaysLive(t *testing.T) {
	r := newShareRig(t)
	arch := "/psfeed-" + r.sfx
	r.exec(`UPDATE hatamoto_entity_schemas SET settings=$2::jsonb WHERE id=$1`, r.schema,
		`{"url_pattern":"`+arch+`/{slug}","archive_path":"`+arch+`","feed":true}`)
	r.entity("live-post-"+r.sfx, "published")
	r.entity("draft-post-"+r.sfx, "draft")

	tok, site, err := r.srv.previewSites.Create(r.ctx, previewsite.CreateInput{
		Name: "Feed review", Password: "pw", TTL: previewsite.Lifetimes["1d"], IncludeDrafts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_preview_sites WHERE id=$1`, site.ID)
	})
	open := r.previewReq("POST", "/preview/"+tok, map[string][]string{"password": {"pw"}})
	cookie := cookieNamed(open, "hm_preview")
	if cookie == nil {
		t.Fatalf("no preview cookie: %d", open.Code)
	}

	rec := r.previewReq("GET", arch+"/feed.xml", nil, cookie)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Draft live-post-"+r.sfx) {
		t.Fatalf("feed under cookie: %d %.300s\n%s", rec.Code, body, r.logs)
	}
	if strings.Contains(body, "draft-post-"+r.sfx) {
		t.Errorf("draft in the feed under a preview cookie")
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") || strings.Contains(cc, "public") {
		t.Errorf("Cache-Control = %q", cc)
	}
	if !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Errorf("X-Robots-Tag = %q", rec.Header().Get("X-Robots-Tag"))
	}

	// The shared cache holds no draft, and a visitor gets the live feed with public headers.
	pub := r.previewReq("GET", arch+"/feed.xml", nil)
	if strings.Contains(pub.Body.String(), "draft-post-"+r.sfx) {
		t.Errorf("draft served to a visitor")
	}
	if cc := pub.Header().Get("Cache-Control"); !strings.Contains(cc, "s-maxage=300") {
		t.Errorf("visitor Cache-Control = %q", cc)
	}
}

// A failing preview-site lookup must not take per-entry preview links down with it.
func TestPreviewSiteLookupErrorKeepsEntryLinks(t *testing.T) {
	r := newShareRig(t)
	slug := "draft-" + r.sfx
	tok, _ := r.link(r.entity(slug, "draft"))

	broken, err := database.New(r.ctx, r.srv.cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()
	r.srv.previewSiteGate.store = previewsite.New(broken)

	if rec := r.previewReq("GET", "/preview/"+tok, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Draft "+slug) {
		t.Fatalf("entry link with a failing site lookup: %d %.200s\n%s", rec.Code, rec.Body, r.logs)
	}
}
