package admin

import (
	"bytes"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/importjob"
)

// startUpload is one file field of an options form post.
type startUpload struct{ field, name, body string }

// importStartFields posts the options form with extra fields and files.
func importStartFields(g *rig, id uuid.UUID, fields map[string]string, files ...startUpload) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("types", "post")
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for _, f := range files {
		part, _ := mw.CreateFormFile(f.field, f.name)
		_, _ = part.Write([]byte(f.body))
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

// keptToken returns the value of the kept-file switch named field, "" when
// the page does not offer one.
func keptToken(body, field string) string {
	m := regexp.MustCompile(`name="` + field + `" value="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}

const rankMathSettings = `{"modules":["x"],"settings":{"titles":{"title_separator":"-"}}}`

// A refused redirects file must not silently drop the settings file the owner
// picked in the same try: the page offers it again, and the next try uses it.
func TestImportStartKeepsTheSettingsFileWhenRedirectsAreRefused(t *testing.T) {
	g, f, ids := importRig(t)
	rec := importStartFields(g, ids["scanned"], map[string]string{"seo_live": "1"},
		startUpload{"seo_file", "rank-math-settings.json", rankMathSettings},
		startUpload{"redirects_file", "rank-math-redirections.htaccess", "RewriteRule ^old/?$ /new/ [R=301,L]"})
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "not a supported redirects file") {
		t.Fatalf("bad redirects file: %d", rec.Code)
	}
	if !strings.Contains(body, "A file was refused") {
		t.Error("the top of the page does not say a file was refused")
	}
	tok := keptToken(body, "seo_file_kept")
	if tok == "" || !strings.Contains(body, "Keep rank-math-settings.json") {
		t.Fatalf("the settings file the owner picked is not offered again: %.400s", body[strings.Index(body, "opt-seo"):])
	}
	if strings.Contains(body, rankMathSettings) || strings.Contains(body, "title_separator") {
		t.Error("the page echoes the settings file")
	}
	if keptToken(body, "redirects_file_kept") != "" {
		t.Error("a refused redirects file is offered as kept")
	}
	if len(f.started) != 0 {
		t.Fatalf("a refused file started a run")
	}
	good, err := os.ReadFile("../wpimport/testdata/redirects/redirection.json")
	if err != nil {
		t.Fatal(err)
	}
	// The second try picks only a good redirects file and leaves the switch on.
	rec = importStartFields(g, ids["scanned"], map[string]string{"seo_live": "1", "seo_file_kept": tok},
		startUpload{"redirects_file", "redirects.json", string(good)})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("second try: %d %.300s", rec.Code, rec.Body.String())
	}
	if len(f.seoFiles) != 1 || f.seoFiles[0] == nil || f.seoFiles[0].Plugin != "rankmath" {
		t.Fatalf("the run started without the settings file: %+v", f.seoFiles)
	}
	if f.redirectFiles[0] == nil || len(f.redirectFiles[0].Rules) == 0 {
		t.Errorf("redirects file %+v", f.redirectFiles)
	}
}

// The same holds the other way round, and a kept file switched off is dropped.
func TestImportStartKeepsTheRedirectsFileWhenSettingsAreRefused(t *testing.T) {
	g, f, ids := importRig(t)
	good, err := os.ReadFile("../wpimport/testdata/redirects/redirection.json")
	if err != nil {
		t.Fatal(err)
	}
	gf, err := os.ReadFile("../wpimport/testdata/forms/gf-export.json")
	if err != nil {
		t.Fatal(err)
	}
	rec := importStartFields(g, ids["scanned"], nil,
		startUpload{"seo_file", "notes.txt", "not a settings file"},
		startUpload{"redirects_file", "redirects.json", string(good)},
		startUpload{"form_files", "contact.json", string(gf)})
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "not a supported settings file") {
		t.Fatalf("bad settings file: %d", rec.Code)
	}
	tok := keptToken(body, "redirects_file_kept")
	if tok == "" || !strings.Contains(body, "Keep redirects.json") {
		t.Fatal("the redirects file the owner picked is not offered again")
	}
	if !strings.Contains(body, "Add your form exports again") {
		t.Error("form exports are dropped without a word")
	}
	// A token is good for its own run only.
	if rec := importStartFields(g, ids["existing"], map[string]string{"redirects_file_kept": tok}); rec.Code != http.StatusSeeOther || f.redirectFiles[0] != nil {
		t.Fatalf("another run used the kept file: %d %+v", rec.Code, f.redirectFiles)
	}
	// Switched off (not sent): the run starts without it.
	if rec := importStartFields(g, ids["scanned"], nil); rec.Code != http.StatusSeeOther || f.redirectFiles[1] != nil {
		t.Fatalf("switched off: %d %+v", rec.Code, f.redirectFiles)
	}
	if rec := importStartFields(g, ids["scanned"], map[string]string{"redirects_file_kept": tok}); rec.Code != http.StatusSeeOther || f.redirectFiles[2] == nil {
		t.Fatalf("kept: %d %+v", rec.Code, f.redirectFiles)
	}
}

// A scan that fails goes back to the address step, with the reason and the
// address and user filled in, not to the Report step of an import that never ran.
func TestImportFailedScanStaysOnTheSourceStep(t *testing.T) {
	g, f, _ := importRig(t)
	id := uuid.MustParse("00000000-0000-4000-8000-0000000000f1")
	f.runs[id] = &importjob.Run{ID: id, Status: importjob.StatusFailed, Kind: importjob.KindREST, URL: "https://old.example.com", User: "admin",
		Error: "WordPress refused the application password", Options: importjob.DefaultOptions()}
	rec := g.do("GET", "/admin/settings/import/wordpress/"+id.String(), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("%d", rec.Code)
	}
	if !strings.Contains(body, "Step 1 of 6") || strings.Contains(body, "Step 5 of 6") {
		t.Errorf("a failed scan is not on the source step")
	}
	for _, want := range []string{"The scan did not finish", "WordPress refused the application password",
		`id="url" name="url" value="https://old.example.com"`, `id="user" name="user" value="admin"`, "enter the application password again"} {
		if !strings.Contains(body, want) {
			t.Errorf("failed scan page lacks %q", want)
		}
	}
	if strings.Contains(body, "Import report") {
		t.Error("a failed scan is called an import report")
	}
	if strings.Contains(body, `type="password" id="password" name="password" value=`) {
		t.Error("the password is filled in")
	}
	// A stopped scan says so.
	f.runs[id].Status, f.runs[id].Error = importjob.StatusCanceled, ""
	body = g.do("GET", "/admin/settings/import/wordpress/"+id.String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "The scan was stopped") || !strings.Contains(body, "Step 1 of 6") {
		t.Error("a stopped scan is not shown on the source step")
	}
}

// Coming back to the import page after a scan leads back to that scan.
func TestImportSourceLeadsBackToTheWaitingScan(t *testing.T) {
	g, f, ids := importRig(t)
	scanned := f.runs[ids["scanned"]]
	f.runs = map[uuid.UUID]*importjob.Run{scanned.ID: scanned}
	body := g.do("GET", "/admin/settings/import", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Your scan is ready") || !strings.Contains(body, `href="/admin/settings/import/wordpress/`+scanned.ID.String()+`"`) ||
		!strings.Contains(body, "Open the scan report") {
		t.Errorf("the source page does not lead back to the waiting scan")
	}
	// A finished import waits for nothing.
	done := f.runs[scanned.ID]
	done.Status = importjob.StatusCompleted
	body = g.do("GET", "/admin/settings/import", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, `id="import-waiting"`) {
		t.Error("a completed import is shown as waiting")
	}
}
