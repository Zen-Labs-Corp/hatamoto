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
// package by its content hash, so archives are read once.
type Analyzer struct {
	src  Source
	mu   sync.Mutex
	refs map[string][]Ref
}

// New returns an Analyzer over src. A nil src scans the built-in theme only.
func New(src Source) *Analyzer {
	return &Analyzer{src: src, refs: map[string][]Ref{}}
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
		pkgs[i].Refs = a.refsOf(ctx, pkgs[i])
	}
	return Build(cur, proposed, renames, pkgs)
}

func (a *Analyzer) refsOf(ctx context.Context, p Package) []Ref {
	key := p.Kind + "/" + p.Name + "/" + p.SHA
	a.mu.Lock()
	defer a.mu.Unlock()
	if r, ok := a.refs[key]; ok {
		return r
	}
	if p.Open == nil {
		return nil
	}
	fsys, err := p.Open(ctx)
	if err != nil {
		slog.Warn("schema impact: cannot open package", "package", p.Name, "err", err)
		return nil
	}
	refs, err := ScanFS(fsys)
	if err != nil {
		slog.Warn("schema impact: cannot scan package", "package", p.Name, "err", err)
		return nil
	}
	a.refs[key] = refs
	return refs
}
