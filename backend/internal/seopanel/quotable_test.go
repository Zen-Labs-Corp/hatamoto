package seopanel

import "testing"

func TestScoreSentences(t *testing.T) {
	t.Parallel()
	long := "We " + joinN("word ", 34) + "end."
	tests := []struct {
		name, text, reason, phrase string
		quotable                   bool
	}{
		{"date year", "We opened in 2014 in a small hosted town.", ReasonDate, "", true},
		{"date month", "The release shipped in March after a long beta.", ReasonDate, "", true},
		{"number", "Support answers every ticket within 24 hours.", ReasonNumber, "", true},
		{"named", "The office is run by Maria Lopez in Lisbon.", ReasonNamed, "", true},
		{"definition", "A lockfile is a file that pins every dependency version.", ReasonDefinition, "", true},
		{"vague phrase", "We are a very popular company that offers many great solutions.", ReasonVague, "very", false},
		{"vague beats number", "We have very many customers in 12 countries.", ReasonVague, "very", false},
		{"vague short", "Great stuff here.", ReasonVague, "great", false},
		{"vague multi word", "The product has a lot of features for every team.", ReasonVague, "a lot of", false},
		{"too short", "It works well for us.", ReasonTooShort, "", false},
		{"too long", long, ReasonTooLong, "", false},
		{"no fact", "Our team cares about doing the right thing every day.", ReasonNoFact, "", false},
		{"germany is not many", "We moved to Germany last spring with the whole team.", ReasonNamed, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ScoreSentences(tt.text)
			if len(got) != 1 {
				t.Fatalf("got %d sentences, want 1: %+v", len(got), got)
			}
			s := got[0]
			if s.Reason != tt.reason || s.Quotable != tt.quotable || s.Phrase != tt.phrase {
				t.Errorf("got %+v, want reason=%q quotable=%v phrase=%q", s, tt.reason, tt.quotable, tt.phrase)
			}
		})
	}

	t.Run("empty and one word", func(t *testing.T) {
		t.Parallel()
		for _, in := range []string{"", "Hello.", "   "} {
			if got := ScoreSentences(in); len(got) != 0 {
				t.Errorf("%q: got %+v, want none", in, got)
			}
		}
	})
	t.Run("abbreviations do not split", func(t *testing.T) {
		t.Parallel()
		got := ScoreSentences("Dr. Smith wrote this guide, e.g. the intro part. It has 3 steps here today.")
		if len(got) != 2 {
			t.Fatalf("got %d sentences, want 2: %+v", len(got), got)
		}
	})
	t.Run("decimals do not split", func(t *testing.T) {
		t.Parallel()
		got := ScoreSentences("Price is 3.5 euros per unit here. Done well!")
		if len(got) != 2 || got[0].Text != "Price is 3.5 euros per unit here." {
			t.Fatalf("got %+v", got)
		}
	})
}

func joinN(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}
