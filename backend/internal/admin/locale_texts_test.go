package admin

import (
	"context"
	"encoding/base64"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

type appliedTexts struct {
	tag   string
	set   map[string]string
	clear []string
}

// fakeI18n is the override store on a map; Apply validates like the store.
type fakeI18n struct {
	cat     *i18n.Catalog
	stored  map[string]map[string]string // tag -> key -> text
	applied []appliedTexts
}

func (f *fakeI18n) Catalog() *i18n.Catalog { return f.cat }

func (f *fakeI18n) List(_ context.Context, l string) (map[string]string, error) {
	return maps.Clone(f.stored[l]), nil
}

func (f *fakeI18n) Apply(_ context.Context, l string, set map[string]string, clear []string) error {
	for k, v := range set {
		if err := f.cat.CheckOverride(k, v); err != nil {
			return err
		}
	}
	f.applied = append(f.applied, appliedTexts{l, maps.Clone(set), clear})
	return nil
}

func testCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	cat, err := i18n.NewCatalog(
		i18n.Entry{ID: "core.test.hello", Text: "Hello {name}"},
		i18n.Entry{ID: "core.test.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

var textLocales = []siteconfig.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr", Hidden: true}, {Tag: "pl", Segment: "pl"}}

func newLocaleTextsRig(t *testing.T, locales ...siteconfig.LocaleEntry) (*seoRig, *fakeI18n) {
	t.Helper()
	s := newSEORig(t, newFakeSEO())
	site := newFakeSite("Acme Site")
	site.cfg.Language = "en"
	site.cfg.Locales = locales
	s.a.deps.Site = site
	st := &fakeI18n{cat: testCatalog(t), stored: map[string]map[string]string{}}
	s.a.deps.I18n = st
	return s, st
}

// savedFlash is the message of the flash cookie a response set.
func savedFlash(rec *httptest.ResponseRecorder) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == flashCookie {
			p, _, _ := strings.Cut(c.Value, ".")
			raw, _ := base64.RawURLEncoding.DecodeString(p)
			return string(raw)
		}
	}
	return ""
}

func TestLocaleTextsPageListsCatalog(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello {name}"}
	body := s.get(t, "/admin/settings/locales/texts?locale=fr")
	for _, want := range []string{
		"core.test.hello", "Hello {name}", `name="t_core.test.hello"`, `value="[fr] Hello {name}"`,
		`aria-label="Locale"`, "Import catalog file", "Leave a text blank to show the English text",
		"French: core.test.hello", "Polish",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	a11yOK(t, body)
	compareGolden(t, "pages/settings-locale-texts.html", normalizePage(body))
}

func TestLocaleTextsPluralRows(t *testing.T) {
	s, _ := newLocaleTextsRig(t, textLocales...)
	pl := s.get(t, "/admin/settings/locales/texts?locale=pl")
	for _, k := range []string{"core.test.items", "core.test.items:one", "core.test.items:few", "core.test.items:many"} {
		if !strings.Contains(pl, `name="t_`+k+`"`) {
			t.Errorf("pl lacks a row for %s", k)
		}
	}
	fr := s.get(t, "/admin/settings/locales/texts?locale=fr")
	if !strings.Contains(fr, `name="t_core.test.items:one"`) || strings.Contains(fr, `name="t_core.test.items:few"`) {
		t.Error("fr rows are not one and other only")
	}
}

func TestLocaleTextsLocaleChoice(t *testing.T) {
	s, _ := newLocaleTextsRig(t, textLocales...)
	body := s.get(t, "/admin/settings/locales/texts")
	if !strings.Contains(body, `<input type="hidden" name="locale" value="fr">`) {
		t.Error("the first non-default locale is not open")
	}
	if !strings.Contains(s.get(t, "/admin/settings/locales/texts?locale=xx"), `name="locale" value="fr"`) {
		t.Error("an unknown ?locale= did not fall back")
	}
	single, _ := newLocaleTextsRig(t)
	body = single.get(t, "/admin/settings/locales/texts")
	if !strings.Contains(body, `name="locale" value="en"`) || strings.Contains(body, `aria-label="Locale"`) {
		t.Error("a single-locale site shows en and no tabs")
	}
}

func TestLocaleTextsSaveSetsAndClears(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello {name}", "core.test.items:one": "[fr] {n} item"}
	rec := s.do("POST", "/admin/settings/locales/texts", "owner-token", url.Values{
		"locale": {"fr"}, "t_core.test.items": {" [fr] {n} items "}, "t_core.test.items:one": {""},
		"t_core.test.hello": {"[fr] Hello {name}"}, "orig_t_core.test.hello": {"[fr] Hello {name}"},
		"orig_t_core.test.items": {""}, "orig_t_core.test.items:one": {"[fr] {n} item"},
	}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/settings/locales/texts?locale=fr" {
		t.Fatalf("save = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(st.applied) != 1 {
		t.Fatalf("Apply calls = %d", len(st.applied))
	}
	got := st.applied[0]
	if got.tag != "fr" || len(got.set) != 1 || got.set["core.test.items"] != "[fr] {n} items" ||
		len(got.clear) != 1 || got.clear[0] != "core.test.items:one" {
		t.Errorf("applied = %+v (core.test.hello was not posted and must stay)", got)
	}
	if !strings.Contains(savedFlash(rec), "Language texts saved.") {
		t.Errorf("flash = %s", savedFlash(rec))
	}
	if s.flushed != 1 {
		t.Errorf("page cache cleared %d times, want 1", s.flushed)
	}
	if len(s.events) != 1 || s.events[0].Action != "i18n.texts" {
		t.Fatalf("audit = %+v", s.events)
	}
	if j := toJSON(t, s.events[0]); strings.Contains(j, "[fr]") || !strings.Contains(j, `"set":1`) || !strings.Contains(j, `"cleared":1`) {
		t.Errorf("audit detail = %s", j)
	}

	// Same as stored (and a blank for a row that is not stored): nothing to do.
	st.applied = nil
	st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello {name}"}
	rec = s.do("POST", "/admin/settings/locales/texts", "owner-token", url.Values{
		"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello {name}"}, "t_core.test.items": {""},
		"t_core.test.items:one": {"{n} item"}, // equal to English, not stored
	}, nil)
	if rec.Code != 303 || len(st.applied) != 0 || s.flushed != 1 || len(s.events) != 1 {
		t.Errorf("no-op save: code %d, applied %d, flushed %d, events %d", rec.Code, len(st.applied), s.flushed, len(s.events))
	}
	if !strings.Contains(savedFlash(rec), "No changes to save.") {
		t.Errorf("flash = %s", savedFlash(rec))
	}
}

// The page posts every row with its loaded value; a row the owner did not touch
// must not revert what someone else saved since.
func TestLocaleTextsSaveStalePageKeepsNewerValues(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello newer {name}"}
	rec := s.do("POST", "/admin/settings/locales/texts", "owner-token", url.Values{
		"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello old {name}"}, "orig_t_core.test.hello": {"[fr] Hello old {name}"},
		"t_core.test.items": {"[fr] {n} items"}, "orig_t_core.test.items": {""},
		"t_core.test.items:one": {""}, "orig_t_core.test.items:one": {""},
	}, nil)
	if rec.Code != 303 || len(st.applied) != 1 {
		t.Fatalf("save = %d, Apply calls %d", rec.Code, len(st.applied))
	}
	got := st.applied[0]
	if _, touched := got.set["core.test.hello"]; touched || len(got.clear) != 0 || got.set["core.test.items"] != "[fr] {n} items" {
		t.Errorf("applied = %+v, want only core.test.items set", got)
	}

	// Nothing edited at all: the newer value is neither reverted nor cleared.
	st.applied = nil
	rec = s.do("POST", "/admin/settings/locales/texts", "owner-token", url.Values{
		"locale": {"fr"}, "t_core.test.hello": {""}, "orig_t_core.test.hello": {""},
	}, nil)
	if rec.Code != 303 || len(st.applied) != 0 {
		t.Errorf("untouched blank row: code %d, applied %+v", rec.Code, st.applied)
	}
}

func TestLocaleTextsSaveRefusesConflictingRow(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello newer {name}"}
	rec := s.do("POST", "/admin/settings/locales/texts", "owner-token", url.Values{
		"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello mine {name}"}, "orig_t_core.test.hello": {"[fr] Hello old {name}"},
		"t_core.test.items": {"[fr] {n} items"}, "orig_t_core.test.items": {""},
	}, nil)
	if rec.Code != 422 || len(st.applied) != 0 {
		t.Fatalf("conflict = %d, Apply calls %d", rec.Code, len(st.applied))
	}
	if !strings.Contains(rec.Body.String(), "changed by someone else") {
		t.Errorf("no conflict message in %s", rec.Body.String())
	}
}

// pageFields reads the named inputs of a rendered page as a browser would post them.
func pageFields(t *testing.T, body string) url.Values {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "input" {
			var name, val string
			for _, at := range n.Attr {
				switch at.Key {
				case "name":
					name = at.Val
				case "value":
					val = at.Val
				}
			}
			if name != "" {
				form.Add(name, val)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return form
}

// A refused save re-renders the page's own baseline: posting that form again must
// neither revert untouched rows nor let the conflicting row overwrite the newer text.
func TestLocaleTextsRefusedPageResubmitKeepsNewerValues(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	const path = "/admin/settings/locales/texts"
	st.stored["fr"] = map[string]string{
		"core.test.hello": "[fr] Hello newer {name}",
		"core.test.items": "[fr] {n} newer items",
	}
	rec := s.do("POST", path, "owner-token", url.Values{
		"locale":            {"fr"},
		"t_core.test.hello": {"[fr] Hello mine {name}"}, "orig_t_core.test.hello": {"[fr] Hello old {name}"},
		"t_core.test.items": {"[fr] {n} old items"}, "orig_t_core.test.items": {"[fr] {n} old items"},
	}, nil)
	if rec.Code != 422 || len(st.applied) != 0 {
		t.Fatalf("conflict = %d, Apply calls %d", rec.Code, len(st.applied))
	}
	form := pageFields(t, rec.Body.String())
	form.Set("locale", "fr")
	if got := form.Get("t_core.test.items"); got != "[fr] {n} newer items" {
		t.Fatalf("untouched row re-rendered as %q, want the stored text", got)
	}
	// Edit the conflicting row again: still refused.
	form.Set("t_core.test.hello", "[fr] Hello mine again {name}")
	rec = s.do("POST", path, "owner-token", form, nil)
	if rec.Code != 422 || len(st.applied) != 0 {
		t.Fatalf("second post = %d, Apply calls %d (applied %+v)", rec.Code, len(st.applied), st.applied)
	}
	// The page as rendered again still carries the old baseline: refused, nothing reverted.
	form = pageFields(t, rec.Body.String())
	form.Set("locale", "fr")
	if rec = s.do("POST", path, "owner-token", form, nil); rec.Code != 422 || len(st.applied) != 0 {
		t.Errorf("third post = %d, applied %+v", rec.Code, st.applied)
	}
}

// The other writer saved the very text this page posts: no conflict, nothing to write.
func TestLocaleTextsSaveSameTextIsNoConflict(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	st.stored["fr"] = map[string]string{"core.test.hello": "[fr] Hello same {name}"}
	rec := s.do("POST", "/admin/settings/locales/texts", "owner-token", url.Values{
		"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello same {name}"}, "orig_t_core.test.hello": {"[fr] Hello old {name}"},
	}, nil)
	if rec.Code != 303 || len(st.applied) != 0 {
		t.Errorf("same text = %d, Apply calls %d", rec.Code, len(st.applied))
	}
}

func TestLocaleTextsSaveRefuses(t *testing.T) {
	for name, form := range map[string]url.Values{
		"unknown key":         {"locale": {"fr"}, "t_core.nope": {"x"}},
		"unused plural form":  {"locale": {"fr"}, "t_core.test.items:few": {"[fr] {n}"}},
		"unknown placeholder": {"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello {nam}"}},
		"missing placeholder": {"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello"}},
		"markup":              {"locale": {"fr"}, "t_core.test.hello": {"<b>Hello {name}</b>"}},
		"ampersand":           {"locale": {"fr"}, "t_core.test.hello": {"R&D {name}"}},
		"control char":        {"locale": {"fr"}, "t_core.test.hello": {"a\x01 {name}"}},
		"over length":         {"locale": {"fr"}, "t_core.test.hello": {"{name}" + strings.Repeat("a", 1001)}},
		"unknown locale":      {"locale": {"pl-XX"}, "t_core.test.hello": {"[pl] Hello {name}"}},
		"missing locale":      {"t_core.test.hello": {"[pl] Hello {name}"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, st := newLocaleTextsRig(t, textLocales...)
			rec := s.do("POST", "/admin/settings/locales/texts", "owner-token", form, nil)
			if rec.Code != 422 {
				t.Fatalf("status %d, want 422", rec.Code)
			}
			if len(st.applied) != 0 || s.flushed != 0 || len(s.events) != 0 {
				t.Error("a refused post saved, audited or cleared the cache")
			}
			if !strings.Contains(rec.Body.String(), `class="hm-formerrors`) {
				t.Error("no error summary in the page")
			}
			a11yOK(t, rec.Body.String())
		})
	}
}

func TestLocaleTextsGuards(t *testing.T) {
	s, st := newLocaleTextsRig(t, textLocales...)
	form := url.Values{"locale": {"fr"}, "t_core.test.hello": {"[fr] Hello {name}"}}
	const path = "/admin/settings/locales/texts"
	if rec := s.do("GET", path, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d", rec.Code)
	}
	if rec := s.do("POST", path, "editor-token", form, nil); rec.Code != 403 {
		t.Errorf("editor POST = %d", rec.Code)
	}
	if rec := s.do("GET", path, "", nil, nil); rec.Code != http.StatusSeeOther {
		t.Errorf("anonymous GET = %d", rec.Code)
	}
	if rec := s.do("POST", path, "owner-token", form, map[string]string{"X-CSRF-Token": ""}); rec.Code != 403 {
		t.Errorf("POST without a CSRF token = %d", rec.Code)
	}
	if len(st.applied) != 0 {
		t.Error("a refused request reached the store")
	}
	s.a.deps.I18n = nil
	if rec := s.do("GET", path, "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("GET without a store = %d", rec.Code)
	}
	if rec := s.do("POST", path, "owner-token", form, nil); rec.Code != 503 {
		t.Errorf("POST without a store = %d", rec.Code)
	}
}
