package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/tags"
	"hatamoto.dev/core/internal/testutil"
)

type fakeTrackingStore struct {
	set   tags.Settings
	saves int
}

func (f *fakeTrackingStore) Get(context.Context) (tags.Settings, error) { return f.set, nil }
func (f *fakeTrackingStore) Save(_ context.Context, s tags.Settings) error {
	f.saves++
	f.set = s
	return nil
}

type fakeAccessStore struct {
	set   siteaccess.Settings
	saves int
}

func (f *fakeAccessStore) Get(context.Context) (siteaccess.Settings, error) { return f.set, nil }
func (f *fakeAccessStore) Save(_ context.Context, s siteaccess.Settings) error {
	f.saves++
	f.set = s
	return nil
}

type auditCall struct {
	action, target string
	detail         map[string]any
}

// trackingAccessFixture wires fake stores into the handlers.
type trackingAccessFixture struct {
	tracking *fakeTrackingStore
	access   *fakeAccessStore
	audits   []auditCall
	h        *trackingAccessHandlers
}

func newTrackingAccessFixture() *trackingAccessFixture {
	f := &trackingAccessFixture{
		tracking: &fakeTrackingStore{set: tags.Defaults()},
		access:   &fakeAccessStore{set: siteaccess.Settings{Mode: siteaccess.ModeOpen, RetryAfter: 3600, Heading: "Hi"}},
	}
	f.h = &trackingAccessHandlers{
		tracking:   f.tracking,
		access:     f.access,
		invalidate: func(context.Context) {},
		hash:       func(_ context.Context, p string) (string, error) { return "hash-of-" + strings.ToUpper(p[:1]), nil },
		audit: func(_ *http.Request, action, target string, detail map[string]any) {
			f.audits = append(f.audits, auditCall{action, target, detail})
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return f
}

// trackingAccessRouter mounts the routes under /api/v1 behind the key-or-session auth the
// server uses; the session fallback injects role (none when "").
func trackingAccessRouter(role string, h *trackingAccessHandlers, keys map[string]*auth.APIKey) http.Handler {
	mux := http.NewServeMux()
	r := httpx.NewGroup(mux, "/api/v1", middleware.AuthOrAPIKey(seoKeyValidator{keys}, nil, injectRole(role)))
	mountTrackingAccessSettings(r, h)
	return mux
}

func (f *trackingAccessFixture) do(method, path, body string) (int, string) {
	rec := doSiteKey(trackingAccessRouter("owner", f.h, nil), method, path, "", body)
	return rec.Code, rec.Body.String()
}

const (
	trackingPath   = "/api/v1/settings/tracking/"
	siteAccessPath = "/api/v1/settings/site-access/"
)

func TestTrackingREST_GetShape(t *testing.T) {
	f := newTrackingAccessFixture()
	f.tracking.set.MovedFrom = []string{"old-plugin"}
	f.tracking.set.NoticeDismissed = true
	code, body := f.do(http.MethodGet, trackingPath, "")
	testutil.Equal(t, 200, code)
	var m map[string]any
	testutil.NoError(t, jsonx.Unmarshal([]byte(body), &m, jsonx.Stored))
	for _, k := range []string{"exclude_signed_in", "vendors", "extra_hosts"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %q: %s", k, body)
		}
	}
	testutil.Equal(t, 3, len(m))
	if hosts, ok := m["extra_hosts"].([]any); !ok || len(hosts) != 0 {
		t.Errorf("extra_hosts = %#v, want []", m["extra_hosts"])
	}
}

func TestTrackingREST_PutMergesAndAudits(t *testing.T) {
	f := newTrackingAccessFixture()
	code, body := f.do(http.MethodPut, trackingPath, `{"vendors":{"ga4":{"enabled":true,"id":"G-ABC123"}}}`)
	testutil.Equal(t, 200, code)
	testutil.Equal(t, true, f.tracking.set.Vendors["ga4"].Enabled)
	testutil.Equal(t, "G-ABC123", f.tracking.set.Vendors["ga4"].ID)
	if !strings.Contains(body, `"G-ABC123"`) {
		t.Errorf("response lacks the saved id: %s", body)
	}
	testutil.Equal(t, 1, len(f.audits))
	testutil.Equal(t, "tracking.settings", f.audits[0].action)
	testutil.Equal(t, "tracking", f.audits[0].target)
	if got, _ := f.audits[0].detail["enabled"].([]string); len(got) != 1 || got[0] != "ga4" {
		t.Errorf("audit enabled = %v", f.audits[0].detail["enabled"])
	}

	code, _ = f.do(http.MethodPut, trackingPath, `{"vendors":{"ga4":{"enabled":false}}}`)
	testutil.Equal(t, 200, code)
	testutil.Equal(t, false, f.tracking.set.Vendors["ga4"].Enabled)
	testutil.Equal(t, "G-ABC123", f.tracking.set.Vendors["ga4"].ID)

	code, _ = f.do(http.MethodPut, trackingPath, `{"exclude_signed_in":false,"extra_hosts":[" Widget.Example.com "]}`)
	testutil.Equal(t, 200, code)
	testutil.Equal(t, false, f.tracking.set.ExcludeSignedIn)
	testutil.Equal(t, "widget.example.com", strings.Join(f.tracking.set.ExtraHosts, ","))
}

func TestTrackingREST_PutDropsImpossibleFlags(t *testing.T) {
	f := newTrackingAccessFixture()
	code, _ := f.do(http.MethodPut, trackingPath, `{"vendors":{"ga4":{"enabled":true,"id":"G-ABC123","custom_html":true,"custom_js":true}}}`)
	testutil.Equal(t, 200, code)
	st := f.tracking.set.Vendors["ga4"]
	testutil.Equal(t, false, st.CustomHTML)
	testutil.Equal(t, false, st.CustomJS)
}

func TestTrackingREST_PutRejects(t *testing.T) {
	hosts := make([]string, 21)
	for i := range hosts {
		hosts[i] = `"h` + string(rune('a'+i)) + `.example.com"`
	}
	for name, tc := range map[string]struct{ body, field string }{
		"bad id":       {`{"vendors":{"ga4":{"enabled":true,"id":"nope"}}}`, "ga4"},
		"unknown":      {`{"vendors":{"nope":{"enabled":true}}}`, "nope"},
		"bad host":     {`{"extra_hosts":["not a host"]}`, tags.ExtraHostsField},
		"too many":     {`{"extra_hosts":[` + strings.Join(hosts, ",") + `]}`, tags.ExtraHostsField},
		"enabled noid": {`{"vendors":{"ga4":{"enabled":true}}}`, "ga4"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTrackingAccessFixture()
			code, body := f.do(http.MethodPut, trackingPath, tc.body)
			testutil.Equal(t, 400, code)
			var resp settingsValidationBody
			testutil.NoError(t, jsonx.Unmarshal([]byte(body), &resp, jsonx.Stored))
			testutil.Equal(t, "invalid tracking settings", resp.Error)
			if len(resp.Errors) == 0 || resp.Errors[0].Field != tc.field {
				t.Errorf("errors = %+v, want field %q", resp.Errors, tc.field)
			}
			testutil.Equal(t, 0, f.tracking.saves)
			testutil.Equal(t, 0, len(f.audits))
		})
	}
	f := newTrackingAccessFixture()
	// Admin page state is not part of the request type: an unknown field is ignored.
	code, _ := f.do(http.MethodPut, trackingPath, `{"notice_dismissed":true,"moved_from":["x"]}`)
	testutil.Equal(t, 200, code)
	testutil.Equal(t, false, f.tracking.set.NoticeDismissed)
	testutil.Equal(t, 0, len(f.tracking.set.MovedFrom))
}

func TestSiteAccessREST_GetNeverShowsPassword(t *testing.T) {
	f := newTrackingAccessFixture()
	f.access.set.PasswordHash = "stored-hash-value"
	f.access.set.Epoch = 7
	code, body := f.do(http.MethodGet, siteAccessPath, "")
	testutil.Equal(t, 200, code)
	for _, bad := range []string{"PasswordHash", "password_hash", "epoch", "Epoch", "stored-hash-value"} {
		if strings.Contains(body, bad) {
			t.Errorf("body contains %q: %s", bad, body)
		}
	}
	var m map[string]any
	testutil.NoError(t, jsonx.Unmarshal([]byte(body), &m, jsonx.Stored))
	testutil.Equal(t, 5, len(m))
	testutil.Equal(t, true, m["has_password"])
	testutil.Equal(t, "open", m["mode"])
}

func TestSiteAccessREST_Put(t *testing.T) {
	f := newTrackingAccessFixture()
	code, _ := f.do(http.MethodPut, siteAccessPath, `{"mode":"coming-soon"}`)
	testutil.Equal(t, 200, code)
	testutil.Equal(t, siteaccess.ModeComingSoon, f.access.set.Mode)
	testutil.Equal(t, 3600, f.access.set.RetryAfter)
	testutil.Equal(t, "Hi", f.access.set.Heading)

	f.access.set.Epoch = 2
	f.audits = nil
	code, body := f.do(http.MethodPut, siteAccessPath, `{"mode":"password","password":"correct horse"}`)
	testutil.Equal(t, 200, code)
	if strings.Contains(body, "correct horse") || !strings.Contains(body, `"has_password":true`) {
		t.Errorf("body = %s", body)
	}
	testutil.Equal(t, "hash-of-C", f.access.set.PasswordHash)
	testutil.Equal(t, 3, f.access.set.Epoch)
	testutil.Equal(t, 1, len(f.audits))
	testutil.Equal(t, "site-access.change", f.audits[0].action)
	testutil.Equal(t, "site-access", f.audits[0].target)
	testutil.Equal(t, true, f.audits[0].detail["password_changed"])
	for k, v := range f.audits[0].detail {
		if s, ok := v.(string); ok && strings.Contains(s, "correct horse") {
			t.Errorf("audit %q holds the password", k)
		}
	}
}

func TestSiteAccessREST_PutRejects(t *testing.T) {
	for name, tc := range map[string]struct{ body, field string }{
		"password mode without password": {`{"mode":"password"}`, "password"},
		"retry":                          {`{"retry_after":5}`, "retry_after"},
		"mode":                           {`{"mode":"public"}`, "mode"},
		"short password":                 {`{"password":"short"}`, "password"},
		"long heading":                   {`{"heading":"` + strings.Repeat("a", 121) + `"}`, "heading"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTrackingAccessFixture()
			code, body := f.do(http.MethodPut, siteAccessPath, tc.body)
			testutil.Equal(t, 400, code)
			var resp settingsValidationBody
			testutil.NoError(t, jsonx.Unmarshal([]byte(body), &resp, jsonx.Stored))
			testutil.Equal(t, "invalid site access settings", resp.Error)
			if len(resp.Errors) == 0 || resp.Errors[0].Field != tc.field {
				t.Errorf("errors = %+v, want field %q", resp.Errors, tc.field)
			}
			testutil.Equal(t, 0, f.access.saves)
		})
	}
	f := newTrackingAccessFixture()
	f.access.set.PasswordHash = "keep"
	// The hash and epoch are not part of the request type: unknown fields are ignored.
	code, _ := f.do(http.MethodPut, siteAccessPath, `{"password_hash":"x","epoch":99}`)
	testutil.Equal(t, 200, code)
	testutil.Equal(t, "keep", f.access.set.PasswordHash)
	testutil.Equal(t, 0, f.access.set.Epoch)
}

func TestSiteAccessREST_HashFailureHidesPassword(t *testing.T) {
	f := newTrackingAccessFixture()
	f.h.hash = func(context.Context, string) (string, error) { return "", errors.New("boom") }
	code, body := f.do(http.MethodPut, siteAccessPath, `{"password":"correct horse"}`)
	testutil.Equal(t, 500, code)
	if strings.Contains(body, "correct horse") {
		t.Errorf("body: %s", body)
	}
	testutil.Equal(t, 0, f.access.saves)
}

func TestTrackingAccessREST_NilStores503(t *testing.T) {
	h := &trackingAccessHandlers{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	router := trackingAccessRouter("owner", h, nil)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, trackingPath, ""},
		{http.MethodPut, trackingPath, `{}`},
		{http.MethodGet, siteAccessPath, ""},
		{http.MethodPut, siteAccessPath, `{}`},
	} {
		rec := doSiteKey(router, c.method, c.path, "", c.body)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s: %d, want 503", c.method, c.path, rec.Code)
		}
	}
}
