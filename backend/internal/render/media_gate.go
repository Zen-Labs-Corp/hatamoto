package render

import (
	"errors"
	"io"
	"net/http"
)

// ErrNoGateSection means neither the theme nor a plugin defines a section of
// the requested gate type.
var ErrNoGateSection = errors.New("render: no gate section")

// RenderGate renders a plain page (noindex) whose only section is the access
// provider's gate, with the given status (403 for a gated media item).
// gateType is the section type, content its data.
func (e *Engine) RenderGate(w io.Writer, v *PageView, gateType string, content map[string]any, status int) error {
	if gateType == "" {
		return ErrNoGateSection
	}
	if _, ok := e.current().theme.Sections[gateType]; !ok {
		return ErrNoGateSection
	}
	nv := *v
	nv.Doc = nil
	nv.Sections = []Section{{ID: "media-gate", Type: gateType, Content: content}}
	nv.Kind = KindPage
	nv.Site.ContactFloat = ContactFloat{}
	nv.Page.NoIndex, nv.Page.RobotsRaw = true, ""
	if nv.Page.Title == "" {
		nv.Page.Title = http.StatusText(status)
	}
	err := e.execute(w, layoutCandidates(KindPage, ""), &nv, status)
	// A loop in a theme part caps the cache age on the copy; hand it back.
	if nv.MaxCacheAge > 0 && (v.MaxCacheAge <= 0 || nv.MaxCacheAge < v.MaxCacheAge) {
		v.MaxCacheAge = nv.MaxCacheAge
	}
	return err
}
