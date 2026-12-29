package packages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

// versionsDir writes hello at current as hello.hmp and at each of older as
// versions/hello/hello-<v>.hmp.
func versionsDir(t *testing.T, current string, older ...string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(path, version string) {
		files := pluginFiles()
		files[PluginManifest] = []byte(strings.Replace(pluginJSON, "1.0.0", version, 1))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, packForMeta(t, files), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "hello.hmp"), current)
	for _, v := range older {
		write(filepath.Join(dir, OlderVersionsDir, "hello", "hello-"+v+".hmp"), v)
	}
	return dir
}

func buildVersions(t *testing.T, dir string) (Entry, []byte) {
	t.Helper()
	key := newKey(t)
	doc, err := BuildIndex(dir, "packages/", key, time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := trust(t, key).VerifyIndex(doc)
	if err != nil {
		t.Fatal(err)
	}
	var idx Index
	if err := jsonx.Unmarshal(raw, &idx); err != nil {
		t.Fatal(err)
	}
	e, ok := idx.Find(KindPlugin, "hello")
	if !ok {
		t.Fatalf("hello missing from %s", raw)
	}
	return e, raw
}

func TestBuildIndexKeepsTheLastFiveVersions(t *testing.T) {
	older := []string{"0.4.0", "0.5.0", "0.6.0", "0.7.0", "0.8.0", "0.9.0"}
	e, _ := buildVersions(t, versionsDir(t, "0.10.0", older...))

	if e.Version != "0.10.0" || e.URL != "packages/hello.hmp" {
		t.Errorf("the single-version fields must keep describing the newest: %s %s", e.Version, e.URL)
	}
	var got []string
	for _, v := range e.Versions {
		got = append(got, v.Version)
	}
	if want := "0.10.0 0.9.0 0.8.0 0.7.0 0.6.0"; strings.Join(got, " ") != want {
		t.Errorf("versions = %v, want %s", got, want)
	}
	old, ok := e.At("0.8.0")
	if !ok || old.URL != "packages/versions/hello/hello-0.8.0.hmp" || old.SHA256 == e.SHA256 || old.Size == 0 {
		t.Errorf("0.8.0: %+v %v", old, ok)
	}
	if _, ok := e.At("0.5.0"); ok {
		t.Error("0.5.0 is past the last five and must not be listed")
	}
}

func TestBuildIndexWithoutOlderVersionsHasNoList(t *testing.T) {
	e, raw := buildVersions(t, versionsDir(t, "1.0.0"))
	if e.Versions != nil || strings.Contains(string(raw), `"versions"`) {
		t.Errorf("versions list on a package with one version: %s", raw)
	}
}

func TestBuildIndexRefusesBadOlderVersions(t *testing.T) {
	tests := map[string]*struct {
		current string
		older   []string
		want    string
	}{
		"newer than the listed": {"1.0.0", []string{"1.1.0"}, "older than the listed"},
		"same as the listed":    {"1.0.0", []string{"1.0.0"}, "older than the listed"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := BuildIndex(versionsDir(t, tt.current, tt.older...), "p/", newKey(t), time.Now(), time.Hour)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
	dir := versionsDir(t, "1.0.0")
	stray := filepath.Join(dir, OlderVersionsDir, "other")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(filepath.Join(dir, "hello.hmp"))
	if err := os.WriteFile(filepath.Join(stray, "other-0.1.0.hmp"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildIndex(dir, "p/", newKey(t), time.Now(), time.Hour); err == nil {
		t.Error("an older file of the same version as the listed one must be refused")
	}
}

func TestEntryNewestMatchingAndAt(t *testing.T) {
	e := Entry{Version: "0.10.0", URL: "a", SHA256: "x", Versions: []VersionRef{
		{Version: "0.10.0", URL: "a", SHA256: "x"}, {Version: "0.9.1", URL: "b", SHA256: "y"}, {Version: "0.9.0", URL: "c", SHA256: "z"}}}
	nine := func(v string) bool { return strings.HasPrefix(v, "0.9.") }
	if v, ok := e.NewestMatching(nine); !ok || v != "0.9.1" {
		t.Errorf("newest 0.9: %s %v", v, ok)
	}
	if at, ok := e.At("0.9.1"); !ok || at.URL != "b" || at.SHA256 != "y" || at.Version != "0.9.1" {
		t.Errorf("At: %+v %v", at, ok)
	}
	// v1.5.11-style entry: no list, one version.
	old := Entry{Version: "0.10.0", URL: "a"}
	if _, ok := old.NewestMatching(nine); ok {
		t.Error("an entry without a list offers only its version")
	}
	if v, ok := old.NewestMatching(func(string) bool { return true }); !ok || v != "0.10.0" {
		t.Errorf("single version: %s %v", v, ok)
	}
}

func TestEntryVersionsOfTheWrongTypeAreDropped(t *testing.T) {
	var e Entry
	if err := jsonx.Unmarshal([]byte(`{"kind":"plugin","name":"x","version":"1.0.0","versions":"nope"}`), &e); err != nil || e.Versions != nil {
		t.Errorf("err %v versions %v", err, e.Versions)
	}
}
