// Package i18nscan reads the public and admin string declarations (i18n.M, P,
// AM, AP) from Go source. `hatamoto i18n extract` and the drift test use it;
// the static literal check will share it.
package i18nscan

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/i18n"
)

const i18nPath = "hatamoto.dev/core/internal/i18n"

// Decl is one declaration found at a call site.
type Decl struct {
	ID, Text string
	Plural   map[string]string
	Scope    string // i18n.ScopePublic (M, P) or i18n.ScopeAdmin (AM, AP)
	Pos      string // root-relative "path/file.go:line", forward slashes
}

// ScanDir walks root (the backend module dir), skipping testdata, vendor,
// node_modules, dot dirs and _test.go files, and returns every declaration.
func ScanDir(root string) ([]Decl, error) {
	var decls []Decl
	var errs []error
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (name == "testdata" || name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		found, err := ScanFile(fset, filepath.ToSlash(rel), src)
		if err != nil {
			errs = append(errs, err)
		}
		decls = append(decls, found...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return decls, nil
}

// ScanFile parses one file; name is used in positions.
func ScanFile(fset *token.FileSet, name string, src []byte) ([]Decl, error) {
	if !bytes.Contains(src, []byte(strconv.Quote(i18nPath))) {
		return nil, nil
	}
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	local := ""
	for _, imp := range file.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != i18nPath {
			continue
		}
		local = "i18n"
		if imp.Name != nil {
			local = imp.Name.Name
		}
		if local == "." || local == "_" {
			return nil, fmt.Errorf("%s: dot/blank import of internal/i18n is not scanned", fset.Position(imp.Pos()))
		}
	}
	if local == "" {
		return nil, nil
	}
	var decls []Decl
	var errs []error
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !isDeclFunc(sel.Sel.Name) {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != local {
			return true
		}
		pos := fset.Position(call.Pos())
		d, err := declFromCall(sel.Sel.Name, call, fmt.Sprintf("%s:%d", name, pos.Line))
		if err != nil {
			errs = append(errs, err)
			return true
		}
		decls = append(decls, d)
		return true
	})
	return decls, errors.Join(errs...)
}

func isDeclFunc(name string) bool {
	return name == "M" || name == "P" || name == "AM" || name == "AP"
}

func declFromCall(fn string, call *ast.CallExpr, pos string) (Decl, error) {
	if call.Ellipsis.IsValid() {
		return Decl{}, fmt.Errorf("%s: i18n.%s arguments must be string literals", pos, fn)
	}
	args := make([]string, len(call.Args))
	for i, a := range call.Args {
		lit, ok := a.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return Decl{}, fmt.Errorf("%s: i18n.%s arguments must be string literals", pos, fn)
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return Decl{}, fmt.Errorf("%s: i18n.%s: %w", pos, fn, err)
		}
		args[i] = s
	}
	if len(args) < 2 || ((fn == "M" || fn == "AM") && len(args) != 2) {
		return Decl{}, fmt.Errorf("%s: i18n.%s has the wrong number of arguments", pos, fn)
	}
	d := Decl{ID: args[0], Text: args[1], Scope: i18n.ScopePublic, Pos: pos}
	if fn == "AM" || fn == "AP" {
		d.Scope = i18n.ScopeAdmin
	}
	if forms := args[2:]; len(forms) > 0 {
		if len(forms)%2 != 0 {
			return Decl{}, fmt.Errorf("%s: i18n.%s forms must be category, text pairs", pos, fn)
		}
		d.Plural = make(map[string]string, len(forms)/2)
		for i := 0; i < len(forms); i += 2 {
			if _, dup := d.Plural[forms[i]]; dup {
				return Decl{}, fmt.Errorf("%s: %s: duplicate plural category %q", pos, d.ID, forms[i])
			}
			d.Plural[forms[i]] = forms[i+1]
		}
	}
	return d, nil
}

// Merge folds the public declarations (M, P): repeated IDs (same texts: fine;
// different: error naming both positions), IDs outside "core." are refused, and
// the result is validated through i18n.NewCatalog. Admin declarations are
// ignored; see MergeAdmin.
func Merge(decls []Decl) ([]i18n.Entry, error) {
	return merge(decls, i18n.ScopePublic, "core.", i18n.NewCatalog)
}

// MergeAdmin is Merge for the admin declarations (AM, AP): IDs start with
// "admin." and the text may hold &, as in admin pack files.
func MergeAdmin(decls []Decl) ([]i18n.Entry, error) {
	return merge(decls, i18n.ScopeAdmin, "admin.", i18n.NewAdminCatalog)
}

func merge(decls []Decl, scope, prefix string, newCat func(...i18n.Entry) (*i18n.Catalog, error)) ([]i18n.Entry, error) {
	var errs []error
	first := map[string]Decl{}
	for _, d := range decls {
		if d.Scope != scope {
			continue
		}
		if !strings.HasPrefix(d.ID, prefix) {
			errs = append(errs, fmt.Errorf("%s: %s: %s string ids must start with %q", d.Pos, d.ID, scope, prefix))
			continue
		}
		if prev, ok := first[d.ID]; ok {
			if prev.Text != d.Text || !maps.Equal(prev.Plural, d.Plural) {
				errs = append(errs, fmt.Errorf("%s: %s declared with different texts (also at %s)", d.Pos, d.ID, prev.Pos))
			}
			continue
		}
		e := i18n.Entry{ID: d.ID, Text: d.Text, Plural: d.Plural}
		if _, err := newCat(e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.Pos, err))
			continue
		}
		first[d.ID] = d
	}
	if len(errs) > 0 {
		slices.SortStableFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
		return nil, errors.Join(errs...)
	}
	entries := make([]i18n.Entry, 0, len(first))
	for _, d := range first {
		entries = append(entries, i18n.Entry{ID: d.ID, Text: d.Text, Plural: d.Plural})
	}
	slices.SortFunc(entries, func(a, b i18n.Entry) int { return strings.Compare(a.ID, b.ID) })
	c, err := newCat(entries...)
	if err != nil {
		return nil, err
	}
	return c.Entries(), nil
}

// Scan is ScanDir + Merge.
func Scan(root string) ([]i18n.Entry, error) {
	decls, err := ScanDir(root)
	if err != nil {
		return nil, err
	}
	return Merge(decls)
}

// Result is everything the extractor reads from the core tree.
type Result struct {
	Public, Admin []i18n.Entry
	Literals      []Literal // templates, scripts and Go carriers, sorted
	Refs          []Ref
	Scripts       []Decl // tx declarations in web/admin/js, sorted by Pos
}

// LiteralRoots names what ScanLiterals covers.
var LiteralRoots = []string{TemplateRoot, ScriptRoot, "internal/admin", ServerAdminGlob}

// ScanLiterals returns the user-facing literals that bypass the catalog: the
// admin templates and scripts plus the Go message carriers, sorted. It is what the static
// literal check counts.
func ScanLiterals(root string) ([]Literal, error) {
	lits, _, err := ScanTemplates(root)
	if err != nil {
		return nil, err
	}
	golits, err := ScanGoLiterals(root)
	if err != nil {
		return nil, err
	}
	jslits, _, err := ScanScripts(root)
	if err != nil {
		return nil, err
	}
	lits = append(lits, golits...)
	lits = append(lits, jslits...)
	sortLiterals(lits)
	return lits, nil
}

// ScanAll reads the declarations, the literals and the template refs of the
// tree under root. A tr ref must point to an admin declaration (AM, AP).
func ScanAll(root string) (*Result, error) {
	decls, err := ScanDir(root)
	if err != nil {
		return nil, err
	}
	res := &Result{}
	var errs []error
	jslits, sdecls, err := ScanScripts(root)
	if err != nil {
		errs = append(errs, err)
	}
	slices.SortFunc(sdecls, func(a, b Decl) int { return strings.Compare(a.Pos, b.Pos) })
	decls = append(decls, sdecls...)
	if res.Public, err = Merge(decls); err != nil {
		errs = append(errs, err)
	}
	if res.Admin, err = MergeAdmin(decls); err != nil {
		errs = append(errs, err)
	}
	lits, refs, err := ScanTemplates(root)
	if err != nil {
		errs = append(errs, err)
	}
	golits, err := ScanGoLiterals(root)
	if err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	declared := make(map[string]bool, len(res.Admin))
	for _, e := range res.Admin {
		declared[e.ID] = true
	}
	for _, r := range refs {
		if !declared[r.ID] {
			if r.Script {
				errs = append(errs, fmt.Errorf("%s:%d: trScript id %q is not declared; read it in a script with tx(el, %q, \"English\")", r.File, r.Line, r.ID, r.ID))
				continue
			}
			errs = append(errs, fmt.Errorf("%s:%d: tr id %q is not declared; declare it with i18n.AM", r.File, r.Line, r.ID))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	res.Literals = append(append(lits, golits...), jslits...)
	res.Scripts = sdecls
	sortLiterals(res.Literals)
	res.Refs = refs
	return res, nil
}

// Diff lists IDs added to, removed from and changed in next versus prev (sorted).
func Diff(prev, next []i18n.Entry) (added, removed, changed []string) {
	old := make(map[string]i18n.Entry, len(prev))
	for _, e := range prev {
		old[e.ID] = e
	}
	seen := make(map[string]bool, len(next))
	for _, e := range next {
		seen[e.ID] = true
		o, ok := old[e.ID]
		switch {
		case !ok:
			added = append(added, e.ID)
		case o.Text != e.Text || !maps.Equal(o.Plural, e.Plural):
			changed = append(changed, e.ID)
		}
	}
	for _, e := range prev {
		if !seen[e.ID] {
			removed = append(removed, e.ID)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	slices.Sort(changed)
	return added, removed, changed
}
