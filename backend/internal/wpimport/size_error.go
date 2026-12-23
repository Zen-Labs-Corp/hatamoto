package wpimport

import (
	"fmt"

	"hatamoto.dev/core/internal/media"
)

// TooLargeError is a file refused for its size; its text is shown on the
// import report.
type TooLargeError struct {
	Name      string // file name from the address
	SizeBytes int64  // 0 = unknown (no Content-Length, cut off while streaming)
	LimitMB   int
}

func (e *TooLargeError) Error() string {
	if e.SizeBytes > 0 {
		return fmt.Sprintf("%s: %d MB is over the %d MB limit (Settings > Media).", e.Name, (e.SizeBytes+1<<20-1)>>20, e.LimitMB)
	}
	return fmt.Sprintf("%s is over the %d MB limit (Settings > Media).", e.Name, e.LimitMB)
}

// Is matches media.ErrFileTooLarge.
func (e *TooLargeError) Is(t error) bool { return t == media.ErrFileTooLarge }
