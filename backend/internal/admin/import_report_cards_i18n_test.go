package admin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/wpimport"
)

// The labels chosen in Go read the pack: the comments rows and notes, the
// status badges and the hidden status prefix.
func TestImportReportLabelsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	P := i18ntest.Pseudo

	v := newCommentsReportView(pl, &wpimport.CommentsResult{Imported: 3, CommentersCreated: 2, URLsDropped: 1})
	want := []commentsRow{
		{P("Comments imported"), 3, ""}, {P("Approved"), 0, ""}, {P("Waiting for review"), 0, ""}, {P("Spam"), 0, ""}, {P("Trash"), 0, ""},
		{P("Commenters created"), 2, P("(marked as known at most, never as trusted)")}, {P("Pingbacks and trackbacks skipped"), 0, ""},
		{P("Skipped without an email address"), 0, ""}, {P("Skipped (page not imported)"), 0, ""}, {P("Skipped (empty or too long)"), 0, ""},
		{P("Moved to the top level"), 0, ""}, {P("Author website addresses dropped"), 1, P("(not stored)")},
	}
	if len(v.Rows) != len(want) {
		t.Fatalf("%d comment rows, want %d", len(v.Rows), len(want))
	}
	for i, w := range want {
		if v.Rows[i] != w {
			t.Errorf("comment row %d = %+v, want %+v", i, v.Rows[i], w)
		}
	}

	a := &Admin{adminPath: "/admin"}
	secs := a.newExtraSections(pl, []wpimport.ReportSection{{Title: "Cards", Lines: []wpimport.ReportLine{
		{Status: wpimport.LineMapped, Label: "a"}, {Status: wpimport.LineImported, Label: "b"}, {Status: wpimport.LinePartly, Label: "c"},
		{Status: wpimport.LineReplaced, Label: "d"}, {Status: wpimport.LineSkipped, Label: "e"}, {Status: wpimport.LineDraft, Label: "f"},
		{Status: wpimport.LineNote, Label: "/x/", Detail: "2 rows"},
	}}})
	badges := []struct{ badge, kind string }{{"Mapped", "success"}, {"Imported", "success"}, {"Partly", "warning"}, {"Replaced", "success"}, {"Skipped", "neutral"}, {"Draft", "warning"}}
	if len(secs) != 1 || len(secs[0].Lines) != len(badges) {
		t.Fatalf("sections = %+v", secs)
	}
	for i, b := range badges {
		got := secs[0].Lines[i]
		if got.Badge != P(b.badge) || got.Kind != b.kind || got.Prefix != P("Status:")+" " {
			t.Errorf("line %d = %+v, want badge %q kind %q prefix %q", i, got, P(b.badge), b.kind, P("Status:")+" ")
		}
	}
	if n := secs[0].Notes; len(n) != 1 || n[0] != "/x/ · 2 rows" {
		t.Errorf("notes = %q, want the note line unchanged", n)
	}
}

// The lower cards of the report page read the pack; data from the engine stays as it is.
func TestImportReportCardsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	sep := i18n.A("sep", ">")

	g, f, ids := pseudoImportRig(t)
	page := func(id string) string {
		return g.do("GET", importSourcePath+"/"+id, "owner-token", nil, nil).Body.String()
	}
	var next byte = 0xA0
	run := func(from string, edit func(*importjob.Run, *wpimport.Result)) string {
		next++
		return page(reportRun(f, ids, from, next, edit))
	}
	muted := func(body, english string, args ...i18n.Arg) {
		t.Helper()
		atEsc(t, body, `<p class="hm-muted">`, english, `</p>`, args...)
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
	title := func(body, id, english string) {
		t.Helper()
		atEsc(t, body, `<h2 class="hm-card__title" id="`+id+`-title">`, english, `</h2>`)
	}
	row := func(body, english, value string) {
		t.Helper()
		atEsc(t, body, `<dt>`, english, `</dt><dd>`+value)
	}
	noEnglish := func(body string, english ...string) {
		t.Helper()
		for _, e := range english {
			if strings.Contains(body, e) {
				t.Errorf("English %q is left under the pack", e)
			}
		}
	}

	t.Run("completed", func(t *testing.T) {
		body := page(ids["done"].String())
		title(body, "seo", "SEO settings")
		atEsc(t, body, `role="region" aria-label="`, "SEO settings applied", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "SEO settings this import applied", `</caption>`)
		th(body, "Setting", "Value")
		label(body, "Value")
		atEsc(t, body, `<h3>`, "Not mapped", `</h3>`)
		atEsc(t, body, `<a href="/admin/settings/seo/titles">`, "Open Settings {sep} SEO", `</a>`, sep)
		title(body, "low", "Pages to review")
		atEsc(t, body, `<p>`, "These imported with some loss. Open each one to check it.", `</p>`)
		atEsc(t, body, `role="region" aria-label="`, "Pages to review", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Imported pages that need a review, with the reason", `</caption>`)
		th(body, "Page", "Why")
		label(body, "Why")
		title(body, "summary", "All counts")
		for _, s := range []string{"Pages and posts created", "Pages and posts updated", "Pages and posts that failed", "Categories and tags", "Authors",
			"Media files imported", "Media files reused", "Media files that failed", "Menus", "Redirects", "Internal links rewritten"} {
			atEsc(t, body, `<dt>`, s, `</dt><dd>`)
		}
		atEsc(t, body, `<span class="hm-visually-hidden">`, "Status:", ` </span>`)
		noEnglish(body, `id="seo-title">SEO settings</h2>`, ">Not mapped<", ">Pages to review<", "Open Settings &gt; SEO", `<dt>Menus</dt>`, ">All counts<", "Status: </span>")
	})

	t.Run("seo would change", func(t *testing.T) {
		body := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.SiteMode = wpimport.ModeExisting
			res.SEO = &wpimport.SEOResult{Plugin: "rankmath", Would: []wpimport.SEORow{{Key: "separator", Label: "Separator", Current: "-", Value: "–"}}}
		})
		atEsc(t, body, `role="region" aria-label="`, "SEO settings that would change", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "SEO settings that would change, as they are here and in WordPress", `</caption>`)
		th(body, "Setting", "Here now", "In WordPress")
		label(body, "Here now", "In WordPress")
		noEnglish(body, ">Here now<", ">In WordPress<")
	})

	t.Run("seo empty", func(t *testing.T) {
		existing := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.SiteMode = wpimport.ModeExisting
			res.SEO = &wpimport.SEOResult{Plugin: "rankmath"}
		})
		muted(existing, "Nothing would change.")
		fresh := run("done", func(r *importjob.Run, res *wpimport.Result) { res.SEO = &wpimport.SEOResult{Plugin: "rankmath"} })
		muted(fresh, "No SEO settings were found to import.")
		noEnglish(existing+fresh, "Nothing would change.", "No SEO settings were found to import.")
	})

	t.Run("analytics", func(t *testing.T) {
		found := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.Analytics = &wpimport.AnalyticsResult{Tags: []wpimport.AnalyticsTag{{Kind: "gtm", ID: "GTM-ABC123"}}}
		})
		title(found, "analytics", "Analytics on the old site")
		muted(found, "These tags were not carried over. Add them in Settings {sep} Tracking.", sep)
		atEsc(t, found, `<a href="/admin/settings/tracking">`, "Open Settings {sep} Tracking", `</a>`, sep)
		unchecked := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.Analytics = &wpimport.AnalyticsResult{Unchecked: true}
		})
		atEsc(t, unchecked, `<p class="hm-muted">`, "The old site's pages were not read, so its tracking tags could not be checked.", ` `+escaped("Check them in WordPress and add them in Settings {sep} Tracking.", sep)+`</p>`)
		noEnglish(found+unchecked, "Analytics on the old site</h2>", "could not be checked", "Settings &gt; Tracking")
	})

	t.Run("pages to review", func(t *testing.T) {
		many := run("done", func(r *importjob.Run, res *wpimport.Result) {
			c := *r.Report
			c.LowFidelity = nil
			for i := 0; i < listCap+3; i++ {
				c.LowFidelity = append(c.LowFidelity, wpimport.ItemNote{ID: fmt.Sprint(i), Type: "page", Title: fmt.Sprintf("Page %d", i), Reason: "loss"})
			}
			r.Report = &c
		})
		wantEsc(t, many, `<p class="hm-muted">`, pl.Plural("admin.import.more_low", 3), `</p>`)
		none := run("done", func(r *importjob.Run, res *wpimport.Result) {
			c := *r.Report
			c.LowFidelity = nil
			r.Report = &c
		})
		muted(none, "Nothing needs a review.")
		noEnglish(many+none, "And 3 more.", "Nothing needs a review.")
	})

	t.Run("comments", func(t *testing.T) {
		off := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.Comments = &wpimport.CommentsResult{Imported: 412, Approved: 380, Pending: 20, Spam: 9, Trash: 3, CommentersCreated: 133,
				Pings: []string{"First post (#8)"}, PingsTotal: 17, SkippedNoEmail: 4, SkippedNoPost: 2, SkippedBody: 1, Reparented: 5, URLsDropped: 250}
		})
		title(off, "comments", "Comments")
		for _, c := range []struct{ label, value string }{
			{"Comments imported", "412"}, {"Approved", "380"}, {"Waiting for review", "20"}, {"Spam", "9"}, {"Trash", "3"},
			{"Pingbacks and trackbacks skipped", "17"}, {"Skipped without an email address", "4"}, {"Skipped (page not imported)", "2"},
			{"Skipped (empty or too long)", "1"}, {"Moved to the top level", "5"},
		} {
			row(off, c.label, c.value+`</dd>`)
		}
		row(off, "Commenters created", `133 <span class="hm-muted">`+escaped("(marked as known at most, never as trusted)")+`</span></dd>`)
		row(off, "Author website addresses dropped", `250 <span class="hm-muted">`+escaped("(not stored)")+`</span></dd>`)
		atEsc(t, off, `<h3>`, "Pingbacks and trackbacks skipped", `</h3>`)
		wantEsc(t, off, `<p class="hm-muted">`, pl.Plural("admin.import.more_rows", 16), `</p>`)
		muted(off, "Comments remain off. Turn them on in Settings {sep} Comments.", sep)
		on := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.Comments = &wpimport.CommentsResult{Imported: 1, Approved: 1, Enabled: true}
		})
		if strings.Contains(on, escaped("Comments remain off. Turn them on in Settings {sep} Comments.", sep)) {
			t.Error("comments are on but the page says they are off")
		}
		noEnglish(off, "<dt>Comments imported</dt>", "<dt>Approved</dt>", "(not stored)", "Comments remain off", ">Pingbacks and trackbacks skipped<")
	})

	t.Run("extra cards", func(t *testing.T) {
		draftID := uuid.MustParse("00000000-0000-4000-8000-0000000000d1")
		body := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.ACF = &wpimport.ACFResult{Groups: 1, Fields: []wpimport.ACFFieldResult{
				{Group: "Listing", Label: "Price", Type: "number", Target: "listing", Status: "mapped"},
				{Group: "Listing", Label: "Map", Type: "google_map", Target: "listing", Status: "skipped", Note: "field skipped"},
			}}
			res.RedirectRules = &wpimport.RedirectRulesResult{Added: 1,
				KeptDrafts: []wpimport.KeptDraft{{Path: "/old-services", Target: "/services", EntityID: draftID}}}
			r.EntityIDs = map[string]uuid.UUID{"77": fixedID(8)}
		})
		atEsc(t, body, `<span class="hm-visually-hidden">`, "Status:", ` </span>`+escaped("Mapped"))
		atEsc(t, body, `<span class="hm-visually-hidden">`, "Status:", ` </span>`+escaped("Skipped"))
		atEsc(t, body, `<span class="hm-visually-hidden">`, "Status:", ` </span>`+escaped("Draft"))
		atEsc(t, body, `aria-label="`, "Open draft of {label}", `">`+escaped("Open draft")+`</a>`, i18n.A("label", "/old-services"))
		noEnglish(body, "Status: </span>", ">Open draft<", `aria-label="Open draft of`)
	})

	t.Run("retried media", func(t *testing.T) {
		body := run("done", func(r *importjob.Run, res *wpimport.Result) {
			res.MediaRetried = 3
		})
		row(body, "Media files imported by a retry", `3</dd>`)
		noEnglish(body, "imported by a retry</dt>")
	})
}
