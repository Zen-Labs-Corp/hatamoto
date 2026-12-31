package admin

import (
	"encoding/json/jsontext"
	"html"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/urlpattern"
)

func TestSchemaSettingsErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	pseudoDefault(t, c.rig)
	path := "/admin/settings/types/" + fid(1).String()
	post := func(change func(url.Values)) string {
		t.Helper()
		rec := c.post(path, schemaPost(c, change))
		if rec.Code != 422 {
			t.Fatalf("status = %d, want 422", rec.Code)
		}
		return rec.Body.String()
	}
	p := i18ntest.Pseudo

	body := post(func(f url.Values) { f.Set("archive_path", "/blog"); f.Set("archive_title", strings.Repeat("x", 201)) })
	if want := i18n.Format(p("Settings.{key} must be at most {n} characters."), i18n.A("key", "archive_title"), i18n.N(200)); !strings.Contains(body, want) {
		t.Errorf("missing the too-long message %q", want)
	}
	body = post(func(f url.Values) { f.Set("term_set_url", "glossary") })
	if want := html.EscapeString(p("Settings.term_set_url must start with '/' or be an http(s) URL.")); !strings.Contains(body, want) {
		t.Errorf("missing the term set URL message %q", want)
	}
	body = post(func(f url.Values) { f.Set("modified_from", "9 bad") })
	if want := i18n.Format(p("Settings.{key} is not a valid attribute key."), i18n.A("key", "modified_from")); !strings.Contains(body, want) {
		t.Errorf("missing the attribute key message %q", want)
	}

	// Rules the fake store cannot produce, worded straight from their code.
	l := c.a.requestLocalizer(httptest.NewRequest("GET", "/admin", nil))
	quoted := func(s string) string { return strconv.Quote(s) }
	for _, tc := range []struct {
		err  entity.SettingsError
		want string
	}{
		{entity.SettingsError{Code: entity.SettingsTooLong, Args: map[string]string{"key": "archive_title", "max": "1"}},
			i18n.Format(p("Settings.{key} must be at most {n} character."), i18n.A("key", "archive_title"), i18n.N(1))},
		{entity.SettingsError{Code: entity.SettingsEditorPerson, Args: map[string]string{"editor": quoted("post")}},
			i18n.Format(p("Settings.editor {editor} cannot be used for the person type, which has its own form."), i18n.A("editor", `"post"`))},
		{entity.SettingsError{Code: entity.SettingsEditorContent, Args: map[string]string{"editor": quoted("post")}},
			i18n.Format(p("Settings.editor {editor} needs the schema to declare a string property named content."), i18n.A("editor", `"post"`))},
		{entity.SettingsError{Code: entity.SettingsNodeSwitch, Args: map[string]string{"key": "emit_webpage", "on": quoted("on"), "off": quoted("off")}},
			i18n.Format(p("Settings.{key} must be empty, {on} or {off}."), i18n.A("key", "emit_webpage"), i18n.A("on", `"on"`), i18n.A("off", `"off"`))},
		{entity.SettingsError{Field: "feed", Code: entity.SettingsFeedClashFeed, Args: map[string]string{"name": "Blog", "path": "/b/feed.xml"}},
			i18n.Format(p("The {name} feed already answers at {path}."), i18n.A("name", "Blog"), i18n.A("path", "/b/feed.xml"))},
		{entity.SettingsError{Field: "feed", Code: entity.SettingsFeedClashArchive, Args: map[string]string{"name": "Blog", "path": "/b/feed.xml"}},
			i18n.Format(p("The {name} archive already answers at {path}."), i18n.A("name", "Blog"), i18n.A("path", "/b/feed.xml"))},
		{entity.SettingsError{Field: "feed", Code: entity.SettingsFeedClashEntry, Args: map[string]string{"path": "/feed.xml"}},
			i18n.Format(p("An entry or page already answers at {path}."), i18n.A("path", "/feed.xml"))},
	} {
		if got := settingsMessage(l, &tc.err); got != tc.want {
			t.Errorf("%s: settingsMessage = %q, want %q", tc.err.Code, got, tc.want)
		}
	}
	// A rule without a code passes through in English.
	if got := settingsMessage(l, &entity.SettingsError{Field: "aliases", Msg: "settings.aliases[0] is empty"}); got != "Settings.aliases[0] is empty." {
		t.Errorf("code-less error = %q", got)
	}
}

func TestSchemaPatternErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c, func(f url.Values) { f.Set("url_pattern", "/x/{year}") }))
	if rec.Code != 422 {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	wantOwn(t, rec.Body.String(), control, "Must contain {slug} or {path}.")

	prev := c.do("GET", "/admin/settings/types/preview-pattern?url_pattern=x", "owner-token", nil, nil).Body.String()
	if want := html.EscapeString(i18ntest.Pseudo("Must start with '/'.")); !strings.Contains(prev, want) {
		t.Errorf("preview = %q, want it to hold %q", prev, want)
	}

	l := c.a.requestLocalizer(httptest.NewRequest("GET", "/admin", nil))
	p := i18ntest.Pseudo
	for in, want := range map[string]string{
		"x":                     p("Must start with '/'."),
		"/":                     p("Must contain {slug} or {path}."),
		"/a//{slug}":            p("Empty segment."),
		"/a{b}/{slug}":          i18n.Format(p("Segment {segment}: tokens must be a whole segment and one of {parent}, {slug}, {path}, {year}, {month}, {day}."), i18n.A("segment", `"a{b}"`)),
		"/{year}/{year}/{slug}": i18n.Format(p("Duplicate token {token}."), i18n.A("token", "{year}")),
		"/{slug}/a":             i18n.Format(p("{token} must be the last segment."), i18n.A("token", "{slug}")),
		"/{parent}/{path}":      p("{parent} is redundant with {path}."),
	} {
		_, err := urlpattern.Parse(in)
		if got := patternMessage(l, err); got != want {
			t.Errorf("patternMessage(%q) = %q, want %q", in, got, want)
		}
	}
	// {slug} and {path} together cannot come out of Parse (the first is
	// refused as not last), so its code is worded from a hand-made error.
	if got := patternMessage(l, &urlpattern.PatternError{Code: urlpattern.PatternSlugAndPath}); got != p("Use {slug} or {path}, not both.") {
		t.Errorf("slug_and_path = %q", got)
	}
}

// The English wording is what the plain error text read before codes: the same
// sentence, stop and capital included.
func TestSettingsAndPatternMessagesKeepEnglish(t *testing.T) {
	t.Parallel()

	today := func(err error) string { // the pre-code derivation
		msg := strings.TrimPrefix(err.Error(), entity.ErrInvalidSchema.Error()+": ")
		if i := strings.Index(msg, `": `); i >= 0 && strings.HasPrefix(err.Error(), "invalid url pattern") {
			msg = msg[i+3:]
		}
		return sentence(msg)
	}
	for _, in := range []string{"x", "/", "/a//{slug}", "/a{b}/{slug}", "/{year}/{year}/{slug}", "/{slug}/a", "/{slug}/{path}", "/{parent}/{path}", "/x/{year}"} {
		_, err := urlpattern.Parse(in)
		if got, want := patternMessage(adminEnglish(), err), today(err); got != want {
			t.Errorf("pattern %q: %q, want %q", in, got, want)
		}
	}

	long := strings.Repeat("x", 501)
	const groups = `"archive_path":"/i","archive_groups":{"attribute":"sort","divisor":1000,"path":"v{n}"`
	for _, raw := range []string{
		`{"archive_title":"` + long + `"}`, `{"archive_crumb_label":"` + long + `"}`, `{"archive_description":"` + long + `"}`,
		`{` + groups + `,"title":"` + long + `"}}`, `{` + groups + `,"description":"` + long + `"}}`,
		`{"modified_from":"9 bad"}`, `{"author_from":"9 bad"}`, `{"term_set_url":"glossary"}`, `{"emit_webpage":"maybe"}`, `{"emit_breadcrumb":"maybe"}`,
	} {
		err := entity.ValidateSchemaSettingsForWrite(jsontext.Value(raw))
		if err == nil {
			t.Errorf("%s: no error", raw)
			continue
		}
		if got, want := settingsMessage(adminEnglish(), err), today(err); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	withContent := jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"}}}`)
	for _, err := range []error{
		entity.ValidateEditorSetting(entity.PersonSchemaSlug, withContent, jsontext.Value(`{"editor":"post"}`)),
		entity.ValidateEditorSetting("guide", jsontext.Value(`{}`), jsontext.Value(`{"editor":"post"}`)),
	} {
		if got, want := settingsMessage(adminEnglish(), err), today(err); got != want {
			t.Errorf("editor: %q, want %q", got, want)
		}
	}
	// the feed rules read as plain sentences, not as the stored setting
	for raw, want := range map[string]string{
		`{"feed":true}`:                      "Set an archive address before turning on the feed.",
		`{"archive_path":"/i","feed":"yes"}`: "Turn the feed on or off.",
	} {
		if got := settingsMessage(adminEnglish(), entity.ValidateSchemaSettingsForWrite(jsontext.Value(raw))); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}
