package admin

import (
	"errors"
	"net/http"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

func TestCrawlerSheetPreview(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	on := r.ents.addEntity(81, r.postSch, "Sheet post", "sheet-post", entity.StatusPublished, `{"content":"<p>x</p>","seo":{"crawler_version":true}}`, t0)
	off := r.ents.addEntity(82, r.postSch, "Off post", "off-post", entity.StatusPublished, `{"content":"<p>x</p>","seo":{"crawler_version":false}}`, t0)
	other := r.ents.addEntity(83, r.page, "Sheet page", "sheet-page", entity.StatusPublished, `{"seo":{"crawler_version":true}}`, t0)
	sawSchema := false
	build := func(_ *http.Request, e *entity.Entity) (string, error) {
		sawSchema = e.Schema != nil
		return "# " + e.Name + "\n", nil
	}
	r.a.deps.CrawlerSheet = build
	url := func(e *entity.Entity) string { return "/admin/entities/" + e.ID.String() + "/edit/crawler-sheet" }
	get := func(path, token string) (int, string) {
		rec := r.do("GET", path, token, nil, nil)
		return rec.Code, rec.Body.String()
	}

	rec := r.do("GET", url(on), "owner-token", nil, nil)
	if rec.Code != 200 || rec.Body.String() != "# Sheet post\n" {
		t.Fatalf("on: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/markdown; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache control %q", cc)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff missing")
	}
	if !sawSchema {
		t.Error("the builder got an entity without its schema")
	}

	for name, path := range map[string]string{
		"switch absent":  url(r.ent),
		"switch off":     url(off),
		"not a post":     url(other),
		"unknown entity": "/admin/entities/" + fid(99).String() + "/edit/crawler-sheet",
	} {
		if code, _ := get(path, "owner-token"); code != 404 {
			t.Errorf("%s: %d, want 404", name, code)
		}
	}

	r.a.deps.CrawlerSheet = nil
	if code, _ := get(url(on), "owner-token"); code != 404 {
		t.Errorf("unwired: %d, want 404", code)
	}

	r.a.deps.CrawlerSheet = func(*http.Request, *entity.Entity) (string, error) { return "", errors.New("boom") }
	if code, _ := get(url(on), "owner-token"); code != 500 {
		t.Errorf("builder error: %d, want 500", code)
	}

	r.a.deps.CrawlerSheet = build
	if code, _ := get(url(on), ""); code != 303 {
		t.Errorf("anonymous: %d, want 303", code)
	}
}
