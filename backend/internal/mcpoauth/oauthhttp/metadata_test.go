package oauthhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

const testOrigin = "https://site.example"

// recordingNotFound answers 404 with a marker body and counts its calls.
type recordingNotFound struct{ n int }

func (r *recordingNotFound) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	r.n++
	jsonx.WriteError(w, http.StatusNotFound, "not found")
}

func on(context.Context) bool  { return true }
func off(context.Context) bool { return false }

func mount(d Deps) http.Handler {
	mux := http.NewServeMux()
	New(d).Mount(httpx.NewGroup(mux, ""))
	return mux
}

func do(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestMetadataOffIs404NoStore(t *testing.T) {
	paths := []string{mcpoauth.ResourceMetadataPath, mcpoauth.ResourceMetadataPath + mcpoauth.ResourcePath, AuthServerMetadataPath}
	cases := map[string]Deps{
		"nil switch":   {Origin: testOrigin},
		"switch off":   {Origin: testOrigin, Enabled: off},
		"empty origin": {Enabled: on},
		"all unset":    {},
	}
	for name, d := range cases {
		for _, p := range paths {
			nf := &recordingNotFound{}
			d.NotFound = nf
			rec := do(mount(d), http.MethodGet, p)
			if rec.Code != http.StatusNotFound || nf.n != 1 || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s %s: status %d, notFound calls %d, cache-control %q", name, p, rec.Code, nf.n, rec.Header().Get("Cache-Control"))
			}
		}
	}
}

func TestMetadataOffDefaultNotFound(t *testing.T) {
	rec := do(mount(Deps{}), http.MethodGet, AuthServerMetadataPath)
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"error":"not found"}`+"\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestResourceMetadataOn(t *testing.T) {
	h := mount(Deps{Origin: testOrigin + "/", Enabled: on})
	for _, p := range []string{mcpoauth.ResourceMetadataPath, mcpoauth.ResourceMetadataPath + mcpoauth.ResourcePath} {
		rec := do(h, http.MethodGet, p)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: status %d headers %v", p, rec.Code, rec.Header())
		}
		var got map[string]any
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{
			"resource":                 testOrigin + "/mcp",
			"authorization_servers":    []any{testOrigin},
			"bearer_methods_supported": []any{"header"},
			"scopes_supported":         anySlice(scopesSupported()),
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %v, want %v", p, got, want)
		}
	}
}

func TestServerMetadataOn(t *testing.T) {
	rec := do(mount(Deps{Origin: testOrigin, Enabled: on}), http.MethodGet, AuthServerMetadataPath)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d headers %v", rec.Code, rec.Header())
	}
	var got map[string]any
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"issuer":                                         testOrigin,
		"authorization_endpoint":                         testOrigin + "/oauth/authorize",
		"token_endpoint":                                 testOrigin + "/oauth/token",
		"registration_endpoint":                          testOrigin + "/oauth/register",
		"revocation_endpoint":                            testOrigin + "/oauth/revoke",
		"response_types_supported":                       []any{"code"},
		"grant_types_supported":                          []any{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []any{"S256"},
		"token_endpoint_auth_methods_supported":          []any{"none"},
		"revocation_endpoint_auth_methods_supported":     []any{"none"},
		"scopes_supported":                               anySlice(scopesSupported()),
		"authorization_response_iss_parameter_supported": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestScopesSupportedIsReadWritePreset(t *testing.T) {
	s := scopesSupported()
	if len(s) != len(mcpoauth.PresetReadWrite) || !slices.Contains(s, "write:entities") || !slices.Contains(s, "read:entities") {
		t.Fatalf("scopes = %v", s)
	}
}

func anySlice(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}
