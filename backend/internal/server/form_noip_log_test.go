package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/middleware"
)

// TestFormNoIPRequestLog sends to both public form endpoints behind the real
// request logger: a no_ip form leaves no address or browser in the log line,
// whether the send is stored or refused; a normal form still logs both.
func TestFormNoIPRequestLog(t *testing.T) {
	t.Parallel()
	send := func(set form.FormSettings, path, ctype, body string) string {
		srv, _ := settingsServer(t, set)
		var buf bytes.Buffer
		mux := http.NewServeMux()
		mux.HandleFunc("POST /forms/{slug}/submit", srv.handlePublicFormSubmit)
		mux.HandleFunc("POST /forms/{slug}/post", srv.handlePublicFormPost)
		h := middleware.RequestLogger(slog.New(slog.NewTextHandler(&buf, nil)), nil)(mux)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("User-Agent", "TestAgent/1.0")
		req.RemoteAddr = "203.0.113.7:4000"
		h.ServeHTTP(httptest.NewRecorder(), req)
		return buf.String()
	}
	cases := map[string]struct{ path, ctype, body string }{
		"json stored":   {"/forms/contact/submit", "application/json", `{"name":"Ada"}`},
		"json refused":  {"/forms/contact/submit", "application/json", `{"name":`},
		"native stored": {"/forms/contact/post", "application/x-www-form-urlencoded", url.Values{"name": {"Ada"}}.Encode()},
	}
	for name, c := range cases {
		line := send(form.FormSettings{NoIP: true}, c.path, c.ctype, c.body)
		if !strings.Contains(line, "http request") || !strings.Contains(line, "path="+c.path) {
			t.Errorf("%s: no request line:\n%s", name, line)
		}
		if strings.Contains(line, "remote_addr") || strings.Contains(line, "user_agent") || strings.Contains(line, "203.0.113.7") || strings.Contains(line, "TestAgent") {
			t.Errorf("%s: no_ip form logged the visitor:\n%s", name, line)
		}
		line = send(form.FormSettings{}, c.path, c.ctype, c.body)
		if !strings.Contains(line, "remote_addr=203.0.113.7:4000") || !strings.Contains(line, "user_agent=TestAgent/1.0") {
			t.Errorf("%s: normal form lost its log fields:\n%s", name, line)
		}
	}
}

// TestFormNoIPRequestLogInactive: the 404 for a form that is switched off must
// not log the visitor of a no_ip form either.
func TestFormNoIPRequestLogInactive(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/forms/contact/submit", "/forms/contact/post"} {
		srv, repo := settingsServer(t, form.FormSettings{NoIP: true})
		repo.forms["contact"].Status = form.StatusInactive
		var buf bytes.Buffer
		mux := http.NewServeMux()
		mux.HandleFunc("POST /forms/{slug}/submit", srv.handlePublicFormSubmit)
		mux.HandleFunc("POST /forms/{slug}/post", srv.handlePublicFormPost)
		h := middleware.RequestLogger(slog.New(slog.NewTextHandler(&buf, nil)), nil)(mux)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"name":"Ada"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "TestAgent/1.0")
		req.RemoteAddr = "203.0.113.7:4000"
		h.ServeHTTP(httptest.NewRecorder(), req)
		line := buf.String()
		if !strings.Contains(line, "http request") {
			t.Errorf("%s: no request line:\n%s", path, line)
		}
		if strings.Contains(line, "remote_addr") || strings.Contains(line, "user_agent") || strings.Contains(line, "203.0.113.7") {
			t.Errorf("%s: inactive no_ip form logged the visitor:\n%s", path, line)
		}
	}
}
