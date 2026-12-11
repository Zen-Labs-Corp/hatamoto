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

func formAction(csp string) string {
	for _, p := range strings.Split(csp, "; ") {
		if strings.HasPrefix(p, "form-action") {
			return p
		}
	}
	return ""
}

func TestPublicCSPFormActionRedirectHosts(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt, err := pluginhost.NewRuntime(log, hooks.New(log), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.Configure(pluginhost.Config{})
	s := &Server{plugins: rt}
	ctx := context.Background()

	for _, base := range []string{renderCSP, renderCSPStrict} {
		if got := formAction(cspWithExtras(base, s.cspExtras(ctx))); got != "form-action 'self'" {
			t.Fatalf("no plugin: %q", got)
		}
	}

	m := sdk.Manifest{
		Name: "payer", Version: "0.1.0", SDK: "^0.32",
		AllowedHosts:  []string{"checkout.example.com"},
		RedirectHosts: []string{"checkout.example.com"},
	}
	if st := rt.Load(ctx, m, plugintest.Build(t, "accessprovider")); !st.Loaded {
		t.Fatalf("load: %s", st.Error)
	}
	const want = "form-action 'self' https://checkout.example.com"
	for _, base := range []string{renderCSP, renderCSPStrict} {
		if got := formAction(cspWithExtras(base, s.cspExtras(ctx))); got != want {
			t.Errorf("with plugin: %q, want %q", got, want)
		}
	}
	if got := formAction(apiCSP); got != "form-action 'self'" {
		t.Errorf("admin/API CSP changed: %q", got)
	}

	rt.Unload(ctx, "payer")
	if got := formAction(cspWithExtras(renderCSP, s.cspExtras(ctx))); got != "form-action 'self'" {
		t.Errorf("after unload: %q", got)
	}
}

func TestStaticPageHeadersFormActionRedirectHosts(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt, err := pluginhost.NewRuntime(log, hooks.New(log), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.Configure(pluginhost.Config{})
	m := sdk.Manifest{Name: "payer", Version: "0.1.0", SDK: "^0.32",
		AllowedHosts: []string{"checkout.example.com"}, RedirectHosts: []string{"checkout.example.com"}}
	if st := rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
		t.Fatalf("load: %s", st.Error)
	}
	s := headerServer(true, false, false)
	s.plugins = rt
	found := false
	for _, h := range s.staticPageHeaders(context.Background(), "") {
		if strings.HasPrefix(h.Name, "Content-Security-Policy") {
			found = true
			if got := formAction(h.Value); got != "form-action 'self' https://checkout.example.com" {
				t.Errorf("%s: %q", h.Name, got)
			}
		}
	}
	if !found {
		t.Fatal("no CSP header")
	}
}

func TestRedirectFormHostsSkipCommunityPlugins(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt, err := pluginhost.NewRuntime(log, hooks.New(log), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.Configure(pluginhost.Config{})
	ctx := context.Background()
	for name, host := range map[string]string{"trusted": "pay.example.com", "fancy": "checkout.example.com"} {
		m := sdk.Manifest{Name: name, Version: "0.1.0", SDK: "^0.32",
			AllowedHosts: []string{host}, RedirectHosts: []string{host}}
		if st := rt.Load(ctx, m, plugintest.Build(t, "accessprovider")); !st.Loaded {
			t.Fatalf("load %s: %s", name, st.Error)
		}
	}
	s := &Server{plugins: rt}
	got := formAction(cspWithExtras(renderCSP, s.redirectFormHosts()))
	if got != "form-action 'self' https://checkout.example.com https://pay.example.com" {
		t.Fatalf("no community: %q", got)
	}
	s.communityPluginFn = func(name string) bool { return name == "fancy" }
	got = formAction(cspWithExtras(renderCSP, s.redirectFormHosts()))
	if got != "form-action 'self' https://pay.example.com" {
		t.Errorf("community plugin widened form-action: %q", got)
	}
}
