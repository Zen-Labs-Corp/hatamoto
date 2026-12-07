//go:build integration

package pluginhost

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

const (
	teaserSentence = "Free to read."
	gatedSentence  = "Only for readers with access."
)

// seedGated inserts a published entity that requires paid access, with the cut
// between the two sentences, and returns its id.
func seedGated(t *testing.T, r *termsITRig) string {
	t.Helper()
	attrs := `{"access":{"level":"paid"},"content":"<p>` + teaserSentence + `</p><hr class=\"hm-cut\"><p>` + gatedSentence + `</p>"}`
	var id string
	err := r.db.Pool().QueryRow(context.Background(), `
		INSERT INTO hatamoto_entities (schema_id, name, slug, status, locale, attributes, published_at)
		SELECT s.id, 'gated', 'gated-' || $2::text, 'published', hatamoto_site_language(), $3::jsonb, now()
		  FROM hatamoto_entity_schemas s WHERE s.slug = $1 RETURNING id::text`,
		r.schema, r.tag, attrs).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// callPlain calls a host function outside a run, as a request-time plugin does.
func callPlain(t *testing.T, a *API, plugin, fn string, args any) string {
	t.Helper()
	raw, _ := jsonx.MarshalPinned(args)
	in, _ := jsonx.MarshalPinned(sdk.CallRequest{Fn: fn, Args: raw})
	var resp sdk.CallResponse
	if err := jsonx.UnmarshalPinned(a.Call(context.Background(), plugin, in), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Fatalf("%s as %s: %+v", fn, plugin, resp.Error)
	}
	return string(resp.Result)
}

func TestAccessTeaser_PluginEntitiesNoProvider(t *testing.T) {
	r := newTermsITRig(t)
	id := seedGated(t, r)
	for _, p := range []string{"plain", "prov", "second"} {
		if err := r.a.grants.(*GrantStore).Set(context.Background(), p, []sdk.Permission{sdk.PermEntitiesRead}); err != nil {
			t.Fatal(err)
		}
	}
	r.a.manifest = func(p string) (sdk.Manifest, bool) {
		return sdk.Manifest{Name: p, SDK: "^0.31", AccessProvider: p == "prov" || p == "second"}, true
	}
	active := "prov"
	r.a.provider = func() (AccessProviderInfo, bool) {
		if active == "" {
			return AccessProviderInfo{}, false
		}
		return AccessProviderInfo{Plugin: active}, true
	}

	reads := map[string]func(plugin string) string{
		"get": func(plugin string) string {
			return callPlain(t, r.a, plugin, sdk.FnEntitiesGet, map[string]string{"id": id})
		},
		"list": func(plugin string) string {
			return callPlain(t, r.a, plugin, sdk.FnEntitiesList, map[string]any{"schema_slug": r.schema})
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			active = "prov"
			// The provider reads the full body.
			if out := read("prov"); !strings.Contains(out, teaserSentence) || !strings.Contains(out, gatedSentence) {
				t.Errorf("provider got the teaser: %s", out)
			}
			// Any other plugin, flagged or not, gets the part before the cut only.
			for _, p := range []string{"plain", "second"} {
				out := read(p)
				if !strings.Contains(out, teaserSentence) || strings.Contains(out, gatedSentence) {
					t.Errorf("%s got: %s", p, out)
				}
			}
			// No active provider (none, or two loaded): fail closed, even for a flagged plugin.
			active = ""
			if out := read("prov"); !strings.Contains(out, teaserSentence) || strings.Contains(out, gatedSentence) {
				t.Errorf("provider without an active provider got: %s", out)
			}
		})
	}

	t.Run("public entry unchanged", func(t *testing.T) {
		active = "prov"
		pub := r.entity(t, "open", "published", "")
		a, b := callPlain(t, r.a, "prov", sdk.FnEntitiesGet, map[string]string{"id": pub}), callPlain(t, r.a, "plain", sdk.FnEntitiesGet, map[string]string{"id": pub})
		if a != b {
			t.Fatalf("a public entry differs between plugins:\n%s\n%s", a, b)
		}
	})

	t.Run("fetch phase of a run gets the teaser", func(t *testing.T) {
		active = r.rc.Plugin
		r.a.manifest = func(p string) (sdk.Manifest, bool) {
			return sdk.Manifest{Name: p, SDK: "^0.31", AccessProvider: true}, true
		}
		raw, he := callAs(t, r.a, r.rc, sdk.FnEntitiesGet, map[string]string{"id": id})
		if he != nil {
			t.Fatal(he)
		}
		if out := string(raw); !strings.Contains(out, teaserSentence) || strings.Contains(out, gatedSentence) {
			t.Fatalf("fetch phase got: %s", out)
		}
	})
}

func TestAccessTeaser_BodyWithheldMarker(t *testing.T) {
	r := newTermsITRig(t)
	id := seedGated(t, r)
	pub := r.entity(t, "open", "published", "")
	if err := r.a.grants.(*GrantStore).Set(context.Background(), "plain", []sdk.Permission{sdk.PermEntitiesRead}); err != nil {
		t.Fatal(err)
	}
	r.a.manifest = func(p string) (sdk.Manifest, bool) { return sdk.Manifest{Name: p, SDK: "^0.31"}, true }
	if out := callPlain(t, r.a, "plain", sdk.FnEntitiesGet, map[string]string{"id": id}); !strings.Contains(out, `"body_withheld":true`) {
		t.Errorf("a gated entry carries no marker: %s", out)
	}
	if out := callPlain(t, r.a, "plain", sdk.FnEntitiesGet, map[string]string{"id": pub}); strings.Contains(out, "body_withheld") {
		t.Errorf("a public entry carries the marker: %s", out)
	}
}
