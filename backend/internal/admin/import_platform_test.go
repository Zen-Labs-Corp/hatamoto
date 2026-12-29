package admin

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	xhtml "golang.org/x/net/html"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/wpimport"
)

func init() {
	areaPages["importplatform"] = []string{"import/platform-source", "import/platform-scan", "import/platform-progress", "import/platform-report"}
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
	// A content JSON export that names its authors: no picker.
	g := add(3, platformimport.SourceGhost, "export.json", importjob.StatusScanned, time.Hour)
	g.Platform = &platformimport.Report{Source: platformimport.SourceGhost, Ref: "ghost:https://blog.example.test", Title: "Field Notes", File: "export.json",
		Posts:   platformimport.PostCounts{Total: 5, Public: 1, Members: 1, Paid: 1, Tiers: 1, Drafts: 1},
		Pages:   platformimport.PostCounts{Total: 1, Public: 1},
		Authors: 2, Tags: 2, Images: 7, OldAddresses: 11, AddressExample: "/{slug}",
		KeptAsIs:    []string{"slugs", "publish dates", "excerpts", "access levels", "bylines"},
		NotImported: []platformimport.Skipped{{What: "redirect rules with patterns", Count: 1, Note: "only literal addresses are imported"}, {What: "comments", Note: "not part of this import"}, {What: "stats", Note: "not part of this import"}},
		Warnings:    []string{"Inner Circle post: tier name \"!!!\" is not a usable tier name and was left out"}}
	// An export zip carries no author per post: the picker shows.
	z := add(4, platformimport.SourceSubstack, "roast-ledger-export.zip", importjob.StatusScanned, 2*time.Hour)
	z.Platform = &platformimport.Report{Source: platformimport.SourceSubstack, Ref: "substack:roast-ledger-export", File: "roast-ledger-export.zip",
		Posts:       platformimport.PostCounts{Total: 214, Public: 161, Members: 6, Paid: 38, Drafts: 9},
		NeedsAuthor: true, Tags: 27, Images: 1340, OldAddresses: 205, AddressExample: "/p/{slug}",
		KeptAsIs:    []string{"slugs", "publish dates", "excerpts", "subtitles as excerpts", "access levels"},
		NotImported: []platformimport.Skipped{{What: "comments", Note: "not part of this import"}, {What: "stats", Count: 12}, {What: "member list", Count: 1, Note: "see the membership plugin"}}}
	// A scan in progress, an import in progress, a finished import and a failed one.
	sc := add(5, platformimport.SourceFeed, "notes.xml", importjob.StatusScanning, 10*time.Minute)
	sc.Phase = "inspect"
	rn := add(6, platformimport.SourceSubstack, "roast-ledger-export.zip", importjob.StatusRunning, 5*time.Minute)
	rn.Phase, rn.PhaseIndex, rn.Platform = "content", 5, runs[pfID(4)].Platform
	rn.Progress = []string{"06:02:01 media: start", "06:04:09 content: start"}
	dn := add(7, platformimport.SourceSubstack, "roast-ledger-export.zip", importjob.StatusCompleted, 4*time.Hour)
	dn.Platform = runs[pfID(4)].Platform
	dn.PlatformResult = &platformimport.Result{RunID: dn.ID, Report: dn.Platform, Created: 213, Updated: 0, Failed: 1, Authors: 0, Terms: 27, MediaImported: 1338, MediaReused: 1,
		MediaFailed: []platformimport.FailedImage{{URL: "https://cdn.example.test/img/missing.png", Err: "HTTP 404"}},
		Redirects:   205, URLConflicts: []wpimport.URLConflict{{URL: "/about", Target: "/about-2", Reason: "a live page answers at /about"}},
		Audit:    &wpimport.AuditResult{Checked: 205, OK: 100, Redirected: 104, Failures: []wpimport.AuditFailure{{URL: "/p/gone-post", Status: 404, Reason: "answers 404"}}},
		Errors:   []wpimport.ItemError{{Kind: "post", ID: "1007", Title: "Broken post", Err: "slug is taken"}},
		Warnings: []string{"Members note: tier name \"!!!\" is not a usable tier name and was left out"}}
	dn.Redirects = []importjob.RedirectRow{{From: "/p/first-roast", To: "/2024/first-roast", Code: 301}}
	fl := add(8, platformimport.SourceGhost, "export.json", importjob.StatusFailed, 6*time.Hour)
	fl.Error, fl.NeedsCredentials = "images: connection reset", true
	fl.Platform = runs[pfID(3)].Platform
	fl.PlatformResult = &platformimport.Result{RunID: fl.ID, Report: fl.Platform, Created: 4, Failed: 1}
	return runs
}

// platformFeedRig is platformRig plus a scanned feed with audio (pfID(9)). The
// run is not in platformRuns: it would be listed on the source page.
func platformFeedRig(t *testing.T) (*rig, *fakeImport) {
	g, f := platformRig(t)
	// A scanned feed with audio: the content type and the field mapping show.
	fd := &importjob.Run{ID: pfID(9), Source: platformimport.SourceFeed, Status: importjob.StatusScanned, Kind: importjob.KindFile, File: "episodes.xml", Started: time.Date(2026, 4, 5, 3, 7, 0, 0, time.UTC), Options: importjob.DefaultOptions()}
	f.runs[fd.ID] = fd
	fd.Platform = &platformimport.Report{Source: platformimport.SourceFeed, Ref: "feed:https://notes.example.test", Title: "Notes", File: "episodes.xml",
		Posts: platformimport.PostCounts{Total: 3, Public: 3}, Audio: 2, AudioBytes: 1234567, OldAddresses: 3,
		FeedFields: []string{"audio_url", "guid", "season"},
		KeptAsIs:   []string{"slugs", "publish dates"}}
	return g, f
}

func platformRig(t *testing.T) (*rig, *fakeImport) {
	f := &fakeImport{runs: platformRuns()}
	return newRig(t, func(d *Deps) {
		d.Import = f
		d.Content.Authors = &fakeAuthors{list: []*person.Person{{ID: fid(801), Name: "Mara Okafor", Slug: "mara-okafor"}, {ID: fid(802), Name: "Jon Reyes", Slug: "jon-reyes"}}}
		ents := newFakeEntities()
		ents.addSchema(901, "Post", "post", `{"type":"object","properties":{"title":{"type":"string"}}}`, `{}`, true)
		ents.addSchema(902, "Items", "items", `{"type":"object","properties":{"guid":{"type":"string"},"season":{"type":"integer"},"audio_url":{"type":"string"}}}`, `{}`, false)
		d.Content.Entities = ents
	}), f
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
		{"scan", "/admin/settings/import/ghost/" + pfID(3).String()},
		{"scan-author", "/admin/settings/import/substack/" + pfID(4).String()},
		{"scanning", "/admin/settings/import/feed/" + pfID(5).String()},
		{"running", "/admin/settings/import/substack/" + pfID(6).String()},
		{"report", "/admin/settings/import/substack/" + pfID(7).String()},
		{"report-failed", "/admin/settings/import/ghost/" + pfID(8).String()},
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
	if rec = platformUpload(g, "/admin/settings/import/platforms", "owner-token", "export", "", nil); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Choose the export file or enter a feed address.") {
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

func TestPlatformScanPageShowsTheBlueprintRows(t *testing.T) {
	g, _ := platformRig(t)
	body := g.do("GET", "/admin/settings/import/substack/"+pfID(4).String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		"Your export: roast-ledger-export.zip", "Author for every post", "Mara Okafor",
		"214 (38 paid, 6 members-only, 9 drafts)", "1,340 to copy to your media library", "205 redirects, /p/{slug} to your site&#39;s addresses",
		"slugs, publish dates, excerpts, subtitles as excerpts, access levels", "comments, stats (12), member list (1)",
		"Nothing has been written yet.", "Import posts", "Download report", `href="/admin/settings/import/substack/` + pfID(4).String() + `/report.json"`,
		"Import steps", "Scan report", "URL check",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scan page lacks %q", want)
		}
	}
	// A file that names its authors has no picker; a run of another source is not found.
	body = g.do("GET", "/admin/settings/import/ghost/"+pfID(3).String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "Author for every post") || !strings.Contains(body, "2 people, bylines kept") || !strings.Contains(body, "1 for tiers") {
		t.Errorf("ghost scan page: picker or rows wrong")
	}
	if rec := g.do("GET", "/admin/settings/import/feed/"+pfID(3).String(), "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("run of another source: %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/settings/import/ghost/"+fixedID(1).String(), "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown run: %d", rec.Code)
	}
}

func TestPlatformStartValidatesTheAuthor(t *testing.T) {
	g, f := platformRig(t)
	start := "/admin/settings/import/substack/" + pfID(4).String() + "/start"
	// An id the picker does not offer, and one that is no id at all, never reach Start.
	for _, bad := range []string{fid(999).String(), "not-an-id"} {
		rec := g.do("POST", start, "owner-token", url.Values{"author": {bad}, "drafts": {"1"}}, nil)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Choose an author from the list.") {
			t.Errorf("author %q: %d", bad, rec.Code)
		}
	}
	if len(f.started) != 0 {
		t.Fatalf("Start was called %d times", len(f.started))
	}
	rec := g.do("POST", start, "owner-token", url.Values{"author": {fid(801).String()}, "drafts": {"1"}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings/import/substack/"+pfID(4).String() {
		t.Fatalf("start: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	want := importjob.Options{Drafts: true, Media: true, Author: fid(801).String()}
	if len(f.started) != 1 || !reflect.DeepEqual(f.started[0], want) {
		t.Errorf("options %+v, want %+v", f.started, want)
	}
	// No author and no drafts: the options say so.
	g.do("POST", start, "owner-token", url.Values{}, nil)
	if got := f.started[len(f.started)-1]; got.Drafts || got.Author != "" || !got.Media {
		t.Errorf("options %+v", got)
	}
	if rec := g.do("POST", start, "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden {
		t.Errorf("editor start: %d", rec.Code)
	}
}

func TestPlatformFeedScanGoldenAndA11y(t *testing.T) {
	g, _ := platformFeedRig(t)
	rec := g.do("GET", "/admin/settings/import/feed/"+pfID(9).String(), "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("scan-feed: %d %s", rec.Code, rec.Body.String())
	}
	body := normalizePage(rec.Body.String())
	compareGolden(t, "pages/import-platform-scan-feed.html", body)
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("scan-feed a11y: %s", strings.Join(issues, "; "))
	}
	for _, want := range []string{"Import into", `name="map_guid"`, "2 items with audio", "Feed: Notes, 3 items, 2 with audio"} {
		if !strings.Contains(body, want) {
			t.Errorf("feed scan page lacks %q", want)
		}
	}
	if !regexp.MustCompile(`value="keep"[^>]*checked`).MatchString(body) {
		t.Errorf("feed scan page: keep is not the default audio choice")
	}
	ghost := g.do("GET", "/admin/settings/import/ghost/"+pfID(3).String(), "owner-token", nil, nil).Body.String()
	for _, not := range []string{"Import into", `name="map_guid"`, `name="audio"`} {
		if strings.Contains(ghost, not) {
			t.Errorf("ghost scan page has %q", not)
		}
	}
}

func TestPlatformStartFeedMapping(t *testing.T) {
	g, f := platformFeedRig(t)
	start := "/admin/settings/import/feed/" + pfID(9).String() + "/start"
	post := func(v url.Values) *httptest.ResponseRecorder { return g.do("POST", start, "owner-token", v, nil) }
	for name, v := range map[string]url.Values{
		"unknown type":     {"schema": {"nope"}},
		"duplicate target": {"schema": {"items"}, "map_guid": {"guid"}, "map_season": {"guid"}},
	} {
		if rec := post(v); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// a mapping left over from another type is replaced by this type's fields, not refused
	rec := post(url.Values{"schema": {"items"}, "map_guid": {"missing"}})
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "Some chosen attributes are not fields of") || !strings.Contains(body, `<option value="season"`) {
		t.Errorf("stale mapping: %d", rec.Code)
	}
	rec = post(url.Values{"schema": {"items"}, "action": {"fields"}})
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, `<option value="audio_url"`) || !strings.Contains(body, `<option value="season"`) {
		t.Errorf("fields: %d", rec.Code)
	}
	if len(f.started) != 0 {
		t.Fatalf("Start was called %d times", len(f.started))
	}
	rec = post(url.Values{"schema": {"items"}, "map_guid": {"guid"}, "map_season": {"season"}, "audio": {"copy"}, "drafts": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	want := importjob.Options{Drafts: true, Media: true, Schema: "items", Fields: map[string]string{"guid": "guid", "season": "season"}, CopyAudio: true}
	if len(f.started) != 1 || !reflect.DeepEqual(f.started[0], want) {
		t.Errorf("options %+v, want %+v", f.started, want)
	}
}

func TestPlatformReportDownloads(t *testing.T) {
	g, _ := platformRig(t)
	rec := g.do("GET", "/admin/settings/import/ghost/"+pfID(3).String()+"/report.json", "owner-token", nil, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Disposition") != `attachment; filename="import-report.json"` || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("download: %d %v", rec.Code, rec.Header())
	}
	var rep platformimport.Report
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rep.Source != platformimport.SourceGhost || rep.Posts.Total != 5 || rep.OldAddresses != 11 {
		t.Errorf("report %+v: %v", rep, err)
	}
	if rec := g.do("GET", "/admin/settings/import/ghost/"+pfID(3).String()+"/report.json", "editor-token", nil, nil); rec.Code != http.StatusForbidden {
		t.Errorf("editor download: %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/settings/import/ghost/"+pfID(1).String()+"/report.json", "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("run without a report or of another source: %d", rec.Code)
	}
}

func TestEveryPlatformPhaseHasALabel(t *testing.T) {
	t.Parallel()
	for _, p := range importjob.PlatformPhases {
		if platformPhaseLabels[p] == "" {
			t.Errorf("phase %q has no label", p)
		}
	}
}

func TestPlatformRunPagesByState(t *testing.T) {
	g, _ := platformRig(t)
	page := func(source string, n int, query string) string {
		return g.do("GET", "/admin/settings/import/"+source+"/"+pfID(n).String()+query, "owner-token", nil, nil).Body.String()
	}
	body := page("substack", 6, "")
	for _, want := range []string{`<noscript><meta http-equiv="refresh" content="3"></noscript>`, `hx-trigger="every 3s"`, "hm-tracker", "Importing your posts", "Posts and pages: in progress",
		`action="/admin/settings/import/substack/` + pfID(6).String() + `/cancel"`, "Stop the import"} {
		if !strings.Contains(body, want) {
			t.Errorf("running page lacks %q", want)
		}
	}
	if !strings.Contains(page("feed", 5, ""), "Now: Checking the site.") {
		t.Error("the scanning callout keeps the live phase")
	}
	body = page("substack", 7, "")
	for _, want := range []string{"https://cdn.example.test/img/missing.png", `href="/p/gone-post"`, `href="/p/first-roast"`, "slug is taken", "205 old addresses checked.", "Import another file", "URL check"} {
		if !strings.Contains(body, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(body, `/resume" enctype`) || strings.Contains(body, "http-equiv") {
		t.Error("a finished report offers resume or refreshes")
	}
	// A failed run with its file gone asks for the file again.
	body = page("ghost", 8, "")
	if !strings.Contains(body, `name="export"`) || !strings.Contains(body, "Resume the import") || !strings.Contains(body, "images: connection reset") {
		t.Error("failed report: resume form")
	}
	// A poll that finds the run in another state moves the page; a poll in the same state answers the fragment.
	rec := g.do("GET", "/admin/settings/import/substack/"+pfID(7).String()+"?poll=running", "owner-token", nil, map[string]string{"HX-Request": "true", "HX-Target": "import-progress"})
	if rec.Header().Get("HX-Redirect") != "/admin/settings/import/substack/"+pfID(7).String() {
		t.Errorf("poll of a finished run: %d %v", rec.Code, rec.Header())
	}
	rec = g.do("GET", "/admin/settings/import/substack/"+pfID(6).String()+"?poll=running", "owner-token", nil, map[string]string{"HX-Request": "true", "HX-Target": "import-progress"})
	if rec.Code != 200 || rec.Header().Get("HX-Redirect") != "" || strings.Contains(rec.Body.String(), "<html") {
		t.Errorf("poll of a running run answers the fragment: %d", rec.Code)
	}
}

func TestPlatformCancel(t *testing.T) {
	g, f := platformRig(t)
	target := "/admin/settings/import/substack/" + pfID(6).String() + "/cancel"
	if rec := g.do("POST", target, "owner-token", url.Values{}, nil); rec.Code != http.StatusSeeOther || f.cancels != 1 || rec.Header().Get("Location") != "/admin/settings/import/substack/"+pfID(6).String() {
		t.Errorf("cancel: %d %d %s", rec.Code, f.cancels, rec.Header().Get("Location"))
	}
	if rec := g.do("POST", target, "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden || f.cancels != 1 {
		t.Errorf("editor cancel: %d", rec.Code)
	}
	// A run of another source, or a WordPress run, is never cancelled through this route.
	if rec := g.do("POST", "/admin/settings/import/feed/"+pfID(6).String()+"/cancel", "owner-token", url.Values{}, nil); rec.Code != http.StatusNotFound || f.cancels != 1 {
		t.Errorf("wrong source: %d", rec.Code)
	}
	// And the WordPress route does not stop a platform run.
	if rec := g.do("POST", "/admin/settings/import/wordpress/"+pfID(6).String()+"/cancel", "owner-token", url.Values{}, nil); rec.Code != http.StatusNotFound || f.cancels != 1 {
		t.Errorf("WordPress route on a platform run: %d, %d cancels", rec.Code, f.cancels)
	}
}

func TestPlatformResume(t *testing.T) {
	g, f := platformRig(t)
	target := "/admin/settings/import/ghost/" + pfID(8).String() + "/resume"
	// The same kind of file goes on to Resume, with the file.
	const ghostJSON = `{"db":[{"meta":{},"data":{"posts":[]}}]}`
	rec := platformUpload(g, target, "owner-token", "export", "export.json", []byte(ghostJSON))
	if rec.Code != http.StatusSeeOther || len(f.resumed) != 1 || f.resumed[0] == nil || f.resumed[0].WXRName != "export.json" || f.resumed[0].Platform != platformimport.SourceGhost {
		t.Fatalf("resume: %d %+v", rec.Code, f.resumed)
	}
	// Another kind of file, a member list, or no file at all (the file is gone) is a field error.
	for name, c := range map[string]struct {
		file, data, want string
	}{
		"other kind": {"notes.xml", platformFeedFile, "not the same kind of file"},
		"members":    {"members.csv", platformMembers, "Member lists are imported by your membership plugin."},
		"no file":    {"", "", "Upload the same export file again."},
	} {
		rec := platformUpload(g, target, "owner-token", "export", c.file, []byte(c.data))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if len(f.resumed) != 1 {
		t.Errorf("Resume was called %d times", len(f.resumed))
	}
}

// The platform pages sit under the WordPress import tab's path but are not
// that page, so the trail must not name it.
func TestPlatformPagesCrumbsDoNotSayWordPressImport(t *testing.T) {
	g, _ := platformRig(t)
	for _, p := range []string{"/admin/settings/import/platforms", "/admin/settings/import/ghost/" + pfID(3).String(),
		"/admin/settings/import/substack/" + pfID(6).String(), "/admin/settings/import/substack/" + pfID(7).String()} {
		body := g.do("GET", p, "owner-token", nil, nil).Body.String()
		i := strings.Index(body, `aria-label="Breadcrumb"`)
		crumbs := body[i : i+strings.Index(body[i:], "</nav>")]
		if strings.Contains(crumbs, "WordPress import") || !strings.Contains(crumbs, "Other platforms") {
			t.Errorf("%s: crumbs %s", p, crumbs)
		}
	}
}

func TestPlatformFeedScanWithoutContentTypesShowsANotice(t *testing.T) {
	f := &fakeImport{runs: platformRuns()}
	g := newRig(t, func(d *Deps) {
		d.Import = f
		d.Content.Entities = newFakeEntities()
	})
	f.runs[pfID(9)] = &importjob.Run{ID: pfID(9), Source: platformimport.SourceFeed, Status: importjob.StatusScanned, Kind: importjob.KindFile, File: "episodes.xml", Options: importjob.DefaultOptions(),
		Platform: &platformimport.Report{Source: platformimport.SourceFeed, Title: "Notes", File: "episodes.xml", Posts: platformimport.PostCounts{Total: 3, Public: 3}}}
	rec := g.do("GET", "/admin/settings/import/feed/"+pfID(9).String(), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `id="feed-no-types"`) {
		t.Fatalf("no notice: %d", rec.Code)
	}
	if strings.Contains(body, `name="schema"`) {
		t.Errorf("an empty type select is offered")
	}
	if strings.Contains(body, "Import posts") || strings.Contains(body, `value="fields"`) {
		t.Errorf("an Import button is offered with nothing to import into")
	}
}

// The feed scan cards must all sit in the form's column: a stray closing tag
// after the "Import into" card once ended the column early.
func TestPlatformFeedScanCardsShareTheFormColumn(t *testing.T) {
	g, _ := platformFeedRig(t)
	rec := g.do("GET", "/admin/settings/import/feed/"+pfID(9).String(), "owner-token", nil, nil)
	root, err := xhtml.Parse(strings.NewReader(rec.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	attr := func(n *xhtml.Node, key string) string {
		for _, a := range n.Attr {
			if a.Key == key {
				return a.Val
			}
		}
		return ""
	}
	var form *xhtml.Node
	var find func(n *xhtml.Node)
	find = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "form" && strings.Contains(attr(n, "class"), "hm-stack") && form == nil {
			form = n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(root)
	if form == nil {
		t.Fatal("no stack form on the feed scan page")
	}
	column := map[string]bool{}
	for c := form.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		column[attr(c, "id")] = true
	}
	for _, id := range []string{"feed-target", "counts"} {
		if !column[id] {
			t.Errorf("card %q is not a direct child of the form column", id)
		}
	}
	hasAudio := false
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "input" && attr(n, "name") == "audio" {
			for p := n.Parent; p != nil; p = p.Parent {
				if p == form {
					hasAudio = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if !hasAudio {
		t.Error("the audio choice is outside the form")
	}
}

func TestPlatformFeedScanMapsOnlyTheFieldsTheFeedHas(t *testing.T) {
	g, f := platformFeedRig(t)
	rep := f.runs[pfID(9)].Platform
	rep.Audio, rep.AudioBytes, rep.FeedFields = 0, 0, []string{"guid"}
	body := g.do("GET", "/admin/settings/import/feed/"+pfID(9).String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `name="map_guid"`) || !strings.Contains(body, "Feed: Notes, 3 items</p>") {
		t.Errorf("plain feed lacks the GUID row or the summary")
	}
	for _, not := range []string{`name="map_audio_url"`, `name="map_season"`, "with audio"} {
		if strings.Contains(body, not) {
			t.Errorf("plain feed shows %q", not)
		}
	}
	// a field the feed does not have is not mapped, whatever is posted
	post := g.do("POST", "/admin/settings/import/feed/"+pfID(9).String()+"/start", "owner-token", url.Values{"schema": {"items"}, "map_season": {"season"}}, nil)
	if post.Code != http.StatusSeeOther || len(f.started) != 1 || f.started[0].Fields != nil {
		t.Errorf("start: %d %+v", post.Code, f.started)
	}
}

// platformFeedAddress posts the upload form with a feed address and no file.
func platformFeedAddress(g *rig, addr string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("feed_url", addr)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/platforms", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	out := httptest.NewRecorder()
	g.h.ServeHTTP(out, req)
	return out
}

// deadlineRecorder records SetWriteDeadline calls like a real server connection.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.deadlines = append(d.deadlines, t)
	return nil
}

// The synchronous feed fetch (up to 60 s) must not outlive the write timeout.
func TestPlatformImportFeedAddressExtendsTheWriteDeadline(t *testing.T) {
	g, _ := platformRig(t)
	var atFetch []time.Time
	var rec *deadlineRecorder
	g.a.feedFetch = func(context.Context, string) (string, error) {
		atFetch = append([]time.Time(nil), rec.deadlines...)
		return "", errors.New("fetch feed: timeout")
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("feed_url", "https://notes.example.test/feed.xml")
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/platforms", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec = &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	g.h.ServeHTTP(rec, req)
	if len(atFetch) == 0 || time.Until(atFetch[len(atFetch)-1]) < 60*time.Second {
		t.Fatalf("write deadline before the fetch = %v, want at least 60s ahead", atFetch)
	}
}

func TestPlatformImportBeginFetchesAFeedAddress(t *testing.T) {
	g, f := platformRig(t)
	var fetched []string
	g.a.feedFetch = func(_ context.Context, addr string) (string, error) {
		fetched = append(fetched, addr)
		p := filepath.Join(t.TempDir(), "feed.xml")
		return p, os.WriteFile(p, []byte(platformFeedFile), 0o600)
	}
	rec := platformFeedAddress(g, "https://notes.example.test/feed.xml")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings/import/feed/"+fixedID(1).String() {
		t.Fatalf("begin: %d %s", rec.Code, rec.Body.String())
	}
	if len(fetched) != 1 || fetched[0] != "https://notes.example.test/feed.xml" {
		t.Errorf("fetched %v", fetched)
	}
	if len(f.began) != 1 || f.began[0].Platform != platformimport.SourceFeed || f.began[0].WXRName != "notes.example.test.xml" {
		t.Fatalf("source: %+v", f.began)
	}
}

func TestPlatformImportFeedAddressRefusals(t *testing.T) {
	g, f := platformRig(t)
	g.a.feedFetch = func(_ context.Context, addr string) (string, error) {
		if strings.Contains(addr, "dns") {
			return "", errors.New("fetch feed: dial tcp: lookup db.internal.corp on 10.1.2.3:53: no such host")
		}
		if strings.Contains(addr, "gone") {
			return "", errors.New("fetch feed: the site answered 404 Not Found")
		}
		p := filepath.Join(t.TempDir(), "notes.txt")
		return p, os.WriteFile(p, []byte("not a feed"), 0o600)
	}
	if body := platformFeedAddress(g, "https://notes.example.test/dns.xml").Body.String(); !strings.Contains(body, "The feed could not be fetched.") ||
		strings.Contains(body, "10.1.2.3") || strings.Contains(body, "internal.corp") {
		t.Errorf("the fetch error leaks detail: %s", body)
	}
	for addr, want := range map[string]string{
		"ftp://notes.example.test/feed.xml":    "http:// or https://",
		"notes.example.test/feed.xml":          "http:// or https://",
		"https://notes.example.test/gone.xml":  "The feed could not be fetched",
		"https://notes.example.test/page.html": "did not return an RSS or Atom feed",
	} {
		rec := platformFeedAddress(g, addr)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d, want a refusal with %q", addr, rec.Code, want)
		}
	}
	if len(f.began) != 0 {
		t.Errorf("a refused address began a run: %+v", f.began)
	}
}

// The wizard has no allow-private switch: a feed on a private host is refused by the real fetcher.
func TestPlatformImportFeedAddressRefusesPrivateHosts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(platformFeedFile)) }))
	defer srv.Close()
	g, f := platformRig(t)
	rec := platformFeedAddress(g, srv.URL+"/feed.xml")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "private or internal network") {
		t.Fatalf("private host: %d", rec.Code)
	}
	if len(f.began) != 0 {
		t.Errorf("a private host began a run: %+v", f.began)
	}
}

func TestPlatformImportFileAndAddressTogetherAreRefused(t *testing.T) {
	g, f := platformRig(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("feed_url", "https://notes.example.test/feed.xml")
	part, _ := mw.CreateFormFile("export", "notes.xml")
	_, _ = part.Write([]byte(platformFeedFile))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/platforms", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not both") || len(f.began) != 0 {
		t.Fatalf("both: %d began %d", rec.Code, len(f.began))
	}
}

// A chosen type's attributes are preselected by name and alias when their type fits.
func TestPlatformFeedScanSuggestsAttributesByNameAndType(t *testing.T) {
	g, f := platformFeedRig(t)
	g.a.deps.Content.Entities.(*fakeEntities).addSchema(903, "Episodes", "episodes",
		`{"type":"object","properties":{"enclosure_url":{"type":"string"},"audio_bytes":{"type":"integer"},"number":{"type":"integer"},"guid":{"type":"string"},"season":{"type":"string"}}}`, `{}`, false)
	f.runs[pfID(9)].Platform.FeedFields = []string{"audio_url", "audio_length", "episode", "guid", "season"}
	body := g.do("POST", "/admin/settings/import/feed/"+pfID(9).String()+"/start", "owner-token", url.Values{"schema": {"episodes"}, "action": {"fields"}}, nil).Body.String()
	selected := func(field string) string {
		sel := regexp.MustCompile(`(?s)<select[^>]*name="map_` + field + `".*?</select>`).FindString(body)
		m := regexp.MustCompile(`<option value="([^"]*)" selected`).FindStringSubmatch(sel)
		if m == nil {
			t.Fatalf("no map_%s select", field)
		}
		return m[1]
	}
	for field, want := range map[string]string{"audio_url": "enclosure_url", "audio_length": "audio_bytes", "episode": "number", "guid": "guid", "season": ""} {
		if got := selected(field); got != want {
			t.Errorf("map_%s preselects %q, want %q", field, got, want)
		}
	}
}
