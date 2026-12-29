package i18nscan

import (
	"go/token"
	"reflect"
	"strings"
	"testing"
)

func goLits(t *testing.T, pkg, body string) []Literal {
	t.Helper()
	src := "package " + pkg + "\n\nimport (\n\t\"net/http\"\n\n\t\"hatamoto.dev/core/internal/i18n\"\n)\n\nvar _ = http.StatusOK\nvar _ = i18n.M\n\nfunc f() {\n" + body + "\n}\n"
	l, err := ScanGoFile(token.NewFileSet(), "internal/admin/x.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestGoLitFlash(t *testing.T) {
	for body, want := range map[string]int{
		`a.SetFlash(w, r, "ok", "Saved.")`:                                1,
		`a.SetFlash(w, r, "ok", msg)`:                                     0,
		`a.SetFlash(w, r, "ok", fmt.Sprintf("Saved %s.", x))`:             1,
		`a.SetFlash(w, r, "ok", i18n.AM("admin.t.saved", "Saved."))`:      0,
		`a.setFlashAt(w, r, "/p", "ok", "Saved.")`:                        1,
		`a.setFlashAt(w, r, "/p", "ok", msg)`:                             0,
		`http.Error(w, "internal error", 500)`:                            1,
		`http.Error(w, err.Error(), 500)`:                                 0,
		`f.Errors["phrase"] = "Enter the phrase"`:                         1,
		`f.Errors["phrase"] = msg`:                                        0,
		`ui.FieldError{ID: "x", Label: "Name", Message: "Enter a name."}`: 2,
		`ui.FieldError{"x", "Name", m}`:                                   1,
		`ui.FieldError{ID: "x", Label: i18n.AM("admin.t.n", "Name")}`:     0,
		`_ = other.FieldError{Label: "Name"}`:                             0,
		`a.SetFlash(w, r, "ok", "42")`:                                    0,
	} {
		if got := goLits(t, "admin", body); len(got) != want {
			t.Errorf("%s: %d literals, want %d (%+v)", body, len(got), want, got)
		}
	}
}

func TestGoLitKindsAndLines(t *testing.T) {
	got := goLits(t, "admin", "\n\ta.SetFlash(w, r, \"ok\", \"Saved.\")\n\thttp.Error(w, \"Nope\", 500)")
	want := []Literal{
		{File: "internal/admin/x.go", Line: 14, Kind: "go:flash", Text: "Saved."},
		{File: "internal/admin/x.go", Line: 15, Kind: "go:http.Error", Text: "Nope"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestGoLitBareFieldErrorInUI(t *testing.T) {
	if n := len(goLits(t, "ui", `_ = FieldError{Label: "Name"}`)); n != 1 {
		t.Errorf("bare FieldError in package ui: %d", n)
	}
	if n := len(goLits(t, "admin", `_ = FieldError{Label: "Name"}`)); n != 0 {
		t.Errorf("bare FieldError outside package ui: %d", n)
	}
}

func TestScanGoLiteralsTree(t *testing.T) {
	const body = "package x\n\nfunc f() { a.SetFlash(w, r, \"ok\", \"Saved.\") }\n"
	root := t.TempDir()
	write(t, root, "internal/admin/a.go", body)
	write(t, root, "internal/admin/sub/b.go", body)
	write(t, root, "internal/admin/a_test.go", body)
	write(t, root, "internal/admin/testdata/c.go", body)
	write(t, root, "internal/server/admin_x.go", body)
	write(t, root, "internal/server/other.go", body)
	l, err := ScanGoLiterals(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"internal/admin": 1, "internal/admin/sub": 1, "internal/server": 1}
	if got := CountByDir(l); !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %v", got)
	}
	if l, err := ScanGoLiterals(t.TempDir()); l != nil || err != nil {
		t.Fatalf("missing dirs: %v %v", l, err)
	}
}

func TestGoLitErrorMaps(t *testing.T) {
	for body, want := range map[string]int{
		`errs["name"] = "Enter a title."`:            1,
		`f.Errs[k] = "Enter a whole number"`:         1,
		`it.Err["label"] = "Enter a label"`:          1,
		`errs[path] = append(errs[path], f.Message)`: 0,
		`cache[k] = "Some text"`:                     0,
	} {
		l := goLits(t, "admin", body)
		if len(l) != want {
			t.Errorf("%s: %d literals, want %d (%+v)", body, len(l), want, l)
		}
		for _, x := range l {
			if x.Kind != "go:errors" {
				t.Errorf("%s: kind %q", body, x.Kind)
			}
		}
	}
}

func TestGoLitSkipsMapKey(t *testing.T) {
	l := goLits(t, "admin", `f.Errors["phrase"] = orDefault(f.Errors["phrase"], "Enter a phrase")`)
	if len(l) != 1 || l[0].Text != "Enter a phrase" {
		t.Fatalf("literals = %+v", l)
	}
	l = goLits(t, "admin", `errs["providers"] = append(errs["providers"], fmt.Sprintf("Keep at most %d providers.", n))`)
	if len(l) != 1 || !strings.HasPrefix(l[0].Text, "Keep at most") {
		t.Fatalf("literals = %+v", l)
	}
}
