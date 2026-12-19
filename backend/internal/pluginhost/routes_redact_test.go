package pluginhost

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestRedactPath(t *testing.T) {
	m := &sdk.Manifest{Name: "demo", Routes: []sdk.Route{
		{Method: "GET", Path: "/c/link/{token}", Public: true},
		{Method: "POST", Path: "/f/{id}/{rest...}", Public: true},
		{Method: "GET", Path: "/files/", Public: true},
		{Method: "GET", Path: "/home/{$}", Public: true},
		{Method: "GET", Path: "/c/new", Public: true},
	}}
	g := NewRouteRegistry(nil, true, nil)
	g.Set("demo", m)

	tests := []struct {
		plugin, rest string
		want         string
		ok           bool
	}{
		{"demo", "c/link/SECRET1", "/c/link/<token>", true},
		{"demo", "f/7/a/b", "/f/<id>/<rest>", true},
		{"demo", "files/x/y", "/files/<rest>", true},
		{"demo", "files/x", "/files/<rest>", true},
		{"demo", "files/", "/files/", true},
		{"demo", "files", "", false},
		{"demo", "home/", "/home/", true},
		{"demo", "c/new", "/c/new", true},
		{"demo", "nope/x", "", false},
		{"demo", "c/link/a/../b", "", false},
		{"other", "c/link/SECRET1", "", false},
	}
	for _, tc := range tests {
		got, ok := g.RedactPath(tc.plugin, tc.rest)
		if got != tc.want || ok != tc.ok {
			t.Errorf("RedactPath(%q, %q) = %q, %v; want %q, %v", tc.plugin, tc.rest, got, ok, tc.want, tc.ok)
		}
		if strings.Contains(got, "SECRET") {
			t.Errorf("RedactPath(%q, %q) leaked the value: %q", tc.plugin, tc.rest, got)
		}
	}

	g.Set("demo", nil)
	if got, ok := g.RedactPath("demo", "c/link/SECRET1"); ok || got != "" {
		t.Errorf("after Set(nil): %q, %v", got, ok)
	}
}

func TestRedactPathAdminIgnoresPublicRoutes(t *testing.T) {
	g := NewRouteRegistry(nil, false, nil)
	g.Set("demo", &sdk.Manifest{Name: "demo", Routes: []sdk.Route{{Method: "GET", Path: "/c/link/{token}", Public: true}}})
	if got, ok := g.RedactPath("demo", "c/link/SECRET1"); ok || got != "" {
		t.Errorf("admin registry matched a public route: %q, %v", got, ok)
	}
}
