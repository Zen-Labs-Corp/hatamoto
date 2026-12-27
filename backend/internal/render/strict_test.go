package render

import (
	"io/fs"
	"os"
	"slices"
	"testing"
)

func TestNewStrictRefusesSmokeFailure(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "partials/footer.html", `{{define "footer"}}{{len 3}}{{end}}`)
	o := Options{ThemeName: "strict-smoke", Layers: []fs.FS{os.DirFS(dir)}, Strict: true}

	if e, err := New(o); err == nil || e != nil {
		t.Fatalf("strict New = %v, %v; want nil engine and an error", e, err)
	}
	if slices.Contains(BootFaults(), "theme-fallback:strict-smoke") {
		t.Errorf("strict failure recorded a theme-fallback boot fault: %v", BootFaults())
	}

	o.Strict = false
	if e, err := New(o); err != nil || e == nil {
		t.Fatalf("lenient New = %v, %v; want the default-theme fallback", e, err)
	}
}

func TestNewStrictRefusesParseError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "partials/footer.html", `{{define "footer"}}{{.X{{end}}`)
	e, err := New(Options{ThemeName: "strict-parse", Layers: []fs.FS{os.DirFS(dir)}, Strict: true})
	if err == nil || e != nil {
		t.Fatalf("strict New = %v, %v; want nil engine and an error", e, err)
	}
}
