package platformimport

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func detectBytes(t *testing.T, b []byte, name string) (string, error) {
	t.Helper()
	return Detect(bytes.NewReader(b), int64(len(b)), name)
}

func TestImportRefusesMemberFile(t *testing.T) {
	for _, f := range []string{"testdata/members/subscribers.csv", "testdata/members/members.csv"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := detectBytes(t, b, f); !errors.Is(err, ErrMemberFile) {
			t.Errorf("%s: err = %v", f, err)
		}
		r, n := memZip(t, zipEntry{name: "list/" + f[strings.LastIndex(f, "/")+1:], body: string(b)})
		if _, err := Detect(r, n, "export.zip"); !errors.Is(err, ErrMemberFile) {
			t.Errorf("zip of %s: err = %v", f, err)
		}
	}
	if got := MemberFileMessage(true); got != "Member lists are imported in Plugins > members > Import." {
		t.Errorf("message = %q", got)
	}
	if got := MemberFileMessage(false); got != "Member lists are imported by your membership plugin." {
		t.Errorf("message = %q", got)
	}
}

func TestDetectFormats(t *testing.T) {
	cases := []struct {
		name string
		body []byte
		want string
	}{
		{"content json", []byte(`{"db":[{"meta":{},"data":{}}]}`), SourceGhost},
		{"content json after other key", []byte(" \n{\"meta\":{\"a\":[1,2]},\"db\":[]}"), SourceGhost},
		{"rss", []byte(`<?xml version="1.0"?><rss version="2.0"><channel/></rss>`), SourceFeed},
		{"atom", []byte(`<feed xmlns="http://www.w3.org/2005/Atom"></feed>`), SourceFeed},
	}
	for _, c := range cases {
		got, err := detectBytes(t, c.body, c.name)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
	r, n := memZip(t, zipEntry{name: "posts.csv", body: "post_id,title\n"})
	if got, err := Detect(r, n, "x.zip"); err != nil || got != SourceSubstack {
		t.Errorf("export zip: %q, %v", got, err)
	}
	r, n = memZip(t, zipEntry{name: "content.json", body: `{"db":[]}`}, zipEntry{name: "redirects.json", body: `[]`})
	if got, err := Detect(r, n, "x.zip"); err != nil || got != SourceGhost {
		t.Errorf("json zip: %q, %v", got, err)
	}
	for _, bad := range [][]byte{[]byte(`{"a":1}`), []byte(`<html></html>`), []byte("a,b\n1,2\n"), []byte("")} {
		if _, err := detectBytes(t, bad, "bad"); !errors.Is(err, ErrUnknownFormat) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestDetectTooLarge(t *testing.T) {
	if _, err := Detect(bytes.NewReader(nil), MaxFileBytes+1, "big"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}
