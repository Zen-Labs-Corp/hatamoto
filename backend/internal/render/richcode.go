package render

import (
	"html"
	"strings"
)

// langRules is one language's token rules for tokenizeCode.
type langRules struct {
	keywords      map[string]bool
	foldCase      bool        // keywords match case-insensitively (sql)
	lineComments  []string    // "//", "#", "--"
	blockComments [][2]string // {"/*", "*/"}, {"<!--", "-->"}
	quotes        string      // string delimiters
	rawQuote      byte        // delimiter whose body has no backslash escapes (go backtick)
	doubledQuote  bool        // a doubled delimiter is an escaped one (sql)
	funcs         bool        // identifier followed by optional blanks and '(' is a function
	htmlTags      bool        // identifier right after '<' or '</' is a keyword
	yamlKeys      bool        // identifier before ':' at the start of a line is a keyword
	cssAt         bool        // '@rule' and '!important' are keywords
	identDash     bool        // '-' continues an identifier (yaml, css)
	unitSuffix    bool        // a number takes a trailing unit or '%' (css)
}

func wordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

const jsKeywords = "break case catch class const continue debugger default delete do else enum export extends " +
	"finally for from function if implements import in instanceof interface let new of return super switch " +
	"this throw try type typeof var void while with yield async await static readonly as null undefined true false"

// richLangs holds the rules per canonical language name.
var richLangs = map[string]*langRules{
	"bash": {
		keywords: wordSet("if then else elif fi for while until do done case esac function in select return " +
			"export local readonly declare echo exit set unset source alias true false"),
		lineComments: []string{"#"},
		quotes:       `"'`,
	},
	"json": {
		keywords: wordSet("true false null"),
		quotes:   `"`,
	},
	"yaml": {
		keywords:     wordSet("true false null yes no on off"),
		lineComments: []string{"#"},
		quotes:       `"'`,
		yamlKeys:     true,
		identDash:    true,
	},
	"go": {
		keywords: wordSet("break case chan const continue default defer else fallthrough for func go goto if " +
			"import interface map package range return select struct switch type var true false nil iota"),
		lineComments:  []string{"//"},
		blockComments: [][2]string{{"/*", "*/"}},
		quotes:        "\"'`",
		rawQuote:      '`',
		funcs:         true,
	},
	"js": {
		keywords:      wordSet(jsKeywords),
		lineComments:  []string{"//"},
		blockComments: [][2]string{{"/*", "*/"}},
		quotes:        "\"'`",
		funcs:         true,
	},
	"html": {
		blockComments: [][2]string{{"<!--", "-->"}},
		quotes:        `"`,
		htmlTags:      true,
	},
	"css": {
		blockComments: [][2]string{{"/*", "*/"}},
		quotes:        `"'`,
		cssAt:         true,
		identDash:     true,
		unitSuffix:    true,
	},
	"sql": {
		keywords: wordSet("select from where insert into values update set delete create table alter drop index " +
			"join left right inner outer on and or not null is as order by group having limit offset returning " +
			"with union all distinct primary key references default begin commit rollback case when then else " +
			"end in like between exists"),
		foldCase:      true,
		lineComments:  []string{"--"},
		blockComments: [][2]string{{"/*", "*/"}},
		quotes:        `"'`,
		doubledQuote:  true,
		funcs:         true,
	},
}

// richAliases maps other language-x names to a key of richLangs.
var richAliases = map[string]string{
	"sh": "bash", "shell": "bash", "zsh": "bash", "yml": "yaml",
	"ts": "js", "tsx": "js", "jsx": "js", "javascript": "js", "typescript": "js",
	"htm": "html", "xml": "html", "golang": "go",
}

// richLang resolves a language-x name (lower-cased) to its rules, nil when unknown.
func richLang(name string) *langRules {
	if a, ok := richAliases[name]; ok {
		name = a
	}
	return richLangs[name]
}

func isCodeIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '$'
}

func isCodeDigit(c byte) bool { return c >= '0' && c <= '9' }

func isCodeIdent(c byte) bool { return isCodeIdentStart(c) || isCodeDigit(c) }

// tokenizeCode returns src as escaped HTML with hm-tok spans. With nil rules
// the whole source is escaped and no span is added. Every byte of src is
// escaped, so the result holds only escaped text and the fixed span markup.
func tokenizeCode(rules *langRules, src string) string {
	if rules == nil {
		return html.EscapeString(src)
	}
	var b strings.Builder
	b.Grow(len(src) + len(src)/2)
	plain := 0 // start of the pending plain run
	emit := func(from, to int, cls string) {
		b.WriteString(html.EscapeString(src[plain:from]))
		b.WriteString(`<span class="hm-tok hm-tok--` + cls + `">`)
		b.WriteString(html.EscapeString(src[from:to]))
		b.WriteString(`</span>`)
		plain = to
	}
	i := 0
	for i < len(src) {
		if end := rules.commentEnd(src, i); end > i {
			emit(i, end, "c")
			i = end
			continue
		}
		c := src[i]
		if strings.IndexByte(rules.quotes, c) >= 0 {
			end := rules.stringEnd(src, i)
			emit(i, end, "s")
			i = end
			continue
		}
		if isCodeDigit(c) && (i == 0 || !isCodeIdent(src[i-1])) {
			end := rules.numberEnd(src, i)
			emit(i, end, "n")
			i = end
			continue
		}
		if rules.cssAt && (c == '@' && i+1 < len(src) && isCodeIdentStart(src[i+1]) || strings.HasPrefix(src[i:], "!important")) {
			end := i + 1
			for end < len(src) && (isCodeIdent(src[end]) || src[end] == '-') {
				end++
			}
			emit(i, end, "k")
			i = end
			continue
		}
		if isCodeIdentStart(c) {
			end := i + 1
			for end < len(src) && (isCodeIdent(src[end]) || rules.identDash && (src[end] == '-' || src[end] == '.')) {
				end++
			}
			if cls := rules.identClass(src, i, end); cls != "" {
				emit(i, end, cls)
			}
			i = end
			continue
		}
		i++
	}
	b.WriteString(html.EscapeString(src[plain:]))
	return b.String()
}

// commentEnd returns the end of a comment starting at i, or i when none starts there.
func (r *langRules) commentEnd(src string, i int) int {
	rest := src[i:]
	for _, bc := range r.blockComments {
		if strings.HasPrefix(rest, bc[0]) {
			if n := strings.Index(rest[len(bc[0]):], bc[1]); n >= 0 {
				return i + len(bc[0]) + n + len(bc[1])
			}
			return len(src)
		}
	}
	for _, lc := range r.lineComments {
		if !strings.HasPrefix(rest, lc) {
			continue
		}
		if lc == "#" && i > 0 && src[i-1] != ' ' && src[i-1] != '\t' && src[i-1] != '\n' {
			continue // "$#" and "a#b" are not comments
		}
		if n := strings.IndexByte(rest, '\n'); n >= 0 {
			return i + n
		}
		return len(src)
	}
	return i
}

// stringEnd returns the end of the string starting at i. An unterminated
// quote ends at the newline; a backtick runs to its close or the end of src.
func (r *langRules) stringEnd(src string, i int) int {
	q := src[i]
	j := i + 1
	for j < len(src) {
		c := src[j]
		switch {
		case c == q:
			if r.doubledQuote && j+1 < len(src) && src[j+1] == q {
				j += 2
				continue
			}
			return j + 1
		case c == '\n' && q != '`':
			return j
		case c == '\\' && q != r.rawQuote && j+1 < len(src) && src[j+1] != '\n':
			j += 2
		default:
			j++
		}
	}
	return len(src)
}

// numberEnd returns the end of the number starting at the digit at i.
func (r *langRules) numberEnd(src string, i int) int {
	j := i + 1
	if src[i] == '0' && j < len(src) && (src[j] == 'x' || src[j] == 'X') {
		j++
		for j < len(src) && (isHex(src[j]) || src[j] == '_') {
			j++
		}
		return j
	}
	for j < len(src) && (isCodeDigit(src[j]) || src[j] == '_' || src[j] == '.' && j+1 < len(src) && isCodeDigit(src[j+1])) {
		j++
	}
	if j < len(src) && (src[j] == 'e' || src[j] == 'E') {
		k := j + 1
		if k < len(src) && (src[k] == '+' || src[k] == '-') {
			k++
		}
		if k < len(src) && isCodeDigit(src[k]) {
			j = k
			for j < len(src) && isCodeDigit(src[j]) {
				j++
			}
		}
	}
	if r.unitSuffix {
		for j < len(src) && (src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] == '%') {
			j++
		}
	}
	return j
}

// identClass classifies the identifier src[start:end]: "k", "f" or "" for plain.
func (r *langRules) identClass(src string, start, end int) string {
	word := src[start:end]
	if r.foldCase {
		word = strings.ToLower(word)
	}
	if r.htmlTags && (start > 0 && src[start-1] == '<' || start > 1 && src[start-1] == '/' && src[start-2] == '<') {
		return "k"
	}
	if r.yamlKeys && end < len(src) && src[end] == ':' && (end+1 == len(src) || src[end+1] == ' ' || src[end+1] == '\n') && r.atLineStart(src, start) {
		return "k"
	}
	if r.keywords[word] {
		return "k"
	}
	if r.funcs {
		j := end
		for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		if j < len(src) && src[j] == '(' {
			return "f"
		}
	}
	return ""
}

// atLineStart reports whether only blanks and list dashes precede i on its line.
func (r *langRules) atLineStart(src string, i int) bool {
	for i > 0 && (src[i-1] == ' ' || src[i-1] == '\t' || src[i-1] == '-') {
		i--
	}
	return i == 0 || src[i-1] == '\n'
}
