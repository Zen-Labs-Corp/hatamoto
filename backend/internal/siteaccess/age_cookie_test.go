package siteaccess

import (
	"strings"
	"testing"
	"time"
)

func TestSignVerifyAge(t *testing.T) {
	key := []byte("k")
	now := time.Unix(1_800_000_000, 0)
	v := SignAge(key, 3, now.Add(time.Hour))
	if !strings.HasPrefix(v, "a1.") {
		t.Fatalf("prefix: %s", v)
	}
	if !VerifyAge(key, v, 3, now) {
		t.Fatal("round trip failed")
	}
	if VerifyAge(key, v, 3, now.Add(time.Hour)) {
		t.Fatal("expired accepted")
	}
	if VerifyAge(key, v, 4, now) {
		t.Fatal("other epoch accepted")
	}
	if VerifyAge([]byte("other"), v, 3, now) {
		t.Fatal("other key accepted")
	}
	i := strings.LastIndexByte(v, '.')
	for name, bad := range map[string]string{
		"tampered until": strings.Replace(v, ".1800", ".1900", 1),
		"tampered mac":   v[:i+1] + "x" + v[i+2:],
		"empty":          "", "no dots": "abc", "no mac": v[:i],
	} {
		if VerifyAge(key, bad, 3, now) {
			t.Errorf("%s accepted", name)
		}
	}
	if VerifyAge(key, Sign(key, 3, now), 3, now) {
		t.Fatal("a site access cookie passed as an age cookie")
	}
	// Even re-signed under the same key, the v1 prefix is refused.
	if Verify(key, v, 3, now) {
		t.Fatal("an age cookie passed as a site access cookie")
	}
}

func TestAgeOn(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		dob, now time.Time
		want     int
	}{
		{d(2000, 6, 15), d(2018, 6, 15), 18},
		{d(2000, 6, 15), d(2018, 6, 14), 17},
		{d(2000, 6, 15), d(2018, 6, 16), 18},
		{d(2000, 2, 29), d(2018, 2, 28), 17},
		{d(2000, 2, 29), d(2018, 3, 1), 18},
		{d(2000, 2, 29), d(2024, 2, 29), 24},
		{d(2000, 12, 31), d(2001, 1, 1), 0},
	} {
		if got := AgeOn(tc.dob, tc.now); got != tc.want {
			t.Errorf("AgeOn(%v, %v)=%d want %d", tc.dob, tc.now, got, tc.want)
		}
	}
	// The zone of now does not move the birthday.
	loc := time.FixedZone("x", 14*3600)
	if got := AgeOn(d(2000, 6, 15), time.Date(2018, 6, 15, 5, 0, 0, 0, loc)); got != 17 {
		t.Errorf("zone shifted the day: %d", got)
	}
}

func TestParseDOB(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		d, m, y string
		ok      bool
	}{
		{"15", "6", "2000", true},
		{" 1 ", "01", "1900", true},
		{"29", "2", "2000", true},
		{"29", "2", "2001", false},
		{"30", "2", "2000", false},
		{"31", "4", "2000", false},
		{"0", "1", "2000", false},
		{"1", "13", "2000", false},
		{"1", "1", "1899", false},
		{"10", "3", "2026", true},
		{"11", "3", "2026", false},
		{"1", "1", "2027", false},
		{"x", "1", "2000", false},
		{"", "", "", false},
	} {
		dob, ok := ParseDOB(tc.d, tc.m, tc.y, now)
		if ok != tc.ok {
			t.Errorf("ParseDOB(%q,%q,%q) ok=%v", tc.d, tc.m, tc.y, ok)
		}
		if ok && (dob.Location() != time.UTC || dob.Hour() != 0) {
			t.Errorf("not a UTC date: %v", dob)
		}
	}
}
