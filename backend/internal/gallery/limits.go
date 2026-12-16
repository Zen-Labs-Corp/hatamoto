package gallery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"hatamoto.dev/core/internal/staticexport"
)

// Limits caps one build so a runaway theme cannot fill the disk or hang the host.
type Limits struct {
	Timeout  time.Duration `json:"timeout_ns"`
	MaxFiles int           `json:"max_files"`
	MaxBytes int64         `json:"max_bytes"`
}

// DefaultLimits are the caps used when the operator sets no flag.
var DefaultLimits = Limits{Timeout: 120 * time.Second, MaxFiles: 5000, MaxBytes: 50 << 20}

// LimitError names the cap a build breached. It is the cancellation cause of the build context.
type LimitError struct {
	What     string
	Got, Max int64
}

// Error implements error.
func (e *LimitError) Error() string {
	return fmt.Sprintf("limit: %s %d > %d", e.What, e.Got, e.Max)
}

// limited counts every fetched page and byte. The export crawls concurrently, so the
// counters are atomic and the first breach wins: cancel keeps only the first cause.
type limited struct {
	staticexport.Source
	lim    Limits
	cancel context.CancelCauseFunc
	files  atomic.Int64
	bytes  atomic.Int64
}

// Limit wraps src so that exceeding lim cancels the build context with a *LimitError.
func Limit(src staticexport.Source, lim Limits, cancel context.CancelCauseFunc) *limited {
	return &limited{Source: src, lim: lim, cancel: cancel}
}

// Fetch implements staticexport.Source.
func (l *limited) Fetch(ctx context.Context, path string, w io.Writer) (staticexport.Response, error) {
	if n := l.files.Add(1); l.lim.MaxFiles > 0 && n > int64(l.lim.MaxFiles) {
		return staticexport.Response{}, l.breach(&LimitError{What: "files", Got: n, Max: int64(l.lim.MaxFiles)})
	}
	resp, err := l.Source.Fetch(ctx, path, &countingWriter{l: l, w: w})
	if err != nil {
		// A breach seen by a concurrent fetch cancels this one too; report the cause, not "context canceled".
		var le *LimitError
		if errors.As(context.Cause(ctx), &le) {
			return resp, le
		}
		return resp, err
	}
	return resp, nil
}

// Counts returns the pages and bytes fetched so far.
func (l *limited) Counts() (files int, bytes int64) {
	return int(l.files.Load()), l.bytes.Load()
}

func (l *limited) breach(e *LimitError) error {
	l.cancel(e)
	return e
}

// countingWriter stops a body mid-stream once the byte cap is passed.
type countingWriter struct {
	l *limited
	w io.Writer
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n := c.l.bytes.Add(int64(len(p)))
	if c.l.lim.MaxBytes > 0 && n > c.l.lim.MaxBytes {
		return 0, c.l.breach(&LimitError{What: "bytes", Got: n, Max: c.l.lim.MaxBytes})
	}
	return c.w.Write(p)
}
