package siteconfig

import (
	"errors"
	"testing"
)

func TestValidHistoryRetention(t *testing.T) {
	ptr := func(n int) *int { return &n }
	for name, tc := range map[string]struct {
		years *int
		bad   bool
	}{
		"unset":    {nil, false},
		"zero":     {ptr(0), true},
		"negative": {ptr(-1), true},
		"min":      {ptr(1), false},
		"max":      {ptr(100), false},
		"over":     {ptr(101), true},
	} {
		t.Run(name, func(t *testing.T) {
			err := validHistoryRetention(tc.years)
			if tc.bad != errors.Is(err, ErrInvalidHistoryRetention) || (!tc.bad && err != nil) {
				t.Fatalf("validHistoryRetention = %v, want invalid=%v", err, tc.bad)
			}
		})
	}
}
