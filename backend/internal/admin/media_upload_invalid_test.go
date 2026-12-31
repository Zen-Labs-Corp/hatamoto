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
	if got := uploadErrorText(adminEnglish(), "a.jpg", err, 10); !strings.Contains(got, "not a valid image") {
		t.Errorf("text = %q", got)
	}
}

// The folder refusal text is a copy of the service's sentence: a wording
// change in internal/media must fail here instead of drifting.
func TestMediaFolderInvalidMatchesService(t *testing.T) {
	if got := adminEnglish().T(msgMediaFolderInvalid); got != media.ErrInvalidFolder.Error() {
		t.Errorf("admin text %q != service text %q", got, media.ErrInvalidFolder.Error())
	}
}
