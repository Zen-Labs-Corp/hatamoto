package mcpoauth

import (
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/idna"
)

// ErrRedirectURI is a redirect address that ADR 0020 Decision 3 does not allow.
var ErrRedirectURI = errors.New("mcpoauth: redirect uri not allowed")

// ValidRedirectURI checks one address a client registers: absolute, at most 2048 bytes, no
// fragment, no userinfo; https with a host, or http on 127.0.0.1 / [::1] (any port). localhost
// and private-use schemes are refused.
func ValidRedirectURI(raw string) error {
	if raw == "" || len(raw) > 2048 || strings.Contains(raw, "#") {
		return ErrRedirectURI
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Opaque != "" || u.User != nil || u.Host == "" {
		return ErrRedirectURI
	}
	if _, ok := asciiHost(u); !ok { // RedirectWith and RedirectOrigin must be able to use it later
		return ErrRedirectURI
	}
	switch {
	case u.Scheme == "https" && u.Hostname() != "":
		return nil
	case u.Scheme == "http" && loopbackHost(u.Hostname()):
		return nil
	}
	return ErrRedirectURI
}

func loopbackHost(h string) bool { return h == "127.0.0.1" || h == "::1" }

// MatchRedirect reports whether got is one of registered: byte-exact, or (RFC 8252 7.3) the
// same http loopback address with only the port differing.
func MatchRedirect(registered []string, got string) bool {
	if slices.Contains(registered, got) {
		return true
	}
	g, ok := loopbackURL(got)
	if !ok {
		return false
	}
	for _, r := range registered {
		if u, ok := loopbackURL(r); ok && u.Hostname() == g.Hostname() &&
			u.EscapedPath() == g.EscapedPath() && u.RawQuery == g.RawQuery {
			return true
		}
	}
	return false
}

// loopbackURL parses s and reports whether it is an http loopback address without a fragment.
func loopbackURL(s string) (*url.URL, bool) {
	if strings.Contains(s, "#") {
		return nil, false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.User != nil || !loopbackHost(u.Hostname()) {
		return nil, false
	}
	return u, true
}

// RedirectWith returns raw (a registered, validated redirect address) with params added to
// its query, as RFC 6749 4.1.2 asks: the registered query is kept, bytes a query may not hold
// raw (space, non-ASCII, quotes, <, >, a stray %, ...) are percent-encoded, the path is escaped
// and an IDN host becomes ASCII. No fragment is ever added.
func RedirectWith(raw string, params url.Values) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Fragment != "" || strings.Contains(raw, "#") || u.Host == "" || u.Scheme == "" {
		return "", ErrRedirectURI
	}
	host, ok := asciiHost(u)
	if !ok {
		return "", ErrRedirectURI
	}
	q := escapeQuery(u.RawQuery)
	if p := params.Encode(); p != "" {
		if q != "" {
			q += "&"
		}
		q += p
	}
	out := u.Scheme + "://" + host + u.EscapedPath()
	if q != "" {
		out += "?" + q
	}
	return out, nil
}

// RedirectOrigin is scheme://ascii-host[:port] of raw, for showing where a client returns;
// "" when raw does not parse.
func RedirectOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Scheme == "" || u.Host == "" {
		return ""
	}
	host, ok := asciiHost(u)
	if !ok {
		return ""
	}
	return u.Scheme + "://" + host
}

// asciiHost returns u's host with an IDN name converted to ASCII, the port kept and an IPv6
// literal bracketed.
func asciiHost(u *url.URL) (string, bool) {
	h := u.Hostname()
	if h == "" {
		return "", false
	}
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	} else {
		a, err := idna.Lookup.ToASCII(h)
		if err != nil || a == "" {
			return "", false
		}
		h = a
	}
	if port := u.Port(); port != "" {
		return net.JoinHostPort(strings.Trim(h, "[]"), port), true
	}
	return h, true
}

// escapeQuery keeps the bytes RFC 3986 allows in a query (pchar, "/", "?") and every valid
// %XX, and percent-encodes the rest. It never reorders or rewrites keys.
func escapeQuery(q string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c == '%' && i+2 < len(q) && isHex(q[i+1]) && isHex(q[i+2]):
			b.WriteString(q[i : i+3])
			i += 2
		case queryByteOK(c):
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func queryByteOK(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("-._~!$&()*+,;=:@/?", c) >= 0
}
