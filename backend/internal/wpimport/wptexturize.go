package wpimport

import (
	"strings"
)

// Private markers used while one text token is rewritten. They start with NUL,
// which texturize removes from its input first, so text cannot forge them.
const (
	txApos  = "\x00a" // apostrophe
	txOpenS = "\x00s" // opening single quote
	txOpenD = "\x00q" // opening double quote
)

var (
	txCockney = [...]string{"'tain't", "'twere", "'twas", "'tis", "'twill", "'til", "'bout", "'nuff", "'round", "'cause", "'em"}
	txMulRe   = lazyRe(`(\b(?:0[\d.,]+|[1-9][\d.,]*))x(\d[\d.,]*\b)`)
	// txIgnoredTags are the elements whose content texturize leaves alone.
	txIgnoredTags = [...]string{"pre", "code", "kbd", "style", "script", "tt"}
)

// texturize gives the text of a classic-editor body the typography WordPress
// shows: curly quotes and apostrophes, primes, en and em dashes, ellipsis and
// the multiplication sign. Markup, code-like elements and shortcodes are left
// as they are.
func texturize(s string) string {
	if s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x00", "\uFFFD")
	var (
		b     strings.Builder
		tags  []string // open ignored elements
		codes int      // open [code] shortcodes
		text  int      // start of the pending text token

		missing = map[string]bool{} // closers that no longer occur
	)
	flush := func(end int) {
		t := s[text:end]
		if len(tags) == 0 && codes == 0 && strings.TrimSpace(t) != "" {
			t = txLines(t)
		}
		b.WriteString(t)
	}
	for i := 0; i < len(s); {
		switch s[i] {
		case '<':
			n := 0
			if !missing[txCloser(s[i:])] {
				n = txTagLen(s[i:])
			}
			if n == 0 {
				// No closer: WordPress treats the "<" as text. A closer missing
				// here is missing further on too, which keeps the scan linear.
				missing[txCloser(s[i:])] = true
				i++
				continue
			}
			flush(i)
			txTrack(s[i:i+n], &tags)
			b.WriteString(s[i : i+n])
			i += n
			text = i
		case '[':
			n, name, closing, escaped := txShortcode(s[i:])
			if n == 0 {
				i++
				continue
			}
			flush(i)
			if !escaped && name == "code" {
				if closing {
					codes = max(codes-1, 0)
				} else {
					codes++
				}
			}
			b.WriteString(s[i : i+n])
			i += n
			text = i
		default:
			i++
		}
	}
	flush(len(s))
	return b.String()
}

// txLines texturizes t except for the lines that are one bare http(s) URL.
// WordPress embeds such a line before it texturizes, so the URL keeps its
// dashes and quotes; the text around it is texturized as separate runs.
func txLines(t string) string {
	var b strings.Builder
	run := 0 // start of the pending text run
	for i := 0; i < len(t); {
		end := strings.IndexByte(t[i:], '\n')
		if end < 0 {
			end = len(t)
		} else {
			end += i
		}
		if line := strings.TrimSpace(t[i:end]); (strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://")) && !strings.ContainsAny(line, " \t") {
			b.WriteString(txText(t[run:i]))
			b.WriteString(t[i:end])
			run = end
		}
		i = end + 1
	}
	b.WriteString(txText(t[run:]))
	return b.String()
}

// txCloser is what ends the comment or tag at the start of s.
func txCloser(s string) string {
	if strings.HasPrefix(s, "<!--") {
		return "-->"
	}
	return ">"
}

// txTagLen is the length of the comment or tag at the start of s: up to and
// including the closing "-->" or ">", or 0 when there is none.
func txTagLen(s string) int {
	closer := txCloser(s)
	if j := strings.Index(s, closer); j >= 0 {
		return j + len(closer)
	}
	return 0
}

// txTrack pushes an opening ignored tag and pops a matching closing one.
func txTrack(tag string, stack *[]string) {
	name := tag[1:]
	closing := strings.HasPrefix(name, "/")
	if closing {
		name = name[1:]
	}
	end := 0
	for end < len(name) && (name[end] >= 'a' && name[end] <= 'z' || name[end] >= 'A' && name[end] <= 'Z') {
		end++
	}
	if end < len(name) && !strings.ContainsRune(" \t\r\n/>", rune(name[end])) {
		return
	}
	name = name[:end]
	for _, t := range txIgnoredTags {
		if !strings.EqualFold(name, t) {
			continue
		}
		switch {
		case !closing:
			*stack = append(*stack, t)
		case len(*stack) > 0 && (*stack)[len(*stack)-1] == t:
			*stack = (*stack)[:len(*stack)-1]
		}
		return
	}
}

// txShortcode parses a shortcode token at the start of s: "[name attrs]",
// "[/name]" or the escaped "[[name attrs]]". It returns its length, or 0 when
// s does not start with one. Any bracket inside ends the attempt, so a failed
// attempt never reads past the next bracket and the scan stays linear.
func txShortcode(s string) (n int, name string, closing, escaped bool) {
	i := 1
	switch {
	case strings.HasPrefix(s[i:], "["):
		escaped = true
		i++
	case strings.HasPrefix(s[i:], "/"):
		closing = true
		i++
	}
	start := i
	if i >= len(s) || !(s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z') {
		return 0, "", false, false
	}
	for i < len(s) && (s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9' || s[i] == '_' || s[i] == '-') {
		i++
	}
	name = s[start:i]
	if i >= len(s) || !strings.ContainsRune(" \t\r\n]/", rune(s[i])) {
		return 0, "", false, false
	}
	for i < len(s) {
		switch s[i] {
		case ']':
			i++
			if i < len(s) && s[i] == ']' {
				i++
			}
			return i, name, closing, escaped
		case '[', '>':
			return 0, "", false, false
		case '<':
			j := i + 1
			for j < len(s) && s[j] != '>' && s[j] != '[' && s[j] != ']' {
				j++
			}
			if j >= len(s) || s[j] != '>' {
				return 0, "", false, false
			}
			i = j + 1
		default:
			i++
		}
	}
	return 0, "", false, false
}

// txText applies the typography rules to one text token.
func txText(t string) string {
	t = strings.ReplaceAll(t, "...", "…")
	t = strings.ReplaceAll(t, "``", "“")
	t = strings.ReplaceAll(t, "''", "”")
	t = strings.ReplaceAll(t, " (tm)", " ™")
	if strings.Contains(t, "'") {
		for _, w := range txCockney {
			t = strings.ReplaceAll(t, w, strings.ReplaceAll(w, "'", "’"))
		}
		t = txSingles(t)
	}
	if strings.Contains(t, `"`) {
		t = txDoubles(t)
	}
	if strings.Contains(t, "-") {
		t = txDashes(t)
	}
	if strings.Contains(t, "x") {
		t = txMulRe().ReplaceAllString(t, "${1}×${2}")
	}
	return t
}

// txIsS reports whether a space (CR, LF, tab, space, no-break space or
// "&nbsp;") starts at s[i].
func txIsS(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	return strings.IndexByte("\r\n\t ", s[i]) >= 0 || strings.HasPrefix(s[i:], "\u00a0") || strings.HasPrefix(s[i:], "&nbsp;")
}

// txSBefore reports whether a space ends right before s[i].
func txSBefore(s string, i int) bool {
	if i == 0 {
		return false
	}
	return strings.IndexByte("\r\n\t ", s[i-1]) >= 0 || strings.HasSuffix(s[:i], "\u00a0") || strings.HasSuffix(s[:i], "&nbsp;")
}

// txEnds reports whether s[i:] is the end, a closing punctuation byte, "&gt;"
// or a space: the places a closing quote may stand before.
func txEnds(s string, i int) bool {
	return i >= len(s) || strings.IndexByte(".,:;!?)}-]", s[i]) >= 0 || strings.HasPrefix(s[i:], "&gt;") || txIsS(s, i)
}

func txDigit(s string, i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }

// txPass runs rule at every occurrence of the byte trig in s, in one forward
// scan. rule looks at the unchanged s and returns how many bytes it replaces
// (0: no match here) and the replacement.
func txPass(s string, trig byte, rule func(s string, i int) (int, string)) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); i++ {
		if s[i] != trig {
			continue
		}
		if n, repl := rule(s, i); n > 0 {
			b.WriteString(s[last:i])
			b.WriteString(repl)
			last = i + n
			i += n - 1
		}
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// txNumber is the length of the number "\d[.,\d]*" at s[i:], or 0.
func txNumber(s string, i int) int {
	if !txDigit(s, i) {
		return 0
	}
	j := i + 1
	for j < len(s) && (txDigit(s, j) || s[j] == '.' || s[j] == ',') {
		j++
	}
	return j - i
}

// txSingles handles the single quote: apostrophes, opening and closing
// quotes, primes.
func txSingles(t string) string {
	// '99' and '99" with a closing mark after the year
	for _, q := range []struct{ end, repl string }{{"'", "’"}, {`"`, "”"}} {
		t = txPass(t, '\'', func(s string, i int) (int, string) {
			if txDigit(s, i+1) && txDigit(s, i+2) && strings.HasPrefix(s[i+3:], q.end) && txEnds(s, i+4) {
				return 4, txApos + s[i+1:i+3] + q.repl
			}
			return 0, ""
		})
	}
	// '99 before two digits that are not part of a longer number
	t = txPass(t, '\'', func(s string, i int) (int, string) {
		if !txDigit(s, i+1) || !txDigit(s, i+2) {
			return 0, ""
		}
		if j := i + 3; j < len(s) && (s[j] == '%' || txDigit(s, j) || (s[j] == '.' || s[j] == ',') && txDigit(s, j+1)) {
			return 0, ""
		}
		return 1, txApos
	})
	// '12.5' after a space or at the start
	t = txPass(t, '\'', func(s string, i int) (int, string) {
		if i != 0 && !txSBefore(s, i) {
			return 0, ""
		}
		n := txNumber(s, i+1)
		if n == 0 || i+1+n >= len(s) || s[i+1+n] != '\'' {
			return 0, ""
		}
		return n + 2, txOpenS + s[i+1:i+1+n] + "’"
	})
	// opening quote
	t = txPass(t, '\'', func(s string, i int) (int, string) {
		if i == 0 || strings.IndexByte(`([{"-`, s[i-1]) >= 0 || strings.HasSuffix(s[:i], "&lt;") || txSBefore(s, i) {
			return 1, txOpenS
		}
		return 0, ""
	})
	// apostrophe inside a word
	t = txPass(t, '\'', func(s string, i int) (int, string) {
		if i == 0 || txSBefore(s, i) || i+1 >= len(s) || strings.IndexByte(`.,:;!?"'(){}[]-`, s[i+1]) >= 0 ||
			strings.HasPrefix(s[i+1:], "&lt;") || strings.HasPrefix(s[i+1:], "&gt;") || txIsS(s, i+1) {
			return 0, ""
		}
		return 1, txApos
	})
	t = txPrimes(t, '\'', "′", txOpenS, "’")
	t = strings.ReplaceAll(t, txApos, "’")
	return strings.ReplaceAll(t, txOpenS, "‘")
}

// txDoubles handles the double quote the same way.
func txDoubles(t string) string {
	t = txPass(t, '"', func(s string, i int) (int, string) {
		if i != 0 && !txSBefore(s, i) {
			return 0, ""
		}
		n := txNumber(s, i+1)
		if n == 0 || i+1+n >= len(s) || s[i+1+n] != '"' {
			return 0, ""
		}
		return n + 2, txOpenD + s[i+1:i+1+n] + "”"
	})
	t = txPass(t, '"', func(s string, i int) (int, string) {
		if (i == 0 || strings.IndexByte("([{-", s[i-1]) >= 0 || strings.HasSuffix(s[:i], "&lt;") || txSBefore(s, i)) && !txIsS(s, i+1) {
			return 1, txOpenD
		}
		return 0, ""
	})
	t = txPrimes(t, '"', "″", txOpenD, "”")
	return strings.ReplaceAll(t, txOpenD, "“")
}

// txPrimes decides, for each needle quote left in t, whether it closes a
// quotation, is a prime (after a digit) or stays. t is cut at the opening
// markers into sentences: a quotation closes inside the sentence that follows
// its opening quote.
func txPrimes(t string, needle byte, prime, openMark, closeQ string) string {
	parts := strings.Split(t, openMark)
	for k, p := range parts {
		if strings.IndexByte(p, needle) < 0 {
			continue
		}
		var pos []int // needle positions
		var cand []bool
		nc := 0
		for i := 0; i < len(p); i++ {
			if p[i] == needle {
				pos = append(pos, i)
				c := txEnds(p, i+1)
				cand = append(cand, c)
				if c {
					nc++
				}
			}
		}
		repl := make([]string, len(pos))
		after := func(x int) bool { return txDigit(p, pos[x]-1) }
		switch {
		case k == 0 || strings.Contains(p, closeQ):
			for x := range pos {
				if after(x) {
					repl[x] = prime
				} else if cand[x] {
					repl[x] = closeQ
				}
			}
		default:
			switch {
			case nc == 1:
				for x := range pos {
					if cand[x] {
						repl[x] = closeQ
					}
				}
			case nc > 1:
				found := false
				for x := range pos {
					if cand[x] && !after(x) {
						repl[x] = closeQ
						found = true
					}
				}
				if !found {
					pick, dot := -1, false // rightmost candidate, preferring one before a "."
					for x := range pos {
						d := pos[x]+1 < len(p) && p[pos[x]+1] == '.'
						if cand[x] && (!dot || d) {
							pick, dot = x, d
						}
					}
					repl[pick] = closeQ
				}
			}
			for x := range pos {
				if repl[x] == "" && after(x) {
					repl[x] = prime
				}
			}
		}
		var b strings.Builder
		last := 0
		for x, i := range pos {
			if repl[x] == "" && needle == '"' {
				repl[x] = closeQ // a double quote left over closes
			}
			if repl[x] == "" {
				continue
			}
			b.WriteString(p[last:i])
			b.WriteString(repl[x])
			last = i + 1
		}
		b.WriteString(p[last:])
		parts[k] = b.String()
	}
	return strings.Join(parts, openMark)
}

// txDashes turns hyphen runs into en and em dashes.
func txDashes(t string) string {
	t = strings.ReplaceAll(t, "---", "—")
	t = txPass(t, '-', func(s string, i int) (int, string) {
		if strings.HasPrefix(s[i:], "--") && (i == 0 || txSBefore(s, i)) && (i+2 >= len(s) || txIsS(s, i+2)) {
			return 2, "—"
		}
		return 0, ""
	})
	t = txPass(t, '-', func(s string, i int) (int, string) {
		if strings.HasPrefix(s[i:], "--") && !strings.HasSuffix(s[:i], "xn") {
			return 2, "–"
		}
		return 0, ""
	})
	return txPass(t, '-', func(s string, i int) (int, string) {
		if (i == 0 || txSBefore(s, i)) && (i+1 >= len(s) || txIsS(s, i+1)) {
			return 1, "–"
		}
		return 0, ""
	})
}

// WithSiteLanguage passes the site language ("en-US"); texturize runs only
// for English or an unknown language, since other locales translate the quotes.
func WithSiteLanguage(lang string) ConvertOption { return func(o *convertOpts) { o.lang = lang } }

func (o *convertOpts) texturizeOK() bool {
	l := strings.ToLower(o.lang)
	return l == "" || l == "en" || strings.HasPrefix(l, "en-") || strings.HasPrefix(l, "en_")
}
