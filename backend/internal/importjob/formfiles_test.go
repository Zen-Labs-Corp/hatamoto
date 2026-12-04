package importjob

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/wpimport"
)

func TestSpoolFormsWritesPrivateFilesInOrder(t *testing.T) {
	m := &Manager{cfg: Config{SpoolDir: filepath.Join(t.TempDir(), "spool")}}
	id := uuid.New()
	if err := m.spoolForms(id, []FormUpload{{".json", []byte(`[1]`)}, {".nff", []byte("a:1")}}); err != nil {
		t.Fatal(err)
	}
	paths := m.formFilePaths(id)
	if len(paths) != 2 || filepath.Base(paths[0]) != "1.json" || filepath.Base(paths[1]) != "2.nff" {
		t.Fatalf("paths = %v", paths)
	}
	if fi, _ := os.Stat(m.formsDir(id)); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v, want 0700", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(paths[0]); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(paths[1]); string(b) != "a:1" {
		t.Errorf("content %q", b)
	}
	// A second spool replaces the first; none removes the directory.
	if err := m.spoolForms(id, []FormUpload{{".json", []byte(`[]`)}}); err != nil || len(m.formFilePaths(id)) != 1 {
		t.Fatalf("replace: %v %v", err, m.formFilePaths(id))
	}
	if err := m.spoolForms(id, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.formsDir(id)); !os.IsNotExist(err) {
		t.Error("no files left the directory behind")
	}
}

func TestSpoolFormsRefusals(t *testing.T) {
	m := &Manager{cfg: Config{SpoolDir: t.TempDir()}}
	id := uuid.New()
	many := make([]FormUpload, wpimport.MaxFormFiles+1)
	for i := range many {
		many[i] = FormUpload{".json", []byte("[]")}
	}
	for name, files := range map[string][]FormUpload{
		"too many":      many,
		"bad extension": {{"../x.json", []byte("[]")}},
		"html":          {{".html", []byte("<p>")}},
	} {
		var ve *ValidationError
		if err := m.spoolForms(id, files); !errors.As(err, &ve) {
			t.Errorf("%s: err = %v, want a ValidationError", name, err)
		}
		if _, err := os.Stat(m.formsDir(id)); !os.IsNotExist(err) {
			t.Errorf("%s: a refused upload left files", name)
		}
	}
}
