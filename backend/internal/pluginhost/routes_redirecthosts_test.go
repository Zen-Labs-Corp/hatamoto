package pluginhost

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var payerManifest = sdk.Manifest{
	Name:          "payer",
	SDK:           "^0.32",
	AllowedHosts:  []string{"checkout.example.com"},
	RedirectHosts: []string{"checkout.example.com"},
}

func answerRedirect(public bool, m sdk.Manifest, status int, loc string) (*httptest.ResponseRecorder, string) {
	var buf bytes.Buffer
	g := NewRouteRegistry(nil, public, slog.New(slog.NewTextHandler(&buf, nil)))
	rec := httptest.NewRecorder()
	res := sdk.HTTPResponse{Status: status, Headers: map[string]string{"Location": loc}}
	g.writeRouteResponse(rec, httptest.NewRequest("GET", "/x", nil), res, m, false, false)
	return rec, buf.String()
}

func TestRedirectHostsAllowsDeclaredHost(t *testing.T) {
	const loc = "https://checkout.example.com/pay?s=1"
	for _, status := range []int{302, 303, 307} {
		rec, _ := answerRedirect(true, payerManifest, status, loc)
		if rec.Code != status || rec.Header().Get("Location") != loc {
			t.Errorf("status %d: got %d Location=%q", status, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestRedirectHostsForcesNoStore(t *testing.T) {
	sent := map[string]string{"Location": "https://checkout.example.com/pay", "Cache-Control": "public, s-maxage=600"}
	g := NewRouteRegistry(nil, true, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	rec := httptest.NewRecorder()
	g.writeRouteResponse(rec, httptest.NewRequest("GET", "/x", nil), sdk.HTTPResponse{Status: 302, Headers: sent}, payerManifest, false, false)
	if rec.Code != 302 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("got %d Cache-Control=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestRedirectHostsAllowsBareAndDelimiters(t *testing.T) {
	for _, loc := range []string{
		"https://checkout.example.com",
		"https://checkout.example.com?s=1",
		"https://checkout.example.com#top",
	} {
		rec, _ := answerRedirect(true, payerManifest, 303, loc)
		if rec.Code != 303 || rec.Header().Get("Location") != loc {
			t.Errorf("%q: got %d Location=%q", loc, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestRedirectHostsRefusesLookalikes(t *testing.T) {
	for _, loc := range []string{
		"https://other.example.com/",
		"http://checkout.example.com/",
		"https://u@checkout.example.com/",
		"https://checkout.example.com:443/",
		"https://a.checkout.example.com/",
		"https://example.com/",
		"https://CHECKOUT.example.com/",
		"https://checkout.example.com./",
		`https://checkout.example.com\@evil.example/`,
		"https://checkout.example.com/\tx",
		"https:/checkout.example.com/",
		"//checkout.example.com/",
		"https://checkout.example.com%2eevil.example/",
	} {
		rec, log := answerRedirect(true, payerManifest, 303, loc)
		if rec.Code != http.StatusBadGateway || rec.Header().Get("Location") != "" {
			t.Errorf("%q: got %d Location=%q", loc, rec.Code, rec.Header().Get("Location"))
		}
		if !strings.Contains(log, "plugin=payer") || !strings.Contains(log, "location=") {
			t.Errorf("%q: warn log does not name plugin and location: %s", loc, log)
		}
	}
}

func TestRedirectHostsRefusedOutsidePublicRedirects(t *testing.T) {
	const loc = "https://checkout.example.com/pay"
	if rec, _ := answerRedirect(false, payerManifest, 303, loc); rec.Code != http.StatusBadGateway {
		t.Errorf("admin route: got %d", rec.Code)
	}
	for _, status := range []int{200, 301, 308} {
		if rec, _ := answerRedirect(true, payerManifest, status, loc); rec.Code != http.StatusBadGateway {
			t.Errorf("status %d: got %d", status, rec.Code)
		}
	}
	undeclared := sdk.Manifest{Name: "payer", AllowedHosts: []string{"checkout.example.com"}}
	if rec, _ := answerRedirect(true, undeclared, 303, loc); rec.Code != http.StatusBadGateway {
		t.Errorf("no redirect_hosts: got %d", rec.Code)
	}
}

func TestRedirectHostsKeepsSameSitePath(t *testing.T) {
	rec, _ := answerRedirect(true, payerManifest, 303, "/done")
	if rec.Code != 303 || rec.Header().Get("Location") != "/done" {
		t.Errorf("got %d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
}
