package wpimport

import (
	"encoding/json/jsontext"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/taxonomy"
)

// seoField is one setting the import would write. Path is the prefix the
// validator uses for this field's errors (see seo.FieldError).
type seoField struct {
	Key, Label string
	Path       string
	Apply      func(*seo.Settings)
	Show       func(seo.Settings) string
}

// seoPlan is everything the mapper found, before validation.
type seoPlan struct {
	Plugin    string
	Fields    []seoField
	NotMapped []string
	Notes     []string // lossy translations
}

// seoSpec names the options of one plugin's settings file: scalar options by
// logical name and regexes whose first group is the post type or taxonomy.
type seoSpec struct {
	opt                           map[string]string
	typeTitle, typeDesc, taxTitle func() *regexp.Regexp
	typeNoindex, taxNoindex       func() *regexp.Regexp
	// notMappedKeys lists options Hatamoto has no place for (key prefix ->
	// label), listed only when the owner set a value other than the
	// plugin's own default (pluginDefault).
	notMappedKeys map[string]string
	customRobots  bool // *_robots only applies when *_custom_robots is on (Rank Math)
}

var seoSpecs = map[string]seoSpec{
	"rankmath": {
		customRobots: true,
		opt: map[string]string{
			"sep": "title_separator", "home": "homepage_title",
			"author": "author_archive_title", "date": "date_archive_title",
			"search": "search_title", "notfound": "404_title", "author_noindex": "author_robots",
			"twitter": "twitter_author_names", "card": "twitter_card_type", "fbpage": "social_url_facebook",
			"image": "open_graph_image", "robots_txt": "robots_txt_content", "robots_global": "robots_global",
			"google": "google_verify", "bing": "bing_verify", "yandex": "yandex_verify",
			"baidu": "baidu_verify", "pinterest": "pinterest_verify",
		},
		typeTitle: lazyRE(`^pt_(.+)_title$`), typeDesc: lazyRE(`^pt_(.+)_description$`),
		taxTitle:    lazyRE(`^tax_(.+)_title$`),
		typeNoindex: lazyRE(`^pt_(.+)_robots$`), taxNoindex: lazyRE(`^tax_(.+)_robots$`),
		notMappedKeys: map[string]string{"local_": "Local SEO", "phone_numbers": "Local SEO", "opening_hours": "Local SEO"},
	},
	"yoast": {
		opt: map[string]string{
			"sep": "separator", "home": "title-home-wpseo",
			"author": "title-author-wpseo", "date": "title-archive-wpseo",
			"search": "title-search-wpseo", "notfound": "title-404-wpseo", "author_noindex": "noindex-author-wpseo",
			"twitter": "twitter_site", "card": "twitter_card_type", "fbapp": "fbadminapp", "fbpage": "facebook_site",
			"image": "og_default_image", "sitetags": "opengraph",
			"google": "googleverify", "bing": "msverify", "yandex": "yandexverify",
			"baidu": "baiduverify", "pinterest": "pinterestverify",
		},
		typeTitle: lazyRE(`^title-(.+)$`), typeDesc: lazyRE(`^metadesc-(.+)$`),
		taxTitle:    lazyRE(`^title-tax-(.+)$`),
		typeNoindex: lazyRE(`^noindex-(.+)$`), taxNoindex: lazyRE(`^noindex-tax-(.+)$`),
	},
	"tsf": {
		opt: map[string]string{
			"sep": "title_separator", "home": "homepage_title", "author_noindex": "author_noindex",
			"twitter": "twitter_site", "card": "twitter_card", "fbapp": "facebook_appid", "fbpage": "facebook_publisher",
			"image": "social_image_fb_url", "sitetags": "og_tags",
			"google": "google_verification", "bing": "bing_verification", "yandex": "yandex_verification",
			"baidu": "baidu_verification", "pinterest": "pint_verification",
		},
		typeNoindex: lazyRE(`^(.+)_noindex$`), taxNoindex: lazyRE(`^(category|post_tag)_noindex$`),
	},
	"aioseo":   flatSEOSpec,
	"seopress": flatSEOSpec,
}

// flatSEOSpec reads the flat values seo_file_nested.go makes of an All in One
// SEO or SEOPress export. Noindex on date archives is not listed: the new
// site has no date archives.
var flatSEOSpec = seoSpec{
	opt: map[string]string{
		"sep": "separator", "home": "home_title",
		"author": "author_title", "date": "date_title", "search": "search_title", "notfound": "notfound_title",
		"author_noindex": "author_robots",
		"twitter":        "twitter", "card": "twitter_card", "fbapp": "fb_app_id", "fbpage": "fb_page",
		"image": "og_image", "sitetags": "og_tags", "robots_txt": "robots_txt", "robots_global": "robots_global",
		"google": "verify_google", "bing": "verify_bing", "yandex": "verify_yandex",
		"baidu": "verify_baidu", "pinterest": "verify_pinterest",
	},
	typeTitle: lazyRE(`^pt_(.+)_title$`), typeDesc: lazyRE(`^pt_(.+)_description$`),
	taxTitle:    lazyRE(`^tax_(.+)_title$`),
	typeNoindex: lazyRE(`^pt_(.+)_robots$`), taxNoindex: lazyRE(`^tax_(.+)_robots$`),
}

var seoSeparatorNames = map[string]map[string]string{
	"yoast": {"sc-dash": "-", "sc-ndash": "–", "sc-mdash": "—", "sc-middot": "·", "sc-bull": "•", "sc-pipe": "|", "sc-raquo": "»"},
	"tsf":   {"pipe": "|", "hyphen": "-", "dash": "-", "ndash": "–", "mdash": "—", "bull": "•", "middot": "·"},
}

var (
	metaContentRE = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)content\s*=\s*["']([^"']*)["']`) })
	twitterURLRE  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?(?:twitter|x)\.com/`) })
)

// buildSEOPlan turns the parsed settings file and the live read into fields.
// The file wins per key, the live read fills the gaps. schemaOf resolves a
// WordPress post type to its Hatamoto schema slug; plugin is the fallback
// display plugin (from the scan).
func buildSEOPlan(file *SEOFile, live *seoLive, schemaOf func(wpType string) (slug string, ok bool), plugin string) seoPlan {
	return buildSEOPlanKinds(file, live, schemaOf, termKind, plugin)
}

// buildSEOPlanKinds is buildSEOPlan with kindOf naming the term kind of a
// WordPress taxonomy, as the run imports it.
func buildSEOPlanKinds(file *SEOFile, live *seoLive, schemaOf func(wpType string) (slug string, ok bool), kindOf func(tax string) string, plugin string) seoPlan {
	b := &seoBuilder{seen: map[string]bool{}, kindOf: kindOf}
	b.plan.Plugin = pluginKey(plugin)
	if live != nil && live.Plugin != "" {
		b.plan.Plugin = pluginKey(live.Plugin)
	}
	if file != nil {
		b.plan.Plugin = pluginKey(file.Plugin)
		if spec, ok := seoSpecs[file.Plugin]; ok {
			b.fromFile(file, spec, schemaOf)
		}
	}
	if live != nil {
		b.fromLive(live)
	}
	return b.plan
}

// pluginKey normalises a plugin name or key to the display key.
func pluginKey(name string) string {
	n := strings.ToLower(strings.ReplaceAll(name, " ", ""))
	switch {
	case strings.Contains(n, "yoast"):
		return "yoast"
	case strings.Contains(n, "rankmath"):
		return "rankmath"
	case strings.Contains(n, "seoframework"), n == "tsf":
		return "tsf"
	case strings.Contains(n, "seopress"):
		return "seopress"
	case strings.Contains(n, "allinone"), n == "aioseo":
		return "aioseo"
	case strings.Contains(n, "slimseo"):
		return "slimseo"
	}
	return n
}

type seoBuilder struct {
	plan seoPlan
	seen map[string]bool
	// kindOf names the term kind of a WordPress taxonomy.
	kindOf func(tax string) string
	// lossy maps a plugin variable that renders differently here to its line in
	// plan.Notes.
	lossy map[string]int
}

func (b *seoBuilder) add(f seoField) {
	if b.seen[f.Key] {
		return
	}
	b.seen[f.Key] = true
	b.plan.Fields = append(b.plan.Fields, f)
}

func (b *seoBuilder) notMapped(s string) {
	for _, n := range b.plan.NotMapped {
		if n == s {
			return
		}
	}
	b.plan.NotMapped = append(b.plan.NotMapped, s)
}

func (b *seoBuilder) str(key, label, path, val string, get func(seo.Settings) string, set func(*seo.Settings, string)) {
	b.add(seoField{Key: key, Label: label, Path: path,
		Apply: func(s *seo.Settings) { set(s, val) }, Show: get})
}

func (b *seoBuilder) flag(key, label, path string, get func(seo.Settings) bool, set func(*seo.Settings)) {
	b.add(seoField{Key: key, Label: label, Path: path, Apply: set,
		Show: func(s seo.Settings) string { return yesNo(get(s)) }})
}

func yesNo(v bool) string {
	if v {
		return "Yes"
	}
	return "No"
}

// differs notes that tok is filled in differently here, on one line per token
// that names every template it is used in.
func (b *seoBuilder) differs(tok, label string) {
	if i, ok := b.lossy[tok]; ok {
		b.plan.Notes[i] += ", " + label
		return
	}
	if b.lossy == nil {
		b.lossy = map[string]int{}
	}
	b.lossy[tok] = len(b.plan.Notes)
	b.plan.Notes = append(b.plan.Notes, fmt.Sprintf("%s can show something slightly different here than in WordPress. Look at these in Settings > SEO: %s", tok, label))
}

// template translates a plugin template and adds the field when something is left.
func (b *seoBuilder) template(plugin, key, label, path, tpl string, get func(seo.Settings) string, set func(*seo.Settings, string)) {
	if strings.TrimSpace(tpl) == "" { // empty means "use the default"
		return
	}
	out, nm, lossy := TranslateTemplate(plugin, tpl)
	for _, tok := range nm {
		b.notMapped(fmt.Sprintf("%s in %s", tok, label))
	}
	for _, tok := range lossy {
		b.differs(tok, label)
	}
	if out == "" {
		return
	}
	b.str(key, label, path, out, get, set)
}

func (b *seoBuilder) fromFile(file *SEOFile, spec seoSpec, schemaOf func(string) (string, bool)) {
	plugin, vals := file.Plugin, file.Values
	opt := func(name string) any { return vals[spec.opt[name]] }
	optStr := func(name string) string { return valStr(opt(name)) }

	// Separator.
	if raw := optStr("sep"); raw != "" {
		sep := raw
		if names := seoSeparatorNames[plugin]; names != nil {
			sep = names[strings.ToLower(raw)]
		}
		sep = html.UnescapeString(sep)
		if containsSep(sep) {
			b.str("separator", "Separator", "separator", sep,
				func(s seo.Settings) string { return s.Separator }, func(s *seo.Settings, v string) { s.Separator = v })
		} else {
			b.notMapped("Separator " + raw + " (not available here)")
		}
	}
	b.template(plugin, "home", "Home title", "home", optStr("home"),
		func(s seo.Settings) string { return s.Home }, func(s *seo.Settings, v string) { s.Home = v })
	archives := []struct {
		name, label string
		get         func(seo.Settings) string
		set         func(*seo.Settings, string)
	}{
		{"author", "Author archive title", func(s seo.Settings) string { return s.Archives.Author }, func(s *seo.Settings, v string) { s.Archives.Author = v }},
		{"date", "Date archive title", func(s seo.Settings) string { return s.Archives.Date }, func(s *seo.Settings, v string) { s.Archives.Date = v }},
		{"search", "Search title", func(s seo.Settings) string { return s.Archives.Search }, func(s *seo.Settings, v string) { s.Archives.Search = v }},
		{"notfound", "Not found title", func(s seo.Settings) string { return s.Archives.NotFound }, func(s *seo.Settings, v string) { s.Archives.NotFound = v }},
	}
	for _, a := range archives {
		if spec.opt[a.name] != "" {
			b.template(plugin, "archive."+a.name, a.label, "archives["+a.name+"]", optStr(a.name), a.get, a.set)
		}
	}

	// Per-type and per-taxonomy options, found by scanning the option names.
	for _, k := range sortedSEOKeys(vals) {
		if m := matchName(spec.typeTitle, k); m != "" && !strings.HasPrefix(m, "tax-") {
			if slug, ok := schemaOf(m); ok {
				b.typeTemplate(plugin, slug, "title", valStr(vals[k]))
			}
		}
		if m := matchName(spec.typeDesc, k); m != "" {
			if slug, ok := schemaOf(m); ok {
				b.typeTemplate(plugin, slug, "description", valStr(vals[k]))
			}
		}
		if m := matchName(spec.taxTitle, k); m != "" {
			if kind := b.kindOf(m); taxonomy.ValidKind(kind) {
				b.template(plugin, "taxonomy."+kind, "Title template: "+kind, "taxonomy["+kind+"]", valStr(vals[k]),
					func(s seo.Settings) string { return s.Taxonomy[kind] },
					func(s *seo.Settings, v string) {
						if s.Taxonomy == nil {
							s.Taxonomy = map[string]string{}
						}
						s.Taxonomy[kind] = v
					})
			}
		}
		robotsOn := !spec.customRobots || truthy(vals[strings.TrimSuffix(k, "_robots")+"_custom_robots"])
		if m := matchName(spec.typeNoindex, k); m != "" && !strings.HasPrefix(m, "tax-") && robotsOn {
			if slug, ok := schemaOf(m); ok && hasRobot(vals[k], "noindex") {
				b.flag("noindex.type."+slug, "Noindex: "+slug, "index[noindex_types]",
					func(s seo.Settings) bool { return s.Index.NoIndexTypes[slug] },
					func(s *seo.Settings) {
						if s.Index.NoIndexTypes == nil {
							s.Index.NoIndexTypes = map[string]bool{}
						}
						s.Index.NoIndexTypes[slug] = true
					})
			}
		}
		if m := matchName(spec.taxNoindex, k); m != "" && robotsOn && hasRobot(vals[k], "noindex") {
			if kind := b.kindOf(m); taxonomy.ValidKind(kind) {
				b.flag("noindex.taxonomy."+kind, "Noindex: "+kind, "index[noindex_taxonomy]",
					func(s seo.Settings) bool { return s.Index.NoIndexTaxonomy[kind] },
					func(s *seo.Settings) {
						if s.Index.NoIndexTaxonomy == nil {
							s.Index.NoIndexTaxonomy = map[string]bool{}
						}
						s.Index.NoIndexTaxonomy[kind] = true
					})
			}
		}
		if hasRobot(vals[k], "nofollow") {
			b.notMapped("nofollow settings")
		}
	}
	if hasRobot(opt("author_noindex"), "noindex") {
		b.flag("noindex.author", "Noindex: author archives", "index[noindex_author]",
			func(s seo.Settings) bool { return s.Index.NoIndexAuthor }, func(s *seo.Settings) { s.Index.NoIndexAuthor = true })
	}
	// Not listed, because the new site needs nothing for them: noindex on
	// date archives and 404 pages (it has no date archives, and a missing
	// page answers 404), the IndexNow key (a key belongs to the site that
	// serves its key file; Settings > SEO makes a new one), and the defaults
	// of the plugin's redirection module (the rules themselves are imported
	// from a redirects file or over REST, and counted in the report).
	for _, k := range sortedSEOKeys(vals) {
		for prefix, label := range spec.notMappedKeys {
			if strings.HasPrefix(k, prefix) && !isEmptySEOValue(vals[k]) && !pluginDefault(plugin, k, vals[k]) {
				b.notMapped(label)
			}
		}
	}

	// Social.
	if h := twitterHandle(optStr("twitter")); h != "" {
		b.socialTwitter(h)
	}
	switch strings.ToLower(optStr("card")) {
	case "summary_large_image":
		b.card("large")
	case "summary":
		b.card("summary")
	}
	if v := optStr("fbapp"); v != "" {
		b.str("social.fb_app_id", "Facebook app ID", "social[fb_app_id]", v,
			func(s seo.Settings) string { return s.Social.FBAppID }, func(s *seo.Settings, v string) { s.Social.FBAppID = v })
	}
	if v := optStr("fbpage"); v != "" {
		b.str("social.fb_page", "Facebook page", "social[fb_page]", v,
			func(s seo.Settings) string { return s.Social.FBPage }, func(s *seo.Settings, v string) { s.Social.FBPage = v })
	}
	if v := optStr("image"); v != "" {
		b.str("social.image", "Default share image", "social[image]", v,
			func(s seo.Settings) string { return s.Social.Image }, func(s *seo.Settings, v string) { s.Social.Image = v })
	}
	if truthy(opt("sitetags")) {
		b.siteTags()
	}

	// Verification codes.
	for _, name := range []string{"google", "bing", "yandex", "baidu", "pinterest"} {
		if v := verificationCode(optStr(name)); v != "" {
			b.verification(name, v)
		}
	}

	// Robots.
	if raw := optStr("robots_txt"); raw != "" {
		if lines := robotsExtra(raw); len(lines) > 0 {
			b.robotsExtra(lines)
		}
	}
	if list, _ := opt("robots_global").([]string); len(list) > 0 {
		if hasRobot(list, "noarchive") {
			b.flag("robots.noarchive", "Robots: noarchive", "robots", func(s seo.Settings) bool { return s.Robots.NoArchive },
				func(s *seo.Settings) { s.Robots.NoArchive = true })
		}
		if hasRobot(list, "nosnippet") {
			b.flag("robots.nosnippet", "Robots: nosnippet", "robots", func(s seo.Settings) bool { return s.Robots.NoSnippet },
				func(s *seo.Settings) { s.Robots.NoSnippet = true })
		}
	}
}

func (b *seoBuilder) typeTemplate(plugin, slug, which, tpl string) {
	label := strings.ToUpper(which[:1]) + which[1:] + " template: " + slug
	get := func(s seo.Settings) string {
		if which == "title" {
			return s.Types[slug].Title
		}
		return s.Types[slug].Description
	}
	set := func(s *seo.Settings, v string) {
		if s.Types == nil {
			s.Types = map[string]seo.TypeTemplates{}
		}
		t := s.Types[slug]
		if which == "title" {
			t.Title = v
		} else {
			t.Description = v
		}
		s.Types[slug] = t
	}
	b.template(plugin, "type."+slug+"."+which, label, "type["+slug+"]["+which+"]", tpl, get, set)
}

func (b *seoBuilder) socialTwitter(handle string) {
	b.str("social.twitter_site", "X handle", "social[twitter_site]", handle,
		func(s seo.Settings) string { return s.Social.TwitterSite }, func(s *seo.Settings, v string) { s.Social.TwitterSite = v })
}

func (b *seoBuilder) card(v string) {
	b.str("social.card", "X card type", "social[card]", v,
		func(s seo.Settings) string { return s.Social.Card }, func(s *seo.Settings, v string) { s.Social.Card = v })
}

func (b *seoBuilder) siteTags() {
	b.flag("social.site_tags", "Site name and locale tags", "social[site_tags]",
		func(s seo.Settings) bool { return s.Social.SiteTags }, func(s *seo.Settings) { s.Social.SiteTags = true })
}

func (b *seoBuilder) robotsExtra(lines []string) {
	keep, dropped := dropRobotsRules(lines, func(l string) bool { return strings.Contains(strings.ToLower(l), "/admin") })
	for _, l := range dropped {
		b.notMapped("robots.txt line: " + l)
	}
	if len(keep) == 0 {
		return
	}
	b.add(seoField{Key: "robots.extra", Label: "Extra robots.txt lines", Path: "robots[extra]",
		Apply: func(s *seo.Settings) { s.Robots.ExtraLines = append([]string(nil), keep...) },
		Show:  func(s seo.Settings) string { return strings.Join(s.Robots.ExtraLines, "; ") }})
}

func (b *seoBuilder) verification(name, code string) {
	ptr := func(s *seo.Settings) *string {
		switch name {
		case "google":
			return &s.Verification.Google
		case "bing":
			return &s.Verification.Bing
		case "yandex":
			return &s.Verification.Yandex
		case "baidu":
			return &s.Verification.Baidu
		case "pinterest":
			return &s.Verification.Pinterest
		}
		return &s.Verification.Facebook
	}
	b.str("verification."+name, strings.ToUpper(name[:1])+name[1:]+" verification", "verification["+name+"]", code,
		func(s seo.Settings) string { return *ptr(&s) }, func(s *seo.Settings, v string) { *ptr(s) = v })
}

func (b *seoBuilder) fromLive(l *seoLive) {
	if l.Separator != "" {
		b.str("separator", "Separator", "separator", l.Separator,
			func(s seo.Settings) string { return s.Separator }, func(s *seo.Settings, v string) { s.Separator = v })
	}
	if h := twitterHandle(l.TwitterSite); h != "" {
		b.socialTwitter(h)
	}
	if l.SiteName != "" {
		b.siteTags()
	}
	for _, name := range []string{"google", "bing", "yandex", "baidu", "pinterest", "facebook"} {
		if v := verificationCode(l.Verification[name]); v != "" {
			b.verification(name, v)
		}
	}
	if l.Discouraged {
		b.notMapped("Extra robots.txt lines and archive noindex: the source site discourages search engines, so they were not imported")
		return
	}
	if len(l.RobotsExtra) > 0 {
		b.robotsExtra(l.RobotsExtra)
	}
	// Yoast, Rank Math and All in One SEO print max-image-preview:large (and
	// max-snippet:-1) on every indexed page; without it search engines may
	// show only a small image preview.
	if d := seo.ParseDirectives(l.HomeRobots); d.MaxImagePreview != "" || d.MaxSnippet != nil {
		if v := d.MaxImagePreview; v != "" {
			b.str("robots.max_image_preview", "Robots: max-image-preview", "robots[max_image_preview]", v,
				func(s seo.Settings) string { return s.Robots.MaxImagePreview }, func(s *seo.Settings, v string) { s.Robots.MaxImagePreview = v })
		}
		if n := d.MaxSnippet; n != nil {
			b.add(seoField{Key: "robots.max_snippet", Label: "Robots: max-snippet", Path: "robots[max_snippet]",
				Apply: func(s *seo.Settings) { v := *n; s.Robots.MaxSnippet = &v },
				Show: func(s seo.Settings) string {
					if s.Robots.MaxSnippet == nil {
						return ""
					}
					return strconv.Itoa(*s.Robots.MaxSnippet)
				}})
		}
	}
	if l.Noindex["archive"] {
		b.flag("noindex.archive", "Noindex: archives", "index[noindex_archive]",
			func(s seo.Settings) bool { return s.Index.NoIndexArchive }, func(s *seo.Settings) { s.Index.NoIndexArchive = true })
	}
}

// pruneSEOPlan drops every field the validator rejects, so the rest can be
// written (Merge is all-or-nothing). dropped explains each removed field.
func pruneSEOPlan(cur seo.Settings, p seoPlan) (kept []seoField, dropped []string) {
	baseline := map[string]bool{}
	for _, e := range cur.Validate() {
		baseline[e.Field+"\x00"+e.Message] = true
	}
	kept = append([]seoField(nil), p.Fields...)
	for round := 0; round < 20; round++ {
		s := cur.Clone()
		for _, f := range kept {
			f.Apply(&s)
		}
		var bad []seo.FieldError
		for _, e := range s.Validate() {
			if !baseline[e.Field+"\x00"+e.Message] {
				bad = append(bad, e)
			}
		}
		if len(bad) == 0 {
			return kept, dropped
		}
		next := kept[:0:0]
		for _, f := range kept {
			var hit *seo.FieldError
			for i := range bad {
				if strings.HasPrefix(bad[i].Field, f.Path) {
					hit = &bad[i]
					break
				}
			}
			if hit != nil {
				dropped = append(dropped, f.Label+": "+hit.Message)
				continue
			}
			next = append(next, f)
		}
		if len(next) == len(kept) {
			return kept, dropped
		}
		kept = next
	}
	return kept, dropped
}

func matchName(re func() *regexp.Regexp, key string) string {
	if re == nil {
		return ""
	}
	m := re().FindStringSubmatch(key)
	if m == nil {
		return ""
	}
	n := m[1]
	if strings.HasSuffix(n, "-wpseo") || n == "subpages" || strings.HasPrefix(n, "ptarchive-") || strings.HasSuffix(n, "_archive") {
		return ""
	}
	return n
}

func sortedSEOKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func containsSep(s string) bool {
	for _, v := range seo.Separators {
		if v == s {
			return true
		}
	}
	return false
}

// valStr reads a scalar option value as text.
func valStr(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case jsontext.Value:
		return string(t)
	}
	return ""
}

func isEmptySEOValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == "" || t == "off"
	case bool:
		return !t
	case []string:
		return len(t) == 0
	}
	return false
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "on", "true", "yes":
			return true
		}
	case jsontext.Value:
		return string(t) != "0"
	case float64:
		return t != 0
	}
	return false
}

// hasRobot reports whether a robots option holds the directive: a list that
// contains it, or a plain switch when asking for noindex.
func hasRobot(v any, directive string) bool {
	switch t := v.(type) {
	case []string:
		for _, s := range t {
			if strings.EqualFold(s, directive) {
				return true
			}
		}
		return false
	case string:
		if strings.EqualFold(strings.TrimSpace(t), directive) {
			return true
		}
	}
	return directive == "noindex" && truthy(v)
}

// twitterHandle normalises a handle or profile URL to "@name".
func twitterHandle(v string) string {
	v = strings.TrimSpace(v)
	v = twitterURLRE().ReplaceAllString(v, "")
	v = strings.Trim(strings.TrimPrefix(v, "@"), "/ ")
	if v == "" {
		return ""
	}
	return "@" + v
}

// verificationCode extracts the code from a value that may be a whole meta tag.
func verificationCode(v string) string {
	v = strings.TrimSpace(v)
	if m := metaContentRE().FindStringSubmatch(v); m != nil {
		return strings.TrimSpace(m[1])
	}
	return v
}

// lazyRE returns a getter that compiles src on first use.
func lazyRE(src string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(src) })
}

// rankMathDefaults are the values Rank Math writes on install for options
// Hatamoto does not map; the same value in a settings file is not the owner's.
var rankMathDefaults = map[string]string{
	"local_business_type":  "Organization",
	"local_address_format": "{address} {locality}, {region} {postalcode}",
	"opening_hours_format": "off",
}

// pluginDefault reports whether v is the plugin's own default for option k.
func pluginDefault(plugin, k string, v any) bool {
	if plugin != "rankmath" {
		return false
	}
	if d, ok := rankMathDefaults[k]; ok {
		return valStr(v) == d
	}
	if k == "opening_hours" {
		return rankMathDefaultHours(v)
	}
	return false
}

// rankMathDefaultHours reports Rank Math's default opening hours: every day
// of the week, 09:00-17:00.
func rankMathDefaultHours(v any) bool {
	list, ok := v.([]any)
	if !ok || len(list) != 7 {
		return false
	}
	days := map[string]bool{}
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok || valStr(m["time"]) != "09:00-17:00" {
			return false
		}
		days[valStr(m["day"])] = true
	}
	for _, d := range []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"} {
		if !days[d] {
			return false
		}
	}
	return true
}
