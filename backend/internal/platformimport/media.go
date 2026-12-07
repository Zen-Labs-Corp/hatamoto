package platformimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

// imageExt is the file extension of each type the media library takes, for
// an address whose own extension is missing or wrong.
var imageExt = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/svg+xml": ".svg",
}

// imageSources lists every image address the run will use, once: bodies of
// the posts that are imported, feature images and author avatars.
func (r *Runner) imageSources() []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		if u = strings.TrimSpace(u); isHTTPURL(u) && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	for i := range r.exp.Posts {
		p := &r.exp.Posts[i]
		if p.Status == StatusDraft && !r.opts.Drafts {
			continue
		}
		for _, u := range imageURLs(p.HTML) {
			add(u)
		}
		add(p.FeatureImage)
	}
	for _, a := range r.exp.Authors {
		add(a.Avatar)
	}
	return out
}

type mediaResult struct {
	src, url string
	reused   bool
	err      error
}

// importMedia rehosts every image into the media library. An image that cannot
// be fetched is listed in the result and keeps its original address.
func (r *Runner) importMedia(ctx context.Context) {
	if r.opts.SkipMedia {
		return
	}
	srcs := r.imageSources()
	r.say("media", "%d images", len(srcs))
	if len(srcs) == 0 {
		return
	}
	client := r.opts.Client
	if client == nil {
		client = safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: r.opts.AllowPrivate})
	}
	jobs := make(chan string)
	results := make(chan mediaResult)
	var wg sync.WaitGroup
	for i := 0; i < r.opts.MediaConcurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for src := range jobs {
				m, reused, err := r.fetchMedia(ctx, client, src)
				res := mediaResult{src: src, reused: reused, err: err}
				if err == nil && m.PublicURL != nil {
					res.url = *m.PublicURL
				} else if err == nil {
					res.err = fmt.Errorf("the stored file has no public address")
				}
				results <- res
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, s := range srcs {
			select {
			case jobs <- s:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	for res := range results {
		switch {
		case res.err != nil:
			r.res.MediaFailed = append(r.res.MediaFailed, FailedImage{URL: res.src, Err: res.err.Error()})
		default:
			r.mediaURLs[res.src] = res.url
			if res.reused {
				r.res.MediaReused++
			} else {
				r.res.MediaImported++
			}
		}
	}
	sort.Slice(r.res.MediaFailed, func(i, j int) bool { return r.res.MediaFailed[i].URL < r.res.MediaFailed[j].URL })
}

// fetchMedia imports one image: reuse the earlier import of the same address,
// or of byte-identical content; else download and upload it.
func (r *Runner) fetchMedia(ctx context.Context, client *http.Client, src string) (*media.Media, bool, error) {
	if id, ok, err := r.st.Lookup(ctx, wpimport.KindMedia, src); err != nil {
		return nil, false, err
	} else if ok {
		if m, err := r.d.Media.Get(ctx, id); err == nil {
			return m, true, nil
		}
	}
	maxBytes := int64(r.d.Media.Config().MaxSizeMB) << 20
	tmp, size, sum, err := download(ctx, client, src, r.opts.WorkDir, maxBytes)
	if err != nil {
		return nil, false, err
	}
	defer os.Remove(tmp)
	m, reused, err := r.upload(ctx, src, tmp, size, sum)
	if err != nil {
		return nil, false, err
	}
	if err := r.st.Put(ctx, r.run.ID, wpimport.KindMedia, src, m.ID, sum); err != nil {
		return nil, false, err
	}
	return m, reused, nil
}

// upload stores the downloaded file unless the same bytes were imported before.
// Downloads run in parallel; the check for identical bytes and the upload do
// not, or two copies of one file would both miss.
func (r *Runner) upload(ctx context.Context, src, tmp string, size int64, sum string) (*media.Media, bool, error) {
	r.mediaMu.Lock()
	defer r.mediaMu.Unlock()
	if m, ok := r.hashes[sum]; ok {
		return m, true, nil
	}
	if id, ok, err := r.st.LookupHash(ctx, wpimport.KindMedia, sum); err != nil {
		return nil, false, err
	} else if ok {
		if m, err := r.d.Media.Get(ctx, id); err == nil {
			r.hashes[sum] = m
			return m, true, nil
		}
	}
	f, err := os.Open(tmp)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	head := make([]byte, media.SniffLen)
	n, _ := io.ReadFull(f, head)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false, err
	}
	name := fileName(src, media.SniffUpload(head[:n]))
	m, err := r.d.Media.Upload(ctx, r.opts.Actor, f, name, "", size)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", name, err)
	}
	r.hashes[sum] = m
	return m, false, nil
}

// fileName is the last segment of the address, with an extension that fits
// the sniffed type (the library refuses a name that does not).
func fileName(raw, sniffed string) string {
	name := "image"
	if u, err := url.Parse(raw); err == nil {
		if b := path.Base(u.Path); b != "" && b != "." && b != "/" {
			name = b
		}
	}
	ext := filepath.Ext(name)
	if media.ExtensionMatchesMIME(ext, sniffed) {
		return name
	}
	if e, ok := imageExt[sniffed]; ok {
		return strings.TrimSuffix(name, ext) + e
	}
	return name
}

// download fetches rawURL into a temp file inside dir, enforcing maxBytes, and
// returns its path, size and sha256. The caller removes the file. client must
// be a safefetch client: it refuses private addresses and non-http(s) hops.
func download(ctx context.Context, client *http.Client, rawURL, dir string, maxBytes int64) (string, int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return "", 0, "", fmt.Errorf("%d bytes, over the %d byte limit", resp.ContentLength, maxBytes)
	}
	f, err := os.CreateTemp(dir, "platformimport-*")
	if err != nil {
		return "", 0, "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxBytes {
		err = fmt.Errorf("over the %d byte limit", maxBytes)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", 0, "", err
	}
	return f.Name(), n, hex.EncodeToString(h.Sum(nil)), nil
}
