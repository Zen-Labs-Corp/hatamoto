package app

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestImportPlatformHelpNeedsNoDatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	for _, src := range []string{"substack", "ghost", "feed"} {
		var out bytes.Buffer
		if err := runOps(context.Background(), []string{"import", src, "--help"}, nil, &out); err != nil {
			t.Fatalf("%s --help: %v", src, err)
		}
		if !strings.Contains(out.String(), "usage: hatamoto import substack <export.zip>") {
			t.Errorf("%s --help printed %q", src, out.String())
		}
	}
}

func TestImportPlatformUsageInOpsHelp(t *testing.T) {
	for _, want := range []string{"import substack|ghost|feed <file>", "IMPORT-PLATFORMS.md"} {
		if !strings.Contains(opsUsage, want) {
			t.Errorf("opsUsage lacks %q", want)
		}
	}
}

func TestParsePlatformFlags(t *testing.T) {
	f, err := parsePlatformFlags("substack", []string{"export.zip", "--author", "Ada", "--scan-only", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if f.file != "export.zip" || f.author != "Ada" || !f.scanOnly || !f.asJSON {
		t.Errorf("flags = %+v", f)
	}
	if f.noDrafts {
		t.Error("drafts are skipped by default, want imported like the wizard")
	}
	if f, err := parsePlatformFlags("ghost", []string{"a.json", "--no-drafts"}); err != nil || !f.noDrafts {
		t.Errorf("--no-drafts: %+v, %v", f, err)
	}
	if _, err := parsePlatformFlags("feed", []string{"feed.xml", "--author", "Ada"}); err == nil {
		t.Error("--author on feed was accepted")
	}
	if _, err := parsePlatformFlags("ghost", nil); err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("missing file: %v", err)
	}
	if _, err := parsePlatformFlags("ghost", []string{"a.json", "b.json"}); err == nil {
		t.Error("two files were accepted")
	}
	if _, err := parsePlatformFlags("ghost", []string{"a.json", "--resume", "nope"}); err == nil {
		t.Error("bad --resume was accepted")
	}
}

func TestReadPlatformExportMissingFile(t *testing.T) {
	f := &platformFlags{source: "ghost", file: filepath.Join(t.TempDir(), "absent.json")}
	if _, err := readPlatformExport(context.Background(), f); err == nil {
		t.Error("a missing file was accepted")
	}
}

func TestReadPlatformExportRefusesPrivateFeed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f := &platformFlags{source: "feed", file: "http://127.0.0.1:1/x"}
	if _, err := readPlatformExport(ctx, f); err == nil || !strings.Contains(err.Error(), "fetch feed") {
		t.Errorf("private feed address: %v", err)
	}
	if _, err := readPlatformExport(ctx, &platformFlags{source: "ghost", file: "https://example.test/x"}); err == nil {
		t.Error("ghost accepted an address")
	}
}
