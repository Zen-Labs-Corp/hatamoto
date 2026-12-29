package wpimport

import (
	"fmt"
	"sort"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// All in One SEO and SEOPress export their settings as nested JSON. The
// readers below copy the values Hatamoto can use into a flat map with the
// option names of flatSEOSpec, so the common mapper handles them. Only the
// listed paths are read: licence keys, API keys and every other value of the
// file are never kept.

// nestedSEOFile reports whether root is an All in One SEO or SEOPress export
// and reads it.
func nestedSEOFile(root map[string]any) (*SEOFile, bool) {
	if s, ok := root["settings"].(map[string]any); ok {
		if _, ok := s["searchAppearance"].(map[string]any); ok {
			return &SEOFile{Plugin: "aioseo", Values: aioseoValues(s)}, true
		}
	}
	for _, k := range []string{"seopress_titles_option_name", "seopress_social_option_name", "seopress_advanced_option_name"} {
		if _, ok := root[k].(map[string]any); ok {
			return &SEOFile{Plugin: "seopress", Values: seopressValues(root)}, true
		}
	}
	return nil, false
}

// at walks a nested object; nil when a step is missing.
func at(v any, path ...string) any {
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[p]
	}
	return v
}

func objAt(v any, path ...string) map[string]any {
	m, _ := at(v, path...).(map[string]any)
	return m
}

// flatValues collects the flat option values; empty values are left out.
type flatValues map[string]any

func (f flatValues) str(key string, v any) {
	if s := valStr(v); s != "" && s != "null" {
		f[key] = s
	}
}

// robots stores a robots list ("noindex", "nofollow") when it has an entry.
func (f flatValues) robots(key string, noindex, nofollow bool) {
	var list []string
	if noindex {
		list = append(list, "noindex")
	}
	if nofollow {
		list = append(list, "nofollow")
	}
	if len(list) > 0 {
		f[key] = list
	}
}

// isTrue reads a JSON true, a "1" or an "on".
func isTrue(v any) bool {
	if b, ok := boolOf(v); ok {
		return b
	}
	switch strings.ToLower(strings.TrimSpace(strOf(v))) {
	case "1", "on", "true", "yes":
		return true
	}
	return false
}

func sortedObjKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// aioseoRobots reads an All in One SEO search appearance object: noindex when
// "Show in Search Results" is off, or when its own robots settings (not the
// global default) say so.
func aioseoRobots(obj map[string]any) (noindex, nofollow bool) {
	if v, ok := obj["show"]; ok && !isTrue(v) {
		noindex = true
	}
	rm := objAt(obj, "advanced", "robotsMeta")
	if rm != nil && !isTrue(rm["default"]) {
		noindex = noindex || isTrue(rm["noindex"])
		nofollow = isTrue(rm["nofollow"])
	}
	return noindex, nofollow
}

// aioseoValues flattens the "settings" object of an All in One SEO export
// (Tools > Import/Export > Export Settings).
func aioseoValues(s map[string]any) map[string]any {
	f := flatValues{}
	global := objAt(s, "searchAppearance", "global")
	f.str("separator", global["separator"])
	f.str("home_title", global["siteTitle"])
	if strings.EqualFold(strOf(at(global, "schema", "siteRepresents")), "organization") {
		// The default is the tag #site_title: the site's own name, which needs no value here.
		if name := strOf(at(global, "schema", "organizationName")); !aioseoTagRe.MatchString(name) {
			f.str("org_name", name)
		}
		f.str("org_logo", at(global, "schema", "organizationLogo"))
	}
	archives := objAt(s, "searchAppearance", "archives")
	for _, a := range []string{"author", "date", "search"} {
		f.str(a+"_title", at(archives, a, "title"))
	}
	if ni, nf := aioseoRobots(objAt(archives, "author")); ni || nf {
		f.robots("author_robots", ni, nf)
	}
	if ni, _ := aioseoRobots(objAt(archives, "date")); ni {
		f.robots("date_robots", true, false)
	}
	dyn := objAt(s, "dynamic", "searchAppearance")
	for _, kind := range []struct{ group, prefix string }{{"postTypes", "pt_"}, {"taxonomies", "tax_"}} {
		group := objAt(dyn, kind.group)
		for _, name := range sortedObjKeys(group) {
			obj, _ := group[name].(map[string]any)
			f.str(kind.prefix+name+"_title", obj["title"])
			if kind.group == "postTypes" {
				f.str(kind.prefix+name+"_description", obj["metaDescription"])
			}
			ni, nf := aioseoRobots(obj)
			f.robots(kind.prefix+name+"_robots", ni, nf)
		}
	}
	if gr := objAt(s, "searchAppearance", "advanced", "globalRobotsMeta"); gr != nil && !isTrue(gr["default"]) {
		var list []string
		for _, d := range []string{"noarchive", "nosnippet"} {
			if isTrue(gr[d]) {
				list = append(list, d)
			}
		}
		if len(list) > 0 {
			f["robots_global"] = list
		}
	}

	social := objAt(s, "social")
	urls := objAt(social, "profiles", "urls")
	if isTrue(at(social, "twitter", "general", "enable")) {
		f.str("twitter", urls["twitterUrl"])
		f.str("twitter_card", at(social, "twitter", "general", "defaultCardType"))
	}
	f.str("fb_page", urls["facebookPageUrl"])
	if isTrue(at(social, "facebook", "general", "enable")) {
		f["og_tags"] = true
		f.str("og_image", at(social, "facebook", "general", "defaultImagePosts"))
		if isTrue(at(social, "facebook", "advanced", "enable")) {
			f.str("fb_app_id", at(social, "facebook", "advanced", "appId"))
		}
	}

	wt := objAt(s, "webmasterTools")
	for _, name := range []string{"google", "bing", "yandex", "baidu", "pinterest"} {
		f.str("verify_"+name, wt[name])
	}

	if robots := objAt(s, "tools", "robots"); isTrue(robots["enable"]) {
		if txt := aioseoRobotsTxt(robots["rules"]); txt != "" {
			f["robots_txt"] = txt
		}
	}
	return f
}

// aioseoRobotsTxt turns All in One SEO's robots.txt rules (one JSON object per
// rule: userAgent, directive or rule, fieldValue or directoryPath) into
// robots.txt lines, one group per user agent in the order first seen. Only
// allow and disallow rules are kept.
func aioseoRobotsTxt(v any) string {
	list, _ := v.([]any)
	var agents []string
	rules := map[string][]string{}
	for _, item := range list {
		var r map[string]any
		switch t := item.(type) {
		case string:
			if err := jsonx.Unmarshal([]byte(t), &r, jsonx.ExactNumbers); err != nil {
				continue
			}
		case map[string]any:
			r = t
		}
		agent := strings.TrimSpace(strOf(r["userAgent"]))
		if agent == "" {
			agent = "*"
		}
		directive := strings.ToLower(strings.TrimSpace(strOf(r["directive"])))
		if directive == "" {
			directive = strings.ToLower(strings.TrimSpace(strOf(r["rule"])))
		}
		value := strings.TrimSpace(strOf(r["fieldValue"]))
		if value == "" {
			value = strings.TrimSpace(strOf(r["directoryPath"]))
		}
		if (directive != "allow" && directive != "disallow") || value == "" || strings.ContainsAny(value, "\r\n") {
			continue
		}
		if _, seen := rules[agent]; !seen {
			agents = append(agents, agent)
		}
		rules[agent] = append(rules[agent], fmt.Sprintf("%s: %s", strings.ToUpper(directive[:1])+directive[1:], value))
	}
	var b strings.Builder
	for _, a := range agents {
		b.WriteString("User-agent: " + a + "\n")
		for _, l := range rules[a] {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// seopressValues flattens a SEOPress export (SEOPress > Tools > Settings >
// Export). A module switched off in SEOPress (Titles and metas, Social
// networks, Advanced) printed nothing on the old site, so its values are
// skipped.
func seopressValues(root map[string]any) map[string]any {
	f := flatValues{}
	toggles := objAt(root, "seopress_toggle")
	on := func(module string) bool {
		v, ok := toggles["toggle-"+module]
		return !ok || isTrue(v)
	}
	if t := objAt(root, "seopress_titles_option_name"); t != nil && on("titles") {
		f.str("separator", t["seopress_titles_sep"])
		f.str("home_title", t["seopress_titles_home_site_title"])
		f.str("author_title", t["seopress_titles_archives_author_title"])
		f.str("date_title", t["seopress_titles_archives_date_title"])
		f.str("search_title", t["seopress_titles_archives_search_title"])
		f.str("notfound_title", t["seopress_titles_archives_404_title"])
		f.robots("author_robots", isTrue(t["seopress_titles_archives_author_noindex"]), false)
		for _, kind := range []struct{ key, prefix string }{{"seopress_titles_single_titles", "pt_"}, {"seopress_titles_tax_titles", "tax_"}} {
			group := objAt(t, kind.key)
			for _, name := range sortedObjKeys(group) {
				obj, _ := group[name].(map[string]any)
				f.str(kind.prefix+name+"_title", obj["title"])
				if kind.prefix == "pt_" {
					f.str(kind.prefix+name+"_description", obj["description"])
				}
				f.robots(kind.prefix+name+"_robots", isTrue(obj["noindex"]), isTrue(obj["nofollow"]))
			}
		}
	}
	if s := objAt(root, "seopress_social_option_name"); s != nil && on("social") {
		f.str("twitter", s["seopress_social_accounts_twitter"])
		f.str("fb_page", s["seopress_social_accounts_facebook"])
		if isTrue(s["seopress_social_twitter_card"]) {
			card := "summary"
			if strings.EqualFold(strOf(s["seopress_social_twitter_card_img_size"]), "large") {
				card = "summary_large_image"
			}
			f["twitter_card"] = card
		}
		if isTrue(s["seopress_social_facebook_og"]) {
			f["og_tags"] = true
			f.str("og_image", s["seopress_social_facebook_img"])
			f.str("fb_app_id", s["seopress_social_facebook_app_id"])
		}
		if strings.EqualFold(strOf(s["seopress_social_knowledge_type"]), "organization") {
			f.str("org_name", s["seopress_social_knowledge_name"])
			f.str("org_logo", s["seopress_social_knowledge_img"])
		}
	}
	if a := objAt(root, "seopress_advanced_option_name"); a != nil && on("advanced") {
		for _, name := range []string{"google", "bing", "yandex", "baidu", "pinterest"} {
			f.str("verify_"+name, a["seopress_advanced_advanced_"+name])
		}
	}
	return f
}
