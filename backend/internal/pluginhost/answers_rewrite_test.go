package pluginhost

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/core/internal/wasmhost"
	"hatamoto.dev/sdk"
)

const rewriteSentence = "Many customers use it."

func rewriteManifest(name, mode string, timeoutMS uint64) sdk.Manifest {
	m := sdk.Manifest{
		Name: name, Version: "0.1.0", SDK: "^0.37", RewriteProvider: true,
		Permissions: []string{sdk.PermAnswersRewrite},
		Config:      map[string]string{"mode": mode, "busy_ms": "5000"},
	}
	if timeoutMS > 0 {
		m.Limits.HookTimeoutsMS = map[string]uint64{sdk.AnswersRewriteF.Name: timeoutMS}
	}
	return m
}

var rewriteIn = sdk.AnswersRewriteValue{
	Locale:    "en",
	Sentences: []sdk.RewriteSentence{{ID: "s1", Text: rewriteSentence, Reason: "vague", Phrase: "many"}},
}

// loadRewrite loads the answersrewrite plugin under name; with grant it also
// holds answers.rewrite.
func (r *commentRig) loadRewrite(t *testing.T, m sdk.Manifest, grant bool) {
	t.Helper()
	if st := r.rt.Load(context.Background(), m, plugintest.Build(t, "answersrewrite")); !st.Loaded {
		t.Fatalf("%s not loaded: %s", m.Name, st.Error)
	}
	if grant {
		r.grantTo(t, m.Name, sdk.PermAnswersRewrite)
	}
}

func TestAnswersRewrite_Gating(t *testing.T) {
	t.Run("not granted", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadRewrite(t, rewriteManifest("rewriter", "busy", 0), false)
		if _, n := r.rt.RewriteSource(); n != 0 {
			t.Fatalf("RewriteSource n = %d, want 0", n)
		}
		if got := r.rt.RewriteUngranted(); got != "rewriter" {
			t.Fatalf("RewriteUngranted = %q, want rewriter", got)
		}
		if _, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn); !errors.Is(err, ErrNoRewriteSource) {
			t.Fatalf("err = %v, want ErrNoRewriteSource", err)
		}
		r.grantTo(t, "rewriter", sdk.PermAnswersRewrite)
		if got := r.rt.RewriteUngranted(); got != "" {
			t.Fatalf("RewriteUngranted after the grant = %q, want none", got)
		}
	})
	t.Run("not a provider", func(t *testing.T) {
		r := newCommentRig(t)
		m := rewriteManifest("rewriter", "busy", 0)
		m.RewriteProvider = false
		r.loadRewrite(t, m, true)
		start := time.Now()
		if _, n := r.rt.RewriteSource(); n != 0 {
			t.Fatalf("RewriteSource n = %d, want 0", n)
		}
		if _, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn); !errors.Is(err, ErrNoRewriteSource) {
			t.Fatalf("err = %v, want ErrNoRewriteSource", err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Fatalf("took %v: the guest was called", d)
		}
	})
	t.Run("provider", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadRewrite(t, rewriteManifest("rewriter", "echo", 0), true)
		info, n := r.rt.RewriteSource()
		if n != 1 || info.Plugin != "rewriter" || info.SDK != "^0.37" {
			t.Fatalf("RewriteSource = %+v, %d", info, n)
		}
		got, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn)
		if err != nil {
			t.Fatal(err)
		}
		want := []sdk.RewriteText{{ID: "s1", Text: "Rewritten: " + rewriteSentence}}
		if !slices.Equal(got, want) {
			t.Fatalf("rewrites = %+v, want %+v", got, want)
		}
	})
}

func TestAnswersRewrite_TwoProviders(t *testing.T) {
	r := newCommentRig(t)
	r.loadRewrite(t, rewriteManifest("rewriter-a", "busy", 0), true)
	r.loadRewrite(t, rewriteManifest("rewriter-b", "busy", 0), true)
	if _, n := r.rt.RewriteSource(); n != 2 {
		t.Fatalf("RewriteSource n = %d, want 2", n)
	}
	start := time.Now()
	for _, name := range []string{"rewriter-a", "rewriter-b"} {
		if _, err := r.rt.Rewrite(context.Background(), name, rewriteIn); !errors.Is(err, ErrNoRewriteSource) {
			t.Fatalf("%s: err = %v, want ErrNoRewriteSource", name, err)
		}
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v: a plugin was called", d)
	}
}

// The page named rewriter-a; by the press only rewriter-b is the provider. The
// press must not send the sentences to b.
func TestAnswersRewrite_NamedPluginOnly(t *testing.T) {
	r := newCommentRig(t)
	r.loadRewrite(t, rewriteManifest("rewriter-a", "busy", 0), false)
	r.loadRewrite(t, rewriteManifest("rewriter-b", "busy", 0), true)
	if info, n := r.rt.RewriteSource(); n != 1 || info.Plugin != "rewriter-b" {
		t.Fatalf("RewriteSource = %+v, %d", info, n)
	}
	start := time.Now()
	if _, err := r.rt.Rewrite(context.Background(), "rewriter-a", rewriteIn); !errors.Is(err, ErrNoRewriteSource) {
		t.Fatalf("err = %v, want ErrNoRewriteSource", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v: rewriter-b was called", d)
	}
}

func TestAnswersRewrite_FailClosed(t *testing.T) {
	cases := []struct {
		name, mode string
		timeoutMS  uint64
	}{
		{"error", "error", 0},
		{"trap", "trap", 0},
		{"empty", "empty", 0},
		{"oversize", "oversize", 0},
		{"not json", "raw-text", 0},
		{"wrong type", "raw-type", 0},
		{"too many elements", "raw-many", 0},
		{"too deep", "raw-deep", 0},
		{"timeout", "busy", 1000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newCommentRig(t)
			m := rewriteManifest("rewriter", tc.mode, tc.timeoutMS)
			m.Config["busy_ms"] = "3000"
			r.loadRewrite(t, m, true)
			got, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn)
			if !errors.Is(err, ErrRewriteFailed) || got != nil {
				t.Fatalf("Rewrite = %+v, %v; want ErrRewriteFailed and no rewrites", got, err)
			}
			if strings.Contains(r.logs.String(), rewriteSentence) {
				t.Fatalf("the sentence was logged:\n%s", r.logs.String())
			}
		})
	}

	t.Run("breaker", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadRewrite(t, rewriteManifest("rewriter", "trap", 0), true)
		// A trapping guest is called (and fails as a plugin error) until the
		// breaker opens; from then on the call fails with ErrCircuitOpen
		// without running the guest.
		opened := false
		for i := range 8 {
			got, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn)
			if !errors.Is(err, ErrRewriteFailed) || got != nil {
				t.Fatalf("Rewrite = %+v, %v; want ErrRewriteFailed and no rewrites", got, err)
			}
			if errors.Is(err, wasmhost.ErrCircuitOpen) {
				if i == 0 {
					t.Fatal("the breaker was open before any failure")
				}
				opened = true
				break
			}
		}
		if !opened {
			t.Fatalf("the breaker never opened:\n%s", r.logs.String())
		}
		if strings.Contains(r.logs.String(), rewriteSentence) {
			t.Fatalf("the sentence was logged:\n%s", r.logs.String())
		}
	})
}

// A plugin error that quotes the sentences reaches neither the log nor the
// returned error.
func TestAnswersRewrite_ErrorTextStaysOut(t *testing.T) {
	r := newCommentRig(t)
	r.loadRewrite(t, rewriteManifest("rewriter", "error-echo", 0), true)
	_, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn)
	if !errors.Is(err, ErrRewriteFailed) {
		t.Fatalf("err = %v, want ErrRewriteFailed", err)
	}
	if strings.Contains(err.Error(), rewriteSentence) {
		t.Fatalf("the sentence is in the error: %v", err)
	}
	if !strings.Contains(r.logs.String(), "answers.rewrite: failed") {
		t.Fatalf("the failure was not logged:\n%s", r.logs.String())
	}
	if strings.Contains(r.logs.String(), rewriteSentence) {
		t.Fatalf("the sentence was logged:\n%s", r.logs.String())
	}
}

func TestAnswersRewrite_InputLimits(t *testing.T) {
	many := make([]sdk.RewriteSentence, sdk.MaxRewriteSentences+1)
	for i := range many {
		many[i] = sdk.RewriteSentence{ID: "s" + string(rune('a'+i)), Text: "Text."}
	}
	cases := map[string][]sdk.RewriteSentence{
		"too many":    many,
		"none":        nil,
		"too long":    {{ID: "s1", Text: strings.Repeat("a", sdk.MaxRewriteSentenceBytes+1)}},
		"empty text":  {{ID: "s1"}},
		"empty id":    {{Text: "Text."}},
		"repeated id": {{ID: "s1", Text: "One."}, {ID: "s1", Text: "Two."}},
	}
	for name, sentences := range cases {
		t.Run(name, func(t *testing.T) {
			r := newCommentRig(t)
			r.loadRewrite(t, rewriteManifest("rewriter", "busy", 0), true)
			start := time.Now()
			_, err := r.rt.Rewrite(context.Background(), "rewriter", sdk.AnswersRewriteValue{Locale: "en", Sentences: sentences})
			if !errors.Is(err, ErrRewriteInput) {
				t.Fatalf("err = %v, want ErrRewriteInput", err)
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Fatalf("took %v: the guest was called", d)
			}
		})
	}
	t.Run("at the limits", func(t *testing.T) {
		in := make([]sdk.RewriteSentence, sdk.MaxRewriteSentences)
		for i := range in {
			in[i] = sdk.RewriteSentence{ID: "s" + string(rune('a'+i)), Text: strings.Repeat("a", sdk.MaxRewriteSentenceBytes)}
		}
		if !validRewriteInput(sdk.AnswersRewriteValue{Sentences: in}) {
			t.Fatal("20 sentences of 600 bytes were refused")
		}
	})
}

func TestAnswersRewriteFilter_SendsOnlyInput(t *testing.T) {
	r := &Runtime{}
	var seen sdk.AnswersRewriteValue
	fake := func(_ context.Context, v any) (any, error) {
		seen = v.(sdk.AnswersRewriteValue)
		return sdk.AnswersRewriteValue{Rewrites: []sdk.RewriteText{{ID: "s1", Text: "Better."}}}, nil
	}
	in := rewriteIn
	in.Rewrites = []sdk.RewriteText{{ID: "s1", Text: "Planted."}}
	out, err := r.answersRewriteFilter(sdk.Manifest{Name: "rewriter"}, fake)(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Rewrites != nil || seen.Locale != "en" || !slices.Equal(seen.Sentences, rewriteIn.Sentences) {
		t.Fatalf("the plugin saw %+v", seen)
	}
	if got := out.(sdk.AnswersRewriteValue); !slices.Equal(got.Rewrites, []sdk.RewriteText{{ID: "s1", Text: "Better."}}) {
		t.Fatalf("rewrites = %+v", got.Rewrites)
	}
}

func TestAnswersRewriteFilter_Sanitise(t *testing.T) {
	r := &Runtime{}
	in := sdk.AnswersRewriteValue{Locale: "nl", Sentences: []sdk.RewriteSentence{
		{ID: "s1", Text: "One."}, {ID: "s2", Text: "Two."}, {ID: "s3", Text: "Same sentence."}, {ID: "s4", Text: "Four."}, {ID: "s5", Text: "Five."},
	}}
	answer := []sdk.RewriteText{
		{ID: "zz", Text: "Not asked for."},
		{ID: "s1", Text: "A one."},
		{ID: "s1", Text: "A two."},
		{ID: "s2", Text: "\x00\x07Line\none \t  two\x1b  \xff"},
		{ID: "s3", Text: "Same   sentence."},
		{ID: "s4", Text: "See <a href=\"https://other.example/\">here</a> & <b>now</b>."},
		{ID: "s5", Text: " \x00 \n"},
	}
	fake := func(context.Context, any) (any, error) { return sdk.AnswersRewriteValue{Rewrites: answer}, nil }
	out, err := r.answersRewriteFilter(sdk.Manifest{Name: "rewriter"}, fake)(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	want := []sdk.RewriteText{
		{ID: "s1", Text: "A one."},
		{ID: "s2", Text: "Line one two"},
		{ID: "s4", Text: "See <a href=\"https://other.example/\">here</a> & <b>now</b>."},
	}
	got := out.(sdk.AnswersRewriteValue).Rewrites
	if !slices.Equal(got, want) {
		t.Fatalf("rewrites = %q, want %q", got, want)
	}
	for _, rw := range got {
		if !utf8.ValidString(rw.Text) {
			t.Fatalf("invalid UTF-8 in %q", rw.Text)
		}
	}

	t.Run("nothing usable", func(t *testing.T) {
		fake := func(context.Context, any) (any, error) {
			return sdk.AnswersRewriteValue{Rewrites: []sdk.RewriteText{{ID: "s3", Text: "Same sentence."}, {ID: "zz", Text: "x"}}}, nil
		}
		if _, err := r.answersRewriteFilter(sdk.Manifest{Name: "rewriter"}, fake)(context.Background(), in); err == nil {
			t.Fatal("an answer without a usable rewrite was accepted")
		}
	})
	t.Run("oversize", func(t *testing.T) {
		fake := func(context.Context, any) (any, error) {
			return sdk.AnswersRewriteValue{Rewrites: []sdk.RewriteText{{ID: "s1", Text: "Fine."}, {ID: "zz", Text: strings.Repeat("a", sdk.MaxRewriteTextBytes+1)}}}, nil
		}
		if _, err := r.answersRewriteFilter(sdk.Manifest{Name: "rewriter"}, fake)(context.Background(), in); err == nil {
			t.Fatal("an answer with an oversize rewrite was accepted")
		}
	})
}

// A guest the real runtime lets run: the noisy answer through the whole chain.
func TestAnswersRewrite_Noisy(t *testing.T) {
	r := newCommentRig(t)
	r.loadRewrite(t, rewriteManifest("rewriter", "noisy", 0), true)
	in := sdk.AnswersRewriteValue{Locale: "fr-FR", Sentences: []sdk.RewriteSentence{
		{ID: "a", Text: "One."}, {ID: "b", Text: "Two."}, {ID: "c", Text: "Three."}, {ID: "d", Text: "Four."},
	}}
	got, err := r.rt.Rewrite(context.Background(), "rewriter", in)
	if err != nil {
		t.Fatal(err)
	}
	want := []sdk.RewriteText{
		{ID: "a", Text: "A one."},
		{ID: "b", Text: "Line one two"},
		{ID: "d", Text: "See <a href=\"https://other.example/\">here</a> & <b>now</b>."},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rewrites = %q, want %q", got, want)
	}
}

// 12 s of guest time under a 15 s key: the wasmhost backstop must not cut it
// at sdk.MaxTimeoutMS.
func TestAnswersRewrite_LongTimeout(t *testing.T) {
	r := newCommentRig(t)
	m := rewriteManifest("rewriter", "busy", 15000)
	m.Config["busy_ms"] = "12000"
	r.loadRewrite(t, m, true)
	got, err := r.rt.Rewrite(context.Background(), "rewriter", rewriteIn)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "s1" {
		t.Fatalf("rewrites = %+v", got)
	}
}

// Malformed provider output is refused by decodeOutput itself, before the
// wrapper sees a value.
func TestDecodeOutput_AnswersRewriteMalformed(t *testing.T) {
	in, err := jsonx.MarshalPinned(rewriteIn)
	if err != nil {
		t.Fatal(err)
	}
	many := `{"rewrites":[` + strings.TrimSuffix(strings.Repeat(`{"id":"s1","text":"A."},`, 65), ",") + `]}`
	for name, out := range map[string]string{
		"not json":          "rewrites: not json",
		"wrong type":        `{"rewrites":"x"}`,
		"too many elements": many,
		"too deep":          `{"rewrites":[[[[[[]]]]]]}`,
	} {
		if _, err := decodeOutput(rewriteIn, in, []byte(out)); err == nil {
			t.Errorf("%s: decodeOutput accepted %.40q", name, out)
		}
	}
	good := `{"rewrites":[{"id":"s1","text":"A."}]}`
	if _, err := decodeOutput(rewriteIn, in, []byte(good)); err != nil {
		t.Errorf("a good answer was refused: %v", err)
	}
}

func TestCleanRewriteTextDropsFormatChars(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"rtl override", "a\u202Eb", "ab"},
		{"zero width space", "a\u200Bb", "ab"},
		{"isolate", "a\u2066b\u2069", "ab"},
		{"bom", "\uFEFFab", "ab"},
		{"zwnj kept", "می\u200Cخواهم", "می\u200Cخواهم"},
		{"zwj kept", "👩\u200D💻", "👩\u200D💻"},
		{"plain kept", "Don\u2019t panic, café", "Don\u2019t panic, café"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanRewriteText(tc.in); got != tc.want {
				t.Fatalf("cleanRewriteText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
