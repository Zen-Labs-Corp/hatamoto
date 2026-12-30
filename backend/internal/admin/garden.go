package admin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/overview"
)

// OverviewMarks is the per-user store of ticks, dismissals and turn-offs behind the Overview
// garden; nil means nothing can be ticked and the page still works.
type OverviewMarks interface {
	Marks(ctx context.Context, userID uuid.UUID) (map[string]overview.Mark, error)
	Put(ctx context.Context, m overview.Mark) error
	Delete(ctx context.Context, userID uuid.UUID, key string) error
	DeleteKeys(ctx context.Context, userID uuid.UUID, keys []string) error
}

// gardenDraftRead is how many stale drafts one read lists; the total says
// when there are more.
const gardenDraftRead = 50

// gardenSeg is one cell of a segment bar. Kind: done, todo (Inbox), ok, warn or bad (Health).
type gardenSeg struct{ Kind string }

// gardenHealth is the Health tab.
type gardenHealth struct {
	Groups []healthGroup
	OK     int
	Total  int
	Segs   []gardenSeg
	Failed bool // the checks could not be run
}

// gardenView is everything the Overview page draws.
type gardenView struct {
	View                  string // "inbox" | "health"
	Greeting              string
	Decide, Minute        []gardenItem
	Open, Tended, Total   int
	HealthBad             int
	Tabs                  []map[string]any // nil when only the Inbox exists
	Garden                *gardenDrawing   // nil without items
	Segs                  []gardenSeg
	Health                *gardenHealth // nil for non-owners and when no check is wired
	Failed                []string      // names of the sources that could not be read
	EmptyBody             string
	InboxHref, HealthHref string
	CSRF                  string
}

// gardenOut is what one source found. Checks is only set by the health
// source, Launch only by the launch source (which is folded in after all
// sources ran, so it can drop what a health item already covers).
type gardenOut struct {
	Items  []gardenItem
	Checks []*healthCheck
	Launch []launchItem
	// Partial is set when the source ran but could not see everything, so an
	// item missing from Items does not prove its fact is gone.
	Partial bool
}

// gardenRead is what the sources of one page build found.
type gardenRead struct {
	Items  []gardenItem
	Checks []*healthCheck
	// Settled are the key prefixes of the sources that ran to the end and saw
	// everything: an item of theirs that is absent is really gone.
	Settled []string
	// Held are the keys of launch items hidden only by the health de-dupe: they
	// still exist, so their marks must not lapse.
	Held []string
	// Failed are the names of the sources that failed.
	Failed []string
}

// gardenSource is one independent reader of facts. Prefix is the key prefix
// of the items it owns.
type gardenSource struct {
	Name, Prefix string
	Run          func(ctx context.Context) (gardenOut, error)
}

// withDashMemos lets the sources of one page build share their reads.
func withDashMemos(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, dashScanKey{}, &dashScanMemo{ctx: ctx})
	return context.WithValue(ctx, dashReadsKey{}, &dashReads{ctx: ctx})
}

// gardenSources are the sources the viewer may see. The gating is the
// Overview's: the owner-only stores (404 log, health, updates) are never
// called for an editor, and submissions and comments only for the roles that
// may read them.
func (a *Admin) gardenSources(v viewer) []gardenSource {
	owner := v.Can(authz.ActionDashboardOwnerRead)
	var out []gardenSource
	if owner && len(a.healthChecks()) > 0 {
		out = append(out, gardenSource{Name: "health", Prefix: "health:", Run: a.gardenHealth})
	}
	if owner && a.deps.Growth.Redirects != nil {
		out = append(out, gardenSource{Name: "missing pages", Prefix: "missing:", Run: a.gardenMissing})
	}
	if a.deps.Content.Entities != nil {
		out = append(out, gardenSource{Name: "drafts", Prefix: "content:", Run: a.gardenDrafts})
	}
	if v.Can(authz.ActionFormSubmissionRead) && a.deps.Growth.Forms != nil {
		out = append(out, gardenSource{Name: "submissions", Prefix: "forms:", Run: a.gardenForms})
	}
	if v.Can(authz.ActionCommentRead) && a.deps.Comments != nil {
		out = append(out, gardenSource{Name: "comments", Prefix: "comments:", Run: a.gardenComments})
	}
	if v.Can(authz.ActionSettingsManage) {
		out = append(out, gardenSource{Name: "launch checklist", Prefix: "launch:", Run: a.gardenLaunch})
		if owner {
			out = append(out, gardenSource{Name: "page protection", Prefix: "csp:", Run: a.gardenCSP})
		}
	}
	return out
}

func (a *Admin) gardenHealth(ctx context.Context) (gardenOut, error) {
	checks, leftOut := a.runHealthChecksCounted(ctx)
	out := gardenOut{Checks: checks, Items: healthItems(checks), Partial: leftOut > 0}
	if a.deps.Updates == nil {
		return out, nil
	}
	for _, c := range checks {
		if c.Group != healthSite || c.Label != "Update check" {
			continue
		}
		g, err := a.deps.Updates.Glance(ctx)
		if err != nil {
			a.logger().Warn("admin: overview update decision unreadable", "err", err)
			out.Partial = true
			break
		}
		decision := UpdatesState{Running: g.Running, Mode: g.Mode, Status: g.Status}.Current().Decision
		if it := updateItem(c, decision); it != nil {
			out.Items = append(out.Items, *it)
		}
	}
	return out, nil
}

// gardenMissing keeps the card's 7-day window and reads one row past the page
// so a full list is told from an exact count.
func (a *Admin) gardenMissing(ctx context.Context) (gardenOut, error) {
	since := analyticsNow().AddDate(0, 0, -dashWindowDays)
	list, err := a.deps.Growth.Redirects.ListRecent404Entries(ctx, since, dash404Page+1)
	if err != nil {
		return gardenOut{}, err
	}
	// The list is ordered by hits, so a read cut short only hides pages that
	// would count when the first one left out already has 100 hits.
	capped := len(list) > dash404Page && list[dash404Page].HitCount >= gardenMissingHits
	if len(list) > dash404Page {
		list = list[:dash404Page]
	}
	return one(missingItem(list, capped, a.adminPath+"/settings/redirects/404")), nil
}

func (a *Admin) gardenDrafts(ctx context.Context) (gardenOut, error) {
	c, err := a.dashCounts(ctx)
	if err != nil {
		return gardenOut{}, err
	}
	now := analyticsNow()
	// Exclusive and one microsecond past the cutoff: the rule in draftItem decides.
	before := now.Add(-gardenDraftAge).Add(time.Microsecond)
	draft := entity.StatusDraft
	res, err := a.deps.Content.Entities.ListEntitiesWithOffset(ctx,
		&entity.ListEntitiesFilter{Status: &draft, ExcludeSchemaIDs: reuseSchemaIDs(c.schemas), UpdatedBefore: &before},
		&entity.OffsetPage{Page: 1, Limit: gardenDraftRead})
	if err != nil {
		return gardenOut{}, err
	}
	if res == nil {
		return gardenOut{}, nil
	}
	return one(draftItem(now, res.Items, res.Total, a.adminPath+"/entities?status=draft")), nil
}

func (a *Admin) gardenForms(ctx context.Context) (gardenOut, error) {
	sc, err := a.scanSubmissions(ctx)
	if err != nil {
		return gardenOut{}, err
	}
	out := one(submissionItem(sc.subs, sc.partial, a.adminPath+"/forms/submissions"))
	out.Partial = sc.partial
	return out, nil
}

func (a *Admin) gardenComments(ctx context.Context) (gardenOut, error) {
	c, err := a.deps.Comments.Counts(ctx)
	if err != nil {
		return gardenOut{}, err
	}
	if c.Pending == 0 {
		return gardenOut{}, nil
	}
	page, err := a.deps.Comments.Queue(ctx, CommentFilter{Status: "pending", PerPage: 1})
	if err != nil {
		return gardenOut{}, err
	}
	var newest *CommentRow
	if len(page.Rows) > 0 {
		newest = &page.Rows[0]
	}
	return one(commentItem(c.Pending, newest, a.adminPath+"/comments?status=pending")), nil
}

func (a *Admin) gardenLaunch(ctx context.Context) (gardenOut, error) {
	if a.deps.Site != nil {
		cfg, err := a.deps.Site.Get(ctx)
		if err != nil {
			return gardenOut{}, err
		}
		if launchHidden(cfg) {
			return gardenOut{}, nil
		}
	}
	state, failed := a.readLaunchState(ctx)
	// A failed read leaves its row out, so the source is partial: a tick on that
	// row must not lapse.
	return gardenOut{Launch: launchItems(a.adminPath, state), Partial: failed > 0}, nil
}

// gardenCSP is the page protection prompt: shown to an owner under the same
// conditions as the old card, and never an error (a nudge).
func (a *Admin) gardenCSP(ctx context.Context) (gardenOut, error) {
	if a.deps.CSP == nil || a.deps.Site == nil {
		return gardenOut{}, nil
	}
	if st := a.deps.CSP.CSPState(); st.Enforcing || st.EnvForced {
		return gardenOut{}, nil
	}
	cfg, err := a.deps.Site.Get(ctx)
	if err != nil {
		a.logger().Error("overview: site settings unreadable for the page protection item", "err", err)
		return gardenOut{Partial: true}, nil
	}
	if cspPromptHidden(cfg, analyticsNow()) {
		return gardenOut{}, nil
	}
	it := gardenItem{Key: "csp:prompt", Href: cspDocsURL, PostPath: cspEnforcePath, Level: gardenMinute, Fingerprint: "prompt"}.
		worded(func(l i18n.Localizer) gardenText {
			return gardenText{Title: l.T(msgGardenCSPTitle), Detail: l.T(msgGardenCSPDetail), Source: l.T(msgGardenSrcSecurity),
				Action: l.T(msgGardenLearnMore), PostLabel: l.T(msgGardenCSPPost)}
		})
	return one(&it), nil
}

func one(it *gardenItem) gardenOut {
	if it == nil {
		return gardenOut{}
	}
	return gardenOut{Items: []gardenItem{*it}}
}

// gardenItems runs the viewer's sources in parallel (only the one owning the
// key prefix `only` when it is not empty) and returns their items, unmarked
// and unsorted, plus the health checks when the health source ran. A source
// that fails is logged and left out; the others are unaffected.
func (a *Admin) gardenItems(ctx context.Context, v viewer, only string) gardenRead {
	if ctx.Value(dashReadsKey{}) == nil {
		ctx = withDashMemos(ctx)
	}
	var srcs []gardenSource
	for _, s := range a.gardenSources(v) {
		if only == "" || s.Prefix == only {
			srcs = append(srcs, s)
		}
	}
	res := make([]gardenOut, len(srcs))
	fns := make([]func(context.Context) error, len(srcs))
	for i, s := range srcs {
		fns[i] = func(ctx context.Context) (err error) {
			res[i], err = s.Run(ctx)
			return err
		}
	}
	errs := a.runDash(ctx, fns)
	var read gardenRead
	var launch []launchItem
	for i, s := range srcs {
		// res[i] is only safe to read when the source finished without error:
		// a timed-out one may still be writing it.
		if errs[i] != nil {
			a.logger().Error("admin: overview source failed", "source", s.Name, "err", errs[i])
			read.Failed = append(read.Failed, s.Name)
			continue
		}
		read.Items = append(read.Items, res[i].Items...)
		read.Checks = append(read.Checks, res[i].Checks...)
		launch = append(launch, res[i].Launch...)
		if !res[i].Partial {
			read.Settled = append(read.Settled, s.Prefix)
		}
	}
	hrefs := map[string]bool{}
	for _, it := range read.Items {
		if strings.HasPrefix(it.Key, "health:") && it.Href != "" {
			hrefs[it.Href] = true
		}
	}
	for _, it := range launchGardenItems(launch, nil) {
		read.Held = append(read.Held, it.Key)
	}
	read.Items = append(read.Items, launchGardenItems(launch, hrefs)...)
	return read
}

// lapseMarks drops the marks whose item is gone: the source that owns the key
// ran to the end and no longer lists it, so the fact it marked has passed. If
// the item comes back it is a new event and must not stay hidden. A failed or
// partial source is never in read.Settled, so it keeps its marks. A live
// dismissal and a turn-off are kept even when the item is gone (they are
// restored from the profile page); an expired dismissal is deleted. A failure
// to delete is only logged; the next load tries again.
func (a *Admin) lapseMarks(ctx context.Context, read gardenRead, marks map[string]gardenMark, now time.Time) {
	u := userFrom(ctx)
	if a.deps.Overview == nil || u == nil || len(marks) == 0 {
		return
	}
	uid, err := uuid.Parse(u.ID)
	if err != nil {
		return
	}
	present := make(map[string]bool, len(read.Items))
	for _, it := range read.Items {
		present[it.Key] = true
	}
	for _, k := range read.Held {
		present[k] = true
	}
	var gone []string
	for k, mk := range marks {
		switch mk.State {
		case gardenStateOff:
			continue
		case gardenStateDismissed:
			if !markHides(mk, now) {
				gone = append(gone, k)
			}
			continue
		}
		if !present[k] && slices.Contains(read.Settled, gardenKeyPrefix(k)) {
			gone = append(gone, k)
		}
	}
	if len(gone) == 0 {
		return
	}
	if err := a.deps.Overview.DeleteKeys(ctx, uid, gone); err != nil {
		a.logger().Error("admin: overview marks of passed items not removed", "err", err)
	}
}

// gardenMarks is the viewer's marks as the rules read them; empty without a
// store, a signed-in user or a readable table.
func (a *Admin) gardenMarks(ctx context.Context) map[string]gardenMark {
	out := map[string]gardenMark{}
	u := userFrom(ctx)
	if a.deps.Overview == nil || u == nil {
		return out
	}
	uid, err := uuid.Parse(u.ID)
	if err != nil {
		return out
	}
	marks, err := a.deps.Overview.Marks(ctx, uid)
	if err != nil {
		a.logger().Error("admin: overview marks unreadable", "err", err)
		return out
	}
	for k, m := range marks {
		out[k] = gardenMark{Fingerprint: m.Fingerprint, State: m.State, At: m.At, Until: m.Until, Title: m.Title}
	}
	return out
}

// Words of the Overview page that Go picks: the CSP prompt and the greeting.
var (
	msgGardenCSPTitle  = i18n.AM("admin.garden.csp_title", "Turn on stricter page protection")
	msgGardenCSPDetail = i18n.AM("admin.garden.csp_detail", "Tells browsers to refuse scripts the site did not ask for.")
	msgGardenCSPPost   = i18n.AM("admin.garden.csp_post", "Turn on protection")

	msgGreetMorning       = i18n.AM("admin.dashboard.greet_morning", "Good morning")
	msgGreetAfternoon     = i18n.AM("admin.dashboard.greet_afternoon", "Good afternoon")
	msgGreetEvening       = i18n.AM("admin.dashboard.greet_evening", "Good evening")
	msgGreetMorningName   = i18n.AM("admin.dashboard.greet_morning_name", "Good morning, {name}")
	msgGreetAfternoonName = i18n.AM("admin.dashboard.greet_afternoon_name", "Good afternoon, {name}")
	msgGreetEveningName   = i18n.AM("admin.dashboard.greet_evening_name", "Good evening, {name}")
)

// gardenGreeting is the line above the Overview: the part of the day, and the
// first word of the viewer's name when there is one.
func gardenGreeting(l i18n.Localizer, now time.Time, loc *time.Location, name string) string {
	plain, named := msgGreetEvening, msgGreetEveningName
	switch h := now.In(loc).Hour(); {
	case h < 12:
		plain, named = msgGreetMorning, msgGreetMorningName
	case h < 18:
		plain, named = msgGreetAfternoon, msgGreetAfternoonName
	}
	if f := strings.Fields(name); len(f) > 0 {
		return l.T(named, i18n.A("name", f[0]))
	}
	return l.T(plain)
}

// buildGarden gathers the page for one viewer. view is "health" or anything
// else for the Inbox; Health is the owner's only.
func (a *Admin) buildGarden(ctx context.Context, l i18n.Localizer, v viewer, u *CurrentUser, view string) *gardenView {
	ctx = withDashMemos(ctx)
	loc := a.siteLocation(ctx)
	now := analyticsNow()
	// The marks are read beside the sources, under their own deadline: a slow
	// source that uses up the page's must not make every mark vanish.
	mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dashTimeout)
	defer cancel()
	marksCh := make(chan map[string]gardenMark, 1)
	go func() { marksCh <- a.gardenMarks(mctx) }()
	read := a.gardenItems(ctx, v, "")
	checks := read.Checks
	marks := <-marksCh
	a.lapseMarks(mctx, read, marks, now)
	items := applyMarks(read.Items, marks, now, loc)
	sortGarden(items)
	for i := range items {
		items[i].localize(l)
		items[i].MenuID = fmt.Sprintf("garden-menu-%d", i)
	}

	g := &gardenView{Failed: read.Failed, View: "inbox", InboxHref: a.adminPath + "/", HealthHref: a.adminPath + "/?view=health", CSRF: csrfToken(ctx)}
	if u != nil {
		g.Greeting = gardenGreeting(l, now, loc, u.Name)
	} else {
		g.Greeting = gardenGreeting(l, now, loc, "")
	}
	if len(checks) > 0 {
		g.Health = a.gardenHealthView(l, checks)
		for _, c := range checks {
			if c.Level != healthOK {
				g.HealthBad++
			}
		}
	} else if v.Can(authz.ActionDashboardOwnerRead) && len(a.healthChecks()) > 0 {
		g.Health = &gardenHealth{Failed: true}
	}
	if view == "health" && g.Health != nil {
		g.View = "health"
	}

	for _, it := range items {
		g.Total++
		if it.Done {
			g.Tended++
			g.Segs = append(g.Segs, gardenSeg{Kind: "done"})
		} else {
			g.Open++
		}
		if it.Level == gardenMinute {
			g.Minute = append(g.Minute, it)
		} else {
			g.Decide = append(g.Decide, it)
		}
	}
	for range g.Open {
		g.Segs = append(g.Segs, gardenSeg{Kind: "todo"})
	}
	g.Garden = layoutGarden(items)
	if g.Health != nil {
		g.Tabs = []map[string]any{
			{"Label": l.T(msgDashInbox), "Href": g.InboxHref, "Active": g.View == "inbox", "Count": g.Open},
			{"Label": l.T(msgDashHealth), "Href": g.HealthHref, "Active": g.View == "health", "Count": g.HealthBad},
		}
	}
	if g.Total == 0 {
		g.EmptyBody = gardenEmptyBody(l, g)
	}
	return g
}

// gardenHealthView arranges the checks for the Health tab.
func (a *Admin) gardenHealthView(l i18n.Localizer, checks []*healthCheck) *gardenHealth {
	groups, ok := healthGroupsOf(l, checks)
	h := &gardenHealth{Groups: groups, OK: ok, Total: len(checks)}
	for _, grp := range healthGroupOrder {
		for _, c := range checks {
			if c.Group == grp {
				h.Segs = append(h.Segs, gardenSeg{Kind: c.Level})
			}
		}
	}
	return h
}

// gardenEmptyBody is the line under "Nothing to tend": a koan, or nothing when a read
// failed, since a failed read cannot say that nothing is pending.
func gardenEmptyBody(l i18n.Localizer, g *gardenView) string {
	if len(g.Failed) > 0 {
		return ""
	}
	return l.T(gardenKoan())
}
