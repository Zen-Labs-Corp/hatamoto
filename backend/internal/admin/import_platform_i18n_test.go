package admin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

// pseudoPlatformRig is platformRig with the pseudo pack as the admin language.
func pseudoPlatformRig(t *testing.T) (*rig, *fakeImport) {
	t.Helper()
	g, f := platformRig(t)
	pseudoDefault(t, g)
	return g, f
}

// platformFaults makes a platform run fail to load or to cancel.
type platformFaults struct {
	*fakeImport
	getErr, cancelErr error
}

func (p *platformFaults) GetSource(ctx context.Context, id uuid.UUID, source string) (*importjob.Run, error) {
	if p.getErr != nil {
		return nil, p.getErr
	}
	return p.fakeImport.GetSource(ctx, id, source)
}

func (p *platformFaults) Cancel(ctx context.Context, id uuid.UUID, a importjob.Actor) error {
	if p.cancelErr != nil {
		return p.cancelErr
	}
	return p.fakeImport.Cancel(ctx, id, a)
}

// wantPlatformFrame asserts what every platform page shares: title, heading,
// step list, and the crumb trail ending in the page title.
func wantPlatformFrame(t *testing.T, g *rig, body, title string, crumbLink bool) {
	t.Helper()
	atEsc(t, body, "<title>", title, " · Hatamoto</title>")
	atEsc(t, body, `<h1>`, title, "</h1>")
	atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import steps", `"`)
	for _, step := range []string{"Source", "Scan report", "Import", "URL check"} {
		atEsc(t, body, `<span class="hm-steps__label">`, step, "")
	}
	if crumbLink {
		atEsc(t, body, `<li><a href="`+g.a.adminPath+platformUploadPath+`">`, "Other platforms", "</a></li>")
		atEsc(t, body, `<li aria-current="page">`, title, "</li>")
	} else {
		atEsc(t, body, `<li aria-current="page">`, "Other platforms", "</li>")
	}
}

// platformFileAndAddress posts the source form with both a file and a feed address.
func platformFileAndAddress(g *rig) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("feed_url", "https://notes.example.test/feed.xml")
	part, _ := mw.CreateFormFile("export", "notes.xml")
	_, _ = part.Write([]byte(platformFeedFile))
	_ = mw.Close()
	req := httptest.NewRequest("POST", g.a.adminPath+platformUploadPath, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

func platformBadge(kind, english string) string {
	return `<span class="hm-badge hm-badge--` + kind + `"><span class="hm-badge__dot" aria-hidden="true"></span>` + escaped(english) + `</span>`
}

func TestPlatformImportFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	sub, feed := platformimport.SourceSubstack, platformimport.SourceFeed

	t.Run("source", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		body := g.do("GET", g.a.adminPath+platformUploadPath, "owner-token", nil, nil).Body.String()
		wantPlatformFrame(t, g, body, "Import from another platform", false)
		atEsc(t, body, `<p class="hm-muted">`, "Move your archive here and keep every old address working. Nothing is written until you have seen the scan report.", "</p>")
		atEsc(t, body, `id="export-card-title">`, "Your export", "</h2>")
		atEsc(t, body, `<label class="hm-field__label" for="export">`, "Export file", "</label>")
		atEsc(t, body, `<p class="hm-field__help" id="export-help">`, "Your export: an export zip, a JSON content export, or an RSS or Atom feed. Up to {mb} MB. Nothing is written until you have seen the scan report.",
			"</p>", i18n.A("mb", strconv.Itoa(platformimport.MaxFileBytes>>20)))
		atEsc(t, body, `<label class="hm-field__label" for="feed_url">`, "Feed address", "</label>")
		atEsc(t, body, `<p class="hm-field__help" id="feed_url-help">`, "Or the address of an RSS or Atom feed, instead of a file. Give a file or an address, not both. Up to {mb} MB; private network addresses are refused.",
			"</p>", i18n.A("mb", strconv.Itoa(platformimport.MaxFeedBytes>>20)))
		atEsc(t, body, `<span>`, "Scan the source", "</span>")
		atEsc(t, body, `/settings/import/csv">`, "Import a CSV file instead", "</a>")
		atEsc(t, body, `id="runs-title">`, "Earlier imports", "</h2>")
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Earlier imports", "</caption>")
		for _, col := range []string{"Source", "Started", "State"} {
			atEsc(t, body, `<th scope="col">`, col, "</th>")
		}
		atEsc(t, body, `<td data-label="`, "Started", `">`)
		atEsc(t, body, `<td data-label="`, "State", `">`)
		// A run is named by its source and file; a feed by its id, a product by its own name.
		label := func(source string, file string) string {
			return template.HTMLEscapeString(pl.T("admin.import.platform_run_label", i18n.A("source", source), i18n.A("file", file)))
		}
		wantRaw(t, body, `">`, label(pl.T("admin.import.platform_feed"), "notes.xml"), "</a>")
		wantRaw(t, body, `">`, label("Substack", "field-ledger.zip"), "</a>")
		wantRaw(t, body, `">`, label("Ghost", "export.json"), "</a>")
		if strings.Contains(body, P("Substack")) || strings.Contains(body, P("Ghost")) {
			t.Error("a product name went through the pack")
		}
		wantRaw(t, body, platformBadge("success", "Completed"))
		wantRaw(t, body, platformBadge("danger", "Failed"))
		for _, english := range []string{">Scan the source<", ">Your export<", ">Earlier imports<", ">Import steps<", ">Other platforms<", ">Feed address<", ">Started<", ">Completed<"} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %s", english)
			}
		}
	})

	t.Run("progress", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		body := g.do("GET", g.a.platformRunURL(sub, pfID(6)), "owner-token", nil, nil).Body.String()
		wantPlatformFrame(t, g, body, "Importing your posts", true)
		atEsc(t, body, `<p class="hm-muted">`, "This runs in the background: you can leave this page and come back to it from Import from another platform.", "</p>")
		phases := strconv.Itoa(len(importjob.PhasesFor(sub)))
		value := pl.T("admin.import.progress_value", i18n.A("value", "5"), i18n.A("max", phases), i18n.A("phase", pl.T("admin.import.platform_phase_content")))
		wantRaw(t, body, `<p class="hm-meter__head"><span>`, escaped("Import progress"), `</span><span class="hm-meter__value">`, template.HTMLEscapeString(value), `</span></p>`)
		atEsc(t, body, `<ol class="hm-tracker" aria-label="`, "Import steps", `"`)
		tip := func(state, phase string) string {
			return template.HTMLEscapeString(pl.T("admin.import."+state, i18n.A("phase", pl.T("admin.import."+phase))))
		}
		wantRaw(t, body, `data-tooltip="`, tip("phase_done", "platform_phase_inspect"), `"`)
		wantRaw(t, body, `data-tooltip="`, tip("phase_done", "platform_phase_media"), `"`)
		wantRaw(t, body, `data-tooltip="`, tip("phase_in_progress", "platform_phase_content"), `"`)
		wantRaw(t, body, `data-tooltip="`, tip("phase_waiting", "platform_url_check"), `"`)
		atEsc(t, body, `<summary>`, "Activity", "</summary>")
		atEsc(t, body, `<span class="hm-muted hm-card__foot-note">`, "Stopping keeps what was already imported; you can resume later.", "</span>")
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Stop the import", "</span>")
		for _, english := range []string{">Stop the import<", ">Activity<", ">Importing your posts<", ">Import progress<"} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %s", english)
			}
		}

		// A phase the list does not know keeps an empty name, and a run that has not begun reads Starting.
		g2, f2 := pseudoPlatformRig(t)
		f2.runs[pfID(6)].Phase, f2.runs[pfID(6)].PhaseIndex = "unheard-of", 0
		body = g2.do("GET", g2.a.platformRunURL(sub, pfID(6)), "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<span class="hm-meter__value">`, template.HTMLEscapeString(pl.T("admin.import.progress_value", i18n.A("value", "0"), i18n.A("max", phases), i18n.A("phase", pl.T("admin.import.phase_starting")))), `</span>`)
	})

	t.Run("scanning", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		body := g.do("GET", g.a.platformRunURL(feed, pfID(5)), "owner-token", nil, nil).Body.String()
		wantPlatformFrame(t, g, body, "Scanning the file", true)
		atEsc(t, body, `<p class="hm-callout__title">`, "Reading the file", "</p>")
		wantRaw(t, body, `<div class="hm-callout__body">`, template.HTMLEscapeString(pl.T("admin.import.platform_scan_now", i18n.A("phase", pl.T("admin.import.platform_phase_inspect")))), `</div>`)
		if strings.Contains(body, ">Reading the file<") || strings.Contains(body, ">Scanning the file<") {
			t.Error("English left under the pack")
		}
	})

	t.Run("report", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		body := g.do("GET", g.a.platformRunURL(sub, pfID(7)), "owner-token", nil, nil).Body.String()
		wantPlatformFrame(t, g, body, "Import report", true)
		wantRaw(t, body, `<p class="hm-muted">`, template.HTMLEscapeString(pl.T("admin.import.platform_your_export", i18n.A("file", "roast-ledger-export.zip"))), `</p>`)
		wantRaw(t, body, platformBadge("success", "Completed"))
		for _, stat := range []string{"Created", "Updated", "Failed", "Redirects"} {
			atEsc(t, body, `<dt class="hm-statcard__label">`, stat, "</dt>")
		}
		for id, title := range map[string]string{"errors": "Items that failed", "images": "Images that could not be copied", "warnings": "Warnings",
			"audit": "URL check", "redirects": "Redirects created", "summary": "All counts"} {
			atEsc(t, body, `id="`+id+`-title">`, title, "</h2>")
		}
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Items that failed to import, with the reason", "</caption>")
		for _, col := range []string{"Item", "Kind", "What went wrong"} {
			atEsc(t, body, `<th scope="col">`, col, "</th>")
		}
		atEsc(t, body, `<td data-label="`, "Kind", `">post</td>`)
		atEsc(t, body, `<td data-label="`, "What went wrong", `">slug is taken</td>`)
		atEsc(t, body, `<p class="hm-muted">`, "The original address stays in the text of these posts.", "</p>")
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Images that could not be copied, with the reason", "</caption>")
		atEsc(t, body, `<th scope="col">`, "Original address", "</th>")
		wantRaw(t, body, `<p class="hm-muted">`, escapedPlural(pl, "admin.import.audit_checked", 205), "</p>")
		atEsc(t, body, `<figure class="hm-catbar" aria-label="`, "Old addresses by result", `"`)
		for label, n := range map[string]string{"Answer directly": "100", "One redirect": "104", "Do not resolve": "1"} {
			atEsc(t, body, `aria-hidden="true"></span>`, label, ` <span class="hm-catbar__value">`+n+`</span>`)
		}
		atEsc(t, body, `aria-label="`, "Addresses that do not resolve", `"`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Old addresses that do not resolve on this site", "</caption>")
		for _, col := range []string{"Old address", "Problem", "Why", "From", "Redirect"} {
			atEsc(t, body, `<th scope="col">`, col, "</th>")
		}
		atEsc(t, body, `<td data-label="`, "Problem", `">answers 404</td>`)
		atEsc(t, body, `<h3>`, "Old addresses that could not be redirected", "</h3>")
		atEsc(t, body, `<td data-label="`, "Why", `">a live page answers at /about</td>`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Redirects this import created or confirmed", "</caption>")
		atEsc(t, body, `<td data-label="`, "Redirect", `">`+template.HTMLEscapeString(pl.T("admin.import.redirect_note", i18n.A("code", "301"), i18n.A("to", "/2024/first-roast")))+`</td>`)
		atEsc(t, body, `<a href="`+g.a.adminPath+`/settings/redirects">`, "Manage all redirects", "</a>")
		for en, n := range map[string]string{"Posts and pages created": "213", "Posts and pages updated": "0", "Posts and pages that failed": "1", "Posts and pages skipped": "0",
			"People": "0", "Tags": "27", "Images copied": "1338", "Images reused": "1", "Images that failed": "1", "Redirects": "205", "Redirects removed": "0"} {
			atEsc(t, body, `<dt>`, en, `</dt><dd>`+n+`</dd>`)
		}
		for _, btn := range []string{"Open the site", "Download report", "Import another file"} {
			atEsc(t, body, `<span>`, btn, "</span></a>")
		}
		for _, english := range []string{">All counts<", ">Download report<", ">Items that failed<", ">Redirects created<", ">Import report<", ">Open the site<", ">Warnings<", ">Original address<"} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %s", english)
			}
		}
		if strings.Contains(body, P("Members note")) {
			t.Error("a warning from the engine went through the pack")
		}
	})

	t.Run("report with audio, hidden authors and long lists", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		res := f.runs[pfID(7)].PlatformResult
		res.AudioCopied = 2
		res.Errors, res.MediaFailed, res.AudioLinked, res.Audit.Failures = nil, nil, nil, nil
		for i := 0; i < listCap+3; i++ {
			res.Errors = append(res.Errors, wpimport.ItemError{Kind: "post", ID: strconv.Itoa(i), Err: "slug is taken"})
			res.MediaFailed = append(res.MediaFailed, platformimport.FailedImage{URL: fmt.Sprintf("https://cdn.example.test/i%d.png", i), Err: "HTTP 404"})
			res.AudioLinked = append(res.AudioLinked, platformimport.FailedImage{URL: fmt.Sprintf("https://cdn.example.test/a%d.mp3", i), Err: "HTTP 404"})
			res.Audit.Failures = append(res.Audit.Failures, wpimport.AuditFailure{URL: fmt.Sprintf("/p/x%d", i), Status: 404, Reason: "answers 404"})
		}
		res.Audit.Hidden = []wpimport.AuditFailure{{URL: "/author/mara", Reason: "kept 404"}}
		body := g.do("GET", g.a.platformRunURL(sub, pfID(7)), "owner-token", nil, nil).Body.String()
		more := `<p class="hm-muted">` + escapedPlural(pl, "admin.import.more_rows", 3) + `</p>`
		if got := strings.Count(body, more); got != 4 {
			t.Errorf("%q appears %d times, want 4 (failed items, images, audio, addresses)", more, got)
		}
		atEsc(t, body, `id="audio-title">`, "Audio kept at its address", "</h2>")
		atEsc(t, body, `<p class="hm-muted">`, "The original address stays on the entries that use these files.", "</p>")
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Audio files kept at their address, with the reason", "</caption>")
		atEsc(t, body, `<th scope="col">`, "Why", "</th></tr></thead>\n<tbody><tr><th scope=\"row\" class=\"hm-table__rowhead\">https://cdn.example.test/a0.mp3")
		atEsc(t, body, `<dt>`, "Audio files copied", `</dt><dd>2</dd>`)
		atEsc(t, body, `<dt>`, "Audio files kept at their address", fmt.Sprintf("</dt><dd>%d</dd>", listCap+3))
		atEsc(t, body, `<h3>`, "Author pages hidden until the person is public", "</h3>")
		wantRaw(t, body, `<p class="hm-muted">`, escaped("These old author addresses answer"), ` "`, escaped("not found"), `" `,
			escaped("on purpose. Make the person public under People, then run the import again to redirect them."), `</p>`)
		if strings.Contains(body, ">Audio kept at its address<") || strings.Contains(body, ">Author pages hidden until the person is public<") {
			t.Error("English left under the pack")
		}
	})

	t.Run("report where the check did not run", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		f.runs[pfID(7)].PlatformResult.Audit = nil
		body := g.do("GET", g.a.platformRunURL(sub, pfID(7)), "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<p class="hm-muted">`, "The check did not run.", "</p>")
		// A run that stopped before the end says so.
		body = g.do("GET", g.a.platformRunURL(platformimport.SourceGhost, pfID(8)), "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<p class="hm-muted">`, "The check did not run: the import did not finish.", "</p>")
		if strings.Contains(body, "The check did not run") {
			t.Error("English left under the pack")
		}
	})

	t.Run("report of a stopped run offers to resume", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		f.runs[pfID(8)].Status = importjob.StatusInterrupted
		body := g.do("GET", g.a.platformRunURL(platformimport.SourceGhost, pfID(8)), "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<p class="hm-callout__title">`, "Import interrupted", "</p>")
		atEsc(t, body, `<div class="hm-callout__body">`, "The server restarted while this import was running. What was imported stays; resuming skips finished work.", "</div>")
		atEsc(t, body, `for="export">`, "Export file", ` <span class="hm-field__req">`)
		atEsc(t, body, `<p class="hm-field__help" id="export-help">`, "The uploaded file is no longer on the server. Upload the same file again.", "</p>")
		atEsc(t, body, `<span>`, "Start over", "</span>")
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Resume the import", "</span>")
		// A run with no scan starts again from the file.
		body = g.do("GET", g.a.platformRunURL(feed, pfID(2)), "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Scan again", "</span>")
		if strings.Contains(body, ">Scan again<") || strings.Contains(body, ">Start over<") {
			t.Error("English left under the pack")
		}
	})
}

func TestPlatformImportRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	sub, ghost := platformimport.SourceSubstack, platformimport.SourceGhost

	// refused asserts the 422 source form: label and msg are the texts as the page prints them.
	refused := func(t *testing.T, rec *httptest.ResponseRecorder, id, label, msg string) {
		t.Helper()
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status %d, want 422", rec.Code)
		}
		body := rec.Body.String()
		wantRaw(t, body, `<a href="#`+id+`">`, template.HTMLEscapeString(label+": "+msg), "</a>")
		wantRaw(t, body, `<p class="hm-field__error" id="`+id+`-error">`, template.HTMLEscapeString(msg), "</p>")
	}
	t.Run("source form", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		up := g.a.adminPath + platformUploadPath
		unknown := P("This file is not a content export we can read. Upload the export zip, the JSON content export, or an RSS or Atom feed.")
		// The export file field: the label is the pack's, the message is the pack's.
		refused(t, platformUpload(g, up, "owner-token", "export", "", nil), "export", P("Export file"), P("Choose the export file or enter a feed address."))
		refused(t, platformUpload(g, up, "owner-token", "export", "notes.txt", []byte("hello")), "export", P("Export file"),
			unknown)
		refused(t, platformUpload(g, up, "owner-token", "export", "notes.txt", []byte(platformFeedFile)), "export", P("Export file"),
			unknown)
		// The engine's own text about a member list is data: it stays as it is.
		rec := platformUpload(g, up, "owner-token", "export", "subscribers.csv", []byte(platformMembers))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), template.HTMLEscapeString(platformimport.MemberFileMessage(false))) {
			t.Errorf("member file: %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), `<a href="#export">`, escaped("Export file"), ": ", template.HTMLEscapeString(platformimport.MemberFileMessage(false)), "</a>")
		if len(f.began) != 0 {
			t.Errorf("a refusal began a run: %+v", f.began)
		}

		g.a.feedFetch = func(_ context.Context, addr string) (string, error) {
			switch {
			case strings.Contains(addr, "private"):
				return "", safefetch.ErrBlocked
			case strings.Contains(addr, "big"):
				return "", platformimport.ErrTooLarge
			case strings.Contains(addr, "gone"):
				return "", errors.New("fetch feed: 404")
			}
			p := filepath.Join(t.TempDir(), "page.txt")
			return p, os.WriteFile(p, []byte("not a feed"), 0o600)
		}
		label := P("Feed address")
		for addr, msg := range map[string]string{
			"ftp://x.example.test/f":          pl.T("admin.import.platform_feed_scheme"),
			"x.example.test/f":                pl.T("admin.import.platform_feed_scheme"),
			"https://x.example.test/gone":     pl.T("admin.import.platform_feed_fetch_fail"),
			"https://x.example.test/private":  pl.T("admin.import.platform_feed_private"),
			"https://x.example.test/big":      pl.T("admin.import.platform_feed_too_large", i18n.A("mb", strconv.Itoa(platformimport.MaxFeedBytes>>20))),
			"https://x.example.test/notafeed": pl.T("admin.import.platform_feed_not_feed"),
		} {
			rec := platformFeedAddress(g, addr)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("%s: %d", addr, rec.Code)
			}
			body := rec.Body.String()
			wantRaw(t, body, `<a href="#feed_url">`, template.HTMLEscapeString(label+": "+msg), "</a>")
			wantRaw(t, body, `<p class="hm-field__error" id="feed_url-error">`, template.HTMLEscapeString(msg), "</p>")
		}
		if len(f.began) != 0 {
			t.Errorf("a refused address began a run: %+v", f.began)
		}
	})

	t.Run("both a file and an address", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		rec := platformFileAndAddress(g)
		refused(t, rec, "feed_url", P("Feed address"), P("Give a file or a feed address, not both."))
	})

	t.Run("begin fails", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		g.a.feedFetch = func(context.Context, string) (string, error) {
			p := filepath.Join(t.TempDir(), "notes.xml")
			return p, os.WriteFile(p, []byte(platformFeedFile), 0o600)
		}
		f.err = &importjob.ValidationError{Message: "the engine says no"}
		rec := platformFeedAddress(g, "https://x.example.test/ok")
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `id="export-error">the engine says no</p>`) {
			t.Errorf("validation message: %d", rec.Code)
		}
		f.err = errors.New("boom")
		rec = platformFeedAddress(g, "https://x.example.test/ok")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be started.")
	})

	t.Run("not found and failures", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		base := g.a.adminPath + "/settings/import/"
		for _, c := range []struct{ path, message string }{
			{base + "nosuch", "There is no import from that source."},
			{base + sub + "/" + pfID(50).String(), "There is no import with that address."},
			{base + sub + "/not-an-id", "There is no import with that address."},
		} {
			rec := g.do("GET", c.path, "owner-token", nil, nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: %d", c.path, rec.Code)
			}
			wantErrorPage(t, rec.Body.String(), "Import not found", c.message)
			atEsc(t, rec.Body.String(), `<span>`, "Back to the import", "</span>")
			if strings.Contains(rec.Body.String(), ">Import not found<") || strings.Contains(rec.Body.String(), ">Back to the import<") {
				t.Errorf("%s: English left under the pack", c.path)
			}
		}
		faults := &platformFaults{fakeImport: f, getErr: errors.New("db down")}
		g.a.deps.Import = faults
		rec := g.do("GET", g.a.platformRunURL(sub, pfID(7)), "owner-token", nil, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("load: %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be loaded.")
		faults.getErr, faults.cancelErr = nil, errors.New("boom")
		rec = g.do("POST", g.a.platformRunURL(sub, pfID(6))+"/cancel", "owner-token", url.Values{}, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("cancel: %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be changed.")
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		faults := &platformFaults{fakeImport: f}
		g.a.deps.Import = faults
		cancel := g.a.platformRunURL(sub, pfID(6)) + "/cancel"
		for _, c := range []struct {
			err  error
			want string
		}{
			{nil, pl.T("admin.import.cancel_stopping")},
			{importjob.ErrState, pl.T("admin.import.action_moved_on")},
			{importjob.ErrImportRunning, pl.T("admin.import.action_other_running")},
			{&importjob.ValidationError{Message: "the engine says no"}, "the engine says no"},
		} {
			faults.cancelErr = c.err
			rec := g.do("POST", cancel, "owner-token", url.Values{}, nil)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("%v: %d", c.err, rec.Code)
			}
			if got := flashOfRedirect(t, g.a, rec); got != c.want {
				t.Errorf("%v: flash %q, want %q", c.err, got, c.want)
			}
		}
	})

	t.Run("resume", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		resume := g.a.platformRunURL(ghost, pfID(8)) + "/resume"
		refusedResume := func(rec *httptest.ResponseRecorder, msg string) {
			t.Helper()
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status %d", rec.Code)
			}
			atEsc(t, rec.Body.String(), `<p class="hm-field__error" id="export-error">`, msg, "</p>")
		}
		refusedResume(platformUpload(g, resume, "owner-token", "export", "", nil), "Upload the same export file again.")
		refusedResume(platformUpload(g, resume, "owner-token", "export", "notes.xml", []byte(platformFeedFile)),
			"This is not the same kind of file as the first upload. Upload the same export again.")
		rec := platformUpload(g, resume, "owner-token", "export", "subscribers.csv", []byte(platformMembers))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), template.HTMLEscapeString(platformimport.MemberFileMessage(false))) {
			t.Errorf("member file: %d", rec.Code)
		}
		if len(f.resumed) != 0 {
			t.Errorf("a refusal resumed the run: %+v", f.resumed)
		}
	})
}

func TestPlatformImportBodyLimitFollowsSiteLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	g, _ := pseudoPlatformRig(t)
	refuse := func(path string, size int64, cookie bool) string {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader("x"))
		req.ContentLength = size
		if cookie {
			req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
			g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
		}
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	file := pl.T("admin.import.platform_too_large_mb", i18n.A("mb", strconv.Itoa(platformimport.MaxFileBytes>>20)))
	form := pl.T("admin.import.form_too_large_short")
	run := g.a.platformRunURL(platformimport.SourceGhost, pfID(8))
	for _, cookie := range []bool{true, false} {
		if got := refuse(g.a.adminPath+platformUploadPath, platformBodyLimit+1, cookie); !strings.Contains(got, file) {
			t.Errorf("upload refusal (signed in %v) %q, want %q", cookie, got, file)
		}
		if got := refuse(run+"/resume", platformBodyLimit+1, cookie); !strings.Contains(got, file) {
			t.Errorf("resume refusal (signed in %v) %q, want %q", cookie, got, file)
		}
		for _, tail := range []string{"/start", "/cancel"} {
			if got := refuse(run+tail, platformFormLimit+1, cookie); !strings.Contains(got, form) {
				t.Errorf("%s refusal (signed in %v) %q, want %q", tail, cookie, got, form)
			}
		}
	}
}
