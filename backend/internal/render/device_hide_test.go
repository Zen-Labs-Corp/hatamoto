package render

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"
)

const (
	desktopOnlyBody = `<div class="hm-hide-desktop"><p>mobile only</p></div>`
	bothBody        = desktopOnlyBody + `<div class="hm-hide-mobile"><p>desktop only</p></div>`
)

func renderDeviceBody(t *testing.T, layers []fs.FS, body string, mut func(*PageView)) string {
	t.Helper()
	e, err := New(Options{Layers: layers})
	if err != nil {
		t.Fatal(err)
	}
	v := minimalView()
	v.Sections = []Section{{ID: "h", Type: "html", Content: map[string]any{"body": body}}}
	if mut != nil {
		mut(v)
	}
	var buf bytes.Buffer
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func headOf(t *testing.T, page string) string {
	t.Helper()
	i := strings.LastIndex(page, "</head>")
	if i < 0 {
		t.Fatalf("no </head>:\n%.300s", page)
	}
	return page[:i]
}

func TestDeviceHideStyleInHead(t *testing.T) {
	themes := map[string][]fs.FS{
		"default":        nil,
		"no-plugin-head": {os.DirFS("testdata/themes/no-plugin-head")},
	}
	for name, layers := range themes {
		t.Run(name, func(t *testing.T) {
			page := renderDeviceBody(t, layers, bothBody, nil)
			want := "<style>" + hideDesktopRule + hideMobileRule + "</style>"
			if !strings.Contains(headOf(t, page), want) {
				t.Errorf("head lacks %q", want)
			}
			if n := strings.Count(page, "<style>@media not all and (max-width:640px)"); n != 1 {
				t.Errorf("style appears %d times", n)
			}
			if is := inlineScriptIssues(page); len(is) != 0 {
				t.Errorf("inline script issues: %v", is)
			}

			page = renderDeviceBody(t, layers, desktopOnlyBody, nil)
			head := headOf(t, page)
			if !strings.Contains(head, hideDesktopRule) || strings.Contains(head, hideMobileRule) {
				t.Errorf("desktop-only page head has the wrong rules")
			}
			page = renderDeviceBody(t, layers, `<div class="hm-hide-mobile"><p>x</p></div>`, nil)
			head = headOf(t, page)
			if strings.Contains(head, hideDesktopRule) || !strings.Contains(head, hideMobileRule) {
				t.Errorf("mobile-only page head has the wrong rules")
			}
		})
	}
}

func TestDeviceHideRulesLeaveNoGap(t *testing.T) {
	// Fractional widths between 640 and 641px must hide exactly one twin.
	if !strings.Contains(hideDesktopRule, "@media not all and "+strings.TrimPrefix(hideMobileRule[:strings.Index(hideMobileRule, "{")], "@media ")) {
		t.Errorf("desktop rule %q is not the complement of %q", hideDesktopRule, hideMobileRule)
	}
}

func TestDeviceHideAbsentWithoutClassOrInEditor(t *testing.T) {
	plain := renderDeviceBody(t, nil, `<p>hello</p>`, nil)
	if strings.Contains(plain, "hm-hide") {
		t.Error("page without the classes got the style")
	}
	for name, mut := range map[string]func(*PageView){
		"canvas":  func(v *PageView) { v.Canvas = true },
		"preview": func(v *PageView) { v.Preview = true },
	} {
		page := renderDeviceBody(t, nil, bothBody, mut)
		if strings.Contains(headOf(t, page), "@media not all and (max-width:640px)") {
			t.Errorf("%s render got the hide style", name)
		}
	}
}

func TestDeviceHideHeadMissIsAllocFree(t *testing.T) {
	page := []byte(strings.Repeat("<p>plain</p>", 50))
	if n := testing.AllocsPerRun(20, func() { _ = deviceHideHead(page) }); n != 0 {
		t.Errorf("miss allocates %v", n)
	}
}
