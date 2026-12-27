package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/sdk"
)

// logRedactRuntime is a runtime whose public and admin registries hold a demo
// plugin's routes; no plugin is loaded.
func logRedactRuntime(t *testing.T) *pluginhost.Runtime {
	t.Helper()
	rt, err := pluginhost.NewRuntime(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.PublicRoutes().Set("demo", &sdk.Manifest{Name: "demo", Routes: []sdk.Route{
		{Method: "GET", Path: "/c/link/{token}", Public: true},
		{Method: "POST", Path: "/hooks/{provider}/{secret}", Public: true},
	}})
	rt.AdminRoutes().Set("demo", &sdk.Manifest{Name: "demo", Routes: []sdk.Route{
		{Method: "GET", Path: "/items/{id}"},
	}})
	return rt
}

func TestRedactLogPathPluginRoute(t *testing.T) {
	s := &Server{plugins: logRedactRuntime(t)}
	cases := []struct{ in, want string }{
		{"/p/demo/c/link/TOK1", "/p/demo/c/link/<token>"},
		{"//p/demo/c/link/TOK1", "/p/demo/c/link/<token>"},
		{"/x/../p/demo/c/link/TOK1", "/p/demo/c/link/<token>"},
		{"/api/v1/p/demo/items/42", "/api/v1/p/demo/items/<id>"},
		{"/p/demo/hooks/mail/SEC", "/p/demo/hooks/<provider>/[redacted]"}, // hook redaction still runs on the pattern
		{"/p/other/c/link/TOK1", "/p/other/<unmatched>"},
		{"/p/members/hooks/postmark/S", "/p/members/<unmatched>"},
		{"/p/demo/c/link/TOK1/", "/p/demo/<unmatched>"},
		{"/api/v1/p/demo/c/link/TOK1", "/api/v1/p/demo/<unmatched>"},
		{"/p/demo/", "/p/demo/"},
		{"/blog/a", "/blog/a"},
	}
	for _, c := range cases {
		if got := s.redactLogPath(c.in); got != c.want {
			t.Errorf("redactLogPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	s.plugins = nil
	if got := s.redactLogPath("/p/demo/c/link/TOK1"); got != "/p/demo/<unmatched>" {
		t.Errorf("without plugins: %q", got)
	}
}

func TestBuildHandlerLogsRedactedPluginRoute(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&buf, nil))
	s.plugins = logRedactRuntime(t)
	s.setupRoutes()
	h := s.buildHandler()
	if s.stopProbes != nil {
		t.Cleanup(s.stopProbes)
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/p/demo/c/link/SECRETTOKEN", nil))
	out := buf.String()
	// The route shell has nil collaborators, so the request may log as a
	// recovered panic; either logger must show the redacted path.
	if !strings.Contains(out, "path=/p/demo/c/link/<token>") {
		t.Fatalf("no redacted path in the log:\n%s", out)
	}
	if strings.Contains(out, "SECRETTOKEN") {
		t.Fatalf("route value reached the log:\n%s", out)
	}
}

func TestLogPathHidesSecret(t *testing.T) {
	s := &Server{plugins: logRedactRuntime(t)}
	cases := []struct {
		in   string
		want bool
	}{
		{"/p/demo/c/link/T", true},
		{"/api/v1/p/demo/items/42", true},
		{"/p/other/x", true},
		{"/p/demo/", false},
		{"/blog/a", false},
		{s.adminPathValue() + "/settings", false},
	}
	for _, c := range cases {
		if got := s.logPathHidesSecret(c.in); got != c.want {
			t.Errorf("logPathHidesSecret(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestBuildHandlerShortUserAgentOnPluginRoute(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&buf, nil))
	s.plugins = logRedactRuntime(t)
	s.setupRoutes()
	h := s.buildHandler()
	if s.stopProbes != nil {
		t.Cleanup(s.stopProbes)
	}
	ua := "Agent/1.0 " + strings.Repeat("x", 200)
	get := func(target string) string {
		buf.Reset()
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(httptest.NewRecorder(), req)
		return buf.String()
	}
	out := get("/p/demo/c/link/SECRETTOKEN")
	if !strings.Contains(out, `msg="http request"`) {
		t.Fatalf("no request log line:\n%s", out)
	}
	if !strings.Contains(out, "path=/p/demo/c/link/<token>") || strings.Contains(out, "SECRETTOKEN") {
		t.Fatalf("path not redacted:\n%s", out)
	}
	if strings.Contains(out, ua) || !strings.Contains(out, "user_agent=\"Agent/1.0 ") {
		t.Fatalf("user agent not trimmed:\n%s", out)
	}
	out = get("/p/demo/")
	if !strings.Contains(out, `msg="http request"`) {
		t.Fatalf("no request log line:\n%s", out)
	}
	if !strings.Contains(out, ua) {
		t.Fatalf("user agent trimmed without a hidden value:\n%s", out)
	}
}
