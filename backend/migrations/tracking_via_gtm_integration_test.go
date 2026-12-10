//go:build integration

package migrations_test

import (
	"context"
	"testing"
)

const trackingViaGTMVersion = 202612101200

func TestTrackingViaGTM(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, trackingViaGTMVersion-1); err != nil {
		t.Fatal(err)
	}

	cases := []struct{ name, seed, want string }{
		{
			"gtm on, ga4 missing, gads off keeps id and aux",
			`{"exclude_signed_in":true,"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"gads":{"enabled":false,"id":"AW-123456789","aux":"abcd"}}}`,
			`{"exclude_signed_in":true,"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"ga4":{"enabled":true,"id":"","via_gtm":true},"gads":{"enabled":true,"id":"AW-123456789","aux":"abcd","via_gtm":true}}}`,
		},
		{
			"row already on directly is left alone",
			`{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"ga4":{"enabled":true,"id":"G-ABC123XYZ9"}}}`,
			`{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"ga4":{"enabled":true,"id":"G-ABC123XYZ9"},"gads":{"enabled":true,"id":"","via_gtm":true}}}`,
		},
		{
			"both already on is unchanged",
			`{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"ga4":{"enabled":true,"id":"G-ABC123XYZ9"},"gads":{"enabled":true,"id":"AW-123456789"}}}`,
			`{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"ga4":{"enabled":true,"id":"G-ABC123XYZ9"},"gads":{"enabled":true,"id":"AW-123456789"}}}`,
		},
		{
			"gtm off is unchanged",
			`{"vendors":{"gtm":{"enabled":false,"id":"GTM-ABC123"}}}`,
			`{"vendors":{"gtm":{"enabled":false,"id":"GTM-ABC123"}}}`,
		},
		{
			"gtm on without an id is unchanged",
			`{"vendors":{"gtm":{"enabled":true,"id":""}}}`,
			`{"vendors":{"gtm":{"enabled":true,"id":""}}}`,
		},
		{
			"no gtm entry is unchanged",
			`{"vendors":{"ga4":{"enabled":false,"id":"G-ABC123XYZ9"}}}`,
			`{"vendors":{"ga4":{"enabled":false,"id":"G-ABC123XYZ9"}}}`,
		},
		{
			"pack keys are untouched",
			`{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"acme-pack.acme":{"enabled":false,"id":"123456"}}}`,
			`{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"acme-pack.acme":{"enabled":false,"id":"123456"},"ga4":{"enabled":true,"id":"","via_gtm":true},"gads":{"enabled":true,"id":"","via_gtm":true}}}`,
		},
	}

	// One scratch database and one row: each case moves down, seeds, moves up.
	for _, c := range cases {
		if _, err := p.DownTo(ctx, trackingViaGTMVersion-1); err != nil {
			t.Fatalf("%s: down: %v", c.name, err)
		}
		execAll(t, db,
			`DELETE FROM hatamoto_tracking_settings`,
			`INSERT INTO hatamoto_tracking_settings (id, settings) VALUES (true, '`+c.seed+`')`)
		if _, err := p.UpTo(ctx, trackingViaGTMVersion); err != nil {
			t.Fatalf("%s: up: %v", c.name, err)
		}
		jsonIs(t, db, `SELECT settings FROM hatamoto_tracking_settings`, c.want)

		// Down and up again yields the same document.
		if _, err := p.DownTo(ctx, trackingViaGTMVersion-1); err != nil {
			t.Fatalf("%s: down again: %v", c.name, err)
		}
		if _, err := p.UpTo(ctx, trackingViaGTMVersion); err != nil {
			t.Fatalf("%s: up again: %v", c.name, err)
		}
		jsonIs(t, db, `SELECT settings FROM hatamoto_tracking_settings`, c.want)
	}
}

func TestTrackingViaGTMNoRow(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, trackingViaGTMVersion); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM hatamoto_tracking_settings`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("rows = %d, want 0", n)
	}
}
