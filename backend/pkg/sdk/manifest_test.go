package sdk

import (
	jsonv2 "encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestManifestValidate(t *testing.T) {
	ok := Manifest{Name: "hello-world", Version: "0.1.0", SDK: "^0.5"}
	tests := []struct {
		name    string
		mutate  func(m *Manifest)
		wantErr string
	}{
		{"valid", func(m *Manifest) {}, ""},
		{"explicit limits", func(m *Manifest) {
			m.Limits = Limits{MemoryPages: 64, MaxInstances: 1, HookTimeoutsMS: map[string]uint64{"entity.published": 10}}
		}, ""},
		{"empty name", func(m *Manifest) { m.Name = "" }, "invalid plugin name"},
		{"uppercase name", func(m *Manifest) { m.Name = "Hello" }, "invalid plugin name"},
		{"bad version", func(m *Manifest) { m.Version = "nope" }, "version"},
		{"bad range", func(m *Manifest) { m.SDK = "" }, "sdk range"},
		{"too few pages", func(m *Manifest) { m.Limits.MemoryPages = 8 }, "memory_pages"},
		{"too many pages", func(m *Manifest) { m.Limits.MemoryPages = MaxMemoryPages + 1 }, "memory_pages"},
		{"hook timeouts", func(m *Manifest) {
			m.Cron, m.Funcs = []CronJob{{Name: "sync", Every: "5m"}}, []string{"badge"}
			m.Limits.HookTimeoutsMS = map[string]uint64{"render.page": 500, "entity.created": 1, "http_handle": 10000, "on_cron_sync": 5, "func_badge": 20}
		}, ""},
		{"zero hook timeout rejected", func(m *Manifest) { m.Limits.HookTimeoutsMS = map[string]uint64{"render.page": 0} }, "is 0"},
		{"hook timeout too long", func(m *Manifest) { m.Limits.HookTimeoutsMS = map[string]uint64{"render.page": MaxTimeoutMS + 1} }, "hook_timeouts_ms"},
		{"unknown hook timeout", func(m *Manifest) { m.Limits.HookTimeoutsMS = map[string]uint64{"render.nothing": 5} }, "unknown hook"},
		{"cron timeout without the job", func(m *Manifest) { m.Limits.HookTimeoutsMS = map[string]uint64{"on_cron_sync": 5} }, "unknown hook"},
		{"too many instances", func(m *Manifest) { m.Limits.MaxInstances = 99 }, "max_instances"},
		{"empty host", func(m *Manifest) { m.AllowedHosts = []string{""} }, "allowed_hosts"},
		{"permissions", func(m *Manifest) { m.Permissions = []string{PermKV, PermDB, PermHTTPFetch} }, ""},
		{"wildcard host with its permission", func(m *Manifest) {
			m.AllowedHosts, m.Permissions = []string{"*"}, []string{PermHTTPFetch, PermHTTPFetchAny}
		}, ""},
		{"wildcard host without http.fetch.any", func(m *Manifest) {
			m.AllowedHosts, m.Permissions = []string{"*"}, []string{PermHTTPFetch}
		}, "http.fetch.any"},
		{"http.fetch.any without http.fetch", func(m *Manifest) { m.Permissions = []string{PermHTTPFetchAny} }, "needs"},
		{"unknown permission", func(m *Manifest) { m.Permissions = []string{"root"} }, "unknown permission"},
		{"removed permission refused with the replacement", func(m *Manifest) { m.Permissions = []string{"terms.write"} }, "changeset.term.upsert"},
		{"removed permission says removed", func(m *Manifest) { m.Permissions = []string{"entities.write"} }, "was removed in Hatamoto 1.1"},
		{"duplicate permission", func(m *Manifest) { m.Permissions = []string{PermKV, PermKV} }, "duplicate permission"},
		{"routes", func(m *Manifest) {
			m.Routes = []Route{{Method: "GET", Path: "/a"}, {Method: "POST", Path: "/a", Roles: []string{"editor"}}, {Method: "GET", Path: "/f/{rest...}", Public: true}}
		}, ""},
		{"route bad method", func(m *Manifest) { m.Routes = []Route{{Method: "TRACE", Path: "/a"}} }, "method"},
		{"route bad path", func(m *Manifest) { m.Routes = []Route{{Method: "GET", Path: "a"}} }, "must start with /"},
		{"route bad pattern", func(m *Manifest) { m.Routes = []Route{{Method: "GET", Path: "/{x"}} }, "routes"},
		{"route duplicate", func(m *Manifest) { m.Routes = []Route{{Method: "GET", Path: "/a"}, {Method: "GET", Path: "/a"}} }, "routes"},
		{"route bad role", func(m *Manifest) { m.Routes = []Route{{Method: "GET", Path: "/a", Roles: []string{"root"}}} }, "role"},
		{"public route with roles", func(m *Manifest) {
			m.Routes = []Route{{Method: "GET", Path: "/a", Public: true, Roles: []string{"owner"}}}
		}, "public route has no roles"},
		{"cron ok", func(m *Manifest) { m.Cron = []CronJob{{Name: "sync", Every: "1m"}, {Name: "daily", Every: "24h"}} }, ""},
		{"cron too fast", func(m *Manifest) { m.Cron = []CronJob{{Name: "sync", Every: "59s"}} }, "minimum"},
		{"cron bad duration", func(m *Manifest) { m.Cron = []CronJob{{Name: "sync", Every: "often"}} }, "every"},
		{"cron bad name", func(m *Manifest) { m.Cron = []CronJob{{Name: "Sync-1", Every: "5m"}} }, "cron name"},
		{"cron duplicate", func(m *Manifest) { m.Cron = []CronJob{{Name: "a", Every: "5m"}, {Name: "a", Every: "6m"}} }, "duplicate cron"},
		{"funcs", func(m *Manifest) { m.Funcs = []string{"badge", "price_fmt"} }, ""},
		{"bad func", func(m *Manifest) { m.Funcs = []string{"Bad"} }, "func"},
		{"cookies", func(m *Manifest) { m.Cookies = []string{"unlock", "ab_test-1"} }, ""},
		{"builder sources", func(m *Manifest) {
			m.Permissions = []string{PermBuilderData}
			m.BuilderSources = []BuilderSource{{Name: "temp", Label: "Temperature", Kind: "value", Class: "text"}, {Name: "forecast", Label: "Forecast", Kind: "items"}, {Name: "link", Label: "Link", Kind: "value", Class: "url"}}
			m.Limits.HookTimeoutsMS = map[string]uint64{"builder.data": 300}
		}, ""},
		{"too many builder sources", func(m *Manifest) {
			m.Permissions = []string{PermBuilderData}
			for i := 0; i <= MaxBuilderSources; i++ {
				m.BuilderSources = append(m.BuilderSources, BuilderSource{Name: "s" + string(rune('a'+i)), Label: "L", Kind: "items"})
			}
		}, "more than 8"},
		{"builder source bad name", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "Bad", Label: "L", Kind: "items"}}
		}, "builder source name"},
		{"builder source duplicate", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items"}, {Name: "a", Label: "L", Kind: "items"}}
		}, "duplicate builder source"},
		{"builder items with class", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Class: "text"}}
		}, "value sources only"},
		{"builder value bad class", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "value", Class: "html"}}
		}, "class"},
		{"builder source unknown kind", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "list"}}
		}, "kind"},
		{"builder source empty label", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Kind: "items"}}
		}, "label"},
		{"builder source without permission", func(m *Manifest) {
			m.BuilderSources = []BuilderSource{{Name: "a", Label: "L", Kind: "items"}}
		}, "builder.data"},
		{"builder params ok", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{
				{Name: "q", Label: "Search", Type: "text"},
				{Name: "cat", Label: "Category", Type: "select", Options: []BuilderOption{{Value: "news", Label: "News"}, {Value: "ads"}}},
				{Name: "hot", Label: "Hot", Type: "bool"},
				{Name: "min", Label: "Minimum", Type: "number"},
			}}}
		}, ""},
		{"builder params eight", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items"}}
			for i := range MaxBuilderParams {
				m.BuilderSources[0].Params = append(m.BuilderSources[0].Params, BuilderParam{Name: "p" + string(rune('a'+i)), Label: "L", Type: "text"})
			}
		}, ""},
		{"builder params nine", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items"}}
			for i := 0; i <= MaxBuilderParams; i++ {
				m.BuilderSources[0].Params = append(m.BuilderSources[0].Params, BuilderParam{Name: "p" + string(rune('a'+i)), Label: "L", Type: "text"})
			}
		}, `builder source "a": more than 8 params`},
		{"builder param bad type", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "date"}}}}
		}, "want text, select, bool or number"},
		{"builder param bad name", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "Q", Label: "Q", Type: "text"}}}}
		}, "name"},
		{"builder param empty label", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Type: "text"}}}}
		}, "label"},
		{"builder param duplicate", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "text"}, {Name: "q", Label: "Q", Type: "bool"}}}}
		}, "duplicate param"},
		{"builder select without options", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "select"}}}}
		}, "1 to 50 options"},
		{"builder select too many options", func(m *Manifest) {
			ps := BuilderParam{Name: "q", Label: "Q", Type: "select"}
			for i := 0; i <= MaxBuilderParamOptions; i++ {
				ps.Options = append(ps.Options, BuilderOption{Value: strings.Repeat("v", 1+i)})
			}
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{ps}}}
		}, "1 to 50 options"},
		{"builder select long option label", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "select", Options: []BuilderOption{{Value: "x", Label: strings.Repeat("é", 61)}}}}}}
		}, "option label must be at most 60 characters"},
		{"builder select duplicate option", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "select", Options: []BuilderOption{{Value: "x"}, {Value: "x"}}}}}}
		}, "duplicate option"},
		{"builder select empty option", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "select", Options: []BuilderOption{{Value: ""}}}}}}
		}, "option value"},
		{"builder text with options", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "items", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "text", Options: []BuilderOption{{Value: "x"}}}}}}
		}, "select params only"},
		{"builder value source with params", func(m *Manifest) {
			m.Permissions, m.BuilderSources = []string{PermBuilderData}, []BuilderSource{{Name: "a", Label: "L", Kind: "value", Params: []BuilderParam{{Name: "q", Label: "Q", Type: "text"}}}}
		}, "params apply to items sources only"},
		{"bad cookie", func(m *Manifest) { m.Cookies = []string{"a b"} }, "cookie"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := ok
			tt.mutate(&m)
			err := m.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestCompatible(t *testing.T) {
	for rng, want := range map[string]bool{"^0.5": true, "^0.4": false, ">=0.5 <1": true, "^0.8": true, "^0.9": true, "^0.10": true, "^0.11": true, "^0.12": true, "^0.13": true, "^0.14": true, "^0.15": true, "^0.16": true, "^0.17": true, "^0.18": true, "^0.19": true, "^0.20": true, "^0.21": true, "^0.22": true, "^0.22.1": true, "^0.22.2": true, "^0.23": true, "^0.24": true, "^0.25": true, "^0.26": true, "^0.27": true, "^0.27.1": true, "^0.27.2": false, "^0.28": true, "^0.28.1": true, "^0.28.2": false, "^0.29": true, "^0.30": true, "^0.31": true, "^0.32": true, "^0.33": true, "^0.34": true, "^0.35": true, "^0.36": true, "^0.37": true, "^0.38": true, "^0.39": true, "^0.40": false} {
		got, err := Manifest{SDK: rng}.Compatible()
		if err != nil || got != want {
			t.Errorf("Compatible(%s) = %v,%v want %v", rng, got, err, want)
		}
	}
}

// Slim render.page blocks are for plugins built for 0.9 or later, which must
// include a range such as ^0.10 that does not contain 0.9.0 itself.
func TestFullPageBlocksByRange(t *testing.T) {
	for rng, full := range map[string]bool{"^0.8": true, ">=0.5 <0.9": true, "^0.9": false, "^0.10": false, ">=0.5 <1": false} {
		if got := (Manifest{SDK: rng}).FullPageBlocks(); got != full {
			t.Errorf("FullPageBlocks(%s) = %v, want %v", rng, got, full)
		}
	}
}

func TestExportNames(t *testing.T) {
	if got := EntityPublished.Export(); got != "on_entity_published" {
		t.Fatal(got)
	}
	if got := JSONLDEnrich.Export(); got != "filter_jsonld_enrich" {
		t.Fatal(got)
	}
	if got := EntityBeforeSave.Export(); got != "filter_entity_before_save" {
		t.Fatal(got)
	}
}

func TestManifestUIValidation(t *testing.T) {
	base := Manifest{Name: "ui-plugin", Version: "1.0.0", SDK: "^0.7"}
	for name, ui := range map[string]*AdminUI{
		"ok":             {Title: "Leads"},
		"ok entry":       {Title: "Leads", Entry: "app/main.html", Roles: []string{"owner", "editor"}},
		"ok camera":      {Title: "Scan", Allow: []string{"camera"}},
		"ok empty allow": {Title: "Scan", Allow: []string{}},
		"bad mic":        {Title: "Scan", Allow: []string{"mic"}},
		"bad dup":        {Title: "Scan", Allow: []string{"camera", "camera"}},
		"no title":       {},
		"long title":     {Title: strings.Repeat("x", 41)},
		"traversal":      {Title: "x", Entry: "../x.html"},
		"absolute":       {Title: "x", Entry: "/x.html"},
		"not html":       {Title: "x", Entry: "x.js"},
		"viewer role":    {Title: "x", Roles: []string{"viewer"}},
	} {
		m := base
		m.UI = ui
		err := m.Validate()
		if want := strings.HasPrefix(name, "ok"); (err == nil) != want {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestManifestAskedCamera(t *testing.T) {
	m := Manifest{Name: "ui-plugin", Version: "1.0.0", SDK: "^0.22", Permissions: []Permission{PermKV}}
	if got := m.Asked(); !slices.Equal(got, []Permission{PermKV}) {
		t.Fatalf("no ui: Asked = %v", got)
	}
	m.UI = &AdminUI{Title: "Scan"}
	if got := m.Asked(); !slices.Equal(got, []Permission{PermKV}) {
		t.Fatalf("no allow: Asked = %v", got)
	}
	m.UI.Allow = []string{UIAllowCamera}
	if got := m.Asked(); !slices.Equal(got, []Permission{PermKV, PermUICamera}) {
		t.Fatalf("camera: Asked = %v", got)
	}
	if len(m.Permissions) != 1 {
		t.Fatalf("Asked mutated Permissions: %v", m.Permissions)
	}
	if !ValidGrant(PermUICamera) || ValidPermission(PermUICamera) || ValidGrant("mic") {
		t.Fatal("PermUICamera must be a grant but not a listable permission")
	}
	m.Permissions = []Permission{PermUICamera}
	if err := m.Validate(); err == nil {
		t.Fatal("manifest listing ui.allow:camera in permissions was accepted")
	}
}

func TestHookTimeout(t *testing.T) {
	m := Manifest{Limits: Limits{HookTimeoutsMS: map[string]uint64{"render.page": 40, "entity.published": 7, "func_x": 9, "on_cron_a": 3}}}
	ms := time.Millisecond
	for export, want := range map[string]time.Duration{
		"filter_jsonld_enrich":      250 * ms, // filter default
		"filter_render_page":        40 * ms,  // by hook name
		"on_entity_created":         10 * time.Second,
		"on_entity_published":       7 * ms,
		"http_handle":               10 * time.Second,
		"func_y":                    250 * ms,
		"func_x":                    9 * ms, // by export name
		"on_cron_a":                 3 * ms,
		"on_cron_b":                 10 * time.Second,
		"filter_sitemap_urls":       250 * ms,
		"filter_entity_before_save": 250 * ms,
	} {
		if got := m.HookTimeout(export); got != want {
			t.Errorf("%s: %s, want %s", export, got, want)
		}
	}
}

func TestBuilderDataHook(t *testing.T) {
	if got := BuilderData.Export(); got != "filter_builder_data" {
		t.Fatal(got)
	}
	m := Manifest{Limits: Limits{HookTimeoutsMS: map[string]uint64{"builder.data": 40}}}
	if got := (Manifest{}).HookTimeout("filter_builder_data"); got != 250*time.Millisecond {
		t.Errorf("default = %s", got)
	}
	if got := m.HookTimeout("filter_builder_data"); got != 40*time.Millisecond {
		t.Errorf("override = %s", got)
	}
	if !ValidPermission(PermBuilderData) {
		t.Error("builder.data permission unknown")
	}
}

// TestBuilderDataQueryLegacyBytes pins the request of a source without params:
// no "params" key, whether the map is nil or empty.
func TestBuilderDataQueryLegacyBytes(t *testing.T) {
	const want = `{"id":"i:ext.p.s:3","source":"ext.p.s","limit":3}`
	for _, params := range []map[string]any{nil, {}} {
		b, err := jsonv2.Marshal(BuilderDataQuery{ID: "i:ext.p.s:3", Source: "ext.p.s", Limit: 3, Params: params})
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != want {
			t.Errorf("params=%#v: %s, want %s", params, b, want)
		}
	}
}

func TestBuilderDataRoundTrip(t *testing.T) {
	in := BuilderDataRequest{
		Path: "/a", Language: "en", SchemaSlug: "page", EntityID: "e1",
		Requests: []BuilderDataQuery{{ID: "r1", Source: "ext.demo.forecast", Limit: 3}},
		Results: []BuilderDataResult{{ID: "r1", Value: "v", Error: "x", Items: []BuilderDataItem{{
			Title: "T1", URL: "/u1", Excerpt: "X1", Image: "/i1.png", Category: "K1", Author: "A1", AuthorURL: "/a1", PublishedAt: "2026-01-02",
			Attrs: map[string]string{"k": "v"},
		}}}},
	}
	b, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out BuilderDataRequest
	if err := jsonv2.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip: %+v != %+v", out, in)
	}
	for _, key := range []string{`"schema_slug"`, `"entity_id"`, `"author_url"`, `"published_at"`, `"attrs"`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("missing %s in %s", key, b)
		}
	}
}

// Validate does not tie a permission to a minimum sdk range: a plugin may ask
// for site.scripts while declaring an older range.
func TestValidateAcceptsSiteScriptsUnderOldRange(t *testing.T) {
	m := Manifest{Name: "hello-world", Version: "0.1.0", SDK: "^0.11", Permissions: []string{PermSiteScripts}}
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestManifestRequestHeaders(t *testing.T) {
	base := Manifest{Name: "hook-plugin", Version: "1.0.0", SDK: "^0.7"}
	for name, hs := range map[string][]string{
		"ok":            {"Stripe-Signature", "x-hook-id"},
		"authorization": {"Authorization"},
		"cookie":        {"COOKIE"},
		"proxy auth":    {"proxy-authorization"},
		"address":       {"x-forwarded-for"},
		"real ip":       {"X-Real-IP"},
		"forwarded":     {"forwarded"},
		"cf":            {"cf-connecting-ip"},
		"true client":   {"True-Client-IP"},
		"cf v6":         {"CF-Connecting-IPv6"},
		"cf pseudo":     {"CF-Pseudo-IPv4"},
		"fastly":        {"Fastly-Client-IP"},
		"fly":           {"Fly-Client-IP"},
		"x client":      {"X-Client-IP"},
		"cluster":       {"X-Cluster-Client-IP"},
		"orig fwd":      {"X-Original-Forwarded-For"},
		"envoy":         {"X-Envoy-External-Address"},
		"hop":           {"Transfer-Encoding"},
		"proxy prefix":  {"Proxy-Connection"},
		"duplicate":     {"x-a", "X-A"},
		"not a token":   {"bad header"},
		"empty":         {""},
		"too many":      {"a", "b", "c", "d", "e", "f", "g", "h", "i"},
	} {
		m := base
		m.RequestHeaders = hs
		if err := m.Validate(); (err == nil) != (name == "ok") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestManifestCSP(t *testing.T) {
	base := Manifest{Name: "pay-plugin", Version: "1.0.0", SDK: "^0.7"}
	for name, c := range map[string]*CSP{
		"ok":           {ScriptSrc: []string{"https://js.example.com"}, ConnectSrc: []string{"https://api.example.com"}, ImgSrc: []string{"https://*.example.com"}, FrameSrc: []string{"https://js.example.com"}},
		"ok empty":     {},
		"http":         {ScriptSrc: []string{"http://js.example.com"}},
		"keyword":      {ScriptSrc: []string{"'unsafe-eval'"}},
		"star":         {ConnectSrc: []string{"*"}},
		"scheme star":  {ConnectSrc: []string{"https://*"}},
		"tld wildcard": {ConnectSrc: []string{"https://*.com"}},
		"double wild":  {ConnectSrc: []string{"https://*.*.example.com"}},
		"inner wild":   {ConnectSrc: []string{"https://a.*.example.com"}},
		"script wild":  {ScriptSrc: []string{"https://*.example.com"}},
		"one label":    {ConnectSrc: []string{"https://*.github.io"}},
		"s3 wild":      {ImgSrc: []string{"https://*.amazonaws.com"}},
		"ip literal":   {ConnectSrc: []string{"https://10.0.0.1"}},
		"path":         {ImgSrc: []string{"https://example.com/x"}},
		"port":         {ImgSrc: []string{"https://example.com:8443"}},
		"semicolon":    {ImgSrc: []string{"https://example.com; script-src *"}},
		"upper":        {ImgSrc: []string{"https://Example.com"}},
		"bare":         {FrameSrc: []string{"example.com"}},
		"duplicate":    {FrameSrc: []string{"https://a.example.com", "https://a.example.com"}},
		"too many":     {ImgSrc: []string{"https://a.example.com", "https://b.example.com", "https://c.example.com", "https://d.example.com", "https://e.example.com", "https://f.example.com", "https://g.example.com", "https://h.example.com", "https://i.example.com"}},
	} {
		m := base
		m.CSP = c
		if err := m.Validate(); (err == nil) != strings.HasPrefix(name, "ok") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRedirectPathsRefusePercentEscapes(t *testing.T) {
	m := Manifest{Name: "rdr", Version: "0.1.0", SDK: "^0.22", RedirectPaths: []string{"/caf\u00e9", "/a/b"}}
	if err := m.Validate(); err != nil {
		t.Fatalf("decoded paths refused: %v", err)
	}
	for _, p := range []string{"/caf%C3%A9", "/a%2Fb", "/%41", "/a%"} {
		m.RedirectPaths = []string{p}
		if err := m.Validate(); err == nil || !strings.Contains(err.Error(), `must not contain "%"`) {
			t.Errorf("redirect_paths %q: err = %v, want a refusal of %%", p, err)
		}
	}
}
