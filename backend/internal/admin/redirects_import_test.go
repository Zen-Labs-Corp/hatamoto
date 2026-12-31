package admin

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/wpimport"
)

type importPart struct{ field, name, value string } // name set = a file part

// postImport sends a multipart form to path as the import dialog does. The
// session's CSRF header stays unless hdr removes it.
func postImport(g *rig, path, token string, hdr map[string]string, parts ...importPart) *httptest.ResponseRecorder {
	g.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.name == "" {
			_ = mw.WriteField(p.field, p.value)
			continue
		}
		fw, _ := mw.CreateFormFile(p.field, p.name)
		_, _ = fw.Write([]byte(p.value))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: token})
	}
	g.addFetchMeta(req, token, hdr)
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

// importFixture is a header and 50 data lines (lines 2-51): 44 that can be
// added and the 6 failures the screen must name.
func importFixture() (csv string, failing map[int]string) {
	var b strings.Builder
	b.WriteString("from,to,code\n")
	for i := range 43 {
		fmt.Fprintf(&b, "/p%d,/n%d,301\n", i, i)
	}
	b.WriteString("/blog/**,/news/,302\n")  // line 45: a wildcard rule is fine
	b.WriteString("/p0,/other,301\n")       // 46
	b.WriteString("/stored,/elsewhere\n")   // 47
	b.WriteString("/self,/self,301\n")      // 48
	b.WriteString("/bad-code,/x,999\n")     // 49
	b.WriteString("/unsafe,javascript:x\n") // 50
	b.WriteString("/a*b,/z\n")              // 51
	return b.String(), map[int]string{
		46: "Duplicate source in this file", 48: "Points to itself", 49: "Not a redirect type",
		50: "Enter a path starting with /", 51: "Wildcards must be whole segments",
	}
}

func TestRedirectImportPreviewThenConfirm(t *testing.T) {
	t.Parallel()

	g, fr := newRedirectRig(t)
	fr.add("/stored", "/already", 301)
	read := auditCapture(g.a)
	invalidated := 0
	g.a.deps.Invalidate = func(context.Context) { invalidated++ }
	text, failing := importFixture()

	rec := postImport(g, "/admin/settings/redirects/import", "owner-token", nil, importPart{"_csrf", "", csrfValue}, importPart{"file", "rules.csv", text})
	if rec.Code != 200 {
		t.Fatalf("preview = %d\n%s", rec.Code, rec.Body)
	}
	preview := rec.Body.String()
	if len(fr.rules) != 1 || invalidated != 0 || len(read()) != 0 {
		t.Fatalf("the preview stored something: %d rules, %d invalidations, %d audit rows", len(fr.rules), invalidated, len(read()))
	}
	for line, reason := range failing {
		if row := importTableRow(preview, line); !strings.Contains(row, "Skipped: "+reason) {
			t.Errorf("line %d: %q, want %q", line, row, reason)
		}
	}
	if row := importTableRow(preview, 47); !strings.Contains(row, "Skipped: A redirect from this address already exists") {
		t.Errorf("line 47 (stored source) = %q, want it skipped as already existing", row)
	}
	if got := strings.Count(preview, "Will add"); got != 44 {
		t.Errorf("%d rows will be added in the preview, want 44", got)
	}
	if !strings.Contains(preview, "44 will be added, 6 will be skipped") || !strings.Contains(preview, "Add 44 redirects") {
		t.Error("the preview summary or the confirm button is wrong")
	}
	if issues := a11y.Check(preview, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("preview a11y: %v", issues)
	}
	compareGolden(t, "pages/redirects-import-preview.html", normalizePage(preview))

	rec = g.do("POST", "/admin/settings/redirects/import/confirm", "owner-token", url.Values{"rows": {text}}, nil)
	if rec.Code != 200 {
		t.Fatalf("confirm = %d\n%s", rec.Code, rec.Body)
	}
	result := rec.Body.String()
	if len(fr.rules) != 1+44 {
		t.Errorf("%d rules stored, want the seeded one and 44 new", len(fr.rules))
	}
	if evs := read(); len(evs) != 44 {
		t.Errorf("%d audit rows, want one per created rule (44)", len(evs))
	} else {
		for _, e := range evs {
			if e.Action != AuditRedirectCreated {
				t.Errorf("audit action = %s", e.Action)
			}
		}
	}
	if invalidated != 1 {
		t.Errorf("Invalidate called %d times, want once for the batch", invalidated)
	}
	if !strings.Contains(result, "44 redirects added, 6 skipped.") {
		t.Error("the result summary is wrong")
	}
	for line, reason := range failing {
		if row := importTableRow(result, line); !strings.Contains(row, reason) {
			t.Errorf("result line %d: %q, want %q", line, row, reason)
		}
	}
	if row := importTableRow(result, 47); !strings.Contains(row, "/stored") || !strings.Contains(row, "already exists") {
		t.Errorf("result line 47 = %q", row)
	}
	if issues := a11y.Check(result, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("result a11y: %v", issues)
	}
	compareGolden(t, "pages/redirects-import-result.html", normalizePage(result))

	// A second run adds nothing and does not invalidate again.
	invalidated = 0
	rec = g.do("POST", "/admin/settings/redirects/import/confirm", "owner-token", url.Values{"rows": {text}}, nil)
	if !strings.Contains(rec.Body.String(), "0 redirects added, 50 skipped.") || invalidated != 0 {
		t.Errorf("repeat run: invalidated %d\n%s", invalidated, rec.Body)
	}
}

// importTableRow is the table row of a file line, or "".
func importTableRow(body string, line int) string {
	marker := fmt.Sprintf(`id="row-line-%d"`, line)
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	j := strings.Index(body[i:], "</tr>")
	return body[i : i+j]
}

func TestRedirectImportPaste(t *testing.T) {
	t.Parallel()

	g, fr := newRedirectRig(t)
	paste := "/a,/b\n/only-source\n/c,/d,302\n"
	rec := g.do("POST", "/admin/settings/redirects/import/confirm", "owner-token", url.Values{"rows": {paste}}, nil)
	if rec.Code != 200 {
		t.Fatalf("confirm = %d", rec.Code)
	}
	if len(fr.rules) != 2 {
		t.Fatalf("%d rules stored, want 2", len(fr.rules))
	}
	for _, rd := range fr.rules {
		if rd.SourcePath == "/a" && rd.StatusCode != 301 {
			t.Errorf("missing code stored as %d, want 301", rd.StatusCode)
		}
	}
	if row := importTableRow(rec.Body.String(), 2); !strings.Contains(row, "Could not read this line") {
		t.Errorf("malformed line = %q", row)
	}

	// A file wins over pasted rows, and the preview says so.
	rec = postImport(g, "/admin/settings/redirects/import", "owner-token", nil,
		importPart{"file", "r.csv", "/f1,/f2\n"}, importPart{"rows", "", "/p1,/p2\n"})
	body := rec.Body.String()
	if !strings.Contains(body, "The file was used") || !strings.Contains(body, "/f1") || strings.Contains(body, "/p1") {
		t.Errorf("file and paste: %s", body)
	}

	// The form page answers the same fields as the dialog.
	if rec := g.do("GET", "/admin/settings/redirects/import", "owner-token", nil, nil); rec.Code != 200 {
		t.Errorf("form page = %d", rec.Code)
	} else if issues := a11y.Check(rec.Body.String(), a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("form a11y: %v", issues)
	}
	if issues := a11y.Check(g.do("GET", "/admin/settings/redirects", "owner-token", nil, nil).Body.String(), a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("list a11y: %v", issues)
	}
}

func TestRedirectImportRefusals(t *testing.T) {
	t.Parallel()

	g, fr := newRedirectRig(t)
	const marker = "SECRETMARKER"
	big := strings.Repeat("a", 1<<20) + marker
	var many strings.Builder
	for i := range 5001 {
		fmt.Fprintf(&many, "/o%d,/n%d\n", i, i)
	}
	preview := "/admin/settings/redirects/import"
	confirm := preview + "/confirm"
	cases := []struct {
		name string
		rec  *httptest.ResponseRecorder
		want string
	}{
		{"paste over 1 MiB", g.do("POST", preview, "owner-token", url.Values{"rows": {big}}, nil), adminEnglish().T(msgRedirImportRefused)},
		{"file over 1 MiB", postImport(g, preview, "owner-token", nil, importPart{"file", "secretname.csv", big}), adminEnglish().T(msgRedirImportRefused)},
		{"confirm over 1 MiB", g.do("POST", confirm, "owner-token", url.Values{"rows": {big}}, nil), adminEnglish().T(msgRedirImportRefused)},
		{"5001 rules", g.do("POST", preview, "owner-token", url.Values{"rows": {many.String()}}, nil), adminEnglish().T(msgRedirImportTooMany)},
		{"not a redirects csv", g.do("POST", preview, "owner-token", url.Values{"rows": {"foo,bar\n1,2\n"}}, nil), adminEnglish().T(msgRedirImportRefused)},
		{"two files", postImport(g, preview, "owner-token", nil, importPart{"file", "a.csv", "/a,/b"}, importPart{"file", "b.csv", "/c,/d"}), adminEnglish().T(msgRedirImportOneFile)},
		{"nothing given", g.do("POST", preview, "owner-token", url.Values{"rows": {"  "}}, nil), adminEnglish().T(msgRedirImportEmpty)},
		{"invalid UTF-8 file", postImport(g, preview, "owner-token", nil, importPart{"file", "x.csv", "/a,/b\xff\xfe"}), adminEnglish().T(msgRedirImportRefused)},
	}
	for _, tc := range cases {
		body := tc.rec.Body.String()
		if tc.rec.Code != 422 || !strings.Contains(body, tc.want) {
			t.Errorf("%s: %d, want 422 with %q", tc.name, tc.rec.Code, tc.want)
		}
		if strings.Contains(body, marker) || strings.Contains(body, "secretname") {
			t.Errorf("%s: the refusal echoes the input", tc.name)
		}
	}
	if len(fr.rules) != 0 {
		t.Fatalf("a refused import stored %d rules", len(fr.rules))
	}

	if rec := g.do("POST", confirm, "", url.Values{"rows": {"/a,/b"}}, nil); rec.Code != 303 {
		t.Errorf("signed out = %d, want 303", rec.Code)
	}
	if rec := g.do("POST", confirm, "owner-token", url.Values{"rows": {"/a,/b"}}, map[string]string{"X-CSRF-Token": ""}); rec.Code != 403 {
		t.Errorf("missing CSRF token = %d, want 403", rec.Code)
	}
	if rec := postImport(g, preview, "owner-token", map[string]string{"X-CSRF-Token": ""}, importPart{"rows", "", "/a,/b"}); rec.Code != 403 {
		t.Errorf("multipart without a CSRF token = %d, want 403", rec.Code)
	}
	if len(fr.rules) != 0 {
		t.Fatalf("a refused request stored %d rules", len(fr.rules))
	}

	// An editor may import; a full address keeps its path; a disabled row stays off.
	rec := g.do("POST", confirm, "editor-token", url.Values{"rows": {"source,target,enabled\nhttps://old.example.test/x,/y,true\n/off,/z,false\n"}}, nil)
	if rec.Code != 200 || len(fr.rules) != 2 {
		t.Fatalf("editor import = %d, %d rules", rec.Code, len(fr.rules))
	}
	for _, rd := range fr.rules {
		switch rd.SourcePath {
		case "/x":
			if !rd.IsActive {
				t.Error("/x should be on")
			}
		case "/off":
			if rd.IsActive {
				t.Error("/off should be off")
			}
		default:
			t.Errorf("unexpected rule %q", rd.SourcePath)
		}
	}
}

func TestPlanRedirectImportCapsSkippedRows(t *testing.T) {
	rows, more, refusal := planRedirectImport(adminEnglish(), "/a,/b\n"+strings.Repeat("junk\n", 20000), "example.test")
	if refusal != "" {
		t.Fatalf("refusal = %q", refusal)
	}
	if len(rows) != 1+wpimport.MaxRedirectFailures || more != 20000-wpimport.MaxRedirectFailures {
		t.Errorf("rows %d, more %d", len(rows), more)
	}
	if got := andMore(adminEnglish(), more); !strings.Contains(got, "And 19500 more") {
		t.Errorf("andMore = %q", got)
	}
}

// The request stops after the first rule is saved: the batch invalidate still
// runs, and on a context that is not cancelled.
func TestRedirectImportInvalidatesAfterRequestCancelled(t *testing.T) {
	t.Parallel()

	g, fr := newRedirectRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g.a.deps.Audit = func(context.Context, AuditEvent) { cancel() }
	invalidated, cancelled := 0, false
	g.a.deps.Invalidate = func(c context.Context) { invalidated++; cancelled = c.Err() != nil }

	req := httptest.NewRequest("POST", "/admin/settings/redirects/import/confirm", strings.NewReader(url.Values{"rows": {"/a,/b\n/c,/d\n"}}.Encode())).WithContext(ctx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", nil)
	g.h.ServeHTTP(httptest.NewRecorder(), req)

	if len(fr.rules) != 1 {
		t.Fatalf("%d rules stored, want 1 before the cancel", len(fr.rules))
	}
	if invalidated != 1 || cancelled {
		t.Errorf("invalidated %d times, cancelled ctx = %v; want once on a live context", invalidated, cancelled)
	}
}

// The Row column holds a line number, so it is the narrow numeric column and
// From takes the slack, not the first column.
func TestRedirectImportRowColumnIsNarrow(t *testing.T) {
	t.Parallel()

	g, _ := newRedirectRig(t)
	rec := postImport(g, "/admin/settings/redirects/import", "owner-token", nil, importPart{"_csrf", "", csrfValue}, importPart{"file", "rules.csv", "from,to,code\n/a,/b,301\n"})
	if rec.Code != 200 {
		t.Fatalf("preview = %d", rec.Code)
	}
	row := importTableRow(rec.Body.String(), 2)
	if !strings.Contains(row, `hm-table__rowhead hm-col-num`) || !strings.Contains(row, `data-label="From"`) || !strings.Contains(row, `hm-col-title">/a<`) {
		t.Errorf("preview row = %q, want Row numeric and From the title column", row)
	}
}
