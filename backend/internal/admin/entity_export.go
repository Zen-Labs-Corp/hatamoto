package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/entitycsv"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the export page. The column labels name fixed columns; the CSV header uses
// the column ids, so files do not change with the language.
var (
	msgEntitiesExportTitle         = i18n.AM("admin.entities.export_title", "Export {types} as CSV")
	msgEntitiesExportDesc          = i18n.AM("admin.entities.export_desc", "Choose the columns. The file opens in a spreadsheet and can be imported again.")
	msgEntitiesExportAllStatuses   = i18n.AM("admin.entities.export_all_statuses", "All statuses")
	msgEntitiesExportChooseTitle   = i18n.AM("admin.entities.export_choose_title", "Choose the columns")
	msgEntitiesExportChooseOne     = i18n.AM("admin.entities.export_choose_one", "Choose at least one column.")
	msgEntitiesExportBack          = i18n.AM("admin.entities.export_back", "Back to the export")
	msgEntitiesExportUnknownStatus = i18n.AM("admin.entities.export_unknown_status", "Unknown status")
	msgEntitiesExportUnknownBody   = i18n.AM("admin.entities.export_unknown_status_body", "That status does not exist.")
	msgEntitiesExportColKey        = i18n.AM("admin.entities.export_col_key", "Key")
	msgEntitiesExportColPublished  = i18n.AM("admin.entities.export_col_published_at", "Published at")
	msgEntitiesExportColParentKey  = i18n.AM("admin.entities.export_col_parent_key", "Parent key")
	msgEntitiesExportColOrder      = i18n.AM("admin.entities.export_col_order", "Order (not imported)")
	msgEntitiesExportColID         = i18n.AM("admin.entities.export_col_id", "ID (not imported)")
	msgEntitiesExportColPageDoc    = i18n.AM("admin.entities.export_col_page_doc", "{path} (JSON, builder tree)")
	_                              = i18n.AM("admin.entities.export_columns", "Columns")
	_                              = i18n.AM("admin.entities.export_columns_desc", "A column named attr:name is an attribute of the entry. Lists are joined with a vertical bar.")
	_                              = i18n.AM("admin.entities.export_columns_legend", "Columns to include")
	_                              = i18n.AM("admin.entities.export_which", "Which entries")
	_                              = i18n.AM("admin.entities.export_download", "Download CSV")
)

// entityExportData is the column chooser of the entity CSV export.
type entityExportData struct {
	Title, Description string
	Type               string
	Back               string
	Action             string
	Columns            []entitycsv.Column
	Statuses           []ui.Option
}

var errChooseColumn = errors.New("choose at least one column")

var exportStatuses = []struct{ Value, Label string }{
	{"", msgEntitiesExportAllStatuses}, {"draft", msgEntitiesStatusDraft}, {"published", msgEntitiesStatusPublished},
	{"scheduled", msgEntitiesStatusScheduled}, {"archived", msgEntitiesStatusArchived},
}

// exportColumnLabels are the message ids of the fixed columns, by column id.
var exportColumnLabels = map[string]string{
	entitycsv.ColKey: msgEntitiesExportColKey, entitycsv.ColName: msgCommonName, entitycsv.ColSlug: msgEntitiesSlug,
	entitycsv.ColStatus: msgEntitiesStatus, entitycsv.ColPublishedAt: msgEntitiesExportColPublished, entitycsv.ColLocale: msgEntitiesLocale,
	entitycsv.ColParentKey: msgEntitiesExportColParentKey, entitycsv.ColOrder: msgEntitiesExportColOrder, entitycsv.ColID: msgEntitiesExportColID,
}

// exportColumns is cols with labels in l's language. A fixed column maps by id; an attribute
// column's label is its path (data), except page_doc, which gets the "(JSON, builder tree)"
// note. The CSV header uses ids, so files are unchanged.
func exportColumns(l i18n.Localizer, cols []entitycsv.Column) []entitycsv.Column {
	out := make([]entitycsv.Column, len(cols))
	for i, c := range cols {
		out[i] = c
		if id, ok := exportColumnLabels[c.ID]; ok {
			out[i].Label = l.T(id)
		} else if path, ok := strings.CutPrefix(c.ID, entitycsv.AttrPrefix); ok && c.Label != path {
			out[i].Label = l.T(msgEntitiesExportColPageDoc, i18n.A("path", path))
		}
	}
	return out
}

// exportSchema finds the exportable type of the request, answering 404 itself.
func (a *Admin) exportSchema(w http.ResponseWriter, r *http.Request) *entity.EntitySchema {
	if a.deps.Content.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return nil
	}
	sc := a.orderSchema(r, r.URL.Query().Get("type"))
	if sc == nil {
		a.entityTypeNotFound(w, r)
	}
	return sc
}

func (a *Admin) handleEntityExportForm(w http.ResponseWriter, r *http.Request) {
	sc := a.exportSchema(w, r)
	if sc == nil {
		return
	}
	l := a.requestLocalizer(r)
	plural := typePluralFor(sc.Slug, sc.Name)
	back := a.adminPath + "/entities?type=" + url.QueryEscape(sc.Slug)
	d := entityExportData{
		Title:       l.T(msgEntitiesExportTitle, i18n.A("types", plural)),
		Description: l.T(msgEntitiesExportDesc),
		Type:        sc.Slug, Back: back, Action: a.adminPath + "/entities/export.csv",
		Columns: exportColumns(l, entitycsv.AvailableColumns(sc.Schema)),
	}
	for _, s := range exportStatuses {
		d.Statuses = append(d.Statuses, ui.Option{Value: s.Value, Label: l.T(s.Label), Selected: s.Value == ""})
	}
	v := a.NewView(w, r, d.Title)
	v.Data = d
	a.Render(w, r, http.StatusOK, "entities/export", v)
}

// handleEntityExport streams the chosen columns of one type as CSV, a page at
// a time, so a large type never sits in memory.
func (a *Admin) handleEntityExport(w http.ResponseWriter, r *http.Request) {
	sc := a.exportSchema(w, r)
	if sc == nil {
		return
	}
	q := r.URL.Query()
	cols, err := entitycsv.PickColumns(sc.Schema, q["col"])
	if err == nil && len(cols) == 0 {
		err = errChooseColumn
	}
	if err != nil {
		back := a.adminPath + "/entities/export?type=" + url.QueryEscape(sc.Slug)
		if errors.Is(err, errChooseColumn) {
			a.errorBackT(w, r, http.StatusBadRequest, msgEntitiesExportChooseTitle, msgEntitiesExportChooseOne, back, msgEntitiesExportBack)
			return
		}
		// A hand-edited address: the developer's text passes through.
		l := a.requestLocalizer(r)
		a.ErrorBack(w, r, http.StatusBadRequest, l.T(msgEntitiesExportChooseTitle), sentence(err.Error()), back, l.T(msgEntitiesExportBack))
		return
	}
	filter := &entity.ListEntitiesFilter{SchemaID: &sc.ID, Sort: "created", Asc: true}
	status := q.Get("status")
	if status != "" {
		st := entity.EntityStatus(status)
		if !entity.ValidStatus(st) {
			a.errorT(w, r, http.StatusBadRequest, msgEntitiesExportUnknownStatus, msgEntitiesExportUnknownBody)
			return
		}
		filter.Status = &st
	}

	ents := a.deps.Content.Entities
	parents := map[uuid.UUID]string{}
	opt := entitycsv.ExportOptions{Type: sc.Slug, ParentKey: func(id uuid.UUID) string {
		if k, ok := parents[id]; ok {
			return k
		}
		k := ""
		if p, err := ents.GetEntity(r.Context(), id); err == nil {
			k = entitycsv.ExportKey(p.Metadata, sc.Slug, p.ID)
		}
		parents[id] = k
		return k
	}}

	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+sc.Slug+"-"+time.Now().UTC().Format("20060102")+`.csv"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)

	written, page, truncated := 0, 1, false
	next := func() ([]*entity.Entity, error) {
		res, err := ents.ListEntitiesWithOffset(r.Context(), filter, &entity.OffsetPage{Page: page, Limit: exportPageSize})
		if err != nil {
			return nil, err
		}
		page++
		items := res.Items
		if written >= exportMaxRows {
			truncated = len(items) > 0
			return nil, nil
		}
		if room := exportMaxRows - written; len(items) > room {
			items, truncated = items[:room], true
		}
		written += len(items)
		_ = rc.Flush()
		if r.Context().Err() != nil {
			return nil, nil
		}
		return items, nil
	}
	if err := entitycsv.WriteCSV(w, cols, next, opt); err != nil {
		// The status line is gone; end the file visibly rather than silently short.
		a.logger().Error("export entities failed", "err", err)
		_, _ = w.Write([]byte("# export stopped: the database could not be read\n"))
	} else if truncated {
		_, _ = w.Write([]byte("# export truncated at " + strconv.Itoa(exportMaxRows) + " rows; filter by status to export the rest\n"))
	}
	a.audit(r, "entity.export_csv", sc.Slug, map[string]any{"rows": written, "columns": len(cols), "status": status})
}
