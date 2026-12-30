package admin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"regexp"
)

type ctxKey int

const (
	nonceKey ctxKey = iota
	csrfKey
	userKey
	sessionKey
	branchKey
	branchLostKey
)

// Nonce returns the CSP nonce of the request ("" outside admin routes).
func Nonce(ctx context.Context) string {
	n, _ := ctx.Value(nonceKey).(string)
	return n
}

func newNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// cspHeader is strict regardless of CSP_ENFORCE: no unsafe-inline, every
// inline <script>/<style> must carry the per-request nonce.
//
// previewHost, when set, is the one extra origin the page may frame (the
// changeset preview host); "" keeps frames to the admin's own origin.
func cspHeader(nonce string, frame bool, previewHost string) string {
	ancestors := "'none'"
	if frame {
		ancestors = "'self'"
	}
	frameSrc := "'self'"
	if previewHost != "" {
		frameSrc += " https://" + previewHost
	}
	return "default-src 'none'; script-src 'self' 'nonce-" + nonce + "'; style-src 'self' 'nonce-" + nonce + "'; " +
		"img-src 'self' data: blob: https:; font-src 'self'; connect-src 'self'; frame-src " + frameSrc + "; form-action 'self'; " +
		"base-uri 'none'; object-src 'none'; frame-ancestors " + ancestors + "; manifest-src 'self'"
}

// secureHeaders mints the nonce and sets the admin's own strict headers,
// replacing the lax global CSP and X-Frame-Options (the v1-12 canvas and v1-13
// preview iframe same-origin pages). Admin HTML is never cached.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := newNonce()
		h := w.Header()
		h.Del("Content-Security-Policy-Report-Only")
		frame := frameable(r.Context())
		h.Set("Content-Security-Policy", cspHeader(nonce, frame, ""))
		if frame {
			h.Set("X-Frame-Options", "SAMEORIGIN")
		} else {
			h.Set("X-Frame-Options", "DENY")
		}
		h.Set("Cache-Control", "no-store")
		h.Add("Vary", "Cookie")
		// The htmx headers pick page vs fragment (htmx.go), so caches must key on them.
		h.Add("Vary", hxRequestHeader)
		h.Add("Vary", hxTargetHeader)
		h.Add("Vary", hxRequestTypeHeader)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), nonceKey, nonce)))
	})
}

var frameAncestorsRe = regexp.MustCompile(`(?i)frame-ancestors[^;]*`)

// denyFraming makes a response unframable: X-Frame-Options DENY and CSP
// frame-ancestors 'none'. Every Content-Security-Policy header is kept; each
// one naming frame-ancestors is forced to 'none', and when none does, a
// separate frame-ancestors 'none' policy is added. A refused frame must never
// stay frameable.
func denyFraming(h http.Header) {
	h.Set("X-Frame-Options", "DENY")
	const key = "Content-Security-Policy"
	values := h.Values(key)
	found := false
	for i, v := range values {
		if frameAncestorsRe.MatchString(v) {
			values[i] = frameAncestorsRe.ReplaceAllLiteralString(v, "frame-ancestors 'none'")
			found = true
		}
	}
	if !found {
		h.Add(key, "frame-ancestors 'none'")
	}
}
