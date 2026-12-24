package siteaccess

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits of the site access page, shared by the admin form and the REST API.
const (
	MinPassword = 8
	MaxPassword = 128
	MaxHeading  = 120
	MaxMessage  = 1000
)

// Change is a save of the site access settings; a nil field keeps the stored value.
type Change struct {
	Mode       *Mode
	RetryAfter *int
	Heading    *string
	Message    *string
	Password   *string // plain; "" or nil keeps the current password
}

// FieldError names a field (mode, retry_after, heading, message, password) and what is wrong.
type FieldError struct{ Field, Message string }

// Apply validates c over stored. next keeps the stored hash and epoch; password is the
// new plain password ("" = keep) for the caller to hash. On errors next carries the
// submitted values (an invalid mode keeps the stored one), as the admin page shows them again.
func Apply(stored Settings, c Change) (next Settings, password string, errs []FieldError) {
	next = stored
	fail := func(field, msg string) { errs = append(errs, FieldError{Field: field, Message: msg}) }

	if c.Mode != nil {
		if c.Mode.Valid() {
			next.Mode = *c.Mode
		} else {
			fail("mode", "Choose one of the four modes.")
		}
	}
	if c.RetryAfter != nil {
		if ValidRetry(*c.RetryAfter) {
			next.RetryAfter = *c.RetryAfter
		} else {
			fail("retry_after", "Choose one of the listed times.")
		}
	}
	if c.Heading != nil {
		next.Heading = strings.TrimSpace(*c.Heading)
		if utf8.RuneCountInString(next.Heading) > MaxHeading {
			fail("heading", "Use "+strconv.Itoa(MaxHeading)+" characters or fewer.")
		}
	}
	if c.Message != nil {
		next.Message = strings.TrimSpace(*c.Message)
		if utf8.RuneCountInString(next.Message) > MaxMessage {
			fail("message", "Use "+strconv.Itoa(MaxMessage)+" characters or fewer.")
		}
	}
	if c.Password != nil {
		password = *c.Password
	}
	switch n := utf8.RuneCountInString(password); {
	case n == 0 && next.Mode == ModePassword && stored.PasswordHash == "":
		fail("password", "Set a password to use password mode.")
	case n > 0 && (n < MinPassword || n > MaxPassword):
		fail("password", "Use "+strconv.Itoa(MinPassword)+" to "+strconv.Itoa(MaxPassword)+" characters.")
	}
	return next, password, errs
}
