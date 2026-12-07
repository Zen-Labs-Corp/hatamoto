package wpimport

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// diviSource is the body a Divi layout is built from: Content when it still
// holds the shortcodes (rawBodies: it is a raw body), else Raw, which a REST
// import in edit context fills. ok is false when neither has Divi shortcodes.
func diviSource(it *Item, rawBodies bool) (body string, raw bool, ok bool) {
	if strings.Contains(it.Content, "[et_pb_") {
		return it.Content, rawBodies, true
	}
	if strings.Contains(it.Raw, "[et_pb_") {
		return it.Raw, true, true
	}
	return "", false, false
}

// diviEligibleSchema reports whether the builder is the editor of sc: the
// page type, a reusable-block type, or a type that declares page_sections;
// never a post-editor type or a person.
func diviEligibleSchema(sc *entity.EntitySchema) bool {
	if sc == nil || entity.IsPostEditorSchema(sc) || sc.Slug == "person" {
		return false
	}
	if sc.Slug == "page" || entity.IsReuseSchema(sc) {
		return true
	}
	var s struct {
		Properties map[string]jsontext.Value `json:"properties"`
	}
	if jsonx.Unmarshal(sc.Schema, &s, jsonx.Stored) != nil {
		return false
	}
	_, ok := s.Properties["page_sections"]
	return ok
}

// diviEligible reports whether items of the WordPress type typ get a layout.
func (r *Runner) diviEligible(ctx context.Context, typ string) bool {
	slug, ok := r.schemaOf[typ]
	if !ok {
		return false
	}
	sc, err := r.schema(ctx, slug)
	return err == nil && diviEligibleSchema(sc)
}

func (r *Runner) diviResult() *DiviResult {
	if r.res.Divi == nil {
		r.res.Divi = &DiviResult{}
	}
	return r.res.Divi
}

func diviPagePath(it *Item) string { return firstNonEmpty(pathOf(it.Link), "/"+it.Slug) }

// diviKeep reports whether an item edited in Hatamoto is left alone: its body
// holds Divi shortcodes and its type is built with the builder.
func (r *Runner) diviKeep(ctx context.Context, it *Item) bool {
	if _, _, ok := diviSource(it, r.dump.RawBodies); !ok || !r.diviEligible(ctx, it.Type) {
		return false
	}
	r.diviResult().add(DiviPage{Path: diviPagePath(it), Note: diviEditedNote})
	return true
}

var diviHrefRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`href="([^"]*)"`) })

// diviAttrs returns {"page_doc": doc} for an item whose Divi layout can be
// kept, nil otherwise. The first pass (withEntities false) records the report
// line; the second only resolves links to imported entities again.
func (r *Runner) diviAttrs(ctx context.Context, it *Item, withEntities bool) map[string]any {
	body, raw, ok := diviSource(it, r.dump.RawBodies)
	if !ok {
		return nil
	}
	if !r.diviEligible(ctx, it.Type) {
		if !withEntities {
			r.diviResult().Posts++
		}
		return nil
	}
	page := DiviPage{Path: diviPagePath(it)}
	record := func() {
		if !withEntities {
			r.diviResult().add(page)
		}
	}
	root, parsed, _ := parseDivi(body)
	if !parsed {
		page.Note = "layout not kept (too complex), text kept (attribute text past the limit may be lost)"
		record()
		return nil
	}
	rw := r.diviRewriter(ctx, withEntities)
	rewrite := func(h string) string {
		out, _ := rw.Rewrite(h)
		return entity.SanitizeRichText(out)
	}
	doc, st, reason := diviDoc(root, diviEnv{
		media:    r.mediaByID,
		forms:    r.formSlugs,
		palette:  diviPaletteOf(r.res.Design),
		mediaURL: func(u string) string { return r.diviMediaURL(ctx, u) },
		rewrite:  rewrite,
		href: func(u string) string {
			out, _ := rw.Rewrite(`<a href="` + html.EscapeString(u) + `">x</a>`)
			if m := diviHrefRe().FindStringSubmatch(out); m != nil {
				return html.UnescapeString(m[1])
			}
			return ""
		},
		raw: raw,
	})
	page.Mapped, page.Dropped, page.Forms = st.Mapped, st.Dropped, st.Forms
	if reason == "" {
		if err := diviCheckDoc(doc); err != nil {
			reason = "not valid"
		}
	}
	if reason != "" {
		page.Note = fmt.Sprintf("layout not kept (%s), text kept", reason)
		record()
		return nil
	}
	page.Layout = true
	record()
	return map[string]any{"page_doc": doc}
}

// diviStaleDoc is the page doc that replaces a layout an earlier run wrote
// (node ids dv-N) when this run keeps none: the converted body as one text
// block. Without it the seam keeps the stored doc and the page shows the old
// layout instead of the new text. nil when there is nothing to replace.
func (r *Runner) diviStaleDoc(ctx context.Context, it *Item, content string) *builder.Doc {
	if !r.diviEligible(ctx, it.Type) {
		return nil
	}
	id, ok, err := r.st.Lookup(ctx, KindEntity, it.ID)
	if err != nil || !ok {
		return nil
	}
	ent, err := r.d.Entities.GetEntity(ctx, id)
	if err != nil {
		return nil
	}
	var stored struct {
		Doc struct {
			Nodes []struct {
				ID string `json:"id"`
			} `json:"nodes"`
		} `json:"page_doc"`
	}
	if jsonx.Unmarshal(ent.Attributes, &stored, jsonx.StoredLoose) != nil || len(stored.Doc.Nodes) == 0 ||
		!strings.HasPrefix(stored.Doc.Nodes[0].ID, "dv-") {
		return nil
	}
	root := &diviNode{Kids: []*diviNode{{Inner: content}}}
	doc, _, reason := diviDoc(root, diviEnv{plain: true})
	if reason != "" || diviCheckDoc(doc) != nil {
		return nil
	}
	return doc
}

// diviMediaURL imports a layout image like the body Rewriter does: only files
// in a wp-content or wp-includes tree are fetched, nothing else a page names.
func (r *Runner) diviMediaURL(ctx context.Context, raw string) string {
	if !wpContentURL(raw) {
		return ""
	}
	return r.mediaURL(ctx, raw)
}

// diviRewriter is the link and media rewriter of bodyOf, for the text and
// links inside a layout.
func (r *Runner) diviRewriter(ctx context.Context, withEntities bool) *Rewriter {
	rw := &Rewriter{Hosts: r.hosts, Media: r.resolveMedia(ctx), Path: func(p string) (string, bool) {
		np, ok := r.termPaths[normPath(p)]
		return np, ok
	}}
	if withEntities {
		site, _ := r.siteLanguage(ctx)
		rw.Entity = func(p string, q url.Values) (EntityRef, bool) { return r.entityFor(site, p, q) }
	}
	return rw
}
