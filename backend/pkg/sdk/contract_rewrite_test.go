package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestContractRewriteNames pins the name, export and permission of answers.rewrite.
func TestContractRewriteNames(t *testing.T) {
	if AnswersRewriteF.Name != "answers.rewrite" || AnswersRewriteF.Export() != "filter_answers_rewrite" {
		t.Errorf("filter = %q, %q", AnswersRewriteF.Name, AnswersRewriteF.Export())
	}
	if !slices.Contains(FilterNames, AnswersRewriteF.Name) {
		t.Error("answers.rewrite is not in FilterNames")
	}
	if PermAnswersRewrite != "answers.rewrite" || !slices.Contains(Permissions, PermAnswersRewrite) {
		t.Errorf("permission = %q", PermAnswersRewrite)
	}
}

func TestContractRewriteJSON(t *testing.T) {
	v := AnswersRewriteValue{Locale: "en", Sentences: []RewriteSentence{{ID: "s3", Text: "Many customers use it.", Reason: "vague", Phrase: "many"}}}
	b, err := jsonv2.Marshal(v, jsonv2.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"locale":"en","sentences":[{"id":"s3","text":"Many customers use it.","reason":"vague","phrase":"many"}]}`
	if string(b) != want {
		t.Errorf("in = %s", b)
	}
	v.Rewrites = []RewriteText{{ID: "s3", Text: "Most customers use it."}}
	b, err = jsonv2.Marshal(v, jsonv2.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	want = `{"locale":"en","sentences":[{"id":"s3","text":"Many customers use it.","reason":"vague","phrase":"many"}],"rewrites":[{"id":"s3","text":"Most customers use it."}]}`
	if string(b) != want {
		t.Errorf("out = %s", b)
	}
}

func TestContractRewriteValidate(t *testing.T) {
	mk := func(rng string, provider, perm bool, key string, ms uint64) Manifest {
		m := Manifest{Name: "rewriter", Version: "0.1.0", SDK: rng, RewriteProvider: provider}
		if perm {
			m.Permissions = []Permission{PermAnswersRewrite}
		}
		if key != "" {
			m.Limits.HookTimeoutsMS = map[string]uint64{key: ms}
		}
		return m
	}
	if err := mk("^0.37", true, false, "", 0).Validate(); err == nil || !strings.Contains(err.Error(), "needs the") {
		t.Errorf("provider without permission: err = %v", err)
	}
	for _, rng := range []string{"^0.36", "^0.32", ">=0.30 <1"} {
		for name, m := range map[string]Manifest{
			"field": mk(rng, true, true, "", 0),
			"perm":  mk(rng, false, true, "", 0),
			"key":   mk(rng, false, false, "answers.rewrite", 1000),
		} {
			if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "^0.37") {
				t.Errorf("%s with %s: err = %v", rng, name, err)
			}
		}
	}
	for name, m := range map[string]Manifest{
		"provider": mk("^0.37", true, true, "", 0),
		"perm":     mk("^0.37", false, true, "", 0),
		"1":        mk("^0.37", true, true, "answers.rewrite", 1),
		"45000":    mk("^0.37", true, true, "answers.rewrite", 45000),
	} {
		if err := m.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := mk("^0.37", true, true, "answers.rewrite", 45001).Validate(); err == nil {
		t.Error("45001 accepted")
	}
	if err := mk("^0.37", false, false, "render.page", 10001).Validate(); err == nil {
		t.Error("render.page 10001 accepted")
	}
}

func TestContractRewriteTimeout(t *testing.T) {
	m := Manifest{}
	if got := m.HookTimeout("filter_answers_rewrite"); got != 20*time.Second {
		t.Errorf("default = %v", got)
	}
	if got := m.HookTimeout("filter_render_page"); got != 250*time.Millisecond {
		t.Errorf("other filter = %v", got)
	}
	m.Limits.HookTimeoutsMS = map[string]uint64{"answers.rewrite": 30000}
	if got := m.HookTimeout("filter_answers_rewrite"); got != 30*time.Second {
		t.Errorf("override = %v", got)
	}
}
