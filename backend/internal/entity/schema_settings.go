package entity

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/urlpattern"
)

// SchemaURLOverride swaps the URL pattern (and sitemap group) for entities
// whose attribute `Attribute` equals `Equals`.
type SchemaURLOverride struct {
	Attribute    string `json:"attribute"`
	Equals       string `json:"equals"`
	URLPattern   string `json:"url_pattern"`
	SitemapGroup string `json:"sitemap_group,omitempty"`
}

// SchemaSitemapSettings tunes sitemap output for a schema.
type SchemaSitemapSettings struct {
	Priority   *float64 `json:"priority,omitempty"`
	ChangeFreq string   `json:"changefreq,omitempty"`
	Exclude    bool     `json:"exclude,omitzero"`
}

// SchemaURLSettings is the typed view of EntitySchema.Settings. All keys are
// optional; unknown keys are ignored so a site may carry extra data.
type SchemaURLSettings struct {
	URLPattern   string                `json:"url_pattern,omitempty"`
	ArchivePath  string                `json:"archive_path,omitempty"`
	SitemapGroup string                `json:"sitemap_group,omitempty"`
	Aliases      []string              `json:"aliases,omitempty"`
	Overrides    []SchemaURLOverride   `json:"overrides,omitempty"`
	Sitemap      SchemaSitemapSettings `json:"sitemap"`
	SectionPages bool                  `json:"section_pages,omitzero"`
	// ArchiveTitle and ArchiveDescription override the archive page heading
	// and meta description (see MaxArchiveTitleLen / MaxArchiveDescriptionLen).
	ArchiveTitle       string `json:"archive_title,omitempty"`
	ArchiveDescription string `json:"archive_description,omitempty"`
	// ArchiveCrumbLabel is the section label in an entity's breadcrumb; it
	// falls back to ArchiveTitle, then the schema name.
	ArchiveCrumbLabel string `json:"archive_crumb_label,omitempty"`
	// SchemaOrgType is the JSON-LD @type for entities of schemas that have no
	// x-schema-org annotations and no plugin builder. Must be one of
	// AllowedSchemaOrgTypes (checked on write only). Types that require
	// fields the generic document cannot supply (FAQPage, Product, Event) are
	// excluded; use annotations or a plugin builder for those.
	SchemaOrgType string `json:"schema_org_type,omitempty"`
	// ArticleType is the @type of Article-family documents of this schema
	// (one of AllowedArticleTypes, checked on write only).
	ArticleType string `json:"article_type,omitempty"`
	// FAQFromContent turns FAQPage extraction from the entry body on or off;
	// absent means on.
	FAQFromContent *bool `json:"faq_from_content,omitempty"`
	// Editor selects the admin editing screen for the type: "" is the generic
	// form, EditorPost is the post (TipTap) editor used by blog posts.
	// Any other value, including a non-string, reads as "" (checked on write only).
	Editor EditorSetting `json:"editor,omitempty"`
	// LocaleNeutral makes new entries of the type default to the shared locale
	// (und) when the create call names none. Anything but JSON true reads as
	// false (checked on write only).
	LocaleNeutral LocaleNeutralSetting `json:"locale_neutral,omitzero"`
	// Feed publishes <archive_path>/feed.xml and atom.xml for the type. Anything
	// but JSON true reads as false (checked on write only); it needs archive_path.
	Feed FeedSetting `json:"feed,omitzero"`
	// ArchiveLimit > 0 makes the archive page list that many entries with no
	// pagination (0..MaxArchiveLimit, checked on write; anything invalid reads as 0).
	ArchiveLimit ArchiveLimitSetting `json:"archive_limit,omitempty"`
	// ArchiveGroups splits the archive into numeric-bucket pages. Invalid
	// values read as disabled (checked on write only).
	ArchiveGroups ArchiveGroupsSettings `json:"archive_groups,omitzero"`
	// ModifiedFrom names the date attribute that supplies JSON-LD dateModified
	// (RFC 3339 or YYYY-MM-DD); empty means the entry's updated_at.
	ModifiedFrom LooseString `json:"modified_from,omitempty"`
	// AuthorFrom names the attribute holding a Person entry id or slug that
	// supplies the JSON-LD author.
	AuthorFrom LooseString `json:"author_from,omitempty"`
	// TermSetURL is the DefinedTermSet the DefinedTerm documents belong to
	// (root-relative or absolute http(s) URL).
	TermSetURL LooseString `json:"term_set_url,omitempty"`
	// EmitWebPage and EmitBreadcrumb switch the default WebPage and
	// BreadcrumbList nodes on or off; empty keeps today's behaviour.
	EmitWebPage    NodeSwitch `json:"emit_webpage,omitempty"`
	EmitBreadcrumb NodeSwitch `json:"emit_breadcrumb,omitempty"`
}

// LooseString is a string setting that decodes leniently: a value that is not
// a JSON string reads as "", so a stale or hand-edited value can never make
// URLSettings fail and reset the schema's URL routing.
type LooseString string

// UnmarshalJSON implements json.Unmarshaler.
func (l *LooseString) UnmarshalJSON(b []byte) error {
	var s string
	if jsonx.Unmarshal(b, &s, jsonx.StoredLoose) != nil {
		s = ""
	}
	*l = LooseString(s)
	return nil
}

// NodeSwitch is a tri-state JSON-LD node switch: "" (schema default), "on" or
// "off". Any other stored value reads as "" (checked on write only).
type NodeSwitch string

// Node switch values.
const (
	NodeSwitchOn  NodeSwitch = "on"
	NodeSwitchOff NodeSwitch = "off"
)

// UnmarshalJSON implements json.Unmarshaler.
func (n *NodeSwitch) UnmarshalJSON(b []byte) error {
	var s string
	if jsonx.Unmarshal(b, &s, jsonx.StoredLoose) != nil || (s != string(NodeSwitchOn) && s != string(NodeSwitchOff)) {
		s = ""
	}
	*n = NodeSwitch(s)
	return nil
}

// StructuredDataConfigured reports whether a key that changes the typed node
// is set. The emit_webpage and emit_breadcrumb switches do not: they only add
// or drop other nodes.
func (st SchemaURLSettings) StructuredDataConfigured() bool {
	return st.ModifiedFrom != "" || st.AuthorFrom != "" || st.TermSetURL != ""
}

// LocaleNeutralSetting is settings.locale_neutral as stored. It decodes
// leniently: anything but JSON true is false, so a stale or hand-edited value
// can never make URLSettings fail and reset the schema's URL routing.
type LocaleNeutralSetting bool

// UnmarshalJSON implements json.Unmarshaler.
func (l *LocaleNeutralSetting) UnmarshalJSON(b []byte) error {
	*l = string(bytes.TrimSpace(b)) == "true"
	return nil
}

// FeedSetting is settings.feed as stored. It decodes leniently like
// LocaleNeutralSetting, so a bad stored value never resets URL routing.
type FeedSetting bool

// UnmarshalJSON implements json.Unmarshaler.
func (f *FeedSetting) UnmarshalJSON(b []byte) error {
	*f = string(bytes.TrimSpace(b)) == "true"
	return nil
}

// FeedOn reports a type feed: feed true and a stored archive_path.
func (st SchemaURLSettings) FeedOn() bool { return bool(st.Feed) && st.ArchivePath != "" }

// IsLocaleNeutral reports whether new entries default to the shared locale.
func (st SchemaURLSettings) IsLocaleNeutral() bool { return bool(st.LocaleNeutral) }

// DefaultLocale returns the locale a new entry of this type gets: the explicit
// one when given, else the shared locale for a locale-neutral type on a
// multi-language site (multi is only called then), else "" (the repository then stores the site
// language; a single-language site never serves und entries). Call it after
// NormalizeLocale so a user-supplied und is still rejected.
func (s *EntitySchema) DefaultLocale(explicit string, multi func() bool) string {
	if explicit != "" {
		return explicit
	}
	if st, err := s.URLSettings(); err == nil && st.IsLocaleNeutral() && multi() {
		return LocaleShared
	}
	return ""
}

// EditorSetting is settings.editor as stored. It decodes leniently: a value
// that is not a JSON string reads as "", so a stale or hand-edited setting can
// never make URLSettings fail and reset the schema's URL routing.
type EditorSetting string

// UnmarshalJSON implements json.Unmarshaler.
func (e *EditorSetting) UnmarshalJSON(b []byte) error {
	var s string
	if jsonx.Unmarshal(b, &s, jsonx.StoredLoose) != nil {
		s = ""
	}
	*e = EditorSetting(s)
	return nil
}

// EditorPost is the settings.editor value that opts a type into the post editor.
const EditorPost = "post"

// AllowedSchemaOrgTypes is the allowlist for settings.schema_org_type.
var AllowedSchemaOrgTypes = []string{
	"Article", "BlogPosting", "NewsArticle", "DefinedTerm", "Person", "Service",
	"Course", "HowTo", "WebPage", "CreativeWork", "Organization", "LocalBusiness",
	"PodcastEpisode",
}

// IsAllowedSchemaOrgType reports whether t is in AllowedSchemaOrgTypes.
func IsAllowedSchemaOrgType(t string) bool {
	return slices.Contains(AllowedSchemaOrgTypes, t)
}

// AllowedArticleTypes is the allowlist for settings.article_type.
var AllowedArticleTypes = []string{"Article", "BlogPosting", "NewsArticle"}

// FAQEnabled reports whether FAQPage extraction from the body is on (the default).
func (st SchemaURLSettings) FAQEnabled() bool {
	return st.FAQFromContent == nil || *st.FAQFromContent
}

// Length limits (in characters, after trimming) for the archive settings.
const (
	MaxArchiveTitleLen       = 200
	MaxArchiveDescriptionLen = 500
)

// SettingsError is a schema settings value that is not acceptable. Field names
// the setting at fault ("url_pattern", "archive_path", "aliases", ...; empty
// when the settings as a whole are malformed), so callers need not parse the
// message. Code names the rule that failed so a caller can word it in its own
// language, and Args holds the values the message shows, exactly as Msg prints
// them (quotes included). Code is "" for rules no form reaches. Msg is always
// set and Error() reads from it.
type SettingsError struct {
	Field, Msg string
	Code       string
	Args       map[string]string
}

// Codes of SettingsError.
const (
	SettingsTooLong           = "too_long"           // Args: key, max
	SettingsEditorPerson      = "editor_person"      // Args: editor (quoted)
	SettingsEditorContent     = "editor_content"     // Args: editor (quoted)
	SettingsFeedBool          = "feed_bool"          // settings.feed is not true or false
	SettingsFeedArchive       = "feed_needs_archive" // settings.feed without an archive path
	SettingsFeedRoot          = "feed_root"          // the archive path is /
	SettingsFeedClashFeed     = "feed_clash_feed"    // Args: name, path
	SettingsFeedClashArchive  = "feed_clash_archive" // Args: name, path
	SettingsFeedClashEntry    = "feed_clash_entry"   // Args: path
	SettingsAttrKey           = "attr_key"           // Args: key
	SettingsTermSetURL        = "term_set_url"
	SettingsNodeSwitch        = "node_switch"        // Args: key, on, off (quoted)
	SettingsSitemapPriority   = "sitemap_priority"   // sitemap priority outside 0 to 1
	SettingsSitemapChangeFreq = "sitemap_changefreq" // Args: values
)

func (e *SettingsError) Error() string { return ErrInvalidSchema.Error() + ": " + e.Msg }
func (e *SettingsError) Unwrap() error { return ErrInvalidSchema }

func settingsErr(field, format string, args ...any) error {
	return &SettingsError{Field: field, Msg: fmt.Sprintf(format, args...)}
}

// settingsCodeErr is settingsErr with a Code and the Args its message shows.
func settingsCodeErr(field, code string, args map[string]string, format string, a ...any) error {
	return &SettingsError{Field: field, Msg: fmt.Sprintf(format, a...), Code: code, Args: args}
}

// URLSettings decodes Settings. An empty or null value yields zero settings.
func (s *EntitySchema) URLSettings() (SchemaURLSettings, error) {
	var out SchemaURLSettings
	if s == nil || len(s.Settings) == 0 {
		return out, nil
	}
	if err := jsonx.Unmarshal(s.Settings, &out, jsonx.StoredLoose); err != nil {
		return SchemaURLSettings{}, fmt.Errorf("%w: settings: %v", ErrInvalidSchema, err)
	}
	return out, nil
}

// ValidateSchemaSettings checks the structural rules for schema settings:
// the value must be a JSON object, patterns must start with "/" and contain
// {slug} (see urlpattern.Parse), and archive_path must start with "/".
func ValidateSchemaSettings(raw jsontext.Value) error {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]jsontext.Value
	if err := jsonx.Unmarshal(raw, &obj, jsonx.StoredLoose); err != nil {
		return settingsErr("", "settings must be a JSON object")
	}
	var st SchemaURLSettings
	if err := jsonx.Unmarshal(raw, &st, jsonx.StoredLoose); err != nil {
		return settingsErr("", "settings: %v", err)
	}
	if st.URLPattern != "" {
		if err := validateURLPatternString(st.URLPattern); err != nil {
			return settingsErr("url_pattern", "settings.url_pattern: %v", err)
		}
	}
	for i, o := range st.Overrides {
		if o.Attribute == "" {
			return settingsErr("overrides", "settings.overrides[%d].attribute is required", i)
		}
		if err := validateURLPatternString(o.URLPattern); err != nil {
			return settingsErr("overrides", "settings.overrides[%d].url_pattern: %v", i, err)
		}
	}
	if st.ArchivePath != "" && !strings.HasPrefix(st.ArchivePath, "/") {
		return settingsErr("archive_path", "settings.archive_path must start with '/'")
	}
	for i, a := range st.Aliases {
		if strings.TrimSpace(a) == "" {
			return settingsErr("aliases", "settings.aliases[%d] is empty", i)
		}
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(st.ArchiveTitle)); n > MaxArchiveTitleLen {
		return settingsCodeErr("archive_title", SettingsTooLong, map[string]string{"key": "archive_title", "max": strconv.Itoa(MaxArchiveTitleLen)}, "settings.archive_title must be at most %d characters", MaxArchiveTitleLen)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(st.ArchiveCrumbLabel)); n > MaxArchiveTitleLen {
		return settingsCodeErr("archive_crumb_label", SettingsTooLong, map[string]string{"key": "archive_crumb_label", "max": strconv.Itoa(MaxArchiveTitleLen)}, "settings.archive_crumb_label must be at most %d characters", MaxArchiveTitleLen)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(st.ArchiveDescription)); n > MaxArchiveDescriptionLen {
		return settingsCodeErr("archive_description", SettingsTooLong, map[string]string{"key": "archive_description", "max": strconv.Itoa(MaxArchiveDescriptionLen)}, "settings.archive_description must be at most %d characters", MaxArchiveDescriptionLen)
	}
	return nil
}

// ValidateSchemaSettingsForWrite is ValidateSchemaSettings plus the checks
// that apply only when settings are saved. schema_org_type is validated here
// and not on load: a stale or hand-edited value must only disable JSON-LD
// typing (the generator re-checks the allowlist), never reset the schema's
// URL routing. The same holds for editor, which is also checked only here.
func ValidateSchemaSettingsForWrite(raw jsontext.Value) error {
	if err := ValidateSchemaSettings(raw); err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	var st SchemaURLSettings
	if err := jsonx.Unmarshal(raw, &st, jsonx.StoredLoose); err != nil {
		return settingsErr("", "settings: %v", err)
	}
	if st.SchemaOrgType != "" && !IsAllowedSchemaOrgType(st.SchemaOrgType) {
		return settingsErr("schema_org_type", "settings.schema_org_type %q is not one of %s", st.SchemaOrgType, strings.Join(AllowedSchemaOrgTypes, ", "))
	}
	if st.ArticleType != "" && !slices.Contains(AllowedArticleTypes, st.ArticleType) {
		return settingsErr("article_type", "settings.article_type %q is not one of %s", st.ArticleType, strings.Join(AllowedArticleTypes, ", "))
	}
	var obj map[string]jsontext.Value
	_ = jsonx.Unmarshal(raw, &obj, jsonx.StoredLoose)
	if v, ok := obj["editor"]; ok {
		var ed string
		if jsonx.Unmarshal(v, &ed, jsonx.StoredLoose) != nil || (ed != "" && ed != EditorPost) {
			return settingsErr("editor", "settings.editor must be empty or %q", EditorPost)
		}
	}
	if v, ok := obj["locale_neutral"]; ok {
		if b := string(bytes.TrimSpace(v)); b != "true" && b != "false" {
			return settingsErr("locale_neutral", "settings.locale_neutral must be true or false")
		}
	}
	if v, ok := obj["feed"]; ok {
		b := string(bytes.TrimSpace(v))
		if b != "true" && b != "false" {
			return settingsCodeErr("feed", SettingsFeedBool, nil, "settings.feed must be true or false")
		}
		if b == "true" && st.ArchivePath == "" {
			return settingsCodeErr("feed", SettingsFeedArchive, nil, "settings.feed requires settings.archive_path")
		}
	}
	if v, ok := obj["archive_limit"]; ok {
		var n int
		if jsonx.Unmarshal(v, &n, jsonx.StoredLoose) != nil || n < 0 || n > MaxArchiveLimit {
			return settingsErr("archive_limit", "settings.archive_limit must be a whole number from 0 to %d", MaxArchiveLimit)
		}
	}
	if v, ok := obj["archive_groups"]; ok {
		if err := validateArchiveGroups(v, st.ArchivePath); err != nil {
			return err
		}
	}
	return validateStructuredData(obj)
}

// validateStructuredData is the write-time check of the structured-data keys.
func validateStructuredData(obj map[string]jsontext.Value) error {
	str := func(key string) (string, bool, error) {
		v, ok := obj[key]
		if !ok || string(bytes.TrimSpace(v)) == "null" {
			return "", false, nil
		}
		var s string
		if jsonx.Unmarshal(v, &s, jsonx.StoredLoose) != nil {
			return "", true, settingsErr(key, "settings.%s must be a string", key)
		}
		// The stored value is what is read back, so it must already be trimmed:
		// " reviewed" would pass the key check and never match an attribute.
		if s != strings.TrimSpace(s) {
			return "", true, settingsErr(key, "settings.%s must not start or end with whitespace", key)
		}
		return s, true, nil
	}
	for _, key := range []string{"modified_from", "author_from"} {
		s, _, err := str(key)
		if err != nil {
			return err
		}
		if s != "" && !ValidAttrKey(s) {
			return settingsCodeErr(key, SettingsAttrKey, map[string]string{"key": key}, "settings.%s is not a valid attribute key", key)
		}
	}
	u, _, err := str("term_set_url")
	if err != nil {
		return err
	}
	if u != "" && !validTermSetURL(u) {
		return settingsCodeErr("term_set_url", SettingsTermSetURL, nil, "settings.term_set_url must start with '/' or be an http(s) URL")
	}
	for _, key := range []string{"emit_webpage", "emit_breadcrumb"} {
		s, _, err := str(key)
		if err != nil {
			return err
		}
		if s != "" && s != string(NodeSwitchOn) && s != string(NodeSwitchOff) {
			return settingsCodeErr(key, SettingsNodeSwitch, map[string]string{"key": key, "on": strconv.Quote(string(NodeSwitchOn)), "off": strconv.Quote(string(NodeSwitchOff))}, "settings.%s must be empty, %q or %q", key, NodeSwitchOn, NodeSwitchOff)
		}
	}
	return nil
}

// validTermSetURL accepts a root-relative path or an absolute http(s) URL.
func validTermSetURL(u string) bool {
	if strings.HasPrefix(u, "/") {
		return !strings.HasPrefix(u, "//")
	}
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != ""
}

// validateArchiveGroups is the write-time check of settings.archive_groups.
func validateArchiveGroups(raw jsontext.Value, archivePath string) error {
	if string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	var g archiveGroupsRaw
	if err := jsonx.Unmarshal(raw, &g, jsonx.StoredLoose); err != nil {
		return settingsErr("archive_groups", "settings.archive_groups must be an object with valid field types")
	}
	if archivePath == "" {
		return settingsErr("archive_groups", "settings.archive_groups requires settings.archive_path")
	}
	if strings.Count(g.Path, groupNumberToken) != 1 {
		return settingsErr("archive_groups.path", "settings.archive_groups.path must contain %s exactly once", groupNumberToken)
	}
	if !validGroupPath(g.Path) {
		return settingsErr("archive_groups.path", "settings.archive_groups.path may only use letters, digits, '_', '.', '-' and %s", groupNumberToken)
	}
	if g.Divisor < 1 {
		return settingsErr("archive_groups.divisor", "settings.archive_groups.divisor must be at least 1")
	}
	if !ValidAttrKey(g.Attribute) {
		return settingsErr("archive_groups.attribute", "settings.archive_groups.attribute is not a valid attribute key")
	}
	if g.AnchorAttribute != "" && !ValidAttrKey(g.AnchorAttribute) {
		return settingsErr("archive_groups.anchor_attribute", "settings.archive_groups.anchor_attribute is not a valid attribute key")
	}
	for field, v := range map[string]string{"label": g.Label, "title": g.Title} {
		if utf8.RuneCountInString(strings.TrimSpace(v)) > MaxArchiveTitleLen {
			return settingsCodeErr("archive_groups."+field, SettingsTooLong, map[string]string{"key": "archive_groups." + field, "max": strconv.Itoa(MaxArchiveTitleLen)}, "settings.archive_groups.%s must be at most %d characters", field, MaxArchiveTitleLen)
		}
	}
	if utf8.RuneCountInString(strings.TrimSpace(g.Description)) > MaxArchiveDescriptionLen {
		return settingsCodeErr("archive_groups.description", SettingsTooLong, map[string]string{"key": "archive_groups.description", "max": strconv.Itoa(MaxArchiveDescriptionLen)}, "settings.archive_groups.description must be at most %d characters", MaxArchiveDescriptionLen)
	}
	return nil
}

// ValidateEditorSetting is the write-time check of settings.editor against the
// schema it applies to: the post editor writes attributes.content as a string,
// so the schema must declare one, and the person schema has its own form.
func ValidateEditorSetting(slug string, schema, settings jsontext.Value) error {
	var st SchemaURLSettings
	if len(settings) == 0 || jsonx.Unmarshal(settings, &st, jsonx.StoredLoose) != nil || st.Editor != EditorPost {
		return nil
	}
	if slug == PersonSchemaSlug {
		return settingsCodeErr("editor", SettingsEditorPerson, map[string]string{"editor": strconv.Quote(EditorPost)}, "settings.editor %q cannot be used for the person type, which has its own form", EditorPost)
	}
	var decl struct {
		Properties map[string]struct {
			Type any `json:"type"`
		} `json:"properties"`
	}
	_ = jsonx.Unmarshal(schema, &decl, jsonx.StoredLoose)
	if decl.Properties["content"].Type != "string" {
		return settingsCodeErr("editor", SettingsEditorContent, map[string]string{"editor": strconv.Quote(EditorPost)}, "settings.editor %q needs the schema to declare a string property named content", EditorPost)
	}
	return nil
}

func validateURLPatternString(p string) error {
	_, err := urlpattern.Parse(p)
	return err
}
