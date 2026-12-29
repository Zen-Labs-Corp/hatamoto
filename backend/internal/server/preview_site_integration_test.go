//go:build integration

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/previewsite"
)

// previewReq sends one request through the real router with the given cookies.
func (r *shareRig) previewReq(method, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r.t.Helper()
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.RemoteAddr = "198.51.100.7:4000"
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Dest", "document")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.srv.router.ServeHTTP(rec, req)
	return rec
}

// cookieNamed returns the cookie a response sets, or nil.
func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (r *shareRig) auditCount(action, target string) int {
	r.t.Helper()
	var n int
	if err := r.db.Pool().QueryRow(r.ctx, `SELECT count(*) FROM hatamoto_admin_audit WHERE action=$1 AND target=$2`, action, target).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// TestPreviewSiteEndToEnd walks one shared preview site from creation to the sweep on a real
// database and the real router.
func TestPreviewSiteEndToEnd(t *testing.T) {
	r := newShareRig(t)
	if r.srv.previewSites == nil || r.srv.previewSiteGate == nil {
		t.Fatal("preview sites are not wired")
	}
	draft, live, gone := "draft-page-"+r.sfx, "live-page-"+r.sfx, "gone-page-"+r.sfx
	r.entity(draft, "draft")
	liveID := r.entity(live, "published")
	r.entity(gone, "archived")

	tok, site, err := r.srv.previewSites.Create(r.ctx, previewsite.CreateInput{
		Name: "Board review", Password: "pw", TTL: previewsite.Lifetimes["1d"], IncludeDrafts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_preview_sites WHERE id=$1`, site.ID)
	})

	// A1/ISC-4,5: the password page, a wrong password, the right one, then the drafts.
	if rec := r.previewReq("GET", "/preview/"+tok, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatalf("password page: %d %.200s", rec.Code, rec.Body)
	}
	if rec := r.previewReq("POST", "/preview/"+tok, url.Values{"password": {"nope"}}); rec.Code != 401 {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	if r.auditCount("preview_site.open_first", site.ID.String()) != 0 {
		t.Fatal("a wrong password counted as an open")
	}
	rec := r.previewReq("POST", "/preview/"+tok, url.Values{"password": {"pw"}})
	if rec.Code != 303 || rec.Header().Get("Location") != "/" {
		t.Fatalf("right password: %d %v", rec.Code, rec.Header())
	}
	cookie := cookieNamed(rec, "hm_preview")
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v", cookie)
	}

	if rec := r.previewReq("GET", "/"+draft, nil); rec.Code != 404 {
		t.Fatalf("draft without cookie: %d", rec.Code)
	}
	rec = r.previewReq("GET", "/"+draft, nil, cookie)
	if rec.Code != 200 {
		t.Fatalf("draft with cookie: %d %.300s\n%s", rec.Code, rec.Body, r.logs)
	}
	body := rec.Body.String()
	for _, want := range []string{"Draft " + draft, `class="hm-pvsite-bar"`, "Preview of", "Exit preview"} {
		if !strings.Contains(body, want) {
			t.Errorf("draft page lacks %q", want)
		}
	}
	if rec := r.previewReq("GET", "/"+gone, nil, cookie); rec.Code != 404 {
		t.Errorf("archived entry with cookie: %d", rec.Code)
	}

	// A2/ISC-6: never cached, never indexed; nothing leaks to a visitor without the cookie.
	h := rec.Header()
	if !strings.Contains(h.Get("Cache-Control"), "no-store") || !strings.Contains(h.Get("X-Robots-Tag"), "noindex") || !strings.Contains(h.Get("Vary"), "Cookie") {
		t.Errorf("headers = %v", h)
	}
	if rec := r.previewReq("GET", "/"+draft, nil); rec.Code != 404 {
		t.Errorf("draft leaked to a visitor after a preview request: %d", rec.Code)
	}
	if rec := r.previewReq("GET", "/"+live, nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "hm-pvsite-bar") {
		t.Errorf("live page for a visitor: %d, bar present: %v", rec.Code, strings.Contains(rec.Body.String(), "hm-pvsite-bar"))
	}

	// Live edits show on the next request.
	r.exec(`UPDATE hatamoto_entities SET name='Edited title' WHERE id=$1`, liveID)
	if rec := r.previewReq("GET", "/"+live, nil, cookie); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Edited title") {
		t.Errorf("edit not shown under the cookie: %d", rec.Code)
	}

	// A5/ISC-9: writes are refused under the cookie.
	if rec := r.previewReq("POST", "/forms/contact/submit", url.Values{"x": {"y"}}, cookie); rec.Code != 409 {
		t.Errorf("form post: %d", rec.Code)
	}
	if rec := r.previewReq("POST", "/-/comments/"+uuid.NewString(), url.Values{"body": {"hi"}}, cookie); rec.Code != 409 {
		t.Errorf("comment post: %d", rec.Code)
	}

	// ISC-10: a second open does not audit again.
	if rec := r.previewReq("POST", "/preview/"+tok, url.Values{"password": {"pw"}}); rec.Code != 303 {
		t.Fatalf("second open: %d", rec.Code)
	}
	if n := r.auditCount("preview_site.open_first", site.ID.String()); n != 1 {
		t.Errorf("open_first rows = %d, want 1", n)
	}

	// ISC-A-4: with an as-of cookie and an owner session the past view wins and says the preview is paused.
	ownerID := uuid.New()
	if r.srv.asOf != nil {
		r.srv.asOf.validate = func(_ context.Context, tok string) (*auth.Claims, error) {
			if tok == "owner" {
				return &auth.Claims{UserID: ownerID, Role: "owner"}, nil
			}
			return nil, auth.ErrInvalidToken
		}
		var at time.Time
		if err := r.db.Pool().QueryRow(r.ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		asOf := &http.Cookie{Name: asOfCookie, Value: r.srv.asOf.sign(at.UTC(), ownerID, time.Now().Add(time.Hour))}
		session := &http.Cookie{Name: auth.SessionCookieName, Value: "owner"}
		rec := r.previewReq("GET", "/"+live, nil, cookie, asOf, session)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Preview paused while viewing a past date.") || strings.Contains(rec.Body.String(), "hm-pvsite-bar") {
			t.Errorf("as-of with preview: %d paused=%v pvbar=%v", rec.Code,
				strings.Contains(rec.Body.String(), "Preview paused"), strings.Contains(rec.Body.String(), "hm-pvsite-bar"))
		}
	} else {
		t.Error("as-of gate is not wired")
	}

	// A3/ISC-8: a revoked site answers 410 on its link and under its cookie, and clears the cookie.
	if ok, err := r.srv.previewSites.Revoke(r.ctx, site.ID); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	rec = r.previewReq("GET", "/preview/"+tok, nil)
	if rec.Code != 410 || !strings.Contains(rec.Body.String(), "This preview has ended") {
		t.Errorf("revoked link: %d %.200s", rec.Code, rec.Body)
	}
	rec = r.previewReq("GET", "/"+live, nil, cookie)
	if rec.Code != 410 || !strings.Contains(rec.Body.String(), "This preview has ended") {
		t.Errorf("revoked cookie: %d", rec.Code)
	}
	if c := cookieNamed(rec, "hm_preview"); c == nil || c.MaxAge >= 0 && c.Value != "" {
		t.Errorf("cookie not cleared: %+v", c)
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Errorf("410 headers = %v", rec.Header())
	}
	if rec := r.previewReq("GET", "/preview/"+strings.Repeat("a", 43), nil); rec.Code != 404 {
		t.Errorf("unknown token: %d", rec.Code)
	}

	// A4/ISC-11: the sweep removes a site that ended more than an hour ago; exit clears the cookie.
	r.exec(`UPDATE hatamoto_preview_sites SET revoked_at = now() - interval '2 hours', expires_at = now() - interval '2 hours' WHERE id=$1`, site.ID)
	if err := r.srv.sweepPreviewSites(r.ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.db.Pool().QueryRow(r.ctx, `SELECT count(*) FROM hatamoto_preview_sites WHERE id=$1`, site.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("site rows after sweep = %d (%v)", n, err)
	}
	rec = r.previewReq("GET", "/preview/exit", nil, cookie)
	if rec.Code != 303 || rec.Header().Get("Location") != "/" {
		t.Errorf("exit: %d %v", rec.Code, rec.Header())
	}
	if c := cookieNamed(rec, "hm_preview"); c == nil || c.MaxAge >= 0 && c.Value != "" {
		t.Errorf("exit did not clear the cookie: %+v", c)
	}
}
