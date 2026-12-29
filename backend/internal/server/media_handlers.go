package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/middleware"
)

// mediaUploadWindow is how long a media upload may take: the server's read
// timeout is meant for ordinary requests, not for a 300 MB file on a slow line.
const mediaUploadWindow = 15 * time.Minute

// handleMediaUpload handles POST /api/v1/media/upload
// Accepts multipart/form-data with a file field.
func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetClaims(r.Context())

	// MaxBytesReader caps the RAW request body up front (the largest per-kind
	// limit plus 1 MiB of framing) so a huge or non-multipart body is cut off.
	// The memory ParseMultipartForm may use is fixed: larger parts go to disk,
	// whatever the per-file limit is. A large upload may take longer than the
	// server's read and write timeouts; not every ResponseWriter can extend
	// them (tests), the default stays then.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(mediaUploadWindow))
	_ = rc.SetWriteDeadline(time.Now().Add(mediaUploadWindow))
	r.Body = http.MaxBytesReader(w, r.Body, int64(s.mediaService.Config().LargestMB())<<20+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "file too large or invalid form data")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer file.Close()

	// Upload file
	m, err := s.mediaService.Upload(
		r.Context(),
		&claims.UserID,
		file,
		header.Filename,
		"",
		header.Size,
	)

	if err != nil {
		var svgErr *media.SVGError
		if errors.As(err, &svgErr) {
			writeError(w, http.StatusBadRequest, "the SVG was refused: "+svgErr.Error())
			return
		}
		if errors.Is(err, media.ErrInvalidMimeType) {
			writeError(w, http.StatusBadRequest, "unsupported file type, or the file extension does not match its content")
			return
		}
		if errors.Is(err, media.ErrInvalidFile) {
			writeError(w, http.StatusBadRequest, "the file is not a valid image")
			return
		}
		if errors.Is(err, media.ErrFileTooLarge) {
			msg := "file too large"
			var tooLarge *media.FileTooLargeError
			if errors.As(err, &tooLarge) {
				msg = tooLarge.Error()
			}
			writeError(w, http.StatusRequestEntityTooLarge, msg)
			return
		}
		if errors.Is(err, media.ErrQuotaExceeded) {
			writeError(w, http.StatusInsufficientStorage, "the demo's storage is full; it resets every hour")
			return
		}
		if errors.Is(err, media.ErrImageTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "image dimensions too large")
			return
		}
		s.logger.Error("failed to upload media", "error", err)
		if errors.Is(err, media.ErrStorageFailed) && s.mediaService.ObjectStorage() {
			writeError(w, http.StatusBadGateway, "media storage is unavailable")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to upload file")
		return
	}

	writeJSON(w, http.StatusCreated, m)
}

// handleMediaList handles GET /api/v1/media
func (s *Server) handleMediaList(w http.ResponseWriter, r *http.Request) {
	// Parse query parameters
	filter := &media.ListMediaFilter{
		Folder:   r.URL.Query().Get("folder"),
		MimeType: r.URL.Query().Get("mime_type"),
		Search:   r.URL.Query().Get("search"),
	}

	pp := httpx.NewPaging(r.URL.Query(), 0)
	limit := pp.Size("limit", "per_page", 50)
	offset := pp.Offset("offset")
	if pp.Err() != nil {
		writeError(w, http.StatusBadRequest, pp.Err().Error())
		return
	}

	result, err := s.mediaService.List(r.Context(), filter, limit, offset)
	if err != nil {
		s.logger.Error("failed to list media", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list media")
		return
	}

	items := make([]any, 0, len(result.Items))
	for _, m := range result.Items {
		items = append(items, s.publicMediaView(r.Context(), m))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"media":  items,
		"total":  result.Total,
		"limit":  limit,
		"offset": offset,
	})
}

// handleMediaGet handles GET /api/v1/media/{id}
func (s *Server) handleMediaGet(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid media ID")
		return
	}

	m, err := s.mediaService.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, media.ErrMediaNotFound) {
			writeError(w, http.StatusNotFound, "media not found")
			return
		}
		s.logger.Error("failed to get media", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get media")
		return
	}

	if m.Private {
		// A private file has no public surface: the same answer as for an
		// id that does not exist.
		writeError(w, http.StatusNotFound, "media not found")
		return
	}

	writeJSON(w, http.StatusOK, s.publicMediaView(r.Context(), m))
}

// canChangeMedia loads the item and checks act on it for the request's subject
// (an author changes only their own uploads). When it answers false it has
// already written the 404, 403 or 500.
func (s *Server) canChangeMedia(w http.ResponseWriter, r *http.Request, id uuid.UUID, act authz.Action) bool {
	m, err := s.mediaService.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, media.ErrMediaNotFound) {
			writeError(w, http.StatusNotFound, "media not found")
			return false
		}
		s.logger.Error("failed to get media", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get media")
		return false
	}
	if !middleware.Can(r.Context(), act, m.AuthzObject()) {
		writeError(w, http.StatusForbidden, "forbidden")
		return false
	}
	return true
}

// handleMediaUpdate handles PUT /api/v1/media/{id}
func (s *Server) handleMediaUpdate(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid media ID")
		return
	}

	// make_public is the API's explicit confirmation for moving a private
	// file into a public folder. It is read here and not on UpdateMediaInput,
	// so no other caller of the service can set it from JSON.
	var body struct {
		media.UpdateMediaInput
		MakePublic bool `json:"make_public"`
	}
	if err := parseJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	input := body.UpdateMediaInput
	input.MakePublic = body.MakePublic

	if !s.canChangeMedia(w, r, id, authz.ActionMediaUpdate) {
		return
	}

	m, err := s.mediaService.Update(r.Context(), id, &input)
	if err != nil {
		if errors.Is(err, media.ErrMakePublicRequired) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "make_public_required"})
			return
		}
		if errors.Is(err, media.ErrInvalidFolder) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, media.ErrMediaNotFound) {
			writeError(w, http.StatusNotFound, "media not found")
			return
		}
		s.logger.Error("failed to update media", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update media")
		return
	}

	writeJSON(w, http.StatusOK, m)
}

// handleMediaDelete handles DELETE /api/v1/media/{id}
func (s *Server) handleMediaDelete(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid media ID")
		return
	}

	if !s.canChangeMedia(w, r, id, authz.ActionMediaDelete) {
		return
	}

	err = s.mediaService.Delete(r.Context(), id)
	if err != nil {
		if errors.Is(err, media.ErrMediaNotFound) {
			writeError(w, http.StatusNotFound, "media not found")
			return
		}
		s.logger.Error("failed to delete media", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete media")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "media deleted"})
}

// handleServeMedia handles GET /media/{filepath:*}
// Serves uploaded media files to authenticated or public requests.
func (s *Server) handleServeMedia(w http.ResponseWriter, r *http.Request) {
	filePath := r.PathValue("rest")
	if s.mediaPageAt(r, strings.TrimSuffix(filePath, "/")) {
		s.mediaPage.ServeHTTP(w, r)
		return
	}
	if filePath == "" {
		writeError(w, http.StatusBadRequest, "missing file path")
		return
	}

	// Prevent directory traversal
	cleanPath := filepath.Clean(filePath)
	if strings.Contains(cleanPath, "..") {
		writeError(w, http.StatusForbidden, "invalid path")
		return
	}

	// Staged changeset files are not published: no reader of /media may get one,
	// on disk or in object storage, and no gate decides it.
	if media.IsStagedKey(filepath.ToSlash(cleanPath)) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	w, ok := s.gateMedia(w, r, cleanPath)
	if !ok {
		return
	}

	p := s.publicMediaPolicy(r, cleanPath)
	if s.mediaService.ObjectStorage() {
		s.serveStoredObject(w, r, cleanPath, p)
		return
	}

	// Resolved inside an os.Root: a symlink in the upload directory cannot
	// lead the server to a file outside it.
	file, err := s.mediaService.OpenFile(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "file not found")
			return
		}
		writeError(w, http.StatusForbidden, "invalid path")
		return
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to access file")
		return
	}
	if stat.IsDir() {
		writeError(w, http.StatusForbidden, "cannot serve directory")
		return
	}

	info := media.ObjectInfo{Key: stat.Name(), Size: stat.Size(), ModTime: stat.ModTime(),
		ETag: fmt.Sprintf(`"%x-%x"`, stat.Size(), stat.ModTime().UnixNano())}
	s.serveOpened(w, r, file, info, p)
}

// servePolicy changes how serveObject answers. The zero value is the public
// /media behaviour.
type servePolicy struct {
	CacheControl string        // "" keeps the public default
	Download     bool          // a download, not an inline view
	Filename     string        // appended to Content-Disposition as filename*
	Name         func() string // resolves Filename when a whole answer is written
	NoIndex      bool          // X-Robots-Tag: noindex and Referrer-Policy: no-referrer
}

// apply sets the policy's headers. It runs after setMediaHeaders, and alone on
// the 304 and HEAD answers, so the final value is the policy's on every path.
// whole is false for a 304, which carries no disposition.
func (p servePolicy) apply(w http.ResponseWriter, whole bool) {
	h := w.Header()
	if p.CacheControl != "" {
		h.Set("Cache-Control", p.CacheControl)
	}
	if p.NoIndex {
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Referrer-Policy", "no-referrer")
	}
	if whole && p.Name != nil {
		p.Filename = p.Name()
	}
	if !whole || (p.CacheControl == "" && !p.Download && p.Filename == "") {
		return
	}
	// A type outside the allowlist was forced to attachment by
	// setMediaHeaders: neither Download=false nor a filename undoes that.
	disp := "inline"
	if p.Download || strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		disp = "attachment"
	}
	if p.Filename != "" {
		disp += "; filename*=UTF-8''" + encodeRFC5987(p.Filename)
	}
	h.Set("Content-Disposition", disp)
}

// encodeRFC5987 percent-encodes everything but the attr-char set.
func encodeRFC5987(s string) string {
	const attr = "!#$&+-.^_`|~"
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(attr, c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// rangedStore is a store that answers lookups and ranged reads (object storage).
type rangedStore interface {
	media.Stater
	media.RangeGetter
}

// serviceObjects is the public media store as a rangedStore.
type serviceObjects struct{ svc *media.Service }

func (o serviceObjects) Stat(ctx context.Context, key string) (media.ObjectInfo, error) {
	return o.svc.StatObject(ctx, key)
}

func (o serviceObjects) GetRange(ctx context.Context, key, byteRange string) (media.ObjectInfo, media.ByteRange, io.ReadCloser, error) {
	return o.svc.GetObjectRange(ctx, key, byteRange)
}

// serveObject serves key from store under policy p. A store with ranged reads
// (object storage) streams from the bucket; any other is opened for random
// access and served by http.ServeContent.
func (s *Server) serveObject(w http.ResponseWriter, r *http.Request, store media.BlobStore, key string, p servePolicy) {
	if rs, ok := store.(rangedStore); ok {
		s.serveRanged(w, r, rs, key, p)
		return
	}
	op, ok := store.(media.Opener)
	if !ok {
		writeError(w, http.StatusInternalServerError, "failed to access file")
		return
	}
	info, f, err := op.Open(r.Context(), key)
	if err != nil {
		mediaStoreFailure(w, err)
		return
	}
	defer f.Close()
	s.serveOpened(w, r, f, info, p)
}

// serveOpened sends a file opened for random access: the type is sniffed from
// its first bytes.
func (s *Server) serveOpened(w http.ResponseWriter, r *http.Request, file io.ReadSeeker, info media.ObjectInfo, p servePolicy) {
	buffer := make([]byte, media.SniffLen)
	n, _ := file.Read(buffer)
	contentType := media.ServedType(media.SniffContentType(buffer[:n]), info.Key)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to access file")
		return
	}

	setMediaHeaders(w, contentType, info.ETag, info.Size)
	p.apply(w, true)

	// Serve file
	http.ServeContent(w, r, filepath.Base(info.Key), info.ModTime, file)
}

// setMediaHeaders sets the response headers every served media file gets.
// Only allowlisted media types are shown inline. Anything else already on
// disk (an .html planted by an old import, say) is a download the browser
// cannot run in the site's origin.
func setMediaHeaders(w http.ResponseWriter, contentType, etag string, size int64) {
	if media.IsDownloadType(contentType) {
		// An archive or an Office document: always a download, under its own
		// type, and nothing in it may run in the site's origin.
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	} else if _, ok := media.AllowedExtensionsForMIME(contentType); !ok {
		contentType = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Security-Policy", "sandbox")
	} else if contentType == "image/svg+xml" {
		// Stored svgs are sanitised on the way in; this is the second line:
		// shown only as an image, nothing in it can run or load.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	} else if contentType == "application/pdf" {
		// Framed by the site's own pages (the pdf widget); other sites cannot
		// frame it. No sandbox: it breaks the browser's built-in viewer.
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	} else if contentType == "image/heic" || contentType == "image/heif" {
		// Stored as-is (no copies); only browsers that decode HEIC show it.
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}

	// One day, then revalidate: a replaced file keeps its address, so the
	// browser must be able to learn that the bytes changed (the ETag makes the
	// check cheap).
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400, must-revalidate")
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	w.Header().Set("Content-Length", fmt.Sprintf("%d", size))
}

// mediaStoreTimeout bounds the calls a /media request makes to object
// storage (the lookup, the start of a download, a whole spool).
var mediaStoreTimeout = 30 * time.Second

// mediaIdleTimeout bounds one read from the bucket's response body: a provider
// that stops sending mid-object cannot pin the request.
var mediaIdleTimeout = 30 * time.Second

// idleReader cancels the request when a single Read takes longer than the
// timeout. The timer runs only while waiting for the bucket, not while the
// client is slow to take the bytes.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (i *idleReader) Read(p []byte) (int, error) {
	i.timer.Reset(i.idle)
	n, err := i.r.Read(p)
	i.timer.Stop()
	return n, err
}

// serveStoredObject serves /media from a non-local store:
//   - HEAD answers from the lookup, nothing is downloaded (the type comes from
//     the file extension);
//   - GET streams the object, sniffing its type from the first bytes;
//   - a single-range GET is answered 206 with just that range, fetched from the
//     bucket with a ranged request. A multi-range request, a non-bytes unit or
//     a failed If-Range is answered 200 with the whole object, which RFC 9110
//     allows.
func (s *Server) serveStoredObject(w http.ResponseWriter, r *http.Request, rel string, p servePolicy) {
	s.serveRanged(w, r, serviceObjects{s.mediaService}, rel, p)
}

// serveRanged is serveStoredObject for any store with ranged reads, under
// policy p.
func (s *Server) serveRanged(w http.ResponseWriter, r *http.Request, src rangedStore, rel string, p servePolicy) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	timer := time.AfterFunc(mediaStoreTimeout, cancel)
	defer timer.Stop()

	// The validator comes from a cheap lookup, so a browser that already has
	// the bytes never makes the server fetch them.
	info, err := src.Stat(ctx, rel)
	if err != nil {
		mediaStoreFailure(w, err)
		return
	}
	if info.ETag != "" && ifNoneMatchHits(r, info.ETag) {
		w.Header().Set("Cache-Control", "public, max-age=86400, must-revalidate")
		w.Header().Set("ETag", info.ETag)
		p.apply(w, false)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !info.ModTime.IsZero() {
		w.Header().Set("Last-Modified", info.ModTime.UTC().Format(http.TimeFormat))
	}
	name := filepath.Base(rel)

	if r.Method == http.MethodHead {
		setMediaHeaders(w, media.ServedType(media.MIMEForExtension(filepath.Ext(name)), name), info.ETag, info.Size)
		w.Header().Set("Accept-Ranges", "bytes")
		p.apply(w, true)
		w.WriteHeader(http.StatusOK)
		return
	}

	byteRange := singleByteRange(r, info)
	// Size, validator and range come from the response that carries the bytes,
	// not from the lookup: the object may have been replaced in between.
	got, rg, body, err := src.GetRange(ctx, rel, byteRange)
	if errors.Is(err, media.ErrRangeNotSatisfiable) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", info.Size))
		writeError(w, http.StatusRequestedRangeNotSatisfiable, "range not satisfiable")
		return
	}
	if err != nil {
		mediaStoreFailure(w, err)
		return
	}
	defer func() { body.Close() }()
	// refetchWhole drops the current response and sends the whole object, with
	// the details of the response that carries those bytes: a range cut from an
	// older version of the object must never be sent under a newer validator.
	refetchWhole := func() error {
		body.Close()
		got, rg, body, err = src.GetRange(ctx, rel, "")
		if err != nil {
			body = io.NopCloser(strings.NewReader(""))
		}
		return err
	}
	if rg.Partial && (got.ETag != info.ETag || !ifRangeHolds(r, got)) {
		if err := refetchWhole(); err != nil {
			mediaStoreFailure(w, err)
			return
		}
	}
	timer.Stop()
	idle := time.AfterFunc(mediaIdleTimeout, cancel)
	idle.Stop() // each Read starts it

	// The type is sniffed from the start of the object. A range that does not
	// cover the sniff window (and is not the whole short object) fetches those
	// bytes separately, bounded by its own store timeout. A read that fails
	// here is a store failure, not a reason to serve the file as a download.
	var head []byte
	var br *bufio.Reader
	for {
		br = bufio.NewReaderSize(&idleReader{r: body, timer: idle, idle: mediaIdleTimeout}, media.SniffLen)
		if !(rg.Partial && !(rg.Start == 0 && (rg.End-rg.Start+1 >= media.SniffLen || rg.End == got.Size-1))) {
			var perr error
			head, perr = br.Peek(media.SniffLen)
			if perr != nil && !errors.Is(perr, io.EOF) && !errors.Is(perr, bufio.ErrBufferFull) {
				mediaStoreFailure(w, perr)
				return
			}
			break
		}
		headCtx, headCancel := context.WithTimeout(ctx, mediaStoreTimeout)
		defer headCancel()
		hinfo, _, hb, err := src.GetRange(headCtx, rel, fmt.Sprintf("bytes=0-%d", media.SniffLen-1))
		if err != nil {
			mediaStoreFailure(w, err)
			return
		}
		head, err = io.ReadAll(io.LimitReader(&idleReader{r: hb, timer: idle, idle: mediaIdleTimeout}, media.SniffLen))
		hb.Close()
		if err != nil {
			mediaStoreFailure(w, err)
			return
		}
		if hinfo.ETag == got.ETag {
			break
		}
		// Replaced between the two downloads: start over with the whole object,
		// whose own first bytes need no second request.
		timer.Reset(mediaStoreTimeout) // the response headers wait under the store timeout too
		err = refetchWhole()
		timer.Stop()
		if err != nil {
			mediaStoreFailure(w, err)
			return
		}
	}
	length := got.Size
	if rg.Partial {
		length = rg.End - rg.Start + 1
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rg.Start, rg.End, got.Size))
	}
	setMediaHeaders(w, media.ServedType(media.SniffContentType(head), name), got.ETag, length)
	p.apply(w, true)
	w.Header().Set("Accept-Ranges", "bytes")
	if rg.Partial {
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	_, _ = io.Copy(w, br)
}

// singleByteRange returns the request's Range header when it asks for exactly
// one bytes range and any If-Range still matches the object; otherwise "", and
// the whole object is sent.
func singleByteRange(r *http.Request, info media.ObjectInfo) string {
	rng := r.Header.Get("Range")
	if !strings.HasPrefix(rng, "bytes=") || strings.Contains(rng, ",") || !ifRangeHolds(r, info) {
		return ""
	}
	return rng
}

// ifRangeHolds reports whether the request's If-Range (if any) matches the
// object described by info.
func ifRangeHolds(r *http.Request, info media.ObjectInfo) bool {
	ir := r.Header.Get("If-Range")
	if ir == "" {
		return true
	}
	if t, err := http.ParseTime(ir); err == nil {
		return !info.ModTime.IsZero() && info.ModTime.Truncate(time.Second).Equal(t)
	}
	return info.ETag != "" && ir == info.ETag // a weak validator never matches
}

// mediaStoreFailure answers for a store error: a missing file or an invalid
// path as such, anything else as 502 (logged: a bucket outage is not a
// "forbidden").
func mediaStoreFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, "file not found")
	case errors.Is(err, media.ErrInvalidKey):
		writeError(w, http.StatusForbidden, "invalid path")
	default:
		slog.Error("media: object storage", "err", err)
		writeError(w, http.StatusBadGateway, "media storage is unavailable")
	}
}

// ifNoneMatchHits reports whether the request's If-None-Match names etag (or
// is "*"). It applies to GET and HEAD only.
func ifNoneMatchHits(r *http.Request, etag string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	for _, c := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		c = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(c), "W/"))
		if c == "*" || c == etag {
			return true
		}
	}
	return false
}
