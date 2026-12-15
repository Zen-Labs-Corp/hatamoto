package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Every refusal of a ticketed frame must forbid framing (X-Frame-Options DENY,
// CSP frame-ancestors 'none'); only a verified ticket may answer frameable.
func TestFrameRefusalDeniesFraming(t *testing.T) {
	t.Parallel()

	g, _, _ := newPackageRig(t)
	g.a.deps.Content.Preview = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("preview")) })
	owner := g.sessions.byToken["owner-token"].ID
	frame := map[string]string{"Sec-Fetch-Dest": "iframe", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "same-origin"}
	eid := uuid.New()

	type surface struct {
		name string
		// url builds the frame URL for a ticket ("" = none).
		url func(tok string) string
		// mint returns a fresh valid ticket for the surface.
		mint func() string
	}
	surfaces := []surface{
		{
			"preview",
			func(tok string) string {
				p := "/admin/entities/" + eid.String() + "/edit/preview"
				if tok == "" {
					return p
				}
				return p + "/" + tok
			},
			func() string { return g.a.tickets.mint(ticketPreview, owner, eid.String(), []byte("{}")) },
		},
		{
			"changeset frame",
			func(tok string) string {
				p := "/admin/changesets/42/frame/1"
				if tok == "" {
					return p
				}
				return p + "/" + tok
			},
			func() string { return g.a.tickets.mint(ticketChangesetPreview, owner, changesetTarget(42, 1), nil) },
		},
		{
			"plugin ui",
			func(tok string) string {
				p := "/plugin-ui/hello/index.html"
				if tok == "" {
					return p
				}
				return p + "?t=" + tok
			},
			func() string { return g.a.tickets.mint(ticketPluginUI, owner, "hello/index.html", nil) },
		},
	}

	assertDenied := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		h := rec.Header()
		if rec.Code != http.StatusNotFound {
			t.Errorf("status %d, want 404", rec.Code)
		}
		if got := h.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("X-Frame-Options %q, want DENY", got)
		}
		csps := h.Values("Content-Security-Policy")
		if len(csps) == 0 {
			t.Errorf("no Content-Security-Policy, want frame-ancestors 'none'")
		}
		for _, csp := range csps {
			if strings.Contains(csp, "frame-ancestors 'self'") {
				t.Errorf("Content-Security-Policy %q still allows 'self'", csp)
			}
		}
		if !strings.Contains(strings.Join(csps, ","), "frame-ancestors 'none'") {
			t.Errorf("Content-Security-Policy %q, want frame-ancestors 'none'", csps)
		}
	}

	for _, s := range surfaces {
		t.Run(s.name, func(t *testing.T) {
			t.Run("no ticket", func(t *testing.T) {
				assertDenied(t, g.do("GET", s.url(""), "owner-token", nil, frame))
			})
			t.Run("malformed ticket", func(t *testing.T) {
				assertDenied(t, g.do("GET", s.url("x"), "owner-token", nil, frame))
			})
			t.Run("spent ticket", func(t *testing.T) {
				tok := s.mint()
				// A changeset frame needs the decide right to consume; the spent
				// case is the refusal either way.
				g.do("GET", s.url(tok), "owner-token", nil, frame)
				assertDenied(t, g.do("GET", s.url(tok), "owner-token", nil, frame))
			})
		})
	}

	// A valid ticket still answers frameable.
	for _, s := range surfaces {
		if s.name == "changeset frame" {
			continue // its handler needs the changeset store; covered by the refusal cases above
		}
		t.Run(s.name+" valid", func(t *testing.T) {
			rec := g.do("GET", s.url(s.mint()), "owner-token", nil, frame)
			h := rec.Header()
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d, want 200", rec.Code)
			}
			if h.Get("X-Frame-Options") != "SAMEORIGIN" {
				t.Errorf("X-Frame-Options %q, want SAMEORIGIN", h.Get("X-Frame-Options"))
			}
			if csp := h.Get("Content-Security-Policy"); csp != "" && !strings.Contains(csp, "frame-ancestors 'self'") {
				t.Errorf("Content-Security-Policy %q, want frame-ancestors 'self'", csp)
			}
		})
	}
}

// denyFraming keeps every CSP header (a second required policy survives) and
// forces frame-ancestors 'none'.
func TestDenyFramingKeepsAllPolicies(t *testing.T) {
	t.Parallel()

	h := http.Header{}
	h.Add("Content-Security-Policy", "default-src 'self'; FRAME-ANCESTORS 'self'")
	h.Add("Content-Security-Policy", "sandbox allow-same-origin; script-src 'none'")
	denyFraming(h)
	got := h.Values("Content-Security-Policy")
	if len(got) != 2 {
		t.Fatalf("policies %q, want both kept", got)
	}
	if got[0] != "default-src 'self'; frame-ancestors 'none'" {
		t.Errorf("first policy %q", got[0])
	}
	if got[1] != "sandbox allow-same-origin; script-src 'none'" {
		t.Errorf("second policy %q changed", got[1])
	}
	if h.Get("X-Frame-Options") != "DENY" {
		t.Errorf("X-Frame-Options %q", h.Get("X-Frame-Options"))
	}

	h = http.Header{}
	h.Add("Content-Security-Policy", "script-src 'none'")
	denyFraming(h)
	if got := h.Values("Content-Security-Policy"); len(got) != 2 || got[0] != "script-src 'none'" || got[1] != "frame-ancestors 'none'" {
		t.Errorf("policies %q, want original plus separate frame-ancestors 'none'", got)
	}
}
