package server

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/core/internal/zipstream"
)

// bundleSource is where /-/pm/ bundle layouts live (*media.BundleStore).
type bundleSource interface {
	Get(ctx context.Context, id uuid.UUID) (*media.Bundle, error)
	SaveCRCs(ctx context.Context, id uuid.UUID, part int, crcs map[int]uint32) error
}

// bundleBusyRetry is the Retry-After of the answer given while every bundle
// stream is taken.
const bundleBusyRetry = "30"

// bundleWriteIdle is how long one write to the client may block. A var so
// tests can shorten it.
var bundleWriteIdle = 60 * time.Second

// idleDeadlineWriter pushes the write deadline forward before every write: a
// download of any length goes on while bytes flow, a stalled one times out.
// It holds the response as a plain io.Writer, like the io.Copy that serves a
// /media/ object, rather than embedding the ResponseWriter: the headers (a
// fixed application/zip with nosniff) are set before the first byte, and a
// forwarding Write(p) on the ResponseWriter itself is what CodeQL reports as
// reflected XSS for bytes it cannot tie to that content type.
type idleDeadlineWriter struct {
	out io.Writer
	rc  *http.ResponseController
}

func (w *idleDeadlineWriter) Write(p []byte) (int, error) {
	// ErrNotSupported (e.g. a recorder) just means there is no deadline to move.
	_ = w.rc.SetWriteDeadline(time.Now().Add(bundleWriteIdle))
	return w.out.Write(p)
}

// crcSaveTimeout bounds the write-back of CRCs computed during a stream.
const crcSaveTimeout = 10 * time.Second

// handlePrivateMediaBundle serves one part of a bundle: a store-only ZIP64
// whose exact length is known before the first byte, so a download manager can
// resume with a Range request. The caller has already set the private headers
// and verified the token. Every refusal is a plain 404 except the busy answer.
func (s *Server) handlePrivateMediaBundle(w http.ResponseWriter, r *http.Request, c pmlink.Claims) {
	if s.bundles == nil || s.mediaService == nil {
		http.NotFound(w, r)
		return
	}
	b, err := s.bundles.Get(r.Context(), c.ID)
	if errors.Is(err, media.ErrBundleNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.logger.Error("private media bundle: load layout", "err", err, "bundle", c.ID)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	part := int(c.Part)
	if part >= len(b.Parts) {
		http.NotFound(w, r)
		return
	}
	store := s.mediaService.PrivateStore()
	if store == nil {
		http.NotFound(w, r)
		return
	}
	bp := b.Parts[part]
	entries := make([]zipstream.Entry, len(bp.Entries))
	for i, e := range bp.Entries {
		entries[i] = zipstream.Entry{Name: e.Name, Size: e.Size, Modified: e.Modified}
		if e.CRC != nil {
			entries[i].CRC32, entries[i].HasCRC = *e.CRC, true
		}
	}
	total := zipstream.Size(entries)

	name := b.Name + ".zip"
	if len(b.Parts) > 1 {
		name = fmt.Sprintf("%s-%d.zip", b.Name, part+1)
	}
	etag := fmt.Sprintf(`"%s-%d-%d"`, b.ID, part, total)
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+encodeRFC5987(name))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Accept-Ranges", "bytes")
	h.Set("ETag", etag)
	if ifNoneMatchHits(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	start, end, partial, ok := bundleRange(r, etag, total)
	if !ok {
		h.Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	length := end - start + 1
	h.Set("Content-Length", strconv.FormatInt(length, 10))
	status := http.StatusOK
	if partial {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		status = http.StatusPartialContent
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}

	select {
	case s.bundleSlots <- struct{}{}:
		defer func() { <-s.bundleSlots }()
	default:
		dropBundleHeaders(h)
		h.Set("Retry-After", bundleBusyRetry)
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	// The layout was fixed when the link was minted: a file that has since
	// been deleted or made public must not be streamed from a leftover object.
	// Checked only here, where bytes are about to go out (HEAD, 304 and 416
	// send none), at one row read per entry.
	if err := s.checkBundleEntries(r.Context(), bp.Entries); err != nil {
		dropBundleHeaders(h)
		if errors.Is(err, media.ErrMediaNotFound) || errors.Is(err, errBundleEntryPublic) {
			http.NotFound(w, r)
			return
		}
		s.logger.Error("private media bundle: recheck entries", "err", err, "bundle", b.ID)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	// A part can take hours to send, so there is no overall deadline; each
	// write instead gets bundleWriteIdle, and a reader that stalls is dropped
	// and frees its slot.
	out := &idleDeadlineWriter{out: w, rc: http.NewResponseController(w)}

	known := make([]bool, len(entries))
	for i := range entries {
		known[i] = entries[i].HasCRC
	}
	w.WriteHeader(status)
	err = zipstream.WriteRange(r.Context(), out, entries, start, end,
		func(ctx context.Context, i int, off int64) (io.ReadCloser, error) {
			return openFrom(ctx, store, bp.Entries[i].Key, off)
		},
		func(ctx context.Context, i int) (uint32, error) {
			rc, err := openFrom(ctx, store, bp.Entries[i].Key, 0)
			if err != nil {
				return 0, err
			}
			defer rc.Close()
			sum := crc32.NewIEEE()
			n, err := io.Copy(sum, rc)
			if err == nil && n != entries[i].Size {
				err = zipstream.ErrSizeChanged
			}
			return sum.Sum32(), err
		})

	learned := map[int]uint32{}
	for i, e := range entries {
		if e.HasCRC && !known[i] {
			learned[i] = e.CRC32
		}
	}
	if len(learned) > 0 {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), crcSaveTimeout)
		if serr := s.bundles.SaveCRCs(ctx, b.ID, part, learned); serr != nil {
			s.logger.Warn("private media bundle: save CRCs", "err", serr, "bundle", b.ID)
		}
		cancel()
	}
	if err == nil {
		return
	}
	// The status and Content-Length are already sent: a short body must not
	// look complete, so cut the connection.
	if errors.Is(err, zipstream.ErrSizeChanged) {
		s.logger.Error("private media bundle: a file changed after the link was minted", "bundle", b.ID, "part", part)
	} else if r.Context().Err() == nil {
		s.logger.Warn("private media bundle: stream failed", "err", err, "bundle", b.ID, "part", part)
	} else {
		return // the client went away
	}
	panic(http.ErrAbortHandler)
}

var errBundleEntryPublic = errors.New("bundle entry is no longer private")

// checkBundleEntries fails unless every entry is still an existing private row.
func (s *Server) checkBundleEntries(ctx context.Context, entries []media.BundleEntry) error {
	for _, e := range entries {
		m, err := s.mediaService.Get(ctx, e.ID)
		if err != nil {
			return err
		}
		if !m.Private {
			return errBundleEntryPublic
		}
	}
	return nil
}

// dropBundleHeaders removes the headers of a bundle answer from a refusal.
func dropBundleHeaders(h http.Header) {
	for _, k := range []string{"Content-Type", "Content-Disposition", "Content-Length", "Content-Range", "ETag", "Accept-Ranges"} {
		h.Del(k)
	}
}

// openFrom opens key from off to its end: a ranged read where the store has
// one, a seek otherwise.
func openFrom(ctx context.Context, store media.BlobStore, key string, off int64) (io.ReadCloser, error) {
	if g, ok := store.(media.RangeGetter); ok {
		rng := ""
		if off > 0 {
			rng = fmt.Sprintf("bytes=%d-", off)
		}
		_, _, body, err := g.GetRange(ctx, key, rng)
		return body, err
	}
	if o, ok := store.(media.Opener); ok {
		_, f, err := o.Open(ctx, key)
		if err != nil {
			return nil, err
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			f.Close()
			return nil, err
		}
		return f, nil
	}
	rc, err := store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if _, err := io.CopyN(io.Discard, rc, off); err != nil {
		rc.Close()
		return nil, err
	}
	return rc, nil
}

// bundleRange picks the bytes to send. A single bytes range with a matching
// If-Range is partial; a multi-range request, another unit or a failed
// If-Range gets the whole part. ok is false for a range outside the part.
func bundleRange(r *http.Request, etag string, total int64) (start, end int64, partial, ok bool) {
	whole := func() (int64, int64, bool, bool) { return 0, total - 1, false, true }
	rng := r.Header.Get("Range")
	if !strings.HasPrefix(rng, "bytes=") || strings.Contains(rng, ",") {
		return whole()
	}
	if ir := r.Header.Get("If-Range"); ir != "" && ir != etag {
		return whole()
	}
	spec := strings.TrimPrefix(rng, "bytes=")
	a, z, found := strings.Cut(spec, "-")
	if !found {
		return whole()
	}
	switch {
	case a == "": // suffix: the last z bytes
		n, err := strconv.ParseInt(z, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, false
		}
		if n > total {
			n = total
		}
		return total - n, total - 1, true, true
	default:
		st, err := strconv.ParseInt(a, 10, 64)
		if err != nil || st < 0 || st >= total {
			return 0, 0, false, false
		}
		en := total - 1
		if z != "" {
			e, err := strconv.ParseInt(z, 10, 64)
			if err != nil || e < st {
				return 0, 0, false, false
			}
			en = min(e, total-1)
		}
		return st, en, true, true
	}
}
