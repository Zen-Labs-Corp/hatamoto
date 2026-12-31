package admin

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
)

const (
	formsListWindowDays = 2 * submissionDaysShown // 30 days and the 30 before, for the change
	formsListMaxForms   = 20                      // forms the latest-submissions list reads
	formsListLatest     = 5
	formsListExcerpt    = 90
)

// Admin text of the forms list table, its stat strip and the latest submissions.
var (
	msgFormsForm       = i18n.AM("admin.forms.form", "Form")
	msgFormsColStatus  = i18n.AM("admin.forms.col_status", "Status")
	msgFormsColFields  = i18n.AM("admin.forms.col_fields", "Fields")
	msgFormsRecent     = i18n.AM("admin.forms.recent", "Submissions, 30 days")
	msgFormsUnread     = i18n.AM("admin.forms.unread", "Unread")
	msgFormsColLast    = i18n.AM("admin.forms.col_last", "Last one")
	msgFormsColUsed    = i18n.AM("admin.forms.col_used", "Used on")
	msgFormsNever      = i18n.AM("admin.forms.never", "Never")
	msgFormsShareEmbed = i18n.AM("admin.forms.share_embed", "Share and embed")

	msgFormsDeleteRowConfirm = i18n.AM("admin.forms.delete_row_confirm", "The form {name} and all of its submissions are deleted. Pages that embed it stop showing it.")
	msgFormsCountedFrom      = i18n.AM("admin.forms.counted_from", "Counted from the newest {n} per form")
	msgFormsLast14           = i18n.AM("admin.forms.last_14", "Last 14 days")
	msgFormsAcrossForms      = i18n.AP("admin.forms.across_forms", "across {n} forms", "one", "across {n} form")
	msgFormsSpamCaught       = i18n.AM("admin.forms.spam_caught", "Spam caught")
	msgFormsSpamNote         = i18n.AM("admin.forms.spam_note", "never reached your inbox")
	msgFormsActiveForms      = i18n.AM("admin.forms.active_forms", "Active forms")
	msgFormsOfTotal          = i18n.AM("admin.forms.of_total", "of {n}")
	msgFormsNotPlaced        = i18n.AM("admin.forms.not_placed", "Not placed")
	msgFormsNUnread          = i18n.AM("admin.forms.n_unread", "{n} unread")
	msgFormsNPlaces          = i18n.AP("admin.forms.n_places", "{n} places", "one", "{n} place")

	msgFormsLatest      = i18n.AM("admin.forms.latest", "Latest submissions, all forms")
	msgFormsColFrom     = i18n.AM("admin.forms.col_from", "From")
	msgFormsColMessage  = i18n.AM("admin.forms.col_message", "Message")
	msgFormsColReceived = i18n.AM("admin.forms.col_received", "Received")
	msgFormsNewBadge    = i18n.AM("admin.forms.new_badge", "New")
	msgFormsRowFrom     = i18n.AM("admin.forms.row_from", "submission from {name}")
)

// formsListData is the Forms list: the stat strip, the table of forms and the
// latest submissions across them.
type formsListData struct {
	Stats  []ui.Stat
	Table  ui.Table
	Latest ui.Table
	// HasForms is false on an empty site: the page shows the empty state only.
	HasForms bool
}

// formActivity is what one form's 60-day scan yields.
type formActivity struct {
	days          []int // per site-timezone day, oldest first, formsListWindowDays long
	spam30, total int
	capped, ok    bool
	subs          []*form.FormSubmission // newest first, spam left out
}

func (fa formActivity) sum(from, to int) int {
	n := 0
	for _, d := range fa.days[from:to] {
		n += d
	}
	return n
}

// buildFormsList reads each form's submissions once (a 60-day scan) and derives
// the 30-day count, the previous 30 days, the sparkline, spam caught and the
// newest rows from it (only when withLatest: they hold personal data). A form whose scan fails shows dashes and is left out of
// the totals; a capped scan shows a lower bound and no comparison or sparkline.
func (a *Admin) buildFormsList(ctx context.Context, fs FormStore, forms []*form.Form, withLatest bool) formsListData {
	l := a.ctxLocalizer(ctx)
	loc := a.siteLocation(ctx)
	now := analyticsNow().In(loc)
	since := now.AddDate(0, 0, -(formsListWindowDays - 1))
	since = time.Date(since.Year(), since.Month(), since.Day(), 0, 0, 0, 0, loc)

	var usage map[string][]entity.FormPlacement
	usageOK := false
	if fn := a.deps.Growth.FormUsage; fn != nil {
		var err error
		if usage, err = fn(ctx); err != nil {
			a.logger().Error("form usage failed", "err", err)
		} else {
			usageOK = true
		}
	}

	t := ui.Table{
		ID: "forms", Caption: l.T(msgFormsTitle), BaseURL: a.adminPath + "/forms", CSRF: csrfToken(ctx),
		Columns: []ui.Col{
			{Key: "name", Label: l.T(msgFormsForm)}, {Key: "status", Label: l.T(msgFormsColStatus)},
			{Key: "fields", Label: l.T(msgFormsColFields), Align: "right", WideOnly: true},
			{Key: "recent", Label: l.T(msgFormsRecent)}, {Key: "new", Label: l.T(msgFormsUnread)},
			{Key: "last", Label: l.T(msgFormsColLast), WideOnly: true}, {Key: "used", Label: l.T(msgFormsColUsed)},
		},
	}
	var (
		cur, prev, spam, unreadTotal int64
		withUnread, active           int
		anyCapped                    bool
		trend                        = make([]int64, formSparkDays)
		latest                       []latestRow
	)
	for i, f := range forms {
		id := f.ID.String()
		if f.Status == form.StatusActive {
			active++
		}
		fa := a.scanFormActivity(ctx, fs, f, since, now, loc)
		unread, unreadErr := a.formUnread(ctx, fs, f)
		if unreadErr == nil {
			unreadTotal += int64(unread)
			if unread > 0 {
				withUnread++
			}
		}
		last := l.T(msgFormsNever)
		if fa.ok {
			anyCapped = anyCapped || fa.capped
			cur += int64(fa.sum(submissionDaysShown, formsListWindowDays))
			prev += int64(fa.sum(0, submissionDaysShown))
			spam += int64(fa.spam30)
			for d := range trend {
				trend[d] += int64(fa.days[formsListWindowDays-formSparkDays+d])
			}
			if withLatest && i < formsListMaxForms {
				for _, s := range fa.subs[:min(len(fa.subs), formsListLatest)] {
					latest = append(latest, latestRow{f, s})
				}
			}
			last = a.lastOne(l, ctx, fs, f, fa, now)
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: f.Name, Cells: []ui.Cell{
			{Text: f.Name, Link: a.adminPath + "/forms/design/" + id, Sub: f.Slug},
			{Badge: formStatusBadge(l, f.Status)},
			{Text: strconv.Itoa(len(f.Fields))},
			a.recentCell(fa),
			a.unreadCell(l, f, unread, unreadErr),
			{Text: last, Nowrap: true},
			a.usedOnCell(l, ctx, f, usage, usageOK),
		}, Actions: []ui.Action{
			{Label: l.T(msgFormsSubmissions), Href: a.tabURL(f.ID, "", "", 1, "")},
			{Label: l.T(msgFormsShareEmbed), Href: a.adminPath + "/forms/design/" + id + "/share"},
			{Label: l.T(msgCommonEdit), Href: a.adminPath + "/forms/design/" + id},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/forms/delete/" + id, Post: a.adminPath + "/forms/delete/" + id, Danger: true, ConfirmLabel: l.T(msgFormsDeleteForm),
				Confirm: l.T(msgFormsDeleteRowConfirm, i18n.A("name", f.Name))},
		}})
	}

	subsStat := ui.Stat{Label: l.T(msgFormsRecent), Value: fmtNum(cur)}
	if anyCapped {
		subsStat.Value += "+"
		subsStat.Note = l.T(msgFormsCountedFrom, i18n.A("n", fmtNum(submissionTrackerCap)))
	} else if ch := ui.StatChangeOf(cur, prev, fmtNum); ch != nil {
		subsStat.Change = ch
	}
	trendStat := ui.Stat{Label: l.T(msgFormsLast14), Spark: ui.SparkOf(trend)}
	if trendStat.Spark == nil {
		trendStat.Value = "0"
	}
	d := formsListData{
		HasForms: len(forms) > 0,
		Table:    t,
		Stats: []ui.Stat{
			subsStat,
			{Label: l.T(msgFormsUnread), Value: fmtNum(unreadTotal), Note: l.Plural(msgFormsAcrossForms, withUnread)},
			{Label: l.T(msgFormsSpamCaught), Value: fmtNum(spam), Note: l.T(msgFormsSpamNote)},
			{Label: l.T(msgFormsActiveForms), Value: strconv.Itoa(active), Note: l.T(msgFormsOfTotal, i18n.A("n", strconv.Itoa(len(forms))))},
			trendStat,
		},
		Latest: a.latestTable(l, latest, now, loc),
	}
	return d
}

// scanFormActivity runs the one scan a form's row is built from.
func (a *Admin) scanFormActivity(ctx context.Context, fs FormStore, f *form.Form, since, now time.Time, loc *time.Location) formActivity {
	subs, spam, total, capped, err := scanRecentSubmissions(ctx, fs, f.ID, since, submissionTrackerCap)
	if err != nil {
		a.logger().Error("form activity failed", "form", f.ID.String(), "err", err)
		return formActivity{}
	}
	spamDays := submissionDays(spam, now, formsListWindowDays, loc)
	fa := formActivity{
		days: submissionDays(subs, now, formsListWindowDays, loc), total: total, capped: capped, ok: true, subs: subs,
	}
	for _, n := range spamDays[submissionDaysShown:] {
		fa.spam30 += n
	}
	return fa
}

// formUnread counts the form's unread submissions.
func (a *Admin) formUnread(ctx context.Context, fs FormStore, f *form.Form) (int, error) {
	_, n, err := fs.ListSubmissions(ctx, f.ID, &form.ListSubmissionsParams{Limit: 1, Status: form.SubmissionStatusNew})
	if err != nil {
		a.logger().Error("form new count failed", "form", f.ID.String(), "err", err)
	}
	return n, err
}

// lastOne words when the form last heard from a visitor. The scan covers 60
// days; a form quiet for longer asks the store for its newest row.
func (a *Admin) lastOne(l i18n.Localizer, ctx context.Context, fs FormStore, f *form.Form, fa formActivity, now time.Time) string {
	if len(fa.subs) > 0 {
		return relTime(now, fa.subs[0].CreatedAt)
	}
	if fa.total == 0 {
		return l.T(msgFormsNever)
	}
	rows, _, err := fs.ListSubmissions(ctx, f.ID, &form.ListSubmissionsParams{Limit: 1})
	if err != nil || len(rows) == 0 {
		return "—"
	}
	return relTime(now, rows[0].CreatedAt)
}

// recentCell is the 30-day count with its sparkline. A capped scan shows a
// lower bound without a spark, because days beyond the cap would read as a
// false drop-off; a failed scan shows a dash.
func (a *Admin) recentCell(fa formActivity) ui.Cell {
	if !fa.ok {
		return ui.Cell{Text: "—"}
	}
	n := fa.sum(submissionDaysShown, formsListWindowDays)
	if fa.capped {
		return ui.Cell{Text: strconv.Itoa(n) + "+"}
	}
	vals := make([]int64, submissionDaysShown)
	for i, d := range fa.days[submissionDaysShown:] {
		vals[i] = int64(d)
	}
	return ui.Cell{Text: strconv.Itoa(n), Spark: ui.SparkOf(vals)}
}

// unreadCell is a link to the form's unread submissions, plain 0 when none.
func (a *Admin) unreadCell(l i18n.Localizer, f *form.Form, n int, err error) ui.Cell {
	switch {
	case err != nil:
		return ui.Cell{Text: "—"}
	case n == 0:
		return ui.Cell{Text: "0"}
	}
	return ui.Cell{Text: l.T(msgFormsNUnread, i18n.A("n", strconv.Itoa(n))), Link: a.tabURL(f.ID, "", form.SubmissionStatusNew, 1, "")}
}

// usedOnCell counts where the form is placed, with the first place beneath.
func (a *Admin) usedOnCell(l i18n.Localizer, ctx context.Context, f *form.Form, usage map[string][]entity.FormPlacement, ok bool) ui.Cell {
	if !ok {
		return ui.Cell{Text: "—"}
	}
	ps := usage[f.Slug]
	if len(ps) == 0 {
		return ui.Cell{Text: l.T(msgFormsNotPlaced)}
	}
	return ui.Cell{Text: l.Plural(msgFormsNPlaces, len(ps)), Sub: a.firstPlace(ctx, ps)}
}

// firstPlace names one place of a form: the path of a published page, else an
// area (footer, a block), else a page's name.
func (a *Admin) firstPlace(ctx context.Context, ps []entity.FormPlacement) string {
	for _, p := range ps {
		if p.Kind == entity.PlacementPage {
			if path := a.placementPath(ctx, p); path != "" {
				return path
			}
		}
	}
	for _, p := range ps {
		if p.Kind == entity.PlacementArea {
			return strings.ToLower(p.Area)
		}
	}
	return ps[0].Name
}

// placementPath is the public path of a published page placement ("" for an
// area, an unpublished page, or when the path is unknown). With no entity
// store the path is worked out from the placement alone.
func (a *Admin) placementPath(ctx context.Context, p entity.FormPlacement) string {
	c := a.deps.Content
	if p.Kind != entity.PlacementPage || p.Status != string(entity.StatusPublished) || c.PublicPath == nil {
		return ""
	}
	e := &entity.Entity{ID: p.EntityID, Name: p.Name, Slug: p.Slug, Schema: &entity.EntitySchema{Slug: p.SchemaSlug}}
	if c.Entities != nil {
		full, err := c.Entities.GetEntity(ctx, p.EntityID)
		if err != nil || full == nil {
			return ""
		}
		e = full
	}
	return c.PublicPath(ctx, e)
}

// latestRow is one submission with the form it came to.
type latestRow struct {
	form *form.Form
	sub  *form.FormSubmission
}

// latestTable lists the newest submissions across forms: who, which form, the
// message, and when. A row opens the submission in its form's Submissions tab.
func (a *Admin) latestTable(l i18n.Localizer, rows []latestRow, now time.Time, loc *time.Location) ui.Table {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].sub.CreatedAt.After(rows[j].sub.CreatedAt) })
	rows = rows[:min(len(rows), formsListLatest)]
	t := ui.Table{
		ID: "forms-latest", Caption: l.T(msgFormsLatest),
		Columns: []ui.Col{
			{Key: "from", Label: l.T(msgFormsColFrom), Role: "title"}, {Key: "form", Label: l.T(msgFormsForm)},
			{Key: "message", Label: l.T(msgFormsColMessage), WideOnly: true}, {Key: "received", Label: l.T(msgFormsColReceived), Align: "right"},
		},
	}
	for _, r := range rows {
		id := r.sub.ID.String()
		from := submissionFrom(l, r.form, r.sub)
		sub := submissionEmail(r.form, r.sub)
		if sub == from {
			sub = ""
		}
		cell := ui.Cell{Text: from, Link: a.tabURL(r.form.ID, "", "", 1, id), Sub: sub}
		if r.sub.Status == form.SubmissionStatusNew {
			cell.Tag = &ui.Badge{Label: l.T(msgFormsNewBadge), Kind: "info"}
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: l.T(msgFormsRowFrom, i18n.A("name", from)), Cells: []ui.Cell{
			cell,
			{Text: r.form.Name},
			{Text: submissionExcerpt(r.form, r.sub), Clip: true},
			{Text: relTime(now, r.sub.CreatedAt), Title: fmtDateTime(r.sub.CreatedAt.In(loc)), Nowrap: true},
		}})
	}
	return t
}

// submissionExcerpt is the start of the first filled multi-line answer.
func submissionExcerpt(f *form.Form, s *form.FormSubmission) string {
	for _, ff := range f.Fields {
		if ff.Type != form.FieldTypeTextarea {
			continue
		}
		if v := strings.Join(strings.Fields(formatAnswer(s.Data[ff.Name])), " "); v != "" {
			return truncate(v, formsListExcerpt)
		}
	}
	return ""
}
