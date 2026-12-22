package wpimport

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// apBlocks is the alternation of tags that start and end a block for wpautop.
const apBlocks = `(?:table|thead|tfoot|caption|col|colgroup|tbody|tr|td|th|div|dl|dd|dt|ul|ol|li|pre|form|map|area|blockquote|address|style|p|h[1-6]|hr|fieldset|legend|section|article|aside|hgroup|header|footer|nav|figure|figcaption|details|menu|summary)`

const (
	apNL     = "\x00wpnl\x00" // a newline inside a tag (step 6)
	apKeepNL = "\x00nl\x00"   // a newline inside script/style/svg/math (step 13)
	apBR     = "<br />"
)

// lazyRe returns a getter that compiles pattern on first use.
func lazyRe(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

var (
	apDoubleBrRe   = lazyRe(`<br\s*/?>\s*<br\s*/?>`)
	apBlockOpenRe  = lazyRe(`<` + apBlocks + `[\s/>]`)
	apBlockCloseRe = lazyRe(`</` + apBlocks + `>`)
	apHrRe         = lazyRe(`<hr\s*/?>`)
	apOptionRe     = lazyRe(`\s*(<option)`)
	apOptionEndRe  = lazyRe(`(</option>)\s*`)
	apObjectOpenRe = lazyRe(`(<object[^>]*>)\s*`)
	apObjectEndRe  = lazyRe(`\s*(</object>)`)
	apParamRe      = lazyRe(`\s*(</?(?:param|embed)[^>]*>)\s*`)
	apMediaOpenRe  = lazyRe(`([<\[](?:audio|video)[^>\]]*[>\]])\s*`)
	apMediaEndRe   = lazyRe(`\s*([<\[]/(?:audio|video)[>\]])`)
	apSourceRe     = lazyRe(`\s*(<(?:source|track)[^>]*>)\s*`)
	apFigcapRe     = lazyRe(`\s*(<figcaption[^>]*>)`)
	apFigcapEndRe  = lazyRe(`(</figcaption>)\s*`)
	apManyNLRe     = lazyRe(`\n\n+`)
	apSplitRe      = lazyRe(`\n\s*\n`)
	apEmptyPRe     = lazyRe(`<p>\s*</p>`)
	apPTextEndRe   = lazyRe(`<p>([^<]+)</(div|address|form)>`)
	apPBlockPRe    = lazyRe(`<p>\s*(</?` + apBlocks + `[^>]*>)\s*</p>`)
	apPLiRe        = lazyRe(`<p>(<li.+?)</p>`)
	apPQuoteRe     = lazyRe(`(?i)<p><blockquote((?:[^>"']|"[^"]*"|'[^']*')*)>`)
	apPOpenRe      = lazyRe(`<p>\s*(</?` + apBlocks + `[^>]*>)`)
	apPCloseRe     = lazyRe(`(</?` + apBlocks + `[^>]*>)\s*</p>`)
	apBrTagRe      = lazyRe(`<br\s*/?>`)
	apLineEndRe    = lazyRe(`\s*\n`)
	apBrAfterRe    = lazyRe(`(</?` + apBlocks + `[^>]*>)\s*<br />`)
	apBrBeforeRe   = lazyRe(`<br />(\s*</?(?:p|li|div|dl|dd|dt|th|pre|td|ul|ol)[^>]*>)`)
	apLastPRe      = lazyRe(`\n</p>(\n?)$`)
)

// wpautop wraps the paragraphs of a classic-editor body the way WordPress
// shows them: blank lines split paragraphs, single newlines become <br />,
// block elements are left unwrapped, and <pre>, <script>, <style>, <svg> and
// <math> keep their newlines.
func wpautop(s string) string {
	if strings.Trim(s, " \t\n\r\x00\x0b") == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\x00", "\uFFFD") // NUL is free for the private markers
	s += "\n"

	var pres *strings.Replacer
	if strings.Contains(s, "<pre") {
		s, pres = apStashPre(s)
	}
	s = apDoubleBrRe().ReplaceAllString(s, "\n\n")
	s = apBlockOpenRe().ReplaceAllString(s, "\n\n$0")
	s = apBlockCloseRe().ReplaceAllString(s, "$0\n\n")
	s = apHrRe().ReplaceAllString(s, "$0\n\n")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = apInTags(s)
	if strings.Contains(s, "<option") {
		s = apOptionRe().ReplaceAllString(s, "$1")
		s = apOptionEndRe().ReplaceAllString(s, "$1")
	}
	if strings.Contains(s, "</object>") {
		s = apObjectOpenRe().ReplaceAllString(s, "$1")
		s = apObjectEndRe().ReplaceAllString(s, "$1")
		s = apParamRe().ReplaceAllString(s, "$1")
	}
	if strings.Contains(s, "<source") || strings.Contains(s, "<track") {
		s = apMediaOpenRe().ReplaceAllString(s, "$1")
		s = apMediaEndRe().ReplaceAllString(s, "$1")
		s = apSourceRe().ReplaceAllString(s, "$1")
	}
	if strings.Contains(s, "<figcaption") {
		s = apFigcapRe().ReplaceAllString(s, "$1")
		s = apFigcapEndRe().ReplaceAllString(s, "$1")
	}

	s = apManyNLRe().ReplaceAllString(s, "\n\n")
	var b strings.Builder
	for _, piece := range apSplitRe().Split(s, -1) {
		if piece == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(strings.Trim(piece, "\n"))
		b.WriteString("</p>\n")
	}
	s = b.String()

	s = apEmptyPRe().ReplaceAllString(s, "")
	s = apPTextEndRe().ReplaceAllString(s, "<p>$1</p></$2>")
	s = apPBlockPRe().ReplaceAllString(s, "$1")
	s = apPLiRe().ReplaceAllString(s, "$1")
	s = apPQuoteRe().ReplaceAllString(s, "<blockquote$1><p>")
	s = strings.ReplaceAll(s, "</blockquote></p>", "</p></blockquote>")
	s = apPOpenRe().ReplaceAllString(s, "$1")
	s = apPCloseRe().ReplaceAllString(s, "$1")

	s = apBreaks(s)
	s = apBrAfterRe().ReplaceAllString(s, "$1")
	s = apBrBeforeRe().ReplaceAllString(s, "$1")
	s = apLastPRe().ReplaceAllString(s, "</p>$1")

	if pres != nil {
		s = pres.Replace(s)
	}
	return strings.ReplaceAll(s, apNL, "\n")
}

// apStashPre swaps every complete <pre>...</pre> for a marker and returns the
// replacer that puts them back (step 2). The marker holds NULs, which the
// caller has already taken out of the input, so it cannot be forged.
func apStashPre(s string) (string, *strings.Replacer) {
	const end = "</pre>"
	var (
		b     strings.Builder
		pairs []string
	)
	for {
		i := strings.Index(s, end)
		if i < 0 {
			break
		}
		piece := s[:i]
		s = s[i+len(end):]
		start := strings.Index(piece, "<pre")
		if start < 0 {
			b.WriteString(piece)
			continue
		}
		marker := "<pre \x00" + strconv.Itoa(len(pairs)/2) + "\x00></pre>"
		pairs = append(pairs, marker, piece[start:]+end)
		b.WriteString(piece[:start])
		b.WriteString(marker)
	}
	b.WriteString(s)
	if len(pairs) == 0 {
		return b.String(), nil
	}
	return b.String(), strings.NewReplacer(pairs...)
}

// apInTags replaces "\n" inside tags, comments and CDATA sections with apNL
// (step 6), in one forward scan.
func apInTags(s string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	var b strings.Builder
	missing := map[string]bool{}
	for len(s) > 0 {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		s = s[i:]
		closer := ">"
		switch {
		case strings.HasPrefix(s, "<!--"):
			closer = "-->"
		case strings.HasPrefix(s, "<![CDATA["):
			closer = "]]>"
		}
		j := -1
		if !missing[closer] {
			j = strings.Index(s, closer)
		}
		if j < 0 {
			// WordPress's tag pattern needs the closer: an unclosed "<" is text.
			// A closer missing here is missing further on too, so remember it
			// and keep the scan linear.
			missing[closer] = true
			b.WriteByte('<')
			s = s[1:]
			continue
		}
		n := j + len(closer)
		b.WriteString(strings.ReplaceAll(s[:n], "\n", apNL))
		s = s[n:]
	}
	return b.String()
}

// apRawTags are the elements whose newlines wpautop keeps; apRawEnds their closers.
var (
	apRawTags = [...]string{"<script", "<style", "<svg", "<math"}
	apRawEnds = [...]string{"</script>", "</style>", "</svg>", "</math>"}
)

// apProtectRaw replaces the newlines inside script, style, svg and math
// elements with apKeepNL. It is a forward scan: once a closer is missing from
// the rest of the text it is missing for every later opener too.
func apProtectRaw(s string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	var (
		b       strings.Builder
		noClose [len(apRawTags)]bool
		last    int
	)
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '<')
		if j < 0 {
			break
		}
		i += j
		matched := false
		for k, open := range apRawTags {
			if noClose[k] || !strings.HasPrefix(s[i:], open) {
				continue
			}
			e := strings.Index(s[i:], apRawEnds[k])
			if e < 0 {
				noClose[k] = true
				continue
			}
			end := i + e + len(apRawEnds[k])
			b.WriteString(s[last:i])
			b.WriteString(strings.ReplaceAll(s[i:end], "\n", apKeepNL))
			last, i, matched = end, end, true
			break
		}
		if !matched {
			i++
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// apBreaks turns the remaining newlines of the paragraphs into <br /> (step 13).
func apBreaks(s string) string {
	s = apProtectRaw(s)
	s = apBrTagRe().ReplaceAllString(s, apBR)
	var b strings.Builder
	last := 0
	for _, m := range apLineEndRe().FindAllStringIndex(s, -1) {
		i, j := m[0], m[1]
		b.WriteString(s[last:i])
		last = j
		if strings.HasSuffix(s[:i], apBR) {
			// Already a break before this run: its first byte stays and, if
			// anything follows it, the rest of the run becomes a break.
			if j-i == 1 {
				b.WriteString("\n")
				continue
			}
			b.WriteString(s[i : i+1])
			i++
		}
		b.WriteString(apBR + "\n")
	}
	b.WriteString(s[last:])
	return strings.ReplaceAll(b.String(), apKeepNL, "\n")
}
