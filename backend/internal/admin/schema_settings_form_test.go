package admin

import (
	"encoding/json/jsontext"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"net/url"
	"strings"
	"testing"
)

func TestSchemaSettingsFormKeepsTheCrumbLabel(t *testing.T) {
	t.Parallel()

	f := schemaSettingsForm{URLPattern: "/team/{slug}", ArchivePath: "/team", ArchiveCrumbLabel: "Team"}
	raw, errs := f.settingsJSON(adminEnglish(), nil)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	var m map[string]any
	if err := jsonx.Unmarshal(raw, &m); err != nil || m["archive_crumb_label"] != "Team" {
		t.Fatalf("settings = %s (%v)", raw, err)
	}
	if got := settingsFormFrom(raw).ArchiveCrumbLabel; got != "Team" {
		t.Errorf("form reads %q back", got)
	}
	// Emptying the field removes the key.
	f.ArchiveCrumbLabel = ""
	raw, _ = f.settingsJSON(adminEnglish(), raw)
	m = nil
	_ = jsonx.Unmarshal(raw, &m)
	if _, has := m["archive_crumb_label"]; has {
		t.Errorf("an empty label stays in the settings: %s", raw)
	}
}

func TestSchemaSettingsFormEditorRoundTrip(t *testing.T) {
	t.Parallel()

	base := jsontext.Value(`{"overrides":[{"attribute":"format","equals":"report","url_pattern":"/r/{slug}"}]}`)
	raw, errs := schemaSettingsForm{Editor: "post"}.settingsJSON(adminEnglish(), base)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	var m map[string]any
	if err := jsonx.Unmarshal(raw, &m); err != nil || m["editor"] != "post" || m["overrides"] == nil {
		t.Fatalf("settings = %s (%v)", raw, err)
	}
	if got := settingsFormFrom(raw).Editor; got != "post" {
		t.Errorf("form reads %q back", got)
	}
	// Choosing Form removes the key and keeps the rest.
	raw, errs = schemaSettingsForm{}.settingsJSON(adminEnglish(), raw)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	m = nil
	_ = jsonx.Unmarshal(raw, &m)
	if _, has := m["editor"]; has || m["overrides"] == nil {
		t.Errorf("settings after Form = %s", raw)
	}
	if _, errs = (schemaSettingsForm{Editor: "tiptap"}).settingsJSON(adminEnglish(), nil); errs["editor"] == "" {
		t.Errorf("a bad editor value is accepted: %v", errs)
	}
}

func TestSchemaEditBuiltinPostTypeShowsItsEditor(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	sc := c.ents.addSchema(60, "Post", "post", `{"type":"object","properties":{"content":{"type":"string"}}}`, `{}`, true)
	body := c.get(t, "owner-token", "/admin/settings/types/"+sc.ID.String(), "")
	has(t, body, `Post editor (built in)`, `id="editor" name="editor" disabled`)
	lacks(t, body, `<option value="">Form</option>`)
}

func TestSchemaSettingsFormLocaleNeutralRoundTrip(t *testing.T) {
	t.Parallel()

	base := jsontext.Value(`{"x_custom":1}`)
	raw, errs := schemaSettingsForm{LocaleNeutral: true}.settingsJSON(adminEnglish(), base)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	var m map[string]any
	if err := jsonx.Unmarshal(raw, &m); err != nil || m["locale_neutral"] != true || m["x_custom"] != float64(1) {
		t.Fatalf("settings = %s (%v)", raw, err)
	}
	if !settingsFormFrom(raw).LocaleNeutral {
		t.Errorf("form does not read the switch back")
	}
	raw, errs = schemaSettingsForm{}.settingsJSON(adminEnglish(), raw)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	m = nil
	_ = jsonx.Unmarshal(raw, &m)
	if _, has := m["locale_neutral"]; has || m["x_custom"] != float64(1) {
		t.Errorf("settings after uncheck = %s", raw)
	}
}

func TestSchemaSettingsFormLocaleNeutralBuiltinReadOnly(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	sc := c.ents.addSchema(61, "Post", "post", `{"type":"object","properties":{"content":{"type":"string"}}}`, `{"locale_neutral":true}`, true)
	body := c.get(t, "owner-token", "/admin/settings/types/"+sc.ID.String(), "")
	i := strings.Index(body, `name="locale_neutral"`)
	if i < 0 {
		t.Fatalf("no locale_neutral switch in the page")
	}
	if open, shut := strings.LastIndex(body[:i], `<fieldset`), strings.LastIndex(body[:i], `</fieldset>`); open < 0 || shut > open || !strings.Contains(body[open:strings.Index(body[open:], ">")+open], "disabled") {
		t.Errorf("the switch is not inside a disabled fieldset")
	}
	if tag := body[strings.LastIndex(body[:i], "<input"):]; !strings.Contains(tag[:strings.Index(tag, ">")], "checked") {
		t.Errorf("the switch does not reflect the stored setting")
	}
}

func TestSchemaSettingsFormFeedRoundTrip(t *testing.T) {
	t.Parallel()

	base := jsontext.Value(`{"x_custom":1}`)
	raw, errs := schemaSettingsForm{ArchivePath: "/changelog", Feed: true}.settingsJSON(adminEnglish(), base)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	var m map[string]any
	if err := jsonx.Unmarshal(raw, &m); err != nil || m["feed"] != true || m["x_custom"] != float64(1) {
		t.Fatalf("settings = %s (%v)", raw, err)
	}
	if !settingsFormFrom(raw).Feed {
		t.Errorf("form does not read the checkbox back")
	}
	raw, errs = schemaSettingsForm{ArchivePath: "/changelog"}.settingsJSON(adminEnglish(), raw)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	m = nil
	_ = jsonx.Unmarshal(raw, &m)
	if _, has := m["feed"]; has || m["x_custom"] != float64(1) {
		t.Errorf("settings after uncheck = %s", raw)
	}
}

func TestSchemaSettingsFormFeedNeedsArchive(t *testing.T) {
	t.Parallel()

	_, errs := schemaSettingsForm{Feed: true}.settingsJSON(adminEnglish(), jsontext.Value(`{}`))
	if errs["feed"] == "" || errs["url_pattern"] != "" {
		t.Fatalf("errors = %v", errs)
	}
}

func TestSettingsFormKeyFeed(t *testing.T) {
	t.Parallel()

	if got := settingsFormKey(&entity.SettingsError{Field: "feed"}); got != "feed" {
		t.Fatalf("key = %q", got)
	}
}

func TestSchemaSettingsFormFeedHelp(t *testing.T) {
	t.Parallel()

	for archive, want := range map[string]string{
		"/changelog":   "Served at /changelog/feed.xml and /changelog/atom.xml.",
		"/changelog/":  "Served at /changelog/feed.xml and /changelog/atom.xml.",
		" /changelog ": "Served at /changelog/feed.xml and /changelog/atom.xml.",
	} {
		if got := (schemaSettingsForm{ArchivePath: archive}).feedHelp(adminEnglish()); got != want {
			t.Errorf("FeedHelp(%q) = %q, want %q", archive, got, want)
		}
	}
	for _, archive := range []string{"", "/", "  "} {
		got := schemaSettingsForm{ArchivePath: archive}.feedHelp(adminEnglish())
		if !strings.HasPrefix(got, "Set an archive address first.") || strings.ContainsAny(got, "<>") {
			t.Errorf("FeedHelp(%q) = %q, want a plain sentence without a placeholder", archive, got)
		}
	}
}

func TestSchemaEditFeedSwitchStates(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	on := c.ents.addSchema(62, "Log", "log", `{"type":"object","properties":{}}`, `{"url_pattern":"/log/{slug}","archive_path":"/log/","feed":true}`, false)
	body := c.get(t, "owner-token", "/admin/settings/types/"+on.ID.String(), "")
	i := strings.Index(body, `name="feed"`)
	if i < 0 {
		t.Fatal("no feed switch in the page")
	}
	if tag := body[strings.LastIndex(body[:i], "<input"):]; !strings.Contains(tag[:strings.Index(tag, ">")], "checked") {
		t.Errorf("the switch does not reflect the stored setting")
	}
	has(t, body, "Served at /log/feed.xml and /log/atom.xml.")

	off := c.ents.addSchema(63, "Note", "note", `{"type":"object","properties":{}}`, `{"url_pattern":"/note/{slug}","archive_path":"/note"}`, false)
	body = c.get(t, "owner-token", "/admin/settings/types/"+off.ID.String(), "")
	i = strings.Index(body, `name="feed"`)
	if tag := body[strings.LastIndex(body[:i], "<input"):]; strings.Contains(tag[:strings.Index(tag, ">")], "checked") {
		t.Errorf("the switch is checked without the stored setting")
	}
}

func TestSchemaEditFeedErrorShownOnTheField(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	sc := c.ents.addSchema(64, "Log", "log", `{"type":"object","properties":{}}`, `{}`, false)
	rec := c.post("/admin/settings/types/"+sc.ID.String(), url.Values{"name": {"Log"}, "feed": {"true"}})
	if rec.Code != 422 {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	has(t, body, `id="feed-error"`, `aria-describedby="feed-help feed-error"`, "Set an archive address before turning on the feed.")
	lacks(t, body, "settings.archive_path", "Settings.feed")
	i := strings.Index(body, `name="feed"`)
	if tag := body[strings.LastIndex(body[:i], "<input"):]; !strings.Contains(tag[:strings.Index(tag, ">")], "aria-invalid") {
		t.Errorf("the switch is not marked invalid")
	}
}

func TestSettingsMessageFeed(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		err  entity.SettingsError
		want string
	}{
		{entity.SettingsError{Field: "feed", Code: entity.SettingsFeedArchive, Msg: "settings.feed requires settings.archive_path"}, "Set an archive address before turning on the feed."},
		{entity.SettingsError{Field: "feed", Code: entity.SettingsFeedRoot, Msg: "settings.feed needs an archive_path other than /: the feed ..."}, "Use an archive address other than / for the feed."},
		{entity.SettingsError{Field: "feed", Code: entity.SettingsFeedClashArchive, Msg: "settings.feed: the Blog archive already answers at /blog/feed.xml",
			Args: map[string]string{"name": "Blog", "path": "/blog/feed.xml"}}, "The Blog archive already answers at /blog/feed.xml."},
	} {
		if got := settingsMessage(adminEnglish(), &c.err); got != c.want {
			t.Errorf("settingsMessage(%q) = %q, want %q", c.err.Msg, got, c.want)
		}
	}
}
