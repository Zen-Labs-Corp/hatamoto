package designcheck

// The admin literal ratchet (#792): user-facing admin text that bypasses the
// catalog (i18nscan.ScanLiterals) is counted per directory against
// testdata/i18n-literals.json. A total may only shrink, and a file without an
// entry may hold none.

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18nscan"
	"hatamoto.dev/core/internal/jsonx"
)

const literalBaselinePath = "../../../testdata/i18n-literals.json"
const ratchetUpdate = "go test ./internal/admin/designcheck -run TestAdminLiteralRatchet -update"

// maxListedLiterals caps the literals printed for one file with no allowance.
const maxListedLiterals = 20

const ratchetAdvice = "Declare the text with i18n.AM/AP; if it cannot use the catalog yet, " +
	"raise the entry in testdata/i18n-literals.json by hand and give the reason in the PR."

type literalBaseline struct {
	About string                `json:"about"`
	Dirs  map[string]literalDir `json:"dirs"`
}

type literalDir struct {
	Total int            `json:"total"`
	Files map[string]int `json:"files"` // base name -> count
}

// ratchetReport holds sorted, printable lines. NewFiles and Grown cannot be
// fixed by -update; Stale can.
type ratchetReport struct{ NewFiles, Grown, Stale []string }

func (r ratchetReport) empty() bool {
	return len(r.NewFiles)+len(r.Grown)+len(r.Stale) == 0
}

// countLiterals groups literals by directory and base name.
func countLiterals(lits []i18nscan.Literal) map[string]map[string]int {
	m := map[string]map[string]int{}
	for _, l := range lits {
		d := l.Dir()
		if m[d] == nil {
			m[d] = map[string]int{}
		}
		m[d][path.Base(l.File)]++
	}
	return m
}

func buildBaseline(lits []i18nscan.Literal) literalBaseline {
	b := literalBaseline{
		About: "Admin user-facing text outside the i18n catalog, counted per directory (#792). " +
			"Totals may only shrink. Regenerate after removing literals with: " + ratchetUpdate,
		Dirs: map[string]literalDir{},
	}
	for d, files := range countLiterals(lits) {
		ld := literalDir{Files: files}
		for _, n := range files {
			ld.Total += n
		}
		b.Dirs[d] = ld
	}
	return b
}

func compareLiterals(base literalBaseline, lits []i18nscan.Literal) ratchetReport {
	var rep ratchetReport
	actual := countLiterals(lits)
	for _, dir := range slices.Sorted(maps.Keys(actual)) {
		bd := base.Dirs[dir]
		known := 0 // literals in files that have an entry
		for _, name := range slices.Sorted(maps.Keys(actual[dir])) {
			n := actual[dir][name]
			if _, ok := bd.Files[name]; !ok {
				rep.NewFiles = append(rep.NewFiles, newFileMessage(dir, name, n, lits))
				continue
			}
			known += n
		}
		if _, ok := base.Dirs[dir]; ok && known > bd.Total {
			var over []string
			for _, name := range slices.Sorted(maps.Keys(bd.Files)) {
				if actual[dir][name] > bd.Files[name] {
					over = append(over, fmt.Sprintf("%s %d>%d", name, actual[dir][name], bd.Files[name]))
				}
			}
			rep.Grown = append(rep.Grown, fmt.Sprintf("%s: %d literals, baseline %d (%s). %s",
				dir, known, bd.Total, strings.Join(over, ", "), ratchetAdvice))
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(base.Dirs)) {
		bd := base.Dirs[dir]
		sum, shrunk := 0, false
		for name, n := range bd.Files {
			sum += n
			shrunk = shrunk || actual[dir][name] < n
		}
		known := 0
		for name := range bd.Files {
			known += actual[dir][name]
		}
		if bd.Total != sum || bd.Total > known || shrunk {
			rep.Stale = append(rep.Stale, fmt.Sprintf("%s: baseline %d (files %d), now %d: shrink the baseline: %s",
				dir, bd.Total, sum, known, ratchetUpdate))
		}
	}
	return rep
}

func newFileMessage(dir, name string, n int, lits []i18nscan.Literal) string {
	file := path.Join(dir, name)
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d admin literal(s) in a file with no allowance. %s", file, n, ratchetAdvice)
	listed := 0
	for _, l := range lits {
		if l.File != file {
			continue
		}
		if listed++; listed > maxListedLiterals {
			b.WriteString("\n  ...")
			break
		}
		fmt.Fprintf(&b, "\n  %s:%d %s %q", l.File, l.Line, l.Kind, l.Text)
	}
	return b.String()
}

// loadLiteralBaseline reads the baseline; a missing file reports false.
func loadLiteralBaseline(p string) (literalBaseline, bool, error) {
	var b literalBaseline
	raw, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return b, false, nil
	}
	if err != nil {
		return b, false, err
	}
	if err := jsonx.Unmarshal(raw, &b, jsonx.Stored); err != nil {
		return b, false, fmt.Errorf("%s: %w", p, err)
	}
	return b, true, nil
}

func saveLiteralBaseline(p string, b literalBaseline) error {
	raw, err := jsonx.Indent(b)
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(raw, '\n'), 0o644)
}

func lit(file string, line int) i18nscan.Literal {
	return i18nscan.Literal{File: file, Line: line, Kind: "text", Text: "Hello"}
}

// fixture lits: dir d holds a.html x3 and b.html x2.
func fixtureLits() []i18nscan.Literal {
	var l []i18nscan.Literal
	for i := 1; i <= 3; i++ {
		l = append(l, lit("d/a.html", i))
	}
	for i := 1; i <= 2; i++ {
		l = append(l, lit("d/b.html", i))
	}
	return l
}

func fixtureBase() literalBaseline {
	return literalBaseline{Dirs: map[string]literalDir{"d": {Total: 5, Files: map[string]int{"a.html": 3, "b.html": 2}}}}
}

func TestLiteralRatchetEqual(t *testing.T) {
	if r := compareLiterals(fixtureBase(), fixtureLits()); !r.empty() {
		t.Fatalf("report = %+v", r)
	}
	if r := compareLiterals(buildBaseline(fixtureLits()), fixtureLits()); !r.empty() {
		t.Fatalf("built baseline report = %+v", r)
	}
}

func TestLiteralRatchetNewFile(t *testing.T) {
	lits := append(fixtureLits(), lit("d/c.html", 1))
	r := compareLiterals(fixtureBase(), lits)
	if len(r.NewFiles) != 1 || !strings.HasPrefix(r.NewFiles[0], "d/c.html: 1 admin literal(s)") || !strings.Contains(r.NewFiles[0], "d/c.html:1 text") {
		t.Fatalf("NewFiles = %q", r.NewFiles)
	}
	if len(r.Grown)+len(r.Stale) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

func TestLiteralRatchetNewDir(t *testing.T) {
	lits := append(fixtureLits(), lit("e/x.html", 1))
	r := compareLiterals(fixtureBase(), lits)
	if len(r.NewFiles) != 1 || !strings.HasPrefix(r.NewFiles[0], "e/x.html:") || len(r.Grown)+len(r.Stale) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

func TestLiteralRatchetGrown(t *testing.T) {
	lits := append(fixtureLits(), lit("d/a.html", 9))
	r := compareLiterals(fixtureBase(), lits)
	if len(r.Grown) != 1 || !strings.Contains(r.Grown[0], "d: 6 literals, baseline 5") || !strings.Contains(r.Grown[0], "a.html 4>3") {
		t.Fatalf("Grown = %q", r.Grown)
	}
	if len(r.NewFiles)+len(r.Stale) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

func TestLiteralRatchetStale(t *testing.T) {
	t.Run("total above real", func(t *testing.T) {
		b := fixtureBase()
		b.Dirs["d"] = literalDir{Total: 9, Files: map[string]int{"a.html": 3, "b.html": 2}}
		r := compareLiterals(b, fixtureLits())
		if len(r.Stale) != 1 || len(r.NewFiles)+len(r.Grown) != 0 {
			t.Fatalf("report = %+v", r)
		}
	})
	t.Run("file with none left", func(t *testing.T) {
		r := compareLiterals(fixtureBase(), fixtureLits()[:3])
		if len(r.Stale) != 1 || len(r.NewFiles)+len(r.Grown) != 0 {
			t.Fatalf("report = %+v", r)
		}
	})
	t.Run("dir gone", func(t *testing.T) {
		r := compareLiterals(fixtureBase(), nil)
		if len(r.Stale) != 1 || !strings.Contains(r.Stale[0], ratchetUpdate) {
			t.Fatalf("report = %+v", r)
		}
	})
	t.Run("total differs from files", func(t *testing.T) {
		b := fixtureBase()
		b.Dirs["d"] = literalDir{Total: 6, Files: map[string]int{"a.html": 3, "b.html": 2}}
		r := compareLiterals(b, fixtureLits())
		if len(r.Stale) != 1 || len(r.NewFiles)+len(r.Grown) != 0 {
			t.Fatalf("report = %+v", r)
		}
	})
	t.Run("moved between files", func(t *testing.T) {
		var lits []i18nscan.Literal
		for i := 1; i <= 2; i++ {
			lits = append(lits, lit("d/a.html", i))
		}
		for i := 1; i <= 3; i++ {
			lits = append(lits, lit("d/b.html", i))
		}
		r := compareLiterals(fixtureBase(), lits)
		if len(r.Stale) != 1 || len(r.NewFiles)+len(r.Grown) != 0 {
			t.Fatalf("report = %+v", r)
		}
	})
}

func TestLiteralBaselineRoundTrip(t *testing.T) {
	b := buildBaseline(fixtureLits())
	dir := t.TempDir()
	var first []byte
	for i := 0; i < 2; i++ {
		p := filepath.Join(dir, fmt.Sprintf("b%d.json", i))
		if err := saveLiteralBaseline(p, b); err != nil {
			t.Fatal(err)
		}
		got, ok, err := loadLiteralBaseline(p)
		if err != nil || !ok {
			t.Fatalf("load: ok=%v err=%v", ok, err)
		}
		if err := saveLiteralBaseline(p, got); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = raw
		} else if !bytes.Equal(first, raw) {
			t.Fatalf("output not deterministic:\n%s\n%s", first, raw)
		}
		if !bytes.HasSuffix(raw, []byte("\n")) {
			t.Error("no trailing newline")
		}
	}
	if _, ok, err := loadLiteralBaseline(filepath.Join(dir, "missing.json")); ok || err != nil {
		t.Fatalf("missing file: ok=%v err=%v", ok, err)
	}
}

func TestLiteralRatchetScannedTree(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "web", "admin", "pages", "a")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.html"), []byte("<p>Hello</p>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lits, err := i18nscan.ScanLiterals(root)
	if err != nil {
		t.Fatal(err)
	}
	base := literalBaseline{Dirs: map[string]literalDir{"web/admin/pages/a": {Files: map[string]int{}}}}
	r := compareLiterals(base, lits)
	if len(r.NewFiles) != 1 || !strings.Contains(r.NewFiles[0], "web/admin/pages/a/x.html") {
		t.Fatalf("report = %+v (lits %v)", r, lits)
	}
}
