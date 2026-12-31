package admin

import (
	"net/http"
	"slices"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

// mediaAccessPanel is the "Who can open this file" block of the media detail
// page. Disabled shows the choices without letting them change (off-site
// files); Error is shown under the select.
type mediaAccessPanel struct {
	accessPanel
	Disabled bool
	Error    string
	// Gated is the stored level: the Address row then says visitors are asked to sign in.
	Gated bool
}

const mediaOffSiteNote = "Files on this site are served from another address, so they cannot be restricted here."

// mediaAccessPanel builds the block for m: nil when the feature is absent, or
// when the provider gave no options and the item is public. On a POST it shows
// what was posted.
func (a *Admin) mediaAccessPanel(r *http.Request, m *media.Media) *mediaAccessPanel {
	store := a.deps.Content.MediaAccess
	if store == nil {
		return nil
	}
	cur, err := store.Get(r.Context(), m.ID)
	if err != nil {
		a.logger().Error("media access read failed", "err", err, "media", m.ID)
		cur = entity.Access{Level: entity.LevelUnknown}
	}
	shown, errMsg := cur, ""
	if r.Method == http.MethodPost {
		acc, changed, msg := a.postedMediaAccess(r, cur)
		if changed || msg != "" {
			shown, errMsg = acc, msg
		}
	}
	attrs := map[string]any{}
	mergeAccess(attrs, string(shown.Level), shown.Tiers)
	inner := a.accessPanelFor(r.Context(), a.requestLocalizer(r), attrs)
	if inner.Unavailable && !cur.Gated() {
		return nil
	}
	p := &mediaAccessPanel{accessPanel: *inner, Error: errMsg, Gated: cur.Gated()}
	keepStoredLevel(p, shown)
	if inner.Unavailable && inner.Note != "" {
		p.Note = "The access provider did not answer; this file stays " + levelName(cur) + "."
	}
	if store.OffSite() {
		p.Disabled = true
		p.Note = mediaOffSiteNote
	}
	return p
}

// keepStoredLevel adds the stored level as the selected option when the
// provider does not offer it (changed provider, unreadable value), and the
// stored tiers the provider does not offer as checked chips. Otherwise the
// browser would submit the first option, Public, or drop the tiers, and a
// save of the caption would un-gate or narrow the file.
func keepStoredLevel(p *mediaAccessPanel, shown entity.Access) {
	if !shown.Gated() || len(p.Levels) == 0 {
		return
	}
	if !slices.ContainsFunc(p.Levels, func(o ui.Option) bool { return o.Selected }) {
		p.Levels = append(p.Levels, ui.Option{Value: string(shown.Level), Label: levelName(shown) + " (current)", Selected: true})
	}
	if shown.Level != entity.LevelTiers {
		return
	}
	for _, slug := range shown.Tiers {
		if !slices.ContainsFunc(p.Tiers, func(t accessTier) bool { return t.Slug == slug }) {
			p.Tiers = append(p.Tiers, accessTier{Slug: slug, Label: slug + " (current)", Checked: true})
		}
	}
}

func levelName(a entity.Access) string {
	if a.Level == entity.LevelUnknown {
		return "restricted"
	}
	return string(a.Level)
}

// postedMediaAccess reads the posted level. Without the block's marker the
// stored level stays. A gated level on off-site media is refused.
func (a *Admin) postedMediaAccess(r *http.Request, cur entity.Access) (acc entity.Access, changed bool, errMsg string) {
	if r.PostFormValue("_access") != "1" {
		return cur, false, ""
	}
	if lvl := r.PostFormValue("access_level"); lvl == string(cur.Level) && cur.Gated() && lvl != string(entity.LevelTiers) {
		return cur, false, "" // the "(current)" option: nothing to change
	}
	attrs := map[string]any{}
	mergeAccess(attrs, r.PostFormValue("access_level"), r.PostForm["access_tiers"])
	raw, _ := jsonx.Marshal(attrs)
	acc = entity.AccessOf(raw)
	if v, ok := attrs["access"]; ok {
		b, _ := jsonx.Marshal(v)
		if err := entity.ValidateAccess(b); err != nil {
			return cur, false, err.Error()
		}
	}
	if acc.Gated() && a.deps.Content.MediaAccess.OffSite() {
		return cur, false, mediaOffSiteNote
	}
	return acc, !sameAccess(acc, cur), ""
}

func sameAccess(x, y entity.Access) bool {
	if x.Level != y.Level || len(x.Tiers) != len(y.Tiers) {
		return false
	}
	for _, t := range x.Tiers {
		if !slices.Contains(y.Tiers, t) {
			return false
		}
	}
	return true
}
