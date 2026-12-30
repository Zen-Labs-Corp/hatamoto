//go:build integration

package server

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/previewsite"
	"hatamoto.dev/core/internal/user"
)

// branchRig is a shareRig with an editor, one open branch and the editor's branch view cookies.
type branchRig struct {
	*shareRig
	branch  *branch.Branch
	store   *branch.Store
	editor  *user.User
	cookies []*http.Cookie
}

// newBranchRig opens a branch for a new editor on a database with the server wired.
func newBranchRig(t *testing.T) *branchRig {
	t.Helper()
	r := &branchRig{shareRig: newShareRig(t)}
	if r.srv.branchView == nil {
		t.Fatal("the branch view is not wired")
	}
	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	r.editor, err = r.srv.userRepo.Create(r.ctx, &user.CreateUserInput{Email: "editor-" + r.sfx + "@example.test", Role: user.RoleEditor, Name: "Edith Editor"}, hash)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = r.db.Pool().Exec(c, `DELETE FROM hatamoto_branches WHERE owner_id=$1`, r.editor.ID)
		_, _ = r.db.Pool().Exec(c, `DELETE FROM hatamoto_users WHERE id=$1`, r.editor.ID)
	})
	session, err := r.srv.authService.IssueSession(r.ctx, r.editor.ID, "it", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	r.store = &branch.Store{DB: r.db, Engine: r.srv.changesets}
	r.branch, err = r.store.Create(r.ctx, "Spring "+r.sfx, r.editor.ID, r.editor.Email)
	if err != nil {
		t.Fatal(err)
	}
	r.cookies = []*http.Cookie{
		{Name: auth.SessionCookieName, Value: session},
		{Name: branchCookie, Value: r.srv.branchView.sign(r.branch.ID, r.editor.ID, time.Now().Add(time.Hour))},
	}
	return r
}

// stage saves one branch item of the editor.
func (r *branchRig) stage(kind changeset.Kind, op, target, sourceKey string, payload any) changeset.BranchItem {
	r.t.Helper()
	raw, err := jsonx.Marshal(payload)
	if err != nil {
		r.t.Fatal(err)
	}
	it, err := r.store.Save(r.ctx, r.branch.ID, changeset.BranchSave{
		Item: changeset.Item{Kind: kind, Op: op, TargetID: target, SourceKey: sourceKey, Payload: raw}, By: r.editor.ID})
	if err != nil {
		r.t.Fatalf("stage %s: %v", kind, err)
	}
	return it
}

// page is the entity payload of a page of the rig's schema.
func (r *branchRig) page(name, slug, status string) changeset.EntityPayload {
	return changeset.EntityPayload{Schema: "psit-" + r.sfx, Name: name, Slug: slug, Locale: "en", Status: status,
		Attributes: jsontext.Value(`{"page_sections":[]}`)}
}

// withBranch is a GET that carries the editor's cookies.
func (r *branchRig) withBranch(path string) *httptest.ResponseRecorder {
	return r.previewReq("GET", path, nil, r.cookies...)
}

// TestBranchSourceRelationsEntities shows an edited and a deleted page, a menu, a term, a redirect and a media alt
// through the branch view, and the live answers without the cookie.
func TestBranchSourceRelationsEntities(t *testing.T) {
	r := newBranchRig(t)
	editSlug, goneSlug := "edit-"+r.sfx, "gone-"+r.sfx
	editID := r.entity(editSlug, "published")
	goneID := r.entity(goneSlug, "published")

	r.stage(changeset.KindEntity, changeset.OpUpsert, editID.String(), "", r.page("Branch title "+r.sfx, editSlug, "published"))
	r.stage(changeset.KindEntity, changeset.OpDelete, goneID.String(), "", r.page("Draft "+goneSlug, goneSlug, "published"))

	if rec := r.withBranch("/" + editSlug); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Branch title "+r.sfx) || !strings.Contains(rec.Body.String(), "Branch: ") {
		t.Fatalf("edited page in branch view: %d %.300s\n%s", rec.Code, rec.Body, r.logs)
	}
	if rec := r.get("/" + editSlug); rec.Code != 200 || strings.Contains(rec.Body.String(), "Branch title") || !strings.Contains(rec.Body.String(), "Draft "+editSlug) {
		t.Errorf("live edited page: %d", rec.Code)
	}
	if rec := r.withBranch("/" + goneSlug); rec.Code != 404 {
		t.Errorf("deleted page in branch view: %d, want 404", rec.Code)
	}
	if rec := r.get("/" + goneSlug); rec.Code != 200 {
		t.Errorf("deleted page live: %d, want 200", rec.Code)
	}

	// Redirect: new on the branch.
	src := "/moved-" + r.sfx
	r.stage(changeset.KindRedirect, changeset.OpUpsert, "", "branch:"+uuid.NewString(), changeset.RedirectPayload{SourcePath: src, Target: "/" + editSlug, Status: 302})
	if rec := r.withBranch(src); rec.Code != 302 || rec.Header().Get("Location") != "/"+editSlug {
		t.Errorf("redirect in branch view: %d %v", rec.Code, rec.Header())
	}
	if rec := r.get(src); rec.Code != 404 {
		t.Errorf("redirect live: %d, want 404", rec.Code)
	}

	// Term: renamed on the branch, read through the branch source.
	termID := uuid.New()
	r.exec(`INSERT INTO hatamoto_terms (id,kind,slug,name) VALUES ($1,'topic',$2,'Live term')`, termID, "term-"+r.sfx)
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_terms WHERE id=$1`, termID)
	})
	r.stage(changeset.KindTerm, changeset.OpUpsert, termID.String(), "", changeset.TermPayload{Kind: "topic", Slug: "term-" + r.sfx, Name: "Branch term"})

	// Media: alt text set on the branch.
	mediaID := uuid.New()
	r.exec(`INSERT INTO hatamoto_media (id,filename,original_filename,mime_type,file_size,storage_path,public_url,alt_text)
		VALUES ($1,$2,$2,'image/png',1,$2,$3,'Live alt')`, mediaID, "m-"+r.sfx+".png", "/media/m-"+r.sfx+".png")
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_media WHERE id=$1`, mediaID)
	})
	alt := "Branch alt"
	r.stage(changeset.KindMedia, changeset.OpUpsert, mediaID.String(), "", changeset.MediaPayload{Filename: "m-" + r.sfx + ".png", AltText: &alt})

	src2, b, ended, ok := r.srv.branchView.forLink(r.ctx, r.branch.ID, false)
	if !ok || ended || b == nil {
		t.Fatalf("branch source: ok=%v ended=%v", ok, ended)
	}
	bctx := contentsource.With(r.ctx, src2)
	if term, err := r.srv.taxonomyService.GetTermBySlug(bctx, "topic", "term-"+r.sfx); err != nil || term.Name != "Branch term" {
		t.Errorf("term in branch view = %+v, %v", term, err)
	}
	if term, err := r.srv.taxonomyService.GetTermBySlug(r.ctx, "topic", "term-"+r.sfx); err != nil || term.Name != "Live term" {
		t.Errorf("term live = %+v, %v", term, err)
	}
	for _, c := range []struct {
		ctx  context.Context
		want string
	}{{bctx, "Branch alt"}, {r.ctx, "Live alt"}} {
		var got string
		if err := r.db.Pool().QueryRow(r.ctx, contentsource.Shadow(c.ctx, `SELECT alt_text FROM hatamoto_media WHERE id = $1`), mediaID).Scan(&got); err != nil || got != c.want {
			t.Errorf("media alt = %q, %v, want %q", got, err, c.want)
		}
	}

	// Menu: two items, one a child, one to a page new on the branch. P7: the stored item keys.
	newID := uuid.New()
	r.stage(changeset.KindEntity, changeset.OpUpsert, "", "branch:"+newID.String(), r.page("Fresh "+r.sfx, "fresh-"+r.sfx, "draft"))
	menuID := uuid.New()
	r.exec(`INSERT INTO hatamoto_menus (id,name,slug,location) VALUES ($1,$2,$2,'header')`, menuID, "Branch menu "+r.sfx)
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_menus WHERE id=$1`, menuID)
	})
	r.exec(`INSERT INTO hatamoto_menu_items (menu_id,label,link_type,url,position) VALUES ($1,'Live link','custom','/live',0)`, menuID)
	menuSlug := "menu-" + r.sfx // a page the cache has not seen yet
	r.entity(menuSlug, "published")
	if live := r.get("/" + menuSlug).Body.String(); !strings.Contains(live, "Live link") {
		t.Fatalf("the live page does not render the menu: %.600s", live)
	}
	url1, url2 := "/one", "/two"
	it := r.stage(changeset.KindMenu, changeset.OpUpsert, menuID.String(), "", changeset.MenuPayload{
		Slug: "branch-menu-" + r.sfx, Name: "Branch menu " + r.sfx,
		Items: []menu.ReplaceItem{
			{Label: "Parent link", LinkType: menu.LinkTypeCustom, URL: &url1, Parent: -1},
			{Label: "Child link", LinkType: menu.LinkTypeCustom, URL: &url2, Parent: 0},
			{Label: "Fresh page", LinkType: menu.LinkTypeEntity, Parent: -1},
		},
		EntityKeys: map[int]string{2: "branch:" + newID.String()},
	})
	var stored struct {
		Items []map[string]any `json:"items"`
	}
	if err := jsonx.Unmarshal(it.Payload, &stored); err != nil || len(stored.Items) != 3 {
		t.Fatalf("stored menu payload: %v %s", err, it.Payload)
	}
	for _, k := range []string{menuKeyLabel, menuKeyLinkType, menuKeyURL, menuKeyParent} {
		if _, has := stored.Items[0][k]; !has {
			t.Errorf("stored menu item lacks key %q: %v", k, stored.Items[0])
		}
	}
	rec := r.withBranch("/" + menuSlug)
	for _, want := range []string{"Parent link", "Child link", "Fresh page", `href="/one"`, `href="/fresh-` + r.sfx + `"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("branch view menu lacks %q", want)
		}
	}
	if body := rec.Body.String(); strings.Index(body, "Child link") < strings.Index(body, "Parent link") {
		t.Error("the child item does not follow its parent")
	}
	if live := r.get("/" + menuSlug).Body.String(); strings.Contains(live, "Parent link") || !strings.Contains(live, "Live link") {
		t.Error("the live page shows the branch menu or lost its own")
	}
}

// TestBranchSourceNewPageResolves serves a page that exists only on the branch.
func TestBranchSourceNewPageResolves(t *testing.T) {
	r := newBranchRig(t)
	slug := "fresh-" + r.sfx
	r.stage(changeset.KindEntity, changeset.OpUpsert, "", "branch:"+uuid.NewString(), r.page("Fresh "+r.sfx, slug, "draft"))
	rec := r.withBranch("/" + slug)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Fresh "+r.sfx) {
		t.Fatalf("new page in branch view: %d %.300s\n%s", rec.Code, rec.Body, r.logs)
	}
	if rec := r.get("/" + slug); rec.Code != 404 {
		t.Errorf("new page live: %d, want 404", rec.Code)
	}

	// D5: a branch page at the URL of a live page wins.
	clash := "clash-" + r.sfx
	r.entity(clash, "published")
	r.stage(changeset.KindEntity, changeset.OpUpsert, "", "branch:"+uuid.NewString(), r.page("Winner "+r.sfx, clash, "published"))
	if rec := r.withBranch("/" + clash); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Winner "+r.sfx) || strings.Contains(rec.Body.String(), "Draft "+clash) {
		t.Errorf("url clash: %d, the branch page should win", rec.Code)
	}
}

// TestBranchViewLiveUnchanged proves a branch view request leaves the live site as it was.
func TestBranchViewLiveUnchanged(t *testing.T) {
	r := newBranchRig(t)
	slug := "live-" + r.sfx
	id := r.entity(slug, "published")
	r.stage(changeset.KindEntity, changeset.OpUpsert, id.String(), "", r.page("Only on branch "+r.sfx, slug, "published"))
	before := r.get("/" + slug)
	if rec := r.withBranch("/" + slug); !strings.Contains(rec.Body.String(), "Only on branch") {
		t.Fatalf("branch view: %d", rec.Code)
	}
	after := r.get("/" + slug)
	if before.Code != 200 || after.Code != 200 || before.Body.String() != after.Body.String() || strings.Contains(after.Body.String(), "Only on branch") {
		t.Errorf("live page changed by a branch view request: %d %d", before.Code, after.Code)
	}
}

// TestBranchViewFeedsStayLive proves crawler files ignore the branch cookie.
func TestBranchViewFeedsStayLive(t *testing.T) {
	r := newBranchRig(t)
	slug := "feed-" + r.sfx
	id := r.entity(slug, "published")
	r.stage(changeset.KindEntity, changeset.OpUpsert, id.String(), "", r.page("Branch only "+r.sfx, slug, "published"))
	for _, p := range []string{"/sitemap.xml", "/feed.xml", "/robots.txt", "/llms.txt"} {
		plain, with := r.previewReq("GET", p, nil), r.withBranch(p)
		if plain.Code != with.Code || plain.Body.String() != with.Body.String() || strings.Contains(with.Body.String(), "Branch only") {
			t.Errorf("%s differs with the branch cookie: %d vs %d", p, plain.Code, with.Code)
		}
	}
}

// TestBranchPreviewLinkEndToEnd opens a branch through a preview link and ends it by revoking.
func TestBranchPreviewLinkEndToEnd(t *testing.T) {
	r := newBranchRig(t)
	slug := "linked-" + r.sfx
	id := r.entity(slug, "published")
	r.stage(changeset.KindEntity, changeset.OpUpsert, id.String(), "", r.page("Linked branch "+r.sfx, slug, "published"))
	bid := r.branch.ID
	tok, site, err := r.srv.previewSites.Create(r.ctx, previewsite.CreateInput{Name: "Round", TTL: previewsite.Lifetimes["1d"], BranchID: &bid})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_preview_sites WHERE id=$1`, site.ID)
	})

	rec := r.previewReq("GET", "/preview/"+tok, nil)
	if rec.Code != 303 {
		t.Fatalf("open the link: %d %.200s", rec.Code, rec.Body)
	}
	cookie := cookieNamed(rec, "hm_preview")
	if cookie == nil {
		t.Fatal("no preview cookie")
	}
	rec = r.previewReq("GET", "/"+slug, nil, cookie)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Linked branch "+r.sfx) || !strings.Contains(rec.Body.String(), "Branch: <strong>Spring "+r.sfx+"</strong>") {
		t.Fatalf("branch page through the link: %d %.300s", rec.Code, rec.Body)
	}
	if ok, err := r.srv.previewSites.Revoke(r.ctx, site.ID); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if rec := r.previewReq("GET", "/preview/"+tok, nil); rec.Code != 410 {
		t.Errorf("revoked link: %d, want 410", rec.Code)
	}
	if rec := r.previewReq("GET", "/"+slug, nil, cookie); rec.Code != 410 {
		t.Errorf("revoked cookie: %d, want 410", rec.Code)
	}
}
