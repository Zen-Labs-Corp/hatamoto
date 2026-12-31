package admin

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/analytics"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
)

// submissionsTabData is the Submissions tab of the form designer: the stat
// cards and tracker, the filtered table, and the drawer of the open submission.
type submissionsTabData struct {
	formDesignData
	Stats     []ui.Stat
	Tracker   ui.Tracker
	Filter    ui.Segmented
	Q, Status string
	ExportURL string
	Actions   []ui.Button // page header: Export CSV
	Summary   string      // live-region text: how many submissions match
	Table     ui.Table
	Drawer    *submissionDrawer // nil when no submission is open
}

// submissionDrawer is the side panel of one submission.
type submissionDrawer struct {
	ID, Title, Subtitle, ReplyURL string
	Answers                       []drawerAnswer
	Details                       []drawerDetail
	Status, CSRF                  string
	Back                          string // the list the status form returns to
	Webhooks                      string // names of the webhooks that fire, owner only
	PrevURL, NextURL              string
	ShowWebhooks                  bool
	CanForward                    bool           // the server can send mail: the menu offers Forward by email
	L                             i18n.Localizer // the language of the drawer's words (zero: English); the partial reads it through tr
}

// drawerAnswer is one answer of the drawer; DownloadURL is set for an uploaded
// file, LinkNote when a plugin linked to it or it was downloaded through a link.
type drawerAnswer struct{ Label, Value, DownloadURL, LinkNote string }

// fileLinkNote words a file's plugin link counts: "" when both are 0, else
// "Linked by a plugin 2 times, downloaded 1 time by link".
func fileLinkNote(l i18n.Localizer, c FileLinkCounts) string {
	if c.Links <= 0 && c.Downloads <= 0 {
		return ""
	}
	times := func(n int) string {
		return l.Plural(msgFormsTimes, n, i18n.A("n", strconv.Itoa(n)))
	}
	return l.T(msgFormsLinkNote, i18n.A("links", times(c.Links)), i18n.A("downloads", times(c.Downloads)))
}

// drawerDetail is one row of the drawer's Details card. Exact is the full
// timestamp behind a relative Value ("" when Value is already exact); Stamp is
// the same instant for the <time datetime> attribute.
type drawerDetail struct{ Label, Value, Exact, Stamp string }

// Admin text of the Submissions tab's cards, table and drawer.
var (
	msgFormsLinkNote   = i18n.AM("admin.forms.link_note", "Linked by a plugin {links}, downloaded {downloads} by link")
	msgFormsTimes      = i18n.AP("admin.forms.times", "{n} times", "one", "{n} time")
	msgFormsPageVisits = i18n.AP("admin.forms.page_visits", "{n} page visits", "one", "{n} page visit")

	msgFormsNotRecorded    = i18n.AM("admin.forms.not_recorded", "Not recorded")
	msgFormsNotAvailable   = i18n.AM("admin.forms.not_available", "Not available")
	msgFormsStatConversion = i18n.AM("admin.forms.stat_conversion", "Conversion")
	msgFormsLast30Days     = i18n.AM("admin.forms.last_30_days", "Last 30 days")
	msgFormsAnonymous      = i18n.AM("admin.forms.anonymous", "Anonymous")
	msgFormsColEmail       = i18n.AM("admin.forms.col_email", "Email")

	msgFormsDetailReceived = i18n.AM("admin.forms.detail_received", "Received")
	msgFormsDetailPage     = i18n.AM("admin.forms.detail_page", "Page")
	msgFormsDetailReferrer = i18n.AM("admin.forms.detail_referrer", "Referrer")
	msgFormsDetailDevice   = i18n.AM("admin.forms.detail_device", "Device")
	msgFormsDetailConsent  = i18n.AM("admin.forms.detail_consent", "Consent")
	msgFormsDetailLocation = i18n.AM("admin.forms.detail_location", "Location")
	msgFormsDetailNotify   = i18n.AM("admin.forms.detail_notify", "Notifications go to")
	msgFormsNotifySite     = i18n.AM("admin.forms.notify_site", "the site address")

	msgFormsConsentVersion     = i18n.AM("admin.forms.consent_version", "{label}, version {version}")
	msgFormsConsentLinkVersion = i18n.AM("admin.forms.consent_link_version", "{label} ({link}), version {version}")

	msgFormsDeviceTablet  = i18n.AM("admin.forms.device_tablet", "tablet")
	msgFormsDeviceMobile  = i18n.AM("admin.forms.device_mobile", "mobile")
	msgFormsDeviceDesktop = i18n.AM("admin.forms.device_desktop", "desktop")
	msgFormsDeviceOther   = i18n.AM("admin.forms.device_other", "other")
)

// relTime words how long ago t was, relative to now: "just now", "7h ago",
// "yesterday", "3 days ago". Past a month it falls back to the date.
func relTime(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmtNum(int64(d/time.Minute)) + "m ago"
	case d < 24*time.Hour:
		return fmtNum(int64(d/time.Hour)) + "h ago"
	case d < 48*time.Hour:
		return "yesterday"
	case d < 30*24*time.Hour:
		return fmtNum(int64(d/(24*time.Hour))) + " days ago"
	}
	return t.Format("2 Jan 2006")
}

// choiceColumns are the first two choice fields (select or radio) of the form:
// the table shows their answers as columns.
func choiceColumns(f *form.Form) []form.FormField {
	var out []form.FormField
	for _, ff := range f.Fields {
		if ff.Type == form.FieldTypeSelect || ff.Type == form.FieldTypeRadio || (ff.Type == form.FieldTypeCheckbox && len(ff.Options) > 0) {
			out = append(out, ff)
			if len(out) == 2 {
				break
			}
		}
	}
	return out
}

// pagePath is the path of a stored page URL ("" when it has none).
func pagePath(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.Path == "" {
		return "/"
	}
	return u.Path
}

// formConversion is the Conversion card: submissions from the form's pages
// over the visits those pages had. Visits are page visits, not form views.
func (a *Admin) formConversion(ctx context.Context, f *form.Form, subs []*form.FormSubmission, from, to time.Time) ui.Stat {
	l := a.ctxLocalizer(ctx)
	st := ui.Stat{Label: l.T(msgFormsStatConversion), Value: l.T(msgFormsNotAvailable)}
	if a.deps.Growth.Traffic == nil {
		return st
	}
	pages := a.formPages(ctx, f)
	on := make(map[string]bool, len(pages))
	for _, p := range pages {
		on[p] = true
	}
	top, err := a.deps.Growth.Traffic.TrafficTop(ctx, analytics.DimLanding, from, to, 0)
	if err != nil {
		a.logger().Error("form conversion traffic failed", "form", f.ID.String(), "err", err)
		return st
	}
	var visits int64
	for _, t := range top {
		if on[t.K1] {
			visits += t.Visits
		}
	}
	if visits == 0 {
		return st
	}
	var n int64
	for _, s := range subs {
		if on[pagePath(s.Metadata.PageURL)] {
			n++
		}
	}
	st.Value = strconv.FormatFloat(float64(n)/float64(visits)*100, 'f', 1, 64) + "%"
	st.Note = l.Plural(msgFormsPageVisits, int(visits), i18n.A("n", fmtNum(visits)))
	return st
}

// submissionsTabOverview builds the four stat cards and the 30-day tracker.
func (a *Admin) submissionsTabOverview(ctx context.Context, fs FormStore, f *form.Form) ([]ui.Stat, ui.Tracker, error) {
	l := a.ctxLocalizer(ctx)
	_, tracker, err := a.submissionOverview(ctx, fs, f)
	if err != nil {
		return nil, ui.Tracker{}, err
	}
	now := analyticsNow()
	cur := now.AddDate(0, 0, -submissionDaysShown)
	prev := now.AddDate(0, 0, -2*submissionDaysShown)
	recent, spam, _, capped, err := scanRecentSubmissions(ctx, fs, f.ID, prev, submissionTrackerCap)
	if err != nil {
		return nil, ui.Tracker{}, err
	}
	var inCur, inPrev []*form.FormSubmission
	for _, s := range recent {
		if s.CreatedAt.Before(cur) {
			inPrev = append(inPrev, s)
		} else {
			inCur = append(inCur, s)
		}
	}
	spamCur := 0
	for _, s := range spam {
		if !s.CreatedAt.Before(cur) {
			spamCur++
		}
	}
	_, unread, err := fs.ListSubmissions(ctx, f.ID, &form.ListSubmissionsParams{Status: form.SubmissionStatusNew, Limit: 1})
	if err != nil {
		return nil, ui.Tracker{}, err
	}
	subsStat := ui.Stat{Label: l.T(msgFormsSubmissions), Value: fmtNum(int64(len(inCur))), Note: l.T(msgFormsLast30Days)}
	if !capped {
		subsStat.Change = ui.StatChangeOf(int64(len(inCur)), int64(len(inPrev)), fmtNum)
	}
	return []ui.Stat{
		subsStat,
		{Label: l.T(msgFormsUnread), Value: fmtNum(int64(unread))},
		a.formConversion(ctx, f, inCur, cur, now),
		{Label: l.T(msgFormsSpam), Value: fmtNum(int64(spamCur)), Note: l.T(msgFormsLast30Days)},
	}, tracker, nil
}

// submissionFrom is who sent a submission: the first text answer, else the
// email address, else "Anonymous".
func submissionFrom(l i18n.Localizer, f *form.Form, s *form.FormSubmission) string {
	for _, ff := range f.Fields {
		if ff.Type == form.FieldTypeText {
			if v := strings.TrimSpace(formatAnswer(s.Data[ff.Name])); v != "" {
				return v
			}
		}
	}
	if e := submissionEmail(f, s); e != "" {
		return e
	}
	return l.T(msgFormsAnonymous)
}

// submissionCompany is the first filled answer of a text field named or
// labelled after a company or organisation ("" when there is none). The
// location is not stored, so it is never the fallback.
func submissionCompany(f *form.Form, s *form.FormSubmission) string {
	for _, ff := range f.Fields {
		if ff.Type != form.FieldTypeText {
			continue
		}
		id := strings.ToLower(ff.Name + " " + ff.Label)
		if !strings.Contains(id, "company") && !strings.Contains(id, "organi") {
			continue
		}
		if v := strings.TrimSpace(formatAnswer(s.Data[ff.Name])); v != "" {
			return v
		}
	}
	return ""
}

// submissionEmail is the first email answer of a submission.
func submissionEmail(f *form.Form, s *form.FormSubmission) string {
	for _, ff := range f.Fields {
		if ff.Type == form.FieldTypeEmail {
			if v := strings.TrimSpace(formatAnswer(s.Data[ff.Name])); v != "" {
				return v
			}
		}
	}
	return ""
}

// submissionsTabColumns are the table columns: From, Email, up to two choice
// fields, Page, Received.
func submissionsTabColumns(l i18n.Localizer, f *form.Form) []ui.Col {
	cols := []ui.Col{{Key: "from", Label: l.T(msgFormsColFrom), Role: "title"}, {Key: "email", Label: l.T(msgFormsColEmail)}}
	for _, ff := range choiceColumns(f) {
		cols = append(cols, ui.Col{Key: "f_" + ff.Name, Label: ff.Label})
	}
	return append(cols, ui.Col{Key: "page", Label: l.T(msgFormsShareColPage)}, ui.Col{Key: "received", Label: l.T(msgFormsColReceived)})
}

// submissionDrawerID is the swap target of the row links: the id the submissions
// tab handler answers with the bare drawer (forms_tabs.go), so keep the two equal.
const submissionDrawerID = "hm-ss-drawer"

// submissionsTabRow is one table row; openURL opens the submission's drawer.
// The Received cell shows the relative time and the exact one (in the site's
// time zone) as its title.
func submissionsTabRow(l i18n.Localizer, f *form.Form, s *form.FormSubmission, now time.Time, loc *time.Location, openURL string) ui.Row {
	from := submissionFrom(l, f, s)
	cells := []ui.Cell{{Text: from, Link: openURL, LinkAttrs: map[string]string{
		"data-hm-ss-open": "",
		"hx-get":          openURL,
		"hx-target":       "#" + submissionDrawerID,
		"hx-swap":         "innerHTML",
		"hx-sync":         "#" + submissionDrawerID + ":replace",
		"hx-push-url":     "true",
	}, Sub: submissionCompany(f, s)}, {Text: submissionEmail(f, s), Clip: true}}
	class := "hm-ss__row"
	if s.Status == form.SubmissionStatusNew {
		cells[0].Tag = &ui.Badge{Label: l.T(msgFormsNewBadge), Kind: "info"}
		class += " hm-ss__row--unread"
	}
	if s.Status == form.SubmissionStatusSpam {
		class += " hm-ss__row--spam"
	}
	for _, ff := range choiceColumns(f) {
		cells = append(cells, ui.Cell{Text: formatAnswerIn(l, s.Data[ff.Name])})
	}
	cells = append(cells, ui.Cell{Text: pagePath(s.Metadata.PageURL), Mono: true, Clip: true}, ui.Cell{Text: relTime(now, s.CreatedAt), Title: fmtDateTime(s.CreatedAt.In(loc)), Nowrap: true})
	id := s.ID.String()
	return ui.Row{ID: id, Label: l.T(msgFormsRowFrom, i18n.A("name", from)), Cells: cells, Class: class, Attrs: map[string]string{"data-hm-ss-row": "", "data-hm-ss-id": id}}
}

// buildSubmissionDrawer lays one submission out for the drawer. Answers follow
// the form's fields, then answers whose field was deleted, by name; a missing
// Data map or empty metadata yields fewer rows, never a panic.
func (a *Admin) buildSubmissionDrawer(ctx context.Context, f *form.Form, s *form.FormSubmission, now time.Time, csrf string) *submissionDrawer {
	loc := a.siteLocation(ctx)
	l := a.ctxLocalizer(ctx)
	d := &submissionDrawer{
		ID: s.ID.String(), Title: submissionFrom(l, f, s), Subtitle: relTime(now, s.CreatedAt),
		Status: s.Status, CSRF: csrf, L: l,
	}
	if e := submissionEmail(f, s); e != "" {
		d.ReplyURL = "mailto:" + e
	}
	var linkCounts map[string]FileLinkCounts
	if read := a.deps.Growth.FormFileLinkCounts; read != nil {
		var err error
		if linkCounts, err = read(ctx, s.ID); err != nil {
			a.logger().Error("form file link counts failed", "err", err)
		}
	}
	used := map[string]bool{}
	for _, ff := range f.Fields {
		used[ff.Name] = true
		if ff.IsLayout() {
			continue
		}
		// A blank answer still shows (as "Not answered"); only a submission
		// without any data (the store is off) has nothing to list.
		if v, ok := s.Data[ff.Name]; ok || len(s.Data) > 0 {
			ans := drawerAnswer{Label: ff.Label, Value: formatAnswerIn(l, v)}
			if _, isFile := form.StoredFileRef(v); isFile {
				ans.DownloadURL = a.submissionFileURL(d.ID, url.PathEscape(ff.Name))
				ans.LinkNote = fileLinkNote(l, linkCounts[ff.Name])
			}
			d.Answers = append(d.Answers, ans)
		}
	}
	keys := make([]string, 0, len(s.Data))
	for k := range s.Data {
		if !used[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		ans := drawerAnswer{Label: k, Value: formatAnswerIn(l, s.Data[k])}
		if _, isFile := form.StoredFileRef(s.Data[k]); isFile {
			ans.DownloadURL = a.submissionFileURL(d.ID, url.PathEscape(k))
			ans.LinkNote = fileLinkNote(l, linkCounts[k])
		}
		d.Answers = append(d.Answers, ans)
	}
	d.Details = []drawerDetail{{Label: l.T(msgFormsDetailReceived), Value: relTime(now, s.CreatedAt), Exact: fmtDateTime(s.CreatedAt.In(loc)), Stamp: s.CreatedAt.UTC().Format(time.RFC3339)}}
	if p := pagePath(s.Metadata.PageURL); p != "" {
		d.Details = append(d.Details, drawerDetail{Label: l.T(msgFormsDetailPage), Value: p})
	}
	if s.Metadata.Referrer != "" {
		d.Details = append(d.Details, drawerDetail{Label: l.T(msgFormsDetailReferrer), Value: s.Metadata.Referrer})
	}
	if s.Metadata.UserAgent != "" {
		d.Details = append(d.Details, drawerDetail{Label: l.T(msgFormsDetailDevice), Value: deviceWord(l, analytics.DeviceClass(s.Metadata.UserAgent))})
	}
	for _, c := range s.Metadata.Consent {
		d.Details = append(d.Details, drawerDetail{Label: l.T(msgFormsDetailConsent), Value: consentText(l, c)})
	}
	if s.Attribution != nil {
		for _, t := range cameFrom(l, s.Attribution) {
			d.Details = append(d.Details, drawerDetail{Label: t.Label, Value: t.Value})
		}
	}
	d.Details = append(d.Details,
		drawerDetail{Label: l.T(msgFormsDetailLocation), Value: l.T(msgFormsNotRecorded)},
		drawerDetail{Label: l.T(msgFormsDetailNotify), Value: notifyRecipients(l, f)})
	return d
}

// consentText words one stored consent record: the label as the visitor saw
// it, the link when there was one, and the wording's version.
func consentText(l i18n.Localizer, c form.ConsentRecord) string {
	if c.Link != "" {
		return l.T(msgFormsConsentLinkVersion, i18n.A("label", c.Label), i18n.A("link", c.Link), i18n.A("version", c.Version))
	}
	return l.T(msgFormsConsentVersion, i18n.A("label", c.Label), i18n.A("version", c.Version))
}

// deviceWord words a device class; a class it does not know prints as it is.
func deviceWord(l i18n.Localizer, class string) string {
	switch class {
	case "tablet":
		return l.T(msgFormsDeviceTablet)
	case "mobile":
		return l.T(msgFormsDeviceMobile)
	case "desktop":
		return l.T(msgFormsDeviceDesktop)
	case "other":
		return l.T(msgFormsDeviceOther)
	}
	return class
}

// notifyRecipients is where the form's notification email goes.
func notifyRecipients(l i18n.Localizer, f *form.Form) string {
	if f.Settings.NotifyEmail != nil {
		if e := strings.TrimSpace(*f.Settings.NotifyEmail); e != "" {
			return e
		}
	}
	return l.T(msgFormsNotifySite)
}
