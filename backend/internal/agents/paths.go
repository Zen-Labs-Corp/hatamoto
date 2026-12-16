package agents

import (
	"path"
	"strings"
)

// PublicPath maps a backend request path to the public path a crawler asked
// for, and reports whether it is a crawler-facing file worth recording
// (sitemaps, llms.txt and llms-full.txt). Everything else under /api/v1/public (notably
// /resolve and /page/*, which Next.js calls server-side with its own UA) is not.
func PublicPath(p string) (string, bool) {
	p = strings.TrimPrefix(p, "/api/v1/public")
	switch {
	case p == "/sitemap.xml", p == "/llms.txt", p == "/llms-full.txt",
		strings.HasPrefix(p, "/sitemap-") && strings.HasSuffix(p, ".xml"):
		return p, true
	}
	return "", false
}

// IsFilePath reports whether p is a crawler-facing file (robots.txt, llms.txt,
// sitemaps) rather than a page. Files never belong to an entity, so they skip
// the resolver.
func IsFilePath(p string) bool {
	p = strings.TrimPrefix(p, "/api/v1/public")
	switch {
	case p == "/robots.txt", p == "/llms.txt", p == "/llms-full.txt", p == "/sitemap.xml", p == "/ads.txt", p == "/app-ads.txt",
		strings.HasPrefix(p, "/sitemap-") && strings.HasSuffix(p, ".xml"):
		return true
	}
	return false
}

// unresolvableExt are extensions no page path carries: scripts, configs,
// archives, images, fonts, styles and media. .html and .htm are deliberately
// absent (a page may be served at such a path).
var unresolvableExt = map[string]bool{
	".php": true, ".asp": true, ".aspx": true, ".jsp": true, ".cgi": true, ".pl": true, ".py": true, ".sh": true,
	".env": true, ".ini": true, ".conf": true, ".cfg": true, ".yml": true, ".yaml": true, ".toml": true,
	".sql": true, ".bak": true, ".log": true, ".old": true, ".git": true,
	".zip": true, ".gz": true, ".tgz": true, ".tar": true, ".rar": true, ".7z": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true, ".svg": true, ".ico": true, ".bmp": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	".css": true, ".js": true, ".map": true,
	".mp3": true, ".mp4": true, ".webm": true, ".mov": true, ".avi": true, ".wav": true, ".pdf": true,
}

// unresolvableRoots are first path segments that belong to another CMS, never
// to a page of this site.
var unresolvableRoots = map[string]bool{"wp-content": true, "wp-includes": true, "wp-admin": true}

// IsUnresolvablePath reports whether p can never be a page: not rooted, with a
// query or fragment, with a dot segment, under a foreign CMS root, or ending
// in a script, config or asset extension. Slugs are [a-z0-9-], so no entity
// path has these shapes; such paths skip the resolver.
func IsUnresolvablePath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "?#") {
		return true
	}
	segs := strings.Split(strings.Trim(p, "/"), "/")
	if unresolvableRoots[strings.ToLower(segs[0])] {
		return true
	}
	for _, s := range segs {
		if strings.HasPrefix(s, ".") {
			return true
		}
	}
	return unresolvableExt[strings.ToLower(path.Ext(segs[len(segs)-1]))]
}
