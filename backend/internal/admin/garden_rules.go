package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/redirect"
)

// The Overview garden: each source's facts become items here. The rules are
// pure (they take the clock and read no store), so they are tested without a
// rig; garden.go gathers the facts per viewer.

// Garden levels, most urgent first.
const (
	gardenUrgent = "urgent"
	gardenWeek   = "week"
	gardenMinute = "minute"
)

// Thresholds that turn a fact into an item.
const (
	gardenDraftAge    = 14 * 24 * time.Hour
	gardenMissingHits = 100
)

// Mark states.
const (
	gardenStateDone      = "done"
	gardenStateSnoozed   = "snoozed"
	gardenStateDismissed = "dismissed"
	gardenStateOff       = "off"
)

// gardenDismissFor is how long a dismissal hides an item.
const gardenDismissFor = 90 * 24 * time.Hour

// gardenItem is one thing to look at. Key is stable across loads; Fingerprint
// changes when the facts behind it do, which reopens a ticked or snoozed item.
type gardenItem struct {
	Key, Title, Detail, Source string // Key: "health:<Group>/<Label>", "forms:new", "comments:pending", "content:drafts", "missing:pages", "launch:<slug>", "csp:prompt"
	Href, Action               string
	PostPath, PostLabel        string // admin-relative POST route and label of a primary one-button form shown before the Href link
	Level                      string // gardenUrgent | gardenWeek | gardenMinute
	Auto                       bool   // health-backed: clears itself, no tick, snoozable
	Fingerprint                string
	At                         time.Time                         // newest fact, ordering only
	Done                       bool                              // ticked today: drawn as a flower
	MenuID                     string                            // popover id of the row menu, set by buildGarden
	say                        func(l i18n.Localizer) gardenText // the words in l; nil: the English fields are data
}

// gardenText is the words of an item in one language.
type gardenText struct{ Title, Detail, Source, Action, PostLabel string }

// worded fills the English fields from say and keeps say for localize.
func (it gardenItem) worded(say func(l i18n.Localizer) gardenText) gardenItem {
	t := say(adminEnglish())
	it.Title, it.Detail, it.Source, it.Action, it.PostLabel = t.Title, t.Detail, t.Source, t.Action, t.PostLabel
	it.say = say
	return it
}

// localize rewrites the words in l's language. Display only: keys,
// fingerprints and the title a mark stores stay English.
func (it *gardenItem) localize(l i18n.Localizer) {
	if it.say == nil {
		return
	}
	t := it.say(l)
	it.Title, it.Detail, it.Source, it.Action, it.PostLabel = t.Title, t.Detail, t.Source, t.Action, t.PostLabel
}

// Words of the Overview items.
var (
	msgGardenSrcHealth   = i18n.AM("admin.garden.src_health", "Site health · {group}")
	msgGardenSrcForms    = i18n.AM("admin.garden.src_forms", "Forms")
	msgGardenSrcComments = i18n.AM("admin.garden.src_comments", "Comments")
	msgGardenSrcContent  = i18n.AM("admin.garden.src_content", "Content")
	msgGardenSrcRedirect = i18n.AM("admin.garden.src_redirects", "Redirects")
	msgGardenSrcLaunch   = i18n.AM("admin.garden.src_launch", "Launch checklist")
	msgGardenSrcSecurity = i18n.AM("admin.garden.src_security", "Security")
	msgGardenFix         = i18n.AM("admin.garden.fix", "Fix")
	msgGardenReview      = i18n.AM("admin.garden.review", "Review")
	msgGardenLearnMore   = i18n.AM("admin.garden.learn_more", "Learn more")

	msgGardenFormsNew      = i18n.AP("admin.garden.forms_new", "{n} new form submissions", "one", "{n} new form submission")
	msgGardenFormsNewMore  = i18n.AP("admin.garden.forms_new_more", "{n}+ new form submissions", "one", "{n}+ new form submissions")
	msgGardenComments      = i18n.AP("admin.garden.comments", "{n} comments are waiting for review", "one", "{n} comment is waiting for review")
	msgGardenDrafts        = i18n.AP("admin.garden.drafts", "{n} drafts have not been touched for 14 days", "one", "{n} draft has not been touched for 14 days")
	msgGardenDraftsMore    = i18n.AP("admin.garden.drafts_more", "{n}+ drafts have not been touched for 14 days", "one", "{n}+ drafts have not been touched for 14 days")
	msgGardenMissing       = i18n.AP("admin.garden.missing", "{n} missing pages have no redirect", "one", "{n} missing page has no redirect")
	msgGardenMissingMore   = i18n.AP("admin.garden.missing_more", "{n}+ missing pages have no redirect", "one", "{n}+ missing pages have no redirect")
	msgGardenMissingDetail = i18n.AM("admin.garden.missing_detail", "Each was requested 100 times or more.")
)

// healthText is the words of an item backed by a health check.
func healthText(c *healthCheck, action string) func(l i18n.Localizer) gardenText {
	return func(l i18n.Localizer) gardenText {
		return gardenText{
			Title:  healthWord(l, healthLabelText, c.Label),
			Detail: c.shown(l),
			Source: l.T(msgGardenSrcHealth, i18n.A("group", healthWord(l, healthGroupText, c.Group))),
			Action: l.T(action),
		}
	}
}

// gardenMark is a viewer's tick, snooze, dismissal or turn-off of one item.
type gardenMark struct {
	Fingerprint, State string // State: gardenStateDone | gardenStateSnoozed | gardenStateDismissed | gardenStateOff
	At                 time.Time
	Until              time.Time // dismissed only
	Title              string    // dismissed and off: the item's title when marked
}

// gardenPlant is one drawn plant: precomputed SVG geometry.
type gardenPlant struct {
	Stem, Leaves, Bud          string
	Petals                     [5][2]float64
	HeartX, HeartY, TagX, TagY float64
	Done                       bool
	Level                      string
}

// volatileHealth are the checks whose value moves all the time; their
// fingerprint is the level only, so "6 GB free" -> "5 GB free" keeps a snooze.
var volatileHealth = map[string]bool{"Free disk": true, "Last backup": true, "Off-site backup": true, "Errors served": true}

// gardenHash is a short stable digest of the facts behind an item.
func gardenHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:6])
}

func healthFingerprint(c *healthCheck) string {
	if volatileHealth[c.Label] {
		return c.Level
	}
	return gardenHash(c.Level, c.Value)
}

func healthKey(c *healthCheck) string { return "health:" + c.Group + "/" + c.Label }

// healthItems is one Auto item per check that is not ok: bad is urgent, warn
// is this week. A check that passes is simply not there next time.
func healthItems(checks []*healthCheck) []gardenItem {
	var out []gardenItem
	for _, c := range checks {
		if c == nil || c.Level == healthOK {
			continue
		}
		level := gardenWeek
		if c.Level == healthBad {
			level = gardenUrgent
		}
		out = append(out, gardenItem{Key: healthKey(c), Href: c.Href, Level: level, Auto: true, Fingerprint: healthFingerprint(c)}.
			worded(healthText(c, msgGardenFix)))
	}
	return out
}

// updateItem is the one item the update check adds although the check itself
// is ok: the owner has to decide (updates off, a major release, notify only).
// It shares the health key; a check that is not ok is already an item.
func updateItem(c *healthCheck, decision string) *gardenItem {
	if c == nil || c.Level != healthOK {
		return nil
	}
	switch decision {
	case updOff, updMajor, updNotify:
	default:
		return nil
	}
	it := gardenItem{Key: healthKey(c), Href: c.Href, Level: gardenWeek, Auto: true, Fingerprint: healthFingerprint(c)}.
		worded(healthText(c, msgGardenReview))
	return &it
}

// submissionItem is the new form submissions; nil when none is new.
func submissionItem(subs []*form.FormSubmission, partial bool, href string) *gardenItem {
	var n int
	var newest *form.FormSubmission
	for _, s := range subs {
		if s == nil || s.Status != form.SubmissionStatusNew {
			continue
		}
		n++
		if newest == nil || s.CreatedAt.After(newest.CreatedAt) {
			newest = s
		}
	}
	if n == 0 {
		return nil
	}
	id := msgGardenFormsNew
	if partial {
		id = msgGardenFormsNewMore
	}
	it := gardenItem{Key: "forms:new", Href: href, Level: gardenMinute,
		Fingerprint: gardenHash(strconv.Itoa(n), newest.ID.String()), At: newest.CreatedAt}.
		worded(func(l i18n.Localizer) gardenText {
			return gardenText{Title: l.Plural(id, n), Source: l.T(msgGardenSrcForms), Action: l.T(msgCommonOpen)}
		})
	return &it
}

// commentItem is the pending comments; nil when none waits. newest is the
// newest pending one (the fingerprint), and may be nil.
func commentItem(pending int, newest *CommentRow, href string) *gardenItem {
	if pending <= 0 {
		return nil
	}
	it := gardenItem{Key: "comments:pending", Href: href, Level: gardenMinute}.
		worded(func(l i18n.Localizer) gardenText {
			return gardenText{Title: l.Plural(msgGardenComments, pending), Source: l.T(msgGardenSrcComments), Action: l.T(msgGardenReview)}
		})
	id := ""
	if newest != nil {
		id, it.At = newest.ID, newest.CreatedAt
	}
	it.Fingerprint = gardenHash(strconv.Itoa(pending), id)
	return &it
}

// draftItem is the drafts untouched for 14 days or more (updated_at at or
// before now-14d); nil when none. total is how many drafts the read matched,
// so a read that was cut short shows "N+".
func draftItem(now time.Time, drafts []*entity.Entity, total int, href string) *gardenItem {
	cutoff := now.Add(-gardenDraftAge)
	var n int
	var newest *entity.Entity
	for _, e := range drafts {
		if e == nil || e.UpdatedAt.After(cutoff) {
			continue
		}
		n++
		if newest == nil || e.UpdatedAt.After(newest.UpdatedAt) {
			newest = e
		}
	}
	if n == 0 {
		return nil
	}
	id := msgGardenDrafts
	if total > len(drafts) {
		id = msgGardenDraftsMore
	}
	it := gardenItem{Key: "content:drafts", Href: href, Level: gardenMinute,
		Fingerprint: gardenHash(strconv.Itoa(n), strconv.Itoa(total), newest.ID.String()), At: newest.UpdatedAt}.
		worded(func(l i18n.Localizer) gardenText {
			return gardenText{Title: l.Plural(id, n), Source: l.T(msgGardenSrcContent), Action: l.T(msgGardenReview)}
		})
	return &it
}

// missingItem is the missing pages with 100 hits or more; nil when none.
// capped is true when the read was cut short, so the count is "N+".
func missingItem(entries []*redirect.NotFoundEntry, capped bool, href string) *gardenItem {
	var paths []string
	var at time.Time
	for _, e := range entries {
		if e == nil || e.HitCount < gardenMissingHits {
			continue
		}
		paths = append(paths, e.Path)
		if e.LastSeenAt.After(at) {
			at = e.LastSeenAt
		}
	}
	if len(paths) == 0 {
		return nil
	}
	sort.Strings(paths)
	id := msgGardenMissing
	if capped {
		id = msgGardenMissingMore
	}
	n := len(paths)
	it := gardenItem{Key: "missing:pages", Href: href, Level: gardenWeek, Fingerprint: gardenHash(paths...), At: at}.
		worded(func(l i18n.Localizer) gardenText {
			return gardenText{Title: l.Plural(id, n), Detail: l.T(msgGardenMissingDetail), Source: l.T(msgGardenSrcRedirect), Action: l.T(msgGardenReview)}
		})
	return &it
}

// launchSlug is the stable part of a launch item's key: its title, lower-cased
// with runs of other characters as one dash.
func launchSlug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	return b.String()
}

// launchGardenItems is each launch step that is not done: a warning is this
// week, a to-do is a minute. A step that links where a health item already
// links is dropped (healthHrefs), so one problem is one item.
func launchGardenItems(items []launchItem, healthHrefs map[string]bool) []gardenItem {
	var out []gardenItem
	for _, it := range items {
		if it.State == launchDone {
			continue
		}
		href, action := it.Href, ""
		if it.Action != nil {
			if it.Action.Href != "" {
				href = it.Action.Href
			}
			if it.Action.Label != "" {
				action = it.Action.Label
			}
		}
		if href != "" && healthHrefs[href] {
			continue
		}
		level := gardenMinute
		if it.State == launchWarn {
			level = gardenWeek
		}
		out = append(out, gardenItem{Key: "launch:" + launchSlug(it.Title), Href: href, Level: level, Fingerprint: it.State}.
			worded(func(l i18n.Localizer) gardenText {
				act := action
				if act == "" {
					act = l.T(msgCommonOpen)
				}
				// Title and Detail are the checklist's own words (8c).
				return gardenText{Title: it.Title, Detail: it.Detail, Source: l.T(msgGardenSrcLaunch), Action: act}
			}))
	}
	return out
}

// markHides reports whether mk hides its item whatever the item's fingerprint:
// a dismissal until Until, a turn-off for good. Other states never do.
func markHides(mk gardenMark, now time.Time) bool {
	switch mk.State {
	case gardenStateOff:
		return true
	case gardenStateDismissed:
		return !mk.Until.IsZero() && now.Before(mk.Until)
	}
	return false
}

// applyMarks folds the viewer's marks in. Dismissed and off marks hide their
// item first, whatever its fingerprint. Any other mark only counts while its
// fingerprint matches the item's. Snoozed: hidden. Ticked: a flower for the
// rest of that site-local day, then hidden. A tick on an Auto item is ignored
// (it clears itself). Order is kept.
func applyMarks(items []gardenItem, marks map[string]gardenMark, now time.Time, loc *time.Location) []gardenItem {
	if loc == nil {
		loc = time.UTC
	}
	y, m, d := now.In(loc).Date()
	out := make([]gardenItem, 0, len(items))
	for _, it := range items {
		mk, ok := marks[it.Key]
		if ok && markHides(mk, now) {
			continue
		}
		if !ok || mk.Fingerprint != it.Fingerprint {
			out = append(out, it)
			continue
		}
		switch mk.State {
		case gardenStateSnoozed:
			continue
		case gardenStateDone:
			if it.Auto {
				out = append(out, it)
				continue
			}
			my, mm, md := mk.At.In(loc).Date()
			if my == y && mm == m && md == d {
				it.Done = true
				out = append(out, it)
			}
		default:
			out = append(out, it)
		}
	}
	return out
}

func gardenRank(level string) int {
	switch level {
	case gardenUrgent:
		return 0
	case gardenWeek:
		return 1
	}
	return 2
}

// sortGarden orders by level (urgent, this week, a minute), newest fact first
// inside a level, then by key so the order is stable.
func sortGarden(items []gardenItem) {
	sort.SliceStable(items, func(i, k int) bool {
		a, b := items[i], items[k]
		if ra, rb := gardenRank(a.Level), gardenRank(b.Level); ra != rb {
			return ra < rb
		}
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		return a.Key < b.Key
	})
}

// gnum formats a coordinate for an SVG path: at most two decimals.
func gnum(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

// The garden is drawn in beds of up to gardenRowSize plants. The first bed is
// the front row; later ones sit behind it, smaller and fainter, so 30 items
// are still 30 plants that do not touch. Items arrive sorted, so the most
// urgent are in front. Past gardenRows beds the back bed holds every
// remaining item as a small sprout.
const (
	gardenRowSize = 12
	gardenRows    = 3
	gardenRowStep = 34.0 // vertical distance between two beds' ground lines
	gardenLocal   = 118.0
)

// gardenRowScale is how much smaller each bed is than the one in front.
var gardenRowScale = [gardenRows]float64{1, .78, .62}

// gardenRow is one bed: its plants in local coordinates (ground at 118) and
// the transform that puts it in place.
type gardenRow struct {
	Transform string // empty when the bed needs none
	Depth     string // "" (front), "mid" or "back"
	Plants    []gardenPlant
	Sprouts   string // one path of sprouts when the back bed overflows
}

// gardenDrawing is the whole garden: the beds back to front, in draw order.
type gardenDrawing struct {
	H      int // viewBox height; the width is always 560
	Ground string
	Grass  string
	Rows   []gardenRow
}

// layoutGarden is the garden drawing for the items, nil without items.
func layoutGarden(items []gardenItem) *gardenDrawing {
	n := len(items)
	if n == 0 {
		return nil
	}
	beds := min((n+gardenRowSize-1)/gardenRowSize, gardenRows)
	h := 140 + int(gardenRowStep)*(beds-1)
	front := float64(h - 22)
	d := &gardenDrawing{H: h,
		Ground: fmt.Sprintf("M10 %sH550", gnum(front)),
		Grass:  fmt.Sprintf("M30 %[1]sh40M120 %[1]sh70M260 %[1]sh30M380 %[1]sh90", gnum(front+6)),
	}
	for r := beds - 1; r >= 0; r-- {
		lo, hi := r*gardenRowSize, min((r+1)*gardenRowSize, n)
		if r == gardenRows-1 {
			hi = n
		}
		bed := items[lo:hi]
		s, base := gardenRowScale[r], front-gardenRowStep*float64(r)
		row := gardenRow{Depth: [gardenRows]string{"", "mid", "back"}[r]}
		if s != 1 || base != gardenLocal {
			row.Transform = fmt.Sprintf("translate(0 %s) scale(%s)", gnum(base-gardenLocal*s), gnum(s))
		}
		if r == 0 {
			// The front bed keeps the one-row layout: the items share 520 units.
			w := 520.0 / float64(len(bed))
			for k, it := range bed {
				row.Plants = append(row.Plants, plantAt(20+w*float64(k)+w/2, k, it))
			}
			d.Rows = append(d.Rows, row)
			continue
		}
		span := 520 * s
		x0 := 280 - span/2
		if len(bed) > gardenRowSize {
			var b strings.Builder
			for k := range bed {
				b.WriteString(sproutAt((x0+span*(float64(k)+.5)/float64(len(bed)))/s, k))
			}
			row.Sprouts = b.String()
			d.Rows = append(d.Rows, row)
			continue
		}
		// A bed behind the front one keeps full-row spacing, centred; the
		// middle bed is offset half a plant so its plants show between the
		// front ones.
		w := span / gardenRowSize
		start := x0 + (span-w*float64(len(bed)))/2
		if r == 1 {
			start += w / 2
		}
		for k, it := range bed {
			row.Plants = append(row.Plants, plantAt((start+w*float64(k)+w/2)/s, k+r*5, it))
		}
		d.Rows = append(d.Rows, row)
	}
	return d
}

// plantAt is one plant at x on the local ground line, alternating lean,
// heights 40 to 65.
func plantAt(x float64, k int, it gardenItem) gardenPlant {
	const base = gardenLocal
	h := float64(40 + (k*37)%26)
	lean := 4.0
	if k%2 == 1 {
		lean = -4
	}
	top := base - h
	return gardenPlant{
		Stem: fmt.Sprintf("M%s %s q%s %s 0 %s", gnum(x), gnum(base), gnum(lean), gnum(-h/2), gnum(-h)),
		Leaves: fmt.Sprintf("M%s %s q-10 -4 -14 -12 q10 0 14 12M%s %s q10 -4 13 -11 q-9 0 -13 11",
			gnum(x), gnum(base-h*.35), gnum(x), gnum(base-h*.55)),
		Bud:    fmt.Sprintf("M%s %s c-5 -4 -5 -10 0 -14 c5 4 5 10 0 14z", gnum(x), gnum(top)),
		Petals: [5][2]float64{{x, top - 13}, {x + 7, top - 7}, {x - 7, top - 7}, {x + 4, top + 1}, {x - 4, top + 1}},
		HeartX: x, HeartY: top - 5, TagX: x, TagY: base + 9, Done: it.Done, Level: it.Level,
	}
}

// sproutAt is a small two-leaf sprout at x on the local ground line.
func sproutAt(x float64, k int) string {
	h := float64(10 + (k*37)%8)
	lean := 2.0
	if k%2 == 1 {
		lean = -2
	}
	return fmt.Sprintf("M%s %s q%s %s 0 %sM%s %s q-5 -2 -7 -6M%s %s q5 -2 6 -5",
		gnum(x), gnum(gardenLocal), gnum(lean), gnum(-h/2), gnum(-h),
		gnum(x), gnum(gardenLocal-h*.5), gnum(x), gnum(gardenLocal-h*.7))
}
