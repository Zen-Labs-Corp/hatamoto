package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// A failing plugin route logs its pattern, never the request path (which
// carries tokens and secrets in its wildcard segments).
func TestRouteFailureLogsPatternNotPath(t *testing.T) {
	var buf bytes.Buffer
	call := func(context.Context, string, string, []byte) ([]byte, error) { return nil, errors.New("boom") }
	g := NewRouteRegistry(call, true, slog.New(slog.NewTextHandler(&buf, nil)))
	g.Set("demo", &sdk.Manifest{Name: "demo", Routes: []sdk.Route{{Method: "GET", Path: "/c/link/{token}", Public: true}}})
	rec := httptest.NewRecorder()
	g.Serve(rec, httptest.NewRequest("GET", "/p/demo/c/link/SECRETTOKEN", nil), "demo", "c/link/SECRETTOKEN", nil)
	out := buf.String()
	if !strings.Contains(out, "plugin route failed") || !strings.Contains(out, "/c/link/{token}") {
		t.Fatalf("pattern not logged:\n%s", out)
	}
	if strings.Contains(out, "SECRETTOKEN") {
		t.Fatalf("path value reached the log:\n%s", out)
	}
}
