package admin

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/redirect"
)

func gardenKeys(items []gardenItem) []string {
	var k []string
	for _, it := range items {
		k = append(k, it.Key)
	}
	return k
}

func TestGardenHealthItemsClearThemselves(t *testing.T) {
	failed := &fakeBackups{state: BackupsState{FreeBytes: 50 << 30, Rows: []BackupInfo{{State: BackupFailed, Created: time.Now().Add(-time.Hour)}}}}
	g := newRig(t, func(d *Deps) { d.Backups = failed })
	items := healthItems(g.a.runHealthChecks(context.Background()))
	if len(items) != 1 {
		t.Fatalf("failed backup: %v", gardenKeys(items))
	}
	it := items[0]
	if it.Key != "health:Data/Last backup" || it.Level != gardenUrgent || !it.Auto || it.Href == "" {
		t.Errorf("item: %+v", it)
	}

	fresh := &fakeBackups{state: BackupsState{FreeBytes: 50 << 30, Rows: []BackupInfo{{State: BackupOK, Created: time.Now().Add(-time.Hour)}}}}
	g = newRig(t, func(d *Deps) { d.Backups = fresh })
	if items := healthItems(g.a.runHealthChecks(context.Background())); len(items) != 0 {
		t.Errorf("fresh backup still an item: %v", gardenKeys(items))
	}

	warn := healthItems([]*healthCheck{{Group: healthSite, Label: "Plugins", Value: "1 active, 1 in error", Level: healthWarn}})
	if len(warn) != 1 || warn[0].Level != gardenWeek {
		t.Errorf("warn: %+v", warn)
	}
}

func TestGardenUpdateItem(t *testing.T) {
	ok := &healthCheck{Group: healthSite, Label: "Update check", Value: "Updates are off", Level: healthOK}
	for _, d := range []string{updOff, updMajor, updNotify} {
		it := updateItem(ok, d)
		if it == nil || it.Key != "health:Site/Update check" || it.Level != gardenWeek || !it.Auto {
			t.Errorf("%s: %+v", d, it)
		}
	}
	for _, d := range []string{updScheduled, updNoCheck, updApplying} {
		if it := updateItem(ok, d); it != nil {
			t.Errorf("%s: %+v", d, it)
		}
	}
	if it := updateItem(&healthCheck{Group: healthSite, Label: "Update check", Level: healthWarn}, updOff); it != nil {
		t.Errorf("a non-ok check is already a health item: %+v", it)
	}
}

func TestGardenDraftThreshold(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	draft := func(age time.Duration) []*entity.Entity {
		return []*entity.Entity{{ID: uuid.New(), UpdatedAt: now.Add(-age)}}
	}
	day := 24 * time.Hour
	for _, tc := range []struct {
		name string
		age  time.Duration
		item bool
	}{
		{"13 days", 13 * day, false},
		{"13 days 23h", 14*day - time.Hour, false},
		{"exactly 14 days", 14 * day, true},
		{"14 days 1s", 14*day + time.Second, true},
		{"30 days", 30 * day, true},
	} {
		it := draftItem(now, draft(tc.age), 1, "/admin/entities?status=draft")
		if (it != nil) != tc.item {
			t.Errorf("%s: item = %+v", tc.name, it)
		}
	}
	two := []*entity.Entity{{ID: uuid.New(), UpdatedAt: now.Add(-20 * day)}, {ID: uuid.New(), UpdatedAt: now.Add(-2 * day)}}
	it := draftItem(now, two, 2, "x")
	if it == nil || it.Key != "content:drafts" || it.Title != "1 draft has not been touched for 14 days" {
		t.Errorf("mixed: %+v", it)
	}
}

// Past the 50 drafts one read lists, a draft that goes stale changes only the
// total; it must still reopen a tick.
func TestGardenDraftsFingerprintHasTheTotal(t *testing.T) {
	now := time.Now()
	list := []*entity.Entity{{ID: uuid.New(), UpdatedAt: now.Add(-20 * 24 * time.Hour)}}
	if a, b := draftItem(now, list, 60, "x"), draftItem(now, list, 61, "x"); a.Fingerprint == b.Fingerprint {
		t.Error("another stale draft beyond the read kept the fingerprint")
	}
}

func TestGardenMissingThreshold(t *testing.T) {
	entry := func(p string, hits int) *redirect.NotFoundEntry {
		return &redirect.NotFoundEntry{Path: p, HitCount: hits, LastSeenAt: time.Now()}
	}
	if it := missingItem([]*redirect.NotFoundEntry{entry("/a", 99)}, false, "x"); it != nil {
		t.Errorf("99 hits: %+v", it)
	}
	it := missingItem([]*redirect.NotFoundEntry{entry("/a", 100), entry("/b", 99)}, false, "x")
	if it == nil || it.Key != "missing:pages" || it.Title != "1 missing page has no redirect" {
		t.Fatalf("100 hits: %+v", it)
	}
	capped := missingItem([]*redirect.NotFoundEntry{entry("/a", 500), entry("/b", 100)}, true, "x")
	if capped == nil || capped.Title != "2+ missing pages have no redirect" {
		t.Errorf("capped: %+v", capped)
	}
	other := missingItem([]*redirect.NotFoundEntry{entry("/c", 100)}, false, "x")
	if other.Fingerprint == it.Fingerprint {
		t.Error("a different set of pages must change the fingerprint")
	}
}

func TestGardenSubmissionAndCommentItems(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	sub := func(status string, at time.Time) *form.FormSubmission {
		return &form.FormSubmission{ID: uuid.New(), Status: status, CreatedAt: at}
	}
	if it := submissionItem([]*form.FormSubmission{sub(form.SubmissionStatusRead, t0)}, false, "x"); it != nil {
		t.Errorf("read only: %+v", it)
	}
	three := []*form.FormSubmission{sub("new", t0), sub("new", t0.Add(time.Hour)), sub("new", t0.Add(2*time.Hour)), sub("read", t0)}
	a := submissionItem(three, false, "x")
	if a == nil || a.Title != "3 new form submissions" || a.Key != "forms:new" || !a.At.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("three: %+v", a)
	}
	b := submissionItem(append(three, sub("new", t0.Add(3*time.Hour))), false, "x")
	if a.Fingerprint == b.Fingerprint {
		t.Error("a 4th submission must change the fingerprint")
	}
	if p := submissionItem(three, true, "x"); p.Title != "3+ new form submissions" {
		t.Errorf("partial: %q", p.Title)
	}
	if commentItem(0, nil, "x") != nil {
		t.Error("no pending comments is no item")
	}
	c1 := commentItem(2, &CommentRow{ID: "a", CreatedAt: t0}, "x")
	c2 := commentItem(2, &CommentRow{ID: "b", CreatedAt: t0}, "x")
	if c1.Key != "comments:pending" || c1.Fingerprint == c2.Fingerprint {
		t.Errorf("comments: %+v %+v", c1, c2)
	}
}

func TestGardenLaunchItems(t *testing.T) {
	items := []launchItem{
		{Title: "Site name and logo", State: launchDone},
		{Title: "Email is set up!", State: launchWarn, Href: "/admin/settings/email", Detail: "Not set up."},
		{Title: "A form", State: launchTodo, Href: "/admin/forms"},
		{Title: "Shared with health", State: launchTodo, Href: "/admin/settings/backups"},
	}
	got := launchGardenItems(items, map[string]bool{"/admin/settings/backups": true})
	if len(got) != 2 {
		t.Fatalf("got %v", gardenKeys(got))
	}
	if got[0].Key != "launch:email-is-set-up" || got[0].Level != gardenWeek || got[0].Fingerprint != launchWarn || got[0].Auto {
		t.Errorf("warn: %+v", got[0])
	}
	if got[1].Key != "launch:a-form" || got[1].Level != gardenMinute {
		t.Errorf("todo: %+v", got[1])
	}
}

func TestGardenApplyMarks(t *testing.T) {
	loc := time.FixedZone("site", 10*3600)
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, loc) // site day 12th
	tick := gardenItem{Key: "forms:new", Fingerprint: "f1"}
	snz := gardenItem{Key: "health:Site/Update check", Fingerprint: "ok|Updates are off", Auto: true}
	urgent := gardenItem{Key: "launch:x", Fingerprint: "f1", Level: gardenUrgent}
	for _, tc := range []struct {
		name  string
		item  gardenItem
		mark  gardenMark
		shown bool
		done  bool
	}{
		{"done today", tick, gardenMark{Fingerprint: "f1", State: gardenStateDone, At: now.Add(-time.Hour)}, true, true},
		{"done 23:30 site time yesterday", tick, gardenMark{Fingerprint: "f1", State: gardenStateDone, At: time.Date(2026, 12, 11, 23, 30, 0, 0, loc)}, false, false},
		{"done 00:10 site time today (still 11th in UTC)", tick, gardenMark{Fingerprint: "f1", State: gardenStateDone, At: time.Date(2026, 12, 12, 0, 10, 0, 0, loc)}, true, true},
		{"done, fingerprint changed", tick, gardenMark{Fingerprint: "old", State: gardenStateDone, At: now}, true, false},
		{"snoozed, same fingerprint", snz, gardenMark{Fingerprint: "ok|Updates are off", State: gardenStateSnoozed, At: now.Add(-72 * time.Hour)}, false, false},
		{"snoozed, value changed", snz, gardenMark{Fingerprint: "ok|Update available", State: gardenStateSnoozed, At: now}, true, false},
		{"done on an auto item is ignored", snz, gardenMark{Fingerprint: "ok|Updates are off", State: gardenStateDone, At: now}, true, false},
		{"dismissed, same fingerprint", tick, gardenMark{Fingerprint: "f1", State: gardenStateDismissed, At: now, Until: now.Add(time.Hour)}, false, false},
		{"dismissed, changed fingerprint, auto", snz, gardenMark{Fingerprint: "other", State: gardenStateDismissed, At: now, Until: now.Add(time.Hour)}, false, false},
		{"dismissed, changed fingerprint, tick", tick, gardenMark{Fingerprint: "other", State: gardenStateDismissed, At: now, Until: now.Add(time.Hour)}, false, false},
		{"dismissed, changed fingerprint, urgent", urgent, gardenMark{Fingerprint: "other", State: gardenStateDismissed, At: now, Until: now.Add(time.Hour)}, false, false},
		{"dismissed, expires now", tick, gardenMark{Fingerprint: "f1", State: gardenStateDismissed, At: now, Until: now}, true, false},
		{"dismissed, one second left", tick, gardenMark{Fingerprint: "f1", State: gardenStateDismissed, At: now, Until: now.Add(time.Second)}, false, false},
		{"dismissed, zero until counts as expired", tick, gardenMark{Fingerprint: "f1", State: gardenStateDismissed, At: now}, true, false},
		{"off, changed fingerprint", tick, gardenMark{Fingerprint: "other", State: gardenStateOff, At: now}, false, false},
		{"off on an auto item", snz, gardenMark{Fingerprint: "ok|Updates are off", State: gardenStateOff, At: now}, false, false},
		{"until is ignored on a snoozed mark", snz, gardenMark{Fingerprint: "other", State: gardenStateSnoozed, At: now, Until: now.Add(time.Hour)}, true, false},
	} {
		got := applyMarks([]gardenItem{tc.item}, map[string]gardenMark{tc.item.Key: tc.mark}, now, loc)
		if (len(got) == 1) != tc.shown {
			t.Errorf("%s: shown = %v", tc.name, len(got) == 1)
			continue
		}
		if tc.shown && got[0].Done != tc.done {
			t.Errorf("%s: Done = %v", tc.name, got[0].Done)
		}
	}
	if got := applyMarks([]gardenItem{tick}, nil, now, nil); len(got) != 1 || got[0].Done {
		t.Errorf("no marks: %+v", got)
	}
}

func TestGardenCountHidden(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	items := []gardenItem{{Key: "a"}, {Key: "b"}, {Key: "c"}, {Key: "d"}, {Key: "e"}, {Key: "f"}}
	marks := map[string]gardenMark{
		"a":    {State: gardenStateDismissed, Until: now.Add(time.Hour)},
		"b":    {State: gardenStateOff},
		"c":    {State: gardenStateSnoozed},
		"d":    {State: gardenStateDismissed, Until: now.Add(-time.Hour)},
		"e":    {State: gardenStateDone, At: now},
		"gone": {State: gardenStateOff},
	}
	if got := countHidden(items, marks, now); got != 2 {
		t.Errorf("countHidden = %d, want 2", got)
	}
	if got := countHidden(items, nil, now); got != 0 {
		t.Errorf("no marks: %d", got)
	}
}

func TestGardenSortOrder(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	items := []gardenItem{
		{Key: "m-old", Level: gardenMinute, At: t0},
		{Key: "w-new", Level: gardenWeek, At: t0.Add(2 * time.Hour)},
		{Key: "u", Level: gardenUrgent},
		{Key: "m-new", Level: gardenMinute, At: t0.Add(time.Hour)},
		{Key: "w-old", Level: gardenWeek, At: t0},
	}
	sortGarden(items)
	want := []string{"u", "w-new", "w-old", "m-new", "m-old"}
	got := gardenKeys(items)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

// Every check the page can show is classified, so a new check cannot silently
// be a snooze that breaks on every load: either its value moves constantly
// (volatileHealth: the fingerprint is the level) or its value is a fixed text
// or a count whose change is worth a second look.
func TestGardenVolatileCoversNumericChecks(t *testing.T) {
	fixedOrMeaningful := map[string]bool{
		"Media storage": true, "Webhooks": true, "Spam filter": true, "Verified fetches": true,
		"robots.txt": true, "Plugins": true, "Published URLs": true, "Update check": true,
	}
	src, err := os.ReadFile("dashboard_health.go")
	if err != nil {
		t.Fatal(err)
	}
	labels := regexp.MustCompile(`Label: "([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(labels) < 12 {
		t.Fatalf("found %d check labels, expected the 12 checks", len(labels))
	}
	for _, m := range labels {
		if !volatileHealth[m[1]] && !fixedOrMeaningful[m[1]] {
			t.Errorf("check %q is neither in volatileHealth nor classified as fixed text", m[1])
		}
	}
	for l := range volatileHealth {
		if fixedOrMeaningful[l] {
			t.Errorf("%q is in both lists", l)
		}
	}
	free := func(v string) *healthCheck { return &healthCheck{Label: "Free disk", Value: v, Level: healthWarn} }
	if healthFingerprint(free("6 GB free")) != healthFingerprint(free("5 GB free")) {
		t.Error("a volatile value must not change the fingerprint")
	}
	rob := func(v string) *healthCheck { return &healthCheck{Label: "robots.txt", Value: v, Level: healthWarn} }
	if healthFingerprint(rob("3 agents ignore it")) == healthFingerprint(rob("4 agents ignore it")) {
		t.Error("a count must change the fingerprint")
	}
	// The marks table caps a fingerprint at 200 characters: a long value must still fit.
	if fp := healthFingerprint(rob(strings.Repeat("x", 500))); len(fp) > 200 || fp == "" {
		t.Errorf("a long value gives a fingerprint of %d characters", len(fp))
	}
}

func TestGardenLayoutPlants(t *testing.T) {
	if layoutPlants(nil) != nil {
		t.Error("no items, no plants")
	}
	p := layoutPlants([]gardenItem{{Level: gardenUrgent}, {Level: gardenMinute, Done: true}})
	if len(p) != 2 || !p[1].Done || p[0].Level != gardenUrgent {
		t.Fatalf("plants: %+v", p)
	}
	if p[0].HeartX >= p[1].HeartX || p[0].TagY != 127 {
		t.Errorf("geometry: %+v", p)
	}
	if p[0].Stem != "M150.00 118.00 q4.00 -20.00 0 -40.00" {
		t.Errorf("stem: %q", p[0].Stem)
	}
}
