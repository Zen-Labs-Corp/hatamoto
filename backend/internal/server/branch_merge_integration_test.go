//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/cdnpurge"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/user"
)

// purgeRecorder is a purge target that counts the purge-all requests it gets.
type purgeRecorder struct {
	mu  sync.Mutex
	all int
}

// Name names the target.
func (p *purgeRecorder) Name() string { return "recorder" }

// Send counts a purge-all request.
func (p *purgeRecorder) Send(_ context.Context, r cdnpurge.Request) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.All {
		p.all++
	}
	return nil
}

// purgeNoURLs is a resolver that turns every item into no URL, which is all a purge-all item needs.
type purgeNoURLs struct{}

// URLs resolves nothing.
func (purgeNoURLs) URLs(context.Context, cdnpurge.Item) []string { return nil }

// mergeEnv is a server with an owner and two editors, a live page, a live menu with one item and a known brand
// colour, and a purge runner that records purge-all requests.
type mergeEnv struct {
	t        *testing.T
	srv      *Server
	db       *database.DB
	sfx      string
	users    map[string]*user.User
	token    map[string]string
	csrf     map[string]string
	purge    *purgeRecorder
	pageID   uuid.UUID
	pageSlug string
	pageName string
	menuID   string
	menuName string
	branchID uuid.UUID
	branch   string
}

// newMergeEnv boots the server on DATABASE_URL (it skips without one), seeds the live fixtures and creates the
// users "owner", "owner2", "editor" and "editor2".
func newMergeEnv(t *testing.T) *mergeEnv {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs a migrated Postgres)")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "branch-merge-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Branch Merge IT")
	t.Setenv("PUBLIC_BASE_URL", "https://branch-merge-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	t.Setenv("HATAMOTO_WORKER", "off")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if srv.renderErr != nil {
		t.Fatal(srv.renderErr)
	}
	rec := &purgeRecorder{}
	srv.purge = cdnpurge.New(purgeNoURLs{}, []cdnpurge.Target{rec}, nil, cdnpurge.Options{})
	e := &mergeEnv{t: t, srv: srv, db: db, sfx: uuid.NewString()[:6], purge: rec, pageID: uuid.New(),
		users: map[string]*user.User{}, token: map[string]string{}, csrf: map[string]string{}}
	e.pageSlug, e.pageName, e.menuName, e.branch = "merge-"+e.sfx, "Live page "+e.sfx, "Merge menu "+e.sfx, "Merge QA "+e.sfx

	e.exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Merge IT') ON CONFLICT (id) DO NOTHING`)
	var oldColour string
	var oldReview bool
	e.scan(&oldColour, `SELECT coalesce(primary_color, '') FROM hatamoto_site_config`)
	e.scan(&oldReview, `SELECT review_enabled FROM hatamoto_site_config`)
	e.exec(`UPDATE hatamoto_site_config SET primary_color = '#0a5cff', review_enabled = false`)
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `UPDATE hatamoto_site_config SET primary_color = NULLIF($1, ''), review_enabled = $2`, oldColour, oldReview)
		srv.siteConfig.Invalidate()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_branches WHERE name = $1`, e.branch)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_menus WHERE id::text = $1`, e.menuID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE id = $1`, e.pageID)
	})
	srv.siteConfig.Invalidate()

	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]user.Role{"owner": user.RoleOwner, "owner2": user.RoleOwner, "editor": user.RoleEditor, "editor2": user.RoleEditor} {
		u, err := srv.userRepo.Create(ctx, &user.CreateUserInput{Email: name + "-" + e.sfx + "@example.test", Role: role, Name: name}, hash)
		if err != nil {
			t.Fatal(err)
		}
		completeProfile(t, srv, u)
		tok, err := srv.authService.IssueSession(ctx, u.ID, "it", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_users WHERE id=$1`, u.ID)
		})
		e.users[name], e.token[name] = u, tok
		e.csrf[name] = adminToken(t, srv.router, tok)
	}

	var schemaID uuid.UUID
	e.scan(&schemaID, `SELECT id FROM hatamoto_entity_schemas WHERE slug = 'page'`)
	e.exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes) VALUES ($1,$2,$3,$4,'published',now(),'{"content":"<p>Body.</p>"}'::jsonb)`,
		e.pageID, schemaID, e.pageName, e.pageSlug)
	r := e.admin("owner", http.MethodPost, "/admin/theme/menus", url.Values{"name": {e.menuName}, "location": {"footer"}})
	e.menuID = strings.TrimPrefix(r.Header().Get("Location"), "/admin/theme/menus?created=")
	if r.Code != http.StatusSeeOther || e.menuID == "" {
		t.Fatalf("create the menu: %d %s", r.Code, r.Header().Get("Location"))
	}
	if r := e.admin("owner", http.MethodPost, "/admin/theme/menus/"+e.menuID, e.menuForm(false)); r.Code != http.StatusSeeOther {
		t.Fatalf("save the live menu: %d\n%s", r.Code, r.Body)
	}
	return e
}

// exec runs a statement on the test database.
func (e *mergeEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Pool().Exec(context.Background(), q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// scan reads one value from the test database.
func (e *mergeEnv) scan(dst any, q string, args ...any) {
	e.t.Helper()
	if err := e.db.Pool().QueryRow(context.Background(), q, args...).Scan(dst); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// admin sends an admin request as the named user's session.
func (e *mergeEnv) admin(who, method, path string, form url.Values) *httptest.ResponseRecorder {
	e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	adminReq(req, e.token[who], e.csrf[who])
	rec := httptest.NewRecorder()
	e.srv.router.ServeHTTP(rec, req)
	return rec
}

// followRedirect opens the page a redirect points at, with the cookies the redirect set (the flash message).
func (e *mergeEnv) followRedirect(who string, from *httptest.ResponseRecorder) string {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, from.Header().Get("Location"), nil)
	adminReq(req, e.token[who], e.csrf[who])
	for _, c := range from.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.srv.router.ServeHTTP(rec, req)
	return rec.Body.String()
}

// menuForm is the menu form with one item, or two when extra is set.
func (e *mergeEnv) menuForm(extra bool) url.Values {
	f := url.Values{"name": {e.menuName}, "location": {"footer"}, "_op": {"save"},
		"i.0.label": {"Home"}, "i.0.type": {"custom"}, "i.0.depth": {"0"}, "i.0.url": {"/"}}
	if extra {
		f.Set("i.1.label", "Extra")
		f.Set("i.1.type", "custom")
		f.Set("i.1.depth", "0")
		f.Set("i.1.url", "/extra")
	}
	return f
}

// colourForm is the Colours and fonts form with the brand colour set.
func (e *mergeEnv) colourForm(primary string) url.Values {
	return url.Values{"primary": {primary}, "secondary": {"#64748b"}, "accent": {"#f59e0b"}, "background": {"#ffffff"}, "text": {"#1e293b"},
		"font": {"Inter, sans-serif"}, "heading_font": {"Inter, sans-serif"}, "radius_sm": {"4px"}, "radius_md": {"8px"}, "radius_lg": {"16px"}}
}

// mustSee fails the test unless the request answers with status.
func (e *mergeEnv) mustSee(status int, what string, rec *httptest.ResponseRecorder) {
	e.t.Helper()
	if rec.Code != status {
		e.t.Fatalf("%s: %d, want %d\n%s", what, rec.Code, status, rec.Body)
	}
}

// openBranch creates the branch as "owner" (which puts the owner's session on it) and puts the listed others on it.
func (e *mergeEnv) openBranch(others ...string) {
	e.t.Helper()
	e.mustSee(http.StatusSeeOther, "create the branch", e.admin("owner", http.MethodPost, "/admin/branches", url.Values{"name": {e.branch}}))
	e.scan(&e.branchID, `SELECT id FROM hatamoto_branches WHERE name = $1`, e.branch)
	for _, who := range others {
		e.mustSee(http.StatusSeeOther, who+" switches to the branch", e.admin(who, http.MethodPost, "/admin/branches/switch", url.Values{"branch": {e.branchID.String()}}))
	}
}

// goLive puts the user's session back on the live site, as a reviewer who is not working on the branch is.
func (e *mergeEnv) goLive(who string) {
	e.t.Helper()
	e.mustSee(http.StatusSeeOther, who+" leaves the branch", e.admin(who, http.MethodPost, "/admin/branches/switch", url.Values{"branch": {"live"}}))
}

// savePage saves a new title for the page on the branch the user works on.
func (e *mergeEnv) savePage(who, title string) {
	e.t.Helper()
	e.mustSee(http.StatusSeeOther, "save the page on the branch", e.admin(who, http.MethodPost, "/admin/entities/"+e.pageID.String(),
		url.Values{"name": {title}, "slug": {e.pageSlug}, "status": {"published"}}))
}

// sudo confirms the user's password, as the merge and undo routes ask.
func (e *mergeEnv) sudo(who string) {
	e.t.Helper()
	e.mustSee(http.StatusSeeOther, "confirm the password", e.admin(who, http.MethodPost, "/admin/sudo", url.Values{"password": {"a-long-enough-password"}}))
}

// act posts an action on the branch as the named user.
func (e *mergeEnv) act(who, action string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.admin(who, http.MethodPost, "/admin/branches/"+e.branchID.String()+"/"+action, url.Values{})
}

// branchStatus is the status of the branch row.
func (e *mergeEnv) branchStatus() string {
	var s string
	e.scan(&s, `SELECT status FROM hatamoto_branches WHERE id = $1`, e.branchID)
	return s
}

// livePage returns the live name of the page, the number of menu items and the brand colour.
func (e *mergeEnv) livePage() (name string, menuItems int, colour string) {
	e.scan(&name, `SELECT name FROM hatamoto_entities WHERE id = $1`, e.pageID)
	e.scan(&menuItems, `SELECT count(*) FROM hatamoto_menu_items WHERE menu_id::text = $1`, e.menuID)
	e.scan(&colour, `SELECT coalesce(primary_color, '') FROM hatamoto_site_config`)
	return
}

// purgeAlls flushes the purge runner and returns how many purge-all requests the target has seen so far.
func (e *mergeEnv) purgeAlls() int {
	e.srv.purge.Flush(context.Background())
	e.purge.mu.Lock()
	defer e.purge.mu.Unlock()
	return e.purge.all
}

// auditDetail returns the detail of the one audit row of the action on the branch.
func (e *mergeEnv) auditDetail(action string) map[string]any {
	e.t.Helper()
	var n int
	e.scan(&n, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = $1 AND target = $2`, action, e.branchID.String())
	if n != 1 {
		e.t.Fatalf("%s audit rows = %d, want 1", action, n)
	}
	var detail map[string]any
	e.scan(&detail, `SELECT detail FROM hatamoto_admin_audit WHERE action = $1 AND target = $2`, action, e.branchID.String())
	return detail
}

// An owner stages a page, a menu and a colour on a branch and merges it: live shows all three, the page history
// names the owner, one branch.merge audit row carries the label, a purge-all is queued and the Branch page shows
// Merged with no Merge button.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run 'TestBranch(Merge|Undo|Review)EndToEnd'
func TestBranchMergeEndToEnd(t *testing.T) {
	e := newMergeEnv(t)
	e.openBranch()
	newTitle := "Merged title " + e.sfx
	e.savePage("owner", newTitle)
	e.mustSee(http.StatusSeeOther, "save the menu", e.admin("owner", http.MethodPost, "/admin/theme/menus/"+e.menuID, e.menuForm(true)))
	e.mustSee(http.StatusSeeOther, "save the colour", e.admin("owner", http.MethodPost, "/admin/theme/colours", e.colourForm("#112233")))
	if name, items, colour := e.livePage(); name != e.pageName || items != 1 || colour != "#0a5cff" {
		t.Fatalf("live before the merge: %q, %d menu items, %q", name, items, colour)
	}
	purgedBefore := e.purgeAlls()

	e.sudo("owner")
	merge := e.act("owner", "merge")
	e.mustSee(http.StatusSeeOther, "merge", merge)
	if name, items, colour := e.livePage(); name != newTitle || items != 2 || colour != "#112233" {
		t.Errorf("live after the merge: page %q, %d menu items, colour %q; want %q, 2, #112233", name, items, colour, newTitle)
	}
	var actor *uuid.UUID
	e.scan(&actor, `SELECT changed_by FROM hatamoto_history WHERE kind = 'entity_published' AND object_id = $1 AND valid_to IS NULL`, e.pageID.String())
	if actor == nil || *actor != e.users["owner"].ID {
		t.Errorf("the page history actor = %v, want the owner %s", actor, e.users["owner"].ID)
	}
	if got := e.auditDetail("branch.merge")["label"]; got != "Merged branch "+e.branch {
		t.Errorf("branch.merge label = %v, want %q", got, "Merged branch "+e.branch)
	}
	if got := e.purgeAlls(); got != purgedBefore+1 {
		t.Errorf("purge-all requests = %d, want %d", got, purgedBefore+1)
	}
	if e.branchStatus() != "merged" {
		t.Errorf("the branch status = %q, want merged", e.branchStatus())
	}
	page := e.followRedirect("owner", merge)
	if !strings.Contains(page, "Merged") || strings.Contains(page, "Merge into live") {
		t.Errorf("the Branch page must show Merged and no Merge button:\n%.1500s", page)
	}
}

// After a merge the page is edited on live; undoing the merge puts the menu and colour back, keeps the live page
// edit, reports one kept change and queues another purge-all.
func TestBranchUndoEndToEnd(t *testing.T) {
	e := newMergeEnv(t)
	e.openBranch()
	e.savePage("owner", "Merged title "+e.sfx)
	e.mustSee(http.StatusSeeOther, "save the menu", e.admin("owner", http.MethodPost, "/admin/theme/menus/"+e.menuID, e.menuForm(true)))
	e.mustSee(http.StatusSeeOther, "save the colour", e.admin("owner", http.MethodPost, "/admin/theme/colours", e.colourForm("#112233")))
	e.sudo("owner")
	e.mustSee(http.StatusSeeOther, "merge", e.act("owner", "merge"))
	purgedAfterMerge := e.purgeAlls()

	liveEdit := "Edited on live " + e.sfx
	e.exec(`UPDATE hatamoto_entities SET name = $2, version = version + 1, updated_at = now() WHERE id = $1`, e.pageID, liveEdit)
	undo := e.act("owner", "undo")
	e.mustSee(http.StatusSeeOther, "undo", undo)
	if name, items, colour := e.livePage(); name != liveEdit || items != 1 || colour != "#0a5cff" {
		t.Errorf("live after the undo: page %q, %d menu items, colour %q; want %q, 1, #0a5cff", name, items, colour, liveEdit)
	}
	if page := e.followRedirect("owner", undo); !strings.Contains(page, "Merge undone. 1 change made on live since stays as it is.") {
		t.Errorf("the flash does not name the kept change:\n%.1500s", page)
	}
	if got := e.purgeAlls(); got != purgedAfterMerge+1 {
		t.Errorf("purge-all requests = %d, want %d", got, purgedAfterMerge+1)
	}
}

// With review on, an editor sends a branch holding a page and a theme colour for review. A second editor may not
// approve it, because a colour needs the Owner's save permission: 403, still in review, live untouched, no stage
// decision. The owner saved the colour, so a second owner approves and the branch merges.
func TestBranchApproveSettingsNeedOwnerEndToEnd(t *testing.T) {
	e := newMergeEnv(t)
	if err := e.srv.siteConfig.SetReviewEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e.openBranch("editor")
	e.savePage("editor", "Reviewed title "+e.sfx)
	e.mustSee(http.StatusSeeOther, "save the colour as the owner", e.admin("owner", http.MethodPost, "/admin/theme/colours", e.colourForm("#112233")))
	e.goLive("owner")
	e.mustSee(http.StatusSeeOther, "send for review", e.act("editor", "review"))
	if e.branchStatus() != "in_review" {
		t.Fatalf("the branch status = %q, want in_review", e.branchStatus())
	}

	e.mustSee(http.StatusForbidden, "approve as the second editor", e.act("editor2", "review/approve"))
	if e.branchStatus() != "in_review" {
		t.Errorf("the branch status = %q after the refused approval, want in_review", e.branchStatus())
	}
	if name, _, colour := e.livePage(); name != e.pageName || colour != "#0a5cff" {
		t.Errorf("live changed by a refused approval: %q, %q", name, colour)
	}
	var decisions int
	e.scan(&decisions, `SELECT count(*) FROM hatamoto_changeset_stage_decisions d JOIN hatamoto_branches b ON b.changeset_id = d.changeset_id WHERE b.id = $1`, e.branchID)
	if decisions != 0 {
		t.Errorf("stage decisions = %d, want 0", decisions)
	}

	e.mustSee(http.StatusSeeOther, "approve as the second owner", e.act("owner2", "review/approve"))
	if e.branchStatus() != "merged" {
		t.Errorf("the branch status = %q after the second owner approved, want merged", e.branchStatus())
	}
	if _, _, colour := e.livePage(); colour != "#112233" {
		t.Errorf("live colour = %q, want #112233", colour)
	}
}

// With review on, an editor sends a branch for review; the editor may not approve it, a second editor merges it and
// the branch.merge detail names the first editor as the requester.
func TestBranchReviewEndToEnd(t *testing.T) {
	e := newMergeEnv(t)
	if err := e.srv.siteConfig.SetReviewEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e.openBranch("editor")
	e.goLive("owner")
	newTitle := "Reviewed title " + e.sfx
	e.savePage("editor", newTitle)
	e.mustSee(http.StatusSeeOther, "send for review", e.act("editor", "review"))
	if e.branchStatus() != "in_review" {
		t.Fatalf("the branch status = %q, want in_review", e.branchStatus())
	}

	e.mustSee(http.StatusForbidden, "approve as the requester", e.act("editor", "review/approve"))
	if e.branchStatus() != "in_review" {
		t.Errorf("the branch status = %q after a self approval, want in_review", e.branchStatus())
	}
	e.mustSee(http.StatusSeeOther, "approve as the second editor", e.act("editor2", "review/approve"))
	if e.branchStatus() != "merged" {
		t.Errorf("the branch status = %q, want merged", e.branchStatus())
	}
	if name, _, _ := e.livePage(); name != newTitle {
		t.Errorf("live page = %q, want %q", name, newTitle)
	}
	if got := e.auditDetail("branch.merge")["requested_by"]; got != e.users["editor"].ID.String() {
		t.Errorf("requested_by = %v, want the first editor %s", got, e.users["editor"].ID)
	}
}
