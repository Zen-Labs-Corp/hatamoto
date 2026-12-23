package wpimport

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func parseScreen(t *testing.T, text string) *RedirectRows {
	t.Helper()
	got, err := ParseRedirectsCSV(strings.NewReader(text))
	if err != nil {
		t.Fatalf("ParseRedirectsCSV(%q): %v", text, err)
	}
	return got
}

func TestParseRedirectsCSV(t *testing.T) {
	rule := func(src, tgt string, code int, on bool) RedirectRule {
		return RedirectRule{Source: src, Target: tgt, Code: code, Enabled: on}
	}
	cases := []struct {
		name string
		in   string
		want []RedirectRow
	}{
		{"from/to header", "from,to,code\n/a,/b,302\n", []RedirectRow{{2, rule("/a", "/b", 302, true), ""}}},
		{"source/target header", "source,target,code\n/a,/b,302\n", []RedirectRow{{2, rule("/a", "/b", 302, true), ""}}},
		{"headerless", "/a,/b\n/c,/d,302\n", []RedirectRow{
			{1, rule("/a", "/b", 301, true), ""},
			{2, rule("/c", "/d", 302, true), ""},
		}},
		{"bom and crlf", "\xef\xbb\xbffrom,to\r\n/a,/b\r\n/c,/d\r\n", []RedirectRow{
			{2, rule("/a", "/b", 301, true), ""},
			{3, rule("/c", "/d", 301, true), ""},
		}},
		{"quoted comma", "/x,/y\n\"/a\",\"/b?x=1,2\",301\n", []RedirectRow{
			{1, rule("/x", "/y", 301, true), ""},
			{2, rule("/a", "/b?x=1,2", 301, true), ""},
		}},
		{"missing target", "/a,/b\n/only-source\n", []RedirectRow{
			{1, rule("/a", "/b", 301, true), ""},
			{2, RedirectRule{Source: "/only-source", Code: 301, Enabled: true}, SkipUnknownShape},
		}},
		{"unterminated quote", "/a,/b\n\"/c,/d\n", []RedirectRow{
			{1, rule("/a", "/b", 301, true), ""},
			{2, RedirectRule{Source: "/c,/d", Code: 301, Enabled: true}, SkipUnknownShape},
		}},
		{"wildcard kept", "/blog/**,/news/\n", []RedirectRow{{1, rule("/blog/**", "/news/", 301, true), ""}}},
		{"host-absolute source", "https://old.example.test/a,/b\n", []RedirectRow{{1, rule("/a", "/b", 301, true), ""}}},
		{"query source", "/a?x=1,/b\n", []RedirectRow{{1, rule("/a?x=1", "/b", 301, true), SkipQuery}}},
		{"duplicate and self", "/a,/b\n/a,/c\n/s,/s\n", []RedirectRow{
			{1, rule("/a", "/b", 301, true), ""},
			{2, rule("/a", "/c", 301, true), SkipDuplicate},
			{3, rule("/s", "/s", 301, true), SkipSelf},
		}},
		{"bad codes", "/a,/b,999\n/c,/d,abc\n", []RedirectRow{
			{1, rule("/a", "/b", 999, true), "999 action"},
			{2, rule("/c", "/d", 0, true), "0 action"},
		}},
		{"enabled column", "from,to,enabled\n/a,/b,false\n/c,/d,true\n/e,/f,\n", []RedirectRow{
			{2, rule("/a", "/b", 301, false), ""},
			{3, rule("/c", "/d", 301, true), ""},
			{4, rule("/e", "/f", 301, true), ""},
		}},
		{"status column", "source,target,status\n/a,/b,disabled\n", []RedirectRow{{2, rule("/a", "/b", 301, false), ""}}},
		{"formula cell unescaped", "from,to\n/a,'=x\n", []RedirectRow{{2, rule("/a", "=x", 301, true), SkipUnsafeTarget}}},
		{"blank lines", "from,to\n\n/a,/b\n,\n/c,/d\n", []RedirectRow{
			{3, rule("/a", "/b", 301, true), ""},
			{5, rule("/c", "/d", 301, true), ""},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseScreen(t, tc.in)
			if len(got.Rows) != len(tc.want) {
				t.Fatalf("rows = %+v, want %d", got.Rows, len(tc.want))
			}
			for i, w := range tc.want {
				g := got.Rows[i]
				g.Rule.Origin = ""
				if g != w {
					t.Errorf("row %d = %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestParseRedirectsCSVWildcardOnlyOnScreen(t *testing.T) {
	text := "source,target\n/blog/**,/news/\n"
	f, err := ParseRedirectsFile(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rules) != 0 || len(f.Skipped) != 1 || f.Skipped[0].Reason != SkipWildcard {
		t.Fatalf("ParseRedirectsFile: rules %v skipped %v, want the wildcard skipped", f.Rules, f.Skipped)
	}
}

func TestParseRedirectsCSVLimits(t *testing.T) {
	var b strings.Builder
	for i := 0; i < MaxRedirectRules+1; i++ {
		fmt.Fprintf(&b, "/o%d,/n%d\n", i, i)
	}
	got := parseScreen(t, b.String())
	if got.OverLimit != 1 || len(got.Rows) != MaxRedirectRules {
		t.Errorf("OverLimit %d rows %d, want 1 and %d", got.OverLimit, len(got.Rows), MaxRedirectRules)
	}
	big := "/a,/b\n" + strings.Repeat("x", MaxRedirectsFileBytes)
	if _, err := ParseRedirectsCSV(strings.NewReader(big)); !errors.Is(err, ErrRedirectsFileFormat) {
		t.Errorf("oversize: err = %v, want ErrRedirectsFileFormat", err)
	}
	if _, err := ParseRedirectsCSV(strings.NewReader("foo,bar\n/a,/b\n")); !errors.Is(err, ErrRedirectsFileFormat) {
		t.Errorf("foreign header: err = %v, want ErrRedirectsFileFormat", err)
	}
}

// A Redirection plugin export carries regex, type and match columns; the screen
// must skip the rows the WP wizard skips instead of storing them as plain rules.
func TestParseRedirectsCSVSkipsNonPlainRedirectionRows(t *testing.T) {
	in := "source,target,regex,code,type,match,status\n" +
		"/plain,/x,0,301,url,url,enabled\n" +
		"/old/(.*),/new/$1,1,301,url,url,enabled\n" +
		"/members,/x,0,301,url,login,enabled\n" +
		"/pass,/x,0,301,pass,url,enabled\n"
	got := parseScreen(t, in)
	want := []string{"", SkipRegex, "login match", "pass action"}
	if len(got.Rows) != len(want) {
		t.Fatalf("rows = %+v", got.Rows)
	}
	for i, w := range want {
		if got.Rows[i].Reason != w {
			t.Errorf("row %d reason = %q, want %q", i, got.Rows[i].Reason, w)
		}
	}
}

func TestParseRedirectsCSVCapsSkippedRows(t *testing.T) {
	junk := 20000
	got := parseScreen(t, "/a,/b\n"+strings.Repeat("junk\n", junk))
	if len(got.Rows) != 1+MaxRedirectFailures || got.MoreSkipped != junk-MaxRedirectFailures {
		t.Errorf("rows %d, more %d; want %d and %d", len(got.Rows), got.MoreSkipped, 1+MaxRedirectFailures, junk-MaxRedirectFailures)
	}
}

// An unclosed quote spoils its own line only; the lines after it still parse.
func TestParseRedirectsCSVUnclosedQuoteMidFile(t *testing.T) {
	got := parseScreen(t, "/a,/b\n\"/bad,/x\n/c,/d\n/e,/f\n")
	want := []struct {
		line   int
		source string
		reason string
	}{{1, "/a", ""}, {2, "/bad,/x", SkipUnknownShape}, {3, "/c", ""}, {4, "/e", ""}}
	if len(got.Rows) != len(want) {
		t.Fatalf("rows = %+v", got.Rows)
	}
	for i, w := range want {
		r := got.Rows[i]
		if r.Line != w.line || r.Rule.Source != w.source || r.Reason != w.reason {
			t.Errorf("row %d = %+v, want %+v", i, r, w)
		}
	}
}
