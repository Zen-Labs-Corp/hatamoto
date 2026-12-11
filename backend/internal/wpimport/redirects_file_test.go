package wpimport

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func parseRedirectsFixture(t *testing.T, name string) (*RedirectsFile, error) {
	t.Helper()
	f, err := os.Open("testdata/redirects/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return ParseRedirectsFile(f)
}

func rr(source, target string, code int, enabled bool) RedirectRule {
	return RedirectRule{Source: source, Target: target, Code: code, Enabled: enabled, Origin: OriginRedirection}
}

func rro(origin, source, target string, code int, enabled bool) RedirectRule {
	r := rr(source, target, code, enabled)
	r.Origin = origin
	return r
}

func TestRedirectsFilePluginFixtures(t *testing.T) {
	cases := []struct {
		file    string
		origin  string
		rules   []RedirectRule
		skipped []RedirectSkip
		unknown int
	}{
		{
			file: "rankmath.json", origin: OriginRankMath,
			rules: []RedirectRule{
				rro(OriginRankMath, "/rm-exact/", "/rm-new/", 301, true),
				rro(OriginRankMath, "/rm-noslash", "https://www.example.com/rm-out", 308, true),
				rro(OriginRankMath, "/rm-paused", "/rm-paused-target", 302, false),
				rro(OriginRankMath, "/rm-multi-a", "/rm-multi", 301, true),
				rro(OriginRankMath, "/rm-multi-b", "/rm-multi", 301, true),
				rro(OriginRankMath, "/rm-rel", "/rm-rel-target/", 301, true),
			},
			skipped: []RedirectSkip{
				{"^/rm-blog/(.*)$", "/news/$1", SkipRegex},
				{"/rm-contains", "/rm-c", "contains match"},
				{"/rm-gone", "", "410 action"},
			},
		},
		{
			file: "rankmath-serialized.json", origin: OriginRankMath,
			rules: []RedirectRule{
				rro(OriginRankMath, "/ser-page", "/ser-new", 301, true),
				rro(OriginRankMath, "/ser-a", "/ser-ab", 302, true),
				rro(OriginRankMath, "/ser-b", "/ser-ab", 302, true),
			},
		},
		{
			file: "rankmath.csv", origin: OriginRankMath,
			rules: []RedirectRule{
				rro(OriginRankMath, "/rmc-old/", "/rmc-new/", 301, true),
				rro(OriginRankMath, "/rmc-noslash", "https://www.example.com/rmc-out", 308, true),
				rro(OriginRankMath, "/rmc-paused", "/rmc-paused-target", 302, false),
				rro(OriginRankMath, "/rmc-rel", "/rmc-rel-target/", 301, true),
			},
			skipped: []RedirectSkip{
				{"^/rmc-blog/(.*)$", "/news/$1", SkipRegex},
				{"/rmc-start", "/rmc-s", "start match"},
				{"/rmc-gone", "", "410 action"},
				{"/rmc-odd", "/rmc-o", SkipUnknownShape},
				{"/rmc-badtype", "/rmc-b", SkipUnknownShape},
			},
			unknown: 2,
		},
		{
			file: "yoast.csv", origin: OriginYoast,
			rules: []RedirectRule{
				rro(OriginYoast, "/yo-old/", "/yo-new/", 301, true),
				rro(OriginYoast, "/yo-noslash", "https://www.example.com/yo-out", 302, true),
				rro(OriginYoast, "/yo-moved", "/yo-m", 307, true),
				rro(OriginYoast, "/yo-rel", "/yo-rel-target/", 301, true),
			},
			skipped: []RedirectSkip{
				{"^/yo-blog/(.*)$", "/news/$1", SkipRegex},
				{"/yo-gone", "", "410 action"},
				{"/yo-odd", "/yo-o", SkipUnknownShape},
				{"/yo-badtype", "/yo-b", SkipUnknownShape},
			},
			unknown: 2,
		},
		{
			file: "rankmath-unknown.json", origin: OriginRankMath,
			rules: []RedirectRule{rro(OriginRankMath, "/ok", "/ok-new", 301, true)},
			skipped: []RedirectSkip{
				{"", "", SkipUnknownShape},
				{"/wild", "/y", SkipUnknownShape},
				{"", "", SkipUnknownShape},
			},
			unknown: 3,
		},
	}
	for _, c := range cases {
		got, err := parseRedirectsFixture(t, c.file)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if got.Origin != c.origin {
			t.Errorf("%s origin = %q, want %q", c.file, got.Origin, c.origin)
		}
		if !reflect.DeepEqual(got.Rules, c.rules) {
			t.Errorf("%s rules:\n got %+v\nwant %+v", c.file, got.Rules, c.rules)
		}
		if !reflect.DeepEqual(got.Skipped, c.skipped) {
			t.Errorf("%s skipped:\n got %+v\nwant %+v", c.file, got.Skipped, c.skipped)
		}
		if got.UnknownShape != c.unknown {
			t.Errorf("%s UnknownShape = %d, want %d", c.file, got.UnknownShape, c.unknown)
		}
	}
}

func TestRedirectsFileUnknownShape(t *testing.T) {
	got, err := parseRedirectsFixture(t, "rankmath-unknown.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rules) != 1 || got.UnknownShape != 3 || len(got.Skipped) != 3 {
		t.Fatalf("rules=%d unknown=%d skipped=%d", len(got.Rules), got.UnknownShape, len(got.Skipped))
	}
	for _, s := range got.Skipped {
		if s.Reason != "unknown shape" {
			t.Errorf("reason = %q", s.Reason)
		}
	}
}

func TestRedirectsFileCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("source,target\n")
	for i := 0; i < MaxRedirectRules+1; i++ {
		fmt.Fprintf(&b, "/r-%d,/t\n", i)
	}
	got, err := ParseRedirectsFile(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rules) != MaxRedirectRules || got.OverLimit != 1 {
		t.Errorf("rules=%d overLimit=%d", len(got.Rules), got.OverLimit)
	}
}

func TestRedirectsFileCapCountsDuplicateOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("source,target\n")
	for i := 0; i < MaxRedirectRules; i++ {
		fmt.Fprintf(&b, "/r-%d,/t\n", i)
	}
	b.WriteString("/over,/t\n/over,/t2\n")
	got, err := ParseRedirectsFile(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if got.OverLimit != 1 || len(got.Skipped) != 1 || got.Skipped[0].Reason != SkipDuplicate {
		t.Errorf("overLimit=%d skipped=%+v", got.OverLimit, got.Skipped)
	}
}

func TestRedirectsFileDetectionOrder(t *testing.T) {
	got, err := ParseRedirectsFile(strings.NewReader("source,target,origin\n/a,/b,/c\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Origin != OriginRedirection || len(got.Rules) != 1 || got.Rules[0].Source != "/a" {
		t.Errorf("%+v", got)
	}
}

func TestPHPSerializedSources(t *testing.T) {
	const good = `a:1:{i:0;a:2:{s:7:"pattern";s:2:"/x";s:6:"ignore";i:1;}}`
	cases := []struct {
		name, in string
		ok       bool
	}{
		{"good", good, true},
		{"wrong length", `a:1:{i:0;a:1:{s:7:"pattern";s:5:"/x";}}`, false},
		{"trailing junk", good + "x", false},
		{"nested object", `a:1:{i:0;a:1:{s:7:"pattern";a:0:{}}}`, false},
		{"wrong index", `a:1:{i:1;a:0:{}}`, false},
		{"truncated", good[:len(good)-2], false},
		{"huge count", `a:99999999999:{`, false},
	}
	for _, c := range cases {
		got, ok := phpSerializedSources(c.in)
		if ok != c.ok {
			t.Errorf("%s: ok = %v", c.name, ok)
		}
		if c.name == "good" && (len(got) != 1 || got[0]["pattern"] != "/x" || got[0]["ignore"] != "1") {
			t.Errorf("good: %v", got)
		}
	}
}

func TestRedirectsFileParsesFixtures(t *testing.T) {
	cases := []struct {
		file    string
		rules   []RedirectRule
		skipped []RedirectSkip
	}{
		{
			file: "redirection.json",
			rules: []RedirectRule{
				rr("/old-page/", "/new-page/", 301, true),
				rr("/paused", "/paused-target", 302, false),
				rr("/temp", "https://www.example.com/elsewhere", 307, true),
				rr("/perm", "/perm-new", 308, true),
				rr("/in-paused-group", "/active-target", 301, false),
				rr("https://old.example.com/a/", "/b/", 301, true),
				rr("/slash-less", "/with-slash/", 301, true),
			},
			skipped: []RedirectSkip{
				{"^/blog/(.*)$", "/news/$1", SkipRegex},
				{"/gone", "", "410 action"},
				{"/passthrough", "/somewhere", "pass action"},
				{"/members", "/login-first", "login match"},
				{"/promo/?utm=x", "/sale", SkipQuery},
				{"/old-page", "/other", SkipDuplicate},
				{"/same/", "/same", SkipSelf},
				{"/files/*", "/downloads/", SkipWildcard},
				{"/bad-target", "javascript:alert(1)", SkipUnsafeTarget},
				{"", "/nowhere", SkipNoSource},
			},
		},
		{
			file: "redirection.csv",
			rules: []RedirectRule{
				rr("/old-page/", "/new-page/", 301, true),
				rr("/quoted, path", "/target/", 302, true),
				rr("/paused", "/paused-target", 308, false),
			},
			skipped: []RedirectSkip{
				{"^/blog/(.*)", "/news/$1", SkipRegex},
				{"/gone", "", "410 action"},
				{"/members", "/login-first", "login match"},
				{"/old-page", "/other", SkipDuplicate},
				{"/loop", "/loop/", SkipSelf},
			},
		},
		{
			file: "redirection-min.csv",
			rules: []RedirectRule{
				rr("/min-a", "/min-b", 301, true),
				rr("/min-c", "https://www.example.com/c", 307, true),
			},
			skipped: []RedirectSkip{{"/min-d", "/min-e", SkipRegex}},
		},
	}
	for _, c := range cases {
		got, err := parseRedirectsFixture(t, c.file)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if !reflect.DeepEqual(got.Rules, c.rules) {
			t.Errorf("%s rules:\n got %+v\nwant %+v", c.file, got.Rules, c.rules)
		}
		if !reflect.DeepEqual(got.Skipped, c.skipped) {
			t.Errorf("%s skipped:\n got %+v\nwant %+v", c.file, got.Skipped, c.skipped)
		}
	}
}

func TestRedirectsFileRefusals(t *testing.T) {
	if _, err := parseRedirectsFixture(t, "unsupported.xml"); !errors.Is(err, ErrRedirectsFileFormat) {
		t.Errorf("xml: %v", err)
	}
	for name, in := range map[string]string{
		"empty":            "",
		"csv no source":    "from,target\n/a,/b\n",
		"csv no target":    "source,to\n/a,/b\n",
		"json no redirect": `{"plugin":{}}`,
		"json broken":      `{"redirects":`,
		"json array":       `[1,2]`,
		"json foreign":     `{"foo":[]}`,
		"csv from,to":      "from,to\n/a,/b\n",
		"csv rankmath bad": "source,destination\n/a,/b\n",
	} {
		if _, err := ParseRedirectsFile(strings.NewReader(in)); !errors.Is(err, ErrRedirectsFileFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRedirectsFileTooLarge(t *testing.T) {
	big := "source,target\n" + strings.Repeat("a", MaxRedirectsFileBytes)
	if _, err := ParseRedirectsFile(strings.NewReader(big)); !errors.Is(err, ErrRedirectsFileFormat) || !strings.Contains(err.Error(), "1 MiB") {
		t.Errorf("oversize: %v", err)
	}
}

// A declared PHP array count is untrusted: it must not size an allocation.
func TestPHPSerializedHugeCountsDoNotAllocate(t *testing.T) {
	for _, s := range []string{
		`a:1:{i:0;a:999999999:{}`,
		`a:999999999:{`,
		`a:999999999:{i:0;a:0:{}}`,
	} {
		var ms []map[string]string
		var ok bool
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		ms, ok = phpSerializedSources(s)
		runtime.ReadMemStats(&after)
		if ok || ms != nil {
			t.Errorf("%q decoded: %v %v", s, ms, ok)
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
			t.Errorf("%q allocated %d bytes", s, n)
		}
	}
	data := []byte(`{"redirections":[{"sources":"a:1:{i:0;a:999999999:{"}]}`)
	got, err := ParseRedirectsFile(strings.NewReader(string(data)))
	if err != nil || len(got.Rules) != 0 || got.UnknownShape != 1 {
		t.Errorf("huge count: rules=%v unknown=%d err=%v", got, got.UnknownShape, err)
	}
}

func TestRedirectsFileRefusesProtocolRelativePaths(t *testing.T) {
	hostile := []string{`//evil.example`, `/\evil.example`, `//evil.example/path`, `/\evil.example/path`}
	jsonStr := func(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }
	formats := map[string]func(src, dst string) string{
		"redirection json": func(src, dst string) string {
			return `{"redirects":[{"url":"` + jsonStr(src) + `","action_code":301,"action_type":"url","match_type":"url","action_data":{"url":"` + jsonStr(dst) + `"},"status":"enabled"}]}`
		},
		"redirection csv": func(src, dst string) string {
			return "source,target,regex,code,type,match,hits,title,status\n" + src + "," + dst + ",0,301,url,url,0,,enabled\n"
		},
		"rankmath json": func(src, dst string) string {
			return `{"redirections":[{"id":1,"sources":[{"pattern":"` + jsonStr(src) + `","comparison":"exact"}],"url_to":"` + jsonStr(dst) + `","header_code":301,"status":"active"}]}`
		},
		"rankmath csv": func(src, dst string) string {
			return "id,source,matching,destination,type,category,status,ignore\n1," + src + ",exact," + dst + ",301,,active,\n"
		},
		"yoast csv": func(src, dst string) string {
			return "Origin,Target,Type,Format\n" + src + "," + dst + ",301,plain\n"
		},
	}
	for name, build := range formats {
		f, err := ParseRedirectsFile(strings.NewReader(build("/ok", "/fine")))
		if err != nil || len(f.Rules) != 1 || f.Rules[0].Source != "/ok" || f.Rules[0].Target != "/fine" {
			t.Fatalf("%s: control row: %+v, %v", name, f, err)
		}
		for _, h := range hostile {
			for pos, in := range map[string]string{"source": build(h, "/fine"), "target": build("/ok", h)} {
				f, err := ParseRedirectsFile(strings.NewReader(in))
				if err != nil {
					t.Errorf("%s %s %q: %v", name, pos, h, err)
					continue
				}
				if len(f.Rules) != 0 || len(f.Skipped) != 1 {
					t.Errorf("%s %s %q: rules=%v skipped=%v", name, pos, h, f.Rules, f.Skipped)
				}
			}
		}
	}
}
