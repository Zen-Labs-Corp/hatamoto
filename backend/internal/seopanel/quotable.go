package seopanel

import (
	"slices"
	"strings"
	"unicode"
)

// quoteRules holds every threshold and phrase list of the quotability score.
// The score is a rule-based estimate, not a prediction of what any product
// will quote.
var quoteRules = struct {
	MinWords, MaxWords int
	// Vague are whole-word, case-insensitive words and phrases that make a
	// sentence unquotable.
	Vague []string
	// Months are capitalised month names that mark a date.
	Months []string
	// Abbrev are tokens whose trailing dot never ends a sentence.
	Abbrev []string
	// FinalAbbrev are tokens whose trailing dot ends a sentence only when the
	// next word is capitalised ("... pears, etc. Then we ...").
	FinalAbbrev []string
	// DefinitionVerbs follow the subject of a definition ("X is a Y").
	DefinitionVerbs []string
	// NotSubjects are pronouns and dummy subjects: a sentence that starts with
	// one is not a definition ("It is a good idea", "This means we can").
	NotSubjects []string
}{
	MinWords: 6,
	MaxWords: 35,
	Vague: []string{
		"very", "really", "many", "great", "best", "amazing", "world-class",
		"leading", "innovative", "solutions", "cutting-edge", "state-of-the-art",
		"high quality", "top-notch", "popular", "a lot of", "lots of",
		"various", "numerous",
	},
	Months: []string{
		"January", "February", "March", "April", "May", "June", "July",
		"August", "September", "October", "November", "December",
	},
	Abbrev:          []string{"e.g.", "i.e.", "mr.", "mrs.", "ms.", "dr.", "vs.", "st.", "no.", "approx.", "u.s.", "a.m.", "p.m."},
	FinalAbbrev:     []string{"etc."},
	DefinitionVerbs: []string{"is a", "is an", "is the", "are a", "are the", "means"},
	NotSubjects: []string{
		"it", "this", "that", "there", "these", "those", "he", "she", "they",
		"we", "you", "which", "what", "here",
	},
}

// Reason codes of a scored sentence. The strings are stable.
const (
	ReasonNumber     = "number"
	ReasonDate       = "date"
	ReasonNamed      = "named"
	ReasonDefinition = "definition"
	ReasonVague      = "vague"
	ReasonTooShort   = "too-short"
	ReasonTooLong    = "too-long"
	ReasonNoFact     = "no-fact"
)

// Sentence is one scored sentence.
type Sentence struct {
	Text     string
	Quotable bool
	Reason   string // one of the Reason* codes
	Phrase   string // the vague phrase that matched, "" otherwise
	Para     int    // index of the source paragraph, counted over paragraphs with text
}

// ScoreSentences splits plain text into sentences and scores each one. The
// result is an estimate of how quotable a sentence is. Empty text gives nil.
func ScoreSentences(text string) []Sentence {
	var out []Sentence
	for _, s := range splitSentences(text) {
		out = append(out, classify(s))
	}
	return out
}

// splitSentences splits after ".", "!" and "?" (plus closing quotes and
// brackets) followed by whitespace or the end of the text. A dot after an
// abbreviation or a single-letter initial ends a sentence by these rules:
//   - the next word starts with a lowercase letter: never;
//   - Abbrev ("Dr.", "e.g.", "no.", "U.S.", "a.m."): never;
//   - FinalAbbrev ("etc."): when the next word is capitalised;
//   - an initial ("J."): when the next word is capitalised and the word
//     before the initial is lowercase ("choose plan B. Next", but not
//     "John F. Kennedy" or "Dr. J. Smith").
//
// Fragments under two words are dropped.
func splitSentences(text string) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); countWords(s) >= 2 {
			out = append(out, s)
		}
	}
	rs := []rune(text)
	start := 0
	for i := 0; i < len(rs); i++ {
		if rs[i] != '.' && rs[i] != '!' && rs[i] != '?' {
			continue
		}
		end := i + 1
		for end < len(rs) && strings.ContainsRune(`.!?"')]”’`, rs[end]) {
			end++
		}
		if end < len(rs) && !unicode.IsSpace(rs[end]) {
			i = end - 1
			continue
		}
		if rs[i] == '.' && end == i+1 && !dotEndsSentence(rs[start:end], rs[end:]) {
			continue
		}
		add(string(rs[start:end]))
		start = end
		i = end - 1
	}
	add(string(rs[start:]))
	return out
}

// lastToken returns the last space-separated token of rs, without leading
// opening quotes or brackets, and the index where the token starts. It scans
// back from the end, so the cost is the token length, not that of rs.
func lastToken(rs []rune) (string, int) {
	i := len(rs)
	for i > 0 && !unicode.IsSpace(rs[i-1]) {
		i--
	}
	return strings.TrimLeft(string(rs[i:]), `("'“‘[`), i
}

// dotEndsSentence decides whether the "." that ends prefix ends a sentence;
// rest is the text after it. See splitSentences for the rules.
func dotEndsSentence(prefix, rest []rune) bool {
	tok, at := lastToken(prefix)
	low := strings.ToLower(tok)
	never := slices.Contains(quoteRules.Abbrev, low)
	final := slices.Contains(quoteRules.FinalAbbrev, low)
	r := []rune(tok)
	initial := len(r) == 2 && unicode.IsLetter(r[0]) && r[1] == '.'
	if !never && !final && !initial {
		return true
	}
	next := slices.IndexFunc(rest, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	if next < 0 {
		return true
	}
	upper := unicode.IsUpper(rest[next])
	switch {
	case unicode.IsLower(rest[next]), never:
		return false
	case final:
		return upper
	}
	head := prefix[:at]
	for len(head) > 0 && unicode.IsSpace(head[len(head)-1]) {
		head = head[:len(head)-1]
	}
	before, _ := lastToken(head)
	b := []rune(before)
	return upper && len(b) > 0 && unicode.IsLower(b[0])
}

// tokens lowercases s and splits it on runs of characters that are not
// letters, digits or hyphens.
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-'
	})
}

// findPhrase returns the index in toks where the space-separated phrase
// starts, or -1.
func findPhrase(toks []string, phrase string) int {
	p := strings.Fields(phrase)
	for i := 0; i+len(p) <= len(toks); i++ {
		if slices.Equal(toks[i:i+len(p)], p) {
			return i
		}
	}
	return -1
}

// classify scores one sentence. The first matching rule wins: vague,
// too-short, too-long, date, number, definition, named, no-fact.
func classify(s string) Sentence {
	res := Sentence{Text: s}
	toks := tokens(s)
	for _, v := range quoteRules.Vague {
		if findPhrase(toks, v) >= 0 {
			res.Reason, res.Phrase = ReasonVague, v
			return res
		}
	}
	words := strings.Fields(s)
	switch n := len(words); {
	case n < quoteRules.MinWords:
		res.Reason = ReasonTooShort
		return res
	case n > quoteRules.MaxWords:
		res.Reason = ReasonTooLong
		return res
	}
	switch {
	case hasDate(words, toks):
		res.Reason = ReasonDate
	case strings.ContainsFunc(s, unicode.IsDigit):
		res.Reason = ReasonNumber
	case hasDefinition(toks):
		res.Reason = ReasonDefinition
	case hasNamed(words):
		res.Reason = ReasonNamed
	default:
		res.Reason = ReasonNoFact
		return res
	}
	res.Quotable = true
	return res
}

// hasDate reports a month name after the first word or a year from 1000 to 2999.
func hasDate(words, toks []string) bool {
	for i, w := range words {
		if i > 0 && slices.Contains(quoteRules.Months, strings.TrimFunc(w, notLetter)) {
			return true
		}
	}
	for _, t := range toks {
		if len(t) == 4 && (t[0] == '1' || t[0] == '2') && strings.Trim(t, "0123456789") == "" {
			return true
		}
	}
	return false
}

// hasDefinition reports a definition verb after a subject of one to six words.
// A pronoun or dummy subject ("It is a ...") is not a definition.
func hasDefinition(toks []string) bool {
	if len(toks) == 0 || slices.Contains(quoteRules.NotSubjects, toks[0]) {
		return false
	}
	for _, v := range quoteRules.DefinitionVerbs {
		if i := findPhrase(toks, v); i >= 1 && i <= 6 {
			return true
		}
	}
	return false
}

// hasNamed reports a capitalised word after the first word, other than "I".
func hasNamed(words []string) bool {
	for i, w := range words {
		w = strings.TrimFunc(w, notLetter)
		if i == 0 || w == "" || w == "I" || strings.HasPrefix(w, "I'") || strings.HasPrefix(w, "I’") {
			continue
		}
		if unicode.IsUpper([]rune(w)[0]) {
			return true
		}
	}
	return false
}

func notLetter(r rune) bool { return !unicode.IsLetter(r) }

// Quotability is the quotability estimate of one page body.
type Quotability struct {
	Supported       bool       // false: the locale is not English and nothing was scored
	Sentences       []Sentence // in body order, paragraph by paragraph
	Quotable, Total int
}

// HasText reports whether any sentence was scored.
func (q Quotability) HasText() bool { return q.Supported && q.Total > 0 }

// Percent is the share of quotable sentences, rounded half up. ok is false
// when there is no scored text, so callers never show "0%" for an empty page.
func (q Quotability) Percent() (pct int, ok bool) {
	if !q.HasText() {
		return 0, false
	}
	return (q.Quotable*100 + q.Total/2) / q.Total, true
}

// englishLocale reports whether the primary subtag of a BCP 47 tag is "en".
// The empty locale counts as English.
func englishLocale(locale string) bool {
	l := strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(l, "-_"); i >= 0 {
		l = l[:i]
	}
	return l == "" || l == "en"
}

// PageQuotability scores the paragraphs of a body's HTML; headings, nav,
// scripts and styles are not scored. The empty locale counts as English:
// callers pass the entity's locale resolved to the site language.
func PageQuotability(bodyHTML, locale string) Quotability {
	if !englishLocale(locale) {
		return Quotability{}
	}
	q := Quotability{Supported: true}
	for i, p := range scanBody(bodyHTML, "", true).Paragraphs {
		for _, s := range ScoreSentences(p) {
			s.Para = i
			q.Sentences = append(q.Sentences, s)
			q.Total++
			if s.Quotable {
				q.Quotable++
			}
		}
	}
	return q
}
