package media

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // Register GIF decoder
	_ "image/jpeg" // Register JPEG decoder
	_ "image/png"  // Register PNG decoder
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/media/modern"

	_ "golang.org/x/image/webp" // Register WebP decoder
)

// legacyMediaTenantDir is the on-disk subdirectory and URL-path
// component every uploaded media file lives under. It was originally a
// per-tenant UUID; post-Path-B it is preserved verbatim so existing
// upload paths, public URLs (/media/<id>/...) and database StoragePath
// values continue to resolve. The value has no tenant meaning.
const legacyMediaTenantDir = "2e0b8f2a-0903-4817-a21f-ed8a69a1e6f3"

// Config holds media service configuration.
type Config struct {
	UploadDir string // Directory for storing uploaded files
	BaseURL   string // Base URL for serving files (e.g., "/media")
	MaxSizeMB int    // Host ceiling in MB for every type but audio and video
	// DefaultSizeMB is the document limit with no owner value;
	// 0 = min(DefaultDocMB, MaxSizeMB).
	DefaultSizeMB int
	// MaxAVSizeMB is the maximum size of an audio or video file in MB;
	// 0 = same as MaxSizeMB.
	MaxAVSizeMB int
	MaxPixels   int // Maximum decoded pixel count (width*height); 0 = default
	// MaxTotalBytes caps everything under UploadDir (originals and variants);
	// 0 = no cap. Set by the public demo so visitors cannot fill the disk.
	MaxTotalBytes int64
	// AVIFBudget bounds the AVIF encode time of one upload; 0 = 10 s. Copies
	// that do not fit are made by the rebuild job.
	AVIFBudget time.Duration
	// Store holds the bytes. nil = the local disk under UploadDir. With any
	// other store UploadDir is not touched and MaxTotalBytes is ignored (the
	// quota measures a local directory).
	Store BlobStore
	// Private storage for files of private folders. PrivateDir is the local
	// root (outside UploadDir, never served); PrivateStore is the object
	// storage store under the sibling prefix; PrivateErr says why private
	// storage is unavailable. With none of them set private folders are off.
	PrivateDir   string
	PrivateStore BlobStore
	PrivateErr   error
}

// DefaultConfig returns the default media configuration.
// defaultMaxPixels caps decoded image area to guard against decompression
// bombs (a tiny file that claims an enormous resolution). ~40 megapixels is
// generous for real photography while rejecting pathological inputs.
const defaultMaxPixels = 40_000_000

func DefaultConfig() Config {
	return Config{
		UploadDir:   "./uploads",
		BaseURL:     "/media",
		MaxSizeMB:   100,
		MaxAVSizeMB: 300,
		MaxPixels:   defaultMaxPixels,
	}
}

// Service handles media operations.
type Service struct {
	repo   Repository
	config Config // host ceilings; Limits(ctx) is the effective config
	limits LimitSource
	logger *slog.Logger
	// changed runs after metadata was updated or a file deleted: rendered
	// pages embed alt text, captions and image variants.
	changed func(ctx context.Context)
	// root is the upload directory with symlinks resolved once at start-up.
	// Everything below it is opened through an os.Root, which refuses symlinks
	// that lead out of it: a symlinked directory INSIDE the upload directory
	// (uploads/default -> /mnt/...) is therefore not supported. Point
	// MEDIA_UPLOAD_DIR itself at the other disk instead.
	root string
	// quotaMu serialises uploads while a total quota is set, so concurrent
	// uploads cannot each pass the check and together overrun it.
	quotaMu sync.Mutex
	// store holds every write. Image decoding reads through local (a path),
	// the one place the local driver leaks; OpenFile needs an *os.File too.
	// local is nil when the bytes live in another store.
	store BlobStore
	local *localStore
	// priv holds the bytes of private files (see Config.PrivateDir/Store).
	// For a local root it is built on first use: privDir, privOnce.
	priv        BlobStore
	privLocal   *localStore
	privDir     string
	privOnce    sync.Once
	privInitErr error
	privErr     error // why private storage is unavailable; nil = available
	// formats decides which modern formats are written; nil = WebP only.
	formats func(context.Context) Formats
	audit   AuditFunc

	// stale holds copies a rebuild replaced. They stay on disk until
	// RemoveStale, because cached pages still link to them.
	staleMu sync.Mutex
	stale   []staleBlob
	// leftover holds old copies a move could not delete (under staleMu).
	leftover []staleBlob
	// idLocks serialises the writers of one media row (see lockID).
	idLocks idLocks
	// fileRefs tells whether kept history still uses a media item's files.
	fileRefs FileRefs
}

// FileRefs reports whether kept history still uses a stored file of media id
// (by id or stored path).
type FileRefs func(ctx context.Context, mediaID string, keys []string) (bool, error)

// SetFileRefs installs the check Delete runs before removing files; nil
// removes them as before.
func (s *Service) SetFileRefs(f FileRefs) { s.fileRefs = f }

const keepFilesTimeout = 5 * time.Second

// keepFiles reports whether m's files must stay because kept history refers
// to them. An error keeps them (a lost file cannot come back) and is logged.
func (s *Service) keepFiles(ctx context.Context, m *Media) bool {
	if s.fileRefs == nil {
		return false
	}
	keys := []string{m.ID.String(), m.StoragePath}
	for _, v := range m.Variants {
		keys = append(keys, v.Path)
	}
	// Cleanup runs on failure paths whose ctx may be cancelled; a cancelled
	// query would keep files nothing refers to.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepFilesTimeout)
	defer cancel()
	ok, err := s.fileRefs(ctx, m.ID.String(), keys)
	if err != nil {
		s.logger.Warn("media file reference check failed; keeping files", slog.String("id", m.ID.String()), slog.String("error", err.Error()))
		return true
	}
	return ok
}

// uploadRoot is the resolved upload directory.
func (s *Service) uploadRoot() string {
	if s.root != "" {
		return s.root
	}
	return s.config.UploadDir
}

// SetChangeObserver installs the callback run after Update or Delete; nil
// disables it.
func (s *Service) SetChangeObserver(f func(ctx context.Context)) { s.changed = f }

// NotifyChanged runs the change observer; callers that change many images at
// once (the rebuild job) call it once at the end.
func (s *Service) NotifyChanged(ctx context.Context) { s.notifyChanged(ctx) }

func (s *Service) notifyChanged(ctx context.Context) {
	if s.changed != nil {
		s.changed(ctx)
	}
}

// NewService creates a new media service.
func NewService(repo Repository, config Config, logger *slog.Logger) *Service {
	s := newPublicService(repo, config, logger)
	s.initPrivate(logger)
	return s
}

func newPublicService(repo Repository, config Config, logger *slog.Logger) *Service {
	if config.Store != nil {
		if ls, ok := config.Store.(*localStore); ok {
			return &Service{repo: repo, config: config, logger: logger, root: ls.root, store: ls, local: ls}
		}
		// The quota walks a local directory; it does not apply to a bucket.
		config.MaxTotalBytes = 0
		return &Service{repo: repo, config: config, logger: logger, store: config.Store}
	}
	// Ensure upload directory exists
	if err := os.MkdirAll(config.UploadDir, 0755); err != nil {
		logger.Error("failed to create upload directory", slog.String("error", err.Error()))
	}

	resolved, err := filepath.EvalSymlinks(config.UploadDir)
	if err != nil {
		resolved = config.UploadDir
	}
	local := &localStore{root: resolved, baseURL: config.BaseURL}
	return &Service{
		repo:   repo,
		config: config,
		logger: logger,
		root:   resolved,
		store:  local,
		local:  local,
	}
}

// createUpload opens the destination of an upload; tests replace it to inject
// write failures.
var createUpload = func(path string) (io.WriteCloser, error) { return os.Create(path) }

// stripBody returns r without location tags. A non-image-structure failure is a
// storage failure; a body longer than hardMax is refused here because the
// spool is cut at max+1 and must not be stored as if it were complete.
func (s *Service) stripBody(r io.Reader, mime string, max, hardMax int64) (*os.File, func(), error) {
	body, done, err := stripLocationBody(r, mime, max)
	if err != nil {
		if errors.Is(err, ErrInvalidFile) {
			return nil, nil, err
		}
		s.logger.Error("failed to remove location tags", slog.String("error", err.Error()))
		return nil, nil, ErrStorageFailed
	}
	if st, err := body.Stat(); err == nil && st.Size() > hardMax {
		done()
		return nil, nil, &FileTooLargeError{LimitMB: int(hardMax >> 20)}
	}
	return body, done, nil
}

// Upload stores a new media file in the root folder.
func (s *Service) Upload(ctx context.Context, userID *uuid.UUID, file io.Reader, filename, _ string, fileSize int64) (*Media, error) {
	return s.UploadInFolder(ctx, userID, file, filename, RootFolder, fileSize)
}

// UploadInFolder stores a new media file in folder. A file of a private folder
// is written straight to private storage (never to the public store), has no
// public address and no variant URLs; when private storage is unavailable the
// upload fails with ErrPrivateUnavailable and nothing is written.
func (s *Service) UploadInFolder(ctx context.Context, userID *uuid.UUID, file io.Reader, filename, folder string, fileSize int64) (*Media, error) {
	// Cheap reject before anything is read: no type may be larger than the
	// largest limit. The per-kind limit applies once the type is sniffed.
	lim := s.Limits(ctx)
	if fileSize > int64(lim.LargestMB())<<20 {
		return nil, &FileTooLargeError{LimitMB: lim.reportMBFor(filename)}
	}
	folder, private, err := s.uploadFolder(ctx, folder)
	if err != nil {
		return nil, err
	}
	store, local, err := s.storeFor(private)
	if err != nil {
		return nil, err
	}
	// Total quota: checked before anything is written, and again before the
	// variants (which add to the disk use) are made.
	var remaining int64 = -1
	if s.config.MaxTotalBytes > 0 && !private { // the quota measures the upload dir only
		s.quotaMu.Lock()
		defer s.quotaMu.Unlock()
		remaining = s.config.MaxTotalBytes - dirSize(s.uploadRoot())
		if remaining <= 0 || fileSize > remaining {
			return nil, ErrQuotaExceeded
		}
	}

	// Whoever calls (the HTTP handler or a plugin), the stored type is the one
	// sniffed from the bytes, and it must be an allowed type whose extension
	// matches the name: stored HTML or script would be served from the site's
	// origin. The caller's mimeType is advisory and ignored.
	br := bufio.NewReaderSize(file, SniffLen)
	head, _ := br.Peek(SniffLen)
	sniffed := SniffUpload(head)
	if !ExtensionMatchesMIME(filepath.Ext(filename), sniffed) {
		return nil, ErrInvalidMimeType
	}
	maxBytes := lim.LimitBytesFor(sniffed)
	if fileSize > maxBytes {
		return nil, &FileTooLargeError{LimitMB: lim.LimitMBFor(sniffed)}
	}
	file, mimeType := io.Reader(br), sniffed
	var cleaned []string
	if sniffed == svgMIME {
		// The stored bytes are the sanitised ones, never the upload.
		clean, removed, err := readSVG(br)
		if err != nil {
			return nil, err
		}
		file, cleaned = bytes.NewReader(clean), removed
	} else if !private && canStripLocation(sniffed) {
		// A public original keeps no GPS or XMP location tags: the metadata
		// is edited in place, pixels and orientation are untouched.
		max := maxBytes
		if remaining >= 0 {
			max = min(max, remaining)
		}
		body, done, err := s.stripBody(br, sniffed, max, maxBytes)
		if err != nil {
			return nil, err
		}
		defer done()
		file = body
	}

	// Generate unique filename
	ext := filepath.Ext(filename)
	uniqueName := s.generateFilename(ext)

	// Save file. The store creates the directory, refuses one that leaves the
	// upload root (a symlink to another disk) and removes a partial file.
	storagePath := filepath.Join(legacyMediaTenantDir, uniqueName)
	fullPath := ""
	if local != nil {
		fullPath = local.localPath(storagePath)
	}

	// A body longer than it declared still cannot pass the kind limit or the quota.
	room := maxBytes
	if remaining >= 0 {
		room = min(room, remaining)
	}
	src := io.LimitReader(file, room+1)
	var written int64
	if local != nil {
		written, err = store.Put(ctx, storagePath, src)
	} else {
		// Another store has no file to decode from: the upload is spooled to a
		// temporary file, stored from it and decoded from it.
		var spooled string
		spooled, written, err = s.putSpooledTo(ctx, store, storagePath, src)
		if spooled != "" {
			defer os.Remove(spooled)
			fullPath = spooled
		}
	}
	if err != nil {
		if local == nil {
			// The store may have kept the object although the call failed.
			s.removeBlobDetachedFrom(ctx, store, storagePath)
		}
		s.logger.Error("failed to store file (a symlink inside MEDIA_UPLOAD_DIR that leaves it is refused; point MEDIA_UPLOAD_DIR itself at the other disk)",
			slog.String("path", storagePath), slog.String("error", err.Error()))
		return nil, ErrStorageFailed
	}
	if written > maxBytes {
		s.removeBlobDetachedFrom(ctx, store, storagePath)
		return nil, &FileTooLargeError{LimitMB: lim.LimitMBFor(sniffed)}
	}
	if remaining >= 0 && written > remaining {
		s.removeBlobDetachedFrom(ctx, store, storagePath)
		return nil, ErrQuotaExceeded
	}
	if sniffed == zipMIME {
		// Read back from what was stored: the archive's directory is at its end.
		if err := checkDocument(fullPath, written, ext); err != nil {
			s.removeBlobDetachedFrom(ctx, store, storagePath)
			return nil, err
		}
		mimeType = ServedType(sniffed, filename)
	}

	// Create media record
	now := time.Now()
	var publicURL *string
	if !private {
		u := store.URL(storagePath)
		publicURL = &u
	}

	m := &Media{
		ID:               uuid.New(),
		Filename:         uniqueName,
		OriginalFilename: filename,
		MimeType:         mimeType,
		FileSize:         written,
		StorageProvider:  storageProviderOf(local),
		StoragePath:      storagePath,
		PublicURL:        publicURL,
		Folder:           folder,
		Private:          private,
		UploadedBy:       userID,
		CreatedAt:        now,
		UpdatedAt:        now,
		Variants:         []ImageVariant{},
		Cleaned:          cleaned,
	}

	// Detect image dimensions (not for svg: there are no pixels)
	if m.IsImage() && mimeType != svgMIME {
		// Decompression-bomb guard: reject images whose pixel area exceeds the
		// cap BEFORE any full decode/resize happens in createVariants. NOTE: for
		// extended WebP the header dimensions can understate the real frame size,
		// so createVariants performs a second post-DECODE bounds check.
		if err := s.enforcePixelCap(fullPath); err != nil {
			s.removeBlobDetachedFrom(ctx, store, storagePath)
			return nil, err
		}

		// NOTE: originals are not re-encoded (that would drop the orientation
		// tag or recompress). Location tags were removed above by
		// stripLocation, which only edits metadata; variants drop EXIF.

		width, height, err := s.getImageDimensions(fullPath)
		if err == nil {
			m.Width = &width
			m.Height = &height
		}

		// Create image variants for supported formats
		if m.SupportsVariants() {
			variants, err := s.createVariants(ctx, m, fullPath)
			if errors.Is(err, ErrImageTooLarge) {
				// The post-decode bounds check caught a bomb the header check
				// missed (extended WebP). Delete the original and fail the upload.
				s.removeBlobDetachedFrom(ctx, store, storagePath)
				return nil, err
			} else if err != nil {
				s.logger.Warn("failed to create variants", slog.String("error", err.Error()))
			} else {
				m.Variants = variants
			}
		}
	}

	// Save to database
	if err := s.repo.Create(ctx, m); err != nil {
		// Cleanup file on database error
		if local == nil {
			s.removeFilesDetachedFrom(ctx, store, m)
		} else {
			s.removeBlobFrom(ctx, store, storagePath)
		}
		return nil, err
	}

	// The folder may have turned private (or public) while the file was being
	// stored. A flip lists the folder after setting the flag, so a row created
	// after that listing is only seen here: move it to where the folder says.
	if now, ferr := s.folderPrivate(ctx, folder); ferr == nil && now != private {
		moved, merr := s.moveLocked(ctx, m.ID)
		if merr != nil {
			// Never leave the file where its folder does not want it.
			if derr := s.Delete(context.WithoutCancel(ctx), m.ID); derr != nil {
				s.logger.Warn("failed to remove an upload that could not be moved", slog.String("error", derr.Error()))
			}
			return nil, merr
		}
		m = moved
	}

	s.record(ctx, "media.uploaded", m.ID.String(), map[string]any{
		"name": m.OriginalFilename, "mime": m.MimeType, "size": m.FileSize, "folder": m.Folder,
	})
	return m, nil
}

// Get retrieves a media record by ID.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Media, error) {
	return s.repo.GetByID(ctx, id)
}

// Page sizes of List: the default, and the most one call returns. List clamps
// with ClampListLimit, and the plugin host uses the same function so its page
// size matches. A page never holds fewer rows than asked for, so paging by
// limit skips none.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
)

// ClampListLimit returns n as a page size: the default when n is not
// positive, MaxListLimit when n is larger.
func ClampListLimit(n int) int {
	switch {
	case n <= 0:
		return DefaultListLimit
	case n > MaxListLimit:
		return MaxListLimit
	}
	return n
}

// List retrieves media records with filtering and pagination.
func (s *Service) List(ctx context.Context, filter *ListMediaFilter, limit, offset int) (*PagedResult, error) {
	limit = ClampListLimit(limit)
	if offset < 0 {
		offset = 0
	}
	if filter != nil && filter.Folder != "" {
		// A stored value that breaks today's naming rules stays filterable:
		// an invalid filter is matched as given.
		if folder, err := NormalizeFolder(filter.Folder); err == nil {
			f := *filter
			f.Folder, filter = folder, &f
		}
	}
	return s.repo.List(ctx, filter, limit, offset)
}

// Update modifies media metadata.
func (s *Service) Update(ctx context.Context, id uuid.UUID, input *UpdateMediaInput) (_ *Media, retErr error) {
	defer s.idLocks.lock(id)()
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if input.AltText != nil {
		m.AltText = input.AltText
	}
	if input.Caption != nil {
		m.Caption = input.Caption
	}
	if input.Credit != nil {
		m.Credit = input.Credit
	}
	if input.Folder != nil {
		folder, err := s.canonicalFolder(ctx, *input.Folder)
		if err != nil {
			return nil, err
		}
		// A file moved into or out of a private folder changes store first.
		target, err := s.folderPrivate(ctx, folder)
		if err != nil {
			return nil, err
		}
		if m.Private && !target && !input.MakePublic {
			return nil, ErrMakePublicRequired
		}
		wasPrivate := m.Private
		if err := s.moveFile(ctx, m, target); err != nil {
			return nil, err
		}
		if m.Private != wasPrivate {
			defer func() {
				if retErr != nil {
					if rerr := s.moveFile(context.WithoutCancel(ctx), m, wasPrivate); rerr != nil {
						s.logger.Warn("failed to move a file back after a failed update", slog.String("error", rerr.Error()))
					}
				}
			}()
		}
		m.Folder = folder
	}

	if err := s.repo.Update(ctx, m); err != nil {
		return nil, err
	}
	s.notifyChanged(ctx)
	s.record(ctx, "media.updated", m.ID.String(), map[string]any{"changed": changedFields(input)})

	return m, nil
}

// Delete moves a media item to Trash. Its files stay until it is purged.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	defer s.idLocks.lock(id)()
	tr, ok := s.repo.(TrashRepository)
	if !ok {
		return s.deleteNow(ctx, id)
	}
	m, err := tr.Trash(ctx, id, actorOf(ctx))
	if err != nil {
		return err
	}
	s.notifyChanged(ctx)
	s.record(ctx, "media.deleted", id.String(), map[string]any{"name": m.OriginalFilename, "trash": true})
	return nil
}

// deleteNow removes a media file and its database record at once, for
// repositories without a Trash. The caller holds the item's lock.
func (s *Service) deleteNow(ctx context.Context, id uuid.UUID) error {
	// Get media to find file path
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	// Delete from database first
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}

	s.notifyChanged(ctx)
	s.record(ctx, "media.deleted", id.String(), map[string]any{"name": m.OriginalFilename})
	s.removeFiles(ctx, m)
	return nil
}

// removeFiles deletes m's original and variants unless kept history still uses
// them; a missing file is not a problem.
func (s *Service) removeFiles(ctx context.Context, m *Media) {
	if s.keepFiles(ctx, m) {
		s.logger.Info("kept files used by history", slog.String("id", m.ID.String()))
		return
	}
	store, _, err := s.storeFor(m.Private)
	if err != nil {
		s.logger.Warn("failed to delete private files", slog.String("id", m.ID.String()), slog.String("error", err.Error()))
		return
	}
	if err := store.Delete(ctx, m.StoragePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.logger.Warn("failed to delete file", slog.String("path", m.StoragePath), slog.String("error", err.Error()))
	}
	for _, variant := range m.Variants {
		if err := store.Delete(ctx, variant.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.logger.Warn("failed to delete variant", slog.String("path", variant.Path), slog.String("error", err.Error()))
		}
	}
}

// staleBlob is a copy a rebuild replaced and the store it is in.
type staleBlob struct {
	key     string
	private bool
}

// uploadFolder normalises the target folder of an upload and reports whether
// it is private. The root folder is never private.
func (s *Service) uploadFolder(ctx context.Context, name string) (folder string, private bool, err error) {
	folder, err = s.canonicalFolder(ctx, name)
	if err != nil {
		return "", false, err
	}
	if folder == RootFolder {
		return folder, false, nil
	}
	private, err = s.folderPrivate(ctx, folder)
	return folder, private, err
}

// folderPrivate reports whether a folder is flagged private. A repository
// without the PrivateRepository capability has only public folders.
func (s *Service) folderPrivate(ctx context.Context, folder string) (bool, error) {
	pr, ok := s.repo.(PrivateRepository)
	if !ok || folder == RootFolder {
		return false, nil
	}
	return pr.FolderPrivate(ctx, folder)
}

// storageProviderOf names where the bytes of a store live: its disk driver is
// nil for object storage.
func storageProviderOf(local *localStore) string {
	if local == nil {
		return "s3"
	}
	return "local"
}

// removeBlob drops a stored file after a failed upload; a missing file is fine.
func (s *Service) removeBlob(ctx context.Context, key string) {
	s.removeBlobFrom(ctx, s.store, key)
}

// removeBlobFrom is removeBlob for any store.
func (s *Service) removeBlobFrom(ctx context.Context, st BlobStore, key string) {
	if err := st.Delete(ctx, key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.logger.Warn("failed to remove file", slog.String("path", key), slog.String("error", err.Error()))
	}
}

// cleanupTimeout bounds the removal of an object a failed operation left.
const cleanupTimeout = 10 * time.Second

// removeBlobDetached is removeBlob for the failure path of an operation whose
// context may already be cancelled: a client that went away must not leave
// the object behind. Use it only for keys this operation created; a cancelled
// PUT of an existing key can still land, and deleting that key would destroy
// data.
func (s *Service) removeBlobDetached(ctx context.Context, key string) {
	s.removeBlobDetachedFrom(ctx, s.store, key)
}

// removeBlobDetachedFrom is removeBlobDetached for any store.
func (s *Service) removeBlobDetachedFrom(ctx context.Context, st BlobStore, key string) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	s.removeBlobFrom(c, st, key)
}

// OpenFile opens a stored file by its path relative to the upload directory.
// The path is resolved inside an os.Root: "..", absolute paths and symlinks
// that lead outside the directory are refused. Close the returned file.
func (s *Service) OpenFile(rel string) (*os.File, error) {
	if s.local == nil {
		return nil, errors.New("media files are not on the local disk")
	}
	return s.local.openFile(rel)
}

// ObjectStorage reports whether the bytes live in a store other than the local
// disk.
func (s *Service) ObjectStorage() bool { return s.local == nil }

// StatObject reports size and validator of a stored file by its path relative
// to the store, without reading it. A missing file satisfies
// errors.Is(err, fs.ErrNotExist).
func (s *Service) StatObject(ctx context.Context, rel string) (ObjectInfo, error) {
	st, ok := s.store.(Stater)
	if !ok {
		return ObjectInfo{}, errors.New("the media store cannot report object details")
	}
	return st.Stat(ctx, rel)
}

// GetObjectRange streams a stored file by its path relative to the store, or
// one byte range of it (see RangeGetter). Close the returned reader. A missing
// file satisfies errors.Is(err, fs.ErrNotExist).
func (s *Service) GetObjectRange(ctx context.Context, rel, byteRange string) (ObjectInfo, ByteRange, io.ReadCloser, error) {
	g, ok := s.store.(RangeGetter)
	if !ok {
		return ObjectInfo{}, ByteRange{}, nil, errors.New("the media store cannot stream ranges")
	}
	return g.GetRange(ctx, rel, byteRange)
}

// Config returns the media service configuration.
func (s *Service) Config() Config {
	return s.config
}

// generateFilename creates a unique filename with the given extension.
func (s *Service) generateFilename(ext string) string {
	// Generate random bytes for unique name
	bytes := make([]byte, 16)
	rand.Read(bytes)
	return hex.EncodeToString(bytes) + strings.ToLower(ext)
}

// getImageDimensions returns the width and height of an image file.
// enforcePixelCap reads only the image header (cheap) and rejects images whose
// width*height exceeds the configured cap.
func (s *Service) enforcePixelCap(path string) error {
	maxPixels := int64(s.config.MaxPixels)
	if maxPixels <= 0 {
		maxPixels = defaultMaxPixels
	}

	// WebP first: read the REAL VP8/VP8L frame dimensions from the container
	// without decoding, by seeking through every chunk. image.DecodeConfig only
	// returns the VP8X canvas size, which an extended-WebP bomb makes tiny while
	// the real frame is enormous. If the file IS a WebP we decide here and never
	// fall through to the canvas-based check (fail closed): px==0 means we could
	// not size the frame, so reject rather than let image.Decode allocate it.
	if px, isWebP := webpFramePixels(path); isWebP {
		if px <= 0 || px > maxPixels {
			return ErrImageTooLarge
		}
		return nil
	}

	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	config, format, err := image.DecodeConfig(file)
	if err != nil {
		// An AVIF must decode: a bad one would otherwise be stored without
		// copies. Other formats are left to the rest of the pipeline.
		if format == "avif" {
			return ErrInvalidFile
		}
		return nil
	}
	// Guard against int overflow on absurd dimensions.
	if config.Width <= 0 || config.Height <= 0 {
		return ErrInvalidFile
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return ErrImageTooLarge
	}
	return nil
}

func (s *Service) getImageDimensions(path string) (int, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer file.Close()

	config, _, err := image.DecodeConfig(file)
	if err != nil {
		return 0, 0, err
	}

	return config.Width, config.Height, nil
}

// Formats says which modern formats are produced next to the original-format
// copies.
type Formats struct{ WebP, AVIF bool }

// SetFormatPolicy installs the function that decides, per call, which modern
// formats to write. nil means WebP only, if the encoder is available.
func (s *Service) SetFormatPolicy(f func(context.Context) Formats) { s.formats = f }

// formatsFor lists the modern formats to write for an original of mimeType,
// WebP first. A format the original already has is not repeated.
func (s *Service) formatsFor(ctx context.Context, mimeType string) []modern.Format {
	pol := Formats{WebP: true}
	if s.formats != nil {
		pol = s.formats(ctx)
	}
	var out []modern.Format
	for _, c := range []struct {
		on bool
		f  modern.Format
	}{{pol.WebP, modern.WebP}, {pol.AVIF, modern.AVIF}} {
		if c.on && string(c.f) != mimeType && modern.Available(c.f) {
			out = append(out, c.f)
		}
	}
	return out
}

// Quality of the modern copies.
const (
	webpQuality = 80
	avifQuality = 60
)

// defaultAVIFBudget bounds the AVIF encode time of one upload; copies that do
// not fit are left to the rebuild job.
const defaultAVIFBudget = 10 * time.Second

// variantOrder is the order copies are made in: smallest first, so the AVIF
// budget and a full quota leave the largest copies to the rebuild job.
var variantOrder = []string{"thumbnail", "medium", "large", "xlarge", "xxlarge"}

// publicOnlySizes are made for public files only: they exist for srcset,
// which a private file (no URL) never gets, and private links offer
// thumbnail, medium, large and original only.
var publicOnlySizes = map[string]bool{"xlarge": true, "xxlarge": true}

// createVariants generates the resized copies of an image on upload. AVIF
// copies stop once the per-upload time budget is spent.
func (s *Service) createVariants(ctx context.Context, m *Media, sourcePath string) ([]ImageVariant, error) {
	budget := s.config.AVIFBudget
	if budget <= 0 {
		budget = defaultAVIFBudget
	}
	return s.buildVariants(ctx, m, sourcePath, budget)
}

// buildVariants writes every copy of the image at sourcePath: the
// original-format copies (thumbnail, medium, large, and xlarge/xxlarge for
// public files) and, for each modern format, a copy of every size but the
// thumbnail that is kept only when it is smaller.
// An image of at most 1024 px has no large copy, so it gets a full-size
// modern copy instead. avifBudget <= 0 means no time limit.
func (s *Service) buildVariants(ctx context.Context, m *Media, sourcePath string, avifBudget time.Duration) ([]ImageVariant, error) {
	var variants []ImageVariant

	// A private file's copies go to the private store, with no URLs, and are
	// outside the upload-dir quota; they never touch the public store.
	store, local, err := s.storeFor(m.Private)
	if err != nil {
		return nil, err
	}
	urlOf := func(key string) string {
		if m.Private {
			return ""
		}
		return store.URL(key)
	}
	quota := s.config.MaxTotalBytes > 0 && !m.Private

	// Check the header size first so an oversized file is never decoded.
	if err := s.enforcePixelCap(sourcePath); err != nil {
		return nil, err
	}

	// Open source image
	srcFile, err := os.Open(sourcePath)
	if err != nil {
		return nil, err
	}
	defer srcFile.Close()

	srcImg, _, err := image.Decode(srcFile)
	if err != nil {
		return nil, err
	}

	srcBounds := srcImg.Bounds()
	srcWidth := srcBounds.Dx()
	srcHeight := srcBounds.Dy()

	// Post-decode bomb guard: the DECODED bounds are authoritative (header
	// dimensions can lie for extended WebP). Reject before any resize allocates.
	maxPixels := s.config.MaxPixels
	if maxPixels <= 0 {
		maxPixels = defaultMaxPixels
	}
	if int64(srcWidth)*int64(srcHeight) > int64(maxPixels) {
		return nil, ErrImageTooLarge
	}

	base := strings.TrimSuffix(m.Filename, filepath.Ext(m.Filename))
	ext := filepath.Ext(m.Filename)
	dir := filepath.Dir(m.StoragePath)
	formats := s.formatsFor(ctx, m.MimeType)
	var avifSpent time.Duration

	// put stores data under path. It reports false, and stores nothing, when
	// the total quota has no room; the caller then stops making copies.
	put := func(path string, data *bytes.Buffer) (stored bool, err error) {
		if quota && dirSize(s.uploadRoot()) >= s.config.MaxTotalBytes {
			return false, nil
		}
		if _, err = store.Put(ctx, path, data); err != nil {
			if local == nil && !slices.ContainsFunc(m.Variants, func(v ImageVariant) bool { return v.Path == path }) {
				// The store may have kept the copy of a call that failed; no
				// row will ever name it. A copy the row already names is live.
				s.removeBlobDetachedFrom(ctx, store, path)
			}
			return false, err
		}
		if quota && dirSize(s.uploadRoot()) > s.config.MaxTotalBytes {
			s.removeBlobFrom(ctx, store, path)
			return false, nil
		}
		return true, nil
	}

	// addModern writes the modern copies of img named <base>_<size>.<ext>,
	// keeping each only when smaller than the fallback bytes of the same
	// width. It reports false once the quota is full.
	addModern := func(sizeName string, img image.Image, width, height int, fallbackLen int) bool {
		for _, f := range formats {
			if f == modern.AVIF && avifBudget > 0 && avifSpent >= avifBudget {
				continue
			}
			q := webpQuality
			if f == modern.AVIF {
				q = avifQuality
			}
			var enc bytes.Buffer
			start := time.Now()
			err := modern.Encode(ctx, &enc, img, f, q)
			if f == modern.AVIF {
				avifSpent += time.Since(start)
			}
			if err != nil {
				s.logger.Warn("failed to encode modern copy",
					slog.String("size", sizeName), slog.String("format", string(f)), slog.String("error", err.Error()))
				continue
			}
			if enc.Len() >= fallbackLen {
				continue
			}
			path := filepath.Join(dir, fmt.Sprintf("%s_%s%s", base, sizeName, modern.Ext(f)))
			ok, err := put(path, &enc)
			if err != nil {
				s.logger.Warn("failed to save variant",
					slog.String("size", sizeName), slog.String("format", string(f)), slog.String("error", err.Error()))
				continue
			}
			if !ok {
				return false
			}
			variants = append(variants, ImageVariant{
				Size: sizeName, Format: string(f), Path: path, URL: urlOf(path), Width: width, Height: height,
			})
		}
		return true
	}

	hasLarge := false
	for _, sizeName := range variantOrder {
		if m.Private && publicOnlySizes[sizeName] {
			continue
		}
		sizeConfig := VariantSizes[sizeName]
		// Skip if source is smaller than variant
		if srcWidth <= sizeConfig.MaxWidth && srcHeight <= sizeConfig.MaxHeight && !sizeConfig.Crop {
			continue
		}

		// Calculate new dimensions
		var newWidth, newHeight int
		if sizeConfig.Crop {
			// For crop, use the smallest dimension to create a square
			newWidth = sizeConfig.MaxWidth
			newHeight = sizeConfig.MaxHeight
		} else {
			// For fit, maintain aspect ratio
			ratio := float64(srcWidth) / float64(srcHeight)
			if ratio > 1 {
				newWidth = sizeConfig.MaxWidth
				newHeight = int(float64(newWidth) / ratio)
			} else {
				newHeight = sizeConfig.MaxHeight
				newWidth = int(float64(newHeight) * ratio)
			}
		}

		variantPath := filepath.Join(dir, fmt.Sprintf("%s_%s%s", base, sizeName, variantExt(m.MimeType, ext)))
		resizedImg := resizeImage(srcImg, newWidth, newHeight, sizeConfig.Crop)

		// Save variant; under a total quota only while there is room, and a
		// variant that crosses it is taken back.
		var encoded bytes.Buffer
		if err := encodeImage(ctx, &encoded, resizedImg, m.MimeType); err != nil {
			s.logger.Warn("failed to save variant",
				slog.String("size", sizeName),
				slog.String("error", err.Error()))
			continue
		}
		fallbackLen := encoded.Len()
		ok, err := put(variantPath, &encoded)
		if err != nil {
			s.logger.Warn("failed to save variant",
				slog.String("size", sizeName),
				slog.String("error", err.Error()))
			continue
		}
		if !ok {
			break
		}
		variants = append(variants, ImageVariant{
			Size:   sizeName,
			Path:   variantPath,
			URL:    urlOf(variantPath),
			Width:  newWidth,
			Height: newHeight,
		})
		if sizeName == "large" {
			hasLarge = true
		}
		if sizeConfig.Crop {
			continue // thumbnails get no modern copy
		}
		if !addModern(sizeName, resizedImg, newWidth, newHeight, fallbackLen) {
			break
		}
	}

	// Up to 1024 px there is no large copy; a full-size modern copy still gives
	// <picture> a 1x source. It must beat the original file.
	medium := VariantSizes["medium"]
	if !hasLarge && (srcWidth > medium.MaxWidth || srcHeight > medium.MaxHeight) && len(formats) > 0 {
		if local == nil {
			addModern("full", srcImg, srcWidth, srcHeight, int(m.FileSize))
		} else if fi, err := os.Stat(sourcePath); err == nil {
			addModern("full", srcImg, srcWidth, srcHeight, int(fi.Size()))
		}
	}

	return variants, nil
}

// RegenerateVariants rebuilds every resized copy of an image from its stored
// original, stores the new variant list and deletes copies the new list no
// longer names (for example the .jpg copies an old WebP upload got). The
// original is never touched. Replaced copies are not deleted here: cached pages
// may still link to them, so the caller purges the pages and then calls
// RemoveStale. It does not notify the change observer either: a caller that
// rebuilds many images does that once.
func (s *Service) RegenerateVariants(ctx context.Context, id uuid.UUID) (*Media, error) {
	defer s.idLocks.lock(id)()
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !m.SupportsVariants() {
		return m, nil
	}
	store, local, err := s.storeFor(m.Private)
	if err != nil {
		return nil, err
	}
	var variants []ImageVariant
	err = s.withLocalSourceFrom(ctx, store, local, m.StoragePath, func(path string) (berr error) {
		variants, berr = s.buildVariants(ctx, m, path, 0)
		return berr
	})
	if err != nil {
		return nil, err
	}
	old := m.Variants
	m.Variants = variants
	if m.Variants == nil {
		m.Variants = []ImageVariant{}
	}
	if err := s.repo.Update(ctx, m); err != nil {
		if local == nil {
			// Copies the old list did not name are unreferenced now.
			had := make(map[string]bool, len(old))
			for _, v := range old {
				had[v.Path] = true
			}
			for _, v := range variants {
				if !had[v.Path] {
					s.removeBlobDetachedFrom(ctx, store, v.Path)
				}
			}
		}
		return nil, err
	}
	keep := make(map[string]bool, len(variants))
	for _, v := range variants {
		keep[v.Path] = true
	}
	s.staleMu.Lock()
	for _, v := range old {
		if !keep[v.Path] {
			s.stale = append(s.stale, staleBlob{key: v.Path, private: m.Private})
		}
	}
	s.staleMu.Unlock()
	return m, nil
}

// RemoveStale deletes the copies RegenerateVariants replaced.
func (s *Service) RemoveStale(ctx context.Context) {
	s.staleMu.Lock()
	paths := s.stale
	s.stale = nil
	s.staleMu.Unlock()
	for _, p := range paths {
		st, _, err := s.storeFor(p.private)
		if err != nil {
			continue
		}
		s.removeBlobFrom(ctx, st, p.key)
	}
}

// ListImagesAfter and CountImages let the rebuild job walk the library.
func (s *Service) ListImagesAfter(ctx context.Context, after uuid.UUID, limit int) ([]*Media, error) {
	return s.repo.ListImagesAfter(ctx, after, limit)
}

// CountImages is the number of images a rebuild walks.
func (s *Service) CountImages(ctx context.Context) (int, error) { return s.repo.CountImages(ctx) }

// variantExt is the extension of a resized copy in the original's format.
func variantExt(_, origExt string) string { return origExt }

// dirSize is the total size of the regular files under dir.
func dirSize(dir string) int64 {
	var n int64
	// Staged files of unpublished changesets do not count against the quota.
	staged := filepath.Join(dir, legacyMediaTenantDir, stagedDir)
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && p == staged {
			return filepath.SkipDir
		}
		if err == nil && d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
