package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
)

func TestAsOfRefuse(t *testing.T) {
	owner, editor := uuid.New(), uuid.New()
	g := newTestAsOfGate(map[string]*auth.Claims{
		"owner":  {UserID: owner, Role: "owner"},
		"editor": {UserID: editor, Role: "editor"},
	})
	// No form service, comment service or engine: a request that gets past the
	// refusal answers something other than 409 (or fails to reach the service at all).
	s := &Server{asOf: g}
	at := asOfTestNow.Add(-time.Hour)
	cookie := func(uid uuid.UUID) *http.Cookie {
		return &http.Cookie{Name: asOfCookie, Value: g.sign(at, uid, asOfTestNow.Add(time.Hour))}
	}
	sess := func(v string) *http.Cookie { return &http.Cookie{Name: auth.SessionCookieName, Value: v} }

	handlers := map[string]http.HandlerFunc{
		"form post":      s.handlePublicFormPost,
		"form token":     s.handleFormToken,
		"form submit":    s.handlePublicFormSubmit,
		"comment post":   s.handleCommentPost,
		"comment edit":   s.handleCommentEdit,
		"comment delete": s.handleCommentDelete,
		"comment form":   s.handleCommentFormLive,
		"login":          s.handleLogin,
	}
	do := func(h http.HandlerFunc, cs ...*http.Cookie) (code int) {
		r := httptest.NewRequest(http.MethodPost, "/-/x", nil)
		for _, c := range cs {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		defer func() {
			if recover() != nil { // reached an unconfigured service: not refused
				code = 0
			}
		}()
		h(w, r)
		return w.Code
	}
	for name, h := range handlers {
		if got := do(h, cookie(owner), sess("owner")); got != http.StatusConflict {
			t.Errorf("%s: owner viewing the past = %d, want 409", name, got)
		}
		if got := do(h); got == http.StatusConflict {
			t.Errorf("%s: no cookie was refused", name)
		}
		if got := do(h, cookie(owner)); got == http.StatusConflict {
			t.Errorf("%s: cookie without a session was refused", name)
		}
		if got := do(h, cookie(editor), sess("editor")); got == http.StatusConflict {
			t.Errorf("%s: editor was refused", name)
		}
		if got := do(h, cookie(owner), sess("editor")); got == http.StatusConflict {
			t.Errorf("%s: another user's cookie was refused", name)
		}
	}

	lr := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	lr.AddCookie(cookie(owner))
	lr.AddCookie(sess("owner"))
	lw := httptest.NewRecorder()
	s.handleLogin(lw, lr)
	if ct := lw.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("login 409 Content-Type = %q, want JSON", ct)
	}

	var nilServer = &Server{}
	if nilServer.refuseAsOf(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil)) {
		t.Error("a server without a gate refused")
	}
}
