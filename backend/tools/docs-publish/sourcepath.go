package main

import (
	"os"
	"path/filepath"
	"strings"
)

// SourceRoot is the directory source_path is relative to: DOCS_PUBLISH_BASE_DIR
// when set (make sets the repo root), else the nearest ancestor of root that
// holds a .git entry (directory or file), else the parent of root.
func SourceRoot(root string, getenv func(string) string) string {
	if b := strings.TrimSpace(getenv(baseDirEnv)); b != "" {
		if abs, err := filepath.Abs(b); err == nil {
			return resolveLinks(abs)
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return filepath.Dir(root)
	}
	abs = resolveLinks(abs)
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return filepath.Dir(abs)
}

// resolveLinks follows symlinks so a symlinked --root and make's resolved
// $(CURDIR) compare equal; an unresolvable path is returned as is.
func resolveLinks(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// SetSourcePaths fills Page.SourcePath with each page's slashed path relative
// to base. A page outside base gets its path relative to the parent of root.
func SetSourcePaths(pages []Page, root, base string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}
	absRoot = resolveLinks(absRoot)
	for i := range pages {
		abs, err := filepath.Abs(pages[i].Path)
		if err != nil {
			abs = pages[i].Path
		}
		abs = resolveLinks(abs)
		rel, err := filepath.Rel(base, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel, err = filepath.Rel(filepath.Dir(absRoot), abs); err != nil {
				rel = pages[i].Path
			}
		}
		pages[i].SourcePath = filepath.ToSlash(rel)
	}
}
