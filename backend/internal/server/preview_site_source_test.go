package server

import (
	"strings"
	"testing"
)

func TestPreviewSiteEntitiesDraftsSQL(t *testing.T) {
	sql := entitiesDraftsSQL([]string{"id", "status", "title", "published_at", "updated_at"})
	if !strings.Contains(sql, " FROM public.hatamoto_entities e") {
		t.Errorf("table not schema-qualified: %s", sql)
	}
	want := []string{`e."id"`, "AS status", `e."title"`, "AS published_at", `e."updated_at"`}
	last := -1
	for _, w := range want {
		i := strings.Index(sql, w)
		if i <= last {
			t.Fatalf("%q out of order or missing in %s", w, sql)
		}
		last = i
	}
	if strings.Count(sql, "CASE WHEN") != 2 || strings.Contains(sql, `e."status"`) || strings.Contains(sql, `e."published_at"`) {
		t.Errorf("only status and published_at are rewritten: %s", sql)
	}
	if !strings.Contains(sql, "e.status IN ('draft','scheduled') THEN 'published'") {
		t.Errorf("status rewrite missing: %s", sql)
	}
}

func TestPreviewSiteSourceMemo(t *testing.T) {
	p := &previewSiteSource{}
	calls := 0
	build := func() (any, error) { calls++; return calls, nil }
	a, _ := p.Memo("k", build)
	b, _ := p.Memo("k", build)
	if a != b || calls != 1 {
		t.Errorf("memo built %d times: %v %v", calls, a, b)
	}
}
