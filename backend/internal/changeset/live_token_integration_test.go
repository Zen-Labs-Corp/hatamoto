//go:build integration

package changeset

import (
	"testing"
)

func TestLiveTokenMatchesStagedBase(t *testing.T) {
	f := newFixture(t)
	seed := f.begin("alpha")
	f.stage(seed, Item{Kind: KindTerm, Op: OpUpsert, SourceKey: "lt-" + f.tag,
		Payload: raw(map[string]any{"kind": "tag", "name": "Orig", "slug": f.tag + "-lt"})})
	f.publish(seed)
	var id string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT id::text FROM hatamoto_terms WHERE slug = $1`, f.tag+"-lt").Scan(&id); err != nil {
		t.Fatal(err)
	}

	tok, err := f.eng.LiveToken(f.ctx, KindTerm, id)
	if err != nil || tok == "" {
		t.Fatalf("LiveToken = %q, %v", tok, err)
	}
	edit := func(base string) (Result, error) {
		cs := f.beginEdit()
		f.stage(cs, Item{Kind: KindTerm, Op: OpUpsert, TargetID: id, BaseToken: base,
			Payload: raw(map[string]any{"kind": "tag", "name": "Edited", "slug": f.tag + "-lt"})})
		return f.eng.PublishWhole(f.ctx, cs, nil, "")
	}
	if res, err := edit(tok); err != nil || len(res.Conflicts) != 0 {
		t.Fatalf("publish with the live token: %+v, %v", res, err)
	}

	// The token moved on with the publish, so the old one is stale now.
	next, err := f.eng.LiveToken(f.ctx, KindTerm, id)
	if err != nil || next == tok {
		t.Fatalf("token after a write = %q (was %q), %v", next, tok, err)
	}
	if _, err := edit(tok); err == nil {
		t.Fatal("a stale token published")
	}

	if got, err := f.eng.LiveToken(f.ctx, KindTerm, "00000000-0000-4000-8000-000000000000"); err != nil || got != "" {
		t.Fatalf("missing id = %q, %v; want empty", got, err)
	}
}
