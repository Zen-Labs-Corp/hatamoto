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
	"hatamoto.dev/core/internal/importundo"
)

// pseudoUndoRig is undoRig with the pseudo pack as the admin language.
func pseudoUndoRig(t *testing.T, state string) (*rig, *fakeUndoer, string) {
	t.Helper()
	g, fu, base, _ := undoRig(t, state)
	pseudoDefault(t, g)
	return g, fu, base
}

// noEnglishUndo fails for each english text that is left in body.
func noEnglishUndo(t *testing.T, body string, english ...string) {
	t.Helper()
	for _, e := range english {
		if strings.Contains(body, e) {
			t.Errorf("English %q is left under the pack", e)
		}
	}
}

// The Undo card of the report page reads the pack in every state.
func TestImportUndoCardFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	title := func(body string) {
		t.Helper()
		atEsc(t, body, `<h2 class="hm-card__title" id="import-undo-title">`, "Undo this import", `</h2>`)
	}
	note := func(body, english string) {
		t.Helper()
		atEsc(t, body, `<p class="hm-muted">`, english, `</p>`)
	}
	disabled := func(body string) {
		t.Helper()
		atEsc(t, body, `<button type="button" class="hm-btn hm-btn--secondary" disabled="disabled"><span>`, "Undo this import", `</span></button>`)
	}
	get := func(g *rig, base string) string {
		t.Helper()
		rec := g.do("GET", base, "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("GET report = %d", rec.Code)
		}
		return rec.Body.String()
	}

	t.Run("ready", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "ready")
		body := get(g, base)
		title(body)
		note(body, "Delete what this import created and put back what it changed. You see a preview first.")
		atEsc(t, body, `href="`+base+`/undo"><span>`, "Undo this import", `</span></a>`)
		noEnglishUndo(t, body, ">Undo this import<", "Delete what this import created")
	})
	t.Run("partial", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "partial")
		body := get(g, base)
		atEsc(t, body, `href="`+base+`/undo"><span>`, "Finish undo", `</span></a>`)
		noEnglishUndo(t, body, ">Finish undo<")
	})
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "none")
		body := get(g, base)
		title(body)
		note(body, "This import ran before undo was available.")
		disabled(body)
		noEnglishUndo(t, body, "ran before undo was available", ">Undo this import<")
	})
	t.Run("broken", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "broken")
		body := get(g, base)
		note(body, "Undo is not available: this import could not record everything it changed.")
		disabled(body)
		noEnglishUndo(t, body, "could not record everything it changed")
	})
	t.Run("undone", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "undone")
		body := get(g, base)
		atEsc(t, body, `</span>`+P("Undone")+`</span> <span class="hm-muted">`, "Undone on {date}", `</span>`, i18n.A("date", "5 Mar 2026 09:00"))
		noEnglishUndo(t, body, "Undone on ", ">Undone<")
	})
	t.Run("undone without a date", func(t *testing.T) {
		t.Parallel()
		g, f, ids := importRig(t)
		f.runs[ids["done"]].Undo = importjob.RunUndo{State: "undone"}
		g.a.deps.ImportUndo = &fakeUndoer{plan: undoPlanFixture()}
		pseudoDefault(t, g)
		body := get(g, "/admin/settings/import/wordpress/"+ids["done"].String())
		atEsc(t, body, `</span>`+P("Undone")+`</span> <span class="hm-muted">`, "Undone", `</span>`)
		noEnglishUndo(t, body, ">Undone<")
	})
}

// The undo preview page reads the pack; reasons, labels and item texts stay data.
func TestImportUndoPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	th := func(body string, heads ...string) {
		t.Helper()
		for _, h := range heads {
			atEsc(t, body, `<th scope="col">`, h, `</th>`)
		}
	}
	region := func(body, english string) {
		t.Helper()
		atEsc(t, body, `role="region" aria-label="`, english, `" tabindex="0">`)
	}
	caption := func(body, english string) {
		t.Helper()
		atEsc(t, body, `<caption class="hm-visually-hidden">`, english, `</caption>`)
	}
	card := func(body, id, english string) {
		t.Helper()
		atEsc(t, body, `<h2 class="hm-card__title" id="`+id+`-title">`, english, `</h2>`)
	}
	get := func(g *rig, base string) string {
		t.Helper()
		rec := g.do("GET", base+"/undo", "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("GET undo = %d", rec.Code)
		}
		return rec.Body.String()
	}

	t.Run("ready", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "ready")
		fu.plan.Rows = append(fu.plan.Rows, importundo.Row{Kind: "menu", Target: "00000000-0000-4000-8000-0000000000f3", Action: "changed", Label: "Main", Do: importundo.Restore,
			Before: []byte(`{"location":"primary"}`)})
		body := get(g, base)
		atEsc(t, body, "<title>", "Undo import", " · Hatamoto</title>")
		atEsc(t, body, "<h1>", "Undo import", "</h1>")
		atEsc(t, body, `<p class="hm-muted">`, "Review what undo will do to {url} before you run it.", `</p>`, i18n.A("url", "https://old.example.com"))
		for _, s := range []string{"To delete", "To restore", "Edited since", "Cannot be undone"} {
			atEsc(t, body, `<dt class="hm-statcard__label">`, s, `</dt>`)
		}
		region(body, "What undo changes")
		caption(body, "What undo changes, by kind")
		th(body, "Kind", "Deleted", "Restored")
		for _, s := range []string{"Deleted", "Restored"} {
			atEsc(t, body, `<td data-label="`, s, `">`)
		}
		for _, k := range []string{"Pages and posts", "Redirects"} {
			atEsc(t, body, `<th scope="row" class="hm-table__rowhead">`, k, `</th>`)
		}
		card(body, "undo-locations", "Menu locations given back")
		atEsc(t, body, `<li>`, "The {location} menu location goes back to the menu {menu}.", `</li>`,
			i18n.A("location", strconv.Quote("primary")), i18n.A("menu", strconv.Quote("Main")))

		card(body, "undo-ask", "Edited since the import")
		atEsc(t, body, `<p>`, "These were edited after the import. They are kept unless you choose to undo them.", `</p>`)
		atEsc(t, body, `<legend class="hm-field__label">`, "{label} ({kind})", `</legend>`, i18n.A("label", "About"), i18n.A("kind", P("Pages and posts")))
		atEsc(t, body, `<span>`, "Keep my edit", `</span>`)
		atEsc(t, body, `<span>`, "Undo it", `</span>`)

		card(body, "undo-blocked", "Cannot be undone")
		region(body, "Items that cannot be undone")
		caption(body, "Items that cannot be undone")
		th(body, "Item", "Kind", "Why")
		for _, s := range []string{"Kind", "Why"} {
			atEsc(t, body, `<td data-label="`, s, `">`)
		}
		atEsc(t, body, `<td data-label="`+P("Kind")+`">`, "Active theme", `</td>`)
		if !strings.Contains(body, `<td data-label="`+P("Why")+`">the theme was switched since</td>`) {
			t.Error("the engine reason is not printed as data")
		}

		card(body, "undo-not", "Not undone")
		atEsc(t, body, `<li>Comments stay</li><li>`, "Items the import found already on the site stay as they are ({n}).", `</li>`, i18n.A("n", "1"))
		atEsc(t, body, `<a class="hm-btn hm-btn--ghost" href="`+base+`"><span>`, "Cancel", `</span></a>`)
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Undo", `</span></button>`)

		noEnglishUndo(t, body, "<h1>Undo import", ">To delete<", ">Edited since<", ">Cannot be undone<", ">Deleted<", `data-label="Kind"`, `aria-label="What undo changes"`,
			">Edited since the import<", ">Keep my edit<", ">Undo it<", ">Not undone<", ">Cancel</span>", ">Undo</span>", "Menu locations given back", "menu location goes back", "stay as they are")
	})
	t.Run("partial", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "partial")
		fu.plan.State = "partial"
		body := get(g, base)
		atEsc(t, body, "<h1>", "Finish undo", "</h1>")
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Finish undo", `</span></button>`)
		noEnglishUndo(t, body, ">Finish undo<")
	})
	t.Run("nothing to do", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "ready")
		fu.plan.Counts = nil
		fu.plan.Rows = []importundo.Row{{Kind: "media", Target: "m", Action: "reused", Label: "logo.png", Do: importundo.Stays}}
		body := get(g, base)
		atEsc(t, body, `<p class="hm-callout__title">`, "Nothing to delete or restore", `</p>`)
		atEsc(t, body, `<div class="hm-callout__body">`, "Everything this import wrote was edited since or cannot be undone.", `</div>`)
		noEnglishUndo(t, body, "Nothing to delete or restore", "Everything this import wrote")
	})
}

// Every reply of the undo handlers reads the pack.
func TestImportUndoRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	refusals := []struct {
		err  error
		body string
	}{
		{importundo.ErrNoLedger, "This import ran before undo was available."},
		{importundo.ErrBroken, "Undo is not available: this import could not record everything it changed."},
		{importundo.ErrUndone, "This import was already undone."},
		{importundo.ErrBusy, "An undo of this import is running. Wait for it to finish."},
		{importundo.ErrRunning, "The import is still running. Wait for it to finish."},
	}
	for _, c := range refusals {
		t.Run("409 "+c.err.Error(), func(t *testing.T) {
			t.Parallel()
			g, fu, base := pseudoUndoRig(t, "ready")
			fu.prevErr = c.err
			rec := g.do("GET", base+"/undo", "owner-token", nil, nil)
			if rec.Code != http.StatusConflict {
				t.Fatalf("GET undo = %d", rec.Code)
			}
			wantErrorPage(t, rec.Body.String(), "Nothing to undo", c.body)
			atEsc(t, rec.Body.String(), `<span>`, "Back to the import", `</span>`)
			noEnglishUndo(t, rec.Body.String(), ">Nothing to undo<", c.body, ">Back to the import<")
		})
	}
	t.Run("409 on apply", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "ready")
		fu.applyErr = importundo.ErrBusy
		grantSudo(g)
		rec := g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
		wantErrorPage(t, rec.Body.String(), "Nothing to undo", "An undo of this import is running. Wait for it to finish.")
	})
	t.Run("404 without a service", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "ready")
		g.a.deps.ImportUndo = nil
		rec := g.do("GET", base+"/undo", "owner-token", nil, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET undo = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Not found", "Undo is not available on this site.")
	})
	t.Run("500 preview", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "ready")
		fu.prevErr = errors.New("boom")
		rec := g.do("GET", base+"/undo", "owner-token", nil, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("GET undo = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The undo preview could not be built.")
	})
	t.Run("422 unknown choice", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "ready")
		grantSudo(g)
		rec := g.do("POST", base+"/undo", "owner-token", url.Values{"undo-2": {"entity:not-in-the-plan"}}, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("POST undo = %d", rec.Code)
		}
		body := rec.Body.String()
		wantErrorPage(t, body, "Choose from the list", "One of the choices is not an item this undo asks about. Open the preview again.")
		atEsc(t, body, `<span>`, "Back to the preview", `</span>`)
		noEnglishUndo(t, body, ">Choose from the list<", ">Back to the preview<")
	})
	t.Run("500 apply", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "ready")
		fu.applyErr = errors.New("boom")
		grantSudo(g)
		rec := g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("POST undo = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be undone.")
	})
	t.Run("400 unreadable form", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "ready")
		grantSudo(g)
		req := httptest.NewRequest(http.MethodPost, base+"/undo", strings.NewReader("a=%zz"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
		g.addFetchMeta(req, "owner-token", nil)
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("POST undo = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Bad request", "The form could not be read.")
	})
	t.Run("flash done", func(t *testing.T) {
		t.Parallel()
		g, _, base := pseudoUndoRig(t, "ready")
		grantSudo(g)
		rec := g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
		if got := flashOfRedirect(t, g.a, rec); got != P("Import undone.") {
			t.Errorf("flash = %q, want %q", got, P("Import undone."))
		}
	})
	t.Run("flash partial", func(t *testing.T) {
		t.Parallel()
		g, fu, base := pseudoUndoRig(t, "ready")
		fu.res = importundo.Result{State: "partial", Failed: 2}
		grantSudo(g)
		rec := g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
		want := P("Part of the import could not be undone. Open the job to finish.")
		if got := flashOfRedirect(t, g.a, rec); got != want {
			t.Errorf("flash = %q, want %q", got, want)
		}
	})
}
