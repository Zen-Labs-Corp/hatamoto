package oauthhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

type fakeStore struct {
	calls []string
	uris  [][]string
	err   error
}

func (f *fakeStore) RegisterClient(_ context.Context, name string, uris []string) (mcpoauth.Client, error) {
	f.calls = append(f.calls, name)
	f.uris = append(f.uris, uris)
	if f.err != nil {
		return mcpoauth.Client{}, f.err
	}
	return mcpoauth.Client{ID: uuid.New(), Name: name, RedirectURIs: uris, CreatedAt: time.Unix(1700000000, 0)}, nil
}

func post(h http.Handler, ct, body, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, RegisterPath, strings.NewReader(body))
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func regHandler(st Store) http.Handler {
	return mount(Deps{Store: st, Origin: testOrigin, Enabled: on})
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var m map[string]string
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return m["error"]
}

func TestRegisterRefusals(t *testing.T) {
	const ok = "https://client.example/cb"
	var list []string
	for i := 0; i < 11; i++ {
		list = append(list, `"https://client.example/`+string(rune('a'+i))+`"`)
	}
	many := strings.Join(list, ",")
	cases := []struct {
		name, ct, body string
		status         int
		code           string
	}{
		{"http non loopback", "application/json", `{"redirect_uris":["http://client.example/cb"]}`, 400, "invalid_redirect_uri"},
		{"localhost", "application/json", `{"redirect_uris":["http://localhost:8123/cb"]}`, 400, "invalid_redirect_uri"},
		{"private scheme", "application/json", `{"redirect_uris":["vendor-app://cb"]}`, 400, "invalid_redirect_uri"},
		{"fragment", "application/json", `{"redirect_uris":["https://client.example/cb#x"]}`, 400, "invalid_redirect_uri"},
		{"userinfo", "application/json", `{"redirect_uris":["https://u@client.example/cb"]}`, 400, "invalid_redirect_uri"},
		{"host not ascii convertible", "application/json", `{"redirect_uris":["https://my_app.example/cb"]}`, 400, "invalid_redirect_uri"},
		{"relative", "application/json", `{"redirect_uris":["/cb"]}`, 400, "invalid_redirect_uri"},
		{"auth method", "application/json", `{"redirect_uris":["` + ok + `"],"token_endpoint_auth_method":"client_secret_basic"}`, 400, "invalid_client_metadata"},
		{"grant type", "application/json", `{"redirect_uris":["` + ok + `"],"grant_types":["password"]}`, 400, "invalid_client_metadata"},
		{"response type", "application/json", `{"redirect_uris":["` + ok + `"],"response_types":["token"]}`, 400, "invalid_client_metadata"},
		{"malformed", "application/json", `{"redirect_uris":`, 400, "invalid_client_metadata"},
		{"content type", "text/plain", `{"redirect_uris":["` + ok + `"]}`, 400, "invalid_client_metadata"},
		{"no content type", "", `{"redirect_uris":["` + ok + `"]}`, 400, "invalid_client_metadata"},
		{"no uris", "application/json", `{"client_name":"x"}`, 400, "invalid_client_metadata"},
		{"empty uris", "application/json", `{"redirect_uris":[]}`, 400, "invalid_client_metadata"},
		{"too many uris", "application/json", `{"redirect_uris":[` + many + `]}`, 400, "invalid_client_metadata"},
		{"too large", "application/json", `{"client_name":"` + strings.Repeat("a", 17<<10) + `"}`, 400, "invalid_client_metadata"},
	}
	for _, c := range cases {
		st := &fakeStore{}
		rec := post(regHandler(st), c.ct, c.body, "192.0.2.1:1234")
		if rec.Code != c.status || errCode(t, rec) != c.code {
			t.Errorf("%s: status %d body %q, want %d %s", c.name, rec.Code, rec.Body.String(), c.status, c.code)
		}
		if len(st.calls) != 0 {
			t.Errorf("%s: store called", c.name)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: cache-control %q", c.name, rec.Header().Get("Cache-Control"))
		}
		if strings.Contains(rec.Body.String(), "client.example") {
			t.Errorf("%s: body echoes input: %q", c.name, rec.Body.String())
		}
	}
}

func TestRegisterValid(t *testing.T) {
	st := &fakeStore{}
	body := `{"client_name":"  Example\tMCP\nclient\u202E ","redirect_uris":["https://client.example/cb","http://127.0.0.1:8123/cb","https://client.example/cb"],"extra":1}`
	rec := post(regHandler(st), "application/json; charset=utf-8", body, "192.0.2.1:1234")
	if rec.Code != http.StatusCreated || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d headers %v body %s", rec.Code, rec.Header(), rec.Body.String())
	}
	var got map[string]any
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(got["client_id"].(string)); err != nil {
		t.Fatalf("client_id = %v", got["client_id"])
	}
	delete(got, "client_id")
	want := map[string]any{
		"client_id_issued_at":        float64(1700000000),
		"client_name":                "Example MCP client",
		"redirect_uris":              []any{"https://client.example/cb", "http://127.0.0.1:8123/cb"},
		"grant_types":                []any{"authorization_code", "refresh_token"},
		"response_types":             []any{"code"},
		"token_endpoint_auth_method": "none",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if len(st.calls) != 1 || st.calls[0] != "Example MCP client" {
		t.Fatalf("calls = %v", st.calls)
	}
}

func TestRegisterStoreErrors(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{mcpoauth.ErrClientCap, 503, "temporarily_unavailable"},
		{mcpoauth.ErrInvalidInput, 400, "invalid_client_metadata"},
		{context.DeadlineExceeded, 500, "server_error"},
	} {
		rec := post(regHandler(&fakeStore{err: c.err}), "application/json", `{"redirect_uris":["https://client.example/cb"]}`, "192.0.2.1:1234")
		if rec.Code != c.status || errCode(t, rec) != c.code || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%v: status %d body %q", c.err, rec.Code, rec.Body.String())
		}
	}
}

func TestRegisterRateLimitPerIP(t *testing.T) {
	h := regHandler(&fakeStore{})
	const body = `{"redirect_uris":["https://client.example/cb"]}`
	for i := 0; i < RegisterBurst; i++ {
		if rec := post(h, "application/json", body, "192.0.2.1:1234"); rec.Code != http.StatusCreated {
			t.Fatalf("request %d: status %d", i+1, rec.Code)
		}
	}
	rec := post(h, "application/json", body, "192.0.2.1:1234")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("11th: status %d headers %v", rec.Code, rec.Header())
	}
	if rec := post(h, "application/json", body, "192.0.2.2:1234"); rec.Code != http.StatusCreated {
		t.Fatalf("other ip: status %d", rec.Code)
	}
}

func TestRegisterOffAndNoStoreAre404(t *testing.T) {
	for name, d := range map[string]Deps{
		"off":      {Store: &fakeStore{}, Origin: testOrigin, Enabled: off},
		"no store": {Origin: testOrigin, Enabled: on},
	} {
		nf := &recordingNotFound{}
		d.NotFound = nf
		rec := post(mount(d), "application/json", `{"redirect_uris":["https://client.example/cb"]}`, "192.0.2.1:1234")
		if rec.Code != http.StatusNotFound || nf.n != 1 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: status %d calls %d headers %v", name, rec.Code, nf.n, rec.Header())
		}
	}
}

// With the switch off the route is unknown: 404 however often it is hit, never 429.
func TestRegisterOffIsNever429(t *testing.T) {
	h := mount(Deps{Store: &fakeStore{}, Origin: testOrigin, Enabled: off})
	for i := 0; i < 3*RegisterBurst; i++ {
		if rec := post(h, "application/json", `{}`, "192.0.2.1:1234"); rec.Code != http.StatusNotFound {
			t.Fatalf("request %d: status %d, want 404", i+1, rec.Code)
		}
	}
}
