package server

import (
	"net/url"
	"strings"
)

// trackingParamNames are the exact (lower-case) tracking parameter names; the
// utm_ prefix is handled by isTrackingParam. "ref" is deliberately not here.
var trackingParamNames = map[string]bool{
	"gclid": true, "fbclid": true, "mc_cid": true, "mc_eid": true,
	"msclkid": true, "dclid": true, "_ga": true, "_gl": true,
}

// isTrackingParam reports whether name is an advertising or campaign tracking
// parameter, matched case-insensitively.
func isTrackingParam(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "utm_") || trackingParamNames[n]
}

// stripTrackingQuery removes tracking parameters from a raw query string. A
// query without any is returned unchanged; otherwise the tracking and empty
// segments are dropped and the rest keeps its order and raw bytes, so
// "utm_source=x&page=2" becomes exactly "page=2". A key that does not unescape
// is kept.
func stripTrackingQuery(raw string) string {
	if raw == "" {
		return raw
	}
	segs := strings.Split(raw, "&")
	found := false
	for _, s := range segs {
		if isTrackingSegment(s) {
			found = true
			break
		}
	}
	if !found {
		return raw
	}
	kept := segs[:0]
	for _, s := range segs {
		if s != "" && !isTrackingSegment(s) {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, "&")
}

func isTrackingSegment(seg string) bool {
	key, _, _ := strings.Cut(seg, "=")
	name, err := url.QueryUnescape(key)
	return err == nil && isTrackingParam(name)
}

// withoutTracking returns a copy of q without tracking parameters.
func withoutTracking(q url.Values) url.Values {
	out := make(url.Values, len(q))
	for k, v := range q {
		if !isTrackingParam(k) {
			out[k] = v
		}
	}
	return out
}
