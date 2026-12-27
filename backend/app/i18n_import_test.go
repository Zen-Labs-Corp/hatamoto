package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func i18nImportCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	cat, err := i18n.NewCatalog(
		i18n.Entry{ID: "core.test.hello", Text: "Hello"},
		i18n.Entry{ID: "core.test.greet", Text: "Hello {name}"},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

type i18nSetRecorder struct {
	calls  int
	locale string
	rows   map[string]string
}

func (r *i18nSetRecorder) set(_ context.Context, locale string, rows map[string]string) error {
	r.calls++
	r.locale = locale
	r.rows = maps.Clone(rows)
	return nil
}

func runImportCase(t *testing.T, o *i18nImportOpts, file string) (rec *i18nSetRecorder, out, errOut string, err error) {
	t.Helper()
	rec = &i18nSetRecorder{}
	var so, se bytes.Buffer
	err = i18nImport(context.Background(), i18nImportCatalog(t), rec.set, o, []byte(file), &so, &se)
	return rec, so.String(), se.String(), err
}

const i18nGoodFile = `{"format":1,"scope":"public","locale":"fr","entries":[
 {"id":"core.test.hello","text":"[fr] Hello"},
 {"id":"core.test.greet","text":"[fr] Hello {name}"}]}`

func TestI18nImportRefuses(t *testing.T) {
	t.Run("rows", func(t *testing.T) {
		file := `{"format":1,"scope":"public","locale":"fr","entries":[
 {"id":"core.test.nope","text":"[fr] x"},
 {"id":"core.test.greet","text":"[fr] Hello"}]}`
		rec, _, errOut, err := runImportCase(t, &i18nImportOpts{Locale: "fr"}, file)
		var ee exitError
		if !errors.As(err, &ee) || ee.code != 2 {
			t.Fatalf("err = %v, want exit 2", err)
		}
		if rec.calls != 0 {
			t.Error("set was called")
		}
		for _, want := range []string{"core.test.nope", "name", "nothing imported"} {
			if !strings.Contains(errOut, want) {
				t.Errorf("stderr lacks %q: %q", want, errOut)
			}
		}
	})
	for name, c := range map[string]struct{ locale, file, want string }{
		"locale mismatch": {"pl", i18nGoodFile, "locale"},
		"format 2":        {"fr", `{"format":2,"scope":"public","locale":"fr","entries":[]}`, "2"},
		"bad locale":      {"!!", i18nGoodFile, "--locale"},
	} {
		t.Run(name, func(t *testing.T) {
			rec, _, _, err := runImportCase(t, &i18nImportOpts{Locale: c.locale}, c.file)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
			if rec.calls != 0 {
				t.Error("set was called")
			}
		})
	}
	t.Run("flags", func(t *testing.T) {
		for _, args := range [][]string{
			{"f.json"},
			{"--locale", "fr"},
			{"--locale", "fr", "a.json", "b.json"},
		} {
			if _, err := parseI18nImportOpts(args, io.Discard); err == nil {
				t.Errorf("%v: no error", args)
			}
		}
		o, err := parseI18nImportOpts([]string{"--locale", "fr", "--dry-run", "-"}, io.Discard)
		if err != nil || o.Locale != "fr" || !o.DryRun || o.Path != "-" {
			t.Errorf("opts = %+v, %v", o, err)
		}
	})
}

func TestI18nImportDryRun(t *testing.T) {
	file := `{"format":1,"scope":"public","locale":"","entries":[
 {"id":"core.test.hello","text":"[fr] Hello"},
 {"id":"core.test.greet","text":"Hello {name}"}]}`
	rec, out, _, err := runImportCase(t, &i18nImportOpts{Locale: "fr", DryRun: true}, file)
	if err != nil {
		t.Fatal(err)
	}
	if rec.calls != 0 {
		t.Error("set was called")
	}
	if want := "would import 1 strings for fr, skipped 1\n"; out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestI18nImportWrites(t *testing.T) {
	file := strings.Replace(i18nGoodFile, `"locale":"fr"`, `"locale":"fr_FR"`, 1)
	rec, out, _, err := runImportCase(t, &i18nImportOpts{Locale: "fr_FR"}, file)
	if err != nil {
		t.Fatal(err)
	}
	if rec.calls != 1 || rec.locale != "fr-FR" {
		t.Fatalf("calls = %d, locale = %q", rec.calls, rec.locale)
	}
	want := map[string]string{
		i18n.Key("core.test.hello", "other"): "[fr] Hello",
		i18n.Key("core.test.greet", "other"): "[fr] Hello {name}",
	}
	if !maps.Equal(rec.rows, want) {
		t.Errorf("rows = %v, want %v", rec.rows, want)
	}
	if !strings.Contains(out, "imported 2 strings for fr-FR, skipped 0") || !strings.Contains(out, "60 seconds") {
		t.Errorf("out = %q", out)
	}
}
