package i18nscan

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/template/parse"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// TemplateRoot is the admin template tree, relative to the backend module dir.
const TemplateRoot = "web/admin"

// sentinel stands for an action in the stitched HTML. It is a private-use rune,
// so it never ends a word and is never a letter.
const sentinel = "\uE000"

// TextAttrs are the attributes whose value is user-facing text.
var TextAttrs = []string{"alt", "aria-description", "aria-label", "data-hm-confirm", "data-hm-confirm-label", "data-label", "hx-confirm", "label", "placeholder", "title"}

// TechKeys are the dict keys whose values are never counted (ids, classes,
// urls, enums).
var TechKeys = []string{"Accept", "Autocomplete", "Class", "Control", "For", "Form", "Href", "ID", "Icon", "Inputmode", "Kind", "Method", "Mode", "Name", "Pattern", "Size", "Swap", "Target", "Tone", "Type", "URL", "Variant"}

const maxLiteralText = 80

// Literal is user-facing text that does not go through the catalog.
type Literal struct {
	File string // root-relative, forward slashes
	Line int
	// Kind is "text", "attr:<name>", "arg:<key>", "action", "template" or "printf"
	// for templates, and "go:flash", "go:http.Error", "go:field.Label", "go:field.Message" or
	// "go:errors" for Go carriers, and "js" for scripts.
	Kind string
	Text string // whitespace-collapsed, actions shown as {{}}, at most 80 runes
}

// Dir is the root-relative directory of the literal's file.
func (l Literal) Dir() string { return path.Dir(l.File) }

// Ref is a {{tr . "id"}}, {{trData . "id"}} or {{trText . "id"}} with a literal id,
// or one id of a {{trScript . "a" "b"}} (Script).
type Ref struct {
	ID, File string
	Line     int
	Script   bool // a trScript id (read by a script through data-hm-t)
}

// CountByDir counts literals per root-relative directory.
func CountByDir(lits []Literal) map[string]int {
	m := map[string]int{}
	for _, l := range lits {
		m[l.Dir()]++
	}
	return m
}

func sortLiterals(l []Literal) {
	slices.SortStableFunc(l, func(a, b Literal) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Text, b.Text)
	})
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// isProse reports whether a template argument reads as user-facing text: it
// has a letter, holds a space or starts upper case, and is not a path, anchor,
// query, entity or url.
func isProse(s string) bool {
	if !hasLetter(s) || strings.Contains(s, "://") {
		return false
	}
	if strings.ContainsRune("/#.?&", rune(s[0])) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return strings.Contains(s, " ") || unicode.IsUpper(r)
}

// ScanTemplates walks root/TemplateRoot (*.html). A missing directory gives
// nothing. Literals and refs are sorted.
func ScanTemplates(root string) ([]Literal, []Ref, error) {
	dir := filepath.Join(root, filepath.FromSlash(TemplateRoot))
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	var lits []Literal
	var refs []Ref
	var errs []error
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".html") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		l, r, err := ScanTemplate(filepath.ToSlash(rel), src)
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		lits = append(lits, l...)
		refs = append(refs, r...)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	sortLiterals(lits)
	slices.SortStableFunc(refs, func(a, b Ref) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return strings.Compare(a.ID, b.ID)
	})
	return lits, refs, nil
}

// chunk maps a run of the stitched HTML back to the template source.
type chunk struct{ start, pos int }

type stitcher struct {
	src    string
	name   string
	buf    strings.Builder
	chunks []chunk
	lits   []Literal
	refs   []Ref
}

func (s *stitcher) line(pos int) int {
	pos = min(max(pos, 0), len(s.src))
	return 1 + strings.Count(s.src[:pos], "\n")
}

// lineAt is the source line of byte offset off of the stitched HTML.
func (s *stitcher) lineAt(off int) int {
	i, _ := slices.BinarySearchFunc(s.chunks, off, func(c chunk, off int) int {
		if c.start <= off {
			return -1
		}
		return 1
	})
	if i == 0 {
		return 1
	}
	c := s.chunks[i-1]
	return s.line(c.pos + off - c.start)
}

func (s *stitcher) mark(n parse.Node) {
	s.chunks = append(s.chunks, chunk{start: s.buf.Len(), pos: int(n.Position())})
	s.buf.WriteString(sentinel)
}

func (s *stitcher) list(l *parse.ListNode) {
	if l == nil {
		return
	}
	for _, n := range l.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
			s.chunks = append(s.chunks, chunk{start: s.buf.Len(), pos: int(n.Pos)})
			s.buf.Write(n.Text)
		case *parse.ActionNode:
			s.mark(n)
			s.pipe(n.Pipe, "action")
		case *parse.TemplateNode:
			s.mark(n)
			s.pipe(n.Pipe, "template")
		case *parse.IfNode:
			s.branch(&n.BranchNode, "")
		case *parse.RangeNode:
			s.branch(&n.BranchNode, "")
		case *parse.WithNode:
			s.branch(&n.BranchNode, "action")
		}
	}
}

func (s *stitcher) branch(b *parse.BranchNode, ctx string) {
	s.mark(b)
	s.pipe(b.Pipe, ctx)
	s.list(b.List)
	s.mark(b)
	s.list(b.ElseList)
	s.mark(b)
}

// pipe reads dict pairs, printf formats and tr refs from a pipeline and the
// pipelines nested in it. ctx is the literal kind of the pipeline's value when
// it is shown ("action", "template", "arg:<key>") and "" when it is an operand:
// only a shown value makes a string operand of or, and, print or cond prose.
func (s *stitcher) pipe(p *parse.PipeNode, ctx string) {
	if p == nil {
		return
	}
	for _, cmd := range p.Cmds {
		if str, ok := cmd.Args[0].(*parse.StringNode); ok && len(cmd.Args) == 1 {
			s.prose(str, ctx) // {{template "x" "Text"}}, {{$t := "Text"}}
			continue
		}
		id, ok := cmd.Args[0].(*parse.IdentifierNode)
		if !ok {
			if len(cmd.Args) == 1 { // a lone (pipe): its value is the shown value, {{(cond .A "x" "y")}}
				s.operands(cmd.Args, ctx)
				continue
			}
			s.operands(cmd.Args, "") // .Vals.Get "x": a method's arguments are operands
			continue
		}
		args := cmd.Args[1:]
		switch id.Ident {
		case "dict":
			for i := 0; i < len(args); i += 2 {
				k, kok := args[i].(*parse.StringNode)
				if i+1 >= len(args) {
					s.operands(args[i:], "")
					break
				}
				s.operands(args[i:i+1], "")
				vctx := ""
				if kok && !slices.Contains(TechKeys, k.Text) {
					vctx = "arg:" + k.Text
				}
				if v, ok := args[i+1].(*parse.StringNode); ok {
					if vctx != "" {
						s.prose(v, vctx)
					}
					continue
				}
				s.operands(args[i+1:i+2], vctx)
			}
		case "or", "and", "print":
			s.operands(args, ctx)
		case "cond":
			if len(args) > 0 {
				s.operands(args[:1], "")
				s.operands(args[1:], ctx)
			}
		case "printf":
			if len(args) > 0 {
				if f, ok := args[0].(*parse.StringNode); ok && isProse(f.Text) {
					s.lit(f.Pos, "printf", f.Text)
				}
				s.operands(args[1:], ctx)
			}
		case "tr", "trData", "trText":
			if len(args) > 1 {
				if f, ok := args[1].(*parse.StringNode); ok {
					s.refs = append(s.refs, Ref{ID: f.Text, File: s.name, Line: s.line(int(f.Pos))})
				}
			}
			s.operands(args, "")
		case "trScript":
			for _, a := range args[1:] {
				if f, ok := a.(*parse.StringNode); ok {
					s.refs = append(s.refs, Ref{ID: f.Text, File: s.name, Line: s.line(int(f.Pos)), Script: true})
				}
			}
			s.operands(args, "")
		default:
			s.operands(args, "")
		}
	}
}

// operands reads the nested pipelines of args, and counts their strings when
// ctx is set.
func (s *stitcher) operands(args []parse.Node, ctx string) {
	for _, a := range args {
		switch a := a.(type) {
		case *parse.StringNode:
			s.prose(a, ctx)
		case *parse.PipeNode:
			s.pipe(a, ctx)
		}
	}
}

func (s *stitcher) prose(n *parse.StringNode, kind string) {
	if kind != "" && isProse(n.Text) {
		s.lit(n.Pos, kind, n.Text)
	}
}

func (s *stitcher) lit(pos parse.Pos, kind, text string) {
	s.lits = append(s.lits, Literal{File: s.name, Line: s.line(int(pos)), Kind: kind, Text: shorten(text)})
}

func shorten(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, sentinel, "{{}}")), " ")
	if r := []rune(s); len(r) > maxLiteralText {
		s = string(r[:maxLiteralText])
	}
	return s
}

// ScanTemplate parses one admin template with text/template/parse (no function
// check) and reports the user-facing literals in its text, text attributes and
// action arguments, plus the catalog refs. name is used in positions.
func ScanTemplate(name string, src []byte) ([]Literal, []Ref, error) {
	p := parse.New(name)
	p.Mode = parse.SkipFuncCheck
	trees := map[string]*parse.Tree{}
	if _, err := p.Parse(string(src), "", "", trees); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	names := make([]string, 0, len(trees))
	for n := range trees {
		names = append(names, n)
	}
	slices.Sort(names)
	var all []Literal
	var refs []Ref
	for _, n := range names {
		if trees[n].Root == nil {
			continue
		}
		s := &stitcher{src: string(src), name: name}
		s.list(trees[n].Root)
		s.html(s.buf.String(), 0)
		all = append(all, s.lits...)
		refs = append(refs, s.refs...)
	}
	sortLiterals(all)
	return all, refs, nil
}

// html tokenizes text, which starts at byte base of the stitched HTML, and
// records the text and attribute literals.
func (s *stitcher) html(text string, base int) {
	z := html.NewTokenizer(strings.NewReader(text))
	off := 0
	skip := false     // inside <script> or <style>
	noscript := false // the tokenizer reads <noscript> content as one text token
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return
		}
		start := off
		off += len(z.Raw())
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, hasAttr := z.TagName()
			if string(tag) == "script" || string(tag) == "style" {
				skip = tt == html.StartTagToken
			}
			noscript = string(tag) == "noscript" && tt == html.StartTagToken
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				key := strings.Trim(string(k), sentinel)
				if slices.Contains(TextAttrs, key) && hasLetter(strings.ReplaceAll(string(v), sentinel, "")) {
					s.lits = append(s.lits, Literal{File: s.name, Line: s.lineAt(base + start), Kind: "attr:" + key, Text: shorten(string(v))})
				}
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			if string(tag) == "script" || string(tag) == "style" {
				skip = false
			}
		case html.TextToken:
			if skip {
				continue
			}
			raw := text[start:off]
			if noscript {
				noscript = false
				s.html(raw, base+start)
				continue
			}
			t := string(z.Text())
			if !hasLetter(strings.ReplaceAll(t, sentinel, "")) {
				continue
			}
			lead := len(raw) - len(strings.TrimLeft(raw, " \t\r\n"))
			s.lits = append(s.lits, Literal{File: s.name, Line: s.lineAt(base + start + lead), Kind: "text", Text: shorten(t)})
		}
	}
}
