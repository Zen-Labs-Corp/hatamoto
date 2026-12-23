package wpimport

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
)

func TestTooLargeErrorText(t *testing.T) {
	e := &TooLargeError{Name: "brochure.pdf", SizeBytes: 64 << 20, LimitMB: 50}
	if got, want := e.Error(), "brochure.pdf: 64 MB is over the 50 MB limit (Settings > Media)."; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if !errors.Is(e, media.ErrFileTooLarge) {
		t.Error("does not match media.ErrFileTooLarge")
	}
	u := &TooLargeError{Name: "a.mp4", LimitMB: 300}
	if got := u.Error(); got != "a.mp4 is over the 300 MB limit (Settings > Media)." || strings.Contains(got, "byte") {
		t.Errorf("unknown size: %q", got)
	}
}
