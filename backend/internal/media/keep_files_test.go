package media

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
)

// The reference check runs on cleanup paths whose request ctx may already be
// cancelled; it must still get a live ctx, or an error keeps files for good.
func TestKeepFilesIgnoresCancelledContext(t *testing.T) {
	s := &Service{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.SetFileRefs(func(ctx context.Context, _ string, _ []string) (bool, error) {
		return false, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s.keepFiles(ctx, &Media{ID: uuid.New(), StoragePath: "a.jpg"}) {
		t.Error("keepFiles kept files because the caller's ctx was cancelled")
	}
}
