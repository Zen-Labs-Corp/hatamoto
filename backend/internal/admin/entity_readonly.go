package admin

import (
	"net/http"
	"sort"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// readOnlyData feeds entities/readonly: an entity the signed-in user may read but not change.
type readOnlyData struct {
	Name, SchemaName, Status string
	BannerTitle, BannerBody  string
	Tabs                     []ui.Tab
	Fields                   []diffRow // Left holds the value
}

// Admin text of the read-only entity page.
var (
	msgEntitiesRoCannotChangeTitle = i18n.AM("admin.entities.ro_cannot_change_title", "You cannot change this entry")
	msgEntitiesRoCannotChangeBody  = i18n.AM("admin.entities.ro_cannot_change_body", "It is no longer a draft. An editor or reviewer can change it.")
	msgEntitiesRoWrittenBy         = i18n.AM("admin.entities.ro_written_by", "Written by {name}")
	msgEntitiesRoWrittenByUnknown  = i18n.AM("admin.entities.ro_written_by_unknown", "Written by another user")
	msgEntitiesRoAuthorsOwn        = i18n.AM("admin.entities.ro_authors_own", "Authors edit their own content.")
	_                              = i18n.AM("admin.entities.ro_content_aria", "Content of this entry")
	_                              = i18n.AM("admin.entities.ro_caption", "Content of {name}")
	_                              = i18n.AM("admin.entities.ro_value", "Value")
	_                              = i18n.AM("admin.entities.ro_empty_title", "No content")
	_                              = i18n.AM("admin.entities.ro_empty_body", "Nothing is saved in this entry yet.")
)

// writerName is the display name of the user who wrote e, never the email. The
// bool is false when the creator is unknown or has no name.
func (a *Admin) writerName(r *http.Request, e *entity.Entity) (string, bool) {
	if e.CreatedBy == nil || a.deps.Users == nil {
		return "", false
	}
	u, err := a.deps.Users.GetByID(r.Context(), *e.CreatedBy)
	if err != nil || u == nil || u.Name == nil || *u.Name == "" {
		return "", false
	}
	return *u.Name, true
}

// isEntityCreator reports whether the signed-in user created e.
func isEntityCreator(r *http.Request, e *entity.Entity) bool {
	u := userFrom(r.Context())
	if u == nil || e.CreatedBy == nil {
		return false
	}
	id, err := uuid.Parse(u.ID)
	return err == nil && id == *e.CreatedBy
}

// renderEntityReadOnly shows e without save controls and says who wrote it.
func (a *Admin) renderEntityReadOnly(w http.ResponseWriter, r *http.Request, e *entity.Entity, sc *entity.EntitySchema) {
	d := readOnlyData{Name: e.Name, Status: string(e.Status), Tabs: a.entityTabsFor(r.Context(), e, "details")}
	if sc != nil {
		d.SchemaName = sc.Name
	}
	l := a.requestLocalizer(r)
	if isEntityCreator(r, e) {
		d.BannerTitle = l.T(msgEntitiesRoCannotChangeTitle)
		d.BannerBody = l.T(msgEntitiesRoCannotChangeBody)
	} else {
		if name, ok := a.writerName(r, e); ok {
			d.BannerTitle = l.T(msgEntitiesRoWrittenBy, i18n.A("name", name))
		} else {
			d.BannerTitle = l.T(msgEntitiesRoWrittenByUnknown)
		}
		d.BannerBody = l.T(msgEntitiesRoAuthorsOwn)
	}
	var doc any
	_ = jsonx.Unmarshal(e.Attributes, &doc, jsonx.StoredLoose)
	flat := map[string]string{}
	flatten("", doc, flat)
	paths := make([]string, 0, len(flat))
	for p := range flat {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		d.Fields = append(d.Fields, diffRow{Path: p, Left: clipValue(flat[p])})
	}
	v := a.NewView(w, r, e.Name)
	v.Data = d
	v.Crumbs = a.entityCrumbs(a.requestLocalizer(r), e.Name, e.ID.String())
	a.Render(w, r, http.StatusOK, "entities/readonly", v)
}
