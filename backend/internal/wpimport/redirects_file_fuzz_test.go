package wpimport

import (
	"bytes"
	"os"
	"testing"
)

func FuzzParseRedirectsFile(f *testing.F) {
	for _, name := range []string{"redirection.json", "redirection.csv", "redirection-min.csv", "unsupported.xml"} {
		b, err := os.ReadFile("testdata/redirects/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`{"redirects":[{"url":"/a","action_code":1e400,"action_data":[]}]}`))
	f.Add([]byte("source,target\n\"/a"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = ParseRedirectsFile(bytes.NewReader(b))
	})
}
