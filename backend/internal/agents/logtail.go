package agents

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"
)

const tailPollInterval = time.Second

// unparsedWarnAfter is how many non-blank lines one open of the file may yield, none of
// them in a supported format, before the tailer logs that the format looks wrong.
const unparsedWarnAfter = 500

// Tailer follows an access log (Caddy JSON, nginx/Apache combined or the proxy
// JSON shape, per format) and records the lines it keeps. It is strictly
// read-only on the file and never touches proxy config.
// There is no offset persistence: a restart resumes at the end of the file, so
// lines written while the backend was down are not ingested.
// It warns once per open when a file yields only lines in no supported format.
type Tailer struct {
	path   string
	format LogFormat // "" = auto
	rec    Recorder
	logger *slog.Logger
	poll   time.Duration

	warnAfter int // 0 = unparsedWarnAfter
	// per-open line counts, touched only by the run goroutine
	read, valid  int
	formatWarned bool

	wg sync.WaitGroup
}

// StartTailer starts following path until ctx is cancelled. The file does not
// need to exist yet (it is retried every poll). Call Wait after cancelling ctx
// and before closing the writer.
func StartTailer(ctx context.Context, path string, format LogFormat, rec Recorder, logger *slog.Logger) *Tailer {
	t := &Tailer{path: path, format: format, rec: rec, logger: logger, poll: tailPollInterval}
	t.start(ctx)
	return t
}

func (t *Tailer) start(ctx context.Context) {
	t.wg.Go(func() {
		t.run(ctx)
	})
}

// Wait blocks until the tail goroutine has exited.
func (t *Tailer) Wait() { t.wg.Wait() }

func (t *Tailer) run(ctx context.Context) {
	var (
		f       *os.File
		rd      *bufio.Reader
		partial []byte
		offset  int64
		warned  bool
		first   = true // only the very first open attempt starts at EOF
	)
	closeFile := func() {
		if f != nil {
			f.Close()
			f, rd, partial = nil, nil, nil
		}
	}
	defer closeFile()

	ticker := time.NewTicker(t.poll)
	defer ticker.Stop()
	for {
		if f == nil {
			nf, err := os.Open(t.path)
			if err != nil {
				if !warned {
					t.logger.Warn("agent log tail: cannot open file, will retry",
						slog.String("path", t.path), slog.String("error", err.Error()))
					warned = true
				}
			} else {
				warned = false
				t.resetCounts()
				f, rd, offset = nf, bufio.NewReaderSize(nf, 64<<10), 0
				if first {
					if end, err := f.Seek(0, io.SeekEnd); err == nil {
						offset = end
					}
				}
				t.logger.Info("agent log tail: following", slog.String("path", t.path), slog.String("format", t.format.String()))
			}
		}
		first = false
		if f != nil {
			offset, partial = t.drain(f, rd, offset, partial)
			f, rd, partial = t.rotated(f, rd, partial, &offset)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// drain reads every complete line currently available and returns the new
// offset and any trailing partial line.
func (t *Tailer) drain(f *os.File, rd *bufio.Reader, offset int64, partial []byte) (int64, []byte) {
	for {
		chunk, err := rd.ReadBytes('\n')
		offset += int64(len(chunk))
		partial = append(partial, chunk...)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.logger.Warn("agent log tail: read error", slog.String("error", err.Error()))
			}
			if len(partial) > maxLogLineBytes {
				partial = nil // runaway line without newline: drop it
			}
			return offset, partial
		}
		hit, st := parseLogLineFormatStage(partial, t.format)
		switch st {
		case lineKept:
			t.rec.Record(hit)
			t.valid++
			t.read++
		case lineFiltered:
			t.valid++
			t.read++
		case lineUnparsed:
			t.read++
		}
		t.checkFormat()
		partial = partial[:0]
	}
}

func (t *Tailer) resetCounts() { t.read, t.valid, t.formatWarned = 0, 0, false }

// checkFormat warns once per open when warnAfter lines were read and none was in a
// supported format. Lines that parse but are filtered count as valid.
func (t *Tailer) checkFormat() {
	n := t.warnAfter
	if n <= 0 {
		n = unparsedWarnAfter
	}
	if t.formatWarned || t.valid > 0 || t.read < n {
		return
	}
	t.formatWarned = true
	t.logger.Warn(fmt.Sprintf("agent log tail: %s: %d lines read, %d skipped (no supported format); see access-log ingest docs", t.path, t.read, t.read),
		slog.String("path", t.path), slog.String("format", t.format.String()))
}

// rotated handles truncation (size below our offset: restart at the top) and
// replacement (path now points at a different file: the old one is already
// drained, so close it and let the loop reopen from the start).
func (t *Tailer) rotated(f *os.File, rd *bufio.Reader, partial []byte, offset *int64) (*os.File, *bufio.Reader, []byte) {
	cur, err := os.Stat(t.path)
	if err != nil {
		return f, rd, partial // path vanished mid-rotation: keep draining the old handle until it reappears
	}
	old, err := f.Stat()
	if err != nil {
		return f, rd, partial
	}
	if !os.SameFile(cur, old) {
		f.Close()
		return nil, nil, nil
	}
	if old.Size() < *offset {
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			rd.Reset(f)
			*offset = 0
			t.resetCounts()
			return f, rd, nil
		}
	}
	return f, rd, partial
}
