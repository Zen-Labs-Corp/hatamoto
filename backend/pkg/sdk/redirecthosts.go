package sdk

import (
	"fmt"
	"slices"
	"strings"
)

// validateRedirectHosts checks Manifest.RedirectHosts (SDK 0.32). It is inert
// when the list is empty, so older manifests are unaffected.
func (m Manifest) validateRedirectHosts() error {
	if len(m.RedirectHosts) == 0 {
		return nil
	}
	if ok, _ := Satisfies("0.31.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: redirect_hosts needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name)
	}
	if len(m.RedirectHosts) > MaxRedirectHosts {
		return fmt.Errorf("sdk: plugin %q: redirect_hosts has %d entries, at most %d", m.Name, len(m.RedirectHosts), MaxRedirectHosts)
	}
	for i, h := range m.RedirectHosts {
		if !exactHost(h) {
			return fmt.Errorf("sdk: plugin %q: redirect_hosts entry %q is not an exact lowercase host name", m.Name, h)
		}
		if slices.Contains(m.RedirectHosts[:i], h) {
			return fmt.Errorf("sdk: plugin %q: redirect_hosts lists %q twice", m.Name, h)
		}
		if !slices.Contains(m.AllowedHosts, h) {
			return fmt.Errorf("sdk: plugin %q: redirect_hosts entry %q is not in allowed_hosts", m.Name, h)
		}
	}
	return nil
}

// exactHost reports whether h is a lowercase LDH host name of at least two
// labels (each 1..63 bytes, no leading or trailing '-'), at most 253 bytes.
// That refuses wildcards, ports, schemes, paths, uppercase, non-ASCII and
// trailing dots in one rule, and an IPv4 literal (all-digit last label).
func exactHost(h string) bool {
	if len(h) == 0 || len(h) > 253 {
		return false
	}
	labels, start := 0, 0
	for i := 0; i <= len(h); i++ {
		if i < len(h) && h[i] != '.' {
			c := h[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
			continue
		}
		n := i - start
		if n < 1 || n > 63 || h[start] == '-' || h[i-1] == '-' {
			return false
		}
		labels++
		start = i + 1
	}
	// An all-digit last label is an IPv4 literal (or a bad one), never a DNS name.
	last := h[strings.LastIndexByte(h, '.')+1:]
	return labels >= 2 && strings.Trim(last, "0123456789") != ""
}
