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
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/user"
)

// An editor works on a branch through the whole server: a page edit, a menu save and a status change land as three
// items of the branch changeset, and nothing live changes (the rows, the public page, the review queue and the
// entry references stay as they were) until the editor switches back to Live.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run TestBranchSaveStagesItemLiveUnchanged
func TestBranchSaveStagesItemLiveUnchanged(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs a migrated Postgres)")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "branch-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Branch IT")
	t.Setenv("PUBLIC_BASE_URL", "https://branch-it.example.test")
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	scan := func(dst any, q string, args ...any) {
		t.Helper()
		if err := db.Pool().QueryRow(ctx, q, args...).Scan(dst); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if srv.renderErr != nil {
		t.Fatal(srv.renderErr)
	}

	sfx := uuid.NewString()[:6]
	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	editor, err := srv.userRepo.Create(ctx, &user.CreateUserInput{Email: "editor-" + sfx + "@example.test", Role: user.RoleEditor, Name: "Edith Editor"}, hash)
	if err != nil {
		t.Fatal(err)
	}
	completeProfile(t, srv, editor)
	token, err := srv.authService.IssueSession(ctx, editor.ID, "it", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_users WHERE id=$1`, editor.ID)
	})
	csrf := adminToken(t, srv.router, token)
	admin := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req := httptest.NewRequest(method, path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		adminReq(req, token, csrf)
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)
		return rec
	}

	// Fixtures: a published page and a draft page, and a menu with one item.
	var schemaID uuid.UUID
	scan(&schemaID, `SELECT id FROM hatamoto_entity_schemas WHERE slug = 'page'`)
	pageID, draftID := uuid.New(), uuid.New()
	pageSlug, draftSlug := "about-"+sfx, "soon-"+sfx
	oldTitle, newTitle, draftTitle := "About "+sfx, "About, edited on the branch "+sfx, "Soon "+sfx
	exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Branch IT') ON CONFLICT (id) DO NOTHING`)
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes) VALUES ($1,$2,$3,$4,'published',now(),'{"content":"<p>Body.</p>"}'::jsonb)`, pageID, schemaID, oldTitle, pageSlug)
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,attributes) VALUES ($1,$2,$3,$4,'draft','{"content":"<p>Soon.</p>"}'::jsonb)`, draftID, schemaID, draftTitle, draftSlug)
	menuName := "Branch menu " + sfx
	rec := admin(http.MethodPost, "/admin/theme/menus", url.Values{"name": {menuName}, "location": {"footer"}})
	menuID := strings.TrimPrefix(rec.Header().Get("Location"), "/admin/theme/menus?created=")
	if rec.Code != http.StatusSeeOther || menuID == "" {
		t.Fatalf("create the menu: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_menus WHERE id=$1`, menuID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_branches WHERE name=$1`, "QA branch "+sfx)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE id = ANY($1)`, []uuid.UUID{pageID, draftID})
	})
	menuForm := func(extra bool) url.Values {
		f := url.Values{"name": {menuName}, "location": {"footer"}, "_op": {"save"},
			"i.0.label": {"Home"}, "i.0.type": {"custom"}, "i.0.depth": {"0"}, "i.0.url": {"/"}}
		if extra {
			f.Set("i.1.label", "Extra")
			f.Set("i.1.type", "custom")
			f.Set("i.1.depth", "0")
			f.Set("i.1.url", "/extra")
		}
		return f
	}
	if rec := admin(http.MethodPost, "/admin/theme/menus/"+menuID, menuForm(false)); rec.Code != http.StatusSeeOther {
		t.Fatalf("save the live menu: %d\n%s", rec.Code, rec.Body)
	}

	// What must not move: the rows of the type, the menu and its items, the entry references, the review queue.
	snapshot := func() string {
		var s string
		scan(&s, `SELECT
			coalesce((SELECT string_agg(e::text, '|' ORDER BY e.id) FROM hatamoto_entities e WHERE e.id = ANY($1)), '') || '#' ||
			coalesce((SELECT string_agg(m::text, '|') FROM hatamoto_menus m WHERE m.id = $2), '') || '#' ||
			coalesce((SELECT string_agg(i::text, '|' ORDER BY i.id) FROM hatamoto_menu_items i WHERE i.menu_id = $2), '') || '#' ||
			coalesce((SELECT string_agg(r::text, '|' ORDER BY r.user_id, r.field_path) FROM hatamoto_entry_refs r WHERE r.user_entity_id = ANY($3)), '')`,
			[]uuid.UUID{pageID, draftID}, menuID, []uuid.UUID{pageID, draftID})
		return s
	}
	queue := func() int {
		rows, err := srv.changesets.PendingStages(ctx, 1000)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	publicTitle := func() string {
		req := httptest.NewRequest(http.MethodGet, "/"+pageSlug, nil)
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	before, queued := snapshot(), queue()
	if body := publicTitle(); !strings.Contains(body, oldTitle) {
		t.Fatalf("the public page does not show %q before the test starts:\n%.400s", oldTitle, body)
	}

	// 1. Create the branch; that switches the session to it.
	branchName := "QA branch " + sfx
	rec = admin(http.MethodPost, "/admin/branches", url.Values{"name": {branchName}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create the branch: %d\n%s", rec.Code, rec.Body)
	}
	var branchID uuid.UUID
	scan(&branchID, `SELECT id FROM hatamoto_branches WHERE name = $1`, branchName)
	var onBranch *uuid.UUID
	scan(&onBranch, `SELECT s.branch_id FROM hatamoto_sessions s JOIN hatamoto_users u ON u.id = s.user_id WHERE u.id = $1 ORDER BY s.created_at DESC LIMIT 1`, editor.ID)
	if onBranch == nil || *onBranch != branchID {
		t.Fatalf("the session branch = %v, want %s", onBranch, branchID)
	}

	// 2. Edit the page, save the menu with an extra item and publish the draft.
	if rec := admin(http.MethodPost, "/admin/entities/"+pageID.String(), url.Values{"name": {newTitle}, "slug": {pageSlug}, "status": {"published"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save the page on the branch: %d\n%s", rec.Code, rec.Body)
	}
	if rec := admin(http.MethodPost, "/admin/theme/menus/"+menuID, menuForm(true)); rec.Code != http.StatusSeeOther {
		t.Fatalf("save the menu on the branch: %d\n%s", rec.Code, rec.Body)
	}
	if rec := admin(http.MethodPost, "/admin/entities/"+draftID.String()+"/status", url.Values{"status": {"published"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("publish the draft on the branch: %d\n%s", rec.Code, rec.Body)
	}

	// 3. Live did not change.
	if after := snapshot(); after != before {
		t.Errorf("live rows changed on a branch save:\nbefore %s\nafter  %s", before, after)
	}
	if body := publicTitle(); !strings.Contains(body, oldTitle) || strings.Contains(body, newTitle) {
		t.Error("the public page no longer shows the live title")
	}
	var status string
	scan(&status, `SELECT status FROM hatamoto_entities WHERE id = $1`, draftID)
	if status != "draft" {
		t.Errorf("the draft is %q, want draft (a branch status takes effect at merge)", status)
	}
	if got := queue(); got != queued {
		t.Errorf("review queue %d, want %d", got, queued)
	}

	// 4. The branch holds one item per object.
	var items int
	scan(&items, `SELECT count(*) FROM hatamoto_changeset_items i JOIN hatamoto_branches b ON b.changeset_id = i.changeset_id WHERE b.id = $1`, branchID)
	if items != 3 {
		t.Errorf("branch items = %d, want 3", items)
	}
	page := admin(http.MethodGet, "/admin/branches/"+branchID.String(), nil)
	for _, want := range []string{newTitle, menuName, draftTitle} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("the Branch page does not list %q", want)
		}
	}
	editorPage := admin(http.MethodGet, "/admin/entities/"+pageID.String(), nil)
	if !strings.Contains(editorPage.Body.String(), newTitle) || !strings.Contains(editorPage.Body.String(), "data-hm-branch-strip") {
		t.Error("the entry editor on the branch does not show the branch title and the strip")
	}

	// 5. Switching to Live removes the strip and shows the live title.
	if rec := admin(http.MethodPost, "/admin/branches/switch", url.Values{"branch": {"live"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("switch to Live: %d\n%s", rec.Code, rec.Body)
	}
	live := admin(http.MethodGet, "/admin/entities/"+pageID.String(), nil).Body.String()
	if strings.Contains(live, "data-hm-branch-strip") || strings.Contains(live, newTitle) || !strings.Contains(live, oldTitle) {
		t.Error("after switching to Live the editor still shows the branch")
	}
}
