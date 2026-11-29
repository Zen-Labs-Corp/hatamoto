package migrations

import (
	"io/fs"
	"strings"
	"testing"
)

// TestSQLVersionsUnique fails when two embedded .sql migrations share a version
// prefix (the digits before the first '_'). goose refuses to start on such a tree.
func TestSQLVersionsUnique(t *testing.T) {
	entries, err := fs.ReadDir(FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		version, _, _ := strings.Cut(name, "_")
		if other, dup := seen[version]; dup {
			t.Errorf("duplicate migration version %s: %s and %s", version, other, name)
			continue
		}
		seen[version] = name
	}
}
