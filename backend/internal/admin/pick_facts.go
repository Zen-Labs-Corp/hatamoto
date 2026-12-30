package admin

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// factValueMaxRunes caps the stored value shown in the fact picker preview.
const factValueMaxRunes = 200

// factFieldJSON is one field the fact picker offers, with the entry's current stored value as text.
type factFieldJSON struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// factEntryJSON names the entry the fact fields belong to.
type factEntryJSON struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Locale string `json:"locale"`
}

// factFieldsJSON is the body of GET /pick/fact-fields.
type factFieldsJSON struct {
	Entry  factEntryJSON   `json:"entry"`
	Fields []factFieldJSON `json:"fields"`
}

// handlePickFactFields answers GET /pick/fact-fields?entry=<uuid> with the scalar fields of that entry a
// fact may show. An unknown entry and one the user may not read are the same 404, so existence does not leak.
func (a *Admin) handlePickFactFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := a.deps.Content
	id, err := uuid.Parse(r.URL.Query().Get("entry"))
	if err != nil || c.Entities == nil {
		a.writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	e, err := c.Entities.GetEntity(ctx, id)
	switch {
	case errors.Is(err, entity.ErrEntityNotFound) || (err == nil && (e == nil || !a.canEntity(ctx, authz.ActionEntityRead, e))):
		a.writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	case err != nil:
		a.logger().Error("pick fact fields: entry read failed", "err", err)
		a.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "lookup failed"})
		return
	}
	sc := e.Schema
	if sc == nil {
		if sc, err = c.Entities.GetSchema(ctx, e.SchemaID); err != nil {
			a.logger().Error("pick fact fields: schema read failed", "err", err)
			a.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "lookup failed"})
			return
		}
	}
	var attrs map[string]any
	if len(e.Attributes) > 0 {
		_ = jsonx.Unmarshal(e.Attributes, &attrs, jsonx.StoredLoose)
	}
	leaves := schemaform.ScalarLeaves(sc.Schema)
	out := factFieldsJSON{
		Entry:  factEntryJSON{ID: e.ID.String(), Label: e.Name, Locale: e.Locale},
		Fields: make([]factFieldJSON, 0, len(leaves)),
	}
	for _, l := range leaves {
		out.Fields = append(out.Fields, factFieldJSON{Path: l.Path, Label: l.Label, Type: l.Type, Value: factPreview(attrs, l.Path)})
	}
	a.writeJSON(w, http.StatusOK, out)
}

// factPreview reads the scalar at a dotted path of the stored attributes as text, capped for the dialog
// preview; a missing value, list or object is "".
func factPreview(attrs map[string]any, path string) string {
	var cur any = attrs
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[seg]
	}
	var s string
	switch x := cur.(type) {
	case string:
		s = x
	case bool:
		s = strconv.FormatBool(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			s = strconv.FormatInt(int64(x), 10)
		} else {
			s = strconv.FormatFloat(x, 'f', -1, 64)
		}
	}
	if r := []rune(s); len(r) > factValueMaxRunes {
		s = string(r[:factValueMaxRunes])
	}
	return s
}
