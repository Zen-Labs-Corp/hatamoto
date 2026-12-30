package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The limiter keys on the client address GetClientIP derives: X-Forwarded-For
// counts only from a trusted proxy. Behind an unlisted proxy every visitor
// shares the proxy's bucket, and a client cannot get a fresh bucket by sending
// its own header; once the proxy is listed each visitor has a bucket.
func TestRateLimiterHonoursForwardedForOnlyFromTrustedProxies(t *testing.T) {
	t.Cleanup(func() { SetTrustedProxies(nil) })
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	hit := func(h http.Handler, peer, xff string) int {
		req := httptest.NewRequest("GET", "/x", nil)
		req.RemoteAddr = peer
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	SetTrustedProxies(nil) // default: loopback only
	h := NewRateLimiter(0.001, 2).Middleware(ok)
	hit(h, "10.0.0.5:1", "198.51.100.1")
	hit(h, "10.0.0.5:2", "198.51.100.2")
	if got := hit(h, "10.0.0.5:3", "198.51.100.3"); got != http.StatusTooManyRequests {
		t.Fatalf("an unlisted proxy's visitors must share one bucket, third = %d", got)
	}

	SetTrustedProxies([]string{"10.0.0.0/8"})
	h = NewRateLimiter(0.001, 2).Middleware(ok)
	for i, xff := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3", "198.51.100.4"} {
		if got := hit(h, "10.0.0.5:1", xff); got != http.StatusOK {
			t.Fatalf("visitor %d behind a trusted proxy = %d, want its own bucket", i+1, got)
		}
	}
	// A client that is not a trusted proxy cannot pick its bucket.
	h = NewRateLimiter(0.001, 2).Middleware(ok)
	hit(h, "203.0.113.9:1", "198.51.100.1")
	hit(h, "203.0.113.9:2", "198.51.100.2")
	if got := hit(h, "203.0.113.9:3", "198.51.100.3"); got != http.StatusTooManyRequests {
		t.Fatalf("a forged header from an untrusted peer got a fresh bucket: %d", got)
	}
}
