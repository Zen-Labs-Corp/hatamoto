package entity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkLongformFixture(t *testing.T, name string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "longform", name+".html"))
	if err != nil {
		t.Fatal(err)
	}
	in := string(raw)
	once := SanitizeRichText(in)
	if once != in {
		t.Errorf("sanitiser changed the block\n in: %s\nout: %s", in, once)
	}
	if twice := SanitizeRichText(once); twice != once {
		t.Errorf("not idempotent\n once: %s\ntwice: %s", once, twice)
	}
}

func TestSanitizeFootnotes(t *testing.T) { checkLongformFixture(t, "footnotes") }
func TestSanitizePullQuote(t *testing.T) { checkLongformFixture(t, "pullquote") }
func TestSanitizeGallery(t *testing.T)   { checkLongformFixture(t, "gallery") }
func TestSanitizeAudio(t *testing.T)     { checkLongformFixture(t, "audio") }
func TestSanitizeFileBlock(t *testing.T) { checkLongformFixture(t, "file") }

func TestSanitizeLongform_Strips(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		gone []string
		kept []string
	}{
		"li id":           {`<ul><li id="main">x</li></ul>`, []string{`id=`}, []string{`<li>x</li>`}},
		"p id":            {`<p id="fn-1">x</p>`, []string{`id=`}, []string{`<p>x</p>`}},
		"id with a space": {`<h2 id="a b">x</h2>`, []string{`id=`}, []string{`<h2>x</h2>`}},
		"heading anchor":  {`<h2 id="Wax_the_foot" onclick="x()">x</h2>`, []string{`onclick`}, []string{`<h2 id="Wax_the_foot">x</h2>`}},
		"long fn id":      {`<p><a href="#a" id="fn-12345">x</a></p>`, []string{`id=`}, nil},
		"audio src":       {`<audio controls src="javascript:alert(1)" onerror="x"></audio>`, []string{`src=`, `javascript`, `onerror`}, []string{`<audio`}},
		"script":          {`<p>a</p><script>alert(1)</script>`, []string{`script`, `alert`}, []string{`<p>a</p>`}},
		"audio autoplay":  {`<audio controls autoplay src="/media/a.mp3"></audio>`, []string{`autoplay`}, []string{`src="/media/a.mp3"`}},
	} {
		out := SanitizeRichText(tc.in)
		for _, g := range tc.gone {
			if strings.Contains(out, g) {
				t.Errorf("%s: %q survived in %s", name, g, out)
			}
		}
		for _, k := range tc.kept {
			if !strings.Contains(out, k) {
				t.Errorf("%s: %q missing in %s", name, k, out)
			}
		}
	}
}
