package wpimport

import (
	"errors"
	"os"
	"reflect"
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
