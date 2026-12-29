package wpimport

import (
	"context"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// buildLayout converts one item's page-builder layout; ok is false when the
// item has none this importer reads.
func buildLayout(it *Item, builders []string, env layoutEnv) (layoutResult, bool) {
	if raw := it.Meta[elementorDataKey]; raw != "" && builtWithElementor(it.Meta) {
		if els, err := parseElementorData(raw); err == nil && len(els) > 0 {
			return elementorLayout(els, RouteJSON, it.ID, env), true
		}
	}
	if slices.Contains(builders, "Elementor") {
		if els, err := elementorFromHTML(it.Content); err == nil && len(els) > 0 {
			applyElementorCSS(els, it.ElementorCSS)
			return elementorLayout(els, RouteHTML, it.ID, env), true
		}
		return layoutResult{Builder: "Elementor", Route: RouteHTML, Note: "layout could not be read: text kept as HTML"}, true
	}
	return layoutResult{}, false
}

// builderType reports whether items of itemType take a page_doc: the schema is
// "page" or declares page_sections, and is not a post-editor type.
func (r *Runner) builderType(ctx context.Context, itemType string) bool {
	sc, err := r.schema(ctx, r.schemaOf[itemType])
	if err != nil || sc == nil || !entity.EligibleForPageDoc(sc) {
		return false
	}
	if sc.Slug == "page" {
		return true
	}
	var s struct {
		Properties map[string]any `json:"properties"`
	}
	if jsonx.Unmarshal(sc.Schema, &s) != nil {
		return false
	}
	_, ok := s.Properties["page_sections"]
	return ok
}

// layoutPalette maps the design profile colours to palette tokens.
func (r *Runner) layoutPalette() map[string]string {
	if r.res == nil || r.res.Design == nil {
		return nil
	}
	c := r.res.Design.Profile.Colors
	pal := map[string]string{}
	for _, x := range []struct{ hex, tok string }{{c.Background, "bg"}, {c.Accent, "accent"}, {c.Text, "text"}, {c.Primary, "primary"}} {
		if designHexRe().MatchString(x.hex) {
			pal[x.hex] = x.tok
		}
	}
	return pal
}

// layoutAttrs sets attrs["page_doc"] from the item's page-builder layout and
// reports whether it did (the caller then sets ReplacePaths). The report line
// is recorded only when !withEntities: buildItem runs twice.
func (r *Runner) layoutAttrs(ctx context.Context, it *Item, attrs map[string]any, withEntities bool) bool {
	builders := DetectBuilders(it.Content)
	_, hasData := it.Meta[elementorDataKey]
	isElementor := hasData && builtWithElementor(it.Meta) || slices.Contains(builders, "Elementor")
	if !r.builderType(ctx, it.Type) {
		if isElementor && !withEntities {
			r.builderResult().PlainItems++
		}
		return false
	}
	if r.edited[it.ID] {
		if isElementor && !withEntities {
			r.recordBuilderPage(it, layoutResult{Builder: "Elementor", Route: RouteJSON, Note: "edited in Hatamoto since the import: layout left alone"})
		}
		return false
	}
	rw := r.newRewriter(ctx, withEntities)
	// A builder layout stores its links as written; the page renderer does
	// not resolve them as it does a body's, so they get the public form
	// here, or every internal link of the layout answers with a redirect to
	// the trailing-slash address.
	if !r.slashRead {
		r.loadSlash(ctx)
		r.slashRead = true
	}
	rw.Public = r.publicPath
	env := layoutEnv{
		media: func(raw string) string {
			if u := r.mediaURL(ctx, raw); strings.HasPrefix(u, "/media/") {
				return u
			}
			return ""
		},
		rewrite: func(h string) string {
			out, _ := rw.Rewrite(h)
			return entity.SanitizeRichText(out)
		},
		formSlug: func(key string) (string, bool) { s, ok := r.formSlugs[key]; return s, ok },
		palette:  r.layoutPalette(),
	}
	page := *it
	page.Content = withoutShopParts(it.Content)
	res, ok := buildLayout(&page, builders, env)
	if !ok {
		return false
	}
	if !withEntities {
		r.recordBuilderPage(it, res)
		if res.Doc != nil {
			r.recordDeviceRows(it, Converted{DeviceRows: res.DeviceOnly})
		}
	}
	if res.Doc == nil {
		return false
	}
	attrs["page_doc"] = res.Doc
	return true
}
