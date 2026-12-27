package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginCacheDir(t *testing.T) {
	for _, tc := range []struct{ data, cache, want string }{
		{"", "", filepath.Join("data", "cache", "wasm")},
		{"/srv/hm", "", "/srv/hm/cache/wasm"},
		{"/srv/hm", "/tmp/c", "/tmp/c"},
		{"/srv/hm", "off", ""},
	} {
		t.Setenv("HATAMOTO_DATA", tc.data)
		t.Setenv("HATAMOTO_PLUGIN_CACHE_DIR", tc.cache)
		if got := LoadPluginConfig().CacheDir; filepath.Clean(got) != filepath.Clean(tc.want) {
			t.Errorf("HATAMOTO_DATA=%q HATAMOTO_PLUGIN_CACHE_DIR=%q: %q, want %q", tc.data, tc.cache, got, tc.want)
		}
	}
}

func TestResolveDataDir(t *testing.T) {
	t.Setenv("HATAMOTO_DATA", "")
	got := ResolveDataDir()
	if !filepath.IsAbs(got) || filepath.Base(got) != "data" {
		t.Errorf("default = %q, want absolute .../data", got)
	}
	t.Setenv("HATAMOTO_DATA", "rel/dir")
	got = ResolveDataDir()
	if !filepath.IsAbs(got) || !strings.HasSuffix(got, filepath.Join("rel", "dir")) {
		t.Errorf("relative env = %q, want absolute", got)
	}
	abs := t.TempDir()
	t.Setenv("HATAMOTO_DATA", " "+abs+" ")
	if got := ResolveDataDir(); got != abs {
		t.Errorf("absolute env = %q, want %q", got, abs)
	}
}

func TestPluginPublicLimitEnv(t *testing.T) {
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_RATE", "")
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_BURST", "")
	c := LoadPluginConfig()
	if c.PublicRate != 10 || c.PublicBurst != 30 || c.Validate() != nil {
		t.Fatalf("defaults = %v/%d, err %v", c.PublicRate, c.PublicBurst, c.Validate())
	}
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_RATE", "40")
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_BURST", "200")
	if c := LoadPluginConfig(); c.PublicRate != 40 || c.PublicBurst != 200 || c.Validate() != nil {
		t.Fatalf("parsed = %v/%d, err %v", c.PublicRate, c.PublicBurst, c.Validate())
	}
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_RATE", "0.1")
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_BURST", "1000")
	if c := LoadPluginConfig(); c.PublicRate != 0.1 || c.PublicBurst != 1000 || c.Validate() != nil {
		t.Fatalf("lower rate/upper burst = %v/%d, err %v", c.PublicRate, c.PublicBurst, c.Validate())
	}
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_RATE", "1000")
	if c := LoadPluginConfig(); c.PublicRate != 1000 || c.Validate() != nil {
		t.Fatalf("upper rate = %v, err %v", c.PublicRate, c.Validate())
	}
	t.Setenv("HATAMOTO_PLUGIN_PUBLIC_RATE", "0.5")
	if c := LoadPluginConfig(); c.PublicRate != 0.5 || c.Validate() != nil {
		t.Fatalf("fractional rate = %v, err %v", c.PublicRate, c.Validate())
	}
}

func TestPluginPublicLimitRejectsBadValues(t *testing.T) {
	for _, tc := range []struct{ name, val string }{
		{"HATAMOTO_PLUGIN_PUBLIC_RATE", "0"},
		{"HATAMOTO_PLUGIN_PUBLIC_RATE", "-1"},
		{"HATAMOTO_PLUGIN_PUBLIC_RATE", "abc"},
		{"HATAMOTO_PLUGIN_PUBLIC_RATE", "NaN"},
		{"HATAMOTO_PLUGIN_PUBLIC_BURST", "1.5"},
		{"HATAMOTO_PLUGIN_PUBLIC_BURST", "0"},
		{"HATAMOTO_PLUGIN_PUBLIC_RATE", "1e-9"},
		{"HATAMOTO_PLUGIN_PUBLIC_RATE", "1e6"},
		{"HATAMOTO_PLUGIN_PUBLIC_BURST", "1001"},
	} {
		t.Setenv("HATAMOTO_PLUGIN_PUBLIC_RATE", "")
		t.Setenv("HATAMOTO_PLUGIN_PUBLIC_BURST", "")
		t.Setenv(tc.name, tc.val)
		err := LoadPluginConfig().Validate()
		if err == nil || !strings.Contains(err.Error(), tc.name) {
			t.Errorf("%s=%q: err = %v, want one naming the variable", tc.name, tc.val, err)
		}
	}
}
