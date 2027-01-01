package admin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/wpimport"
)

func TestImportProgressFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	g, f, ids := pseudoImportRig(t)
	page := func(id string) string {
		return g.do("GET", importSourcePath+"/"+id, "owner-token", nil, nil).Body.String()
	}
	current := func(n, label string) string {
		return `aria-current="step"><span class="hm-steps__num" aria-hidden="true">` + n + `</span><span class="hm-steps__label">` + escaped(label)
	}
	// value is the progress line of a run, built from the pack.
	value := func(run *importjob.Run, phase string) string {
		return esc(pl.T("admin.import.progress_value", i18n.A("value", strconv.Itoa(run.PhaseIndex)),
			i18n.A("max", strconv.Itoa(len(importjob.Phases))), i18n.A("phase", phase)))
	}

	t.Run("running", func(t *testing.T) {
		run := f.runs[ids["running"]]
		body := page(ids["running"].String())
		atEsc(t, body, "<title>", "Importing your site", " · Hatamoto</title>")
		atEsc(t, body, "<h1>", "Importing your site", "</h1>")
		atEsc(t, body, `<p class="hm-muted">`, "This runs in the background: you can leave this page and come back to it from Import from WordPress.", "</p>")
		atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import progress", `"`)
		if !strings.Contains(body, current("4", "Run")) {
			t.Error("Run is not the current step in the pack")
		}
		phase := pl.T(phaseLabels[run.Phase])
		v := value(run, phase)
		if !strings.Contains(body, `<span>`+escaped("Import progress")+`</span><span class="hm-meter__value">`+v+`</span>`) {
			t.Errorf("progress bar label and value are not the pack's (%s)", v)
		}
		if !strings.Contains(body, `aria-valuetext="`+v+`"`) || !strings.Contains(body, `aria-label="`+escaped("Import progress")+`"><p class="hm-meter__head">`) {
			t.Error("progress bar aria attributes are not the pack's")
		}
		atEsc(t, body, `<ol class="hm-tracker" aria-label="`, "Import steps", `"`)
		tip := func(id, ph string) string {
			return `aria-label="` + esc(pl.T(id, i18n.A("phase", pl.T(phaseLabels[ph])))) + `" data-tooltip=`
		}
		for _, want := range []string{
			tip("admin.import.phase_done", importjob.Phases[0]),
			tip("admin.import.phase_in_progress", importjob.Phases[run.PhaseIndex-1]),
			tip("admin.import.phase_waiting", importjob.Phases[len(importjob.Phases)-1]),
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing tracker tip %s", want)
			}
		}
		atEsc(t, body, "<summary>", "Activity", "</summary>")
		atEsc(t, body, `hm-card__foot-note">`, "Stopping keeps what was already imported; you can resume later.", "</span>")
		atEsc(t, body, `<span>`, "Stop the import", "</span></a>")
		for _, english := range []string{"<h1>Importing your site</h1>", "<summary>Activity</summary>", "<span>Stop the import</span>", "you can resume later.</span>"} {
			if strings.Contains(body, english) {
				t.Errorf("English %q is left under the pack", english)
			}
		}
	})

	t.Run("starting", func(t *testing.T) {
		id := addRun(f, f.runs[ids["running"]], 0x81, func(r *importjob.Run) { r.Phase = "" })
		body := page(id.String())
		if v := value(f.runs[id], pl.T("admin.import.phase_starting")); !strings.Contains(body, `aria-valuetext="`+v+`"`) {
			t.Errorf("unknown phase does not show the pack Starting: %s", v)
		}
	})

	t.Run("scanning", func(t *testing.T) {
		body := page(ids["scanning"].String())
		atEsc(t, body, "<title>", "Scanning the old site", " · Hatamoto</title>")
		atEsc(t, body, "<h1>", "Scanning the old site", "</h1>")
		atEsc(t, body, `hm-callout__title">`, "Reading the source", "</p>")
		now := esc(pl.T("admin.import.scan_now", i18n.A("phase", pl.T("admin.import.phase_read"))))
		if !strings.Contains(body, `hm-callout__body">`+now+`</div>`) {
			t.Errorf("scan callout body is not the pack's: %s", now)
		}
		if !strings.Contains(body, current("2", "Scan report")) {
			t.Error("Scan report is not the current step in the pack")
		}
		if strings.Contains(body, "Now: ") || strings.Contains(body, "<h1>Scanning the old site</h1>") {
			t.Error("English left on the scanning page")
		}
	})

	t.Run("retry", func(t *testing.T) {
		id := addRun(f, f.runs[ids["done"]], 0x82, func(r *importjob.Run) { r.Status, r.Phase = importjob.StatusRunning, importjob.PhaseRetryMedia })
		body := page(id.String())
		atEsc(t, body, "<title>", "Retrying failed media", " · Hatamoto</title>")
		atEsc(t, body, "<h1>", "Retrying failed media", "</h1>")
		atEsc(t, body, `hm-callout__title">`, "Retrying failed media", "</p>")
		atEsc(t, body, `hm-callout__body">`, "Only the media files that failed are fetched again. Imported pages are left as they are.", "</div>")
		atEsc(t, body, `hm-card__foot-note">`, "Stopping keeps the files already fetched; the others stay listed and you can retry them later.", "</span>")
		atEsc(t, body, `<span>`, "Stop retrying", "</span></a>")
		if !strings.Contains(body, current("5", "Report")) {
			t.Error("Report is not the current step in the pack")
		}
		for _, english := range []string{"<h1>Retrying failed media</h1>", "<span>Stop retrying</span>", "Only the media files"} {
			if strings.Contains(body, english) {
				t.Errorf("English %q is left under the pack", english)
			}
		}
	})
}

func TestImportActionRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	resume := func(t *testing.T, err error) *httptest.ResponseRecorder {
		t.Helper()
		g, f, ids := pseudoImportRig(t)
		f.err = err
		return g.do("POST", importSourcePath+"/"+ids["done"].String()+"/resume", "owner-token", url.Values{"action": {"retry-media"}}, nil)
	}
	for name, c := range map[string]struct {
		err  error
		flas string
	}{
		"state":   {importjob.ErrState, "That import has already moved on. This is where it is now."},
		"busy":    {importjob.ErrBusy, "That import has already moved on. This is where it is now."},
		"running": {importjob.ErrImportRunning, "Another import is running. Wait for it to finish, then try again."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := resume(t, c.err)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status %d", rec.Code)
			}
			if got := flashText(t, rec); got != P(c.flas) {
				t.Errorf("flash %q, want %q", got, P(c.flas))
			}
		})
	}
	t.Run("validation message is data", func(t *testing.T) {
		t.Parallel()
		rec := resume(t, &importjob.ValidationError{Message: "No media files failed in this import."})
		if got := flashText(t, rec); got != "No media files failed in this import." {
			t.Errorf("flash %q", got)
		}
	})
	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		rec := resume(t, importjob.ErrNotFound)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		wantErrorPage(t, body, "Import not found", "There is no import with that address.")
		atEsc(t, body, `<span>`, "Back to the import", "</span>")
	})
	t.Run("other error", func(t *testing.T) {
		t.Parallel()
		rec := resume(t, errors.New("boom"))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be changed.")
	})
}

func TestImportBodyLimitFollowsSiteLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	g, _, ids := pseudoImportRig(t)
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
	wxr := pl.T("admin.import.wxr_too_large", i18n.A("mb", strconv.Itoa(importjob.MaxWXRBytes>>20)))
	if got := refuse(importSourcePath, importBodyLimit+1, true); !strings.Contains(got, wxr) {
		t.Errorf("WXR refusal %q, want %q", got, wxr)
	}
	if got := refuse(importSourcePath, importBodyLimit+1, false); !strings.Contains(got, wxr) {
		t.Errorf("WXR refusal before sign-in %q, want %q", got, wxr)
	}
	form := pl.T("admin.import.form_too_large", i18n.A("seo", strconv.Itoa(wpimport.MaxSEOFileBytes>>20)),
		i18n.A("redirects", strconv.Itoa(wpimport.MaxRedirectsFileBytes>>20)), i18n.A("forms", strconv.Itoa(wpimport.MaxFormFileBytes>>20)))
	for _, tail := range []string{"/start", "/look", "/cancel"} {
		if got := refuse(importSourcePath+"/"+ids["failed"].String()+tail, importFormLimit+1, true); !strings.Contains(got, form) {
			t.Errorf("%s refusal %q, want %q", tail, got, form)
		}
	}
	// The CSV and platform texts stay English until their own steps.
	if got := refuse("/admin/settings/import/csv/x/map", csvFormLimit+1, true); !strings.Contains(got, "That form is too large.") {
		t.Errorf("CSV form refusal %q", got)
	}
	if got := refuse("/admin/settings/import/"+platformimport.SourceGhost+"/x/start", platformFormLimit+1, true); !strings.Contains(got, "That form is too large.") {
		t.Errorf("platform form refusal %q", got)
	}
}
