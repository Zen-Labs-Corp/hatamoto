package admin

import (
	"context"
	"net/url"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/previewlink"
)

func TestShareFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	c, control := pseudoEditorRig(t, func(c *contentRig) { c.rig.a.deps.Content.PreviewLinks = &fakeLinks{} })
	draft := "/admin/entities/" + fid(12).String()
	body := c.get(t, "owner-token", draft+"/share", "")
	wantOwn(t, body, control, "How long the link works", "Make a link", "No active links", "A link you make shows up here.")
	has(t, body,
		i18n.Format(P("Share a preview of {name}"), i18n.A("name", "Beta service")),
		i18n.Format(P("{n} hour"), i18n.N(1)),
		i18n.Format(P("{n} day"), i18n.N(1)),
		i18n.Format(P("{n} days"), i18n.N(7)),
		i18n.Format(P("{n} days"), i18n.N(30)),
		P("Anyone with the link can read the last saved draft, without signing in."))

	rec := c.post(draft+"/share", url.Values{"lifetime": {"7d"}})
	if rec.Code != 200 {
		t.Fatalf("create: %d", rec.Code)
	}
	body = rec.Body.String()
	has(t, body, P("Your new link"), P("Copy this link now"), P("Preview link"),
		i18n.Format(P("link ending {tail}"), i18n.A("tail", "x7Kq")))
	wantAt(t, body, ">", "Revoke", "<")
	body = c.get(t, "owner-token", draft+"/share", "")
	has(t, body, P("Active preview links"), P("Made by"), P("Works until"), P("Revoke link"), P("Anyone using this link loses access straight away."))

	// A published page names its public address.
	c.rig.a.deps.Content.PublicPath = func(context.Context, *entity.Entity) string { return "/beta" }
	body = c.get(t, "owner-token", "/admin/entities/"+fid(11).String()+"/share", "")
	has(t, body, P("This page is already published"),
		i18n.Format(P("There is nothing to preview. Links made earlier stopped working when it was published. The public page is at {url}."), i18n.A("url", "/beta")))
}

func TestShareErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	fl := &fakeLinks{max: 1}
	c, _ := pseudoEditorRig(t, func(c *contentRig) { c.rig.a.deps.Content.PreviewLinks = fl })
	draft := "/admin/entities/" + fid(12).String()

	rec := c.post(draft+"/share", url.Values{})
	if rec.Code != 422 {
		t.Fatalf("no lifetime: %d", rec.Code)
	}
	has(t, rec.Body.String(), P("Pick how long the link works."), P("The link was not made"))

	if rec := c.post(draft+"/share", url.Values{"lifetime": {"1h"}}); rec.Code != 200 {
		t.Fatalf("create: %d", rec.Code)
	}
	rec = c.post(draft+"/share", url.Values{"lifetime": {"1h"}})
	if rec.Code != 422 {
		t.Fatalf("too many: %d", rec.Code)
	}
	has(t, rec.Body.String(), i18n.Format(P("This page already has {n} active links. Revoke one first."), i18n.N(previewlink.MaxActive)))

	rec = c.post(draft+"/share/not-a-link/revoke", url.Values{})
	if rec.Code != 404 {
		t.Fatalf("revoke unknown: %d", rec.Code)
	}
	has(t, rec.Body.String(), P("Link not found"), P("That link does not exist or was deleted."), P("Back to sharing"))

	rec = c.post(draft+"/share/"+fl.links[0].ID.String()+"/revoke", url.Values{})
	if rec.Code != 303 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if f := saveFlashOf(t, rec); f.Message != P("The link no longer works.") {
		t.Errorf("flash = %q", f.Message)
	}
}

type previewJSON struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func TestEditorPreviewLinkFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	fl := &fakeLinks{max: 1}
	c, _ := pseudoEditorRig(t, func(c *contentRig) { c.rig.a.deps.Content.PreviewLinks = fl })
	path := func(n int) string { return "/admin/entities/" + fid(n).String() + "/builder/preview-link" }
	mint := func(p string) (int, previewJSON) {
		rec := c.rig.postJSON(p, "owner-token", `{}`, nil)
		var got previewJSON
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: %v", rec.Body, err)
		}
		return rec.Code, got
	}

	if code, got := mint(path(11)); code != 409 || got.Code != "published" || got.Error != P("A published page has no draft preview.") {
		t.Errorf("published: %d %+v", code, got)
	}
	// Another person's live link fills the one slot the fake allows.
	fl.links = []previewlink.Link{{ID: fid(90), EntityID: fid(12), Tail: "abcd", CreatedByName: "Someone"}}
	code, got := mint(path(12))
	want := i18n.Format(P("This page already has {n} active preview links. Revoke one under More {sep} Share preview."), i18n.N(previewlink.MaxActive), i18n.A("sep", ">"))
	if code != 422 || got.Code != "too_many" || got.Error != want {
		t.Errorf("too many: %d %+v, want %q", code, got, want)
	}
}
