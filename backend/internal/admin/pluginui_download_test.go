package admin

import (
	"context"
	"mime"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

const csvDisp = `attachment; filename="export.csv"`

func downloadReq(path string) map[string]any {
	return map[string]any{"op": "download", "path": path, "query": map[string]any{"month": "2026-12"}}
}

// downloadRig answers one route "export" with res and records the audit rows.
func downloadRig(t *testing.T, res RouteResult) (*rig, *fakePackages, func() []AuditEvent) {
	t.Helper()
	g, pk, _ := newPackageRig(t)
	var mu sync.Mutex
	var got []AuditEvent
	g.a.deps.Audit = func(_ context.Context, e AuditEvent) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, e)
	}
	pk.routeResults = map[string]RouteResult{"export": res}
	return g, pk, func() []AuditEvent {
		mu.Lock()
		defer mu.Unlock()
		return append([]AuditEvent(nil), got...)
	}
}

func csvResult(disp string) RouteResult {
	return RouteResult{Status: 200, ContentType: "text/csv; charset=utf-8", Disposition: disp, Body: []byte("a,b\n1,2\n")}
}

func isRefusal(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != 403 {
		t.Fatalf("status %d, want 403: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

const wantRefusalBody = `{"error":{"code":"permission_denied","message":"This file could not be downloaded."},"ok":false}`

func TestBridgeDownloadServesFile(t *testing.T) {
	t.Parallel()
	g, pk, audits := downloadRig(t, csvResult(csvDisp))
	rec := bridge(g, "board", "owner-token", downloadReq("/export"))
	if rec.Code != 200 || rec.Body.String() != "a,b\n1,2\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	for k, want := range map[string]string{
		"Content-Type":            "text/csv; charset=utf-8",
		"Content-Disposition":     mime.FormatMediaType("attachment", map[string]string{"filename": "export.csv"}),
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "no-store",
		"Content-Security-Policy": "sandbox",
		"Content-Length":          "8",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if len(pk.routeCall) != 1 || pk.routeCall[0] != "board GET export?month=2026-12 body= as=owner" {
		t.Errorf("route calls %v", pk.routeCall)
	}
	got := audits()
	if len(got) != 1 {
		t.Fatalf("%d audit rows, want 1", len(got))
	}
	e := got[0]
	if e.Action != "plugin.download" || e.Target != "plugin:board" || e.ActorID == "" ||
		e.Detail["route"] != "/export" || e.Detail["filename"] != "export.csv" || e.Detail["bytes"] != 8 {
		t.Errorf("audit row %+v", e)
	}
	if _, ok := e.Detail["query"]; ok {
		t.Error("the query is recorded")
	}
}

func TestBridgeDownloadEditorRefusedOnOwnerOnlyRoute(t *testing.T) {
	t.Parallel()
	g, pk, audits := downloadRig(t, RouteResult{Status: 403, ContentType: "application/json", Body: []byte(`{"error":"forbidden"}`)})
	rec := bridge(g, "board", "editor-token", downloadReq("/export"))
	if body := isRefusal(t, rec); strings.TrimSpace(body) != wantRefusalBody {
		t.Errorf("body %q", body)
	}
	if len(pk.routeCall) != 1 || !strings.HasSuffix(pk.routeCall[0], "as=editor") {
		t.Errorf("route calls %v", pk.routeCall)
	}
	if len(audits()) != 0 {
		t.Error("a refusal was audited")
	}
}

func TestBridgeDownloadRefusalsAreIdentical(t *testing.T) {
	t.Parallel()
	big := make([]byte, sdk.MaxOutputBytes+1)
	ok := csvResult(csvDisp)
	with := func(f func(r *RouteResult)) RouteResult { r := ok; f(&r); return r }
	cases := map[string]RouteResult{
		"404":              with(func(r *RouteResult) { r.Status = 404 }),
		"502":              with(func(r *RouteResult) { r.Status = 502 }),
		"201":              with(func(r *RouteResult) { r.Status = 201 }),
		"html":             with(func(r *RouteResult) { r.ContentType = "text/html" }),
		"octet-stream":     with(func(r *RouteResult) { r.ContentType = "application/octet-stream" }),
		"bad type":         with(func(r *RouteResult) { r.ContentType = ";;" }),
		"too big":          with(func(r *RouteResult) { r.Body = big }),
		"no disposition":   with(func(r *RouteResult) { r.Disposition = "" }),
		"inline":           with(func(r *RouteResult) { r.Disposition = `inline; filename="export.csv"` }),
		"bad disposition":  with(func(r *RouteResult) { r.Disposition = "attachment; filename=" }),
		"garbage disposed": with(func(r *RouteResult) { r.Disposition = ";;" }),
	}
	var first string
	for name, res := range cases {
		g, _, audits := downloadRig(t, res)
		body := isRefusal(t, bridge(g, "board", "owner-token", downloadReq("/export")))
		if first == "" {
			first = body
		}
		if body != first {
			t.Errorf("%s: body %q differs from %q", name, body, first)
		}
		if strings.TrimSpace(body) != wantRefusalBody {
			t.Errorf("%s: body %q", name, body)
		}
		if len(audits()) != 0 {
			t.Errorf("%s: audited", name)
		}
	}
}

func TestBridgeDownloadSizeBoundary(t *testing.T) {
	t.Parallel()
	res := csvResult(csvDisp)
	res.Body = make([]byte, sdk.MaxOutputBytes)
	g, _, _ := downloadRig(t, res)
	rec := bridge(g, "board", "owner-token", downloadReq("/export"))
	if rec.Code != 200 || rec.Body.Len() != sdk.MaxOutputBytes {
		t.Fatalf("%d, %d bytes", rec.Code, rec.Body.Len())
	}
}

func TestBridgeDownloadFilename(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 117) + ".csv" // 121 runes
	keep := strings.Repeat("x", 116) + ".csv" // 120 runes
	csv, pdf, js := "text/csv", "application/pdf", "application/json"
	for name, tc := range map[string]struct{ ctype, disp, want string }{
		"plain":         {csv, csvDisp, "export.csv"},
		"120 runes":     {csv, `attachment; filename="` + keep + `"`, keep},
		"no filename":   {csv, "attachment", "download.csv"},
		"traversal":     {csv, `attachment; filename="../export.csv"`, "download.csv"},
		"backslash":     {csv, `attachment; filename="a\\b.csv"`, "download.csv"},
		"quote":         {csv, `attachment; filename="a'b.csv"`, "download.csv"},
		"121 runes":     {csv, `attachment; filename="` + long + `"`, "download.csv"},
		"dot file":      {csv, `attachment; filename=".csv"`, "download.csv"},
		"control":       {csv, `attachment; filename*=UTF-8''a%07b.csv`, "download.csv"},
		"bidi override": {csv, `attachment; filename*=UTF-8''a%E2%80%AEb.csv`, "download.csv"},
		"semicolon":     {csv, `attachment; filename="a;b.csv"`, "download.csv"},
		"colon":         {csv, `attachment; filename="a:b.csv"`, "download.csv"},
		"star":          {csv, `attachment; filename="a*b.csv"`, "download.csv"},
		"question":      {csv, `attachment; filename="a?b.csv"`, "download.csv"},
		"angle":         {csv, `attachment; filename="a<b>.csv"`, "download.csv"},
		"pipe":          {csv, `attachment; filename="a|b.csv"`, "download.csv"},
		"wrong ext":     {csv, `attachment; filename="export.html"`, "download.csv"},
		"pdf fallback":  {pdf, "attachment", "download.pdf"},
		"json fallback": {js, "attachment", "download.json"},
		"pdf kept":      {pdf, `attachment; filename="Report.PDF"`, "Report.PDF"},
	} {
		g, _, _ := downloadRig(t, RouteResult{Status: 200, ContentType: tc.ctype, Disposition: tc.disp, Body: []byte("x")})
		rec := bridge(g, "board", "owner-token", downloadReq("/export"))
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
			continue
		}
		_, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
		if err != nil || params["filename"] != tc.want {
			t.Errorf("%s: filename %q (%v), want %q", name, params["filename"], err, tc.want)
		}
	}
}

func TestBridgeDownloadContentType(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"application/pdf; charset=utf-8":  "application/pdf",
		"TEXT/CSV":                        "text/csv",
		"application/json; charset=utf-8": "application/json; charset=utf-8",
	} {
		g, _, _ := downloadRig(t, RouteResult{Status: 200, ContentType: in, Disposition: "attachment", Body: []byte("x")})
		rec := bridge(g, "board", "owner-token", downloadReq("/export"))
		if got := rec.Header().Get("Content-Type"); rec.Code != 200 || got != want {
			t.Errorf("%q: %d Content-Type %q, want %q", in, rec.Code, got, want)
		}
	}
}

func TestBridgeDownloadGetOnly(t *testing.T) {
	t.Parallel()
	g, pk, _ := downloadRig(t, csvResult(csvDisp))
	req := downloadReq("/export")
	req["method"] = "POST"
	rec := bridge(g, "board", "owner-token", req)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "bad route") || len(pk.routeCall) != 0 {
		t.Fatalf("POST: %d %s, calls %v", rec.Code, rec.Body.String(), pk.routeCall)
	}
	req["method"] = "GET"
	if rec := bridge(g, "board", "owner-token", req); rec.Code != 200 {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
	}
}

func TestBridgeDownloadPathRules(t *testing.T) {
	t.Parallel()
	g, pk, _ := downloadRig(t, csvResult(csvDisp))
	for _, path := range []string{"export", "/a?b", "/a#b", `/a\b`, "/" + strings.Repeat("a", 2048)} {
		rec := bridge(g, "board", "owner-token", downloadReq(path))
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "bad route") {
			t.Errorf("%.20q: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if len(pk.routeCall) != 0 {
		t.Errorf("route calls %v", pk.routeCall)
	}
}

func TestBridgeDownloadUnknownOp(t *testing.T) {
	t.Parallel()
	g, _, _ := downloadRig(t, csvResult(csvDisp))
	rec := bridge(g, "board", "owner-token", map[string]any{"op": "downlaod", "path": "/export"})
	var out map[string]any
	if rec.Code != 400 || jsonx.Unmarshal(rec.Body.Bytes(), &out) != nil || !strings.Contains(rec.Body.String(), "unknown op") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestAuditRouteCapsPath(t *testing.T) {
	t.Parallel()
	if got := auditRoute("/export"); got != "/export" {
		t.Errorf("short path changed: %q", got)
	}
	long := "/" + strings.Repeat("a", 400)
	if got := auditRoute(long); len(got) != 256 {
		t.Errorf("len %d, want 256", len(got))
	}
	multi := "/" + strings.Repeat("é", 200) // 2-byte runes: byte 256 is mid-rune
	got := auditRoute(multi)
	if len(got) > 256 || !utf8.ValidString(got) {
		t.Errorf("not rune-safe: len %d valid %v", len(got), utf8.ValidString(got))
	}
}
