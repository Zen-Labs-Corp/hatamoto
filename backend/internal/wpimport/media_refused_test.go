package wpimport

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
)

// A file the media library refuses is named in plain words in the report,
// with what became of its links, not as "invalid mime type".
func TestRefusedFileErrorIsPlain(t *testing.T) {
	cases := []struct{ name, want string }{
		{"old-booking-form.doc", "old-booking-form.doc: the media library does not take .doc files, so the file was not copied and links to it are now plain text. Save it as a PDF"},
		{"brochure.pdf", "brochure.pdf: the file is not a real .pdf file (the old site may have sent an error page in its place)"},
	}
	for _, c := range cases {
		got := refusedFileError(c.name, fmt.Errorf("wrapped: %w", media.ErrInvalidMimeType)).Error()
		if !strings.HasPrefix(got, c.want) || strings.Contains(got, "mime") {
			t.Errorf("refusedFileError(%q) = %q", c.name, got)
		}
	}
	other := errors.New("disk full")
	if got := refusedFileError("a.jpg", other); !errors.Is(got, other) || got.Error() != "a.jpg: disk full" {
		t.Errorf("other errors keep their text: %v", got)
	}
}
