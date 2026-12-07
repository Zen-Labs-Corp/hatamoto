package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSourceRoot(t *testing.T) {
	t.Parallel()
	none := env(nil)

	t.Run("env wins", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		if got := SourceRoot(filepath.Join(base, "x"), env(map[string]string{baseDirEnv: base})); got != base {
			t.Fatalf("got %q, want %q", got, base)
		}
	})
	t.Run("git dir", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		root := filepath.Join(repo, "docs", "site")
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := SourceRoot(root, none); got != repo {
			t.Fatalf("got %q, want %q", got, repo)
		}
	})
	t.Run("git file", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		root := filepath.Join(repo, "docs", "site")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := SourceRoot(root, none); got != repo {
			t.Fatalf("got %q, want %q", got, repo)
		}
	})
	t.Run("no git falls back to the parent of root", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if _, err := os.Stat("/.git"); err == nil {
			t.Skip("filesystem root is a repository")
		}
		if got := SourceRoot(root, none); got != filepath.Dir(root) {
			t.Fatalf("got %q, want %q", got, filepath.Dir(root))
		}
	})
}

func TestSetSourcePaths(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	root := filepath.Join(repo, "docs", "site")
	pages := []Page{{Path: filepath.Join(root, "s", "a.md")}, {Path: filepath.Join(root, "..", "..", "..", "out", "b.md")}}
	SetSourcePaths(pages, root, repo)
	if got := pages[0].SourcePath; got != "docs/site/s/a.md" {
		t.Fatalf("got %q", got)
	}
	if got := pages[1].SourcePath; got == "" || filepath.IsAbs(got) {
		t.Fatalf("outside page: got %q", got)
	}
}

func TestSetSourcePathsRelativeRoot(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "docs", "site"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	pages := []Page{{Path: filepath.Join("docs", "site", "s", "a.md")}}
	SetSourcePaths(pages, filepath.Join("docs", "site"), SourceRoot(filepath.Join("docs", "site"), env(map[string]string{baseDirEnv: repo})))
	if got := pages[0].SourcePath; got != "docs/site/s/a.md" {
		t.Fatalf("got %q", got)
	}
}

func TestSetSourcePathsResolvesSymlinkedRoot(t *testing.T) {
	t.Parallel()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(repo, "docs", "site")
	if err := os.MkdirAll(filepath.Join(real, "s"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "s", "a.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	pages := []Page{{Path: filepath.Join(link, "s", "a.md")}}
	base := SourceRoot(link, env(map[string]string{baseDirEnv: repo}))
	SetSourcePaths(pages, link, base)
	if got := pages[0].SourcePath; got != "docs/site/s/a.md" {
		t.Fatalf("got %q", got)
	}
}
