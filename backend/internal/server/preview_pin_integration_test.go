//go:build integration

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/previewsite"
)

// pinMailRecorder is a mailer that records what the notifier sends.
type pinMailRecorder struct {
	mu   sync.Mutex
	sent []email.PreviewPinsData
}

func (m *pinMailRecorder) IsConfigured() bool { return true }

func (m *pinMailRecorder) SendPreviewPins(_ context.Context, _ string, d email.PreviewPinsData) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, d)
	return nil
}

func (m *pinMailRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

// waitMails waits up to two seconds for n mails (the immediate mail is sent off the request).
func (m *pinMailRecorder) waitMails(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for m.count() < n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := m.count(); got != n {
		t.Fatalf("mails = %d, want %d", got, n)
	}
}

// e2ePinPost posts one pin from a visitor at the given address.
func (r *shareRig) e2ePinPost(remote string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r.t.Helper()
	req := httptest.NewRequest("POST", "/-/preview/pin", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.RemoteAddr = remote + ":4000"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.srv.router.ServeHTTP(rec, req)
	return rec
}

func e2ePinForm(body string) url.Values {
	return url.Values{
		"path": {"/"}, "selector": {"main > p:nth-child(1)"}, "x": {"0.25"}, "y": {"0.5"}, "vw": {"1280"},
		"name": {"Maria"}, "email": {"maria@example.test"}, "body": {body},
	}
}

func e2ePinID(t *testing.T, rec *httptest.ResponseRecorder, wantSeq int) uuid.UUID {
	t.Helper()
	if rec.Code != 201 {
		t.Fatalf("pin post: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		ID  uuid.UUID `json:"id"`
		Seq int       `json:"seq"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Seq != wantSeq {
		t.Fatalf("pin answer = %s (%v), want seq %d", rec.Body, err, wantSeq)
	}
	return out.ID
}

// TestPreviewPinEndToEnd walks pins on one preview site on a real database and the real
// router: post, list, open at pin, resolve, mail, refusals and the cascade.
func TestPreviewPinEndToEnd(t *testing.T) {
	r := newShareRig(t)
	if r.srv.previewPinStore == nil || r.srv.previewPins == nil || r.srv.previewSiteGate == nil {
		t.Fatal("preview pins are not wired")
	}
	live := "pin-live-" + r.sfx
	r.entity(live, "published")
	creator := uuid.New()
	mailer := &pinMailRecorder{}
	r.srv.previewPinNotifier = &previewPinNotifier{
		store: r.srv.previewPinStore, mail: mailer, log: r.srv.logger,
		creator: func(_ context.Context, id uuid.UUID) (string, bool) { return "creator@example.test", id == creator },
		lookup: func(ctx context.Context, id uuid.UUID) (string, *uuid.UUID, bool) {
			s, _, err := r.srv.previewSites.Get(ctx, id)
			if err != nil || s == nil {
				return "", nil, false
			}
			return s.Name, s.CreatedBy, true
		},
		site: func(context.Context) (string, string, string) { return "PS IT", "https://ps-it.example.test", "/admin" },
	}

	tok, site, err := r.srv.previewSites.Create(r.ctx, previewsite.CreateInput{
		Name: "Spring relaunch", TTL: previewsite.Lifetimes["1d"], IncludeDrafts: true, CreatedBy: &creator,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_preview_sites WHERE id=$1`, site.ID)
	})
	rec := r.previewReq("GET", "/preview/"+tok, nil)
	cookie := cookieNamed(rec, "hm_preview")
	if rec.Code != 303 || cookie == nil {
		t.Fatalf("open link: %d %v", rec.Code, rec.Header())
	}

	// A1: the bar offers Comment, a pin posts, the list returns it without the email.
	page := r.previewReq("GET", "/"+live, nil, cookie)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "data-hm-pin-toggle") || !strings.Contains(page.Body.String(), "/-/preview/pin.js") {
		t.Fatalf("bar lacks the Comment button: %d", page.Code)
	}
	if js := r.previewReq("GET", "/-/preview/pin.js", nil, cookie); js.Code != 200 || !strings.Contains(js.Header().Get("Content-Type"), "javascript") {
		t.Errorf("pin.js: %d %v", js.Code, js.Header())
	}
	first := e2ePinID(t, r.e2ePinPost("198.51.100.21", e2ePinForm("Move this button left"), cookie), 1)
	list := r.previewReq("GET", "/-/preview/pins?path=/", nil, cookie)
	if list.Code != 200 || !strings.Contains(list.Body.String(), "Move this button left") || !strings.Contains(list.Body.String(), `"ts"`) ||
		strings.Contains(list.Body.String(), "maria@example.test") || strings.Contains(list.Body.String(), `"email"`) {
		t.Errorf("pin list: %d %s", list.Code, list.Body)
	}
	if rec := r.previewReq("GET", "/-/preview/pins?path=/", nil); rec.Code != 404 {
		t.Errorf("pin list without cookie: %d", rec.Code)
	}

	// A3 (first half): the first pin mails the creator at once and stamps the site.
	mailer.waitMails(t, 1)
	if got := mailer.sent[0]; got.Count != 1 || got.Page != "/" || !strings.Contains(got.URL, "/preview-sites/"+site.ID.String()+"/comments") {
		t.Errorf("mail = %+v", got)
	}
	// A pin within the hour sends nothing and queues the digest.
	e2ePinID(t, r.e2ePinPost("198.51.100.21", e2ePinForm("Typo in the heading"), cookie), 2)
	time.Sleep(100 * time.Millisecond)
	if mailer.count() != 1 {
		t.Fatalf("mails after the second pin = %d, want 1", mailer.count())
	}
	var pending bool
	if err := r.db.Pool().QueryRow(r.ctx, `SELECT notify_pending FROM hatamoto_preview_sites WHERE id=$1`, site.ID).Scan(&pending); err != nil || !pending {
		t.Fatalf("notify_pending = %v (%v)", pending, err)
	}
	// An hour later the digest sends one mail, then nothing.
	r.exec(`UPDATE hatamoto_preview_pins SET created_at = now() - interval '2 hours' WHERE id=$1`, first)
	r.exec(`UPDATE hatamoto_preview_sites SET last_notified_at = now() - interval '61 minutes' WHERE id=$1`, site.ID)
	if err := r.srv.previewPinNotifier.run(r.ctx); err != nil {
		t.Fatal(err)
	}
	mailer.waitMails(t, 2)
	if got := mailer.sent[1]; got.Count != 1 || got.Page != "/" {
		t.Errorf("digest = %+v", got)
	}
	if err := r.srv.previewPinNotifier.run(r.ctx); err != nil || mailer.count() != 2 {
		t.Errorf("second digest run: %v, %d mails", err, mailer.count())
	}

	// A2: open at pin for a signed-in editor, then resolve.
	r.srv.previewPinClaims = func(req *http.Request) *auth.Claims {
		if c, err := req.Cookie(auth.SessionCookieName); err == nil && c.Value == "editor" {
			return &auth.Claims{UserID: uuid.New(), Role: "editor"}
		}
		return nil
	}
	open := "/-/preview/open?pin=" + first.String()
	navigate := func(cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", open, nil)
		req.RemoteAddr = "198.51.100.26:4000"
		req.Header.Set("Sec-Fetch-Site", "none")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.Header.Set("Sec-Fetch-Dest", "document")
		req.Header.Set("Sec-Fetch-User", "?1")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		r.srv.router.ServeHTTP(rec, req)
		return rec
	}
	if rec := navigate(); rec.Code != 404 {
		t.Errorf("open at pin signed out: %d", rec.Code)
	}
	rec = navigate(&http.Cookie{Name: auth.SessionCookieName, Value: "editor"})
	if rec.Code != 303 || rec.Header().Get("Location") != "/#hm-pin="+first.String() || cookieNamed(rec, "hm_preview") == nil {
		t.Fatalf("open at pin: %d %v", rec.Code, rec.Header())
	}
	by := uuid.New()
	r.exec(`INSERT INTO hatamoto_users (id, email, role) VALUES ($1, $2, 'editor')`, by, "pin-"+r.sfx+"@example.test")
	t.Cleanup(func() { _, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_users WHERE id=$1`, by) })
	if ok, err := r.srv.previewPinStore.Resolve(r.ctx, site.ID, first, by); err != nil || !ok {
		t.Fatalf("resolve: %v %v", ok, err)
	}
	if open, done, err := r.srv.previewPinStore.Counts(r.ctx, site.ID); err != nil || open != 1 || done != 1 {
		t.Errorf("counts = %d open, %d resolved (%v)", open, done, err)
	}
	if list := r.previewReq("GET", "/-/preview/pins?path=/", nil, cookie); strings.Contains(list.Body.String(), "Move this button left") || !strings.Contains(list.Body.String(), "Typo in the heading") {
		t.Errorf("list after resolve: %s", list.Body)
	}
	// The list follows the write path: comments off or a revoked site answer 404.
	r.exec(`UPDATE hatamoto_preview_sites SET allow_comments = false WHERE id=$1`, site.ID)
	if rec := r.previewReq("GET", "/-/preview/pins?path=/", nil, cookie); rec.Code != 404 {
		t.Errorf("pin list with comments off: %d", rec.Code)
	}
	r.exec(`UPDATE hatamoto_preview_sites SET allow_comments = true, revoked_at = now() WHERE id=$1`, site.ID)
	if rec := r.previewReq("GET", "/-/preview/pins?path=/", nil, cookie); rec.Code != 404 {
		t.Errorf("pin list on a revoked site: %d", rec.Code)
	}
	r.exec(`UPDATE hatamoto_preview_sites SET revoked_at = NULL WHERE id=$1`, site.ID)

	// A4: honeypot, spam rules, form posts and an as-of cookie.
	hp := e2ePinForm("hello")
	hp.Set("website", "https://spam.example")
	if rec := r.e2ePinPost("198.51.100.22", hp, cookie); rec.Code != 422 {
		t.Errorf("honeypot: %d", rec.Code)
	}
	links := e2ePinForm("http://a.example http://b.example http://c.example http://d.example http://e.example")
	if rec := r.e2ePinPost("198.51.100.22", links, cookie); rec.Code != 422 || !strings.Contains(rec.Body.String(), "Could not post") {
		t.Errorf("link spam: %d %s", rec.Code, rec.Body)
	}
	if rec := r.e2ePinPost("198.51.100.22", e2ePinForm("hello")); rec.Code != 404 {
		t.Errorf("no cookie: %d", rec.Code)
	}
	if rec := r.previewReq("POST", "/forms/contact/submit", url.Values{"x": {"y"}}, cookie); rec.Code != 409 {
		t.Errorf("form post under the preview cookie: %d", rec.Code)
	}
	ownerID := uuid.New()
	if r.srv.asOf == nil {
		t.Fatal("as-of gate is not wired")
	}
	r.srv.asOf.validate = func(_ context.Context, tok string) (*auth.Claims, error) {
		if tok == "owner" {
			return &auth.Claims{UserID: ownerID, Role: "owner"}, nil
		}
		return nil, auth.ErrInvalidToken
	}
	asOf := &http.Cookie{Name: asOfCookie, Value: r.srv.asOf.sign(time.Now().UTC(), ownerID, time.Now().Add(time.Hour))}
	owner := &http.Cookie{Name: auth.SessionCookieName, Value: "owner"}
	if rec := r.e2ePinPost("198.51.100.23", e2ePinForm("hello"), cookie, asOf, owner); rec.Code != 409 {
		t.Errorf("pin under as-of: %d", rec.Code)
	}
	limited := 0
	for range 8 {
		if r.e2ePinPost("198.51.100.24", e2ePinForm("hello"), cookie).Code == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Error("the pin post limiter never answered 429")
	}

	// Comments off: no button, no posts.
	if err := r.srv.previewPinStore.SetAllowComments(r.ctx, site.ID, false); err != nil {
		t.Fatal(err)
	}
	if page := r.previewReq("GET", "/"+live, nil, cookie); page.Code != 200 || strings.Contains(page.Body.String(), "data-hm-pin-toggle") || strings.Contains(page.Body.String(), "pin.js") {
		t.Errorf("button with comments off: %d", page.Code)
	}
	if rec := r.e2ePinPost("198.51.100.25", e2ePinForm("hello"), cookie); rec.Code != 404 {
		t.Errorf("pin post with comments off: %d", rec.Code)
	}

	// A5: the sweep deletes the site and its pins go with it.
	r.exec(`UPDATE hatamoto_preview_sites SET revoked_at = now() - interval '2 hours', expires_at = now() - interval '2 hours' WHERE id=$1`, site.ID)
	if err := r.srv.sweepPreviewSites(r.ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.db.Pool().QueryRow(r.ctx, `SELECT count(*) FROM hatamoto_preview_pins WHERE site_id=$1`, site.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("pins after the sweep = %d (%v)", n, err)
	}
}
