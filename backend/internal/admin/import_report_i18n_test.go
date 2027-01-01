package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/wpimport"
)

// reportRun is the completed run of the fixtures with edit applied to a copy of
// its result; the copy is registered as run number n.
func reportRun(f *fakeImport, ids map[string]uuid.UUID, from string, n byte, edit func(*importjob.Run, *wpimport.Result)) string {
	return addRun(f, f.runs[ids[from]], n, func(r *importjob.Run) {
		res := *r.Result
		r.Result = &res
		edit(r, &res)
	}).String()
}

func TestImportReportFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	g, f, ids := pseudoImportRig(t)
	page := func(id string) string {
		return g.do("GET", importSourcePath+"/"+id, "owner-token", nil, nil).Body.String()
	}
	// muted is a paragraph of the pack's text in the muted style.
	muted := func(body, english string, args ...i18n.Arg) {
		t.Helper()
		atEsc(t, body, `<p class="hm-muted">`, english, `</p>`, args...)
	}
	noEnglish := func(body string, english ...string) {
		t.Helper()
		for _, e := range english {
			if strings.Contains(body, e) {
				t.Errorf("English %q is left under the pack", e)
			}
		}
	}
	callout := func(body, title string) {
		t.Helper()
		atEsc(t, body, `hm-callout__title">`, title, `</p><div class="hm-callout__body">`)
	}
	th := func(body string, heads ...string) {
		t.Helper()
		for _, h := range heads {
			atEsc(t, body, `<th scope="col">`, h, `</th>`)
		}
	}
	label := func(body string, labels ...string) {
		t.Helper()
		for _, l := range labels {
			atEsc(t, body, `data-label="`, l, `"`)
		}
	}
	cardTitle := func(body, id, english string) {
		t.Helper()
		atEsc(t, body, `<h2 class="hm-card__title" id="`+id+`-title">`, english, `</h2>`)
	}

	t.Run("completed", func(t *testing.T) {
		body := page(ids["done"].String())
		atEsc(t, body, "<title>", "Import report", " · Hatamoto</title>")
		atEsc(t, body, "<h1>", "Import report", "</h1>")
		atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import progress", `"`)
		atEsc(t, body, `aria-current="step"><span class="hm-steps__num" aria-hidden="true">5</span><span class="hm-steps__label">`, "Report", `</span>`)
		atEsc(t, body, `hm-badge__dot" aria-hidden="true"></span>`, "Completed", `</span> <span class="hm-muted">`)
		atEsc(t, body, `<span class="hm-muted">`, "Target site was empty when the import began.", `</span></p>`)
		for _, s := range []string{"Created", "Updated", "Failed", "Redirects"} {
			atEsc(t, body, `<dt class="hm-statcard__label">`, s, `</dt>`)
		}
		cardTitle(body, "errors", "Items that failed")
		atEsc(t, body, `role="region" aria-label="`, "Items that failed", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Items that failed to import, with the reason", `</caption>`)
		th(body, "Item", "Kind", "What went wrong")
		label(body, "Kind", "What went wrong")
		if !strings.Contains(body, "<p>"+esc(pl.T("admin.import.media_line", i18n.A("imported", "30"), i18n.A("failed", "1")))+"</p>") {
			t.Error("media line is not the pack's")
		}
		muted(body, "Fetches only the media files that failed, for example after you raised the limit in Settings {sep} Media. Imported pages are left as they are; a re-sync links them to the files.", i18n.A("sep", ">"))
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--secondary"><span>`, "Retry failed media", `</span></button>`)
		cardTitle(body, "warnings", "Warnings")
		cardTitle(body, "audit", "URL audit")
		if !strings.Contains(body, `<p class="hm-muted">`+esc(pl.Plural("admin.import.audit_checked", 40))+`</p>`) {
			t.Error("audit count is not the pack's")
		}
		atEsc(t, body, `<figure class="hm-catbar" aria-label="`, "Old addresses by result", `">`)
		for _, s := range []string{"Answer directly", "One redirect", "Do not resolve"} {
			atEsc(t, body, `aria-hidden="true"></span>`, s, ` <span class="hm-catbar__value">`)
		}
		atEsc(t, body, `role="region" aria-label="`, "Addresses that do not resolve", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Old addresses that do not resolve on this site", `</caption>`)
		th(body, "Old address", "Problem")
		label(body, "Problem", "Why", "Redirect")
		atEsc(t, body, `<h3>`, "Old addresses that could not be redirected", `</h3>`)
		atEsc(t, body, `role="region" aria-label="`, "Old addresses that could not be redirected", `" tabindex="0">`)
		th(body, "Why", "From", "Redirect")
		cardTitle(body, "redirects", "Redirects created")
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Redirects this import created or confirmed", `</caption>`)
		if !strings.Contains(body, `data-label="`+escaped("Redirect")+`">`+esc(pl.T("admin.import.redirect_note", i18n.A("code", "301"), i18n.A("to", "/blog/hello")))+`</td>`) {
			t.Error("redirect note is not the pack's")
		}
		atEsc(t, body, `<a href="/admin/settings/redirects">`, "Manage all redirects", `</a>`)
		atEsc(t, body, `<span>`, "Open the site", `</span></a>`)
		atEsc(t, body, `<span>`, "Re-sync from the old site", `</span></a>`)
		atEsc(t, body, `<span>`, "Pick your look", `</span></a>`)
		muted(body, "A re-sync updates what was imported and never duplicates it. Content you edited here since the import is overwritten unless you choose to keep it. Re-sync only before the cut-over.")
		noEnglish(body, "<h1>Import report</h1>", `<dt class="hm-statcard__label">Created</dt>`, "<span>Retry failed media</span>", `<th scope="col">Item</th>`,
			`<h2 class="hm-card__title" id="errors-title">Items that failed</h2>`, "<span>Open the site</span>", "URL audit</h2>", "Redirects created</h2>", "Manage all redirects")
	})

	t.Run("more rows", func(t *testing.T) {
		id := reportRun(f, ids, "done", 0x50, func(_ *importjob.Run, res *wpimport.Result) {
			for i := 0; i < listCap+5; i++ {
				res.Errors = append(res.Errors, wpimport.ItemError{Kind: "media", ID: strconv.Itoa(i), Err: "HTTP 404"})
			}
		})
		muted(page(id), "And {n} more.", i18n.A("n", "6"))
	})

	t.Run("failed and interrupted", func(t *testing.T) {
		body := page(ids["interrupted"].String())
		atEsc(t, body, "<h1>", "Import report", "</h1>")
		atEsc(t, body, `hm-badge__dot" aria-hidden="true"></span>`, "Interrupted", `</span>`)
		callout(body, "Import interrupted")
		atEsc(t, body, `hm-callout__body">`, "The server restarted while this import was running. What was imported stays; resuming skips finished work.", `</div>`)
		atEsc(t, body, `<a class="hm-btn hm-btn--ghost" href="`+importSourcePath+`"><span>`, "Start over", `</span></a>`)
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Resume the import", `</span></button>`)
		noEnglish(body, "<span>Start over</span>", "<span>Resume the import</span>", "Import interrupted</p>")

		field := func(kind, id, labelText, help string) {
			t.Helper()
			n := byte(0x60)
			if kind == importjob.KindREST {
				n++
			}
			run := addRun(f, f.runs[ids["failed"]], n, func(r *importjob.Run) { r.Kind, r.NeedsCredentials = kind, true })
			body := page(run.String())
			atEsc(t, body, `for="`+id+`">`, labelText, ` <span class="hm-field__req"><span class="hm-visually-hidden">(</span>`+escaped("Required")+`<span class="hm-visually-hidden">)</span></span></label>`)
			atEsc(t, body, `<p class="hm-field__help" id="`+id+`-help">`, help, `</p>`)
			noEnglish(body, ">Required<")
		}
		field(importjob.KindWXR, "wxr", "Export file (.xml)", "The uploaded file is no longer on the server. Upload the same file again.")
		field(importjob.KindREST, "password", "Application password", "The stored password is gone. Enter it again; it is not shown or kept beyond this import.")

		failed := page(ids["failed"].String())
		atEsc(t, failed, `hm-badge__dot" aria-hidden="true"></span>`, "Failed", `</span> <span class="hm-muted">`)
	})

	t.Run("incomplete", func(t *testing.T) {
		for _, n := range []int{1, 1234} {
			id := reportRun(f, ids, "done", byte(0x70+n%7), func(r *importjob.Run, res *wpimport.Result) {
				r.Incomplete = true
				for i := 0; i < n; i++ {
					res.Errors = append(res.Errors, wpimport.ItemError{Kind: "media", ID: strconv.Itoa(i), Err: "did not answer", Unreachable: true})
				}
			})
			body := page(id)
			callout(body, "This import is incomplete")
			lead := esc(pl.Plural("admin.import.no_answer", n, i18n.A("n", fmtNum(int64(n)))))
			want := `hm-callout__body">` + lead + ` <strong>` + escaped("Retry failed media") + `</strong> ` + escaped("below, and after that") +
				` <strong>` + escaped("Re-sync from the old site") + `</strong>, ` + escaped("which puts the files back into the pages. Keep the old site online until both are done.") + `</div>`
			if !strings.Contains(body, want) {
				t.Errorf("%d files: callout body is not the pack's (%s)", n, lead)
			}
			if n == 1234 && !strings.Contains(body, "1,234") {
				t.Error("the count lost its thousands separator")
			}
			noEnglish(body, "The old site stopped answering", "This import is incomplete</p>")
		}
	})

	t.Run("audit", func(t *testing.T) {
		id := reportRun(f, ids, "done", 0x80, func(_ *importjob.Run, res *wpimport.Result) {
			res.Audit = &wpimport.AuditResult{Checked: 1234, OK: 1000, Redirected: 200,
				Failures: []wpimport.AuditFailure{{URL: "/a", Status: 404, Reason: "answers 404"}},
				Hidden:   []wpimport.AuditFailure{{URL: "/author/x", Status: 404, Reason: "hidden"}},
				LeftOut:  []wpimport.AuditFailure{{URL: "/form/1", Status: 404, Reason: "left out"}}}
		})
		body := page(id)
		atEsc(t, body, `aria-hidden="true"></span>`, "Left out on purpose", ` <span class="hm-catbar__value">`)
		atEsc(t, body, `<h3>`, "Author pages hidden until the person is public", `</h3>`)
		want := `<p class="hm-muted">` + escaped("These old author addresses answer") + ` "` + escaped("not found") + `" ` +
			escaped("on purpose. Make the person public under People, then run the import again to redirect them.") + `</p>`
		if !strings.Contains(body, want) {
			t.Error("hidden author pages note is not the pack's")
		}
		atEsc(t, body, `<h3>`, "Addresses left out on purpose", `</h3>`)
		want = `<p class="hm-muted">` + escaped("The old sitemap listed these records of a form plugin. They are not pages, so the import leaves them out and they answer") +
			` "` + escaped("not found") + `".</p>`
		if !strings.Contains(body, want) {
			t.Error("left-out note is not the pack's")
		}
		noEnglish(body, "<h3>Addresses left out on purpose</h3>", "Author pages hidden", `"not found"`)

		for _, c := range map[string]struct {
			from, sentence string
			n              byte
		}{
			"completed": {"done", "The audit did not run.", 0x81},
			"failed":    {"failed", "The audit did not run: the import did not finish.", 0x82},
		} {
			id := reportRun(f, ids, c.from, c.n, func(_ *importjob.Run, res *wpimport.Result) { res.Audit = nil })
			body := page(id)
			muted(body, c.sentence)
			noEnglish(body, "The audit did not run")
		}
	})

	t.Run("edits and settings", func(t *testing.T) {
		id := reportRun(f, ids, "done", 0x90, func(_ *importjob.Run, res *wpimport.Result) {
			res.OverwrittenEdits = []string{`post "Opening hours" (12)`}
			res.KeptEdits = []string{`page "About" (9)`}
			res.KeptDeleted = []string{`page "Old" (3)`}
			res.KeptSettings = []wpimport.KeptSetting{{Name: "Tagline", Here: "A", WordPress: "B"}}
		})
		body := page(id)
		cardTitle(body, "edits", "Edits made here")
		for _, note := range []string{
			"These items were edited here after the last import and were overwritten by this run:",
			"These items were edited here after the last import and were left alone, so the changes made to them in WordPress are not here:",
		} {
			atEsc(t, body, `<p>`, note, `</p><ul>`)
		}
		atEsc(t, body, `<p>`, "These items and redirects were deleted here after an earlier import and were left out, so they stay deleted. Turn on {option} to create them again:", `</p><ul>`,
			i18n.A("option", i18ntest.Pseudo("Bring back items I deleted")))
		cardTitle(body, "kept-settings", "Settings changed here")
		atEsc(t, body, `<p>`, "These site settings were changed here after the last import, so this run left them as they are. To use the WordPress value, change the setting by hand.", `</p>`)
		atEsc(t, body, `role="region" aria-label="`, "Settings changed here", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Site settings this run left as they are, with the value here and in WordPress", `</caption>`)
		th(body, "Setting", "Here", "In WordPress")
		label(body, "Here", "In WordPress")
		noEnglish(body, "Edits made here</h2>", "Settings changed here</h2>", "were overwritten by this run")
	})

	t.Run("left and gone", func(t *testing.T) {
		id := reportRun(f, ids, "done", 0xa0, func(_ *importjob.Run, res *wpimport.Result) {
			res.WPContentLeftIn = []wpimport.LeftURL{{EntityID: fid(1), URL: "/u"}}
			res.GoneAtSource = []string{`page "Gone" (1)`}
		})
		body := page(id)
		cardTitle(body, "left", "wp-content addresses left in the text")
		atEsc(t, body, `<p>`, "These should not exist. Edit the pages that contain them.", `</p>`)
		atEsc(t, body, `/edit">`, "(untitled)", `</a>: <code>/u</code>`)
		cardTitle(body, "gone", "Not in WordPress any more")
		atEsc(t, body, `<p>`, "These came with an earlier import and were not in what this one read. The import never deletes, so they are still public here. Delete or unpublish the ones you removed in WordPress.", `</p>`)
		noEnglish(body, ">(untitled)<", "Not in WordPress any more</h2>")
	})

	t.Run("redirect sentences", func(t *testing.T) {
		dropRedirects := func(r *importjob.Run, res *wpimport.Result) {
			r.Redirects, res.Redirects, res.RedirectRules = nil, 0, nil
		}
		rules := page(reportRun(f, ids, "done", 0xb0, func(r *importjob.Run, res *wpimport.Result) {
			dropRedirects(r, res)
			res.RedirectRules = &wpimport.RedirectRulesResult{Added: 42}
		}))
		muted(rules, "No moved address needed one. The redirect rules this import added ({rules}) are listed under Redirects below.", i18n.A("rules", "42"))
		plain := page(reportRun(f, ids, "done", 0xb1, func(r *importjob.Run, res *wpimport.Result) {
			dropRedirects(r, res)
			res.Report = &wpimport.Report{PlainPermalinks: true}
		}))
		want := `<p class="hm-muted">` + escaped("No redirect rules: the old") + ` <code>?p=</code>, <code>?page_id=</code>, <code>?cat=</code> ` + escaped("and") +
			` <code>?tag=</code> ` + escaped("addresses forward to their new pages and archives by their WordPress id. The URL audit checks them.") + `</p>`
		if !strings.Contains(plain, want) {
			t.Error("plain permalinks sentence is not the pack's")
		}
		none := page(reportRun(f, ids, "done", 0xb2, func(r *importjob.Run, res *wpimport.Result) {
			dropRedirects(r, res)
		}))
		muted(none, "None were needed: the old addresses are served as they are.")
		noEnglish(rules+plain+none, "No moved address needed one", "No redirect rules", "None were needed")
	})

	t.Run("mode lines", func(t *testing.T) {
		existing := reportRun(f, ids, "done", 0xc0, func(_ *importjob.Run, res *wpimport.Result) { res.SiteMode = wpimport.ModeExisting })
		atEsc(t, page(existing), `<span class="hm-muted">`, "Target site was a site with content when the import began.", `</span></p>`)
		resync := reportRun(f, ids, "done", 0xc1, func(_ *importjob.Run, res *wpimport.Result) {
			rep := *res.Report
			rep.ImportedItems = 5
			res.Report, res.RunNumber = &rep, 2
		})
		atEsc(t, page(resync), `<span class="hm-muted">`, "This run updated what earlier imports brought from this WordPress site.", `</span></p>`)
	})
}

func TestImportStopAndResumeFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, f, ids := pseudoImportRig(t)
	retry := addRun(f, f.runs[ids["done"]], 0xd0, func(r *importjob.Run) { r.Status, r.Phase = importjob.StatusRunning, importjob.PhaseRetryMedia })
	runs := map[string]uuid.UUID{"import": ids["running"], "retry": retry}

	for name, c := range map[string]struct{ title, message, label, flash string }{
		"import": {"Stop the import?", "What was already imported stays, and you can resume it.", "Stop the import",
			"Stopping the import. What was already imported stays, and you can resume it."},
		"retry": {"Stop retrying?", "The files already fetched stay. The others stay listed and you can retry them later.", "Stop retrying",
			"Stopping the retry. The files already fetched stay; the others stay listed."},
	} {
		t.Run(name, func(t *testing.T) {
			path := importSourcePath + "/" + runs[name].String() + "/cancel"
			body := g.do("GET", path, "owner-token", nil, nil).Body.String()
			atEsc(t, body, "<title>", c.title, " · Hatamoto</title>")
			atEsc(t, body, "<h1>", c.title, "</h1>")
			atEsc(t, body, `<div class="hm-card__body"><p>`, c.message, `</p></div>`)
			atEsc(t, body, `<span>`, c.label, `</span></button>`)
			for _, english := range []string{"<h1>" + c.title + "</h1>", "<span>" + c.label + "</span></button>"} {
				if strings.Contains(body, english) {
					t.Errorf("English %q is left under the pack", english)
				}
			}
			rec := g.do("POST", path, "owner-token", url.Values{}, nil)
			if rec.Code != 303 || rec.Header().Get("Location") != importSourcePath+"/"+runs[name].String() {
				t.Errorf("cancel: %d to %q", rec.Code, rec.Header().Get("Location"))
			}
			if got := flashText(t, rec); got != P(c.flash) {
				t.Errorf("cancel flash = %q, want %q", got, P(c.flash))
			}
		})
	}

	t.Run("retry started", func(t *testing.T) {
		rec := g.do("POST", importSourcePath+"/"+ids["done"].String()+"/resume", "owner-token", url.Values{"action": {"retry-media"}}, nil)
		if rec.Code != 303 {
			t.Fatalf("resume: %d", rec.Code)
		}
		if got, want := flashText(t, rec), pl.Plural("admin.import.retry_started", 1); got != want {
			t.Errorf("retry flash = %q, want %q", got, want)
		}
	})

	// A cut-off multipart body fails before the handler reads any field.
	t.Run("unreadable upload", func(t *testing.T) {
		eg, _, eids := importRig(t)
		for name, c := range map[string]struct {
			g    *rig
			id   uuid.UUID
			want string
		}{
			"pack":    {g, ids["done"], pl.T("admin.import.upload_unreadable")},
			"english": {eg, eids["done"], "The upload could not be read. Check the connection and try again."},
		} {
			path := importSourcePath + "/" + c.id.String() + "/resume"
			req := httptest.NewRequest("POST", path, strings.NewReader("--x\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\ncut off"))
			req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
			req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
			c.g.addFetchMeta(req, "owner-token", nil)
			rec := httptest.NewRecorder()
			c.g.h.ServeHTTP(rec, req)
			if rec.Code != 303 || rec.Header().Get("Location") != path[:len(path)-len("/resume")] {
				t.Fatalf("%s: %d to %q", name, rec.Code, rec.Header().Get("Location"))
			}
			if got := flashText(t, rec); got != c.want || c.want == "" {
				t.Errorf("%s: flash = %q, want %q", name, got, c.want)
			}
		}
	})
}
