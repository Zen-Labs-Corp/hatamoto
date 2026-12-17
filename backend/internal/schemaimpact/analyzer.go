package schemaimpact

import (
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"log/slog"
	"sync"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
)

// Source lists the installed theme and plugin packages.
type Source interface {
	Packages(ctx context.Context) ([]Package, error)
}

// Analyzer builds impact reports. It keeps the template references of each
// package and re-reads an archive only when its content hash changes.
type Analyzer struct {
	src  Source
	mu   sync.Mutex
	refs map[string]cachedRefs
}

type cachedRefs struct {
	sha  string
	refs []Ref
}

// New returns an Analyzer over src. A nil src scans the built-in theme only.
func New(src Source) *Analyzer {
	return &Analyzer{src: src, refs: map[string]cachedRefs{}}
}

// Impact reports what the type cur and a proposed new schema (may be empty)
// touch among installed packages.
func (a *Analyzer) Impact(ctx context.Context, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) (*Report, error) {
	var pkgs []Package
	if a.src != nil {
		var err error
		if pkgs, err = a.src.Packages(ctx); err != nil {
			return nil, err
		}
	}
	themeActive := false
	for _, p := range pkgs {
		themeActive = themeActive || (p.Kind == "theme" && p.Active)
	}
	pkgs = append(pkgs, Package{Kind: "theme", Name: "default", SHA: "builtin", Active: !themeActive, Open: func(context.Context) (fs.FS, error) { return render.DefaultFS(), nil }})
	for i := range pkgs {
		var ok bool
		if pkgs[i].Refs, ok = a.refsOf(ctx, pkgs[i]); !ok {
			pkgs[i].Unchecked = true
		}
	}
	return Build(cur, proposed, renames, pkgs)
}

// refsOf returns the template references of p and whether the scan worked.
// The cache holds one entry per package and replaces it when the content hash
// changes. Failures are not cached. The archive is read outside the lock.
func (a *Analyzer) refsOf(ctx context.Context, p Package) ([]Ref, bool) {
	key := p.Kind + "/" + p.Name
	a.mu.Lock()
	c, ok := a.refs[key]
	a.mu.Unlock()
	if ok && c.sha == p.SHA {
		return c.refs, true
	}
	if p.Open == nil {
		return nil, true
	}
	fsys, err := p.Open(ctx)
	if err != nil {
		slog.Warn("schema impact: cannot open package", "package", p.Name, "err", err)
		return nil, false
	}
	refs, err := ScanFS(fsys)
	if err != nil {
		slog.Warn("schema impact: cannot scan package", "package", p.Name, "err", err)
		return nil, false
	}
	a.mu.Lock()
	a.refs[key] = cachedRefs{sha: p.SHA, refs: refs}
	a.mu.Unlock()
	return refs, true
}
