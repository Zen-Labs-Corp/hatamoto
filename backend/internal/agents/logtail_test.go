package agents

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type tailRecorder struct {
	mu   sync.Mutex
	hits []RawHit
}

func (r *tailRecorder) Record(h RawHit) bool {
	r.mu.Lock()
	r.hits = append(r.hits, h)
	r.mu.Unlock()
	return true
}

func (r *tailRecorder) paths() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, h := range r.hits {
		out = append(out, h.Path)
	}
	return out
}

func caddyLineFor(path string, status int) string {
	return `{"ts":` + strconv.FormatInt(time.Now().Unix(), 10) + `,"request":{"client_ip":"1.2.3.4","method":"GET","uri":"` + path +
		`","headers":{"User-Agent":["GPTBot/1.2"]}},"status":` + itoa(status) + `,"size":1,"duration":0.01}` + "\n"
}

func combinedLineFor(path string, status int) string {
	return `203.0.113.9 - - [` + time.Now().Format("02/Jan/2006:15:04:05 -0700") + `] "GET ` + path + ` HTTP/1.1" ` +
		itoa(status) + ` 1 "-" "GPTBot/1.2"` + "\n"
}

func proxyJSONLineFor(path string, status int) string {
	return `{"ts":"` + time.Now().Format(time.RFC3339) + `","remote_addr":"203.0.113.9","cf_connecting_ip":"","method":"GET","uri":"` +
		path + `","status":` + itoa(status) + `,"bytes":1,"user_agent":"GPTBot/1.2"}` + "\n"
}

func itoa(n int) string {
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func startTestTailer(t *testing.T, path string) (*tailRecorder, context.CancelFunc, *Tailer) {
	t.Helper()
	return startTestTailerFormat(t, path, "")
}

func startTestTailerFormat(t *testing.T, path string, f LogFormat) (*tailRecorder, context.CancelFunc, *Tailer) {
	t.Helper()
	rec := &tailRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	tl := &Tailer{path: path, format: f, rec: rec, logger: discard, poll: 10 * time.Millisecond}
	tl.start(ctx)
	t.Cleanup(func() { cancel(); tl.Wait() })
	return rec, cancel, tl
}

func waitPaths(t *testing.T, rec *tailRecorder, want ...string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got := rec.paths()
		if len(got) == len(want) {
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("got %v want %v", got, want)
				}
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout: got %v want %v", rec.paths(), want)
}

func TestTailerAppendStartsAtEOF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, caddyLineFor("/media/old.png", 200)) // before start: skipped
	rec, _, _ := startTestTailer(t, path)
	time.Sleep(60 * time.Millisecond)
	appendTo(t, path, caddyLineFor("/media/a.png", 200))
	appendTo(t, path, caddyLineFor("/page", 200)) // filtered by the parser
	appendTo(t, path, caddyLineFor("/page", 502)) // 5xx pages belong to other sources
	appendTo(t, path, caddyLineFor("/media/b.png", 200))
	waitPaths(t, rec, "/media/a.png", "/media/b.png")
}

func TestTailerPartialLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec := startFollowing(t, path)
	line := caddyLineFor("/media/p.png", 200)
	appendTo(t, path, line[:30])
	time.Sleep(60 * time.Millisecond)
	if len(rec.paths()) != 0 {
		t.Fatal("partial line must wait for its newline")
	}
	appendTo(t, path, line[30:])
	waitPaths(t, rec, "/media/p.png")
}

func TestTailerRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	appendTo(t, path, "")
	rec := startFollowing(t, path)
	appendTo(t, path, caddyLineFor("/media/1.png", 200))
	waitPaths(t, rec, "/media/1.png")

	if err := os.Rename(path, filepath.Join(dir, "access.log.1")); err != nil {
		t.Fatal(err)
	}
	appendTo(t, path, caddyLineFor("/media/2.png", 200)) // new file, read from its start
	waitPaths(t, rec, "/media/1.png", "/media/2.png")
	appendTo(t, path, caddyLineFor("/media/3.png", 200))
	waitPaths(t, rec, "/media/1.png", "/media/2.png", "/media/3.png")
}

func TestTailerRotationCombined(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	appendTo(t, path, "")
	rec := startFollowing(t, path)
	appendTo(t, path, combinedLineFor("/media/1.png", 200))
	appendTo(t, path, proxyJSONLineFor("/media/2.png", 200))
	waitPaths(t, rec, "/media/1.png", "/media/2.png")

	if err := os.Rename(path, filepath.Join(dir, "access.log.1")); err != nil {
		t.Fatal(err)
	}
	appendTo(t, path, combinedLineFor("/media/3.png", 200)) // new file, read from its start
	waitPaths(t, rec, "/media/1.png", "/media/2.png", "/media/3.png")
	appendTo(t, path, proxyJSONLineFor("/media/4.png", 200))
	waitPaths(t, rec, "/media/1.png", "/media/2.png", "/media/3.png", "/media/4.png")
}

func TestTailerMixedAuto(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec := startFollowing(t, path)
	appendTo(t, path, combinedLineFor("/media/c.png", 200))
	appendTo(t, path, proxyJSONLineFor("/media/j.png", 200))
	appendTo(t, path, caddyLineFor("/media/k.png", 200))
	waitPaths(t, rec, "/media/c.png", "/media/j.png", "/media/k.png")
}

func TestTailerCaddyFormatSkipsCombined(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec := startFollowing(t, path, LogFormatCaddy)
	appendTo(t, path, combinedLineFor("/media/c.png", 200))
	appendTo(t, path, caddyLineFor("/media/k.png", 200))
	waitPaths(t, rec, "/media/k.png")
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

func TestTailerTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec := startFollowing(t, path)
	appendTo(t, path, caddyLineFor("/media/long-name-aaaaaaaaaaaaaaaaaaaa.png", 200))
	waitPaths(t, rec, "/media/long-name-aaaaaaaaaaaaaaaaaaaa.png")
	before := fileSize(t, path)
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	appendTo(t, path, caddyLineFor("/media/b.png", 200))
	if after := fileSize(t, path); after >= before {
		t.Fatalf("rewritten file (%d bytes) must be smaller than the old offset (%d)", after, before)
	}
	waitPaths(t, rec, "/media/long-name-aaaaaaaaaaaaaaaaaaaa.png", "/media/b.png")
}

func TestTailerMissingFileRetries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "later", "access.log")
	rec, _, _ := startTestTailer(t, path)
	time.Sleep(60 * time.Millisecond) // missing dir: must not panic or exit
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	appendTo(t, path, caddyLineFor("/media/late.png", 200))
	waitPaths(t, rec, "/media/late.png")
}

func TestTailerStopsOnCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	_, cancel, tl := startTestTailer(t, path)
	cancel()
	done := make(chan struct{})
	go func() { tl.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("tailer did not stop after cancel")
	}
}

const followingMsg = "agent log tail: following"

// startFollowing starts a tailer and returns once it has opened the file and
// recorded its start offset, so lines appended afterwards are always read.
func startFollowing(t *testing.T, path string, f ...LogFormat) *tailRecorder {
	t.Helper()
	var format LogFormat
	if len(f) > 0 {
		format = f[0]
	}
	rec, _ := startTestTailerLog(t, path, format, 0)
	return rec
}

// syncBuf is a log sink the tail goroutine and the test can share.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func startTestTailerLog(t *testing.T, path string, f LogFormat, warnAfter int) (*tailRecorder, *syncBuf) {
	t.Helper()
	rec, buf := &tailRecorder{}, &syncBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	tl := &Tailer{path: path, format: f, rec: rec, logger: slog.New(slog.NewTextHandler(buf, nil)),
		poll: 10 * time.Millisecond, warnAfter: warnAfter}
	tl.start(ctx)
	t.Cleanup(func() { cancel(); tl.Wait() })
	waitCount(t, buf, followingMsg, 1)
	return rec, buf
}

func waitCount(t *testing.T, buf *syncBuf, sub string, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Count(buf.String(), sub) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout: %q count = %d, want %d\n%s", sub, strings.Count(buf.String(), sub), want, buf.String())
}

const noFormatMsg = "no supported format"

func apacheCommonLine() string {
	return `198.51.100.2 - - [` + time.Now().Format("02/Jan/2006:15:04:05 -0700") + `] "GET /media/a.png HTTP/1.1" 200 10` + "\n"
}

func TestTailerWarnsOnUnsupportedFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec, buf := startTestTailerLog(t, path, "", 5)
	for range 5 {
		appendTo(t, path, apacheCommonLine())
	}
	waitCount(t, buf, noFormatMsg, 1)
	if want := "agent log tail: " + path + ": 5 lines read, 5 skipped"; !strings.Contains(buf.String(), want) {
		t.Fatalf("missing %q in\n%s", want, buf.String())
	}
	for range 5 {
		appendTo(t, path, apacheCommonLine())
	}
	appendTo(t, path, combinedLineFor("/media/sync.png", 200))
	waitPaths(t, rec, "/media/sync.png")
	waitCount(t, buf, noFormatMsg, 1) // latched

	before := fileSize(t, path)
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		appendTo(t, path, apacheCommonLine())
	}
	if after := fileSize(t, path); after >= before {
		t.Fatalf("rewritten file (%d bytes) must be smaller than the old offset (%d)", after, before)
	}
	waitCount(t, buf, noFormatMsg, 2) // reset on truncation
}

func TestTailerWarnsAgainAfterRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	appendTo(t, path, "")
	_, buf := startTestTailerLog(t, path, "", 3)
	for range 3 {
		appendTo(t, path, "garbage\n")
	}
	waitCount(t, buf, noFormatMsg, 1)
	if err := os.Rename(path, filepath.Join(dir, "access.log.1")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		appendTo(t, path, "garbage\n")
	}
	waitCount(t, buf, noFormatMsg, 2) // reset on reopen
}

func TestTailerNoWarnOnFilteredLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec, buf := startTestTailerLog(t, path, "", 5)
	for range 10 {
		appendTo(t, path, combinedLineFor("/about", 200)) // valid format, filtered
	}
	for range 3 {
		appendTo(t, path, "garbage\n")
	}
	appendTo(t, path, combinedLineFor("/media/ok.png", 200))
	waitPaths(t, rec, "/media/ok.png")
	if strings.Contains(buf.String(), noFormatMsg) {
		t.Fatalf("healthy log must not warn:\n%s", buf.String())
	}
}

func TestTailerWrongFormatWarns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	rec, buf := startTestTailerLog(t, path, LogFormatCaddy, 3)
	for i := range 3 {
		appendTo(t, path, combinedLineFor("/media/"+strconv.Itoa(i)+".png", 200))
	}
	waitCount(t, buf, noFormatMsg, 1)
	if got := rec.paths(); len(got) != 0 {
		t.Fatalf("no hits expected, got %v", got)
	}
}

func TestTailerNoWarnBelowThreshold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	appendTo(t, path, "")
	_, buf := startTestTailerLog(t, path, "", 5)
	for range 4 { // warnAfter-1
		appendTo(t, path, "garbage\n")
	}
	// No processed-marker exists for unparsed lines, so give the tailer many
	// poll intervals to read them, then require silence.
	time.Sleep(20 * 10 * time.Millisecond)
	if strings.Contains(buf.String(), noFormatMsg) {
		t.Fatalf("warned below the threshold:\n%s", buf.String())
	}
	appendTo(t, path, "garbage\n") // the 5th line crosses it
	waitCount(t, buf, noFormatMsg, 1)
	if want := "agent log tail: " + path + ": 5 lines read, 5 skipped"; !strings.Contains(buf.String(), want) {
		t.Fatalf("missing %q in\n%s", want, buf.String())
	}
}
