package designcheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// chromeConverted lists converted templates that hold no tr call (their words
// are built in Go). A row that converts such a page adds it here.
var chromeConverted = map[string]bool{
	"pages/comments/list.html": true,
	"pages/confirm.html":       true,
	"pages/schemas/list.html":  true,
	"pages/sections/list.html": true,
}

// chromeOwn are the chrome partials themselves: they pass the Table or the
// dict on to each other, so they are not checked.
var chromeOwn = map[string]bool{
	"partials/table.html":          true,
	"partials/filterbar.html":      true,
	"partials/pagination.html":     true,
	"partials/searchselect.html":   true,
	"partials/field.html":          true,
	"partials/datatable.html":      true,
	"partials/rowmenu.html":        true,
	"partials/formerrors.html":     true,
	"partials/confirmcard.html":    true,
	"partials/danger-confirm.html": true,
	"partials/dialog.html":         true,
	"partials/callout.html":        true,
	"partials/tabs.html":           true,
	"partials/sectionhead.html":    true,
}

var (
	chromeTrCall   = regexp.MustCompile(`[({]\s*tr(Text|Script)?\s`)
	chromeTmplCall = regexp.MustCompile(`\{\{template "hm/([a-z-]+)"([^}]*)\}\}`)
)

// checkChromeCalls returns "line N hm/x: reason" for each chrome call in src
// that does not hand over the view: a struct-fed partial needs its data wrapped
// in (localized ...), a dict partial that prints words needs "V".
func checkChromeCalls(src string) []string {
	var hits []string
	for _, m := range chromeTmplCall.FindAllStringSubmatchIndex(src, -1) {
		name, args := src[m[2]:m[3]], src[m[4]:m[5]]
		line := 1 + strings.Count(src[:m[0]], "\n")
		report := func(why string) {
			hits = append(hits, "line "+strconv.Itoa(line)+" hm/"+name+": "+why)
		}
		switch name {
		case "filterbar":
			a := strings.TrimSpace(args)
			if !strings.HasPrefix(a, "(localized ") && !(strings.HasPrefix(a, "(dict ") && strings.Contains(a, `"V" `)) {
				report(`wrap the data in (localized $ ...) or pass "V" $ in the dict`)
			}
		case "table", "filterchips", "pagination", "datatable", "danger-confirm":
			if !strings.HasPrefix(strings.TrimSpace(args), "(localized ") {
				report("wrap the data in (localized $ ...)")
			}
		case "field":
			if strings.Contains(args, `"Required"`) && !strings.Contains(args, `"V" `) {
				report(`pass "V" $ so the Required marker reads the language`)
			}
		case "formerrors", "confirmcard", "confirmcard-end":
			if !strings.Contains(args, `"V" `) {
				report(`pass "V" $`)
			}
		case "dialog-end":
			if !strings.Contains(args, `"CloseLabel"`) && !strings.Contains(args, `"V" `) {
				report(`pass "V" $ (the default Cancel text)`)
			}
		case "form-copy", "translations-dialogs", "form-menu", "comments-card", "form-term", "form-term-copy", "form-locale", "term-locales", "form-redirect", "form-redirect-import":
			if !strings.Contains(args, `"V" `) {
				report(`pass "V" $ (the dialog words)`)
			}
		case "dropzone", "mediatile", "mediabulk", "form-upload-media", "formseditorbar":
			if !strings.Contains(args, `"V" `) {
				report(`pass "V" $ (the partial's words)`)
			}
		case "callout", "callout-start":
			if strings.Contains(args, `"DismissKey"`) && !strings.Contains(args, `"V" `) {
				report(`pass "V" $ (the Dismiss button name)`)
			}
		}
	}
	return hits
}

func TestChromeCallsCarryLocalizer(t *testing.T) {
	err := filepath.WalkDir(webAdmin, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		rel, err := filepath.Rel(webAdmin, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, "layouts/") && !strings.HasPrefix(rel, "pages/") && !strings.HasPrefix(rel, "partials/") {
			return nil
		}
		if chromeOwn[rel] {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		if !chromeConverted[rel] && !chromeTrCall.MatchString(src) {
			return nil
		}
		for _, hit := range checkChromeCalls(src) {
			t.Errorf("%s: %s", rel, hit)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestChromeCallsCarryLocalizerSelf(t *testing.T) {
	cases := []struct {
		name, src string
		hits      int
	}{
		{"table bare", `{{template "hm/table" .Table}}`, 1},
		{"table localized", `{{template "hm/table" (localized $ .Table)}}`, 0},
		{"filterbar dict bare", `{{template "hm/filterbar" (dict "ID" "x")}}`, 1},
		{"filterbar dict V", `{{template "hm/filterbar" (dict "ID" "x" "V" $)}}`, 0},
		{"filterbar localized", `{{template "hm/filterbar" (localized $ .Table)}}`, 0},
		{"pagination bare", `{{template "hm/pagination" .Page}}`, 1},
		{"datatable localized", `{{template "hm/datatable" (localized $ .D)}}`, 0},
		{"field required no V", `{{template "hm/field" dict "ID" "a" "Required" true}}`, 1},
		{"field no required", `{{template "hm/field" dict "ID" "a"}}`, 0},
		{"field required V", `{{template "hm/field" dict "ID" "a" "Required" true "V" $}}`, 0},
		{"formerrors bare", `{{template "hm/formerrors" dict "Errors" .E}}`, 1},
		{"formerrors V", `{{template "hm/formerrors" dict "Errors" .E "V" $}}`, 0},
		{"confirmcard-end bare", `{{template "hm/confirmcard-end" dict "Back" .B}}`, 1},
		{"dialog-end CloseLabel", `{{template "hm/dialog-end" dict "CloseLabel" "Close"}}`, 0},
		{"dialog-end default", `{{template "hm/dialog-end" dict "Primary" "Save"}}`, 1},
		{"dialog-end V", `{{template "hm/dialog-end" dict "Primary" "Save" "V" $}}`, 0},
		{"callout DismissKey", `{{template "hm/callout-start" (dict "DismissKey" "k")}}`, 1},
		{"callout DismissKey V", `{{template "hm/callout-start" (dict "DismissKey" "k" "V" $)}}`, 0},
		{"callout plain", `{{template "hm/callout-start" (dict "Kind" "info")}}`, 0},
		{"danger-confirm bare", `{{template "hm/danger-confirm" .D}}`, 1},
		{"form-copy bare", `{{template "hm/form-copy" .}}`, 1},
		{"form-copy V", `{{template "hm/form-copy" (dict "V" $ "P" .)}}`, 0},
		{"form-menu bare", `{{template "hm/form-menu" .}}`, 1},
		{"form-menu V", `{{template "hm/form-menu" (dict "V" $ "P" .)}}`, 0},
		{"dropzone bare", `{{template "hm/dropzone" dict "ID" "x"}}`, 1},
		{"dropzone V", `{{template "hm/dropzone" dict "ID" "x" "V" $}}`, 0},
		{"mediatile bare", `{{template "hm/mediatile" dict "ID" .ID}}`, 1},
		{"mediatile V", `{{template "hm/mediatile" dict "ID" .ID "V" $}}`, 0},
		{"formseditorbar bare", `{{template "hm/formseditorbar" .}}`, 1},
		{"formseditorbar V", `{{template "hm/formseditorbar" (dict "Name" .Name "V" $)}}`, 0},
		{"mediabulk bare", `{{template "hm/mediabulk" dict "ID" "x"}}`, 1},
		{"form-upload-media V", `{{template "hm/form-upload-media" dict "V" $}}`, 0},
		{"translations-dialogs no V", `{{template "hm/translations-dialogs" (dict "CSRF" $.CSRF "P" .)}}`, 1},
		{"translations-dialogs V", `{{template "hm/translations-dialogs" (dict "V" $ "CSRF" $.CSRF "P" .)}}`, 0},
	}
	for _, c := range cases {
		if got := checkChromeCalls(c.src); len(got) != c.hits {
			t.Errorf("%s: hits %q, want %d", c.name, got, c.hits)
		}
	}
	if got := checkChromeCalls("x\n{{template \"hm/table\" .T}}"); len(got) != 1 || !strings.HasPrefix(got[0], "line 2 ") {
		t.Errorf("line number: %q", got)
	}
}
