//go:build integration

package server

import (
	"context"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/comment/identity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// An installed mirrored pack (right-to-left script) drives whole public pages:
// lang, dir and the pack text, escaped exactly once. An en locale and the admin
// login page stay left to right.
func TestMirroredPackRTLPages(t *testing.T) {
	ctx := context.Background()
	tag := i18ntest.MirroredTag
	e := newWireEnv(t, nil)
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := e.db.Pool().Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`UPDATE hatamoto_site_config SET language=$1, locales=$2::jsonb`, tag,
		`[{"tag":"`+tag+`","segment":""},{"tag":"en","segment":"en"}]`)
	schemaID := uuid.New()
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,'RTL pages','rtl-pages','{"type":"object"}','{"url_pattern":"/{slug}"}')`, schemaID)
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,locale,status,published_at,attributes)
		VALUES ($1,$2,'Home','home',$3,'published',now(),'{}'::jsonb)`, uuid.New(), schemaID, tag)
	slug := "rtl-" + uuid.NewString()[:6]
	exec(`INSERT INTO hatamoto_forms (id,name,slug,fields,settings,status) VALUES ($1,'RTL form',$2,$3::jsonb,'{}'::jsonb,'active')`,
		uuid.New(), slug, `[{"name":"email","label":"Email","type":"email","required":true,"position":1}]`)

	s, _ := e.server(t, "/admin")
	e.addOwner(t, s)
	t.Cleanup(func() {
		_, _ = e.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_packages WHERE kind = 'language-pack'`)
	})
	if err := s.packages.SetAllowUnsigned(ctx, true, nil, ""); err != nil {
		t.Fatal(err)
	}

	// Every pack text carries a literal & to check the single escaping.
	amp := func(s string) string { return i18ntest.Mirrored(s) + " & co" }
	themeCat, err := i18n.ThemeCatalog(render.BuiltinStrings())
	if err != nil {
		t.Fatal(err)
	}
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, tag, amp)
	th := i18ntest.PackFile(themeCat, i18n.ScopePublic, tag, amp)
	pub.Entries = append(pub.Entries, th.Entries...)
	files, err := i18ntest.Files(tag, "1.0.0", i18n.FormatMax, &pub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := packages.PackFiles(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.packages.Install(ctx, raw, packages.InstallRequest{Source: packages.SourceUpload, AllowLanguagePack: true}); err != nil {
		t.Fatal(err)
	}
	english := func(id string) string {
		t.Helper()
		en, ok := i18n.Public().Lookup(id)
		if !ok {
			t.Fatalf("unknown core id %s", id)
		}
		return en.Text
	}
	// Packs compile in the background after an install.
	compiled := false
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if s.i18n.Get(ctx).For(tag).T("core.page.not_found") == amp(english("core.page.not_found")) {
			compiled = true
			break
		}
	}
	if !compiled {
		t.Fatalf("the installed pack for %s did not compile within 10s", tag)
	}

	esc := func(id string) string { return template.HTMLEscapeString(amp(english(id))) }
	themeEsc := func(key string) string { return template.HTMLEscapeString(amp(render.BuiltinStrings()[key])) }
	const rtl = `<html lang="en-Arab-XB" dir="rtl"`
	pages := map[string]string{}
	check := func(name string, got, want int, body string, wants ...string) {
		t.Helper()
		pages[name] = body
		if got != want {
			t.Errorf("%s: status %d, want %d:\n%.400s", name, got, want, body)
		}
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q in:\n%.600s", name, w, body)
			}
		}
	}

	rec := get(s, "/")
	check("home", rec.Code, http.StatusOK, rec.Body.String(), rtl, themeEsc("skip_to_content"))
	rec = get(s, "/missing")
	check("404", rec.Code, http.StatusNotFound, rec.Body.String(), rtl, "<title>"+esc("core.page.not_found"))
	rec = get(s, "/f/"+slug+"?form_error=1")
	check("form error", rec.Code, http.StatusOK, rec.Body.String(), rtl, themeEsc("contact_form_error"))

	confirm := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/-/comments/confirm/x", nil)
		s.writeCommentConfirm(rec, req, http.StatusNotFound, &render.CommentConfirmView{Invalid: true}, identity.PageData{State: identity.PageInvalid})
		return rec
	}
	rec = confirm()
	check("identity themed", rec.Code, http.StatusNotFound, rec.Body.String(), rtl, esc("core.comment_page.expired_title"))
	handlers := s.renderHandlers
	s.renderHandlers = nil
	t.Cleanup(func() { s.renderHandlers = handlers })
	rec = confirm()
	check("identity fallback", rec.Code, http.StatusNotFound, rec.Body.String(), `<html lang="en-Arab-XB" dir="rtl">`, esc("core.comment_page.expired_title"))
	s.renderHandlers = handlers

	s.comments = comment.New(s.db, s.cfg.Secret, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec = get(s, commentUnsubscribePrefix+"not-a-token")
	check("unsubscribe", rec.Code, http.StatusNotFound, rec.Body.String(), `<html lang="en-Arab-XB" dir="rtl">`, esc("core.unsubscribe.invalid_title"))

	// Left to right contrast, and the admin login page.
	rec = get(s, "/en/missing")
	check("en 404", rec.Code, http.StatusNotFound, rec.Body.String(), `<html lang="en"`, english("core.page.not_found"))
	if strings.Contains(rec.Body.String(), " dir=") {
		t.Errorf("en 404 prints a dir attribute")
	}
	rec = get(s, "/admin/login")
	check("admin login", rec.Code, http.StatusOK, rec.Body.String())
	if body := rec.Body.String(); strings.Contains(body, `dir="rtl"`) {
		t.Errorf("admin login is right to left (want left to right):\n%.400s", body)
	}

	// Single escaping on every RTL page.
	strip := regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>`)
	bare := regexp.MustCompile(`&[^a-z#]`)
	for name, body := range pages {
		if name == "en 404" || name == "admin login" {
			continue
		}
		if strings.Contains(body, "&amp;amp;") || strings.Contains(body, `\u0026amp;`) {
			t.Errorf("%s: pack text escaped twice", name)
		}
		if m := bare.FindString(strip.ReplaceAllString(body, "")); m != "" {
			t.Errorf("%s: bare & in HTML: %q", name, m)
		}
	}
}
