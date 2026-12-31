package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/wpimport"
)

const redirectImportURL = redirectsBase + "/import"

// pseudoImport posts rows to an import step as the pasted-rows form does.
func pseudoImport(g *rig, step, rows string) *httptest.ResponseRecorder {
	return postImport(g, redirectImportURL+step, "owner-token", nil, importPart{"_csrf", "", csrfValue}, importPart{"rows", "", rows})
}

func TestRedirectImportFormFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	g, _ := pseudoLogRig(t)
	page := g.do("GET", redirectImportURL, "owner-token", nil, nil).Body.String()
	list := g.do("GET", redirectsBase, "owner-token", nil, nil).Body.String()
	dialog := list[strings.Index(list, `<dialog class="hm-dialog" id="import-redirects"`):]
	dialog = dialog[:strings.Index(dialog, "</dialog>")]

	wantAt(t, page, "<title>", "Import redirects", " · Hatamoto")
	wantAt(t, page, `<div class="hm-pageheader__title"><h1>`, "Import redirects", `</h1>`)
	wantAt(t, page, `<p class="hm-muted">`, "Add many redirects from a CSV file or pasted text.", `</p>`)
	wantAt(t, page, `<footer class="hm-card__foot hm-card__foot--plain"><a class="hm-btn hm-btn--secondary" href="`+redirectsBase+`"><span>`, "Cancel", `</span></a>`)
	wantAt(t, page, `hm-btn--primary"><span>`, "Preview", `</span></button></footer>`)
	for name, body := range map[string]string{"page": page, "dialog": dialog} {
		t.Run(name, func(t *testing.T) {
			wantAt(t, body, `id="import-file-label">`, "CSV file", `</p>`)
			wantAt(t, body, `<span id="import-file-text">`, "Drop files here, or", ` <u>`+P("browse")+`</u>.</span>`)
			wantAt(t, body, `<span class="hm-field__help" id="import-file-help">`, "Columns: from, to, code (code is optional, 301). Up to 1 MiB and 5000 rules.", `</span>`)
			wantAt(t, body, `data-hm-remove=""><span>`, "Remove", `</span>`)
			wantAt(t, body, `for="import-rows">`, "Or paste rows", `</label>`)
			wantAt(t, body, `id="import-rows-help">`, "Rules that already exist are skipped, not replaced.", `</p>`)
		})
	}
	wantAt(t, dialog, `id="import-redirects-title">`, "Import redirects", `</h2>`)
	wantAt(t, dialog, `id="import-redirects-desc">`, "Add many redirects from a CSV file or pasted text.", `</p>`)
	wantAt(t, dialog, `<button type="submit" class="hm-btn hm-btn--secondary"><span>`, "Cancel", `</span></button>`)
	wantAt(t, dialog, `form="import-redirects-form"><span>`, "Preview", `</span></button>`)
}

func TestRedirectImportPreviewFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, ff := pseudoLogRig(t)
	ff.add("/exists", "/e", 301)
	skip := func(english string) string {
		return pl.T(msgRedirImportSkipped, i18n.A("problem", i18ntest.Pseudo(english)))
	}
	rows := strings.Join([]string{
		"from,to,code", "/ok1,/n1,301", "/ok2,/n2,302", "/self,/self,301", "/dup,/a", "/dup,/b", "/q?x=1,/t",
		"garbage", "/bad-code,/x,999", "/unsafe,javascript:x", "/a*b,/z", "/exists,/y,301",
	}, "\n")
	body := pseudoImport(g, "", rows).Body.String()

	wantAt(t, body, "<title>", "Import redirects", " · Hatamoto")
	wantEsc(t, body, `<p><strong>`, pl.Plural(msgRedirImportPreviewSummary, 3, i18n.A("skipped", "8")), `</strong></p>`)
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Import preview. Row is the line in the file; a header is line 1.", `</caption>`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "From", `</th>`)
	wantAt(t, body, `<th scope="col">`, "To", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Type", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Result", `</th>`)
	wantAt(t, body, `<th scope="col" class="hm-col-num">`, "Row", `</th>`)
	wantAt(t, body, `data-label="`+P("Result")+`">`, "Will add", `</td>`)
	wantEsc(t, body, `<span class="hm-badge__dot" aria-hidden="true"></span>`, pl.T(msgRedirCodePermanent, i18n.A("code", "301")), `</span>`)
	for _, english := range []string{"Points to itself", "Duplicate source in this file", "Leave out ? and what follows in From", "Could not read this line. Use from,to,code",
		"Not a redirect type. Use 301, 302, 307 or 308", "Enter a path starting with / or a full address starting with https://",
		"Wildcards must be whole segments: * for one segment, ** as the last segment to match the rest. Example: /blog/*/old", "A redirect from this address already exists"} {
		wantEsc(t, body, `data-label="`+P("Result")+`">`, skip(english), `</td>`)
	}
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="`+redirectImportURL+`"><span>`, "Back", `</span></a>`)
	wantEsc(t, body, `hm-btn--primary"><span>`, pl.Plural("admin.redirects.import_add", 3), `</span></button></footer>`)

	// the three reasons only a WordPress file produces
	for reason, want := range map[string]string{wpimport.SkipRegex: msgRedirSkipRegex, "x match": msgRedirSkipMatch, "x action": msgRedirSkipAction, "other": msgRedirSkipOther} {
		if got := importSkipSentence(pl, reason); got != pl.T(want) {
			t.Errorf("importSkipSentence(%q) = %q, want %q", reason, got, pl.T(want))
		}
	}

	t.Run("one, none and a file", func(t *testing.T) {
		t.Parallel()
		one := pseudoImport(g, "", "/only,/one\n").Body.String()
		wantEsc(t, one, `hm-btn--primary"><span>`, pl.Plural("admin.redirects.import_add", 1), `</span></button></footer>`)
		none := pseudoImport(g, "", "/s,/s\n").Body.String()
		wantEsc(t, none, `disabled="disabled"><span>`, pl.Plural("admin.redirects.import_add", 0), `</span></button>`)
		both := postImport(g, redirectImportURL, "owner-token", nil, importPart{"_csrf", "", csrfValue}, importPart{"rows", "", "/p,/q\n"}, importPart{"file", "r.csv", "/f,/g,301\n"}).Body.String()
		wantAt(t, both, `<p class="hm-muted">`, "You gave a file and pasted rows. The file was used.", `</p>`)
	})

	t.Run("and more", func(t *testing.T) {
		t.Parallel()
		more := 100
		text := "/a,/b\n" + strings.Repeat("junk\n", wpimport.MaxRedirectFailures+more)
		body := pseudoImport(g, "", text).Body.String()
		want := pl.Plural(msgRedirImportPreviewSummary, 1, i18n.A("skipped", strconv.Itoa(wpimport.MaxRedirectFailures+more))) + " " +
			pl.Plural(msgRedirImportAndMore, more, i18n.A("listed", strconv.Itoa(wpimport.MaxRedirectFailures)))
		wantEsc(t, body, `<p><strong>`, want, `</strong></p>`)
	})
}

func TestRedirectImportRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, ff := pseudoLogRig(t)
	var many strings.Builder
	for i := range 5001 {
		many.WriteString("/m" + strconv.Itoa(i) + ",/n\n")
	}
	for _, c := range []struct{ name, step, rows, want string }{
		{"not a csv", "", "foo,bar\n1,2\n", "That is not a CSV of redirects. Use the columns from, to, code (or source, target, code), up to 1 MiB."},
		{"too many", "", many.String(), "That has more than 5000 rules. Split it and import each part."},
		{"blank", "", "  ", "Choose a CSV file or paste at least one row."},
		{"confirm blank", "/confirm", " ", "Choose a CSV file or paste at least one row."},
	} {
		rec := pseudoImport(g, c.step, c.rows)
		if rec.Code != 422 {
			t.Fatalf("%s = %d", c.name, rec.Code)
		}
		wantAt(t, rec.Body.String(), `<p class="hm-field__error" id="import-rows-error">`, c.want, `</p>`)
	}
	two := postImport(g, redirectImportURL, "owner-token", nil, importPart{"_csrf", "", csrfValue}, importPart{"file", "a.csv", "/a,/b"}, importPart{"file", "b.csv", "/c,/d"})
	wantAt(t, two.Body.String(), `id="import-rows-error">`, "Choose one file.", `</p>`)

	ff.existing = errors.New("boom")
	rec := pseudoImport(g, "", "/x,/y\n")
	if rec.Code != 500 {
		t.Fatalf("lookup failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The existing redirects could not be checked.")
	ff.existing = nil

	ff.add("/taken", "/t", 301)
	body := pseudoImport(g, "/confirm", "/c1,/d1\n/self,/self\n/taken,/y,301\n").Body.String()
	wantEsc(t, body, `hm-callout__body">`, pl.Plural(msgRedirImportResultSummary, 1, i18n.A("skipped", "2")), `</`)
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Skipped rows. Row is the line in the file; a header is line 1.", `</caption>`)
	wantAt(t, body, `<th scope="col" class="hm-col-num">`, "Row", `</th>`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "From", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Result", `</th>`)
	wantEsc(t, body, `data-label="`+P("Result")+`">`, pl.T(msgRedirImportSkipped, i18n.A("problem", pl.T(msgRedirSkipSelf))), `</td>`)
	wantEsc(t, body, `data-label="`+P("Result")+`">`, pl.T(msgRedirImportSkipped, i18n.A("problem", pl.T(msgRedirSourceExists))), `</td>`)
	wantAt(t, body, `hm-btn--primary" href="`+redirectsBase+`"><span>`, "Back to redirect rules", `</span></a>`)

	ff.create = errors.New("boom")
	body = pseudoImport(g, "/confirm", "/s1,/d1\n").Body.String()
	wantEsc(t, body, `data-label="`+P("Result")+`">`, pl.T(msgRedirImportSkipped, i18n.A("problem", P("Could not be saved"))), `</td>`)
	ff.create = nil

	// the request stops after the first rule: the next row is not saved
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g.a.deps.Audit = func(context.Context, AuditEvent) { cancel() }
	req := httptest.NewRequest("POST", redirectImportURL+"/confirm", strings.NewReader(url.Values{"rows": {"/ca,/cb\n/cc,/cd\n"}}.Encode())).WithContext(ctx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", nil)
	cancelled := httptest.NewRecorder()
	g.h.ServeHTTP(cancelled, req)
	wantEsc(t, cancelled.Body.String(), `data-label="`+P("Result")+`">`, pl.T(msgRedirImportSkipped, i18n.A("problem", P("Not saved: the request stopped"))), `</td>`)
}
