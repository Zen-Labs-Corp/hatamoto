package seopanel

import (
	"slices"
	"strings"
	"testing"
	"time"
)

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
		{"definition not it", "It is a good idea to plan ahead every time.", ReasonNoFact, "", false},
		{"definition not there", "There is a reason we do things this way.", ReasonNoFact, "", false},
		{"definition not this", "This is the right thing to do for you.", ReasonNoFact, "", false},
		{"definition not that", "That is the way we like to work each day.", ReasonNoFact, "", false},
		{"means not this", "This means we can help you much faster now.", ReasonNoFact, "", false},
		{"curly I is not named", "Sometimes I’ve wondered about doing the right thing.", ReasonNoFact, "", false},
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
		if len(got) != 2 || got[0].Text != "Dr. Smith wrote this guide, e.g. the intro part." {
			t.Fatalf("got %+v, want 2 sentences", got)
		}
	})
	t.Run("split rules", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, text string
			want       []string
		}{
			{"a.m. and p.m.", "We open at 9 a.m. on weekdays and close at 6 p.m. on Fridays.",
				[]string{"We open at 9 a.m. on weekdays and close at 6 p.m. on Fridays."}},
			{"U.S.", "The U.S. economy grew by three percent last year.",
				[]string{"The U.S. economy grew by three percent last year."}},
			{"U.S. before a capital", "Our U.S. Customers get free shipping on every order.",
				[]string{"Our U.S. Customers get free shipping on every order."}},
			{"a.m. before a capital", "Open 9 a.m. Monday to Friday.",
				[]string{"Open 9 a.m. Monday to Friday."}},
			{"p.m. before a capital", "We close at 6 p.m. Friday for the weekend.",
				[]string{"We close at 6 p.m. Friday for the weekend."}},
			{"no.", "See no. 5 on the list for more details.",
				[]string{"See no. 5 on the list for more details."}},
			{"etc. ends a sentence", "She bought apples, pears, etc. Then we went home to rest.",
				[]string{"She bought apples, pears, etc.", "Then we went home to rest."}},
			{"initial ends a sentence", "Choose plan B. Next we set the date for it.",
				[]string{"Choose plan B.", "Next we set the date for it."}},
			{"initial in a name", "Dr. J. Smith wrote this guide for new users.",
				[]string{"Dr. J. Smith wrote this guide for new users."}},
			{"middle initial", "John F. Kennedy gave that speech in the city.",
				[]string{"John F. Kennedy gave that speech in the city."}},
		} {
			var got []string
			for _, s := range ScoreSentences(tt.text) {
				got = append(got, s.Text)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
			}
		}
	})
	t.Run("initial-dense text is linear", func(t *testing.T) {
		t.Parallel()
		start := time.Now()
		got := ScoreSentences(strings.Repeat("a. ", 200000))
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("took %v for 200000 initials, want linear time", d)
		}
		if len(got) != 1 {
			t.Errorf("got %d sentences, want 1", len(got))
		}
	})
	t.Run("capitalised initials are linear", func(t *testing.T) {
		t.Parallel()
		start := time.Now()
		got := ScoreSentences(strings.Repeat("J. ", 200000))
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("took %v for 200000 capitalised initials, want linear time", d)
		}
		if len(got) != 1 {
			t.Errorf("got %d sentences, want 1", len(got))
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

const quoteFixture = `<h2>When did we open in 2014?</h2>
<nav><p>Home. About us page link.</p></nav>
<script>var x = "We opened in 2014 here today.";</script>
<style>p { content: "We opened in 2014 here today."; }</style>
<p>We opened in 2014 in a small hosted town. Support answers every ticket within 24 hours.</p>
<p>Our team cares about doing the right thing every day.</p>`

func TestPageQuotability(t *testing.T) {
	t.Parallel()
	q := PageQuotability(quoteFixture, "en")
	if !q.Supported || q.Quotable != 2 || q.Total != 3 || len(q.Sentences) != 3 {
		t.Fatalf("got %+v", q)
	}
	if got := []int{q.Sentences[0].Para, q.Sentences[1].Para, q.Sentences[2].Para}; !slices.Equal(got, []int{0, 0, 1}) {
		t.Errorf("Para = %v, want [0 0 1]", got)
	}
	if pct, ok := q.Percent(); !ok || pct != 67 {
		t.Errorf("Percent = %d, %v; want 67, true", pct, ok)
	}

	for _, body := range []string{"", "<h2>Only a heading</h2>", "<nav><p>Home. About us page link.</p></nav>"} {
		q := PageQuotability(body, "en")
		if q.HasText() {
			t.Errorf("%q: HasText = true", body)
		}
		if pct, ok := q.Percent(); ok {
			t.Errorf("%q: Percent ok with %d", body, pct)
		}
	}

	for _, loc := range []string{"nl", "fr-FR", "es-MX"} {
		q := PageQuotability(quoteFixture, loc)
		if q.Supported || len(q.Sentences) != 0 || q.HasText() {
			t.Errorf("%s: got %+v, want unsupported", loc, q)
		}
	}
	for _, loc := range []string{"", "en", "en-GB", " EN-us "} {
		if q := PageQuotability(quoteFixture, loc); !q.Supported || q.Total != 3 {
			t.Errorf("%q: got %+v, want supported", loc, q)
		}
	}
}

func TestAnalyzeBodySkipsChrome(t *testing.T) {
	t.Parallel()
	st := scanBody(quoteFixture, "", true)
	if len(st.Paragraphs) != 2 {
		t.Errorf("Paragraphs = %q, want the 2 body paragraphs", st.Paragraphs)
	}
	if want := countWords("When did we open in 2014? We opened in 2014 in a small hosted town. Support answers every ticket within 24 hours. Our team cares about doing the right thing every day."); st.Words != want {
		t.Errorf("Words = %d, want %d", st.Words, want)
	}
}

func TestAnalyzeBodyKeepsNavLinks(t *testing.T) {
	t.Parallel()
	const body = `<nav><a href="/menu">Menu</a><img src="/l.png" alt="Logo"></nav><p>Read <a href="/more">more</a> here today.</p>`
	st := analyzeBody(body, "")
	if st.Internal != 2 || st.Images != 1 {
		t.Errorf("Internal = %d, Images = %d; want 2, 1 (nav counts for the SEO checks)", st.Internal, st.Images)
	}
	if st := scanBody(body, "", true); st.Words != 4 {
		t.Errorf("chrome-skipping Words = %d, want 4", st.Words)
	}
}
