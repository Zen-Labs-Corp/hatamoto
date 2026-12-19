package wpimport

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Bounds on what a body can make the Divi pass do.
const (
	maxDiviDepth = 64       // nested modules
	maxDiviTags  = 5000     // et_pb_* tags per body
	maxDiviSpan  = 16 << 10 // bytes of one tag's attributes

	// PluginDivi is the form id-map plugin key of Divi contact forms.
	PluginDivi = "divi"
)

var diviTagRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\[(/?)(et_pb_[a-z0-9_]{1,40})((?:\s[^\[\]]*)?)\]`)
})

// diviNode is one Divi module. The root has an empty Name and holds whatever
// stands outside any module.
type diviNode struct {
	Name  string
	Attrs map[string]string // vcAttrs, then %22 %91 %93 decoded
	Inner string            // text before the first child (or all of it when there are no children)
	Kids  []*diviNode       // child modules; stray text between them is a Kid with an empty Name
}

// diviTextAttrs lists the attributes that carry visible text, in output order.
var diviTextAttrs = []string{
	"title", "name", "position", "job_title", "company_name", "author", "heading", "subhead",
	"button_text", "button_one_text", "button_two_text", "number", "content",
}

// diviLeaves are modules that usually have no closing tag: without a closer
// left in the body they are leaves.
var diviLeaves = map[string]bool{
	"et_pb_image": true, "et_pb_divider": true, "et_pb_button": true, "et_pb_contact_field": true,
}

var diviUnescape = strings.NewReplacer("%22", `"`, "%91", "[", "%93", "]")

// diviLineBreaks puts back the line breaks Divi stores as placeholders, mostly
// in code modules. They look like a shortcode inside a comment; read as a
// module they cut the HTML in two. The forms are those of Divi's own
// et_builder_convert_line_breaks, dashes included.
var diviLineBreaks = strings.NewReplacer(
	"<!-- [et_pb_line_break_holder] -->", "\n",
	"<!\u2013 [et_pb_line_break_holder] \u2013>", "\n",
	"||et_pb_line_break_holder||", "\n",
	"<!\u2013- [et_pb_br_holder] -\u2013>", "<br />",
)

// diviWrappers is what a rendered body leaves between structural tags.
var diviWrappers = []string{"<br />", "<br/>", "<br>", "<p>", "</p>"}

// diviTrimStray trims whitespace and paragraph/line-break wrappers off both
// ends of text that sits between modules.
func diviTrimStray(s string) string {
	for {
		t := strings.TrimSpace(s)
		for _, w := range diviWrappers {
			t = strings.TrimPrefix(t, w)
			t = strings.TrimSuffix(t, w)
		}
		if t == s {
			return s
		}
		s = t
	}
}

// diviTrimInner trims a module's text: whitespace, line breaks, and only the
// unbalanced wrappers (a leading </p> or a trailing <p>), so the paragraphs
// inside stay as written.
func diviTrimInner(s string) string {
	for {
		t := strings.TrimSpace(s)
		for _, w := range []string{"<br />", "<br/>", "<br>"} {
			t = strings.TrimPrefix(t, w)
			t = strings.TrimSuffix(t, w)
		}
		t = strings.TrimPrefix(t, "</p>")
		t = strings.TrimSuffix(t, "<p>")
		if t == s {
			return s
		}
		s = t
	}
}

// parseDivi builds the module tree of s in one pass. ok is false when a bound
// was hit; dropped then carries the reason, and the tree holds what was read
// before. It never panics and takes time linear in len(s).
func parseDivi(s string) (root *diviNode, ok bool, dropped []string) {
	s = diviLineBreaks.Replace(s)
	root = &diviNode{}
	ok = true
	locs := diviTagRe().FindAllStringSubmatchIndex(s, maxDiviTags+1)
	if len(locs) > maxDiviTags {
		locs = locs[:maxDiviTags]
		ok = false
		dropped = append(dropped, "Divi (too many shortcodes)")
	}
	closers := map[string]int{}
	for _, m := range locs {
		if s[m[2]:m[3]] == "/" {
			closers[s[m[4]:m[5]]]++
		}
	}
	stack := []*diviNode{root}
	// Text before a node's first child is gathered here, not by +=, which
	// copies the whole string again for every stray tag.
	pending := map[*diviNode]*strings.Builder{}
	settle := func(n *diviNode) {
		if sb, ok := pending[n]; ok {
			n.Inner = sb.String()
			delete(pending, n)
		}
	}
	finish := func(n *diviNode) {
		settle(n)
		if len(n.Kids) == 0 {
			n.Inner = diviTrimInner(n.Inner)
		} else {
			n.Inner = diviTrimStray(n.Inner)
		}
	}
	text := func(t string) {
		top := stack[len(stack)-1]
		if len(top.Kids) == 0 {
			sb := pending[top]
			if sb == nil {
				sb = &strings.Builder{}
				sb.WriteString(top.Inner)
				pending[top] = sb
			}
			sb.WriteString(t)
			return
		}
		if t = diviTrimStray(t); t != "" {
			top.Kids = append(top.Kids, &diviNode{Inner: t})
		}
	}
	depthReported, spanReported := false, false
	last := 0
	for _, m := range locs {
		text(s[last:m[0]])
		last = m[1]
		closing := s[m[2]:m[3]] == "/"
		name := s[m[4]:m[5]]
		span := s[m[6]:m[7]]
		if closing {
			closers[name]--
			for i := len(stack) - 1; i >= 1; i-- {
				if stack[i].Name != name {
					continue
				}
				for _, n := range stack[i:] {
					finish(n)
				}
				stack = stack[:i]
				break
			}
			continue
		}
		if len(span) > maxDiviSpan {
			if !spanReported {
				spanReported = true
				ok = false
				dropped = append(dropped, "Divi (shortcode too large)")
			}
			continue
		}
		if len(stack) > maxDiviDepth {
			if !depthReported {
				depthReported = true
				ok = false
				dropped = append(dropped, "Divi (nesting too deep)")
			}
			continue
		}
		selfClosed := strings.HasSuffix(strings.TrimRight(span, " \t\r\n"), "/")
		if selfClosed {
			span = strings.TrimSuffix(strings.TrimRight(span, " \t\r\n"), "/") // the slash is not part of the last value
		}
		n := &diviNode{Name: name, Attrs: vcAttrs(span)}
		for k, v := range n.Attrs {
			n.Attrs[k] = diviUnescape.Replace(v)
		}
		if diviOff(n) && closers[name] <= 0 {
			continue // never closed: only this tag goes, not the modules after it
		}
		top := stack[len(stack)-1]
		settle(top)
		top.Kids = append(top.Kids, n)
		if selfClosed || (diviLeaves[name] && closers[name] <= 0) {
			continue
		}
		stack = append(stack, n)
	}
	text(s[last:])
	for _, n := range stack {
		finish(n)
	}
	diviDropOff(root)
	return root, ok, dropped
}

// diviOff reports whether the owner switched n off. Divi renders such a
// section, row or module for nobody, so it is not part of the page.
func diviOff(n *diviNode) bool { return n.Attrs["disabled"] == "on" }

// diviDropOff removes what is switched off, with everything inside it.
func diviDropOff(n *diviNode) {
	n.Kids = slices.DeleteFunc(n.Kids, diviOff)
	for _, k := range n.Kids {
		diviDropOff(k)
	}
}

// diviFormID is the stable id of a contact form node: the first 12 hex digits
// of a sha256 over its decoded title and each field's id, type and label.
func diviFormID(n *diviNode) string {
	h := sha256.New()
	h.Write([]byte(html.UnescapeString(n.Attrs["title"])))
	var walk func(*diviNode)
	walk = func(n *diviNode) {
		for _, k := range n.Kids {
			if k.Name == "et_pb_contact_field" {
				h.Write([]byte("\x00" + k.Attrs["field_id"] + "|" + k.Attrs["field_type"] + "|" + html.UnescapeString(k.Attrs["field_title"])))
			}
			walk(k)
		}
	}
	walk(n)
	return hex.EncodeToString(h.Sum(nil))[:12]
}
