package app

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"hatamoto.dev/core/internal/themecsp"
)

var (
	fontFaceRe = regexp.MustCompile(`(?is)@font-face\s*\{[^}]*\}`)
	cssURLRe   = regexp.MustCompile(`(?i)url\(\s*['"]?([^'")\s]+)`)
	importRe   = regexp.MustCompile(`(?i)@import\s+(?:url\(\s*)?['"]?([^'")\s;]+)`)
	linkRe     = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRe     = regexp.MustCompile(`(?is)([a-z-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// themeURLWarnings lists one line per font or stylesheet URL in the theme's
// .css and .html files that the public policy would block: a foreign URL
// (https://, http:// or //) whose https origin is not in the matching list.
// Files come in name order, URLs in order of appearance within a kind,
// de-duplicated per file.
func themeURLWarnings(files map[string][]byte, h themecsp.Hosts) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		if ext := strings.ToLower(path.Ext(name)); ext == ".css" || ext == ".html" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var out []string
	for _, name := range names {
		src := string(files[name])
		var fonts, styles []string
		for _, block := range fontFaceRe.FindAllString(src, -1) {
			for _, m := range cssURLRe.FindAllStringSubmatch(block, -1) {
				fonts = append(fonts, m[1])
			}
		}
		for _, m := range importRe.FindAllStringSubmatch(src, -1) {
			styles = append(styles, m[1])
		}
		if strings.ToLower(path.Ext(name)) == ".html" {
			for _, tag := range linkRe.FindAllString(src, -1) {
				if kind, u := linkURL(tag); kind == "font" {
					fonts = append(fonts, u)
				} else if kind == "style" {
					styles = append(styles, u)
				}
			}
		}
		for _, u := range uniqueBlocked(fonts, h.Font) {
			out = append(out, fmt.Sprintf("%s: font URL %s is blocked by the page policy (font-src 'self'). Self-host the file under assets/fonts/, or list its host in theme.json csp.fontHosts.", printable(name), printable(u)))
		}
		for _, u := range uniqueBlocked(styles, h.Style) {
			out = append(out, fmt.Sprintf("%s: stylesheet %s is blocked by the page policy (style-src 'self'). Self-host it under assets/fonts/, or list its host in theme.json csp.styleHosts.", printable(name), printable(u)))
		}
	}
	return out
}

// printable returns s unchanged when every rune is printable, else s quoted
// with escapes, so theme-controlled text cannot add lines or terminal codes.
func printable(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0 {
		return s
	}
	return strconv.Quote(s)
}

// linkURL classifies a <link> tag: "font" (preload as=font), "style"
// (stylesheet, or preload as=style) or "" (anything else, or no href).
func linkURL(tag string) (kind, href string) {
	attrs := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
		attrs[strings.ToLower(m[1])] = html.UnescapeString(m[2] + m[3] + m[4])
	}
	rel := strings.Fields(strings.ToLower(attrs["rel"]))
	switch {
	case slices.Contains(rel, "stylesheet"):
		kind = "style"
	case slices.Contains(rel, "preload"):
		switch strings.ToLower(attrs["as"]) {
		case "font":
			kind = "font"
		case "style":
			kind = "style"
		}
	}
	return kind, attrs["href"]
}

// uniqueBlocked returns the distinct urls the policy would block, in order.
func uniqueBlocked(urls, hosts []string) []string {
	var out []string
	for _, u := range urls {
		if blocked(u, hosts) && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// blocked reports whether raw is a foreign URL that hosts do not cover. Local
// URLs and URLs with a template action are never reported.
func blocked(raw string, hosts []string) bool {
	if strings.Contains(raw, "{{") {
		return false
	}
	low := strings.ToLower(raw)
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "//") {
		return false
	}
	if strings.HasPrefix(low, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return true
	}
	if u.Scheme != "https" || u.Port() != "" {
		return true
	}
	return !slices.Contains(hosts, "https://"+strings.ToLower(u.Hostname()))
}
