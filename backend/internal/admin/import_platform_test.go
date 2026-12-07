package admin

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/platformimport"
)

func init() {
	areaPages["importplatform"] = []string{"import/platform-source"}
}

// pfID is the id of a platform run fixture (fixedID stops at 9).
func pfID(n int) uuid.UUID {
	return uuid.MustParse("00000000-0000-4000-8000-0000000001" + string(rune('0'+n/10)) + string(rune('0'+n%10)))
}

// platformRuns are runs of the platform importers in each state.
func platformRuns() map[uuid.UUID]*importjob.Run {
	stamp := time.Date(2026, 4, 5, 6, 7, 0, 0, time.UTC)
	runs := map[uuid.UUID]*importjob.Run{}
	add := func(n int, source, file, status string, age time.Duration) *importjob.Run {
		r := &importjob.Run{ID: pfID(n), Source: source, Status: status, Kind: importjob.KindFile, File: file, Started: stamp.Add(-age), Options: importjob.DefaultOptions()}
		runs[r.ID] = r
		return r
	}
	add(1, platformimport.SourceSubstack, "field-ledger.zip", importjob.StatusCompleted, 48*time.Hour)
	add(2, platformimport.SourceFeed, "notes.xml", importjob.StatusFailed, 24*time.Hour)
	return runs
}

func platformRig(t *testing.T) (*rig, *fakeImport) {
	f := &fakeImport{runs: platformRuns()}
	return newRig(t, func(d *Deps) { d.Import = f }), f
}

// platformUpload posts the upload form as the page does: token first, then the file.
func platformUpload(g *rig, target, token, field, name string, data []byte) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	if name != "" {
		part, _ := mw.CreateFormFile(field, name)
		_, _ = part.Write(data)
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", target, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: token})
	g.addFetchMeta(req, token, map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

const (
	platformFeedFile = `<?xml version="1.0"?><rss version="2.0"><channel><title>Notes</title><link>https://notes.example.test</link></channel></rss>`
	platformMembers  = "email,name,created_at,subscribed,labels\nreader@example.test,Sample Reader,2025-01-02,true,early\n"
)

func TestPlatformImportWizardPagesGoldenAndA11y(t *testing.T) {
	g, _ := platformRig(t)
	pages := []struct{ name, path string }{
		{"source", "/admin/settings/import/platforms"},
	}
	for _, p := range pages {
		rec := g.do("GET", p.path, "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", p.name, rec.Code, rec.Body.String())
		}
		body := normalizePage(rec.Body.String())
		compareGolden(t, "pages/import-platform-"+p.name+".html", body)
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("%s a11y: %s", p.name, strings.Join(issues, "; "))
		}
	}
}

func TestPlatformImportIsOwnerOnly(t *testing.T) {
	g, _ := platformRig(t)
	for _, p := range []string{"/admin/settings/import/platforms", "/admin/settings/import/feed"} {
		if rec := g.do("GET", p, "editor-token", nil, nil); rec.Code != http.StatusForbidden {
			t.Errorf("editor GET %s = %d", p, rec.Code)
		}
		if rec := g.do("GET", p, "", nil, nil); rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
			t.Errorf("signed out GET %s = %d", p, rec.Code)
		}
	}
	if rec := platformUpload(g, "/admin/settings/import/platforms", "editor-token", "export", "notes.xml", []byte(platformFeedFile)); rec.Code != http.StatusForbidden {
		t.Errorf("editor POST = %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/settings/import/feed", "owner-token", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("GET /feed = %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/settings/import/nope", "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("GET /nope = %d", rec.Code)
	}
	none := newRig(t)
	if rec := none.do("GET", "/admin/settings/import/platforms", "owner-token", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("without a service: %d", rec.Code)
	}
}

func TestPlatformImportBeginDetectsTheSource(t *testing.T) {
	g, f := platformRig(t)
	rec := platformUpload(g, "/admin/settings/import/platforms", "owner-token", "export", "notes.xml", []byte(platformFeedFile))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings/import/feed/"+fixedID(1).String() {
		t.Fatalf("begin: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(f.began) != 1 || f.began[0].Platform != platformimport.SourceFeed || f.began[0].Kind != importjob.KindFile || f.began[0].WXRName != "notes.xml" {
		t.Fatalf("source: %+v", f.began)
	}
}

func TestPlatformImportRefusesUnreadableFiles(t *testing.T) {
	g, f := platformRig(t)
	post := func(name, data string) *httptest.ResponseRecorder {
		return platformUpload(g, "/admin/settings/import/platforms", "owner-token", "export", name, []byte(data))
	}
	rec := post("subscribers.csv", platformMembers)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Member lists are imported by your membership plugin.") {
		t.Errorf("member file: %d %s", rec.Code, rec.Body.String())
	}
	if rec = post("notes.txt", "hello"); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not a content export we can read") {
		t.Errorf("unknown file: %d", rec.Code)
	}
	if rec = platformUpload(g, "/admin/settings/import/platforms", "owner-token", "export", "", nil); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Choose the export file.") {
		t.Errorf("no file: %d", rec.Code)
	}
	if len(f.began) != 0 {
		t.Errorf("Begin was called %d times", len(f.began))
	}
}

func TestPlatformImportMemberFileNamesTheMembersPlugin(t *testing.T) {
	f := &fakeImport{runs: platformRuns()}
	g := newRig(t, func(d *Deps) {
		d.Import = f
		d.Growth.Plugins = &fakePlugins{list: []PluginInfo{{Name: "members"}}}
	})
	rec := platformUpload(g, "/admin/settings/import/platforms", "owner-token", "export", "members.csv", []byte(platformMembers))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Member lists are imported in Plugins &gt; members &gt; Import.") {
		t.Errorf("member file: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.began) != 0 {
		t.Error("Begin was called")
	}
}

func TestPlatformImportUploadFormKeepsTheTokenOutOfTheURL(t *testing.T) {
	g, _ := platformRig(t)
	body := g.do("GET", "/admin/settings/import/platforms", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "_csrf=") {
		t.Error("the upload form puts the token in its action URL")
	}
	if !strings.Contains(body, `enctype="multipart/form-data"`) {
		t.Error("the upload form is not multipart")
	}
}
