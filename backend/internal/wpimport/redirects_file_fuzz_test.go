package wpimport

import (
	"bytes"
	"os"
	"testing"
)

func FuzzParseRedirectsFile(f *testing.F) {
	for _, name := range []string{"redirection.json", "redirection.csv", "redirection-min.csv", "unsupported.xml", "rankmath.json", "rankmath-serialized.json", "rankmath.csv", "yoast.csv", "rankmath-unknown.json"} {
		b, err := os.ReadFile("testdata/redirects/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`{"redirects":[{"url":"/a","action_code":1e400,"action_data":[]}]}`))
	f.Add([]byte(`{"redirections":[{"sources":"a:1:{i:0;a:1:{s:7:\"pattern\";s:1:\"x\";}}"}]}`))
	f.Add([]byte(`{"redirections":[{"sources":"a:1:{i:0;a:999999999:{"}]}`))
	f.Add([]byte(`{"redirections":[{"sources":"a:999999999:{"}]}`))
	f.Add([]byte("source,target\n\"/a"))
	f.Add([]byte("source,target\n//evil.example,/ok\n/a,//evil.example\n/\\evil.example,/ok\n/b,/\\evil.example\n"))
	f.Add([]byte(`{"redirects":[{"url":"//evil.example/path","action_code":301,"action_type":"url","action_data":{"url":"/\\evil.example"}}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = ParseRedirectsFile(bytes.NewReader(b))
	})
}
