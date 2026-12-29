package packages

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

func signedIndex(t testing.TB, key Key, mutate func(*Index)) []byte {
	t.Helper()
	now := time.Now().UTC()
	idx := Index{
		Version:   1,
		IssuedAt:  now.Add(-time.Minute).Format(time.RFC3339),
		ExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339),
		Packages: []Entry{
			{Kind: KindPlugin, Name: "alpha", Version: "v1.0.0", URL: "p/alpha.hmp", SHA256: strings.Repeat("a", 64), Author: "acme", Source: "https://example.org/alpha", Commit: strings.Repeat("b", 40), Tier: TierCommunity},
			{Kind: KindPlugin, Name: "beta", Version: "v1.0.0", URL: "p/beta.hmp", SHA256: strings.Repeat("c", 64), Tier: "gold"},
			{Kind: KindPlugin, Name: "bad", Version: "v1.0.0", URL: "p/bad.hmp", SHA256: "short"},
		},
	}
	if mutate != nil {
		mutate(&idx)
	}
	body, err := jsonx.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := SignIndex(body, key)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestParseIndex(t *testing.T) {
	key, other := newKey(t), newKey(t)
	now := time.Now()
	cases := []struct {
		name string
		doc  func() []byte
		want error
		text string
	}{
		{"valid", func() []byte { return signedIndex(t, key, nil) }, nil, ""},
		{"unsigned", func() []byte {
			return []byte(`{"index":{"version":1},"signer":"","algorithm":"","signature":""}`)
		}, ErrUnsigned, ""},
		{"tampered", func() []byte {
			return []byte(strings.Replace(string(signedIndex(t, key, nil)), "alpha", "omega", 1))
		}, ErrBadSignature, ""},
		{"expired", func() []byte {
			return signedIndex(t, key, func(i *Index) {
				i.IssuedAt = now.Add(-48 * time.Hour).Format(time.RFC3339)
				i.ExpiresAt = now.Add(-24 * time.Hour).Format(time.RFC3339)
			})
		}, ErrIndexExpired, ""},
		{"untrusted signer", func() []byte { return signedIndex(t, other, nil) }, ErrUntrustedKey, ""},
		{"bad version", func() []byte { return signedIndex(t, key, func(i *Index) { i.Version = 2 }) }, nil, "unsupported version 2"},
	}
	for _, tc := range cases {
		idx, err := ParseIndex(tc.doc(), trust(t, key), now)
		switch {
		case tc.want != nil:
			if !errors.Is(err, tc.want) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
			}
		case tc.text != "":
			if err == nil || !strings.Contains(err.Error(), tc.text) {
				t.Errorf("%s: err = %v, want %q", tc.name, err, tc.text)
			}
		case err != nil:
			t.Errorf("%s: %v", tc.name, err)
		default:
			if len(idx.Packages) != 2 {
				t.Fatalf("malformed entry not dropped: %+v", idx.Packages)
			}
			a, b := idx.Packages[0], idx.Packages[1]
			if a.Author != "acme" || a.Tier != TierCommunity || a.Commit == "" || a.Source == "" {
				t.Errorf("meta lost: %+v", a)
			}
			if b.Tier != "" {
				t.Errorf("unknown tier kept: %q", b.Tier)
			}
		}
	}
}

// A server built before the meta fields existed reads a new index unchanged.
func TestNewIndexReadableByOldEntry(t *testing.T) {
	type oldEntry struct {
		Kind        Kind     `json:"kind"`
		Name        string   `json:"name"`
		Version     string   `json:"version"`
		Description string   `json:"description,omitempty"`
		URL         string   `json:"url"`
		SHA256      string   `json:"sha256"`
		Size        int64    `json:"size,omitempty"`
		Permissions []string `json:"permissions,omitempty"`
		Homepage    string   `json:"homepage,omitempty"`
	}
	type oldIndex struct {
		Version  int        `json:"version"`
		Packages []oldEntry `json:"packages"`
	}
	key := newKey(t)
	raw, err := trust(t, key).VerifyIndex(signedIndex(t, key, nil))
	if err != nil {
		t.Fatal(err)
	}
	var old oldIndex
	if err := jsonx.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	if old.Version != 1 || len(old.Packages) != 3 || old.Packages[0].Name != "alpha" {
		t.Fatalf("old parser result: %+v", old)
	}
}

func TestParseIndexSanitisesScreenshot(t *testing.T) {
	key := newKey(t)
	shots := map[string]string{
		"good":  "screenshots/sunrise.png",
		"up":    "../x.png",
		"abs":   "/screenshots/x.png",
		"url":   "https://example.org/x.png",
		"svg":   "screenshots/sunrise.svg",
		"empty": "",
	}
	doc := signedIndex(t, key, func(idx *Index) {
		idx.Packages = nil
		for name, shot := range shots {
			idx.Packages = append(idx.Packages, Entry{Kind: KindTheme, Name: "t-" + name, Version: "v1.0.0", URL: "p/x.hmp", SHA256: strings.Repeat("a", 64), Screenshot: shot})
		}
	})
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range idx.Packages {
		want := ""
		if e.Name == "t-good" {
			want = shots["good"]
		}
		if e.Screenshot != want {
			t.Errorf("%s: screenshot %q, want %q", e.Name, e.Screenshot, want)
		}
	}
}

func TestParseIndexSanitisesSiteTypeAndFlags(t *testing.T) {
	key := newKey(t)
	cases := map[string]Entry{
		"good":  {SiteType: "blog", Flags: []string{"dark", "nojs", "builder"}},
		"bad":   {SiteType: "shop", Flags: []string{"neon", "wide"}},
		"mixed": {SiteType: "Docs", Flags: []string{"nojs", "x", "nojs", "dark"}},
		"none":  {},
	}
	doc := signedIndex(t, key, func(idx *Index) {
		idx.Packages = nil
		for name, e := range cases {
			e.Kind, e.Name, e.Version, e.URL, e.SHA256 = KindTheme, "t-"+name, "v1.0.0", "p/x.hmp", strings.Repeat("a", 64)
			idx.Packages = append(idx.Packages, e)
		}
	})
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Packages) != len(cases) {
		t.Fatalf("entries rejected: %d of %d kept", len(idx.Packages), len(cases))
	}
	want := map[string]struct {
		site  string
		flags []string
	}{
		"t-good":  {"blog", []string{"dark", "nojs", "builder"}},
		"t-bad":   {"", nil},
		"t-mixed": {"", []string{"nojs", "dark"}},
		"t-none":  {"", nil},
	}
	for _, e := range idx.Packages {
		w := want[e.Name]
		if e.SiteType != w.site || !slices.Equal(e.Flags, w.flags) {
			t.Errorf("%s: site %q flags %v, want %q %v", e.Name, e.SiteType, e.Flags, w.site, w.flags)
		}
	}
}

func TestParseIndexAboutFeaturesRoundTripAndSanitise(t *testing.T) {
	key := newKey(t)
	many := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}
	cases := map[string]Entry{
		"good":    {About: "one\ntwo", Features: []string{"x", "y"}},
		"long":    {About: strings.Repeat("a", 1501), Features: many},
		"paras":   {About: strings.TrimSuffix(strings.Repeat("a\n", 11), "\n")},
		"control": {About: "a\tb", Features: []string{"ok", "", strings.Repeat("f", 121), "a\nb", "z"}},
	}
	doc := signedIndex(t, key, func(idx *Index) {
		idx.Packages = nil
		for name, e := range cases {
			e.Kind, e.Name, e.Version, e.URL, e.SHA256 = KindPlugin, "p-"+name, "v1.0.0", "p/x.hmp", strings.Repeat("a", 64)
			idx.Packages = append(idx.Packages, e)
		}
	})
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Packages) != len(cases) {
		t.Fatalf("entries dropped: %d", len(idx.Packages))
	}
	get := func(n string) Entry { e, _ := idx.Find(KindPlugin, "p-"+n); return e }
	if e := get("good"); e.About != "one\ntwo" || len(e.Features) != 2 {
		t.Errorf("good = %+v", e)
	}
	if e := get("long"); e.About != "" || len(e.Features) != 8 || e.Features[7] != "h" {
		t.Errorf("long = %+v", e)
	}
	if e := get("paras"); e.About != "" {
		t.Errorf("paras about kept")
	}
	if e := get("control"); e.About != "" || len(e.Features) != 2 || e.Features[1] != "z" {
		t.Errorf("control = %+v", e)
	}
}

func TestParseIndexCategoryAndFeatured(t *testing.T) {
	key := newKey(t)
	doc := signedIndex(t, key, func(i *Index) {
		i.Packages[0].Category, i.Packages[0].Featured = "SEO", true
		i.Packages[1].Category = "seo"
	})
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := idx.Find(KindPlugin, "alpha")
	if a.Category != "SEO" || !a.Featured {
		t.Errorf("valid category/featured not kept: %+v", a)
	}
	b, ok := idx.Find(KindPlugin, "beta")
	if !ok || b.Category != "" {
		t.Errorf("invalid category must be cleared and the entry kept: %+v ok=%v", b, ok)
	}
}

func TestIndexWithoutCategoryUnchanged(t *testing.T) {
	key := newKey(t)
	for _, k := range []string{`"category"`, `"featured"`} {
		if strings.Contains(string(signedIndex(t, key, nil)), k) {
			t.Errorf("index without category/featured contains %s", k)
		}
	}
}

func TestParseIndexToleratesWrongSiteTypeAndFlagsTypes(t *testing.T) {
	key := newKey(t)
	now := time.Now().UTC()
	body := fmt.Sprintf(`{"version":1,"issued_at":%q,"expires_at":%q,"packages":[
{"kind":"theme","name":"one","version":"v1.0.0","url":"p/one.hmp","sha256":%q,"flags":"dark","site_type":1},
{"kind":"theme","name":"two","version":"v1.0.0","url":"p/two.hmp","sha256":%q,"flags":[1,"dark"],"site_type":["blog"]},
{"kind":"theme","name":"three","version":"v1.0.0","url":"p/three.hmp","sha256":%q,"flags":["dark"],"site_type":"blog"}]}`,
		now.Add(-time.Minute).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339),
		strings.Repeat("a", 64), strings.Repeat("a", 64), strings.Repeat("a", 64))
	doc, err := SignIndex([]byte(body), key)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatalf("a wrong type made the index unreadable: %v", err)
	}
	if len(idx.Packages) != 3 {
		t.Fatalf("entries kept: %d, want 3", len(idx.Packages))
	}
	for _, n := range []string{"one", "two"} {
		if e, _ := idx.Find(KindTheme, n); e.SiteType != "" || e.Flags != nil {
			t.Errorf("%s: wrong types not dropped: %+v", n, e)
		}
	}
	if e, _ := idx.Find(KindTheme, "three"); e.SiteType != "blog" || len(e.Flags) != 1 {
		t.Errorf("valid values lost: %+v", e)
	}
}

func TestParseIndexSanitisesTags(t *testing.T) {
	key := newKey(t)
	long := strings.Repeat("x", 61)
	hosts := []string{"a.example", "a.example", "UPPER.example", "*.b.example", "*.com", "x.example/path", "localhost", "c1.example", "c2.example", "c3.example", "c4.example", "c5.example", "c6.example", "c7.example"}
	doc := signedIndex(t, key, func(i *Index) {
		i.Packages = []Entry{
			{Kind: KindPlugin, Name: "pack", Version: "1.0.0", URL: "p/pack.hmp", SHA256: strings.Repeat("a", 64), Tags: []TagSummary{
				{Name: "Good", Category: "analytics", Hosts: hosts},
				{Name: "Necessary", Category: "necessary", Hosts: []string{"a.example"}},
				{Name: "<b>Markup</b>", Category: "marketing", Hosts: []string{"a.example"}},
				{Name: long, Category: "marketing", Hosts: []string{"a.example"}},
				{Name: "NoHosts", Category: "marketing", Hosts: []string{"*.com", "bad host"}},
				{Name: "Two", Category: "functional", Hosts: []string{"two.example"}},
				{Name: "Three", Category: "functional", Hosts: []string{"three.example"}},
				{Name: "Four", Category: "functional", Hosts: []string{"four.example"}},
				{Name: "Five", Category: "functional", Hosts: []string{"five.example"}},
			}},
			{Kind: KindTheme, Name: "theme", Version: "1.0.0", URL: "p/theme.hmp", SHA256: strings.Repeat("b", 64), Tags: []TagSummary{{Name: "X", Category: "analytics", Hosts: []string{"a.example"}}}},
		}
	})
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Find(KindPlugin, "pack")
	if len(e.Tags) != 4 || e.Tags[0].Name != "Good" || e.Tags[1].Name != "Two" || e.Tags[3].Name != "Four" {
		t.Fatalf("tags = %+v", e.Tags)
	}
	if got, want := e.Tags[0].Hosts, []string{"a.example", "*.b.example", "c1.example", "c2.example", "c3.example", "c4.example", "c5.example", "c6.example"}; !slices.Equal(got, want) {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
	if th, _ := idx.Find(KindTheme, "theme"); th.Tags != nil {
		t.Fatalf("theme kept tags: %+v", th.Tags)
	}
}

func TestParseIndexToleratesWrongTagsType(t *testing.T) {
	key := newKey(t)
	raw, err := jsonx.Marshal(Index{Version: 1, IssuedAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), `"packages":[]`, `"packages":[{"kind":"plugin","name":"alpha","version":"1.0.0","url":"p/a.hmp","sha256":"`+strings.Repeat("a", 64)+`","tags":"nope"},{"kind":"plugin","name":"beta","version":"1.0.0","url":"p/b.hmp","sha256":"`+strings.Repeat("b", 64)+`","tags":[{"name":5}]}]`, 1))
	signed, err := SignIndex(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ParseIndex(signed, trust(t, key), time.Now())
	if err != nil || len(idx.Packages) != 2 {
		t.Fatalf("index = %+v, %v", idx, err)
	}
	for _, e := range idx.Packages {
		if e.Tags != nil {
			t.Errorf("%s kept tags %+v", e.Name, e.Tags)
		}
	}
}

func TestIndexWithoutTagsUnchanged(t *testing.T) {
	if strings.Contains(string(signedIndex(t, newKey(t), nil)), `"tags"`) {
		t.Error("index without tag packs contains tags")
	}
}

func TestParseIndexKeepsKitsAndDropsUnknownKinds(t *testing.T) {
	key := newKey(t)
	doc := signedIndex(t, key, func(idx *Index) {
		idx.Packages = []Entry{
			{Kind: KindKit, Name: "community", Version: "1.0.0", URL: "p/community.kit.hmp", SHA256: strings.Repeat("a", 64), Tier: TierCommunity, Tags: []TagSummary{{Name: "x"}}},
			{Kind: "bundle", Name: "future", Version: "1.0.0", URL: "p/future.hmp", SHA256: strings.Repeat("b", 64)},
		}
	})
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Packages) != 1 {
		t.Fatalf("packages = %+v, want only the kit", idx.Packages)
	}
	e, ok := idx.Find(KindKit, "community")
	if !ok || e.Tags != nil {
		t.Fatalf("Find(kit) = %+v, %v", e, ok)
	}
	if _, ok := idx.Find(KindPlugin, "community"); ok {
		t.Error("a kit must not be found as a plugin")
	}
}

func parseWith(t *testing.T, entries ...Entry) *Index {
	t.Helper()
	key := newKey(t)
	doc := signedIndex(t, key, func(i *Index) { i.Packages = entries })
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func langEntry(name, tag string) Entry {
	return Entry{Kind: KindLanguagePack, Name: name, Version: "1.0.0", URL: "p/" + name + ".hmp", SHA256: strings.Repeat("a", 64), Tag: tag}
}

func TestParseIndexKeepsLanguagePack(t *testing.T) {
	e := langEntry("en-xa", "en-XA")
	e.Completeness = map[string]int{"public": 98, "admin": 101, "theme": 5}
	idx := parseWith(t, e)
	got, ok := idx.Find(KindLanguagePack, "en-xa")
	if !ok || got.Tag != "en-XA" || !maps.Equal(got.Completeness, map[string]int{"public": 98}) {
		t.Errorf("entry: %+v (found %v)", got, ok)
	}
}

func TestParseIndexDropsBadLanguagePackTag(t *testing.T) {
	plugin := Entry{Kind: KindPlugin, Name: "alpha", Version: "v1.0.0", URL: "p/alpha.hmp", SHA256: strings.Repeat("a", 64)}
	idx := parseWith(t, plugin, langEntry("en-xa", ""), langEntry("en-xa", "en-xa"), langEntry("en-xa", "fr"), langEntry("en-xa", "not a tag"))
	if len(idx.Packages) != 1 || idx.Packages[0].Name != "alpha" {
		t.Errorf("kept: %+v", idx.Packages)
	}
}

func TestParseIndexClearsLanguageFieldsOnOtherKinds(t *testing.T) {
	idx := parseWith(t, Entry{Kind: KindPlugin, Name: "alpha", Version: "v1.0.0", URL: "p/alpha.hmp", SHA256: strings.Repeat("a", 64), Tag: "fr", Completeness: map[string]int{"public": 5}})
	if e := idx.Packages[0]; e.Tag != "" || e.Completeness != nil {
		t.Errorf("not cleared: %+v", e)
	}
}

func TestParseIndexToleratesWrongLanguageFieldTypes(t *testing.T) {
	key := newKey(t)
	now := time.Now().UTC()
	body := fmt.Sprintf(`{"version":1,"issued_at":%q,"expires_at":%q,"packages":[
{"kind":"language-pack","name":"en-xa","version":"1.0.0","url":"p/a.hmp","sha256":%q,"tag":5,"completeness":"x"},
{"kind":"language-pack","name":"en-xa","version":"1.0.0","url":"p/a.hmp","sha256":%q,"tag":"en-XA","completeness":"x"}]}`,
		now.Add(-time.Minute).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339),
		strings.Repeat("a", 64), strings.Repeat("a", 64))
	doc, err := SignIndex([]byte(body), key)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ParseIndex(doc, trust(t, key), time.Now())
	if err != nil {
		t.Fatalf("a wrong type made the index unreadable: %v", err)
	}
	if len(idx.Packages) != 1 || idx.Packages[0].Tag != "en-XA" || idx.Packages[0].Completeness != nil {
		t.Errorf("kept: %+v", idx.Packages)
	}
}

func TestNewIndexWithLanguagePackReadableByOldEntry(t *testing.T) {
	type oldEntry struct {
		Kind    Kind   `json:"kind"`
		Name    string `json:"name"`
		Version string `json:"version"`
		URL     string `json:"url"`
		SHA256  string `json:"sha256"`
	}
	type oldIndex struct {
		Version  int        `json:"version"`
		Packages []oldEntry `json:"packages"`
	}
	key := newKey(t)
	e := langEntry("en-xa", "en-XA")
	e.Completeness = map[string]int{"public": 100}
	raw, err := trust(t, key).VerifyIndex(signedIndex(t, key, func(i *Index) { i.Packages = append(i.Packages, e) }))
	if err != nil {
		t.Fatal(err)
	}
	var old oldIndex
	if err := jsonx.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	if len(old.Packages) != 4 || old.Packages[3].Kind != KindLanguagePack {
		t.Fatalf("old parser result: %+v", old)
	}
}
