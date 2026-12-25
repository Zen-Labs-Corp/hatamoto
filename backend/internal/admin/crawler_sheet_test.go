package admin

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/user"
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

// The authorizer is process-wide, so this test is not parallel.
func TestCrawlerSheetPreview_ObjectAuthz(t *testing.T) {
	c, users := newRolesRig(t)
	// A policy where authors and contributors read only their own drafts.
	authztest.Use(t, authztest.Func(func(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
		if a == authz.ActionEntityRead && o.Status == string(entity.StatusDraft) && o.CreatedBy != s.UserID &&
			(s.Role == string(user.RoleAuthor) || s.Role == string(user.RoleContributor)) {
			return false, nil
		}
		return authz.Default().Can(ctx, s, a, o)
	}))
	calls := 0
	c.a.deps.CrawlerSheet = func(_ *http.Request, e *entity.Entity) (string, error) {
		calls++
		return "# " + e.Name + "\n", nil
	}
	// A draft that belongs to someone else, with the crawler version on.
	e, _ := blogRulesPost(c, users[user.RoleReviewer], entity.StatusDraft)
	e.Attributes = []byte(`{"content":"<p>x</p>","seo":{"crawler_version":true}}`)
	path := "/admin/entities/" + e.ID.String() + "/edit/crawler-sheet"

	for _, role := range []user.Role{user.RoleAuthor, user.RoleContributor} {
		if rec := c.do("GET", path, c.freshToken(users[role].ID), nil, nil); rec.Code != 404 {
			t.Errorf("%s on another user's draft: %d, want 404", role, rec.Code)
		}
	}
	if calls != 0 {
		t.Fatalf("the builder ran %d times for a user who may not read the entry", calls)
	}

	// Control: the owner of a draft of their own is served, so the 404s above come from authz.
	own, _ := blogRulesPost(c, users[user.RoleAuthor], entity.StatusDraft)
	own.Attributes = e.Attributes
	ownPath := "/admin/entities/" + own.ID.String() + "/edit/crawler-sheet"
	if rec := c.do("GET", ownPath, c.freshToken(users[user.RoleAuthor].ID), nil, nil); rec.Code != 200 || calls != 1 {
		t.Errorf("author on own draft: %d, builder calls %d, want 200 and 1", rec.Code, calls)
	}
}
