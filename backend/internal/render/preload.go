package render

import (
	"html"
	"html/template"
	"path"
	"strings"
)

// MaxThemePreload is the most files a theme can preload (theme.json "preload").
// Each one competes with the stylesheet for the first bytes of bandwidth, so
// the list is for the one or two fonts or images every page needs at once.
const MaxThemePreload = 4

// preloadTypes maps the extension of a file a theme may preload to its fetch
// destination and, for a font, its MIME type.
var preloadTypes = map[string]struct{ as, mime string }{
	".woff2": {"font", "font/woff2"},
	".woff":  {"font", "font/woff"},
	".ttf":   {"font", "font/ttf"},
	".otf":   {"font", "font/otf"},
	".avif":  {"image", ""},
	".webp":  {"image", ""},
	".png":   {"image", ""},
	".jpg":   {"image", ""},
	".jpeg":  {"image", ""},
	".svg":   {"image", ""},
}

// themePreloadHead returns the <link rel="preload"> tags for the theme's
// "preload" list, one per usable entry. Each href is the versioned address
// (asset) the stylesheet or template uses for the same file, so the browser
// matches the preloaded response to the later request and the file is fetched
// once. Fonts carry crossorigin, which a font request always needs. Entries
// that are not a font or image, are not valid asset names or name no file in
// the chain are skipped; duplicates count once.
func themePreloadHead(c Chain, names []string) template.HTML {
	var b strings.Builder
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimPrefix(strings.TrimPrefix(n, AssetPrefix), "/")
		if seen[n] || len(seen) >= MaxThemePreload {
			continue
		}
		pt, ok := preloadTypes[strings.ToLower(path.Ext(n))]
		if !ok {
			continue
		}
		href := versionedAssetURL(c, n)
		if !strings.Contains(href, "?") { // no such file
			continue
		}
		seen[n] = true
		b.WriteString(`<link rel="preload" href="` + html.EscapeString(href) + `" as="` + pt.as + `"`)
		if pt.mime != "" {
			b.WriteString(` type="` + pt.mime + `" crossorigin`)
		}
		b.WriteString(`>`)
	}
	return template.HTML(b.String()) // #nosec G203 -- every value is a validated asset path, a constant or HTML-escaped
}
