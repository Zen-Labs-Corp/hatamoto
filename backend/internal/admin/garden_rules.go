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
	At                         time.Time // newest fact, ordering only
	Done                       bool      // ticked today: drawn as a flower
	MenuID                     string    // popover id of the row menu, set by buildGarden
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
		out = append(out, gardenItem{Key: healthKey(c), Title: c.Label, Detail: c.Value, Source: "Site health · " + c.Group,
			Href: c.Href, Action: "Fix", Level: level, Auto: true, Fingerprint: healthFingerprint(c)})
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
	return &gardenItem{Key: healthKey(c), Title: c.Label, Detail: c.Value, Source: "Site health · " + c.Group,
		Href: c.Href, Action: "Review", Level: gardenWeek, Auto: true, Fingerprint: healthFingerprint(c)}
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
	count := strconv.Itoa(n)
	if partial {
		count += "+"
	}
	title := count + " new form submissions"
	if n == 1 && !partial {
		title = "1 new form submission"
	}
	return &gardenItem{Key: "forms:new", Title: title, Source: "Forms", Href: href, Action: "Open", Level: gardenMinute,
		Fingerprint: gardenHash(strconv.Itoa(n), newest.ID.String()), At: newest.CreatedAt}
}

// commentItem is the pending comments; nil when none waits. newest is the
// newest pending one (the fingerprint), and may be nil.
func commentItem(pending int, newest *CommentRow, href string) *gardenItem {
	if pending <= 0 {
		return nil
	}
	title := strconv.Itoa(pending) + " comments are waiting for review"
	if pending == 1 {
		title = "1 comment is waiting for review"
	}
	it := &gardenItem{Key: "comments:pending", Title: title, Source: "Comments", Href: href, Action: "Review", Level: gardenMinute}
	id := ""
	if newest != nil {
		id, it.At = newest.ID, newest.CreatedAt
	}
	it.Fingerprint = gardenHash(strconv.Itoa(pending), id)
	return it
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
	count := strconv.Itoa(n)
	if total > len(drafts) {
		count += "+"
	}
	title := count + " drafts have not been touched for 14 days"
	if n == 1 && total <= len(drafts) {
		title = "1 draft has not been touched for 14 days"
	}
	return &gardenItem{Key: "content:drafts", Title: title, Source: "Content", Href: href, Action: "Review", Level: gardenMinute,
		Fingerprint: gardenHash(strconv.Itoa(n), strconv.Itoa(total), newest.ID.String()), At: newest.UpdatedAt}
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
	count := strconv.Itoa(len(paths))
	if capped {
		count += "+"
	}
	title := count + " missing pages have no redirect"
	if len(paths) == 1 && !capped {
		title = "1 missing page has no redirect"
	}
	return &gardenItem{Key: "missing:pages", Title: title, Detail: "Each was requested 100 times or more.", Source: "Redirects", Href: href,
		Action: "Review", Level: gardenWeek, Fingerprint: gardenHash(paths...), At: at}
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
		href, action := it.Href, "Open"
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
		out = append(out, gardenItem{Key: "launch:" + launchSlug(it.Title), Title: it.Title, Detail: it.Detail, Source: "Launch checklist",
			Href: href, Action: action, Level: level, Fingerprint: it.State})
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

// countHidden counts the present items a dismissal or turn-off hides, which
// is what the profile page lists for restoring.
func countHidden(items []gardenItem, marks map[string]gardenMark, now time.Time) int {
	n := 0
	for _, it := range items {
		if mk, ok := marks[it.Key]; ok && markHides(mk, now) {
			n++
		}
	}
	return n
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

// layoutPlants is the garden drawing: one plant per item across 520 units on
// a ground line at 118, alternating lean, heights 40 to 65.
func layoutPlants(items []gardenItem) []gardenPlant {
	n := len(items)
	if n == 0 {
		return nil
	}
	const base = 118.0
	w := 520.0 / float64(n)
	out := make([]gardenPlant, n)
	for k, it := range items {
		x := 20 + w*float64(k) + w/2
		h := float64(40 + (k*37)%26)
		lean := 4.0
		if k%2 == 1 {
			lean = -4
		}
		top := base - h
		p := gardenPlant{
			Stem: fmt.Sprintf("M%s %s q%s %s 0 %s", gnum(x), gnum(base), gnum(lean), gnum(-h/2), gnum(-h)),
			Leaves: fmt.Sprintf("M%s %s q-10 -4 -14 -12 q10 0 14 12M%s %s q10 -4 13 -11 q-9 0 -13 11",
				gnum(x), gnum(base-h*.35), gnum(x), gnum(base-h*.55)),
			Bud:    fmt.Sprintf("M%s %s c-5 -4 -5 -10 0 -14 c5 4 5 10 0 14z", gnum(x), gnum(top)),
			Petals: [5][2]float64{{x, top - 13}, {x + 7, top - 7}, {x - 7, top - 7}, {x + 4, top + 1}, {x - 4, top + 1}},
			HeartX: x, HeartY: top - 5, TagX: x, TagY: base + 9, Done: it.Done, Level: it.Level,
		}
		out[k] = p
	}
	return out
}
