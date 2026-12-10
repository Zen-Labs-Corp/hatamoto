//go:build integration

package analytics

import (
	"context"
	"testing"
	"time"
)

func TestTrafficReader(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	rows := []TrafficRow{
		{Day: day(1), Dim: DimChannel, K1: ChannelEmail, Counts: Counts{Visits: 3, Pageviews: 5, Engaged: 1, Multi: 1}},
		{Day: day(2), Dim: DimChannel, K1: ChannelEmail, Counts: Counts{Visits: 1, Pageviews: 1, Scrolled: 1, FormSeen: 4, FormStarted: 2}},
		{Day: day(2), Dim: DimChannel, K1: ChannelDirect, Counts: Counts{Visits: 2, Pageviews: 2}},
		{Day: day(9), Dim: DimChannel, K1: ChannelDirect, Counts: Counts{Visits: 50, Pageviews: 50}}, // outside the range
		{Day: day(1), Dim: DimSource, K1: "news", K2: ChannelEmail, Counts: Counts{Visits: 3, Pageviews: 5}},
		{Day: day(2), Dim: DimSource, K1: "news", K2: ChannelEmail, Counts: Counts{Visits: 1, Pageviews: 1}},
		{Day: day(2), Dim: DimSource, K1: KeyOther, Counts: Counts{Visits: 99, Pageviews: 99}},
		{Day: day(2), Dim: DimSource, K1: "(none)", K2: ChannelDirect, Counts: Counts{Visits: 2, Pageviews: 2}},
	}
	if err := NewPostgresTrafficRepository(db).AddTraffic(ctx, rows); err != nil {
		t.Fatal(err)
	}
	// Upserting again adds to the same rows.
	if err := NewPostgresTrafficRepository(db).AddTraffic(ctx, rows[:1]); err != nil {
		t.Fatal(err)
	}
	rd := NewReader(db)
	from, to := day(1), day(3)

	tot, err := rd.TrafficTotals(ctx, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Counts{Visits: 9, Pageviews: 13, Engaged: 2, Multi: 2, Scrolled: 1, FormSeen: 4, FormStarted: 2}); tot != want {
		t.Errorf("totals = %+v, want %+v", tot, want)
	}
	if empty, err := rd.TrafficTotals(ctx, day(20), day(21)); err != nil || empty != (Counts{}) {
		t.Errorf("empty totals = %+v, %v", empty, err)
	}

	daily, err := rd.TrafficDaily(ctx, DimChannel, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(daily) != 3 || daily[0].Day != "2026-10-01" || daily[0].K1 != ChannelEmail || daily[0].Visits != 6 {
		t.Errorf("daily = %+v", daily)
	}

	top, err := rd.TrafficTop(ctx, DimSource, from, to, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 3 || top[0].K1 != "news" || top[0].K2 != ChannelEmail || top[0].Visits != 4 || top[1].K1 != "(none)" || top[2].K1 != KeyOther {
		t.Errorf("top = %+v ((other) must be last)", top)
	}
	if limited, _ := rd.TrafficTop(ctx, DimSource, from, to, 1); len(limited) != 1 || limited[0].K1 != "news" {
		t.Errorf("limited = %+v", limited)
	}
	if _, err := rd.TrafficTop(ctx, Dim("bogus"), from, to, 1); err == nil {
		t.Error("unknown dim accepted")
	}

	// Pages keep TrafficTop's order; the total counts every key and the max leaves (other) out.
	p1, err := rd.TrafficTopPage(ctx, DimSource, from, to, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p1.Total != 3 || p1.MaxVisits != 4 || len(p1.Rows) != 2 || p1.Rows[0].K1 != "news" || p1.Rows[1].K1 != "(none)" {
		t.Errorf("page 1 = %+v", p1)
	}
	p2, err := rd.TrafficTopPage(ctx, DimSource, from, to, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Total != 3 || len(p2.Rows) != 1 || p2.Rows[0].K1 != KeyOther || p2.Rows[0].Visits != 99 {
		t.Errorf("page 2 = %+v", p2)
	}
	if past, err := rd.TrafficTopPage(ctx, DimSource, from, to, 2, 10); err != nil || past.Total != 3 || len(past.Rows) != 0 {
		t.Errorf("past the end = %+v, %v", past, err)
	}
	if none, err := rd.TrafficTopPage(ctx, DimSource, day(20), day(21), 2, 0); err != nil || none.Total != 0 || none.Rows == nil {
		t.Errorf("empty range = %+v, %v", none, err)
	}
	if _, err := rd.TrafficTopPage(ctx, Dim("bogus"), from, to, 1, 0); err == nil {
		t.Error("unknown dim accepted by the page reader")
	}
}

func TestTopLanding(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	rows := []TrafficRow{
		{Day: day(1), Dim: DimLanding, K1: "/post/a", Counts: Counts{Visits: 9, Pageviews: 2}},
		{Day: day(3), Dim: DimLanding, K1: "/post/a", Counts: Counts{Visits: 9, Pageviews: 2}},
		{Day: day(2), Dim: DimLanding, K1: "/post/b", Counts: Counts{Visits: 1, Pageviews: 5}},
		{Day: day(2), Dim: DimLanding, K1: "/post/c", Counts: Counts{Visits: 1, Pageviews: 5}},
		{Day: day(2), Dim: DimLanding, K1: KeyOther, Counts: Counts{Visits: 99, Pageviews: 99}},
		{Day: day(4), Dim: DimLanding, K1: "/post/out", Counts: Counts{Visits: 99, Pageviews: 99}}, // after the window
		{Day: day(2), Dim: DimSource, K1: "/post/x", Counts: Counts{Visits: 99, Pageviews: 99}},    // other dimension
	}
	if err := NewPostgresTrafficRepository(db).AddTraffic(ctx, rows); err != nil {
		t.Fatal(err)
	}
	rd := NewReader(db)
	top, err := rd.TopLanding(ctx, day(1), day(3), 10)
	if err != nil {
		t.Fatal(err)
	}
	// a: 4 pageviews over two edge days but 18 visits; b and c: 5 pageviews, tie by key.
	var got []string
	for _, tt := range top {
		got = append(got, tt.K1)
	}
	if want := []string{"/post/b", "/post/c", "/post/a"}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("top = %v, want %v ((other), later days and other dimensions dropped; pageviews not visits)", got, want)
	}
	if top[2].Pageviews != 4 {
		t.Errorf("a pageviews = %d, want 4 (both window edges inclusive)", top[2].Pageviews)
	}
	if one, _ := rd.TopLanding(ctx, day(1), day(3), 1); len(one) != 1 || one[0].K1 != "/post/b" {
		t.Errorf("limit 1 = %+v", one)
	}
	if clamped, err := rd.TopLanding(ctx, day(1), day(3), 0); err != nil || len(clamped) != 1 {
		t.Errorf("limit 0 clamps to 1: %+v, %v", clamped, err)
	}
}
