package urlpattern

import (
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// slugPathRe is one or more slugs joined by "/": what the path of a page looks
// like. A dot never matches, so a file name with an extension never does.
var slugPathRe = regexp.MustCompile(`^[a-z0-9]+(?:-+[a-z0-9]+)*(?:/[a-z0-9]+(?:-+[a-z0-9]+)*)*$`)

// MediaPagePath reports whether p, "/media" itself or a path under it, may be
// a page's address. /media is the directory of uploaded files, but Media is
// also a common page name (/media/, /media/press/). Uploads are stored in a
// folder named by a UUID and carry a file extension; neither is a page.
//
// The file handler, the site access gate and the static export must agree on
// it: a path one of them takes for a file and another for a page would let a
// page past the site password.
func MediaPagePath(p string) bool {
	if p == "/media" || p == "/media/" {
		return true
	}
	rest, ok := strings.CutPrefix(p, "/media/")
	if !ok {
		return false
	}
	rest = strings.TrimSuffix(rest, "/")
	if !slugPathRe.MatchString(rest) {
		return false
	}
	first, _, _ := strings.Cut(rest, "/")
	_, err := uuid.Parse(first)
	return err != nil
}
