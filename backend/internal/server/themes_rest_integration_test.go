//go:build integration

package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

// A write:themes key installs, replaces and activates themes through the real
// package manager: the signature rules of the admin apply, and every change is
// audited as the key.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run ThemesREST_InstallActivate
func TestThemesREST_InstallActivate(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs a migrated Postgres)")
	}
	trusted, err := packages.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := packages.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "themes-rest-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Themes REST IT")
	t.Setenv("PUBLIC_BASE_URL", "https://themes-rest-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("HATAMOTO_REGISTRY_URL", "off")
	t.Setenv("HATAMOTO_DEVELOPER_REGISTRY_URL", "off")
	t.Setenv("HATAMOTO_TRUSTED_KEYS", trusted.Public)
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
	reset := func() {
		for _, q := range []string{`DELETE FROM hatamoto_packages`, `DELETE FROM hatamoto_theme_settings`, `UPDATE hatamoto_package_config SET active_theme = NULL, allow_unsigned = false`} {
			_, _ = db.Pool().Exec(context.Background(), q)
		}
	}
	reset()
	t.Cleanup(reset)
	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if srv.renderErr != nil {
		t.Fatal(srv.renderErr)
	}

	ownerID := uuid.New()
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id,email,password_hash,role) VALUES ($1,$2,'x','owner')`,
		ownerID, "themes-rest-"+uuid.NewString()[:6]+"@example.test"); err != nil {
		t.Fatal(err)
	}
	newKey := func(name string, scope auth.APIKeyScope) *auth.APIKeyWithSecret {
		k, err := srv.apiKeyService.Create(ctx, &ownerID, &auth.CreateAPIKeyInput{Name: name, Scopes: []auth.APIKeyScope{scope}})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	themeKey := newKey("themes-ci", auth.ScopeWriteThemes)
	settingsKey := newKey("settings-ci", auth.ScopeWriteSettings)
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_admin_audit WHERE actor_key_id = $1`, themeKey.ID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_api_keys WHERE created_by=$1`, ownerID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_users WHERE id=$1`, ownerID)
	})
	ts := httptest.NewServer(srv.router)
	t.Cleanup(ts.Close)

	pack := func(name, version string, signer *packages.Key) []byte {
		t.Helper()
		raw, err := packages.PackFiles(map[string][]byte{
			packages.ThemeManifest: []byte(`{"name":"` + name + `","version":"` + version + `"}`),
			"partials/footer.html": []byte(`{{define "footer"}}<footer id="` + name + `"></footer>{{end}}`),
			"assets/css/base.css":  []byte(`body{background:#ffd}`),
		}, signer)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	do := func(key, path, contentType string, body []byte) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequest("POST", ts.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-API-Key", key)
		req.Header.Set("Content-Type", contentType)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = jsonx.Unmarshal(raw, &out, jsonx.Stored)
		return resp.StatusCode, out
	}
	msg := func(body map[string]any) string { s, _ := body["error"].(string); return s }
	upload := func(path string, raw []byte) (int, map[string]any) {
		return do(themeKey.PlainKey, "/api/v1/themes/upload"+path, "application/octet-stream", raw)
	}
	stored := func(name string) string {
		var v string
		_ = db.Pool().QueryRow(ctx, `SELECT version FROM hatamoto_packages WHERE kind='theme' AND name=$1`, name).Scan(&v)
		return v
	}

	// 1. A theme signed by a trusted key installs, inactive.
	if code, body := upload("", pack("kumo", "1.1.0", &trusted)); code != 201 || body["active"] != false || body["version"] != "1.1.0" {
		t.Fatalf("signed upload: %d %v", code, body)
	}
	// 2. Another signer is refused and nothing changes.
	if code, body := upload("", pack("kumo", "1.2.0", &other)); code != 422 || msg(body) == "" {
		t.Fatalf("untrusted signer: %d %v", code, body)
	}
	if v := stored("kumo"); v != "1.1.0" {
		t.Fatalf("stored version after a refused upload = %q", v)
	}
	// 3. Unsigned is refused while the opt-in is off.
	if code, body := upload("", pack("plain", "1.0.0", nil)); code != 422 {
		t.Fatalf("unsigned: %d %v", code, body)
	}
	if v := stored("plain"); v != "" {
		t.Fatalf("an unsigned theme was stored: %q", v)
	}
	// 4. A downgrade needs confirmation.
	if code, body := upload("", pack("kumo", "1.0.0", &trusted)); code != 409 || body["code"] != "confirmation_required" || body["downgrade"] != true {
		t.Fatalf("downgrade: %d %v", code, body)
	}
	if code, body := upload("?confirm=true", pack("kumo", "1.0.0", &trusted)); code != 201 || body["updated"] != true {
		t.Fatalf("confirmed downgrade: %d %v", code, body)
	}
	// 5. Activate (forced: the minimal theme may lack section types the content uses).
	if code, body := do(themeKey.PlainKey, "/api/v1/themes/kumo/activate", "application/json", []byte(`{"force":true}`)); code != 200 || body["active"] != "kumo" {
		t.Fatalf("activate: %d %v", code, body)
	}
	if got := srv.packages.ActiveTheme(); got != "kumo" {
		t.Fatalf("active theme = %q", got)
	}
	// 6. Both registries are off: no other way in.
	if code, body := do(themeKey.PlainKey, "/api/v1/themes/install", "application/json", []byte(`{"name":"other"}`)); code != 422 || msg(body) == "" {
		t.Fatalf("registry install: %d %v", code, body)
	}
	// 7. Every change is audited as the key.
	rows, err := db.Pool().Query(ctx, `SELECT action, actor_kind, actor_key_id::text, actor, COALESCE(detail->>'via', '')
		FROM hatamoto_admin_audit WHERE actor_key_id = $1 ORDER BY id`, themeKey.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	actions := map[string]bool{}
	for rows.Next() {
		var action, kind, keyID, actor, via string
		if err := rows.Scan(&action, &kind, &keyID, &actor, &via); err != nil {
			t.Fatal(err)
		}
		actions[action] = true
		if kind != "api_key" || keyID != themeKey.ID.String() || actor != "api-key:themes-ci" || via != "api" {
			t.Errorf("%s row = %q %q %q %q", action, kind, keyID, actor, via)
		}
	}
	if !actions["package.activate"] || len(actions) < 2 {
		t.Fatalf("audited actions = %v, want an install or update and an activate", actions)
	}
	// 8. Another scope cannot upload.
	if code, _ := do(settingsKey.PlainKey, "/api/v1/themes/upload", "application/octet-stream", pack("kumo", "1.5.0", &trusted)); code != 403 {
		t.Fatalf("write:settings key upload: %d", code)
	}
}
