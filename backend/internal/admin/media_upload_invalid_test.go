package admin

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
)

func TestInvalidImageIsAnExpectedUploadError(t *testing.T) {
	err := fmt.Errorf("%w: truncated", media.ErrInvalidFile)
	if !expectedUploadError(err) {
		t.Error("ErrInvalidFile must not be logged as a failure")
	}
	if got := uploadErrorText("a.jpg", err, 10); !strings.Contains(got, "not a valid image") {
		t.Errorf("text = %q", got)
	}
}
