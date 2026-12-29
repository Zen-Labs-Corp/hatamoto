package admin

import (
	"context"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seopanel"
)

// answersLede is the heading note of the Answers section.
const answersLede = "How quotable your pages are to AI answer tools, and how often AI agents fetch them. The score is a rule-based estimate."

// answersParam is the pager's query param; "page" is left for the page detail.
const answersParam = "apage"

// answersPage is the body of the Answers section.
type answersPage struct {
	Rows ui.AiaRows
}

// buildAnswers lists the published pages AI agents fetched most, each scored
// for quotable facts. At most analyticsPerPage entities are read per request.
func (a *Admin) buildAnswers(ctx context.Context, q url.Values, rg agents.Range, _ bool) (any, error) {
	stats, ok := a.agentStats()
	if !ok {
		return nil, errNoService
	}
	pg := atoiMin(q.Get(answersParam), 1)
	rows, total, err := stats.TopPublishedPages(ctx, rg, agents.Page{Limit: analyticsPerPage, Offset: (pg - 1) * analyticsPerPage})
	if err != nil {
		return nil, err
	}
	if last := (total + analyticsPerPage - 1) / analyticsPerPage; pg > last && last > 0 { // the range got shorter
		pg = last
		if rows, total, err = stats.TopPublishedPages(ctx, rg, agents.Page{Limit: analyticsPerPage, Offset: (pg - 1) * analyticsPerPage}); err != nil {
			return nil, err
		}
	}
	p := &answersPage{Rows: ui.AiaRows{
		Caption: "Pages, most read by AI first",
		Columns: []string{"Page", "AI fetches", "Quotable facts", "Quotable"},
		Right:   []bool{false, true, true, true},
		Empty:   "No AI fetches yet in this period. Pages appear here once an AI agent reads them.",
		Page: ui.Pagination{Page: pg, PerPage: analyticsPerPage, Total: total, BaseURL: a.adminPath + "/analytics/answers",
			Param: answersParam, Query: analyticsViewCarry(q), Fragment: "w-an-list", Label: "Answers pagination"},
	}}
	for _, r := range rows {
		name := r.Path
		if r.EntityName != nil && *r.EntityName != "" {
			name = *r.EntityName
		}
		cell := ui.AiaCell{Text: name, Mono: r.Path}
		if r.EntityID != nil {
			c := analyticsViewCarry(q)
			c.Set("page", r.EntityID.String())
			cell.Href = a.adminPath + "/analytics/answers?" + c.Encode()
		}
		cells := []ui.AiaCell{cell, {Text: fmtNum(r.Hits)}}
		p.Rows.Rows = append(p.Rows.Rows, append(cells, a.quotableCells(ctx, r.EntityID)...))
	}
	return p, nil
}

// quotableCells are the "Quotable facts" and "Quotable" cells of one page. A
// page that cannot be scored says why and never shows 0%.
func (a *Admin) quotableCells(ctx context.Context, id *uuid.UUID) []ui.AiaCell {
	notScored := ui.AiaCell{Text: "Not scored", Muted: true}
	notChecked := []ui.AiaCell{{Text: "Not checked", Muted: true}, notScored}
	store := a.deps.Content.Entities
	if id == nil || store == nil {
		return notChecked
	}
	e, err := store.GetEntity(ctx, *id)
	if err != nil {
		a.logger().Warn("answers: entity read failed", "entity", id.String(), "err", err)
		return notChecked
	}
	body, blocks := entityBody(e)
	if blocks {
		return []ui.AiaCell{{Text: "Built with blocks", Muted: true}, notScored}
	}
	qa := seopanel.PageQuotability(body, e.Locale)
	if !qa.Supported {
		return []ui.AiaCell{{Text: "English only", Muted: true}, notScored}
	}
	pct, ok := qa.Percent()
	if !ok {
		return []ui.AiaCell{{Text: "No text", Muted: true}, notScored}
	}
	return []ui.AiaCell{{Text: strconv.Itoa(qa.Quotable) + " of " + strconv.Itoa(qa.Total)}, {Text: strconv.Itoa(pct) + "%"}}
}

// entityBody is the HTML body of a page; blocks is true when the text lives
// in the page builder instead (nothing to score).
func entityBody(e *entity.Entity) (body string, blocks bool) {
	attrs := attrsMap(e.Attributes)
	body = str(attrs, "content")
	if body == "" {
		body = str(attrs, "body")
	}
	return body, body == "" && hasBlocks(attrs)
}

// hasBlocks reports whether the body lives in the page builder (page_doc or
// page_sections), which this screen does not read yet.
func hasBlocks(attrs map[string]any) bool {
	for _, k := range []string{"page_doc", "page_sections"} {
		switch v := attrs[k].(type) {
		case nil:
		case string:
			if v != "" {
				return true
			}
		case []any:
			if len(v) > 0 {
				return true
			}
		case map[string]any:
			if len(v) > 0 {
				return true
			}
		default:
			return true
		}
	}
	return false
}
