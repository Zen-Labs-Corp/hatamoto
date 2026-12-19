package gallery

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/staticexport"
)

const buildPrefix = "/t/fixture-ok"

// buildFixture serves a tiny site: five kinds, one stylesheet, root-relative links.
func buildFixture() *fakeSource {
	f := newFakeSource()
	f.seeds = []string{"/", "/hello", "/journal", "/about"}
	f.html("/", `<html><head><link rel="stylesheet" href="/theme/assets/a.css"></head><body><h1>Fixture Site</h1>`+
		`<a href="/hello">post</a><a href="/journal">archive</a><a href="/about">about</a></body></html>`)
	f.html("/hello", `<html><body><h1>Hello &amp; Welcome</h1><a href="/">home</a></body></html>`)
	f.html("/journal", `<html><body><h2>Hello &amp; Welcome</h2></body></html>`)
	f.html("/about", `<html><body><h1>About</h1></body></html>`)
	f.put("/theme/assets/a.css", "text/css", `body{background:url(/theme/assets/bg.png)}`)
	f.put("/theme/assets/bg.png", "image/png", "png")
	f.pages["/404.html"] = fakePage{404, "text/html; charset=utf-8", "<html><body>Not found</body></html>"}
	return f
}

func buildInput(t *testing.T, src staticexport.Source, out io.Writer) BuildInput {
	t.Helper()
	kinds, err := DeclaredKinds(fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	probes, reasons := Probes(kinds, fixtureSeeded())
	return BuildInput{
		Theme: "fixture-ok", Version: "1.0.0", CoreVersion: "test",
		Source: src, Kinds: kinds, Probes: probes, ProbeReasons: reasons,
		SeedWarnings: []string{`seed key "entries" is not applied`},
		Package:      fstest.MapFS{"assets/screenshot.png": {Data: []byte("png")}},
		Folder:       Folder{Root: filepath.Join(t.TempDir(), "demos")},
		Prefix:       buildPrefix, Limits: DefaultLimits, Out: out,
		Now: func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) },
	}
}

func readResultFile(t *testing.T, in BuildInput) Result {
	t.Helper()
	r, ok, err := in.Folder.Existing(in.Theme, in.Version)
	if err != nil || !ok {
		t.Fatalf("Existing: ok=%v err=%v", ok, err)
	}
	return *r
}

func TestBuild_OKWritesBuiltFolder(t *testing.T) {
	var out strings.Builder
	in := buildInput(t, buildFixture(), &out)
	res, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusBuilt || len(res.Reasons) != 0 {
		t.Fatalf("result = %+v", res)
	}
	dir := filepath.Join(in.Folder.Root, "fixture-ok", "1.0.0")
	for _, name := range []string{"index.html", "404.html", "theme/assets/a.css", "result.json", "manifest.json", "screenshots/screenshot.png"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if idx := readFile(t, dir, "index.html"); !strings.Contains(idx, `href="/t/fixture-ok/theme/assets/a.css"`) ||
		!strings.Contains(idx, `href="/t/fixture-ok/hello"`) {
		t.Errorf("index.html was not rebased:\n%s", idx)
	}
	if css := readFile(t, dir, "theme/assets/a.css"); !strings.Contains(css, "url(/t/fixture-ok/theme/assets/bg.png)") {
		t.Errorf("css was not rebased: %s", css)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := staticexport.ReadManifest(strings.NewReader(string(raw)))
	if err != nil || m.Files["index.html"].Size != int64(len(readFile(t, dir, "index.html"))) {
		t.Errorf("manifest does not describe the rebased files: %v %+v", err, m.Files["index.html"])
	}
	if res.Files != len(m.Files) || res.Files == 0 {
		t.Errorf("Files = %d, manifest has %d", res.Files, len(m.Files))
	}
	if got := readResultFile(t, in); got.Status != StatusBuilt || len(got.Kinds) != 5 || got.Limits.MaxFiles != 5000 {
		t.Errorf("result.json = %+v", got)
	}
	var stored Result
	rawRes, _ := os.ReadFile(filepath.Join(dir, "result.json"))
	if err := jsonx.Unmarshal(rawRes, &stored, jsonx.Stored); err != nil || len(stored.Warnings) == 0 {
		t.Errorf("seed warning not kept in result.json: %v %v", err, stored.Warnings)
	}
	for _, want := range []string{"render   ", "5/5 kinds ok", "limits   files", "output   ", "ledger   not recorded"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, out.String())
		}
	}
	if _, ok, _ := in.Folder.Current("fixture-ok"); ok {
		t.Error("Build published the version")
	}
	if _, err := os.Stat(filepath.Join(in.Folder.Root, "fixture-ok", "index.json")); err != nil {
		t.Errorf("index.json not written: %v", err)
	}
}

func TestBuild_FailedKindKeepsOnlyResult(t *testing.T) {
	src := buildFixture()
	src.pages["/journal"] = fakePage{500, "text/html", "<p>boom</p>"}
	in := buildInput(t, src, nil)
	res, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusFailed || !containsReason(res.Reasons, `kind "archive": status 500`) {
		t.Fatalf("result = %+v", res)
	}
	dir := filepath.Join(in.Folder.Root, "fixture-ok", "1.0.0")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "result.json" {
		t.Errorf("failed folder holds %v, %v; want only result.json", entries, err)
	}
	if _, ok, _ := in.Folder.Current("fixture-ok"); ok {
		t.Error("a failed build created current")
	}
	if err := in.Folder.Publish("fixture-ok", "1.0.0"); err == nil {
		t.Error("a failed version could be published")
	}
}

func TestBuild_MissingSeedKindFails(t *testing.T) {
	in := buildInput(t, buildFixture(), nil)
	in.ProbeReasons = []string{`kind "author": the seed has no author`}
	res, err := Build(t.Context(), in)
	if err != nil || res.Status != StatusFailed || !containsReason(res.Reasons, `kind "author": the seed has no author`) {
		t.Fatalf("result = %+v err=%v", res, err)
	}
}

func TestBuild_StylesheetNotInFolderFails(t *testing.T) {
	src := buildFixture()
	src.html("/", `<html><body><h1>Fixture Site</h1><link rel="stylesheet" href="/theme/assets/gone.css"><a href="/hello">p</a><a href="/journal">a</a><a href="/about">b</a></body></html>`)
	res, err := Build(t.Context(), buildInput(t, src, nil))
	if err != nil || res.Status != StatusFailed || !containsReason(res.Reasons, "gone.css") {
		t.Fatalf("result = %+v err=%v", res, err)
	}
}

func TestBuild_ByteLimitBreachNamed(t *testing.T) {
	in := buildInput(t, buildFixture(), nil)
	in.Limits = Limits{Timeout: time.Minute, MaxFiles: 100, MaxBytes: 60}
	res, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusFailed || !containsReason(res.Reasons, "limit: bytes") {
		t.Fatalf("result = %+v", res)
	}
	if got := readResultFile(t, in); !containsReason(got.Reasons, "limit: bytes") {
		t.Errorf("result.json reasons = %v", got.Reasons)
	}
}

func TestBuild_FileLimitBreachNamed(t *testing.T) {
	in := buildInput(t, buildFixture(), nil)
	in.Limits = Limits{Timeout: time.Minute, MaxFiles: 2, MaxBytes: 1 << 20}
	res, _ := Build(t.Context(), in)
	if res.Status != StatusFailed || !containsReason(res.Reasons, "limit: files") {
		t.Fatalf("result = %+v", res)
	}
}

// slowSource blocks every fetch until the build context ends.
type slowSource struct{ *fakeSource }

func (s slowSource) Fetch(ctx context.Context, p string, w io.Writer) (staticexport.Response, error) {
	<-ctx.Done()
	return staticexport.Response{}, ctx.Err()
}

func TestBuild_TimeoutNamed(t *testing.T) {
	src := slowSource{buildFixture()}
	in := buildInput(t, src, nil)
	in.Limits.Timeout = time.Second
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	res, err := Build(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusFailed || !containsReason(res.Reasons, "limit: time 1s") {
		t.Fatalf("result = %+v", res)
	}
}

func TestBuild_RebuildOfFailedVersionReplacesIt(t *testing.T) {
	src := buildFixture()
	src.pages["/about"] = fakePage{500, "text/html", "x"}
	in := buildInput(t, src, nil)
	if res, _ := Build(t.Context(), in); res.Status != StatusFailed {
		t.Fatalf("first build = %+v", res)
	}
	in.Source = buildFixture()
	res, err := Build(t.Context(), in)
	if err != nil || res.Status != StatusBuilt {
		t.Fatalf("second build = %+v err=%v", res, err)
	}
	if res, err = Build(t.Context(), in); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Errorf("rebuild of a built version: %v", err)
	}
}

func containsReason(reasons []string, sub string) bool {
	for _, r := range reasons {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

type recordingLedger struct {
	NopLedger
	rows []BuildRow
}

func (l *recordingLedger) Finish(_ context.Context, _ int64, r BuildRow) error {
	l.rows = append(l.rows, r)
	return nil
}

func TestBuild_CommitErrorFinishesLedgerRow(t *testing.T) {
	in := buildInput(t, buildFixture(), nil)
	if res, err := Build(t.Context(), in); err != nil || res.Status != StatusBuilt {
		t.Fatalf("first build = %+v err=%v", res, err)
	}
	led := &recordingLedger{}
	in.Ledger = led
	if _, err := Build(t.Context(), in); err == nil {
		t.Fatal("rebuild of a built version succeeded")
	}
	if len(led.rows) != 1 || led.rows[0].Status != StatusFailed || !containsReason(led.rows[0].Reasons, "immutable") {
		t.Fatalf("ledger rows = %+v", led.rows)
	}
}

func TestRecordFailure_WritesResultAndReason(t *testing.T) {
	in := buildInput(t, nil, nil)
	led := &recordingLedger{}
	in.Ledger = led
	if err := RecordFailure(t.Context(), in, errors.New("install theme: template does not parse")); err != nil {
		t.Fatal(err)
	}
	r := readResultFile(t, in)
	if r.Status != StatusFailed || !containsReason(r.Reasons, "template does not parse") {
		t.Fatalf("result = %+v", r)
	}
	if len(led.rows) != 1 || !containsReason(led.rows[0].Reasons, "template does not parse") {
		t.Fatalf("ledger rows = %+v", led.rows)
	}

	// A spent deadline is named as the time limit, and a built version is never replaced.
	in2 := buildInput(t, nil, nil)
	in2.Limits.Timeout = 3 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	if err := RecordFailure(ctx, in2, ctx.Err()); err != nil {
		t.Fatal(err)
	}
	if r := readResultFile(t, in2); !containsReason(r.Reasons, "limit: time 3s") {
		t.Fatalf("result = %+v", r)
	}
	in3 := buildInput(t, buildFixture(), nil)
	if res, err := Build(t.Context(), in3); err != nil || res.Status != StatusBuilt {
		t.Fatalf("build = %+v %v", res, err)
	}
	if err := RecordFailure(t.Context(), in3, errors.New("x")); err == nil {
		t.Error("a built version was replaced")
	}
	if readResultFile(t, in3).Status != StatusBuilt {
		t.Error("built version changed")
	}
}

func TestBuild_RequireExportedMissingFileFails(t *testing.T) {
	src := buildFixture()
	// Served when probed, but no seed or link reaches it, so the crawl never writes it.
	src.html("/hidden", `<html><body><h1>Hidden</h1></body></html>`)
	in := buildInput(t, src, nil)
	in.RequireExported = true
	in.Probes = append(in.Probes, Probe{Kind: "page:hidden", Path: "/hidden", Status: 200, Want: "Hidden"})
	res, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusFailed || !containsReason(res.Reasons, `kind "page:hidden": /hidden not exported`) {
		t.Fatalf("result = %+v", res)
	}
}

func TestBuild_RequireExportedPasses(t *testing.T) {
	in := buildInput(t, buildFixture(), nil)
	in.RequireExported = true
	res, err := Build(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusBuilt || len(res.Reasons) != 0 {
		t.Fatalf("result = %+v", res)
	}
}
