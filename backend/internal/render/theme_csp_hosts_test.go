package render

import (
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"
)

func TestThemeCSPHosts(t *testing.T) {
	for name, tc := range map[string]struct {
		manifest    string
		style, font []string
		strict      bool
	}{
		"both": {
			`{"name":"a","csp":{"fontHosts":["fonts.gstatic.com"],"styleHosts":["https://Fonts.Googleapis.com"]}}`,
			[]string{"https://fonts.googleapis.com"}, []string{"https://fonts.gstatic.com"}, false,
		},
		"bad entries dropped": {
			`{"name":"a","csp":{"fontHosts":[1,"fonts.gstatic.com","*.example.com"]}}`,
			nil, []string{"https://fonts.gstatic.com"}, false,
		},
		"not a list":  {`{"name":"a","csp":{"fontHosts":"x"}}`, nil, nil, false},
		"absent":      {`{"name":"a"}`, nil, nil, false},
		"null":        {`{"name":"a","csp":{"fontHosts":null,"styleHosts":null}}`, nil, nil, false},
		"empty":       {`{"name":"a","csp":{}}`, nil, nil, false},
		"with strict": {`{"name":"a","csp":{"strictScripts":true,"styleHosts":["example.com"]}}`, []string{"https://example.com"}, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			e, err := New(Options{Layers: []fs.FS{fstest.MapFS{"theme.json": {Data: []byte(tc.manifest)}}}})
			if err != nil {
				t.Fatal(err)
			}
			style, font := e.ThemeCSPHosts()
			if !slices.Equal(style, tc.style) || !slices.Equal(font, tc.font) {
				t.Errorf("style=%v font=%v, want %v %v", style, font, tc.style, tc.font)
			}
			if e.StrictScripts() != tc.strict {
				t.Errorf("StrictScripts=%v want %v", e.StrictScripts(), tc.strict)
			}
		})
	}
	def, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if style, font := def.ThemeCSPHosts(); style != nil || font != nil {
		t.Errorf("default theme hosts = %v %v, want none", style, font)
	}
}
