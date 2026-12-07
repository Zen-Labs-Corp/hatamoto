package platformimport

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// nameRE matches the names of the import sources as product names and paths.
// The bare word "ghost" is never matched (button variants use it).
var nameRE = regexp.MustCompile(`(?i)substack|/import/ghost|\bGhost (?:export|content|JSON|site|import|posts?|pages?|tiers?|members?|admin|redirects?)\b`)

// nameAllowed lists the files (exact path) and directories (prefix) where the
// source names belong: import screens, import help and the import docs.
var nameAllowed = []string{
	"backend/internal/platformimport/",
	"backend/internal/importjob/platform",
	"backend/internal/admin/import_platform",
	"backend/web/admin/pages/import/platform-",
	"backend/internal/admin/testdata/golden/pages/import-platform-",
	"backend/app/import_platform",
	"backend/app/ops.go",
	"docs/IMPORT-PLATFORMS.md",
	"docs/CLI.md",
	"scripts/admin-qa/import-platforms.mjs",
	"scripts/admin-qa/urls.mjs",
}

// nameFilesMustExist are allow-list entries that name one file: a rename
// would silently widen nothing but would leave the list stale.
var nameFilesMustExist = []string{
	"backend/app/ops.go", "docs/IMPORT-PLATFORMS.md", "docs/CLI.md",
	"scripts/admin-qa/import-platforms.mjs", "scripts/admin-qa/urls.mjs",
}

// TestNeutralSourceNames fails when a tracked file outside the allow-list names
// an import source.
func TestNeutralSourceNames(t *testing.T) {
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skip("not in a git checkout")
	}
	root := strings.TrimSpace(string(top))
	list, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		t.Skip("git ls-files failed")
	}
	for _, f := range nameFilesMustExist {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Errorf("allow-listed file %s is missing: update the list", f)
		}
	}
	for _, name := range strings.Split(string(list), "\x00") {
		if name == "" || strings.HasPrefix(name, ".pi/") || nameAllowedPath(name) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			continue
		}
		for i, line := range bytes.Split(b, []byte("\n")) {
			if m := nameRE.Find(line); m != nil {
				t.Errorf("%s:%d: names an import source (%q) outside the import screens and help", name, i+1, m)
			}
		}
	}
}

func nameAllowedPath(name string) bool {
	for _, p := range nameAllowed {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func TestNeutralPatternIgnoresBareGhost(t *testing.T) {
	for _, s := range []string{`Variant "ghost"`, "hm-btn--ghost", "Ghost", "a ghost story"} {
		if nameRE.MatchString(s) {
			t.Errorf("%q must not match", s)
		}
	}
	for _, s := range []string{"Substack", "/import/ghost", "Ghost export", "SUBSTACK"} {
		if !nameRE.MatchString(s) {
			t.Errorf("%q must match", s)
		}
	}
}
