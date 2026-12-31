package wpimport

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
)

// diviPartSlot maps a Theme Builder layout to the layout part slot it fills.
var diviPartSlot = map[string]string{"et_header_layout": builder.SlotHeader, "et_footer_layout": builder.SlotFooter}

// importDiviParts saves the Theme Builder headers and footers of an export
// file as layout parts. None is switched on: that replaces the theme's own
// header or footer on every page, which is the owner's choice. A part an
// earlier run saved is left alone, so edits to it stay.
func (r *Runner) importDiviParts(ctx context.Context) error {
	if len(r.dump.DiviParts) == 0 {
		return nil
	}
	missed := map[string]int{}
	var saved []string
	sc, err := r.schema(ctx, entity.PartSchemaSlug)
	usable := err == nil && entity.IsPartSchema(sc)
	for i := range r.dump.DiviParts {
		it := &r.dump.DiviParts[i]
		if _, again := r.prior[it.ID]; again {
			continue
		}
		if !usable {
			missed[it.Type]++
			continue
		}
		name, err := r.importDiviPart(ctx, it)
		if err != nil {
			missed[it.Type]++
			r.say("layout-parts", "%s %s: %v", it.Type, it.ID, err)
			continue
		}
		saved = append(saved, fmt.Sprintf("%q", name))
	}
	if len(saved) > 0 {
		r.res.Warnings = append(r.res.Warnings, "Divi Theme Builder: "+strings.Join(saved, ", ")+" saved as "+plural(len(saved), "layout part", "layout parts")+
			", not switched on. Choose it under Theme > Layout parts; the built-in default theme has no layout parts, the themes of the registry do.")
	}
	if w := diviLayoutWarning(missed); w != "" {
		r.res.Warnings = append(r.res.Warnings, w)
	}
	return nil
}

func (r *Runner) importDiviPart(ctx context.Context, it *Item) (name string, err error) {
	slot := diviPartSlot[it.Type]
	r.schemaOf[it.Type] = entity.PartSchemaSlug
	attrs := r.diviAttrs(ctx, it, true) // after the content: its links resolve to the imported pages
	if attrs == nil {
		return "", errors.New("the layout could not be kept")
	}
	attrs["slot"] = slot
	raw, err := jsonx.Marshal(attrs)
	if err != nil {
		return "", err
	}
	name = "Divi " + slot
	if len(r.dump.DiviParts) > 1 {
		name += " " + it.ID // several templates: their titles are often all "Global"
	}
	r.noteEntityVersions(ctx, []string{r.key(it.ID)})
	res, err := r.d.Entities.Import(ctx, r.opts.Actor, entity.ImportBatch{Source: SourceName, Items: []entity.ImportItem{{
		Key: r.key(it.ID), SchemaSlug: entity.PartSchemaSlug, Name: name, Slug: "divi-" + slot + "-" + it.ID, Status: entity.StatusPublished, Attributes: raw,
	}}})
	if err != nil {
		return "", err
	}
	if len(res.Items) != 1 {
		return "", errors.New("not saved")
	}
	if res.Items[0].Err != nil {
		return "", res.Items[0].Err
	}
	ent, err := r.d.Entities.GetEntity(ctx, res.Items[0].ID)
	if err != nil {
		return "", err
	}
	if !res.Items[0].Unchanged {
		r.ledgerEntity(ctx, ent, r.key(it.ID), res.Items[0].Created)
	}
	return name, r.st.Put(ctx, r.run.ID, KindEntity, it.ID, ent.ID, stamp(ent.UpdatedAt))
}

// menu maps Divi's menu module to the site's header menu, with the logo it shows.
func (b *diviBuilder) menu(n *diviNode) *builder.Node {
	a := n.Attrs
	m := &builder.Node{T: "menu", P: map[string]any{"location": menu.LocationHeader}}
	logo := b.image(a["logo"], a["logo_alt"], firstNonEmpty(a["logo_url"], "/"), "")
	if logo == nil {
		return m
	}
	logo.S = map[string]map[string]string{"base": {"w": "160px"}}
	box := b.box("", map[string]map[string]string{"base": {"dir": "row", "ai": "center", "jc": "between", "gap": "space-6", "wrap": "wrap"}}, []*builder.Node{logo, m})
	box.P = map[string]any{"layout": "flex"}
	return box
}
