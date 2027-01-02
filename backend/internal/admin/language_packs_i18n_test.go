package admin

import (
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// pseudoPacksFixture is packsFixture for an owner who reads the admin in the
// pseudo pack.
func pseudoPacksFixture(t *testing.T, packs ...LanguagePackInfo) (*ownerRig, *fakeLanguagePacks) {
	t.Helper()
	g, fake := packsFixture(t, packs...)
	g.a.deps.AdminLanguages = shippedLanguages(t)
	g.owner.Language = ptr(i18ntest.PseudoTag)
	return g, fake
}

// packRow is the table row of the pack called name in a Locales tab body.
func packRow(t *testing.T, body, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(body, `<tr id="row-`+name+`">`)
	if !ok {
		t.Fatalf("no row for %s", name)
	}
	row, _, _ := strings.Cut(after, `</tr>`)
	return row
}

var stagedID = regexp.MustCompile(`name="staged" value="([^"]+)"`)

func TestLanguagePacksTableFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	t.Run("table", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPacksFixture(t,
			LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.2.0", Signed: true, Signer: "Custom signer k1", Loaded: true, Public: PackText{Present: true, Available: true, Percent: 100, Outdated: 3}, Admin: PackText{Present: true, Available: true, Used: true, Percent: 40}},
			LanguagePackInfo{Name: "pt", Tag: "pt", Version: "1.0.0", Loaded: true, Public: PackText{Present: true, Available: true, Percent: 50, Outdated: 1}, Admin: PackText{Present: true}},
			LanguagePackInfo{Name: "es-mx", Tag: "es-MX", Version: "0.1.0"},
			LanguagePackInfo{Name: "pl", Tag: "pl", Version: "0.1.0", Unread: true})
		body := localesBody(t, g)
		wantRaw(t, body, `<caption class="hm-visually-hidden">`, escaped("Installed language packs"), `</caption>`)
		wantRaw(t, body, `<thead><tr><th scope="col" class="hm-col-title">`, escaped("Language"), `</th><th scope="col">`, escaped("Version"),
			`</th><th scope="col">`, escaped("Signed by"), `</th><th scope="col">`, escaped("Public text"), `</th><th scope="col">`, escaped("Admin text"), `</th>`)
		outdated := func(n int) string {
			return `</span>` + template.HTMLEscapeString(pl.Plural(msgPackOutdated, n)) + `</span>`
		}

		nl := packRow(t, body, "nl")
		wantRaw(t, nl, `Custom signer k1`)
		wantRaw(t, nl, outdated(3))
		wantRaw(t, nl, `>`, escaped("In use"), `<p class="hm-muted">`, escaped("{percent}% of the admin text", i18n.A("percent", "40")), `</p>`)
		wantRaw(t, nl, `<a role="menuitem" href="/admin/settings/locales/packs/install?name=nl">`, escaped("Update"), `</a>`)
		wantRaw(t, nl, `data-hm-confirm="`, escaped("Core text in {name} falls back to English or your own edits. Your pages are not changed.", i18n.A("name", "Dutch")),
			`" data-hm-confirm-label="`, escaped("Remove pack"), `"`)
		wantRaw(t, nl, `data-hm-danger>`, escaped("Remove"), `</a>`)

		pt := packRow(t, body, "pt")
		wantRaw(t, pt, `</span>`, escaped("Unsigned"), `</span>`)
		wantRaw(t, pt, outdated(1))
		wantRaw(t, pt, `>`, escaped("Not used"), `<p class="hm-muted">`, escaped("None of its admin text matches this version."), `</p>`)

		wantRaw(t, packRow(t, body, "es-mx"), `</span>`, escaped("Not loaded"), `</span>`)
		wantRaw(t, packRow(t, body, "es-mx"), `<p class="hm-muted">`, escaped("English is used instead."), `</p>`)
		wantRaw(t, packRow(t, body, "pl"), `<p class="hm-muted">`, escaped("Could not be read just now."), `</p>`)

		for _, english := range []string{`>Installed language packs<`, `>Signed by</th>`, `>In use<`, `>Not used<`, `>Unsigned</span>`, `>Update</a>`, `3 outdated`, `>Not loaded</span>`} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %q", english)
			}
		}
	})

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPacksFixture(t)
		body := localesBody(t, g)
		wantRaw(t, body, `<p class="hm-empty__title">`, escaped("No language packs"), `</p><p class="hm-muted">`, escaped("Install a pack to show core text of your public pages in another language."), `</p>`)
	})

	t.Run("read error", func(t *testing.T) {
		t.Parallel()
		g, fake := pseudoPacksFixture(t)
		fake.listErr = errors.New("db down")
		body := localesBody(t, g)
		wantRaw(t, body, `<div class="hm-callout__body"><p>`, escaped("The language packs could not be read. Try again in a moment."), `</p>`)
		if strings.Contains(body, "db down") {
			t.Error("the card leaks the cause")
		}
	})
}

func TestLanguagePackPagesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	nl := LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.2.0", Loaded: true}
	fileLine := func(english string, args ...i18n.Arg) string {
		return formError("#language-pack-file", escaped("File"), escaped(english, args...))
	}
	tooLarge := fileLine("The file is larger than 8 MiB. Install larger packs with {command}.", i18n.A("command", "hatamoto package install"))
	downgrade := func(sum LanguagePackSummary) LanguagePackSummary {
		sum.Updating = true
		sum.Confirm = &ConfirmInfo{Downgrade: true, OldVersion: "1.2.0", NewVersion: "1.0.0"}
		return sum
	}

	t.Run("install and update forms", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPacksFixture(t, nl)
		body := g.do("GET", packInstallPath, "owner-token", nil, nil).Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Install a language pack"), ` · `)
		w(`id="language-pack-install-card-title">`, escaped("Install a language pack"), `</h2>`)
		w(`<p class="hm-field__label" id="language-pack-file-label">`, escaped("Package file"), `</p>`)
		w(`<span id="language-pack-file-text">`, escaped("Drop files here, or"), ` <u>`, escaped("browse"), `</u>.</span>`)
		w(`<span class="hm-field__help" id="language-pack-file-help">`, escaped("A language pack (.hmp). Up to 8 MiB. Unsigned packs install only while unsigned packages are allowed under Plugins."), `</span>`)
		w(`<span>`, escaped("Cancel"), `</span></a><button type="submit" class="hm-btn hm-btn--primary"><span>`, escaped("Install"), `</span></button>`)
		for _, english := range []string{`Drop files here, or`, `>Package file</p>`, `<span>Install</span>`} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %q", english)
			}
		}
		body = g.do("GET", packInstallPath+"?name=nl", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<title>`, escaped("Update the {name} language pack", i18n.A("name", "Dutch")), ` · `)
		wantRaw(t, body, `id="language-pack-install-card-title">`, escaped("Update the {name} language pack", i18n.A("name", "Dutch")), `</h2>`)
	})

	t.Run("install refusals", func(t *testing.T) {
		t.Parallel()
		g, fake := pseudoPacksFixture(t, nl)
		fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0"}
		refused := func(parts ...importPart) string {
			t.Helper()
			rec := postPack(g, parts...)
			if rec.Code != 422 {
				t.Fatalf("status %d: %.300s", rec.Code, rec.Body.String())
			}
			return rec.Body.String()
		}
		wantRaw(t, refused(), fileLine("Choose a language pack file."))
		wantRaw(t, refused(filePart(strings.Repeat("a", maxLanguagePackUpload+1))), tooLarge)
		wantRaw(t, refused(filePart(strings.Repeat("a", maxLanguagePackBody+1))), tooLarge)

		fake.sum = LanguagePackSummary{Name: "fr-fr", Tag: "fr-FR", Version: "1.0.0"}
		body := refused(importPart{"name", "", "nl"}, filePart("x"))
		wantRaw(t, body, fileLine("This file is a pack for {name} ({tag}). Choose a pack for {pack}.", i18n.A("name", "French (France)"), i18n.A("tag", "fr-FR"), i18n.A("pack", "nl")))
		wantRaw(t, body, `<title>`, escaped("Update the {name} language pack", i18n.A("name", "Dutch")), ` · `)

		fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0"}
		fake.inspectErr = fmt.Errorf("p: %w", &i18n.FormatError{Got: 3, Min: 1, Max: 1})
		wantRaw(t, refused(filePart("x")), fileLine("This pack is written for catalog format {got}. This core reads format {min}.", i18n.A("got", "3"), i18n.A("min", "1")))
		fake.inspectErr = fmt.Errorf("p: %w", &i18n.FormatError{Got: 3, Min: 1, Max: 2})
		wantRaw(t, refused(filePart("x")), fileLine("This pack is written for catalog format {got}. This core reads formats {min} to {max}.", i18n.A("got", "3"), i18n.A("min", "1"), i18n.A("max", "2")))

		// The package manager's own sentence is English data after the label.
		fake.inspectErr = &Refusal{Msg: "signer not trusted"}
		wantRaw(t, refused(filePart("x")), escaped("File")+`: Signer not trusted.`)

		fake.inspectErr = nil
		fake.sum = downgrade(LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0"})
		for range stagedMax {
			if rec := postPack(g, filePart("x")); rec.Code != 200 {
				t.Fatalf("confirm step = %d", rec.Code)
			}
		}
		wantRaw(t, refused(filePart("x")), fileLine("Too many pending installs. Finish or cancel the ones you started, or wait a few minutes."))
	})

	t.Run("confirm step", func(t *testing.T) {
		t.Parallel()
		g, fake := pseudoPacksFixture(t, nl)
		fake.sum = downgrade(LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0"})
		fake.sum.Confirm.SignerChange, fake.sum.Confirm.OldSigner = true, "k1"
		rec := postPack(g, importPart{"name", "", "nl"}, filePart("x"))
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("confirm step = %d", rec.Code)
		}
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Replace the {name} language pack?", i18n.A("name", "Dutch")), ` · `)
		w(`<p class="hm-callout__title">`, escaped("This replaces the installed pack"), `</p>`)
		w(`<p>`, escaped("Version {new} is not newer than the installed {old}.", i18n.A("new", "1.0.0"), i18n.A("old", "1.2.0")), `</p>`)
		w(`<p>`, escaped("It is signed by {new}, not by the signer of the installed pack ({old}).", i18n.A("new", i18ntest.Pseudo("nobody (unsigned)")), i18n.A("old", "k1")), `</p>`)
		w(`<span>`, escaped("I understand and want to replace the installed pack."), `</span>`)
		w(`<span>`, escaped("Cancel"), `</span></a><button type="submit" class="hm-btn hm-btn--danger"><span>`, escaped("Replace pack"), `</span>`)

		fake.sum.Confirm.OldSigner, fake.sum.Confirm.NewSigner = "", "k2"
		wantRaw(t, postPack(g, filePart("x")).Body.String(), `<p>`,
			escaped("It is signed by {new}, not by the signer of the installed pack ({old}).", i18n.A("new", "k2"), i18n.A("old", i18ntest.Pseudo("nobody (unsigned)"))), `</p>`)

		confirmPath := "/admin/settings/locales/packs/confirm"
		staged := stagedID.FindStringSubmatch(body)[1]
		rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "name": {"nl"}}, nil)
		if rec.Code != 422 {
			t.Fatalf("unticked = %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), formError("#confirm", escaped("Confirm"), escaped("Tick the box to replace the installed pack.")))
		staged = stagedID.FindStringSubmatch(rec.Body.String())[1]

		rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "confirm": {"1"}, "name": {"nl"}}, nil)
		if want := pl.T(msgPackUpdated, i18n.A("name", "Dutch"), i18n.A("version", "1.0.0")); rec.Code != 303 || flashMessage(t, rec) != want {
			t.Errorf("updated flash = %d %q, want %q", rec.Code, flashMessage(t, rec), want)
		}
		rec = g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "confirm": {"1"}}, nil)
		if rec.Code != 410 {
			t.Fatalf("a used id = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Install expired", "Upload the pack again.")
		wantRaw(t, rec.Body.String(), `<span>`, escaped("Back to locales"), `</span>`)

		rec = badForm(g.rig, confirmPath)
		if rec.Code != 400 {
			t.Fatalf("bad form = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Bad request", "The form could not be read.")
	})

	t.Run("install flashes and errors", func(t *testing.T) {
		t.Parallel()
		g, fake := pseudoPacksFixture(t)
		fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.2.0"}
		rec := postPack(g, filePart("x"))
		if want := pl.T(msgPackInstalled, i18n.A("name", "Dutch"), i18n.A("version", "1.2.0")); rec.Code != 303 || flashMessage(t, rec) != want {
			t.Errorf("installed flash = %d %q, want %q", rec.Code, flashMessage(t, rec), want)
		}

		rec = g.do("POST", packInstallPath, "owner-token", nil, map[string]string{"Content-Type": "multipart/form-data; boundary=x"})
		if rec.Code != 400 {
			t.Fatalf("bad form = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Bad request", "The form could not be read. Nothing was installed.")

		fake.installErr = errors.New("db down")
		rec = postPack(g, filePart("x"))
		if rec.Code != 500 || strings.Contains(rec.Body.String(), "db down") {
			t.Fatalf("server error = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The language pack could not be installed.")

		fake.listErr = errors.New("db down")
		rec = g.do("GET", packInstallPath+"?name=nl", "owner-token", nil, nil)
		if rec.Code != 500 {
			t.Fatalf("list error = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The language packs could not be read.")

		g.a.deps.Growth.LanguagePacks = nil
		rec = g.do("GET", packInstallPath, "owner-token", nil, nil)
		if rec.Code != 503 {
			t.Fatalf("no pack admin = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Not available", "Language packs is not available on this server.")
	})

	t.Run("remove", func(t *testing.T) {
		t.Parallel()
		g, fake := pseudoPacksFixture(t, nl)
		const removePath = "/admin/settings/locales/packs/remove/"
		body := g.do("GET", removePath+"nl", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<title>`, escaped("Remove the {name} language pack?", i18n.A("name", "Dutch")), ` · `)
		wantRaw(t, body, `<div class="hm-card__body"><p>`, escaped("Core text in {name} falls back to English or your own edits. Your pages are not changed.", i18n.A("name", "Dutch")), `</p></div>`)
		wantRaw(t, body, `<span>`, escaped("Remove pack"), `</span></button>`)

		rec := g.do("GET", removePath+"zz", "owner-token", nil, nil)
		if rec.Code != 404 {
			t.Fatalf("unknown = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Not found", "No language pack of that name is installed.")

		fake.removeErr = &Refusal{Msg: "pack is in use"}
		rec = g.do("POST", removePath+"nl", "owner-token", url.Values{}, nil)
		if rec.Code != 422 {
			t.Fatalf("refusal = %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), `<h1 class="hm-empty__title">`, escaped("Not removed"), `</h1><p class="hm-muted">Pack is in use.</p>`)
		wantRaw(t, rec.Body.String(), `<span>`, escaped("Back to locales"), `</span>`)

		fake.removeErr = errors.New("db down")
		rec = g.do("POST", removePath+"nl", "owner-token", url.Values{}, nil)
		if rec.Code != 500 {
			t.Fatalf("server error = %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The language pack could not be removed.")

		fake.removeErr = nil
		rec = g.do("POST", removePath+"nl", "owner-token", url.Values{}, nil)
		if want := pl.T(msgPackRemoved, i18n.A("name", "Dutch")); rec.Code != 303 || flashMessage(t, rec) != want {
			t.Errorf("removed flash = %d %q, want %q", rec.Code, flashMessage(t, rec), want)
		}
	})
}

func TestLanguagePackPagesEnglish(t *testing.T) {
	t.Parallel()

	t.Run("table", func(t *testing.T) {
		t.Parallel()
		g, _ := packsFixture(t, LanguagePackInfo{Name: "pt", Tag: "pt", Version: "1.0.0", Loaded: true, Public: PackText{Present: true, Available: true, Percent: 50, Outdated: 1}})
		wantRaw(t, packRow(t, localesBody(t, g), "pt"), `</span>1 outdated</span>`)
	})

	t.Run("install", func(t *testing.T) {
		t.Parallel()
		g, fake := packsFixture(t, LanguagePackInfo{Name: "nl", Tag: "nl", Version: "1.2.0", Loaded: true})
		body := postPack(g, filePart(strings.Repeat("a", maxLanguagePackUpload+1))).Body.String()
		wantRaw(t, body, `File: The file is larger than 8 MiB. Install larger packs with hatamoto package install.</a>`)
		wantRaw(t, g.do("GET", packInstallPath, "owner-token", nil, nil).Body.String(), `<span id="language-pack-file-text">Drop files here, or <u>browse</u>.</span>`)

		fake.sum = LanguagePackSummary{Name: "nl", Tag: "nl", Version: "1.0.0", Updating: true,
			Confirm: &ConfirmInfo{Downgrade: true, SignerChange: true, OldVersion: "1.2.0", NewVersion: "1.0.0", OldSigner: "k1"}}
		body = postPack(g, filePart("x")).Body.String()
		wantRaw(t, body, `<p>It is signed by nobody (unsigned), not by the signer of the installed pack (k1).</p>`)
		wantRaw(t, body, `<span>Replace pack</span>`)

		confirmPath := "/admin/settings/locales/packs/confirm"
		staged := stagedID.FindStringSubmatch(body)[1]
		if rec := g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "confirm": {"1"}}, nil); rec.Code != 303 {
			t.Fatalf("confirmed = %d", rec.Code)
		}
		rec := g.do("POST", confirmPath, "owner-token", url.Values{"staged": {staged}, "confirm": {"1"}}, nil)
		wantRaw(t, rec.Body.String(), `<h1 class="hm-empty__title">Install expired</h1><p class="hm-muted">Upload the pack again.</p>`)
		wantRaw(t, rec.Body.String(), `<span>Back to locales</span>`)
	})
}
