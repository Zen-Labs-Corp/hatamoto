package admin

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

const textsImportPath = "/admin/settings/locales/texts/import"

func catalogFile(t *testing.T, locale string, entries ...i18n.Entry) string {
	t.Helper()
	b, err := i18n.MarshalFile(i18n.File{Format: 1, Scope: "public", Locale: locale, Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func importTexts(s *seoRig, locale, file string) (code int, body string) {
	parts := []importPart{{"_csrf", "", csrfValue}, {"locale", "", locale}}
	if file != "" {
		parts = append(parts, importPart{"file", "fr.json", file})
	}
	rec := postImport(s.rig, textsImportPath, "owner-token", nil, parts...)
	return rec.Code, rec.Body.String()
}

func TestLocaleTextsImportPageGolden(t *testing.T) {
	s, _ := newLocaleTextsRig(t, textLocales...)
	body := s.get(t, textsImportPath+"?locale=fr")
	for _, want := range []string{`name="file"`, `<option value="fr" selected>`, `enctype="multipart/form-data"`, "Import catalog file"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, " multiple") { // only the first file is imported
		t.Error("the catalog file input takes several files")
	}
	a11yOK(t, body)
	compareGolden(t, "pages/settings-locale-texts-import.html", normalizePage(body))
}

func TestLocaleTextsImportWrites(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	file := catalogFile(t, "fr",
		i18n.Entry{ID: "core.test.hello", Text: "[fr] Hello {name}"},
		i18n.Entry{ID: "core.test.items", Text: "[fr] {n} items", Plural: map[string]string{"one": "{n} item"}})
	parts := []importPart{{"_csrf", "", csrfValue}, {"locale", "", "fr"}, {"file", "fr.json", file}}
	rec := postImport(s.rig, textsImportPath, "owner-token", nil, parts...)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/settings/locales/texts?locale=fr" {
		t.Fatalf("import = %d %s: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if len(st.applied) != 1 || st.applied[0].tag != "fr" || len(st.applied[0].set) != 2 || st.applied[0].clear != nil {
		t.Fatalf("applied = %+v", st.applied)
	}
	if f := savedFlash(rec); !strings.Contains(f, "Imported 2 texts for French.") || !strings.Contains(f, "1 empty or English text kept the saved text.") {
		t.Errorf("flash = %s", f)
	}
	if s.flushed != 1 {
		t.Errorf("page cache cleared %d times, want 1", s.flushed)
	}
	if len(s.events) != 1 || s.events[0].Action != "i18n.import" {
		t.Fatalf("audit = %+v", s.events)
	}
	if j := toJSON(t, s.events[0]); strings.Contains(j, "[fr]") || !strings.Contains(j, `"set":2`) {
		t.Errorf("audit detail = %s", j)
	}
}

func TestLocaleTextsImportRefuses(t *testing.T) {
	var many []i18n.Entry
	for i := range 25 {
		many = append(many, i18n.Entry{ID: fmt.Sprintf("core.nope.n%02d", i), Text: "x"})
	}
	hello := func(text string) []i18n.Entry { return []i18n.Entry{{ID: "core.test.hello", Text: text}} }
	for name, c := range map[string]struct {
		locale, file, want string
	}{
		"format 2":           {"fr", strings.Replace(catalogFile(t, "fr"), `"format": 1`, `"format": 2`, 1), ""},
		"unknown member":     {"fr", `{"format":1,"scope":"public","locale":"fr","entries":[],"extra":1}`, ""},
		"unknown id":         {"fr", catalogFile(t, "fr", i18n.Entry{ID: "core.nope", Text: "x"}), "core.nope"},
		"bad placeholder":    {"fr", catalogFile(t, "fr", hello("[fr] Hello {nam}")...), "core.test.hello"},
		"file for other tag": {"fr", catalogFile(t, "pl", hello("[pl] Hello {name}")...), "This file is for the locale pl."},
		"locale not enabled": {"pl-XX", catalogFile(t, "", hello("[pl] Hello {name}")...), "not configured"},
		"unused plural form": {"fr", catalogFile(t, "fr", i18n.Entry{ID: "core.test.items", Text: "[fr] {n} items", Plural: map[string]string{"few": "[fr] {n} few"}}), "plural form &#34;few&#34; is not used by French"},
		"no file":            {"fr", "", "Choose a catalog file."},
		"over 4 MiB":         {"fr", strings.Repeat(" ", 4<<20+1), "larger than 4 MiB"},
		"25 problems capped": {"fr", catalogFile(t, "fr", many...), "And 5 more problems."},
	} {
		t.Run(name, func(t *testing.T) {
			s, st := newLocaleTextsRig(t, textLocales...)
			code, body := importTexts(s, c.locale, c.file)
			if code != 422 {
				t.Fatalf("status %d, want 422", code)
			}
			if len(st.applied) != 0 || s.flushed != 0 || len(s.events) != 0 {
				t.Error("a refused import saved, audited or cleared the cache")
			}
			if !strings.Contains(body, `class="hm-formerrors`) || !strings.Contains(body, strings.ReplaceAll(c.want, `"`, "&#34;")) {
				t.Errorf("error summary lacks %q", c.want)
			}
			if name == "25 problems capped" && strings.Count(body, "Unknown string id") != 20 {
				t.Errorf("listed %d problems, want 20", strings.Count(body, "Unknown string id"))
			}
			a11yOK(t, body)
		})
	}
}

func TestLocaleTextsImportGuards(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	if rec := s.do("GET", textsImportPath, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d", rec.Code)
	}
	file := catalogFile(t, "fr", i18n.Entry{ID: "core.test.hello", Text: "[fr] Hello {name}"})
	parts := []importPart{{"locale", "", "fr"}, {"file", "fr.json", file}}
	if rec := postImport(s.rig, textsImportPath, "editor-token", nil, parts...); rec.Code != http.StatusForbidden {
		t.Errorf("editor POST = %d", rec.Code)
	}
	if rec := postImport(s.rig, textsImportPath, "owner-token", map[string]string{"X-CSRF-Token": ""}, parts...); rec.Code != http.StatusForbidden {
		t.Errorf("multipart without a CSRF token = %d", rec.Code)
	}
	if len(st.applied) != 0 {
		t.Error("a refused request reached the store")
	}
}

func TestLocaleTextsImportRefusesSeveralFiles(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	f := catalogFile(t, "fr", i18n.Entry{ID: "core.test.hello", Text: "[fr] Hello {name}"})
	rec := postImport(s.rig, textsImportPath, "owner-token", nil,
		importPart{"_csrf", "", csrfValue}, importPart{"locale", "", "fr"},
		importPart{"file", "wrong.json", f}, importPart{"file", "fr.json", f})
	if rec.Code != http.StatusUnprocessableEntity || len(st.applied) != 0 {
		t.Fatalf("two files = %d, Apply calls %d", rec.Code, len(st.applied))
	}
	if !strings.Contains(rec.Body.String(), "Choose one catalog file.") {
		t.Error("no single-file message in the page")
	}
}
