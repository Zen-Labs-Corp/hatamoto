package siteaccess

import (
	"reflect"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestApply(t *testing.T) {
	stored := Settings{Mode: ModeOpen, RetryAfter: 900, PasswordHash: "hash", Heading: "h", Message: "m", Epoch: 4}
	noHash := Settings{Mode: ModeOpen, RetryAfter: 900}
	tests := []struct {
		name     string
		stored   Settings
		c        Change
		wantErrs []FieldError
		wantPW   string
		check    func(t *testing.T, next Settings)
	}{
		{name: "nil fields keep stored", stored: Settings{PasswordHash: "x"}, c: Change{}, check: func(t *testing.T, n Settings) {
			if n.RetryAfter != 0 || n.Mode != "" {
				t.Fatalf("stored changed: %+v", n)
			}
		}},
		{name: "bad mode keeps stored", stored: stored, c: Change{Mode: ptr(Mode("public"))},
			wantErrs: []FieldError{{"mode", "Choose one of the four modes."}}, check: func(t *testing.T, n Settings) {
				if n.Mode != ModeOpen {
					t.Fatalf("mode = %q", n.Mode)
				}
			}},
		{name: "bad retry", stored: stored, c: Change{RetryAfter: ptr(5)},
			wantErrs: []FieldError{{"retry_after", "Choose one of the listed times."}}},
		{name: "heading too long", stored: stored, c: Change{Heading: ptr(strings.Repeat("é", 121))},
			wantErrs: []FieldError{{"heading", "Use 120 characters or fewer."}}},
		{name: "heading at limit", stored: stored, c: Change{Heading: ptr(strings.Repeat("é", 120))}},
		{name: "message too long", stored: stored, c: Change{Message: ptr(strings.Repeat("a", 1001))},
			wantErrs: []FieldError{{"message", "Use 1000 characters or fewer."}}},
		{name: "password mode without password", stored: noHash, c: Change{Mode: ptr(ModePassword)},
			wantErrs: []FieldError{{"password", "Set a password to use password mode."}}},
		{name: "password mode with stored hash", stored: stored, c: Change{Mode: ptr(ModePassword)}},
		{name: "password too short", stored: stored, c: Change{Password: ptr("1234567")}, wantPW: "1234567",
			wantErrs: []FieldError{{"password", "Use 8 to 128 characters."}}},
		{name: "password too long", stored: stored, c: Change{Password: ptr(strings.Repeat("a", 129))}, wantPW: strings.Repeat("a", 129),
			wantErrs: []FieldError{{"password", "Use 8 to 128 characters."}}},
		{name: "password ok, not trimmed", stored: stored, c: Change{Password: ptr(" correct horse ")}, wantPW: " correct horse "},
		{name: "trim", stored: stored, c: Change{Heading: ptr("  Soon  "), Message: ptr("\n hi \n")}, check: func(t *testing.T, n Settings) {
			if n.Heading != "Soon" || n.Message != "hi" {
				t.Fatalf("not trimmed: %q %q", n.Heading, n.Message)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next, pw, errs := Apply(tc.stored, tc.c)
			if !reflect.DeepEqual(errs, tc.wantErrs) {
				t.Fatalf("errs = %v, want %v", errs, tc.wantErrs)
			}
			if pw != tc.wantPW {
				t.Fatalf("password = %q, want %q", pw, tc.wantPW)
			}
			if next.PasswordHash != tc.stored.PasswordHash || next.Epoch != tc.stored.Epoch {
				t.Fatalf("hash/epoch changed: %+v", next)
			}
			if tc.check != nil {
				tc.check(t, next)
			}
		})
	}
}
