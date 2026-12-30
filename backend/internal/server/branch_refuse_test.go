package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBranchViewRefusesForms(t *testing.T) {
	g := newTestBranchGate(nil, nil)
	s := &Server{branchView: g.branchGate}
	good := &http.Cookie{Name: branchCookie, Value: g.sign(uuid.New(), uuid.New(), branchTestNow.Add(time.Hour))}
	forged := &http.Cookie{Name: branchCookie, Value: good.Value + "x"}

	for _, target := range []string{"/-/form/contact", "/-/comments", "/api/login"} {
		r := httptest.NewRequest(http.MethodPost, target, nil)
		r.AddCookie(good)
		w := httptest.NewRecorder()
		if target == "/api/login" {
			s.handleLogin(w, r)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "branch view") || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("login = %d %q", w.Code, w.Body.String())
			}
			continue
		}
		if !s.refuseAsOf(w, r) || w.Code != http.StatusConflict || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(w.Body.String(), "Forms are off in this branch view.") {
			t.Errorf("%s: refused=%v %d %q", target, w.Code == http.StatusConflict, w.Code, w.Body.String())
		}
	}

	r := httptest.NewRequest(http.MethodPost, "/-/form/contact", nil)
	r.AddCookie(forged)
	if s.refuseAsOf(httptest.NewRecorder(), r) {
		t.Error("a forged cookie was refused")
	}
	if (&Server{}).refuseAsOf(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil)) {
		t.Error("a server without a branch gate refused")
	}
}

func TestAsOfBarNotesBranch(t *testing.T) {
	f, asOf, sess := asOfFixture(t)
	f.next = okPage("About")
	branchCk := &http.Cookie{Name: branchCookie, Value: "anything"}
	w := f.get("/about", func(r *http.Request) { r.AddCookie(asOf); r.AddCookie(sess); r.AddCookie(branchCk) })
	if body := w.Body.String(); !strings.Contains(body, "Branch view is off while a date is set.") {
		t.Errorf("no branch note: %s", body)
	}
	w = f.get("/about", func(r *http.Request) { r.AddCookie(asOf); r.AddCookie(sess) })
	if strings.Contains(w.Body.String(), "Branch view is off") {
		t.Error("branch note without the cookie")
	}
}
