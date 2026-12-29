package i18nscan

import (
	"strings"
	"testing"
)

func scanJS(t *testing.T, src string) ([]Literal, []Decl) {
	t.Helper()
	l, d, err := ScanScript("web/admin/js/x.js", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return l, d
}

func TestScanScriptDecls(t *testing.T) {
	l, d := scanJS(t, `showToast({ message: tx(el, "admin.js.a", "Copied.") });
const s = tx(document.querySelector(".x"), "admin.js.b", "Choose {name}", { name });
const m = tx(el, "admin.js.c", "Press \u2318C to copy.");`)
	if len(l) != 0 {
		t.Fatalf("literals = %+v", l)
	}
	if len(d) != 3 || d[0].ID != "admin.js.a" || d[0].Text != "Copied." || d[0].Pos != "web/admin/js/x.js:1" || d[0].Scope != "admin" {
		t.Fatalf("decls = %+v", d)
	}
	if d[1].Text != "Choose {name}" || d[1].Pos != "web/admin/js/x.js:2" {
		t.Fatalf("decl 1 = %+v", d[1])
	}
	if d[2].Text != "Press \u2318C to copy." {
		t.Fatalf("decl 2 = %q", d[2].Text)
	}
}

func TestScanScriptRejectsOtherShapes(t *testing.T) {
	_, _, err := ScanScript("web/admin/js/x.js", []byte("\n\nconst a = tx(el, id, \"X\");"))
	if err == nil || !strings.Contains(err.Error(), "web/admin/js/x.js:3") {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := ScanScript("web/admin/js/x.js", []byte("export function tx(el, id, en, args) {")); err != nil {
		t.Fatalf("definition: %v", err)
	}
}

func TestScanScriptIgnoresComments(t *testing.T) {
	l, d := scanJS(t, "// tx(el, \"admin.js.c\", \"Gone\")\n/* a\n b */\nel.textContent = \"Saved draft\";")
	if len(d) != 0 || len(l) != 1 || l[0].Line != 4 || l[0].Kind != "js" || l[0].Text != "Saved draft" {
		t.Fatalf("lits = %+v decls = %+v", l, d)
	}
}

func TestScanScriptLiterals(t *testing.T) {
	l, _ := scanJS(t, `if (x === "Escape") {}`)
	if len(l) != 0 {
		t.Fatalf("non-text literal counted: %+v", l)
	}
	l, _ = scanJS(t, "el.textContent = `${n} selected`;")
	if len(l) != 1 || l[0].Text != "{} selected" {
		t.Fatalf("template literal = %+v", l)
	}
}
