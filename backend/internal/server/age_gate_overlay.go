package server

import (
	"bytes"
	"io"
	"net/http"

	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/siteaccess"
)

// ageRenderer is the part of *render.Engine that draws the age form.
type ageRenderer interface {
	RenderAgeGate(w io.Writer, v *render.PageView) error
}

// ageWrapOpen starts the wrapper around the real page: the content stays in
// the document, but inert, so it can be neither focused nor clicked.
const ageWrapOpen = `<div class="hm-age-gate__page" inert style="display:contents">`

// injectAgeGate puts the age form in front of a rendered page. Go does the
// splice after the render, so it works with every theme. A form that cannot be
// drawn still leaves the page wrapped inert: it fails visible, never open.
func (h *renderHandlers) injectAgeGate(r *http.Request, v *render.PageView, body []byte) []byte {
	ag := ageGateFrom(r.Context())
	if ag == nil {
		return body
	}
	var frag bytes.Buffer
	ar, ok := h.engine.(ageRenderer)
	if ok {
		v.AgeGate = h.ageGateView(r, v, ag)
		if err := ar.RenderAgeGate(&frag, v); err != nil {
			frag.Reset()
			h.logger.ErrorContext(r.Context(), "render: age gate", "error", err)
		}
	}
	return spliceAgeGate(body, frag.Bytes())
}

func (h *renderHandlers) ageGateView(r *http.Request, v *render.PageView, ag *ageGateReq) *render.AgeGateView {
	set := ag.Set
	next := ag.Next
	if next == "" {
		next = siteaccess.SafeNext(r.URL.RequestURI())
	}
	gv := &render.AgeGateView{
		Method:   set.Method,
		Heading:  set.Heading,
		Message:  set.Message,
		LeaveURL: set.LeaveURL,
		Action:   siteaccess.AgeSubmitPath,
		Next:     next,
		MinAge:   set.MinAge,
	}
	if ag.Err != "" {
		gv.HasError, gv.ErrorKind, gv.ErrMin = true, ag.Err, ag.ErrMin
	}
	lang := v.Site.Language
	if lang == "" {
		lang = "en"
	}
	names := siteaccess.Countries(lang)
	switch set.Method {
	case siteaccess.AgeMethodYesNo:
		byCode := make(map[string]string, len(names))
		for _, c := range names {
			byCode[c.Code] = c.Name
		}
		for _, c := range set.Countries {
			if name := byCode[c.Code]; name != "" {
				gv.Overrides = append(gv.Overrides, render.AgeOverride{Name: name, Age: c.Age})
			}
		}
	default:
		gv.Countries = make([]render.AgeCountry, len(names))
		for i, c := range names {
			gv.Countries[i] = render.AgeCountry{Code: c.Code, Name: c.Name}
		}
	}
	return gv
}

// spliceAgeGate writes frag right after the opening <body> tag and wraps the
// rest of the body in the inert wrapper. A page without a <body> tag gets the
// fragment in front and stays unwrapped.
func spliceAgeGate(page, frag []byte) []byte {
	start := bodyTagEnd(page)
	if start < 0 {
		return append(append(make([]byte, 0, len(frag)+len(page)), frag...), page...)
	}
	end := lastIndexFold(page, []byte("</body>"))
	if end < start {
		end = len(page)
	}
	out := make([]byte, 0, len(page)+len(frag)+len(ageWrapOpen)+6)
	out = append(out, page[:start]...)
	out = append(out, frag...)
	out = append(out, ageWrapOpen...)
	out = append(out, page[start:end]...)
	out = append(out, "</div>"...)
	out = append(out, page[end:]...)
	return out
}

// bodyTagEnd is the index just past the first <body ...> tag, or -1.
func bodyTagEnd(page []byte) int {
	for i := 0; i+5 <= len(page); i++ {
		if page[i] != '<' || !bytes.EqualFold(page[i+1:i+5], []byte("body")) {
			continue
		}
		if i+5 < len(page) {
			if c := page[i+5]; c != '>' && c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '/' {
				continue
			}
		}
		var quote byte
		for j := i + 5; j < len(page); j++ {
			c := page[j]
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '>':
				return j + 1
			}
		}
		return -1
	}
	return -1
}

func lastIndexFold(b, sub []byte) int {
	for i := len(b) - len(sub); i >= 0; i-- {
		if bytes.EqualFold(b[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// fillAgeCountry marks the option of country code selected in the age form's
// country select. It reports whether the body changed.
func fillAgeCountry(body []byte, code string) ([]byte, bool) {
	marker := []byte("data-hm-age-country")
	i := bytes.Index(body, marker)
	if i < 0 {
		return body, false
	}
	opt := []byte(`<option value="` + code + `">`)
	j := bytes.Index(body[i:], opt)
	if j < 0 {
		return body, false
	}
	j += i
	sel := []byte(`<option value="` + code + `" selected>`)
	out := make([]byte, 0, len(body)+len(" selected"))
	out = append(out, body[:j]...)
	out = append(out, sel...)
	out = append(out, body[j+len(opt):]...)
	return out, true
}
