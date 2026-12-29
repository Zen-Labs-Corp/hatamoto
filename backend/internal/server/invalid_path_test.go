package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRejectInvalidPath(t *testing.T) {
	reached := false
	h := rejectInvalidPath(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	for _, c := range []struct{ method, target string }{
		{"GET", "/%ff"}, {"POST", "/a/%c3%28"}, {"GET", "/p/demo/%ff"},
	} {
		reached = false
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.target, nil))
		if rec.Code != http.StatusNotFound || reached {
			t.Errorf("%s %s: code %d, reached next %v", c.method, c.target, rec.Code, reached)
		}
	}
	for _, target := range []string{"/ok", "/caf%c3%a9"} {
		reached = false
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", target, nil))
		if !reached {
			t.Errorf("%s did not reach next", target)
		}
	}
}

func TestBuildHandlerInvalidPathIs404(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&buf, nil))
	s.setupRoutes()
	h := s.buildHandler()
	if s.stopProbes != nil {
		t.Cleanup(s.stopProbes)
	}
	for _, method := range []string{"GET", "POST"} {
		for _, target := range []string{"/%ff", "/admin%ff/x"} {
			buf.Reset()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
			out := buf.String()
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: code %d", method, target, rec.Code)
			}
			if !strings.Contains(out, "status=404") || !utf8.ValidString(out) || strings.Contains(out, "panic recovered") {
				t.Errorf("%s %s: log:\n%q", method, target, out)
			}
		}
	}
}

func TestRejectNULPath(t *testing.T) {
	reached := false
	h := rejectInvalidPath(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	for _, c := range []struct{ method, target string }{
		{"GET", "/about%00"}, {"GET", "/a/b%00c"}, {"POST", "/p/demo/%00"}, {"GET", "/%00%ff"},
	} {
		reached = false
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.target, nil))
		if rec.Code != http.StatusBadRequest || reached {
			t.Errorf("%s %s: code %d, reached next %v", c.method, c.target, rec.Code, reached)
		}
	}
	reached = false
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/ok", nil))
	if !reached {
		t.Error("/ok did not reach next")
	}
}

func TestBuildHandlerNULPathIs400(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&buf, nil))
	s.setupRoutes()
	h := s.buildHandler()
	if s.stopProbes != nil {
		t.Cleanup(s.stopProbes)
	}
	for _, method := range []string{"GET", "POST"} {
		for _, target := range []string{"/about%00", "/blog/x%00"} {
			buf.Reset()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
			out := buf.String()
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s %s: code %d", method, target, rec.Code)
			}
			if !strings.Contains(out, "status=400") || strings.Contains(out, "panic recovered") {
				t.Errorf("%s %s: log:\n%q", method, target, out)
			}
		}
	}
}
