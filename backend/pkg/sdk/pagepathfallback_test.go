package sdk

import (
	"strings"
	"testing"
)

func fallbackManifest(sdk string, fallback bool, prefixes ...string) Manifest {
	return Manifest{
		Name: "pager", Version: "0.1.0", SDK: sdk,
		PagePathPrefixes: prefixes, PagePathFallback: fallback,
		RenderPage: &PageOptions{},
	}
}

func TestPagePathFallbackValidate(t *testing.T) {
	cases := []struct {
		name string
		m    Manifest
		want string // substring of the error, "" for valid
	}{
		{"off without prefixes", fallbackManifest("^0.32", false), ""},
		{"on without prefixes", fallbackManifest("^0.32", true), "page_path_prefixes"},
		{"on, range admits 0.31", fallbackManifest("^0.31", true, "/item/"), `declare "sdk": "^0.32"`},
		{"on, open range", fallbackManifest(">=0.27", true, "/item/"), `declare "sdk": "^0.32"`},
		{"on, ^0.32", fallbackManifest("^0.32", true, "/item/"), ""},
		{"on, root prefix", fallbackManifest("^0.32", true, "/"), "page_path_prefixes"},
	}
	for _, c := range cases {
		err := c.m.Validate()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: Validate = %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: Validate = %v, want it to contain %q", c.name, err, c.want)
		}
	}
	if err := fallbackManifest("^0.32", true).Validate(); err == nil || !strings.Contains(err.Error(), "page_path_fallback") {
		t.Errorf("error does not name the field: %v", err)
	}
}
