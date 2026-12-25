package app

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseRenderArgs(t *testing.T) {
	cases := []struct {
		args    []string
		want    renderArgs
		wantErr bool
	}{
		{[]string{"--as-of", "2026-01-02", "/a", "/b"}, renderArgs{AsOf: "2026-01-02", Paths: []string{"/a", "/b"}}, false},
		{[]string{"--as-of", "2026-01-02", "--all"}, renderArgs{AsOf: "2026-01-02", All: true}, false},
		{[]string{"--as-of", "2026-01-02", "--all", "--out", "d"}, renderArgs{AsOf: "2026-01-02", All: true, Out: "d"}, false},
		{[]string{"/a", "--out", "x", "--as-of", "T", "/b"}, renderArgs{AsOf: "T", Out: "x", Paths: []string{"/a", "/b"}}, false},
		{[]string{"--as-of", "T", "--all", "/a"}, renderArgs{}, true},
		{[]string{"--as-of", "T"}, renderArgs{}, true},
		{[]string{"--all", "/a"}, renderArgs{}, true},
		{[]string{"--all"}, renderArgs{}, true},
		{[]string{"--as-of", "T", "../x"}, renderArgs{}, true},
		{[]string{"--as-of", "T", "/a/../x"}, renderArgs{}, true},
		{[]string{"--as-of", "T", "/a?x=1"}, renderArgs{}, true},
		{[]string{"--as-of", "T", "a"}, renderArgs{}, true},
		{[]string{"--as-of", "T", "--bogus", "/a"}, renderArgs{}, true},
	}
	for _, c := range cases {
		got, err := parseRenderArgs(c.args)
		if (err != nil) != c.wantErr {
			t.Errorf("%v: err = %v, wantErr %v", c.args, err, c.wantErr)
			continue
		}
		if err == nil && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %+v, want %+v", c.args, got, c.want)
		}
	}
}

func TestParseArgsRender(t *testing.T) {
	if cmd, err := parseArgs([]string{"render", "--as-of", "2026-01-02", "/a"}); err != nil || cmd != cmdRender {
		t.Errorf("render with a path = %v, %v", cmd, err)
	}
	if cmd, err := parseArgs([]string{"render", "--as-of", "2026-01-02", "--all"}); err != nil || cmd != cmdRender {
		t.Errorf("render --all = %v, %v", cmd, err)
	}
	if cmd, err := parseArgs([]string{"render"}); err == nil || cmd != cmdHelp {
		t.Errorf("bare render = %v, %v", cmd, err)
	}
}

func TestRenderInHelp(t *testing.T) {
	if !strings.Contains(usage, "render --as-of") {
		t.Error("usage does not list render")
	}
}
