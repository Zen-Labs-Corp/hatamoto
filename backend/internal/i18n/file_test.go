package i18n

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestParseFile(t *testing.T) {
	good := `{"format":1,"scope":"public","locale":"fr","entries":[{"id":"core.test.a","text":"A"}]}`
	f, err := ParseFile([]byte(good))
	if err != nil || len(f.Entries) != 1 || f.Locale != "fr" {
		t.Fatalf("good file: %+v, %v", f, err)
	}
	for name, tc := range map[string]struct{ in, want string }{
		"unknown member":      {`{"format":1,"scope":"public","locale":"en","entries":[],"note":"x"}`, "note"},
		"format 2":            {`{"format":2,"scope":"public","locale":"en","entries":[]}`, "2"},
		"format 2 new member": {`{"format":2,"scope":"public","locale":"en","entries":[],"meta":{}}`, "catalog format 2, this core reads 1"},
		"format missing":      {`{"scope":"public","locale":"en","entries":[]}`, "catalog format 0, this core reads 1"},
		"scope admin":         {`{"format":1,"scope":"admin","locale":"en","entries":[]}`, "admin"},
		"trailing":            {good + ` junk`, ""},
		"duplicate":           {`{"format":1,"format":1,"scope":"public","locale":"en","entries":[]}`, ""},
	} {
		_, err := ParseFile([]byte(tc.in))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want containing %q", name, err, tc.want)
		}
	}
	_, err = ParseFile([]byte(`{"format":2,"scope":"public","locale":"en","entries":[]}`))
	if err == nil || !strings.Contains(err.Error(), "1") {
		t.Errorf("format message must name both numbers: %v", err)
	}
}

func TestMarshalFileRoundTrip(t *testing.T) {
	c := MustCatalog(
		Entry{ID: "core.test.b", Text: "{n} items", Plural: map[string]string{"one": "{n} item", "few": "{n} few"}},
		Entry{ID: "core.test.a", Text: "A"},
	)
	b, err := MarshalFile(EnglishFile(c))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(b, []byte("}\n")) {
		t.Errorf("want trailing newline: %q", b)
	}
	if strings.Index(string(b), "core.test.a") > strings.Index(string(b), "core.test.b") {
		t.Errorf("entries not sorted by id:\n%s", b)
	}
	f, err := ParseFile(b)
	if err != nil {
		t.Fatal(err)
	}
	again, err := MarshalFile(*f)
	if err != nil || !bytes.Equal(again, b) {
		t.Fatalf("round trip differs: %v\n%s\n%s", err, b, again)
	}
}

func TestPublicFromEmbeddedFile(t *testing.T) {
	f, err := ParseFile(publicJSON)
	if err != nil {
		t.Fatal(err)
	}
	if Public().Len() != len(f.Entries) {
		t.Fatalf("Public().Len() = %d, file has %d", Public().Len(), len(f.Entries))
	}
}

func TestPublicFileCanonical(t *testing.T) {
	got, err := MarshalFile(EnglishFile(Public()))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, publicJSON) {
		t.Fatalf("catalog/public.en.json is not canonical; run: cd backend && go run ./cmd/hatamoto i18n extract\nwant:\n%s\ngot:\n%s", got, publicJSON)
	}
}

func TestMPReturnID(t *testing.T) {
	if got := M("core.test.a", "A"); got != "core.test.a" {
		t.Errorf("M = %q", got)
	}
	if got := P("core.test.b", "{n} items", "one", "{n} item"); got != "core.test.b" {
		t.Errorf("P = %q", got)
	}
}

func TestParseFileFormatError(t *testing.T) {
	_, err := ParseFile([]byte(`{"format":2,"scope":"public","locale":"en","entries":[]}`))
	var fe *FormatError
	if !errors.As(err, &fe) || fe.Got != 2 || fe.Min != 1 || fe.Max != 1 {
		t.Fatalf("want *FormatError{2,1,1}, got %#v", err)
	}
	if got, want := (&FormatError{3, 1, 2}).Error(), "catalog format 3, this core reads formats 1 to 2"; got != want {
		t.Fatalf("range message %q, want %q", got, want)
	}
}

func TestCheckFormat(t *testing.T) {
	if err := CheckFormat(FormatMin); err != nil {
		t.Fatalf("CheckFormat(%d) = %v", FormatMin, err)
	}
	var fe *FormatError
	if err := CheckFormat(2); !errors.As(err, &fe) || fe.Got != 2 || fe.Min != FormatMin || fe.Max != FormatMax {
		t.Fatalf("CheckFormat(2) = %v, %+v", err, fe)
	}
}
