//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

// providerRender serves the gated entry through the real plugin runtime with the
// access provider test plugin (named "club") answering access.check.
func providerRender(t *testing.T) *renderFixture {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	engine := hooks.New(log)
	rt, err := pluginhost.NewRuntime(log, engine, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.Configure(pluginhost.Config{})
	m := sdk.Manifest{
		Name: "club", Version: "0.1.0", SDK: "^0.31",
		AccessProvider: true,
		Cookies:        []string{"s", "ref"},
		Config:         map[string]string{"mode": "grant-by-cookie"},
	}
	if st := rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
		t.Fatalf("access provider: %s", st.Error)
	}
	return accessFixture(t, pluginhost.NewAccessChecker(rt, engine, log), rt.AccessProvider)
}

func TestAccessRender_RefusedGetsTeaserAndGate(t *testing.T) {
	f := providerRender(t)
	for _, cookie := range []string{"hmp_club_s=bad", "hmp_club_ref=ok"} {
		out := f.get(accessGatedPage, withCookies(cookie)).Body.String()
		if !strings.Contains(out, accessTeaserText) || !strings.Contains(out, `class="club-gate"`) {
			t.Fatalf("%s: teaser or gate missing: %s", cookie, out)
		}
		if strings.Contains(out, accessGatedText) || strings.Contains(out, "hm-gated") || strings.Contains(out, "hm-cut") {
			t.Fatalf("%s: refused reader got gated markup: %s", cookie, out)
		}
	}
}

func TestAccessRender_GrantedGetsFullBody(t *testing.T) {
	f := providerRender(t)
	w := f.get(accessGatedPage, withCookies("hmp_club_s=ok"))
	out := w.Body.String()
	if !strings.Contains(out, `<div class="hm-gated"><p>`+accessGatedText+`</p></div>`) || strings.Contains(out, "club-gate") {
		t.Fatalf("granted body: %s", out)
	}
	if w.Header().Get("Cache-Control") != "private, no-cache, no-store" {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
}
