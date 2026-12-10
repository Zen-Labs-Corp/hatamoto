package urlpattern

import (
	"path"
	"strings"
)

// SlashEligible reports whether an on-site path takes a trailing slash in the
// slash form: absolute (a single leading "/", never "//" or "/\"), not "/",
// not already ending in "/", and its last segment has no file extension.
func SlashEligible(p string) bool {
	if len(p) < 2 || p[0] != '/' || strings.HasSuffix(p, "/") {
		return false
	}
	// "//" and "/\" both read as protocol-relative to browsers.
	if p[1] == '/' || p[1] == '\\' {
		return false
	}
	return path.Ext(p[strings.LastIndexByte(p, '/')+1:]) == ""
}

// PublicPath returns the public form of an on-site path, keeping any query and
// fragment. With slash false it returns p unchanged.
func PublicPath(p string, slash bool) string {
	if !slash {
		return p
	}
	base, rest := p, ""
	if cut := strings.IndexAny(p, "?#"); cut >= 0 {
		base, rest = p[:cut], p[cut:]
	}
	if !SlashEligible(base) {
		return p
	}
	return base + "/" + rest
}
