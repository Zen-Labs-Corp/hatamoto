package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/seopanel"
)

const answerTwoParas = `<p>We opened in 2014 in a small town. We are a very popular company that offers many great solutions.</p><p>Our team grew to 40 people in March 2020.</p>`

func TestAnswerParas(t *testing.T) {
	t.Parallel()
	qa := seopanel.PageQuotability(answerTwoParas, "en")
	paras := answerParas(qa)
	if len(paras) != 2 {
		t.Fatalf("paras = %d, want 2: %+v", len(paras), paras)
	}
	var n int
	for _, p := range paras {
		n += len(p.Sentences)
	}
	if n != qa.Total {
		t.Errorf("sentences = %d, want %d", n, qa.Total)
	}
	if got := paras[0].Sentences[0].Text; got != qa.Sentences[0].Text {
		t.Errorf("first sentence = %q, want %q", got, qa.Sentences[0].Text)
	}
	for _, p := range paras {
		for i, s := range p.Sentences {
			src := qa.Sentences[0]
			for _, c := range qa.Sentences {
				if c.Text == s.Text {
					src = c
				}
			}
			wantKind, wantLabel := "warning", "Likely skipped"
			if src.Quotable {
				wantKind, wantLabel = "success", "Likely quoted"
			}
			if s.Kind != wantKind || s.Label != wantLabel || s.Why == "" {
				t.Errorf("sentence %d = %+v, want %s/%s with a reason", i, s, wantKind, wantLabel)
			}
		}
	}
	if got := answerParas(seopanel.PageQuotability("", "en")); len(got) != 0 {
		t.Errorf("empty body gave %+v", got)
	}
}

func TestReasonText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s    seopanel.Sentence
		want string
	}{
		{seopanel.Sentence{Reason: seopanel.ReasonNumber}, "Has a number"},
		{seopanel.Sentence{Reason: seopanel.ReasonDate}, "Has a date"},
		{seopanel.Sentence{Reason: seopanel.ReasonNamed}, "Names someone or something"},
		{seopanel.Sentence{Reason: seopanel.ReasonDefinition}, "Defines a term"},
		{seopanel.Sentence{Reason: seopanel.ReasonVague, Phrase: "very"}, `Vague: "very"`},
		{seopanel.Sentence{Reason: seopanel.ReasonTooShort}, "Too short to quote on its own"},
		{seopanel.Sentence{Reason: seopanel.ReasonTooLong}, "Too long to quote whole"},
		{seopanel.Sentence{Reason: seopanel.ReasonNoFact}, "No number, date or name"},
		{seopanel.Sentence{Reason: "other"}, ""},
	} {
		if got := reasonText(tc.s); got != tc.want {
			t.Errorf("reasonText(%q) = %q, want %q", tc.s.Reason, got, tc.want)
		}
	}
}

func TestAnswerFixes(t *testing.T) {
	t.Parallel()
	t.Run("vague phrase", func(t *testing.T) {
		t.Parallel()
		qa := seopanel.PageQuotability(answerTwoParas, "en")
		var phrase string
		for _, s := range qa.Sentences {
			if s.Reason == seopanel.ReasonVague {
				phrase = s.Phrase
			}
		}
		if phrase == "" {
			t.Fatalf("fixture has no vague sentence: %+v", qa.Sentences)
		}
		fixes := answerFixes(qa, answerTwoParas)
		if len(fixes) == 0 || !strings.HasPrefix(fixes[0], `Replace "`+phrase+`" with a number, a date or a name (`) {
			t.Errorf("fixes = %q", fixes)
		}
	})
	t.Run("direct answer", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("word ", 70)
		body := `<h2>What do we sell?</h2><p>` + long + `in 2014.</p>`
		fixes := answerFixes(seopanel.PageQuotability(body, "en"), body)
		want := ""
		for _, c := range seopanel.Build(seopanel.Input{Content: body, Mode: seopanel.ModeBody, NoKeyword: true, NoLLMs: true}).Answer {
			if c.ID == "direct-answers" && c.Status != seopanel.CheckPass {
				want = c.Message
			}
		}
		if want == "" {
			t.Fatal("fixture does not fail the direct-answers check")
		}
		if !contains(fixes, want) {
			t.Errorf("fixes %q miss %q", fixes, want)
		}
	})
	t.Run("no headings still asks for question headings", func(t *testing.T) {
		t.Parallel()
		// Documented: a page without a question heading always gets this line,
		// even when every sentence is quotable.
		body := `<p>We opened in 2014 in a small town called Leiden.</p>`
		qa := seopanel.PageQuotability(body, "en")
		if qa.Quotable != qa.Total {
			t.Fatalf("fixture is not all quotable: %+v", qa.Sentences)
		}
		fixes := answerFixes(qa, body)
		if len(fixes) == 0 || !strings.Contains(fixes[0], "subheading is phrased as a question") {
			t.Errorf("fixes = %q", fixes)
		}
	})
	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		if got := answerFixes(seopanel.PageQuotability("", "en"), ""); got != nil {
			t.Errorf("fixes = %q", got)
		}
		if got := answerFixes(seopanel.Quotability{}, answerTwoParas); got != nil {
			t.Errorf("unsupported fixes = %q", got)
		}
	})
	t.Run("cap", func(t *testing.T) {
		t.Parallel()
		qa := seopanel.Quotability{Supported: true, Total: 20}
		for _, p := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
			qa.Sentences = append(qa.Sentences, seopanel.Sentence{Reason: seopanel.ReasonVague, Phrase: p})
		}
		qa.Sentences = append(qa.Sentences,
			seopanel.Sentence{Reason: seopanel.ReasonTooLong}, seopanel.Sentence{Reason: seopanel.ReasonNoFact},
			seopanel.Sentence{Reason: seopanel.ReasonTooShort}, seopanel.Sentence{Reason: seopanel.ReasonTooShort})
		fixes := answerFixes(qa, "")
		if len(fixes) > maxAnswerFixes {
			t.Fatalf("fixes = %d", len(fixes))
		}
		wantStart := []string{`Replace "a"`, `Replace "b"`, `Replace "c"`, "Split 1 long sentence", "Add a number, a date or a name to 1 sentence that states no fact.", "Expand 2 very short sentences"}
		for i, w := range wantStart {
			if i >= len(fixes) || !strings.HasPrefix(fixes[i], w) {
				t.Errorf("fix %d = %q, want prefix %q", i, fixes, w)
			}
		}
	})
}
