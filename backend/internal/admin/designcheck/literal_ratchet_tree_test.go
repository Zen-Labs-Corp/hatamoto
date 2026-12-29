package designcheck

import (
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18nscan"
)

// TestAdminLiteralRatchet holds the admin tree to testdata/i18n-literals.json.
// -update only lowers the baseline (or writes it when the file is missing).
func TestAdminLiteralRatchet(t *testing.T) {
	lits, err := i18nscan.ScanLiterals(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	base, ok, err := loadLiteralBaseline(literalBaselinePath)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		if !*update {
			t.Fatalf("%s missing; run %s", literalBaselinePath, ratchetUpdate)
		}
		if err := saveLiteralBaseline(literalBaselinePath, buildBaseline(lits)); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", literalBaselinePath)
		return
	}
	rep := compareLiterals(base, lits)
	if *update {
		if grow := append(append([]string{}, rep.NewFiles...), rep.Grown...); len(grow) > 0 {
			t.Fatalf("-update only lowers the baseline:\n%s", strings.Join(grow, "\n"))
		}
		if len(rep.Stale) > 0 {
			if err := saveLiteralBaseline(literalBaselinePath, buildBaseline(lits)); err != nil {
				t.Fatal(err)
			}
			t.Logf("updated %s", literalBaselinePath)
		}
		return
	}
	for _, group := range [][]string{rep.NewFiles, rep.Grown, rep.Stale} {
		for _, l := range group {
			t.Error(l)
		}
	}
}
