package importjob

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/google/uuid"
)

// maxFormFiles is how many form export files one run takes.
const maxFormFiles = 8

// FormUpload is one uploaded form export. Ext is ".json" or ".nff"; the
// handler has already sniffed and parsed Data.
type FormUpload struct {
	Ext  string
	Data []byte
}

// formsDir holds the form export files of a run until it completes.
func (m *Manager) formsDir(id uuid.UUID) string {
	return filepath.Join(m.cfg.SpoolDir, id.String()+".forms")
}

// spoolForms replaces the run's form export files with files. No files leaves
// no directory.
func (m *Manager) spoolForms(id uuid.UUID, files []FormUpload) error {
	dir := m.formsDir(id)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	if len(files) > maxFormFiles {
		return &ValidationError{"form_files", fmt.Sprintf("Upload at most %d form files.", maxFormFiles)}
	}
	for _, f := range files {
		if f.Ext != ".json" && f.Ext != ".nff" {
			return &ValidationError{"form_files", "Form files must end in .json or .nff."}
		}
	}
	if err := CheckSpoolDir(m.cfg.SpoolDir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	for i, f := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d%s", i+1, f.Ext)), f.Data, 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return err
		}
	}
	return nil
}

// formFilePaths lists the run's spooled form files in upload order.
func (m *Manager) formFilePaths(id uuid.UUID) []string {
	paths, _ := filepath.Glob(filepath.Join(m.formsDir(id), "*"))
	sort.Strings(paths)
	return paths
}
