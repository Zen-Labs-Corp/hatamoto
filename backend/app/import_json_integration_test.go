//go:build integration

package app

import (
	"bytes"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

// With --json, standard output is the JSON report and nothing else: the
// progress lines and the scan summary go to standard error, so the output can
// be piped to a JSON parser.
func TestWordPressCLIJSONIsOnlyJSON_Integration(t *testing.T) {
	r := newWPRig(t, "https://old.example.test")
	var progress bytes.Buffer
	was := jsonProgressOut
	jsonProgressOut = &progress
	t.Cleanup(func() { jsonProgressOut = was })

	var out bytes.Buffer
	args := []string{"--wxr", "../internal/wpimport/testdata/plain-blog.wxr.xml", "--no-seo-live", "--no-probe-redirects", "--json"}
	if err := runImportWordPress(r.ctx, r.db, r.cfg, args, quietLogger(), &out); err != nil {
		t.Logf("import: %v", err) // a reported problem still prints the report
	}
	var report map[string]any
	if err := jsonx.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("stdout is not one JSON document (%v):\n%s", err, out.String())
	}
	if _, ok := report["run_id"]; !ok {
		t.Errorf("the JSON report has no run_id: %v", report)
	}
	if !strings.Contains(progress.String(), "[content]") {
		t.Errorf("progress lines did not reach standard error:\n%s", progress.String())
	}
}

// The same for the other platform imports and the feed import.
func TestPlatformCLIJSONIsOnlyJSON_Integration(t *testing.T) {
	r := newWPRig(t, "https://news.example.test")
	var progress bytes.Buffer
	was := jsonProgressOut
	jsonProgressOut = &progress
	t.Cleanup(func() { jsonProgressOut = was })

	var out bytes.Buffer
	args := []string{"../internal/platformimport/testdata/feed/rss.xml", "--json"}
	if err := runImportPlatform(r.ctx, r.db, r.cfg, "feed", args, quietLogger(), &out); err != nil {
		t.Logf("import: %v", err)
	}
	var report map[string]any
	if err := jsonx.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("stdout is not one JSON document (%v):\n%s", err, out.String())
	}
	if !strings.Contains(progress.String(), "[") {
		t.Errorf("progress lines did not reach standard error:\n%s", progress.String())
	}
}
