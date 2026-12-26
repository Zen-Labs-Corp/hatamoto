package mcpoauth

import (
	"errors"
	"net/url"
	"slices"
	"strings"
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
