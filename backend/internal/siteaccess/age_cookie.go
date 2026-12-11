package siteaccess

import (
	"crypto/hmac"
	"strconv"
	"strings"
	"time"
)

// SignAge returns the age cookie value, valid until the given time:
// a1.<until unix>.<epoch>.<hmac>. It holds no answer and no visitor data.
func SignAge(key []byte, epoch int, until time.Time) string {
	payload := "a1." + strconv.FormatInt(until.Unix(), 10) + "." + strconv.Itoa(epoch)
	return payload + "." + mac(key, payload)
}

// VerifyAge reports whether val is an untampered, unexpired age cookie of epoch.
func VerifyAge(key []byte, val string, epoch int, now time.Time) bool {
	i := strings.LastIndexByte(val, '.')
	if i < 0 {
		return false
	}
	payload, sig := val[:i], val[i+1:]
	if !hmac.Equal([]byte(sig), []byte(mac(key, payload))) {
		return false
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 3 || parts[0] != "a1" {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() >= exp {
		return false
	}
	e, err := strconv.Atoi(parts[2])
	return err == nil && e == epoch
}

// ParseDOB reads a date of birth from form fields. It refuses years before
// 1900, dates that do not exist (30 February) and dates after today (UTC).
func ParseDOB(day, month, year string, now time.Time) (time.Time, bool) {
	d, err1 := strconv.Atoi(strings.TrimSpace(day))
	m, err2 := strconv.Atoi(strings.TrimSpace(month))
	y, err3 := strconv.Atoi(strings.TrimSpace(year))
	now = now.UTC()
	if err1 != nil || err2 != nil || err3 != nil || y < 1900 || y > now.Year() {
		return time.Time{}, false
	}
	dob := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if dob.Year() != y || int(dob.Month()) != m || dob.Day() != d {
		return time.Time{}, false
	}
	if dob.After(now) {
		return time.Time{}, false
	}
	return dob, true
}

// AgeOn is the whole years between dob and now in UTC; the birthday counts on
// the day itself. A leap-day birthday counts on 1 March in other years.
func AgeOn(dob, now time.Time) int {
	dob, now = dob.UTC(), now.UTC()
	years := now.Year() - dob.Year()
	if now.Month() < dob.Month() || (now.Month() == dob.Month() && now.Day() < dob.Day()) {
		years--
	}
	return years
}
