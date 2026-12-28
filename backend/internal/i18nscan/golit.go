package i18nscan

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// GoLiteralDirs are scanned recursively (non-test .go files, testdata and dot
// dirs skipped); ServerAdminGlob adds the admin handlers of internal/server.
var GoLiteralDirs = []string{"internal/admin"}

// ServerAdminGlob matches the admin handlers outside internal/admin.
const ServerAdminGlob = "internal/server/admin_*.go"

// ScanGoLiterals counts the message literals of GoLiteralDirs and
// ServerAdminGlob under root. Missing directories give nothing. The result is
// sorted.
//
// The message sites counted, one literal each:
//
//	X.SetFlash(w, r, kind, MSG)          "go:flash"
//	X.setFlashAt(w, r, path, kind, MSG)  "go:flash"
//	http.Error(w, MSG, code)             "go:http.Error"
//	ui.FieldError{Label: L, Message: M}  "go:field.Label", "go:field.Message"
//	                                     (also positional, and bare FieldError
//	                                     inside package ui)
//	<map>[k] = MSG                       "go:errors" (<map> is an identifier or
//	                                     selector named Errors, Errs, Err,
//	                                     errors or errs)
//
// A message expression counts when it holds a string literal with a letter,
// outside i18n.M, P, AM and AP calls. The kind argument and the field ID never
// count.
func ScanGoLiterals(root string) ([]Literal, error) {
	var files []string
	for _, d := range GoLiteralDirs {
		dir := filepath.Join(root, filepath.FromSlash(d))
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				if p != dir && (e.Name() == "testdata" || strings.HasPrefix(e.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	srv, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(ServerAdminGlob)))
	if err != nil {
		return nil, err
	}
	for _, p := range srv {
		if !strings.HasSuffix(p, "_test.go") {
			files = append(files, p)
		}
	}
	var out []Literal
	fset := token.NewFileSet()
	for _, p := range files {
		src, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil, err
		}
		l, err := ScanGoFile(fset, filepath.ToSlash(rel), src)
		if err != nil {
			return nil, err
		}
		out = append(out, l...)
	}
	sortLiterals(out)
	return out, nil
}

// ScanGoFile parses one file (syntax only) and returns its message literals;
// name is used in positions.
func ScanGoFile(fset *token.FileSet, name string, src []byte) ([]Literal, error) {
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	local := "i18n"
	for _, imp := range file.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == i18nPath && imp.Name != nil {
			local = imp.Name.Name
		}
	}
	var out []Literal
	add := func(kind string, e ast.Expr) {
		if text, pos, ok := literalIn(e, local); ok {
			out = append(out, Literal{File: name, Line: fset.Position(pos).Line, Kind: kind, Text: shorten(text)})
		}
	}
	inUI := file.Name.Name == "ui"
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			switch {
			case sel.Sel.Name == "SetFlash" && len(n.Args) >= 4:
				add("go:flash", n.Args[3])
			case sel.Sel.Name == "setFlashAt" && len(n.Args) >= 5:
				add("go:flash", n.Args[4])
			case sel.Sel.Name == "Error" && len(n.Args) >= 2 && isIdent(sel.X, "http"):
				add("go:http.Error", n.Args[1])
			}
		case *ast.CompositeLit:
			if isFieldError(n.Type, inUI) {
				for i, el := range n.Elts {
					field, val := "", el
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if k, ok := kv.Key.(*ast.Ident); ok {
							field, val = k.Name, kv.Value
						}
					} else if i == 1 {
						field = "Label"
					} else if i == 2 {
						field = "Message"
					}
					if field == "Label" || field == "Message" {
						add("go:field."+field, val)
					}
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.ASSIGN || len(n.Lhs) != 1 || len(n.Rhs) != 1 {
				break
			}
			if ix, ok := n.Lhs[0].(*ast.IndexExpr); ok && errMapName(ix.X) {
				add("go:errors", n.Rhs[0])
			}
		}
		return true
	})
	sortLiterals(out)
	return out, nil
}

// errMapNames are the map names whose assigned values are field messages.
var errMapNames = []string{"Errors", "Errs", "Err", "errors", "errs"}

func errMapName(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return slices.Contains(errMapNames, x.Name)
	case *ast.SelectorExpr:
		return slices.Contains(errMapNames, x.Sel.Name)
	}
	return false
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isFieldError(t ast.Expr, inUI bool) bool {
	switch t := t.(type) {
	case *ast.SelectorExpr:
		return t.Sel.Name == "FieldError" && isIdent(t.X, "ui")
	case *ast.Ident:
		return inUI && t.Name == "FieldError"
	}
	return false
}

// literalIn returns the first string literal with a letter in e, not looking
// into i18n.M, P, AM and AP calls (local is the file's name for the i18n import).
func literalIn(e ast.Expr, local string) (string, token.Pos, bool) {
	var text string
	var pos token.Pos
	found := false
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.IndexExpr:
			// A map key is never the message.
			ast.Inspect(n.X, visit)
			return false
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && isIdent(sel.X, local) && isDeclFunc(sel.Sel.Name) {
				return false
			}
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				if s, err := strconv.Unquote(n.Value); err == nil && hasLetter(s) {
					text, pos, found = s, n.Pos(), true
				}
			}
		}
		return true
	}
	ast.Inspect(e, visit)
	return text, pos, found
}
