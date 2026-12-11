package pluginhost

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

func TestPageFallbackOwnRefusal(t *testing.T) {
	own := sdk.Manifest{Name: "one", PagePathFallback: true, PagePathPrefixes: []string{"/item/"}}
	cases := []struct {
		name   string
		m      sdk.Manifest
		others map[string]string
		want   string // substrings of the error joined by "|", "" for nil
	}{
		{"flag off", sdk.Manifest{Name: "one", PagePathPrefixes: []string{"/item/"}}, map[string]string{"/item/": "two"}, ""},
		{"other owner", own, map[string]string{"/item/": "two"}, `/item/|two`},
		{"self in the map", own, map[string]string{"/item/": "one"}, ""},
		{"different prefix", own, map[string]string{"/people/": "two"}, ""},
		{"no others", own, nil, ""},
	}
	for _, tc := range cases {
		err := PageFallbackOwnRefusal(tc.m, tc.others)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: err = %v, want nil", tc.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: no refusal", tc.name)
			continue
		}
		for _, s := range strings.Split(tc.want, "|") {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("%s: err = %q lacks %q", tc.name, err, s)
			}
		}
	}
}

func TestPageFallbackRefusedAtLoad(t *testing.T) {
	r := newCapaRig(t)
	m := capaManifest(fallbackOwner)
	st := r.rt.LoadWith(context.Background(), m, plugintest.Build(t, "capa"), Assets{OtherFallbackPrefixes: map[string]string{"/item/": "other"}})
	if st.Loaded || !strings.Contains(st.Error, `"/item/"`) || !strings.Contains(st.Error, `"other"`) {
		t.Fatalf("loaded=%v error=%q", st.Loaded, st.Error)
	}
}
