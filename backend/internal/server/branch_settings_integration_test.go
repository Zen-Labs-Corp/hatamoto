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
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/user"
)

// settingsBranchEnv is a server with a branch holding no items, an owner and an editor, and a live site config
// seeded with known values.
type settingsBranchEnv struct {
	t          *testing.T
	srv        *Server
	db         *database.DB
	sfx        string
	branchID   uuid.UUID
	branchName string
	token      map[user.Role]string
	csrf       map[user.Role]string
	langTag    string
	baseURL    string
	zone       string
}

// newSettingsBranchEnv boots the server on DATABASE_URL, seeds the site config and creates the users. It skips
// without a database.
func newSettingsBranchEnv(t *testing.T) *settingsBranchEnv {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs a migrated Postgres)")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "branch-set-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Branch Settings IT")
	t.Setenv("PUBLIC_BASE_URL", "https://branch-set-it.example.test")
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
	e := &settingsBranchEnv{t: t, srv: srv, db: db, sfx: uuid.NewString()[:6], token: map[user.Role]string{}, csrf: map[user.Role]string{}}

	e.exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Settings IT') ON CONFLICT (id) DO NOTHING`)
	var oldName, oldColour, oldExtra string
	e.scan(&oldName, `SELECT company_name FROM hatamoto_site_config`)
	e.scan(&oldColour, `SELECT coalesce(primary_color, '') FROM hatamoto_site_config`)
	e.scan(&oldExtra, `SELECT theme_extra::text FROM hatamoto_site_config`)
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `UPDATE hatamoto_site_config SET company_name = $1, primary_color = NULLIF($2, ''), theme_extra = $3::jsonb`, oldName, oldColour, oldExtra)
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_branches WHERE name = $1`, e.branchName)
	})
	e.exec(`UPDATE hatamoto_site_config SET company_name = 'Old title', primary_color = '#0a5cff',
		theme_extra = '{"keep":true}'::jsonb`)
	e.scan(&e.langTag, `SELECT coalesce(nullif(language, ''), 'en') FROM hatamoto_site_config`)
	e.scan(&e.baseURL, `SELECT coalesce(public_base_url, '') FROM hatamoto_site_config`)
	e.scan(&e.zone, `SELECT coalesce(nullif(timezone, ''), 'UTC') FROM hatamoto_site_config`)
	if _, err := srv.siteConfig.Get(ctx); err != nil {
		t.Fatal(err)
	}
	srv.siteConfig.Invalidate()

	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []user.Role{user.RoleOwner, user.RoleEditor} {
		u, err := srv.userRepo.Create(ctx, &user.CreateUserInput{Email: string(role) + "-" + e.sfx + "@example.test", Role: role, Name: string(role)}, hash)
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
		e.token[role] = tok
		e.csrf[role] = adminToken(t, srv.router, tok)
	}

	// The owner creates the branch (which switches the owner's session); the editor then switches onto it.
	e.branchName = "Settings QA " + e.sfx
	if rec := e.admin(user.RoleOwner, http.MethodPost, "/admin/branches", url.Values{"name": {e.branchName}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("create the branch: %d\n%s", rec.Code, rec.Body)
	}
	e.scan(&e.branchID, `SELECT id FROM hatamoto_branches WHERE name = $1`, e.branchName)
	if rec := e.admin(user.RoleEditor, http.MethodPost, "/admin/branches/switch", url.Values{"branch": {e.branchID.String()}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("the editor switches to the branch: %d\n%s", rec.Code, rec.Body)
	}
	return e
}

// exec runs a statement on the test database.
func (e *settingsBranchEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Pool().Exec(context.Background(), q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// scan reads one value from the test database.
func (e *settingsBranchEnv) scan(dst any, q string, args ...any) {
	e.t.Helper()
	if err := e.db.Pool().QueryRow(context.Background(), q, args...).Scan(dst); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// admin sends an admin request as the role's session.
func (e *settingsBranchEnv) admin(role user.Role, method, path string, form url.Values) *httptest.ResponseRecorder {
	e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	adminReq(req, e.token[role], e.csrf[role])
	rec := httptest.NewRecorder()
	e.srv.router.ServeHTTP(rec, req)
	return rec
}

// colourForm is the Colours and fonts form as the page posts it, with the brand colour set.
func (e *settingsBranchEnv) colourForm(primary string) url.Values {
	return url.Values{"primary": {primary}, "secondary": {"#64748b"}, "accent": {"#f59e0b"}, "background": {"#ffffff"}, "text": {"#1e293b"},
		"font": {"Inter, sans-serif"}, "heading_font": {"Inter, sans-serif"}, "radius_sm": {"4px"}, "radius_md": {"8px"}, "radius_lg": {"16px"}}
}

// stageThree saves a brand colour, a site title and one theme string on the branch as the owner.
func (e *settingsBranchEnv) stageThree() {
	e.t.Helper()
	posts := []struct {
		path string
		form url.Values
	}{
		{"/admin/theme/colours", e.colourForm("#112233")},
		{"/admin/settings/general/identity", url.Values{"name": {"New title"}, "url": {e.baseURL}, "language": {e.langTag}, "timezone": {e.zone}}},
		{"/admin/theme/strings", url.Values{"locale": {e.langTag}, "s_back_to_home": {"Back home, branch"}}},
	}
	for _, p := range posts {
		if rec := e.admin(user.RoleOwner, http.MethodPost, p.path, p.form); rec.Code != http.StatusSeeOther {
			e.t.Fatalf("POST %s on the branch: %d\n%s", p.path, rec.Code, rec.Body)
		}
	}
}

// liveRow is the live site config row as text, for before and after comparisons.
func (e *settingsBranchEnv) liveRow() string {
	var s string
	e.scan(&s, `SELECT c::text FROM hatamoto_site_config c`)
	return s
}

// branchItems lists "kind target" for the items of the branch changeset, sorted.
func (e *settingsBranchEnv) branchItems() []string {
	e.t.Helper()
	rows, err := e.db.Pool().Query(context.Background(), `SELECT i.kind || ' ' || i.target_id FROM hatamoto_changeset_items i
		JOIN hatamoto_branches b ON b.changeset_id = i.changeset_id WHERE b.id = $1 ORDER BY 1`, e.branchID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// An owner saves a colour, the site title and a theme string on a branch: the live row, the public home page and
// the audit log stay as they were, and the branch changeset holds one item per key.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run TestBranchSettings
func TestBranchSettingsLiveUnchanged(t *testing.T) {
	e := newSettingsBranchEnv(t)
	var auditBefore int
	e.scan(&auditBefore, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'settings.updated'`)
	before := e.liveRow()
	home := func() string {
		rec := httptest.NewRecorder()
		e.srv.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		return rec.Body.String()
	}
	pubBefore := home()

	e.stageThree()

	if after := e.liveRow(); after != before {
		t.Errorf("the live site config changed on a branch save:\nbefore %s\nafter  %s", before, after)
	}
	if pub := home(); pub != pubBefore || strings.Contains(pub, "#112233") || strings.Contains(pub, "New title") {
		t.Error("the public home page changed on a branch save")
	}
	items := e.branchItems()
	want := []string{
		"site_settings site:company_name",
		"site_settings site:primary_color",
		"site_settings site:theme_extra.themeStrings.default." + e.langTag + ".back_to_home",
	}
	if strings.Join(items, "\n") != strings.Join(want, "\n") {
		t.Errorf("branch items = %q, want %q", items, want)
	}
	var auditAfter int
	e.scan(&auditAfter, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'settings.updated'`)
	if auditAfter != auditBefore {
		t.Errorf("settings.updated audit rows %d, want %d", auditAfter, auditBefore)
	}
}

// An editor on a branch cannot save settings: 403 and no item.
func TestBranchSettingsEditorRefused(t *testing.T) {
	e := newSettingsBranchEnv(t)
	for _, p := range []string{"/admin/theme/colours", "/admin/settings/general/identity", "/admin/theme/strings"} {
		form := e.colourForm("#112233")
		if rec := e.admin(user.RoleEditor, http.MethodPost, p, form); rec.Code != http.StatusForbidden {
			t.Errorf("editor POST %s = %d, want 403", p, rec.Code)
		}
	}
	if items := e.branchItems(); len(items) != 0 {
		t.Errorf("an editor staged %q", items)
	}
}

// Publishing the branch changeset applies the three keys to the live row, keeps the other theme_extra keys and
// makes the cached site config show the new title. The branch merge is not built yet, so the round trip goes through
// the engine directly.
func TestBranchSettingsPublishRoundTrip(t *testing.T) {
	e := newSettingsBranchEnv(t)
	e.stageThree()
	var csID int64
	e.scan(&csID, `SELECT changeset_id FROM hatamoto_branches WHERE id = $1`, e.branchID)
	ctx := context.Background()
	if _, err := e.srv.siteConfig.Get(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.srv.changesets.Publish(ctx, csID); err != nil {
		t.Fatalf("publish the branch changeset: %v", err)
	}

	var name, colour, extra string
	e.scan(&name, `SELECT company_name FROM hatamoto_site_config`)
	e.scan(&colour, `SELECT primary_color FROM hatamoto_site_config`)
	e.scan(&extra, `SELECT theme_extra::text FROM hatamoto_site_config`)
	if name != "New title" || colour != "#112233" {
		t.Errorf("live title %q colour %q, want New title and #112233", name, colour)
	}
	for _, want := range []string{`"keep": true`, "Back home, branch"} {
		if !strings.Contains(extra, want) {
			t.Errorf("theme_extra %s lacks %s", extra, want)
		}
	}
	var cfg *siteconfig.Config
	cfg, err := e.srv.siteConfig.Get(ctx)
	if err != nil || cfg.CompanyName != "New title" {
		t.Errorf("Store.Get after publish = %v, %v; want the new title", cfg, err)
	}
}
