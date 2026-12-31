package wpimport

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/media"
)

var sizeSuffixRe = regexp.MustCompile(`(?:-scaled)?(?:-\d{2,5}x\d{2,5})?(\.[A-Za-z0-9]+)$`)

// mediaKey is the host-independent identity of a WordPress file: the path
// below wp-content/uploads without the generated size suffix ("-300x200") or
// "-scaled", so every size of an image maps to the one imported original.
func mediaKey(u *url.URL) string {
	p := u.EscapedPath()
	if i := strings.Index(p, "/wp-content/uploads/"); i >= 0 {
		p = p[i+len("/wp-content/uploads/"):]
	} else if i := strings.Index(p, "/wp-content/"); i >= 0 {
		p = p[i+1:]
	}
	if un, err := url.PathUnescape(p); err == nil {
		p = un
	}
	return sizeSuffixRe.ReplaceAllString(p, "$1")
}

// mediaRegistry maps the files of the old site to imported media.
type mediaRegistry struct {
	mu    sync.Mutex
	byKey map[string]*media.Media
	byID  map[string]*media.Media
	fail  map[string]error
}

func newMediaRegistry() *mediaRegistry {
	return &mediaRegistry{byKey: map[string]*media.Media{}, byID: map[string]*media.Media{}, fail: map[string]error{}}
}

func (g *mediaRegistry) get(key string) (*media.Media, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.byKey[key]
	return m, ok
}

func (g *mediaRegistry) add(src *Media, m *media.Media) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if src == nil {
		return
	}
	g.byID[src.ID] = m
	for _, raw := range append([]string{src.URL}, src.Sizes...) {
		if u, err := url.Parse(raw); err == nil {
			g.byKey[mediaKey(u)] = m
		}
	}
}

func (g *mediaRegistry) addKey(key string, m *media.Media) {
	g.mu.Lock()
	g.byKey[key] = m
	g.mu.Unlock()
}

func (g *mediaRegistry) failure(key string, err error) {
	g.mu.Lock()
	g.fail[key] = err
	g.mu.Unlock()
}

func (g *mediaRegistry) failed(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.fail[key]
	return ok
}

// importMedia imports the media library with bounded concurrency.
func (r *Runner) importMedia(ctx context.Context) {
	if r.opts.SkipMedia {
		r.say("media", "skipped by option")
		return
	}
	items := r.dump.Media
	sem := make(chan struct{}, r.opts.MediaConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := range items {
		m := &items[i]
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			_, reused, err := r.fetchMedia(ctx, m)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				r.res.MediaFailed++
				r.res.Errors = append(r.res.Errors, mediaError(m.ID, m.URL, err))
				if u, perr := url.Parse(m.URL); perr == nil {
					r.media.failure(mediaKey(u), err)
				}
			case reused:
				r.res.MediaReused++
			default:
				r.res.MediaImported++
			}
		}()
	}
	wg.Wait()
}

// fetchMedia imports one library file: reuse the earlier import of the same
// source id, or of byte-identical content; else download and upload it.
func (r *Runner) fetchMedia(ctx context.Context, src *Media) (*media.Media, bool, error) {
	if id, ok, err := r.st.Lookup(ctx, KindMedia, src.ID); err != nil {
		return nil, false, err
	} else if ok {
		if m, err := r.d.Media.Get(ctx, id); err == nil {
			r.media.add(src, m)
			r.ledgerMedia(ctx, m, ActionReused, src.Title)
			return m, true, r.putOldFile(ctx, src.URL, m.ID, "")
		}
	}
	m, reused, sum, err := r.download(ctx, src.URL, src.Mime, src.Title)
	if err != nil {
		return nil, false, err
	}
	r.media.add(src, m)
	if !reused {
		alt, capt := src.Alt, src.Caption
		if alt != "" || capt != "" {
			if upd, err := r.d.Media.Update(ctx, m.ID, &media.UpdateMediaInput{AltText: &alt, Caption: &capt}); err == nil {
				m = upd
				r.media.add(src, m)
			}
		}
	}
	// A stop after the upload still records the file, so a retry does not store a second copy.
	if err := r.st.Put(context.WithoutCancel(ctx), r.run.ID, KindMedia, src.ID, m.ID, sum); err != nil {
		return nil, false, err
	}
	return m, reused, r.putOldFile(ctx, src.URL, m.ID, sum)
}

// putOldFile records which library file an old wp-content/uploads address
// became, so the site can forward that address (see OldFileSourceID).
func (r *Runner) putOldFile(ctx context.Context, raw string, id uuid.UUID, sum string) error {
	u, err := url.Parse(raw)
	if err != nil || !strings.Contains(u.Path, "/wp-content/uploads/") {
		return nil
	}
	return r.st.Put(context.WithoutCancel(ctx), r.run.ID, KindMedia, OldFileSourceID(u.Path), id, sum)
}

// OldFileSourceID is the id map key of an old file address: every size of a
// picture has the key of its original.
func OldFileSourceID(path string) string { return "file:" + mediaKey(&url.URL{Path: path}) }

// download fetches rawURL and stores it unless the same bytes were imported before.
func (r *Runner) download(ctx context.Context, rawURL, mime, title string) (*media.Media, bool, string, error) {
	maxBytes := int64(r.d.Media.Limits(ctx).LargestMB()) << 20
	tmp, size, sum, err := r.client.Download(ctx, rawURL, r.opts.WorkDir, maxBytes)
	if err != nil {
		return nil, false, "", err
	}
	defer os.Remove(tmp)
	// Downloads run in parallel; the check for identical bytes and the upload
	// do not, or two copies of one file would both miss.
	r.mediaMu.Lock()
	defer r.mediaMu.Unlock()
	u, _ := url.Parse(rawURL)
	label := path.Base(u.Path)
	if m, ok := r.hashes[sum]; ok {
		return m, true, sum, nil
	}
	if id, ok, err := r.st.LookupHash(ctx, KindMedia, sum); err != nil {
		return nil, false, "", err
	} else if ok {
		if m, err := r.d.Media.Get(ctx, id); err == nil {
			r.hashes[sum] = m
			r.ledgerMedia(ctx, m, ActionReused, label)
			return m, true, sum, nil
		}
	}
	f, err := os.Open(tmp)
	if err != nil {
		return nil, false, "", err
	}
	defer f.Close()
	name := path.Base(u.Path)
	head := make([]byte, media.SniffLen)
	n, _ := io.ReadFull(f, head)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false, "", err
	}
	name = nameForBytes(name, media.SniffUpload(head[:n]))
	m, err := r.d.Media.Upload(ctx, r.opts.Actor, f, name, mime, size)
	var fe *media.FileTooLargeError
	if errors.As(err, &fe) {
		return nil, false, "", &TooLargeError{Name: name, SizeBytes: size, LimitMB: fe.LimitMB}
	}
	if err != nil {
		return nil, false, "", refusedFileError(name, err)
	}
	r.hashes[sum] = m
	r.ledgerMedia(context.WithoutCancel(ctx), m, ActionCreated, name)
	return m, false, sum, nil
}

// resolveMedia maps a URL of the old site to the new media URL, importing the
// file on demand when the library listing did not have it (theme assets, files
// of a WXR without attachments).
func (r *Runner) resolveMedia(ctx context.Context) func(u *url.URL) (string, bool) {
	return func(u *url.URL) (string, bool) {
		if r.opts.SkipMedia {
			return "", false
		}
		key := mediaKey(u)
		if m, ok := r.media.get(key); ok && m.PublicURL != nil {
			return *m.PublicURL, true
		}
		if r.media.failed(key) {
			return "", false
		}
		abs := *u
		if abs.Host == "" {
			base, _ := url.Parse(r.dump.Site.URL)
			abs.Scheme, abs.Host = base.Scheme, base.Host
		}
		// The original, not a "-300x200" size: sizes exist only on the old server.
		m, _, sum, err := r.download(ctx, abs.String(), "", "")
		if err != nil {
			if orig := originalURL(&abs); orig != abs.String() {
				m, _, sum, err = r.download(ctx, orig, "", "")
			}
		}
		if err != nil {
			r.media.failure(key, err)
			r.res.Errors = append(r.res.Errors, mediaError("", abs.String(), err))
			return "", false
		}
		r.media.addKey(key, m)
		r.res.MediaImported++
		if err := r.putOldFile(ctx, abs.String(), m.ID, sum); err != nil {
			r.res.Warnings = append(r.res.Warnings, "old file address not recorded: "+err.Error())
		}
		if m.PublicURL == nil {
			return "", false
		}
		return *m.PublicURL, true
	}
}

// originalURL strips the size suffix from a media URL.
func originalURL(u *url.URL) string {
	c := *u
	c.Path = sizeSuffixRe.ReplaceAllString(u.Path, "$1")
	c.RawPath = ""
	return c.String()
}

// nameForBytes gives an image the extension of the type its bytes are. An old
// host may serve WebP (or AVIF) for photo.jpg, and the media library refuses a
// name that does not match the bytes; the file is the same picture, so it is
// kept under photo.webp. Only an image name and image bytes are paired this
// way: any other mismatch keeps its name and is refused as before.
func nameForBytes(name, sniffed string) string {
	ext := path.Ext(name)
	if media.ExtensionMatchesMIME(ext, sniffed) || !media.ImageTypeAndExtensionAllowed(ext, sniffed) {
		return name
	}
	exts, ok := media.AllowedExtensionsForMIME(sniffed)
	if !ok || len(exts) == 0 {
		return name
	}
	return strings.TrimSuffix(name, ext) + exts[0]
}

// refusedFileError words a file the media library would not take for the
// report: which kind of file, and that its links are now plain text (the
// rewrite unlinks them), instead of "invalid mime type".
func refusedFileError(name string, err error) error {
	if !errors.Is(err, media.ErrInvalidMimeType) {
		return fmt.Errorf("%s: %w", name, err)
	}
	ext := strings.ToLower(path.Ext(name))
	if ext == "" || media.MIMEForExtension(ext) == "" {
		return fmt.Errorf("%s: the media library does not take %s files, so the file was not copied and links to it are now plain text. "+
			"Save it as a PDF or in a current Office format (.docx, .xlsx, .pptx), upload it under Media and link it again", name, cmp.Or(ext, "these"))
	}
	return fmt.Errorf("%s: the file is not a real %s file (the old site may have sent an error page in its place), so it was not copied and links to it are now plain text", name, ext)
}
