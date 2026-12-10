package analytics

import (
	"context"
	"fmt"
	"time"
)

func validDim(d Dim) bool {
	switch d {
	case DimChannel, DimSource, DimCampaign, DimLanding, DimDevice, DimCountry:
		return true
	}
	return false
}

// TrafficDaily returns the counters per day and key (k1) of one dimension from..to
// (inclusive, UTC dates), oldest day first. Days without a row are absent.
func (r *Reader) TrafficDaily(ctx context.Context, dim Dim, from, to time.Time) ([]TrafficDay, error) {
	if !validDim(dim) {
		return nil, fmt.Errorf("traffic daily: unknown dimension %q", dim)
	}
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, fmt.Errorf("get connection: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT day, k1,
			SUM(visits)::bigint, SUM(pageviews)::bigint, SUM(engaged)::bigint, SUM(multi)::bigint, SUM(scrolled)::bigint,
			SUM(form_seen)::bigint, SUM(form_started)::bigint
		FROM hatamoto_traffic_daily
		WHERE dim = $1 AND day BETWEEN $2 AND $3
		GROUP BY day, k1 ORDER BY day, k1`, string(dim), from, to)
	if err != nil {
		return nil, fmt.Errorf("traffic daily: %w", err)
	}
	defer rows.Close()
	out := []TrafficDay{}
	for rows.Next() {
		var (
			d  time.Time
			td TrafficDay
		)
		if err := rows.Scan(&d, &td.K1, &td.Visits, &td.Pageviews, &td.Engaged, &td.Multi, &td.Scrolled, &td.FormSeen, &td.FormStarted); err != nil {
			return nil, err
		}
		td.Day = d.Format("2006-01-02")
		out = append(out, td)
	}
	return out, rows.Err()
}

// TrafficTop returns the counters of one dimension summed over from..to,
// busiest key first (visits plus pageviews); the "(other)" bucket is last.
// limit <= 0 means no limit.
func (r *Reader) TrafficTop(ctx context.Context, dim Dim, from, to time.Time, limit int) ([]TrafficTop, error) {
	if !validDim(dim) {
		return nil, fmt.Errorf("traffic top: unknown dimension %q", dim)
	}
	if limit <= 0 {
		limit = 1 << 30
	}
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, fmt.Errorf("get connection: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT k1, k2,
			SUM(visits)::bigint, SUM(pageviews)::bigint, SUM(engaged)::bigint, SUM(multi)::bigint, SUM(scrolled)::bigint,
			SUM(form_seen)::bigint, SUM(form_started)::bigint
		FROM hatamoto_traffic_daily
		WHERE dim = $1 AND day BETWEEN $2 AND $3
		GROUP BY k1, k2
		ORDER BY (k1 = $4), SUM(visits) + SUM(pageviews) DESC, k1, k2
		LIMIT $5`, string(dim), from, to, KeyOther, limit)
	if err != nil {
		return nil, fmt.Errorf("traffic top: %w", err)
	}
	defer rows.Close()
	out := []TrafficTop{}
	for rows.Next() {
		var tt TrafficTop
		if err := rows.Scan(&tt.K1, &tt.K2, &tt.Visits, &tt.Pageviews, &tt.Engaged, &tt.Multi, &tt.Scrolled, &tt.FormSeen, &tt.FormStarted); err != nil {
			return nil, err
		}
		out = append(out, tt)
	}
	return out, rows.Err()
}

// TrafficPage is one page of TrafficTop: the rows, how many keys the range has in all, and the
// largest visit count of any key but "(other)", so a later page can draw its bars on the first
// page's scale.
type TrafficPage struct {
	Rows      []TrafficTop
	Total     int
	MaxVisits int64
}

// TrafficTopPage is TrafficTop one page at a time: limit rows (clamped to 1..500) after offset, in
// the same order, with the total number of keys and the largest visit count over all of them.
func (r *Reader) TrafficTopPage(ctx context.Context, dim Dim, from, to time.Time, limit, offset int) (TrafficPage, error) {
	if !validDim(dim) {
		return TrafficPage{}, fmt.Errorf("traffic top page: unknown dimension %q", dim)
	}
	limit, offset = min(max(limit, 1), 500), max(offset, 0)
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return TrafficPage{}, fmt.Errorf("get connection: %w", err)
	}
	defer conn.Release()
	page := TrafficPage{Rows: []TrafficTop{}}
	if err := conn.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(v) FILTER (WHERE k1 <> $4), 0)::bigint FROM (
			SELECT k1, SUM(visits) AS v FROM hatamoto_traffic_daily
			WHERE dim = $1 AND day BETWEEN $2 AND $3 GROUP BY k1, k2) g`,
		string(dim), from, to, KeyOther).Scan(&page.Total, &page.MaxVisits); err != nil {
		return TrafficPage{}, fmt.Errorf("traffic top page count: %w", err)
	}
	if page.Total == 0 || offset >= page.Total {
		return page, nil
	}
	rows, err := conn.Query(ctx, `SELECT k1, k2,
			SUM(visits)::bigint, SUM(pageviews)::bigint, SUM(engaged)::bigint, SUM(multi)::bigint, SUM(scrolled)::bigint,
			SUM(form_seen)::bigint, SUM(form_started)::bigint
		FROM hatamoto_traffic_daily
		WHERE dim = $1 AND day BETWEEN $2 AND $3
		GROUP BY k1, k2
		ORDER BY (k1 = $4), SUM(visits) + SUM(pageviews) DESC, k1, k2
		LIMIT $5 OFFSET $6`, string(dim), from, to, KeyOther, limit, offset)
	if err != nil {
		return TrafficPage{}, fmt.Errorf("traffic top page: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var tt TrafficTop
		if err := rows.Scan(&tt.K1, &tt.K2, &tt.Visits, &tt.Pageviews, &tt.Engaged, &tt.Multi, &tt.Scrolled, &tt.FormSeen, &tt.FormStarted); err != nil {
			return TrafficPage{}, err
		}
		page.Rows = append(page.Rows, tt)
	}
	return page, rows.Err()
}

// TopLanding returns the landing paths (k1 of the landing dimension) summed over
// from..to (inclusive, UTC dates), most pageviews first, ties by key. The
// "(other)" bucket is dropped. limit is clamped to 1..500; only Pageviews of the
// result is filled besides K1.
func (r *Reader) TopLanding(ctx context.Context, from, to time.Time, limit int) ([]TrafficTop, error) {
	limit = min(max(limit, 1), 500)
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, fmt.Errorf("get connection: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT k1, SUM(pageviews)::bigint
		FROM hatamoto_traffic_daily
		WHERE dim = $1 AND day BETWEEN $2 AND $3 AND k1 <> $4
		GROUP BY k1
		ORDER BY SUM(pageviews) DESC, k1
		LIMIT $5`, string(DimLanding), from, to, KeyOther, limit)
	if err != nil {
		return nil, fmt.Errorf("top landing: %w", err)
	}
	defer rows.Close()
	out := []TrafficTop{}
	for rows.Next() {
		var tt TrafficTop
		if err := rows.Scan(&tt.K1, &tt.Pageviews); err != nil {
			return nil, err
		}
		out = append(out, tt)
	}
	return out, rows.Err()
}

// TrafficTotals returns the counters of from..to summed over the channel
// dimension, which every event feeds exactly once, so the totals are exact.
func (r *Reader) TrafficTotals(ctx context.Context, from, to time.Time) (Counts, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return Counts{}, fmt.Errorf("get connection: %w", err)
	}
	defer conn.Release()
	var c Counts
	err = conn.QueryRow(ctx, `SELECT COALESCE(SUM(visits), 0)::bigint, COALESCE(SUM(pageviews), 0)::bigint,
			COALESCE(SUM(engaged), 0)::bigint, COALESCE(SUM(multi), 0)::bigint, COALESCE(SUM(scrolled), 0)::bigint,
			COALESCE(SUM(form_seen), 0)::bigint, COALESCE(SUM(form_started), 0)::bigint
		FROM hatamoto_traffic_daily WHERE dim = $1 AND day BETWEEN $2 AND $3`,
		string(DimChannel), from, to).Scan(&c.Visits, &c.Pageviews, &c.Engaged, &c.Multi, &c.Scrolled, &c.FormSeen, &c.FormStarted)
	if err != nil {
		return Counts{}, fmt.Errorf("traffic totals: %w", err)
	}
	return c, nil
}
