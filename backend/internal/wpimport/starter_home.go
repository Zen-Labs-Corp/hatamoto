package wpimport

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/firstboot"
	"hatamoto.dev/core/internal/jsonx"
)

// adoptStarterHome lets the WordPress front page take over the first-boot home
// page of an empty site. Without it the front page is imported beside the
// starter page: it takes "home-2" when its slug is "home" (the usual case), and
// "This site is up and running" stays public at /home/.
//
// Only a starter home nobody has edited is taken (firstboot.IsUntouchedHome),
// and only when it is still the page served at "/". The front page's import key
// is written onto it, so the content step updates it in place like an earlier
// import of the same page: the id stays and a re-sync finds it by its key. Its
// starter layout is taken off in the same statement, because a write without a
// page_doc keeps the stored one (entity.normalizeDoc) and the starter sections
// would stay on top of the imported text. That statement re-checks the layout,
// so a page edited in the meantime is left alone. The slug becomes the
// WordPress one; the import never writes redirects for a slug change, so none
// is made from /home/.
func (r *Runner) adoptStarterHome(ctx context.Context) {
	if r.state == nil || r.state.Mode != ModeEmpty || r.dump.Site.ShowOnFront != "page" || r.dump.Site.FrontPageID == 0 {
		return
	}
	frontID := fmt.Sprint(r.dump.Site.FrontPageID)
	if _, again := r.prior[frontID]; again {
		return // imported by an earlier run: it has its own entity
	}
	var front *Item
	for i := range r.dump.Items {
		if r.dump.Items[i].ID == frontID {
			front = &r.dump.Items[i]
			break
		}
	}
	pageSchema, ok := r.schemaOf["page"]
	if front == nil || front.Type != "page" || front.Status != wpPublish || front.ParentID != "" || front.ShopRole != "" || !ok {
		return // a WooCommerce page on the front is a draft here: the starter home stays (finish)
	}
	home, err := r.d.Entities.GetEntityByParentSlug(ctx, nil, "home", pageSchema)
	if err != nil {
		if !errors.Is(err, entity.ErrEntityNotFound) {
			r.res.Warnings = append(r.res.Warnings, "starter home page not checked: "+err.Error())
		}
		return
	}
	doc, ok := untouchedStarterHome(home)
	if home.Status != entity.StatusPublished || !ok {
		return
	}
	if cfg, err := r.d.Site.Get(ctx); err != nil || (cfg.HomepageEntityID != uuid.Nil && cfg.HomepageEntityID != home.ID) {
		return // the owner chose another home page
	}
	homeVersion := home.Version
	tag, err := r.d.DB.Pool().Exec(ctx, `
		UPDATE hatamoto_entities
		   SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('import_key', $2::text),
		       attributes = attributes - 'page_doc' - 'page_sections'
		 WHERE id = $1 AND NOT (COALESCE(metadata, '{}'::jsonb) ? 'import_key')
		   AND attributes->'page_doc' = $3::jsonb`, home.ID, r.key(frontID), string(doc))
	if err != nil {
		r.res.Warnings = append(r.res.Warnings, "starter home page not replaced: "+err.Error())
		return
	}
	if tag.RowsAffected() == 1 {
		r.adoptedHome, r.adoptedHomeVersion = frontID, homeVersion
		r.say("content", "the WordPress front page %q replaces the starter home page", front.Title)
	}
}

// untouchedStarterHome returns the page_doc of the first-boot home page, when
// the page is still that page word for word and no import has claimed it.
func untouchedStarterHome(e *entity.Entity) (jsontext.Value, bool) {
	var a struct {
		Doc jsontext.Value `json:"page_doc"`
	}
	var meta map[string]any
	if jsonx.Unmarshal(e.Attributes, &a, jsonx.StoredLoose) != nil || len(a.Doc) == 0 {
		return nil, false
	}
	if len(e.Metadata) > 0 && (jsonx.Unmarshal(e.Metadata, &meta, jsonx.StoredLoose) != nil || meta["import_key"] != nil) {
		return nil, false
	}
	var doc any
	if jsonx.Unmarshal(a.Doc, &doc) != nil || !firstboot.IsUntouchedHome(e.Name, doc) {
		return nil, false
	}
	return a.Doc, true
}
