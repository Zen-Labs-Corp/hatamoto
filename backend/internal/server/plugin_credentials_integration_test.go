//go:build integration

package server

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/core/internal/user"
	"hatamoto.dev/sdk"
)

// A process that builds a server without serving (static export and any
// other CLI) must leave the plugin database passwords alone: the running
// server's pools log in with them. Only the serve command rotates.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run PluginCredentialsSurviveCLIProcess
func TestPluginCredentialsSurviveCLIProcess_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs a migrated Postgres)")
	}
	key, err := packages.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "credkeep-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Credkeep IT")
	t.Setenv("PUBLIC_BASE_URL", "https://credkeep-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("HATAMOTO_REGISTRY_URL", "off")
	t.Setenv("HATAMOTO_TRUSTED_KEYS", key.Public)
	credKeepConfig := func(rotate bool) *config.Config {
		t.Helper()
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		cfg.Plugins.RotateCredentials = rotate // what serve sets; config.Load never does
		return cfg
	}
	cfgA := credKeepConfig(true)
	ctx := context.Background()
	db, err := database.New(ctx, cfgA.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	reset := func() {
		for _, q := range []string{
			`DELETE FROM hatamoto_packages WHERE name = 'credkeep'`,
			`DELETE FROM hatamoto_plugin_grants WHERE plugin = 'credkeep'`,
			`DELETE FROM hatamoto_plugin_credentials WHERE plugin = 'credkeep'`,
		} {
			_, _ = db.Pool().Exec(context.Background(), q)
		}
	}
	reset()
	t.Cleanup(reset)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// The running server: installs the plugin.
	srvA := New(cfgA, db, logger)
	if srvA.renderErr != nil {
		t.Fatal(srvA.renderErr)
	}
	hash, _ := auth.HashPassword("a-long-enough-password")
	owner, err := srvA.userRepo.Create(ctx, &user.CreateUserInput{Email: "credkeep-" + uuid.NewString()[:6] + "@example.test", Role: user.RoleOwner, Name: "Owner"}, hash)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_users WHERE id=$1`, owner.ID)
	})
	completeProfile(t, srvA, owner)
	token, err := srvA.authService.IssueSession(ctx, owner.ID, "it", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	csrf := adminToken(t, srvA.router, token)
	mjson, _ := jsonx.Marshal(sdk.Manifest{Name: "credkeep", Version: "1.0.0", SDK: "^0.22.2", Permissions: []string{sdk.PermKV}})
	data, err := packages.PackFiles(map[string][]byte{
		packages.PluginManifest: mjson, packages.PluginWasm: plugintest.Build(t, "capa"),
	}, &key)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrf)
	fw, _ := mw.CreateFormFile("package", "x.hmp")
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/plugins/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	adminReq(req, token, csrf)
	rec := httptest.NewRecorder()
	srvA.router.ServeHTTP(rec, req)
	m := regexp.MustCompile(`name="staged" value="([^"]+)"`).FindStringSubmatch(rec.Body.String())
	if rec.Code != 200 || m == nil {
		t.Fatalf("upload: %d\n%s", rec.Code, rec.Body.String())
	}
	form := url.Values{"staged": {m[1]}, "permission": {"kv"}}
	req = httptest.NewRequest("POST", "/admin/plugins/install", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	adminReq(req, token, csrf)
	rec = httptest.NewRecorder()
	srvA.router.ServeHTTP(rec, req)
	if rec.Code != 303 {
		t.Fatalf("install: %d %s", rec.Code, rec.Body.String())
	}

	credKeepStored := func() (pw string, rotated time.Time, ok bool) {
		err := db.Pool().QueryRow(ctx, `SELECT password, rotated_at FROM hatamoto_plugin_credentials WHERE plugin = 'credkeep'`).Scan(&pw, &rotated)
		return pw, rotated, err == nil
	}
	pw1, at1, ok := credKeepStored()
	if !ok {
		t.Skip("plugin role not provisioned: database user lacks CREATEROLE")
	}

	// A CLI-like process: default config, never started.
	srvB := New(credKeepConfig(false), db, logger)
	if srvB.renderErr != nil {
		t.Fatal(srvB.renderErr)
	}
	if pw, at, _ := credKeepStored(); pw != pw1 || !at.Equal(at1) {
		t.Fatal("a process that does not serve rotated the plugin password")
	}
	var role string
	if err := db.Pool().QueryRow(ctx, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'hm\_p\_%credkeep'`).Scan(&role); err != nil {
		t.Fatalf("plugin role: %v", err)
	}
	cc := db.Pool().Config().ConnConfig.Copy()
	cc.User, cc.Password = role, pw1
	c, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		t.Fatalf("the running server's password stopped working: %v", err)
	}
	c.Close(ctx)
	if err := srvA.pluginDB.KVSet(ctx, "credkeep", "k", jsontext.Value("1"), 0); err != nil {
		t.Fatalf("running server's kv: %v", err)
	}

	// The serve process still rotates at plugin load.
	srvC := New(credKeepConfig(true), db, logger)
	if srvC.renderErr != nil {
		t.Fatal(srvC.renderErr)
	}
	if pw, _, _ := credKeepStored(); pw == pw1 {
		t.Fatal("the serve process did not rotate the plugin password")
	}
}
