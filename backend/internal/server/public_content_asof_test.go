package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func asOfTestServer(on bool) *Server {
	return &Server{logger: slog.Default(), publicContentAsOfOn: func(context.Context) bool { return on }}
}

// Without ?as_of the request passes untouched and the middleware allocates nothing.
func TestPublicAsOfPassesThrough(t *testing.T) {
	reached := 0
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ })
	h := asOfTestServer(false).publicAsOf(next)
	for _, target := range []string{"/content/post", "/content/post?page=2", "/content/post?has_of=1"} {
		r := httptest.NewRequest("GET", target, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 200 || rec.Header().Get(publicAsOfHeader) != "" {
			t.Errorf("%s: code=%d header=%q", target, rec.Code, rec.Header().Get(publicAsOfHeader))
		}
	}
	if reached != 3 {
		t.Fatalf("next reached %d times, want 3", reached)
	}
	r := httptest.NewRequest("GET", "/content/post?page=2", nil)
	w := httptest.NewRecorder()
	if n := testing.AllocsPerRun(100, func() { h.ServeHTTP(w, r) }); n != 0 {
		t.Errorf("fast path allocs = %v, want 0", n)
	}
}

// With the switch off ?as_of answers exactly like an unknown route.
func TestPublicAsOfSwitchOff(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("next reached") })
	rec := httptest.NewRecorder()
	asOfTestServer(false).publicAsOf(next).ServeHTTP(rec, httptest.NewRequest("GET", "/content/post?as_of=2020-01-01", nil))
	want := httptest.NewRecorder()
	notFoundHandler(want, nil)
	if rec.Code != 404 || rec.Body.String() != want.Body.String() {
		t.Errorf("off: code=%d body=%q, want the unknown-route answer", rec.Code, rec.Body)
	}
}

func TestPublicAsOfRefusesBadTime(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("next reached") })
	h := asOfTestServer(true).publicAsOf(next)
	future := time.Now().UTC().AddDate(1, 0, 0).Format("2006-01-02")
	for _, c := range []struct{ q, body string }{
		{"as_of=yesterday", "RFC 3339"},
		{"as_of=", "RFC 3339"},
		{"as_of=" + future, "in the future"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/content/post?"+c.q, nil))
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), c.body) {
			t.Errorf("?%s: code=%d body=%q, want 400 with %q", c.q, rec.Code, rec.Body, c.body)
		}
	}
}
