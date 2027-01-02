package admin

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
)

// pseudoTextsRig is the Language texts rig for an owner who reads the admin in
// the pseudo pack.
func pseudoTextsRig(t *testing.T) (*seoRig, *fakeI18n) {
	t.Helper()
	s, st := newLocaleTextsRig(t, textLocales...)
	s.a.deps.AdminLanguages = shippedLanguages(t)
	s.owner.Language = ptr(i18ntest.PseudoTag)
	return s, st
}

// flashMessage is the text of the flash cookie a response set.
func flashMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var f Flash
	if err := jsonx.Unmarshal([]byte(savedFlash(rec)), &f, jsonx.StoredLoose); err != nil {
		t.Fatalf("no flash in the response: %v", err)
	}
	return f.Message
}

// formError is one line of the error summary: the label and message, escaped
// as the page prints them.
func formError(href, label, message string) string {
	return `<li><a href="` + href + `">` + label + `: ` + message + `</a></li>`
}

// failingTexts is the override store with a failing read or write.
type failingTexts struct {
	*fakeI18n
	listErr, applyErr error
}

func (f failingTexts) List(ctx context.Context, l string) (map[string]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.fakeI18n.List(ctx, l)
}

func (f failingTexts) Apply(ctx context.Context, l string, set map[string]string, clear []string) error {
	if f.applyErr != nil {
		return f.applyErr
	}
	return f.fakeI18n.Apply(ctx, l, set, clear)
}

// badForm posts a body that does not parse as a form.
func badForm(g *rig, path string) *httptest.ResponseRecorder {
	g.t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader("a=%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", nil)
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

func TestLocaleTextsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	const path = "/admin/settings/locales/texts"
	save := func(s *seoRig, form url.Values) *httptest.ResponseRecorder {
		return s.do("POST", path, "owner-token", form, nil)
	}

	t.Run("page", func(t *testing.T) {
		t.Parallel()
		s, st := pseudoTextsRig(t)
		st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello {name}"}
		body := s.do("GET", path+"?locale=fr", "owner-token", nil, nil).Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Language texts"), ` · `)
		w(`<nav class="hm-tabs" aria-label="`, escaped("Locale"), `">`)
		w(`<p class="hm-callout__title">`, escaped("Leave a text blank to show the English text"), `</p>`)
		w(`<div class="hm-callout__body">`, escaped("A blank text, or one equal to the English text, resets the string to English. Keep placeholders in braces, such as {example}, as they are.", i18n.A("example", "{label}")), `</div>`)
		w(`<span>`, escaped("Import catalog file"), `</span></a>`)
		w(`<caption class="hm-visually-hidden">`, escaped("Core text for {name}", i18n.A("name", "French")), `</caption>`)
		w(`<th scope="col" class="hm-col-plain">`, escaped("ID"), `</th><th scope="col" class="hm-col-plain">`, escaped("English"), `</th><th scope="col" class="hm-col-title">French</th>`)
		w(`<span>`, escaped("Save"), `</span></button>`)
		for _, english := range []string{`aria-label="Locale"`, `>Save</span>`, `>Import catalog file</span>`, `<th scope="col" class="hm-col-plain">English</th>`, `Leave a text blank`} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %q", english)
			}
		}
	})

	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		s, st := pseudoTextsRig(t)
		st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello {name}"}
		body := func(form url.Values, status int) string {
			t.Helper()
			rec := save(s, form)
			if rec.Code != status {
				t.Fatalf("status %d, want %d", rec.Code, status)
			}
			return rec.Body.String()
		}
		wantRaw(t, body(url.Values{"locale": {"pl-XX"}}, 422), formError("#locale-texts", escaped("Locale"), escaped("That locale is not configured on this site.")))
		wantRaw(t, body(url.Values{"locale": {"fr"}, "t_core.nope": {"x"}}, 422), formError("#locale-texts-t_core.nope", "core.nope", escaped("This is not a core text of this version.")))
		wantRaw(t, body(url.Values{"locale": {"fr"}, "t_core.test.hello": {"[fr] mine {name}"}, "orig_t_core.test.hello": {"[fr] old {name}"}}, 422),
			formError("#locale-texts-t_core.test.hello", "core.test.hello", escaped("This text was changed by someone else since you opened the page. Nothing was saved; reload and try again.")))
		// The core validators speak English: data, not admin text.
		wantRaw(t, body(url.Values{"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello {nam}"}}, 422), `<li><a href="#locale-texts-t_core.test.hello">core.test.hello: `)
		if len(st.applied) != 0 {
			t.Error("a refused save reached the store")
		}
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		s, st := pseudoTextsRig(t)
		st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello {name}"}
		rec := save(s, url.Values{"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello {name}"}})
		if got, want := flashMessage(t, rec), P("No changes to save."); rec.Code != 303 || got != want {
			t.Errorf("no change: %d %q, want %q", rec.Code, got, want)
		}
		rec = save(s, url.Values{"locale": {"fr"}, "t_core.test.items": {"[fr] {n} items"}, "orig_t_core.test.items": {""}})
		if got, want := flashMessage(t, rec), P("Language texts saved."); rec.Code != 303 || got != want {
			t.Errorf("saved: %d %q, want %q", rec.Code, got, want)
		}
	})

	t.Run("error pages", func(t *testing.T) {
		t.Parallel()
		s, st := pseudoTextsRig(t)
		rec := badForm(s.rig, path)
		if rec.Code != 400 {
			t.Fatalf("bad form = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Bad request", "The form could not be read. Nothing was saved.")

		s.a.deps.I18n = failingTexts{fakeI18n: st, listErr: errors.New("boom")}
		for name, rec := range map[string]*httptest.ResponseRecorder{
			"GET":  s.do("GET", path+"?locale=fr", "owner-token", nil, nil),
			"POST": save(s, url.Values{"locale": {"fr"}}),
		} {
			if rec.Code != 500 || strings.Contains(rec.Body.String(), "boom") {
				t.Errorf("%s list failure = %d", name, rec.Code)
			}
			wantErrorPage(t, rec.Body.String(), "Something went wrong", "The language texts could not be loaded.")
		}

		s.a.deps.I18n = failingTexts{fakeI18n: st, applyErr: errors.New("boom")}
		rec = save(s, url.Values{"locale": {"fr"}, "t_core.test.items": {"[fr] {n} items"}, "orig_t_core.test.items": {""}})
		if rec.Code != 500 {
			t.Fatalf("save failure = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The language texts could not be saved.")

		s.a.deps.I18n = nil
		for _, rec := range []*httptest.ResponseRecorder{s.do("GET", path, "owner-token", nil, nil), save(s, url.Values{"locale": {"fr"}})} {
			if rec.Code != 503 {
				t.Fatalf("no store = %d", rec.Code)
			}
			wantErrorPage(t, rec.Body.String(), "Not available", "Language texts is not available on this server.")
		}
	})
}

func TestLocaleTextsImportFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	hello := func(text string) []i18n.Entry { return []i18n.Entry{{ID: "core.test.hello", Text: text}} }
	summary := func(href, label, message string) string {
		return formError(href, escaped(label), message)
	}
	fileLine := func(english string, args ...i18n.Arg) string {
		return summary("#catalog-file", "File", escaped(english, args...))
	}
	refused := func(t *testing.T, locale, file string) string {
		t.Helper()
		s, st := pseudoTextsRig(t)
		code, body := importTexts(s, locale, file)
		if code != 422 || len(st.applied) != 0 {
			t.Fatalf("status %d, Apply calls %d", code, len(st.applied))
		}
		return body
	}

	t.Run("page", func(t *testing.T) {
		t.Parallel()
		s, _ := pseudoTextsRig(t)
		body := s.get(t, textsImportPath+"?locale=fr")
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Import catalog file"), ` · `)
		w(`<p class="hm-callout__title">`, escaped("Import adds and replaces texts"), `</p>`)
		w(`<div class="hm-callout__body">`, escaped("Texts in the file replace the saved ones. Empty texts and texts equal to the English text are skipped, so to reset a string to English, clear it on the Language texts page."), `</div>`)
		w(`id="locale-texts-import-card-title">`, escaped("Import catalog file"), `</h2>`)
		w(`<label class="hm-field__label" for="import-locale">`, escaped("Locale"), `</label>`)
		w(`<p class="hm-field__label" id="catalog-file-label">`, escaped("Catalog file"), `</p>`)
		// The dropzone's own words: the partial reads them through the view.
		w(`<span id="catalog-file-text">`, escaped("Drop files here, or"), ` <u>`, escaped("browse"), `</u>.</span>`)
		w(`<span class="hm-field__help" id="catalog-file-help">`, escaped("A catalog file from {command} with the texts translated. Up to 4 MiB.", i18n.A("command", "hatamoto i18n extract")), `</span>`)
		w(`data-hm-remove=""><span>`, escaped("Remove"), `</span>`)
		w(`<span>`, escaped("Cancel"), `</span></a><button type="submit" class="hm-btn hm-btn--primary"><span>`, escaped("Import"), `</span></button>`)
		for _, english := range []string{`Drop files here, or`, `id="catalog-file-label">Catalog file`, `><span>Import</span>`} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %q", english)
			}
		}
	})

	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		many := func(n int) []i18n.Entry {
			var out []i18n.Entry
			for i := range n {
				out = append(out, i18n.Entry{ID: fmt.Sprintf("core.nope.n%02d", i), Text: "x"})
			}
			return out
		}
		wantRaw(t, refused(t, "pl-XX", catalogFile(t, "", hello("[pl] Hello {name}")...)),
			summary("#import-locale", "Locale", escaped("That locale is not configured on this site.")))
		wantRaw(t, refused(t, "fr", catalogFile(t, "pl", hello("[pl] Hello {name}")...)),
			fileLine(`This file is for the locale {tag}. Choose that locale or change "locale" in the file.`, i18n.A("tag", "pl")))
		wantRaw(t, refused(t, "fr", ""), fileLine("Choose a catalog file."))
		wantRaw(t, refused(t, "fr", strings.Repeat(" ", 4<<20+1)), fileLine("The file is larger than 4 MiB."))
		wantRaw(t, refused(t, "fr", catalogFile(t, "fr", i18n.Entry{ID: "core.test.items", Text: "[fr] {n} items", Plural: map[string]string{"few": "[fr] {n} few"}})),
			summary("#catalog-file", "File", escaped("{id}: plural form {form} is not used by {name}", i18n.A("id", "core.test.items"), i18n.A("form", `"few"`), i18n.A("name", "French"))+"."))
		// The package's own refusals are English data after the label.
		wantRaw(t, refused(t, "fr", catalogFile(t, "fr", i18n.Entry{ID: "core.nope", Text: "x"})), escaped("File")+`: Unknown string id`)

		for _, n := range []int{25, 21} {
			body := refused(t, "fr", catalogFile(t, "fr", many(n)...))
			wantRaw(t, body, fileLine("And {n} more problems.", i18n.A("n", strconv.Itoa(n-maxImportProblems))))
			if got := strings.Count(body, "Unknown string id"); got != maxImportProblems {
				t.Errorf("%d problems: listed %d, want %d", n, got, maxImportProblems)
			}
			if want := template.HTMLEscapeString(pl.Plural(msgLocaleTextsMoreProblems, n-maxImportProblems)); !strings.Contains(body, want) {
				t.Errorf("%d problems: no %q", n, want)
			}
		}
	})

	t.Run("several files", func(t *testing.T) {
		t.Parallel()
		s, _ := pseudoTextsRig(t)
		f := catalogFile(t, "fr", hello("[fr] Hello {name}")...)
		rec := postImport(s.rig, textsImportPath, "owner-token", nil,
			importPart{"_csrf", "", csrfValue}, importPart{"locale", "", "fr"}, importPart{"file", "a.json", f}, importPart{"file", "b.json", f})
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), fileLine("Choose one catalog file."))
	})

	t.Run("error pages", func(t *testing.T) {
		t.Parallel()
		s, st := pseudoTextsRig(t)
		rec := s.do("POST", textsImportPath, "owner-token", nil, map[string]string{"Content-Type": "multipart/form-data; boundary=x"})
		if rec.Code != 400 {
			t.Fatalf("bad form = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Bad request", "The form could not be read. Nothing was imported.")

		s.a.deps.I18n = failingTexts{fakeI18n: st, applyErr: errors.New("boom")}
		code, body := importTexts(s, "fr", catalogFile(t, "fr", hello("[fr] Hello {name}")...))
		if code != 500 || strings.Contains(body, "boom") {
			t.Fatalf("import failure = %d", code)
		}
		wantErrorPage(t, body, "Something went wrong", "The language texts could not be imported.")
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		name := i18n.A("name", "French")
		for _, c := range []struct {
			label   string
			entries []i18n.Entry
			rows    int
			skipped int
		}{
			{"two imported", []i18n.Entry{{ID: "core.test.hello", Text: "[fr] Hello {name}"}, {ID: "core.test.items", Text: "[fr] {n} items", Plural: map[string]string{"one": "{n} item"}}}, 2, 1},
			{"one imported and one skipped", []i18n.Entry{{ID: "core.test.hello", Text: "[fr] Hello {name}"}, {ID: "core.test.items", Text: "{n} items"}}, 1, 1},
			{"none imported", []i18n.Entry{{ID: "core.test.hello", Text: "Hello {name}"}, {ID: "core.test.items", Text: "{n} items"}}, 0, 2},
		} {
			t.Run(c.label, func(t *testing.T) {
				t.Parallel()
				s, st := pseudoTextsRig(t)
				rec := postImport(s.rig, textsImportPath, "owner-token", nil,
					importPart{"_csrf", "", csrfValue}, importPart{"locale", "", "fr"}, importPart{"file", "fr.json", catalogFile(t, "fr", c.entries...)})
				if rec.Code != 303 {
					t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
				}
				want := pl.Plural(msgLocaleTextsImported, c.rows, name) + " " + pl.Plural(msgLocaleTextsImportSkipped, c.skipped)
				if got := flashMessage(t, rec); got != want {
					t.Errorf("flash = %q, want %q", got, want)
				}
				if len(st.applied) != 1 || len(st.applied[0].set) != c.rows {
					t.Errorf("applied = %+v", st.applied)
				}
			})
		}
	})
}

func TestLocaleTextsPagesEnglish(t *testing.T) {
	t.Parallel()

	t.Run("page", func(t *testing.T) {
		t.Parallel()
		s, _ := newLocaleTextsRig(t, textLocales...)
		body := s.get(t, "/admin/settings/locales/texts?locale=fr")
		for _, want := range []string{
			`<caption class="hm-visually-hidden">Core text for French</caption>`,
			`such as {label}, as they are.</div>`,
			`<th scope="col" class="hm-col-plain">ID</th><th scope="col" class="hm-col-plain">English</th>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("page lacks %q", want)
			}
		}
	})

	t.Run("replies", func(t *testing.T) {
		t.Parallel()
		s, _ := newLocaleTextsRig(t, textLocales...)
		rec := badForm(s.rig, "/admin/settings/locales/texts")
		if rec.Code != 400 {
			t.Fatalf("bad form = %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), `<h1 class="hm-empty__title">Bad request</h1><p class="hm-muted">The form could not be read. Nothing was saved.</p>`)

		var twentyOne []i18n.Entry
		for i := range 21 {
			twentyOne = append(twentyOne, i18n.Entry{ID: fmt.Sprintf("core.nope.n%02d", i), Text: "x"})
		}
		code, body := importTexts(s, "fr", catalogFile(t, "fr", twentyOne...))
		if code != 422 || !strings.Contains(body, "File: And 1 more problems.") {
			t.Errorf("21 problems = %d, want the singular of the English rule to keep its bytes", code)
		}
	})

	t.Run("import flashes", func(t *testing.T) {
		t.Parallel()
		for want, entries := range map[string][]i18n.Entry{
			"Imported 2 texts for French.":                                               {{ID: "core.test.hello", Text: "[fr] Hello {name}"}, {ID: "core.test.items", Text: "[fr] {n} items"}},
			"Imported 1 text for French. 1 empty or English text kept the saved text.":   {{ID: "core.test.hello", Text: "[fr] Hello {name}"}, {ID: "core.test.items", Text: "{n} items"}},
			"Imported 0 texts for French. 2 empty or English texts kept the saved text.": {{ID: "core.test.hello", Text: "Hello {name}"}, {ID: "core.test.items", Text: "{n} items"}},
		} {
			s, _ := newLocaleTextsRig(t, textLocales...)
			rec := postImport(s.rig, textsImportPath, "owner-token", nil,
				importPart{"_csrf", "", csrfValue}, importPart{"locale", "", "fr"}, importPart{"file", "fr.json", catalogFile(t, "fr", entries...)})
			if got := flashMessage(t, rec); rec.Code != 303 || got != want {
				t.Errorf("flash = %d %q, want %q", rec.Code, got, want)
			}
		}
	})
}
