package admin

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// importStartPaste posts the options form with pasted settings text and an
// optional settings file.
func importStartPaste(g *rig, id uuid.UUID, text, file string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("types", "post")
	_ = mw.WriteField("seo_text", text)
	if file != "" {
		part, _ := mw.CreateFormFile("seo_file", "settings.json")
		_, _ = part.Write([]byte(file))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+id.String()+"/start", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

// Yoast shows its export as text in a box: pasting it is enough.
func TestImportStartPastedYoastText(t *testing.T) {
	g, f, ids := importRig(t)
	yoast, err := os.ReadFile("../wpimport/testdata/seo/yoast-export.txt")
	if err != nil {
		t.Fatal(err)
	}
	if rec := importStartPaste(g, ids["scanned"], string(yoast), ""); rec.Code != http.StatusSeeOther {
		t.Fatalf("pasted Yoast text: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.seoFiles) != 1 || f.seoFiles[0] == nil || f.seoFiles[0].Plugin != "yoast" {
		t.Fatalf("seo files %+v", f.seoFiles)
	}
	// Both a file and a paste: refused, nothing starts.
	rec := importStartPaste(g, ids["scanned"], string(yoast), `{"modules":["x"],"settings":{"titles":{"title_separator":"-"}}}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Choose the settings file or paste its text, not both.") {
		t.Errorf("file and text: %d", rec.Code)
	}
	// A paste that is no export: refused on the text box, and the text comes back to be corrected.
	rec = importStartPaste(g, ids["scanned"], "hello <b>there</b>", "")
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "not a supported settings file") ||
		!strings.Contains(body, `id="seo_text-error"`) || !strings.Contains(body, "hello &lt;b&gt;there&lt;/b&gt;</textarea>") {
		t.Errorf("bad text: %d\n%s", rec.Code, body)
	}
	if len(f.started) != 1 {
		t.Errorf("a refused paste started a run: %d", len(f.started))
	}
}

// The options page says where each plugin keeps its export, and names the
// detected plugin's menu path.
func TestImportOptionsSayWhereTheExportsAre(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.SEOPlugin = "aioseo"
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/options", "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		"Detected plugin: All in One SEO. Its export: All in One SEO &gt; Tools &gt; Import/Export &gt; Export Settings.",
		"Where to find the settings export", "Rank Math SEO &gt; Status &amp; Tools &gt; Import &amp; Export &gt; Export Settings",
		"Yoast SEO &gt; Tools &gt; Import and Export &gt; Export settings", "SEO &gt; Tools &gt; Export settings",
		"It has no settings export", `name="seo_text"`, "Where to find the redirects export", "Export to .htaccess",
		`accept=".json,.csv,.htaccess"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("options page lacks %q", want)
		}
	}
}
