package server

import (
	"net/url"
	"testing"
)

func TestStripTrackingQuery(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"utm_source=a&utm_medium=b", ""},
		{"utm_source=x&page=2", "page=2"},
		{"page=2&UTM_Source=x", "page=2"},
		{"gclid=1", ""}, {"fbclid=1", ""}, {"mc_cid=1", ""}, {"mc_eid=1", ""},
		{"msclkid=1", ""}, {"dclid=1", ""}, {"_ga=1", ""}, {"_gl=1", ""},
		{"GCLID=1", ""},
		{"q=foo&utm_source=x", "q=foo"},
		{"b=2&utm_x=1&a=1", "b=2&a=1"},
		{"ref=x&utm_source=y", "ref=x"},
		{"utm%5Fsource=x", ""},
		{"page=2&", "page=2&"},
		{"a=%zz&utm_source=x", "a=%zz"},
		{"%zz=1", "%zz=1"},
	}
	for _, tc := range tests {
		if got := stripTrackingQuery(tc.in); got != tc.want {
			t.Errorf("stripTrackingQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWithoutTracking(t *testing.T) {
	in := url.Values{"utm_campaign": {"x"}, "Date": {"1"}, "ref": {"r"}}
	got := withoutTracking(in)
	if len(got) != 2 || got.Get("Date") != "1" || got.Get("ref") != "r" || got.Has("utm_campaign") {
		t.Errorf("withoutTracking = %v", got)
	}
	if len(in) != 3 {
		t.Errorf("input mutated: %v", in)
	}
	if got := withoutTracking(nil); got == nil || len(got) != 0 {
		t.Errorf("nil input = %v", got)
	}
}
