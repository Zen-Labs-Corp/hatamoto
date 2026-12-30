package history

import "testing"

func TestLiteralDefaultAcceptsOnlyLiterals(t *testing.T) {
	accept := []string{
		`''::text`, `'draft'::character varying`, `'{}'::jsonb`, `'{}'::text[]`, `'a''b'::text`,
		`0`, `-1`, `1.5`, `true`, `false`, `'x'::character varying(32)`,
	}
	refuse := []string{
		`now()`, `gen_random_uuid()`, `nextval('s'::regclass)`, `(0)::numeric`, `CURRENT_TIMESTAMP`,
		`'a'::text; DROP TABLE x`, `'a'::text || 'b'`, `'unterminated`, `'a' 'b'`, `NULL::text`,
	}
	for _, s := range accept {
		if !literalDefault.MatchString(s) {
			t.Errorf("literalDefault refused %q", s)
		}
	}
	for _, s := range refuse {
		if literalDefault.MatchString(s) {
			t.Errorf("literalDefault accepted %q", s)
		}
	}
}

func TestLiteralDefaultColumnName(t *testing.T) {
	for _, s := range []string{`a`, `c5_probe`, `_x`} {
		if !columnName.MatchString(s) {
			t.Errorf("columnName refused %q", s)
		}
	}
	for _, s := range []string{`"Quoted"`, `a'b`, `A`, ``} {
		if columnName.MatchString(s) {
			t.Errorf("columnName accepted %q", s)
		}
	}
}

func TestDefaultsObject(t *testing.T) {
	if got := DefaultsObject("hatamoto_terms", nil); got != `'{}'::pg_catalog.jsonb` {
		t.Errorf("no defaults = %s", got)
	}
	defs := Defaults{"hatamoto_terms": {
		"seo":      `'{}'::jsonb`,
		"locale":   `''::text`,
		"origin":   `'owner'::text`,
		"bad col":  `'x'`,
		"injected": `'x'); DROP TABLE t; --`,
		"call":     `now()`,
	}}
	got := DefaultsObject("hatamoto_terms", defs)
	want := `pg_catalog.jsonb_build_object('locale', pg_catalog.to_jsonb(''::text), 'origin', pg_catalog.to_jsonb('owner'::text), 'seo', pg_catalog.to_jsonb('{}'::jsonb))`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
