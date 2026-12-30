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
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/user"
)

// conflictEnv is a server with an owner (who may merge, so the page shows the blocked Merge button) working on a branch that holds one saved change to a live page, which
// live then changes too: the item conflicts.
type conflictEnv struct {
	t        *testing.T
	srv      *Server
	db       *database.DB
	token    string
	csrf     string
	branchID uuid.UUID
	pageID   uuid.UUID
	itemID   int64
	slug     string
	branch   string
	branchTi string
	liveTi   string
}

// newConflictEnv boots the server on DATABASE_URL (it skips without one), saves a page title on a new branch and
// changes the same page on live.
func newConflictEnv(t *testing.T) *conflictEnv {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs a migrated Postgres)")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "branch-conf-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Branch Conflicts IT")
	t.Setenv("PUBLIC_BASE_URL", "https://branch-conf-it.example.test")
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
	sfx := uuid.NewString()[:6]
	e := &conflictEnv{t: t, srv: srv, db: db, pageID: uuid.New(), slug: "conf-" + sfx, branch: "Conflict branch " + sfx,
		branchTi: "Edited on the branch " + sfx, liveTi: "Edited on live " + sfx}

	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	editor, err := srv.userRepo.Create(ctx, &user.CreateUserInput{Email: "conf-" + sfx + "@example.test", Role: user.RoleOwner, Name: "Olive Owner"}, hash)
	if err != nil {
		t.Fatal(err)
	}
	completeProfile(t, srv, editor)
	if e.token, err = srv.authService.IssueSession(ctx, editor.ID, "it", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	e.csrf = adminToken(t, srv.router, e.token)
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_branches WHERE name=$1`, e.branch)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE id=$1`, e.pageID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_users WHERE id=$1`, editor.ID)
	})

	var schemaID uuid.UUID
	e.scan(&schemaID, `SELECT id FROM hatamoto_entity_schemas WHERE slug = 'page'`)
	e.exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes) VALUES ($1,$2,$3,$4,'published',now(),'{"content":"<p>Body.</p>"}'::jsonb)`,
		e.pageID, schemaID, "Original "+sfx, e.slug)

	if rec := e.admin(http.MethodPost, "/admin/branches", url.Values{"name": {e.branch}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("create the branch: %d\n%s", rec.Code, rec.Body)
	}
	e.scan(&e.branchID, `SELECT id FROM hatamoto_branches WHERE name = $1`, e.branch)
	if rec := e.admin(http.MethodPost, "/admin/entities/"+e.pageID.String(), url.Values{"name": {e.branchTi}, "slug": {e.slug}, "status": {"published"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save the page on the branch: %d\n%s", rec.Code, rec.Body)
	}
	e.scan(&e.itemID, `SELECT i.id FROM hatamoto_changeset_items i JOIN hatamoto_branches b ON b.changeset_id = i.changeset_id WHERE b.id = $1 AND i.target_id = $2`, e.branchID, e.pageID.String())
	// Live changes the same page after the branch saved it.
	e.exec(`UPDATE hatamoto_entities SET name = $2, version = version + 1, updated_at = now() WHERE id = $1`, e.pageID, e.liveTi)
	return e
}

func (e *conflictEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Pool().Exec(context.Background(), q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

func (e *conflictEnv) scan(dst any, q string, args ...any) {
	e.t.Helper()
	if err := e.db.Pool().QueryRow(context.Background(), q, args...).Scan(dst); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// admin sends a request as the editor.
func (e *conflictEnv) admin(method, path string, form url.Values) *httptest.ResponseRecorder {
	e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	adminReq(req, e.token, e.csrf)
	rec := httptest.NewRecorder()
	e.srv.router.ServeHTTP(rec, req)
	return rec
}

// itemPath is the address of an action on the conflicting item.
func (e *conflictEnv) itemPath(action string) string {
	return "/admin/branches/" + e.branchID.String() + "/items/" + strconv.FormatInt(e.itemID, 10) + "/" + action
}

// conflictCell is the text of the Conflicts cell in the Branches list row of the branch.
var conflictCell = regexp.MustCompile(`(?s)<tr id="row-([0-9a-f-]+)".*?</tr>`)

// listedConflicts returns the Conflicts cell of the branch's row on the Branches list.
func (e *conflictEnv) listedConflicts() string {
	e.t.Helper()
	body := e.admin(http.MethodGet, "/admin/branches", nil).Body.String()
	for _, m := range conflictCell.FindAllStringSubmatch(body, -1) {
		if m[1] != e.branchID.String() {
			continue
		}
		cells := regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`).FindAllStringSubmatch(m[0], -1)
		if len(cells) < 3 {
			e.t.Fatalf("the branch row has %d cells: %s", len(cells), m[0])
		}
		return regexp.MustCompile(`<[^>]*>`).ReplaceAllString(cells[2][1], "")
	}
	e.t.Fatalf("the Branches list has no row for the branch:\n%.600s", body)
	return ""
}

// liveTokenOnPage is the live version the Branch page puts in the Keep branch form, as a browser would post it.
func (e *conflictEnv) liveTokenOnPage() string {
	e.t.Helper()
	page := e.admin(http.MethodGet, "/admin/branches/"+e.branchID.String(), nil).Body.String()
	m := regexp.MustCompile(`name="live" value="([^"]+)"`).FindStringSubmatch(page)
	if m == nil {
		e.t.Fatalf("the Keep branch form carries no live token:\n%.800s", page)
	}
	return m[1]
}

// TestKeepBranchNeedsLiveToken: a Keep without the live token, or with a stale one, is refused and changes nothing.
func TestKeepBranchNeedsLiveToken(t *testing.T) {
	e := newConflictEnv(t)
	var rev int
	e.scan(&rev, `SELECT branch_rev FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	var auditBefore int
	e.scan(&auditBefore, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'branch.conflict_keep'`)
	for name, live := range map[string]string{"missing": "", "stale": "stale-" + e.liveTokenOnPage()} {
		form := url.Values{"token": {strconv.Itoa(rev)}}
		if live != "" {
			form.Set("live", live)
		}
		if rec := e.admin(http.MethodPost, e.itemPath("keep"), form); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s token: keep = %d\n%s", name, rec.Code, rec.Body)
		}
		var revAfter, auditAfter int
		e.scan(&revAfter, `SELECT branch_rev FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
		e.scan(&auditAfter, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'branch.conflict_keep'`)
		if revAfter != rev || auditAfter != auditBefore {
			t.Errorf("%s token: rev %d (want %d), audit rows %d (want %d): the item must stay as it was", name, revAfter, rev, auditAfter, auditBefore)
		}
		if page := e.admin(http.MethodGet, "/admin/branches/"+e.branchID.String(), nil).Body.String(); !strings.Contains(page, "Changed on live since") {
			t.Errorf("%s token: the conflict is gone from the Branch page", name)
		}
	}
}

func TestKeepBranchRebasesItem(t *testing.T) {
	e := newConflictEnv(t)
	page := e.admin(http.MethodGet, "/admin/branches/"+e.branchID.String(), nil).Body.String()
	if !strings.Contains(page, "Changed on live since") || !strings.Contains(page, "Resolve 1 conflict first") {
		t.Fatalf("the Branch page shows no conflict:\n%.800s", page)
	}
	if got := e.listedConflicts(); got != "1" {
		t.Errorf("the list shows %q conflicts, want 1 (the page's count)", got)
	}
	var rev int
	var payload string
	e.scan(&rev, `SELECT branch_rev FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	e.scan(&payload, `SELECT payload::text FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	var auditBefore int
	e.scan(&auditBefore, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'branch.conflict_keep'`)

	live := e.liveTokenOnPage()
	rec := e.admin(http.MethodPost, e.itemPath("keep"), url.Values{"token": {strconv.Itoa(rev)}, "live": {live}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("keep = %d\n%s", rec.Code, rec.Body)
	}
	var base, after string
	var revAfter, version int
	var updatedAt time.Time
	e.scan(&version, `SELECT version FROM hatamoto_entities WHERE id = $1`, e.pageID)
	e.scan(&updatedAt, `SELECT updated_at FROM hatamoto_entities WHERE id = $1`, e.pageID)
	e.scan(&base, `SELECT base_token FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	e.scan(&after, `SELECT payload::text FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	e.scan(&revAfter, `SELECT branch_rev FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	if after != payload || revAfter != rev+1 {
		t.Errorf("the item after keep: rev %d (want %d), payload changed = %v", revAfter, rev+1, after != payload)
	}
	if want := changeset.EntityToken(version, updatedAt); base != want {
		t.Errorf("base token %q, want the live token %q", base, want)
	}
	var liveName string
	e.scan(&liveName, `SELECT name FROM hatamoto_entities WHERE id = $1`, e.pageID)
	if liveName != e.liveTi {
		t.Errorf("keep wrote live: name %q, want %q", liveName, e.liveTi)
	}
	page = e.admin(http.MethodGet, "/admin/branches/"+e.branchID.String(), nil).Body.String()
	if strings.Contains(page, "Changed on live since") || strings.Contains(page, "Resolve 1 conflict first") || !strings.Contains(page, "Merge into live") {
		t.Error("the conflict is still on the Branch page after Keep branch")
	}
	if got := e.listedConflicts(); got != "0" {
		t.Errorf("the list shows %q conflicts after keep, want 0", got)
	}
	var auditAfter int
	e.scan(&auditAfter, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'branch.conflict_keep'`)
	if auditAfter != auditBefore+1 {
		t.Errorf("branch.conflict_keep audit rows %d, want %d", auditAfter, auditBefore+1)
	}
}

func TestTakeLiveDropsItem(t *testing.T) {
	e := newConflictEnv(t)
	var rev int
	e.scan(&rev, `SELECT branch_rev FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	var auditBefore int
	e.scan(&auditBefore, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'branch.conflict_take_live'`)

	rec := e.admin(http.MethodPost, e.itemPath("take-live"), url.Values{"token": {strconv.Itoa(rev)}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("take live = %d\n%s", rec.Code, rec.Body)
	}
	var items int
	e.scan(&items, `SELECT count(*) FROM hatamoto_changeset_items WHERE id = $1`, e.itemID)
	if items != 0 {
		t.Errorf("the item is still on the branch")
	}
	var liveName string
	e.scan(&liveName, `SELECT name FROM hatamoto_entities WHERE id = $1`, e.pageID)
	if liveName != e.liveTi {
		t.Errorf("live name %q, want %q (take live must not write live)", liveName, e.liveTi)
	}
	var auditAfter int
	e.scan(&auditAfter, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'branch.conflict_take_live'`)
	if auditAfter != auditBefore+1 {
		t.Errorf("branch.conflict_take_live audit rows %d, want %d", auditAfter, auditBefore+1)
	}
	if got := e.listedConflicts(); got != "0" {
		t.Errorf("the list shows %q conflicts after take live, want 0", got)
	}
}
