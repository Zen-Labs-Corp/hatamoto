package admin

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
)

// Moderation status tabs; the whitelist excludes drafts (unconfirmed commenters).
const (
	modStatusPending  = "pending"
	modStatusApproved = "approved"
	modStatusSpam     = "spam"
	modStatusTrash    = "trash"
	modStatusDead     = "dead"
	modPerPage        = 50
	modOptionLimit    = 50
	modMaxQuery       = 200
	modExcerptRunes   = 140
)

// Admin text of the comment moderation queue and its single-comment actions.
var (
	msgCommentsStatusPending     = i18n.AM("admin.comments.status_pending", "Pending")
	msgCommentsStatusApproved    = i18n.AM("admin.comments.status_approved", "Approved")
	msgCommentsStatusSpam        = i18n.AM("admin.comments.status_spam", "Spam")
	msgCommentsStatusTrash       = i18n.AM("admin.comments.status_trash", "Trash")
	msgCommentsStatusDead        = i18n.AM("admin.comments.status_dead", "Dead")
	msgCommentsTrustAll          = i18n.AM("admin.comments.trust_all", "All commenters")
	msgCommentsTrustNew          = i18n.AM("admin.comments.trust_new", "New")
	msgCommentsTrustKnown        = i18n.AM("admin.comments.trust_known", "Known")
	msgCommentsTrustTrusted      = i18n.AM("admin.comments.trust_trusted", "Trusted")
	msgCommentsTrustBlocked      = i18n.AM("admin.comments.trust_blocked", "Blocked")
	msgCommentsTrustWordNew      = i18n.AM("admin.comments.trust_word_new", "new")
	msgCommentsTrustWordKnown    = i18n.AM("admin.comments.trust_word_known", "known")
	msgCommentsTrustWordTrusted  = i18n.AM("admin.comments.trust_word_trusted", "trusted")
	msgCommentsTrustWordBlocked  = i18n.AM("admin.comments.trust_word_blocked", "blocked")
	msgCommentsUnavailable       = i18n.AM("admin.comments.unavailable", "Comments is not available on this server.")
	msgCommentsFilterStatus      = i18n.AM("admin.comments.filter_status", "Status")
	msgCommentsEntityAll         = i18n.AM("admin.comments.entity_all", "All entities")
	msgCommentsEntitySelected    = i18n.AM("admin.comments.entity_selected", "Selected entity")
	msgCommentsFilterEntity      = i18n.AM("admin.comments.filter_entity", "Entity")
	msgCommentsFilterTrust       = i18n.AM("admin.comments.filter_trust", "Commenter trust")
	msgCommentsHasLinks          = i18n.AM("admin.comments.has_links", "Has links")
	msgCommentsOneCommenter      = i18n.AM("admin.comments.one_commenter", "One commenter")
	msgCommentsTitle             = i18n.AM("admin.comments.title", "Comments")
	msgCommentsColComment        = i18n.AM("admin.comments.col_comment", "Comment")
	msgCommentsColTrust          = i18n.AM("admin.comments.col_trust", "Trust")
	msgCommentsColOn             = i18n.AM("admin.comments.col_on", "On")
	msgCommentsColWritten        = i18n.AM("admin.comments.col_written", "Written")
	msgCommentsSearch            = i18n.AM("admin.comments.search", "Search comments")
	msgCommentsEmptyTitle        = i18n.AM("admin.comments.empty_title", "No comments here")
	msgCommentsEmptyBody         = i18n.AM("admin.comments.empty_body", "Nothing matches this view.")
	msgCommentsListLoadFail      = i18n.AM("admin.comments.list_load_fail", "The comments could not be loaded.")
	msgCommentsDesc              = i18n.AM("admin.comments.desc", "Review what visitors wrote.")
	msgCommentsWaiting           = i18n.AP("admin.comments.waiting", "{n} waiting for review.", "one", "{n} waiting for review.")
	msgCommentsOnPage            = i18n.AP("admin.comments.on_page", "{n} comments on this page", "one", "{n} comment on this page")
	msgCommentsUnnamed           = i18n.AM("admin.comments.unnamed", "Unnamed")
	msgCommentsDeadBy            = i18n.AM("admin.comments.dead_by", "Marked dead by plugin {plugin}.")
	msgCommentsBadgeAuthor       = i18n.AM("admin.comments.badge_author", "Author")
	msgCommentsApprovedCount     = i18n.AP("admin.comments.approved_count", "{n} approved", "one", "{n} approved")
	msgCommentsApprove           = i18n.AM("admin.comments.approve", "Approve")
	msgCommentsReply             = i18n.AM("admin.comments.reply", "Reply")
	msgCommentsActSpam           = i18n.AM("admin.comments.act_spam", "Spam")
	msgCommentsActTrash          = i18n.AM("admin.comments.act_trash", "Trash")
	msgCommentsApproveVouch      = i18n.AM("admin.comments.approve_vouch", "Approve + vouch")
	msgCommentsNotSpam           = i18n.AM("admin.comments.not_spam", "Not spam")
	msgCommentsRestore           = i18n.AM("admin.comments.restore", "Restore")
	msgCommentsRowLabel          = i18n.AM("admin.comments.row_label", "comment by {name}")
	msgCommentsApproveSelected   = i18n.AM("admin.comments.approve_selected", "Approve selected")
	msgCommentsBulkDeleteConfirm = i18n.AM("admin.comments.bulk_delete_confirm", "Delete the selected comments and their replies for good?")
	msgCommentsNotFound          = i18n.AM("admin.comments.not_found", "Comment not found")
	msgCommentsNotFoundBody      = i18n.AM("admin.comments.not_found_body", "That comment does not exist or was deleted.")
	msgCommentsBack              = i18n.AM("admin.comments.back", "Back to comments")
	msgCommentsLoadFail          = i18n.AM("admin.comments.load_fail", "Comment load failed.")
	msgCommentsFailApproved      = i18n.AM("admin.comments.fail_approved", "The comment could not be approved.")
	msgCommentsFailTrashed       = i18n.AM("admin.comments.fail_trashed", "The comment could not be moved to trash.")
	msgCommentsFailSpam          = i18n.AM("admin.comments.fail_spam", "The comment could not be marked as spam.")
	msgCommentsFailPosted        = i18n.AM("admin.comments.fail_posted", "The comment could not be posted.")
	msgCommentsFailSaved         = i18n.AM("admin.comments.fail_saved", "The comment could not be saved.")
	msgCommentsApproved          = i18n.AM("admin.comments.approved", "Comment approved.")
	msgCommentsApprovedBlocked   = i18n.AM("admin.comments.approved_blocked", "Comment approved. The commenter is blocked, so they were not vouched for.")
	msgCommentsVouchFail         = i18n.AM("admin.comments.vouch_fail", "Comment approved, but the commenter could not be vouched for.")
	msgCommentsApprovedVouched   = i18n.AM("admin.comments.approved_vouched", "Comment approved. {name} is now {trust}.")
	msgCommentsTheCommenter      = i18n.AM("admin.comments.the_commenter", "The commenter")
	msgCommentsTrashed           = i18n.AM("admin.comments.trashed", "Comment moved to trash.")
	msgCommentsSpammed           = i18n.AM("admin.comments.spammed", "Comment marked as spam.")
	msgCommentsMarkSpam          = i18n.AM("admin.comments.mark_spam", "Mark as spam")
	msgCommentsTooLong           = i18n.AM("admin.comments.too_long", "This text is too long.")
	msgCommentsWriteReply        = i18n.AM("admin.comments.write_reply", "Write a reply.")
	msgCommentsWriteComment      = i18n.AM("admin.comments.write_comment", "Write a comment.")
	msgCommentsEditTitle         = i18n.AM("admin.comments.edit_title", "Edit comment")
	msgCommentsComment           = i18n.AM("admin.comments.comment", "Comment")
	msgCommentsReplyPosted       = i18n.AM("admin.comments.reply_posted", "Reply posted.")
	msgCommentsSaved             = i18n.AM("admin.comments.saved", "Comment saved.")
)

var modStatusTabs = []struct{ Value, LabelID string }{
	{modStatusPending, msgCommentsStatusPending}, {modStatusApproved, msgCommentsStatusApproved}, {modStatusSpam, msgCommentsStatusSpam},
	{modStatusTrash, msgCommentsStatusTrash}, {modStatusDead, msgCommentsStatusDead},
}

// modTrustOptions: the Labels are catalog ids; handleComments reads them.
var modTrustOptions = []ui.Option{
	{Value: "", Label: msgCommentsTrustAll}, {Value: "new", Label: msgCommentsTrustNew}, {Value: "known", Label: msgCommentsTrustKnown},
	{Value: "trusted", Label: msgCommentsTrustTrusted}, {Value: "blocked", Label: msgCommentsTrustBlocked},
}

// commentListParams are the moderation screen's filters, read from the URL.
type commentListParams struct {
	Status, Q, Entity, Commenter, Trust string
	HasLinks                            bool
	Page                                int
}

// filtered reports whether a filter other than the status tab is set.
func (p commentListParams) filtered() bool {
	return p.Q != "" || p.Entity != "" || p.Commenter != "" || p.Trust != "" || p.HasLinks
}

// query is the URL state the pagination links carry.
func (p commentListParams) query() url.Values {
	q := url.Values{}
	if p.Status != modStatusPending {
		q.Set("status", p.Status)
	}
	if p.Q != "" {
		q.Set("q", p.Q)
	}
	if p.Entity != "" {
		q.Set("entity", p.Entity)
	}
	if p.Commenter != "" {
		q.Set("commenter", p.Commenter)
	}
	if p.Trust != "" {
		q.Set("trust", p.Trust)
	}
	if p.HasLinks {
		q.Set("has_links", "1")
	}
	return q
}

func readCommentParams(r *http.Request) commentListParams {
	q := r.URL.Query()
	p := commentListParams{Status: modStatusPending, Q: strings.TrimSpace(q.Get("q")), Page: 1}
	if rs := []rune(p.Q); len(rs) > modMaxQuery {
		p.Q = string(rs[:modMaxQuery])
	}
	for _, t := range modStatusTabs {
		if q.Get("status") == t.Value {
			p.Status = t.Value
		}
	}
	if _, err := uuid.Parse(q.Get("entity")); err == nil {
		p.Entity = q.Get("entity")
	}
	if id, err := uuid.Parse(q.Get("commenter")); err == nil {
		p.Commenter = id.String()
	}
	for _, o := range modTrustOptions[1:] {
		if q.Get("trust") == o.Value {
			p.Trust = o.Value
		}
	}
	p.HasLinks = q.Get("has_links") == "1"
	if n, err := strconv.Atoi(q.Get("page")); err == nil && n > 1 {
		p.Page = min(n, maxListPage)
	}
	return p
}

// modData drives pages/comments/list.
type modData struct {
	Title, Description, Status string
	Table, Results             ui.Table
}

func (a *Admin) handleComments(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	svc := a.deps.Comments
	if svc == nil {
		a.unavailableT(w, r, msgCommentsUnavailable)
		return
	}
	ctx := r.Context()
	p := readCommentParams(r)
	base := a.adminPath + "/comments"

	counts, countsErr := svc.Counts(ctx)
	if countsErr != nil {
		a.logger().Error("comment counts failed", "err", countsErr)
	}
	showCounts := countsErr == nil && !p.filtered()

	status := &ui.Segmented{Mode: "radio", Label: l.T(msgCommentsFilterStatus), Name: "status"}
	for _, t := range modStatusTabs {
		item := ui.SegmentedItem{Label: l.T(t.LabelID), Value: t.Value, Pressed: p.Status == t.Value}
		if showCounts {
			item.Count, item.CountID = strconv.Itoa(modCount(counts, t.Value)), "comments-seg-"+t.Value+"-n"
		}
		status.Items = append(status.Items, item)
	}

	entityOpts := []ui.Option{{Value: "", Label: l.T(msgCommentsEntityAll), Selected: p.Entity == ""}}
	if svc.Supports("entity-options") {
		if opts, err := svc.EntityOptions(ctx, modOptionLimit); err == nil {
			found := p.Entity == ""
			for _, o := range opts {
				entityOpts = append(entityOpts, ui.Option{Value: o.ID, Label: o.Title, Selected: p.Entity == o.ID})
				found = found || p.Entity == o.ID
			}
			if !found {
				entityOpts = append(entityOpts, ui.Option{Value: p.Entity, Label: l.T(msgCommentsEntitySelected), Selected: true})
			}
		} else {
			a.logger().Error("comment entity options failed", "err", err)
		}
	}
	var primary []ui.Filter
	if len(entityOpts) > 1 {
		primary = append(primary, ui.Filter{Name: "entity", Label: l.T(msgCommentsFilterEntity), Options: entityOpts})
	}
	trustOpts := make([]ui.Option, len(modTrustOptions))
	for i, o := range modTrustOptions {
		o.Label = l.T(o.Label)
		o.Selected = p.Trust == o.Value
		trustOpts[i] = o
	}
	primary = append(primary, ui.Filter{Name: "trust", Label: l.T(msgCommentsFilterTrust), Options: trustOpts})
	popover := []ui.Filter{{Control: "switch", Name: "has_links", Label: l.T(msgCommentsHasLinks), Value: "1", Checked: p.HasLinks}}

	var chips []ui.Chip
	if p.Commenter != "" {
		rest := p
		rest.Commenter = ""
		chips = append(chips, ui.Chip{Label: l.T(msgCommentsOneCommenter), RemoveHref: modHref(base, rest.query())})
	}
	if p.HasLinks {
		rest := p
		rest.HasLinks = false
		chips = append(chips, ui.Chip{Label: l.T(msgCommentsHasLinks), RemoveHref: modHref(base, rest.query())})
	}

	var hidden map[string]string
	if p.Commenter != "" {
		hidden = map[string]string{"commenter": p.Commenter}
	}
	t := ui.Table{
		ID: "comments", Hidden: hidden, Caption: l.T(msgCommentsTitle), BaseURL: base, CSRF: csrfToken(ctx), Wrap: true,
		Columns: []ui.Col{
			{Key: "comment", Label: l.T(msgCommentsColComment), Role: "title"}, {Key: "trust", Label: l.T(msgCommentsColTrust)},
			{Key: "entity", Label: l.T(msgCommentsColOn)}, {Key: "when", Label: l.T(msgCommentsColWritten)},
		},
		Segmented: status, Query: p.Q, SearchLabel: l.T(msgCommentsSearch),
		PrimaryFilters: primary, PopoverFilters: popover, Chips: chips,
		ClearHref: modHref(base, commentListParams{Status: p.Status, Q: p.Q, Entity: p.Entity, Commenter: p.Commenter, Trust: p.Trust}.query()),
		ListBar:   true, Live: true, Target: "comments-results", ChipsOutside: true,
		Bulk: modBulkActions(l, a.adminPath, p.Status), BulkURL: a.adminPath + "/comments/bulk",
		Empty: ui.Empty{Icon: "inbox", Title: l.T(msgCommentsEmptyTitle), Body: l.T(msgCommentsEmptyBody)},
	}

	page, err := svc.Queue(ctx, CommentFilter{
		Status: p.Status, Query: p.Q, EntityID: p.Entity, CommenterID: p.Commenter, Trust: p.Trust, HasLinks: p.HasLinks, Page: p.Page, PerPage: modPerPage,
	})
	if err != nil {
		a.logger().Error("comment queue failed", "err", err)
		t.Error = l.T(msgCommentsListLoadFail)
	}
	back := r.URL.RequestURI()
	for _, c := range page.Rows {
		t.Rows = append(t.Rows, a.modRow(l, c, p.Status, back))
	}
	total := (p.Page-1)*modPerPage + len(page.Rows)
	if page.HasMore {
		total = p.Page*modPerPage + 1 // the store has no total: just enough for a next link
	}
	if showCounts && countsErr == nil {
		total = modCount(counts, p.Status)
	}
	t.Page = ui.Pagination{Page: p.Page, PerPage: modPerPage, Total: total, BaseURL: base, Query: p.query()}

	d := modData{Title: l.T(msgCommentsTitle), Description: l.T(msgCommentsDesc), Table: t}
	if countsErr == nil {
		d.Description = l.Plural(msgCommentsWaiting, counts.Pending, i18n.A("n", strconv.Itoa(counts.Pending)))
	}
	d.Status = l.Plural(msgCommentsOnPage, len(page.Rows), i18n.A("n", strconv.Itoa(len(page.Rows))))
	d.Results = t
	d.Results.SearchLabel, d.Results.PrimaryFilters, d.Results.PopoverFilters, d.Results.Segmented = "", nil, nil, nil
	v := a.newViewT(w, r, msgCommentsTitle)
	v.Data = d
	a.Render(w, r, http.StatusOK, "comments/list", v)
}

func modCount(c CommentCounts, status string) int {
	switch status {
	case modStatusApproved:
		return c.Approved
	case modStatusSpam:
		return c.Spam
	case modStatusTrash:
		return c.Trash
	case modStatusDead:
		return c.Dead
	}
	return c.Pending
}

func modHref(base string, q url.Values) string {
	if len(q) == 0 {
		return base
	}
	return base + "?" + q.Encode()
}

// modRow is one comment row with the actions its tab allows.
func (a *Admin) modRow(l i18n.Localizer, c CommentRow, tab, back string) ui.Row {
	base := a.adminPath + "/comments/" + c.ID
	name := cmp.Or(c.AuthorName, l.T(msgCommentsUnnamed))
	who := ui.Cell{Text: name, Notes: []string{modExcerpt(c.BodyRaw)}}
	if why := heldWhy(l, c); why != "" {
		who.Notes = append(who.Notes, why)
	}
	if tab == modStatusDead {
		who.Tag = &ui.Badge{Label: l.T(msgCommentsStatusDead), Kind: "muted"}
		if c.DeadBy != "" {
			who.Notes = append(who.Notes, l.T(msgCommentsDeadBy, i18n.A("plugin", c.DeadBy)))
		}
	}
	trust := ui.Cell{}
	if c.AuthorUserID != "" {
		who.Tag = &ui.Badge{Label: l.T(msgCommentsBadgeAuthor), Kind: "info"}
	} else {
		trust = ui.Cell{Tag: &ui.Badge{Label: trustWord(l, c.Trust), Kind: "neutral"}, Sub: l.Plural(msgCommentsApprovedCount, c.ApprovedCount, i18n.A("n", strconv.Itoa(c.ApprovedCount)))}
	}
	on := ui.Cell{Text: c.EntityTitle}
	if c.EntityID != "" {
		on.Link = a.adminPath + "/entities/" + c.EntityID
	}
	when := ui.Cell{Text: relTime(time.Now(), c.CreatedAt), Title: fmtDateTime(c.CreatedAt), Nowrap: true}

	fields := map[string]string{"back": back}
	approve := ui.Action{Label: l.T(msgCommentsApprove), Post: base + "/approve", Fields: fields}
	reply := ui.Action{Label: l.T(msgCommentsReply), Href: base + "/reply"}
	edit := ui.Action{Label: l.T(msgCommonEdit), Href: base + "/edit"}
	spam := ui.Action{Label: l.T(msgCommentsActSpam), Href: base + "/spam"}
	trash := ui.Action{Label: l.T(msgCommentsActTrash), Post: base + "/trash", Fields: fields, Danger: true}
	var actions []ui.Action
	switch tab {
	case modStatusPending:
		actions = []ui.Action{approve}
		if c.CommenterID != "" {
			actions = append(actions, ui.Action{Label: l.T(msgCommentsApproveVouch), Post: base + "/approve", Fields: map[string]string{"back": back, "vouch": "1"}})
		}
		actions = append(actions, reply, edit, spam, trash)
	case modStatusApproved:
		actions = []ui.Action{reply, edit, spam, trash}
	case modStatusSpam:
		approve.Label = l.T(msgCommentsNotSpam)
		actions = []ui.Action{approve, trash}
	case modStatusTrash:
		approve.Label = l.T(msgCommentsRestore)
		actions = []ui.Action{approve, spam}
	case modStatusDead:
		approve.Label = l.T(msgCommentsRestore)
		// Delete posts to the bulk handler, which asks on its confirm page first.
		del := ui.Action{Label: l.T(msgCommonDelete), Post: a.adminPath + "/comments/bulk", Danger: true,
			Fields: map[string]string{"back": back, "action": "delete", "id": c.ID}}
		actions = []ui.Action{approve, trash, del}
	}
	return ui.Row{ID: c.ID, Label: l.T(msgCommentsRowLabel, i18n.A("name", name)), Cells: []ui.Cell{who, trust, on, when}, Actions: actions}
}

// trustWord is the moderator's word for a commenter's trust level; an unknown
// level prints as it is.
func trustWord(l i18n.Localizer, trust string) string {
	switch trust {
	case "new":
		return l.T(msgCommentsTrustWordNew)
	case "known":
		return l.T(msgCommentsTrustWordKnown)
	case "trusted":
		return l.T(msgCommentsTrustWordTrusted)
	case "blocked":
		return l.T(msgCommentsTrustWordBlocked)
	}
	return trust
}

// modExcerpt is the first modExcerptRunes characters of a body on one line.
func modExcerpt(body string) string {
	s := strings.Join(strings.Fields(body), " ")
	if rs := []rune(s); len(rs) > modExcerptRunes {
		return string(rs[:modExcerptRunes]) + "…"
	}
	return s
}

// modLoad is the shared start of a single-comment action: the service, the
// comment id and the comment itself. It answers 503, 404 or 500 and reports
// false when it cannot go on.
func (a *Admin) modLoad(w http.ResponseWriter, r *http.Request) (CommentsService, CommentRow, bool) {
	svc := a.deps.Comments
	if svc == nil {
		a.unavailableT(w, r, msgCommentsUnavailable)
		return nil, CommentRow{}, false
	}
	id, ok := uuidParam(r, "id")
	if !ok {
		a.modNotFound(w, r)
		return nil, CommentRow{}, false
	}
	row, err := svc.Comment(r.Context(), id.String())
	if errors.Is(err, ErrCommentNotFound) {
		a.modNotFound(w, r)
		return nil, CommentRow{}, false
	}
	if err != nil {
		a.serverErrorT(w, r, msgCommentsLoadFail, err)
		return nil, CommentRow{}, false
	}
	return svc, row, true
}

func (a *Admin) modNotFound(w http.ResponseWriter, r *http.Request) {
	a.errorBackT(w, r, http.StatusNotFound, msgCommentsNotFound, msgCommentsNotFoundBody, a.adminPath+"/comments", msgCommentsBack)
}

// modActor is the signed-in user's id, as the service records it.
func modActor(r *http.Request) string {
	if u := userFrom(r.Context()); u != nil {
		return u.ID
	}
	return ""
}

// modBack is where an action returns to: the page it came from, kept under the comments area.
func (a *Admin) modBack(r *http.Request) string {
	return backTo(r, a.adminPath+"/comments", a.adminPath+"/comments")
}

// modFail logs err, tells the user the action failed without detail (failID,
// in the user's language) and goes back. what names the action in the log only.
func (a *Admin) modFail(w http.ResponseWriter, r *http.Request, what, failID string, err error) {
	a.logger().Error("comment "+what+" failed", "err", err)
	a.flashT(w, r, "error", failID)
	Redirect(w, r, a.modBack(r))
}

func (a *Admin) handleCommentApprove(w http.ResponseWriter, r *http.Request) {
	svc, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	ctx, actor := r.Context(), modActor(r)
	if _, err := svc.Approve(ctx, []string{row.ID}, actor); err != nil {
		a.modFail(w, r, "approved", msgCommentsFailApproved, err)
		return
	}
	a.audit(r, "comments.approve", row.ID, map[string]any{"ids": []string{row.ID}, "done": 1})
	msg := l.T(msgCommentsApproved)
	if r.PostFormValue("vouch") == "1" && row.CommenterID != "" {
		trust, err := svc.Vouch(ctx, row.CommenterID, actor)
		if errors.Is(err, ErrCommentBlocked) {
			a.flashT(w, r, "success", msgCommentsApprovedBlocked)
			Redirect(w, r, a.modBack(r))
			return
		}
		if err != nil {
			a.logger().Error("comment vouch failed", "err", err)
			a.flashT(w, r, "error", msgCommentsVouchFail)
			Redirect(w, r, a.modBack(r))
			return
		}
		a.audit(r, "comments.commenter.vouch", row.CommenterID, map[string]any{"comment": row.ID, "trust": trust})
		msg = l.T(msgCommentsApprovedVouched, i18n.A("name", cmp.Or(row.AuthorName, l.T(msgCommentsTheCommenter))), i18n.A("trust", trustWord(l, trust)))
	}
	a.SetFlash(w, r, "success", msg)
	Redirect(w, r, a.modBack(r))
}

func (a *Admin) handleCommentTrash(w http.ResponseWriter, r *http.Request) {
	svc, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	if _, err := svc.Trash(r.Context(), []string{row.ID}, modActor(r)); err != nil {
		a.modFail(w, r, "moved to trash", msgCommentsFailTrashed, err)
		return
	}
	a.audit(r, "comments.trash", row.ID, map[string]any{"ids": []string{row.ID}, "done": 1})
	a.flashT(w, r, "success", msgCommentsTrashed)
	Redirect(w, r, a.modBack(r))
}

// modSpamData drives pages/comments/spam.
type modSpamData struct {
	ID, Excerpt, Back string
	HasLinks          bool
}

func (a *Admin) handleCommentSpamPage(w http.ResponseWriter, r *http.Request) {
	_, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	v := a.newViewT(w, r, msgCommentsMarkSpam)
	v.Width = "narrow"
	v.Crumbs = crumbList(v.T(msgCommentsTitle), a.adminPath+"/comments", v.T(msgCommentsMarkSpam))
	v.Data = modSpamData{ID: row.ID, Excerpt: modExcerpt(row.BodyRaw), Back: a.modBack(r), HasLinks: row.HasLinks}
	a.Render(w, r, http.StatusOK, "comments/spam", v)
}

func (a *Admin) handleCommentSpam(w http.ResponseWriter, r *http.Request) {
	svc, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	on := func(name string) bool { v := r.PostFormValue(name); return v == "1" || v == "true" }
	teach := SpamTeach{LinkDomains: on("link_domains"), EmailDomain: on("email_domain")}
	if _, err := svc.MarkSpam(r.Context(), []string{row.ID}, teach, modActor(r)); err != nil {
		a.modFail(w, r, "marked as spam", msgCommentsFailSpam, err)
		return
	}
	a.audit(r, "comments.spam", row.ID, map[string]any{"ids": []string{row.ID}, "done": 1, "link_domains": teach.LinkDomains, "email_domain": teach.EmailDomain})
	a.flashT(w, r, "success", msgCommentsSpammed)
	Redirect(w, r, a.modBack(r))
}

// modFormData drives pages/comments/reply and pages/comments/edit.
type modFormData struct {
	ID, Parent, Body, Back string
	Errs                   map[string]string
	Summary                []ui.FieldError
}

// modCheckBody trims the text and returns the catalog id of what is wrong with
// it ("" when fine). The formatter has the last word; this only refuses early
// with its limit.
func modCheckBody(body, emptyID string) (string, string) {
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return body, emptyID
	case len(body) > maxCommentBodyBytes:
		return body, msgCommentsTooLong
	}
	return body, ""
}

func (a *Admin) renderModForm(w http.ResponseWriter, r *http.Request, status int, page, titleID, labelID string, d modFormData, msgID string) {
	v := a.newViewT(w, r, titleID)
	d.Errs = map[string]string{}
	if msgID != "" {
		msg := v.T(msgID)
		d.Errs["body"] = msg
		d.Summary = []ui.FieldError{{ID: "body", Label: v.T(labelID), Message: msg}}
	}
	v.Width = "narrow"
	v.Crumbs = crumbList(v.T(msgCommentsTitle), a.adminPath+"/comments", v.T(titleID))
	v.Data = d
	a.Render(w, r, status, page, v)
}

// replyAuthor is the public name of a site reply: the user's display name, or
// the site name. CurrentUser.Name falls back to the login email, which must
// never be published.
func (a *Admin) replyAuthor(ctx context.Context, u *CurrentUser) string {
	if u != nil && u.Name != "" && !strings.EqualFold(u.Name, u.Email) {
		return u.Name
	}
	return a.siteName(ctx)
}

func (a *Admin) handleCommentReplyPage(w http.ResponseWriter, r *http.Request) {
	_, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	a.renderModForm(w, r, http.StatusOK, "comments/reply", msgCommentsReply, msgCommentsReply, modFormData{ID: row.ID, Parent: modExcerpt(row.BodyRaw), Back: a.modBack(r)}, "")
}

func (a *Admin) handleCommentReply(w http.ResponseWriter, r *http.Request) {
	svc, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	body, msg := modCheckBody(r.PostFormValue("body"), msgCommentsWriteReply)
	d := modFormData{ID: row.ID, Parent: modExcerpt(row.BodyRaw), Body: body, Back: a.modBack(r)}
	if msg == "" {
		u := userFrom(r.Context())
		replyID, err := svc.Reply(r.Context(), row.ID, body, modActor(r), a.replyAuthor(r.Context(), u))
		switch {
		case err == nil:
			a.audit(r, "comments.reply", row.ID, map[string]any{"reply": replyID})
			a.flashT(w, r, "success", msgCommentsReplyPosted)
			Redirect(w, r, a.adminPath+"/comments?status=approved")
			return
		case errors.Is(err, ErrCommentEmpty):
			msg = msgCommentsWriteReply
		case errors.Is(err, ErrCommentTooLong):
			msg = msgCommentsTooLong
		default:
			a.modFail(w, r, "posted", msgCommentsFailPosted, err)
			return
		}
	}
	a.renderModForm(w, r, http.StatusUnprocessableEntity, "comments/reply", msgCommentsReply, msgCommentsReply, d, msg)
}

func (a *Admin) handleCommentEditPage(w http.ResponseWriter, r *http.Request) {
	_, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	a.renderModForm(w, r, http.StatusOK, "comments/edit", msgCommentsEditTitle, msgCommentsComment, modFormData{ID: row.ID, Body: row.BodyRaw, Back: a.modBack(r)}, "")
}

func (a *Admin) handleCommentEdit(w http.ResponseWriter, r *http.Request) {
	svc, row, ok := a.modLoad(w, r)
	if !ok {
		return
	}
	body, msg := modCheckBody(r.PostFormValue("body"), msgCommentsWriteComment)
	d := modFormData{ID: row.ID, Body: body, Back: a.modBack(r)}
	if msg == "" {
		err := svc.Edit(r.Context(), row.ID, body, modActor(r))
		switch {
		case err == nil:
			a.audit(r, "comments.edit", row.ID, map[string]any{})
			a.flashT(w, r, "success", msgCommentsSaved)
			Redirect(w, r, d.Back)
			return
		case errors.Is(err, ErrCommentEmpty):
			msg = msgCommentsWriteComment
		case errors.Is(err, ErrCommentTooLong):
			msg = msgCommentsTooLong
		default:
			a.modFail(w, r, "saved", msgCommentsFailSaved, err)
			return
		}
	}
	a.renderModForm(w, r, http.StatusUnprocessableEntity, "comments/edit", msgCommentsEditTitle, msgCommentsComment, d, msg)
}

// modMaxBulk caps one bulk request.
const modMaxBulk = 100

// modBulkActions are the bulk actions that make sense on a tab: no Approve on
// Approved, no Spam on Spam, no Trash on Trash.
func modBulkActions(l i18n.Localizer, adminPath, tab string) []ui.BulkAction {
	target := adminPath + "/comments/bulk"
	var out []ui.BulkAction
	switch tab {
	case modStatusPending:
		out = append(out, ui.BulkAction{Label: l.T(msgCommentsApproveSelected), Action: target, Value: "approve"})
	case modStatusSpam:
		out = append(out, ui.BulkAction{Label: l.T(msgCommentsNotSpam), Action: target, Value: "approve"})
	case modStatusTrash:
		out = append(out, ui.BulkAction{Label: l.T(msgCommentsRestore), Action: target, Value: "approve"})
	case modStatusDead:
		out = append(out, ui.BulkAction{Label: l.T(msgCommentsRestore), Action: target, Value: "approve"})
	}
	if tab != modStatusSpam {
		out = append(out, ui.BulkAction{Label: l.T(msgCommentsActSpam), Action: target, Value: "spam", Danger: true})
	}
	if tab != modStatusTrash {
		out = append(out, ui.BulkAction{Label: l.T(msgCommentsActTrash), Action: target, Value: "trash", Danger: true})
	}
	return append(out, ui.BulkAction{Label: l.T(msgCommonDelete), Action: target, Value: "delete", Danger: true, Confirm: l.T(msgCommentsBulkDeleteConfirm)})
}

// modUniqueIDs keeps the valid, distinct ids in order.
func modUniqueIDs(raw []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil || seen[id.String()] {
			continue
		}
		seen[id.String()] = true
		out = append(out, id.String())
	}
	return out
}

// Admin text of the bulk actions: confirm page and result flashes.
var (
	msgCommentsBulkNone        = i18n.AM("admin.comments.bulk_none", "Select at least one comment.")
	msgCommentsBulkMax         = i18n.AP("admin.comments.bulk_max", "Select at most {n} comments.", "one", "Select at most {n} comment.")
	msgCommentsBulkDeleteTitle = i18n.AP("admin.comments.bulk_delete_title", "Delete {n} comments?", "one", "Delete {n} comment?")
	msgCommentsBulkDeleteMsg   = i18n.AP("admin.comments.bulk_delete_msg",
		"Delete {n} comments and their replies for good? This cannot be undone.", "one", "Delete {n} comment and their replies for good? This cannot be undone.")
	msgCommentsBulkDeleteLabel     = i18n.AP("admin.comments.bulk_delete_label", "Delete {n} comments", "one", "Delete {n} comment")
	msgCommentsUnknownAction       = i18n.AM("admin.comments.unknown_action", "Unknown action")
	msgCommentsBulkChoose          = i18n.AM("admin.comments.bulk_choose", "Choose an action for the selected comments.")
	msgCommentsBulkApproved        = i18n.AP("admin.comments.bulk_approved", "{n} comments approved.", "one", "{n} comment approved.")
	msgCommentsBulkApprovedStopped = i18n.AP("admin.comments.bulk_approved_stopped",
		"{n} of {total} comments approved, then it stopped. Try again.", "one", "{n} of {total} comment approved, then it stopped. Try again.")
	msgCommentsBulkApprovedNone = i18n.AP("admin.comments.bulk_approved_none",
		"Nothing changed: the selected comments cannot be approved.", "one", "Nothing changed: the selected comment cannot be approved.")
	msgCommentsBulkSpammed        = i18n.AP("admin.comments.bulk_spammed", "{n} comments marked as spam.", "one", "{n} comment marked as spam.")
	msgCommentsBulkSpammedStopped = i18n.AP("admin.comments.bulk_spammed_stopped",
		"{n} of {total} comments marked as spam, then it stopped. Try again.", "one", "{n} of {total} comment marked as spam, then it stopped. Try again.")
	msgCommentsBulkSpammedNone = i18n.AP("admin.comments.bulk_spammed_none",
		"Nothing changed: the selected comments cannot be marked as spam.", "one", "Nothing changed: the selected comment cannot be marked as spam.")
	msgCommentsBulkTrashed        = i18n.AP("admin.comments.bulk_trashed", "{n} comments moved to trash.", "one", "{n} comment moved to trash.")
	msgCommentsBulkTrashedStopped = i18n.AP("admin.comments.bulk_trashed_stopped",
		"{n} of {total} comments moved to trash, then it stopped. Try again.", "one", "{n} of {total} comment moved to trash, then it stopped. Try again.")
	msgCommentsBulkTrashedNone = i18n.AP("admin.comments.bulk_trashed_none",
		"Nothing changed: the selected comments cannot be moved to trash.", "one", "Nothing changed: the selected comment cannot be moved to trash.")
	msgCommentsBulkDeleted        = i18n.AP("admin.comments.bulk_deleted", "{n} comments deleted.", "one", "{n} comment deleted.")
	msgCommentsBulkDeletedStopped = i18n.AP("admin.comments.bulk_deleted_stopped",
		"{n} of {total} comments deleted, then it stopped. Try again.", "one", "{n} of {total} comment deleted, then it stopped. Try again.")
	msgCommentsBulkDeletedNone = i18n.AP("admin.comments.bulk_deleted_none",
		"Nothing changed: the selected comments cannot be deleted.", "one", "Nothing changed: the selected comment cannot be deleted.")
	msgCommentsBulkSkipped = i18n.AP("admin.comments.bulk_skipped", "{n} skipped (already in that state or gone).", "one", "{n} skipped (already in that state or gone).")
)

// modBulkTexts are the result sentences of one bulk action (catalog ids).
type modBulkTexts struct{ done, stopped, none string }

func (a *Admin) handleCommentsBulk(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.Comments
	if svc == nil {
		a.unavailableT(w, r, msgCommentsUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	_ = r.ParseForm()
	back := a.modBack(r)
	ids := modUniqueIDs(r.PostForm["id"])
	if len(ids) == 0 {
		a.flashT(w, r, "error", msgCommentsBulkNone)
		Redirect(w, r, back)
		return
	}
	if len(ids) > modMaxBulk {
		a.SetFlash(w, r, "error", l.Plural(msgCommentsBulkMax, modMaxBulk))
		Redirect(w, r, back)
		return
	}
	ctx, actor := r.Context(), modActor(r)
	action := r.PostFormValue("action")
	var (
		n     int
		err   error
		texts modBulkTexts
	)
	switch action {
	case "approve":
		n, err = svc.Approve(ctx, ids, actor)
		texts = modBulkTexts{msgCommentsBulkApproved, msgCommentsBulkApprovedStopped, msgCommentsBulkApprovedNone}
	case "spam":
		n, err = svc.MarkSpam(ctx, ids, SpamTeach{}, actor)
		texts = modBulkTexts{msgCommentsBulkSpammed, msgCommentsBulkSpammedStopped, msgCommentsBulkSpammedNone}
	case "trash":
		n, err = svc.Trash(ctx, ids, actor)
		texts = modBulkTexts{msgCommentsBulkTrashed, msgCommentsBulkTrashedStopped, msgCommentsBulkTrashedNone}
	case "delete":
		if r.PostFormValue("confirmed") != "1" {
			hidden := []hiddenField{{"action", "delete"}, {"confirmed", "1"}, {"back", back}}
			for _, id := range ids {
				hidden = append(hidden, hiddenField{"id", id})
			}
			a.renderConfirm(w, r, confirmData{
				Title:   l.Plural(msgCommentsBulkDeleteTitle, len(ids)),
				Message: l.Plural(msgCommentsBulkDeleteMsg, len(ids)),
				Post:    a.adminPath + "/comments/bulk", Label: l.Plural(msgCommentsBulkDeleteLabel, len(ids)), Back: back, Danger: true, Hidden: hidden,
			})
			return
		}
		n, err = svc.Delete(ctx, ids, actor)
		texts = modBulkTexts{msgCommentsBulkDeleted, msgCommentsBulkDeletedStopped, msgCommentsBulkDeletedNone}
	default:
		a.errorT(w, r, http.StatusBadRequest, msgCommentsUnknownAction, msgCommentsBulkChoose)
		return
	}
	// Rows changed before an error are real: audit them either way.
	if n > 0 {
		a.audit(r, "comments."+action, "comments", map[string]any{"ids": ids, "done": n, "skipped": len(ids) - n})
	}
	if err != nil {
		a.logger().Error("comment bulk "+action+" failed", "err", err)
		stopped := l.Plural(texts.stopped, len(ids), i18n.A("n", strconv.Itoa(n)), i18n.A("total", strconv.Itoa(len(ids))))
		a.SetFlash(w, r, "error", stopped)
		Redirect(w, r, back)
		return
	}
	msg := l.Plural(texts.done, n)
	kind := "success"
	switch skipped := len(ids) - n; {
	case n == 0:
		kind, msg = "error", l.Plural(texts.none, len(ids))
	case skipped > 0:
		msg += " " + l.Plural(msgCommentsBulkSkipped, skipped)
	}
	a.SetFlash(w, r, kind, msg)
	Redirect(w, r, back)
}
