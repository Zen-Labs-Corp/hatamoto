package main

import (
	"path/filepath"
	"testing"
)

func stamped(t *testing.T, a string, root string) []Page {
	t.Helper()
	pages, m := contentSite(a, "## Real\n")
	for i := range pages {
		pages[i].Hash = "file-" + pages[i].Path
	}
	m.Root = root
	StampHashes(pages, m)
	return pages
}

func TestStampHashIsStableAndSeesLinkTargets(t *testing.T) {
	t.Parallel()
	a1 := stamped(t, "[x](b.md)\n", "docs")
	a2 := stamped(t, "[x](b.md)\n", "docs")
	for i := range a1 {
		if a1[i].Hash != a2[i].Hash || a1[i].Hash == "file-"+a1[i].Path {
			t.Fatalf("%s: hash must be stable and stamped: %q %q", a1[i].Path, a1[i].Hash, a2[i].Hash)
		}
	}
	// Same file bytes, different resolved link target (manifest root moved):
	// the page that links must change, the one that does not must not.
	moved := stamped(t, "[x](b.md)\n", "handbook")
	if a1[2].Hash == moved[2].Hash {
		t.Error("a page whose link target moved kept its hash")
	}
	if a1[3].Hash == moved[3].Hash {
		t.Error("the parent path is part of the hash, so a moved root must change every page")
	}
}

func TestStampHashSeesConverterVersion(t *testing.T) {
	t.Parallel()
	p := Page{Section: "s", Slug: "a", Hash: "file"}
	if stampHash("1", p, "/docs/s", "<p>x</p>") == stampHash("2", p, "/docs/s", "<p>x</p>") {
		t.Fatal("converter version must change the hash")
	}
	if stampHash("1", p, "/docs/s", "<p>x</p>") == stampHash("1", p, "/docs/t", "<p>x</p>") {
		t.Fatal("parent path must change the hash")
	}
	if stampHash("1", p, "/docs/s", "<p>x</p>") == stampHash("1", p, "/docs/s", "<p>y</p>") {
		t.Fatal("converted html must change the hash")
	}
}

func TestStampHashSeesNextTargets(t *testing.T) {
	t.Parallel()
	hashOf := func(next ...string) string {
		pages, m := contentSite("## A\n", "## B\n")
		pages[2].Next = next
		for i := range pages {
			pages[i].Hash = "file"
		}
		StampHashes(pages, m)
		return pages[2].Hash
	}
	if hashOf("b.md", "index.md") == hashOf("index.md", "b.md") {
		t.Error("the order of the next targets must change the hash")
	}
	if hashOf("b.md", "index.md") == hashOf() {
		t.Error("removing next must change the hash")
	}
	if first, second := hashOf("b.md", "index.md"), hashOf("b.md", "index.md"); first != second {
		t.Error("hash must be stable")
	}
}

func TestStampHashSeesSourcePath(t *testing.T) {
	t.Parallel()
	p := Page{Section: "s", Slug: "a", Hash: "file"}
	q := p
	q.SourcePath = "docs/site/s/a.md"
	if stampHash(converterVersion, p, "/docs/s", "<p>x</p>") == stampHash(converterVersion, q, "/docs/s", "<p>x</p>") {
		t.Fatal("the source path must be part of the stamp hash")
	}
	if converterVersion != "3" {
		t.Fatalf("converterVersion = %q, want 3 (the version the published docs were stamped with); bump it only with a converter change", converterVersion)
	}
}

func TestLoadStampedHashCoversSourcePath(t *testing.T) {
	t.Parallel()
	root := site(t, baseFiles())
	base := filepath.Dir(root)
	pages, m, err := loadStamped(root, env(map[string]string{baseDirEnv: base}))
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(base, filepath.Join(root, "a", "one.md"))
	if err != nil {
		t.Fatal(err)
	}
	var p Page
	for _, q := range pages {
		if q.Section == "a" && q.Slug == "one" {
			p = q
		}
	}
	if want := filepath.ToSlash(rel); p.SourcePath != want {
		t.Fatalf("SourcePath = %q, want %q", p.SourcePath, want)
	}
	// Recompute the hash from the unstamped file hash with an empty SourcePath:
	// stamping before SetSourcePaths would have produced exactly that.
	raw, _, err := LoadSite(root)
	if err != nil {
		t.Fatal(err)
	}
	StampHashes(raw, m)
	for _, q := range raw {
		if q.Section == "a" && q.Slug == "one" && q.Hash == p.Hash {
			t.Fatal("hash ignores SourcePath: StampHashes ran before SetSourcePaths")
		}
	}
}
