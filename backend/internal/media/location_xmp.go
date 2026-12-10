package media

import (
	"bytes"
	"regexp"
	"strings"
)

// xmpLocationNS maps a namespace URI to the local names removed under it.
// Any local name starting with GPS/Gps is removed in every namespace (see
// xmpIsLocation).
var xmpLocationNS = map[string][]string{
	"http://ns.adobe.com/photoshop/1.0/":          {"City", "State", "Country"},
	"http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/": {"Location", "CountryCode"},
	"http://iptc.org/std/Iptc4xmpExt/2008-02-29/": {"LocationCreated", "LocationShown"},
}

var (
	xmpNSDecl  = regexp.MustCompile(`xmlns:([A-Za-z_][\w.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	xmpElement = regexp.MustCompile(`<([A-Za-z_][\w.-]*):([A-Za-z_][\w.-]*)`)
	xmpAttr    = regexp.MustCompile(`\s([A-Za-z_][\w.-]*):([A-Za-z_][\w.-]*)\s*=\s*("[^"]*"|'[^']*')`)
)

// blankXMPLocation overwrites location properties in an XMP packet with
// spaces of the same length, IN PLACE: attributes P:Name="..." and elements
// <P:Name ...>...</P:Name> or <P:Name .../>. Any property whose local name
// starts with "GPS" or "Gps" is blanked too. XMP packets tolerate whitespace
// between properties, so the packet stays well-formed. Returns whether
// anything changed.
func blankXMPLocation(xmp []byte) (changed bool) {
	names := map[string]bool{} // "prefix:Local" bound to a location namespace
	for _, m := range xmpNSDecl.FindAllSubmatch(xmp, -1) {
		uri := string(m[2])
		if uri == "" {
			uri = string(m[3])
		}
		for _, local := range xmpLocationNS[uri] {
			names[string(m[1])+":"+local] = true
		}
	}
	isLoc := func(prefix, local []byte) bool {
		return bytes.HasPrefix(local, []byte("GPS")) || bytes.HasPrefix(local, []byte("Gps")) ||
			names[string(prefix)+":"+string(local)]
	}
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			xmp[i] = ' '
		}
		changed = true
	}

	// Elements first (they may contain attributes and children), then
	// attributes of what is left. Every scan below moves forward for good, so
	// the work stays linear: an unterminated start tag blanks the rest of the
	// packet, and a closing tag found missing once is not searched for again.
	noClose := map[string]bool{}
	for pos := 0; pos < len(xmp); {
		m := xmpElement.FindSubmatchIndex(xmp[pos:])
		if m == nil {
			break
		}
		start := pos + m[0]
		nameEnd := pos + m[1]
		prefix, local := xmp[pos+m[2]:pos+m[3]], xmp[pos+m[4]:pos+m[5]]
		pos = nameEnd
		if !isLoc(prefix, local) {
			continue
		}
		tagEnd := xmpTagEnd(xmp, nameEnd) // index just past '>'
		if tagEnd < 0 {                   // malformed: nothing after it can be trusted
			blank(start, len(xmp))
			break
		}
		end := tagEnd
		if xmp[tagEnd-2] != '/' {
			closing := "</" + string(prefix) + ":" + string(local) + ">"
			if !noClose[closing] {
				if i := bytes.Index(xmp[tagEnd:], []byte(closing)); i >= 0 {
					end = tagEnd + i + len(closing)
				} else {
					noClose[closing] = true
				}
			}
		}
		blank(start, end)
		pos = end
	}
	for pos := 0; pos < len(xmp); {
		m := xmpAttr.FindSubmatchIndex(xmp[pos:])
		if m == nil {
			break
		}
		prefix, local := xmp[pos+m[2]:pos+m[3]], xmp[pos+m[4]:pos+m[5]]
		from, to := pos+m[2], pos+m[1]
		pos = to
		if isLoc(prefix, local) && !strings.EqualFold(string(prefix), "xmlns") {
			blank(from, to)
		}
	}
	return changed
}

// xmpTagEnd returns the index just past the '>' that closes the start tag
// whose name ends at from, skipping quoted attribute values; -1 if unclosed.
func xmpTagEnd(b []byte, from int) int {
	var quote byte
	for i := from; i < len(b); i++ {
		c := b[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i + 1
		}
	}
	return -1
}
