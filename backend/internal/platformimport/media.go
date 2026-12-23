package platformimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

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

// audioExt is the file extension of each audio type the media library takes.
var audioExt = map[string]string{
	"audio/mpeg": ".mp3", "audio/wave": ".wav", "application/ogg": ".ogg", "video/mp4": ".m4a",
}

// audioLimit is the largest audio file copied: the media library's audio limit.
func (r *Runner) audioLimit(ctx context.Context) int64 {
	return r.d.Media.Limits(ctx).LimitBytesFor("audio/mpeg")
}

// audioSources lists the audio addresses to copy, once, with their declared
// size (0 when the feed gives none). Nothing is listed unless the run copies
// audio and the audio address is mapped.
func (r *Runner) audioSources() (srcs []string, declared map[string]int64) {
	if !r.opts.CopyAudio || r.fieldMap[FieldAudioURL] == "" {
		return nil, nil
	}
	declared = map[string]int64{}
	for i := range r.exp.Posts {
		p := &r.exp.Posts[i]
		if p.Status == StatusDraft && !r.opts.Drafts {
			continue
		}
		u := strings.TrimSpace(p.Fields[FieldAudioURL])
		if _, seen := declared[u]; !isHTTPURL(u) || seen {
			continue
		}
		n, _ := strconv.ParseInt(p.Fields[FieldAudioLength], 10, 64)
		declared[u] = n
		srcs = append(srcs, u)
	}
	return srcs, declared
}

type mediaJob struct {
	src   string
	audio bool
}

type mediaResult struct {
	mediaJob
	url    string
	reused bool
	err    error
}

// importMedia rehosts every image, and the audio when the run copies it, into
// the media library. A file that cannot be fetched is listed in the result and
// keeps its original address.
func (r *Runner) importMedia(ctx context.Context) {
	if r.opts.SkipMedia {
		return
	}
	srcs := r.imageSources()
	audio, declared := r.audioSources()
	var jobList []mediaJob
	for _, s := range srcs {
		jobList = append(jobList, mediaJob{src: s})
	}
	limit := r.audioLimit(ctx)
	for _, s := range audio {
		if declared[s] > limit {
			r.res.AudioLinked = append(r.res.AudioLinked, FailedImage{URL: s,
				Err: (&wpimport.TooLargeError{Name: path.Base(s), SizeBytes: declared[s], LimitMB: int(limit >> 20)}).Error()})
			continue
		}
		jobList = append(jobList, mediaJob{src: s, audio: true})
	}
	if len(audio) > 0 {
		r.say("media", "%d images, %d audio files", len(srcs), len(audio))
	} else {
		r.say("media", "%d images", len(srcs))
	}
	if len(jobList) == 0 {
		return
	}
	client, audioClient := r.opts.Client, r.opts.Client
	if client == nil {
		client = safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: r.opts.AllowPrivate})
		audioClient = newAudioClient(r.opts.AllowPrivate, limit)
	}
	jobs := make(chan mediaJob)
	results := make(chan mediaResult)
	var wg sync.WaitGroup
	for i := 0; i < r.opts.MediaConcurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				maxBytes, fallback, c := r.d.Media.Limits(ctx).LimitBytesFor("image/jpeg"), "image", client
				if job.audio {
					maxBytes, fallback, c = limit, "audio", audioClient
				}
				m, reused, err := r.fetchMedia(ctx, c, job.src, maxBytes, fallback)
				res := mediaResult{mediaJob: job, reused: reused, err: err}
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
		for _, j := range jobList {
			select {
			case jobs <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	for res := range results {
		failed := FailedImage{URL: res.src}
		if res.err != nil {
			failed.Err = res.err.Error()
		}
		switch {
		case res.err != nil && res.audio:
			r.res.AudioLinked = append(r.res.AudioLinked, failed)
		case res.err != nil:
			r.res.MediaFailed = append(r.res.MediaFailed, failed)
		default:
			r.mediaURLs[res.src] = res.url
			switch {
			case res.audio:
				r.res.AudioCopied++
			case res.reused:
				r.res.MediaReused++
			default:
				r.res.MediaImported++
			}
		}
	}
	sort.Slice(r.res.MediaFailed, func(i, j int) bool { return r.res.MediaFailed[i].URL < r.res.MediaFailed[j].URL })
	sort.Slice(r.res.AudioLinked, func(i, j int) bool { return r.res.AudioLinked[i].URL < r.res.AudioLinked[j].URL })
}

// fetchMedia imports one file (fallback names an address without a file name): reuse the earlier import of the same address,
// or of byte-identical content; else download and upload it.
func (r *Runner) fetchMedia(ctx context.Context, client *http.Client, src string, maxBytes int64, fallback string) (*media.Media, bool, error) {
	if id, ok, err := r.st.Lookup(ctx, wpimport.KindMedia, src); err != nil {
		return nil, false, err
	} else if ok {
		if m, err := r.d.Media.Get(ctx, id); err == nil {
			return m, true, nil
		}
	}
	tmp, size, sum, err := download(ctx, client, src, r.opts.WorkDir, maxBytes)
	if err != nil {
		return nil, false, err
	}
	defer os.Remove(tmp)
	m, reused, err := r.upload(ctx, src, tmp, size, sum, fallback)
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
func (r *Runner) upload(ctx context.Context, src, tmp string, size int64, sum, fallback string) (*media.Media, bool, error) {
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
	name := fileNameFor(src, media.SniffUpload(head[:n]), fallback)
	m, err := r.d.Media.Upload(ctx, r.opts.Actor, f, name, "", size)
	var fe *media.FileTooLargeError
	if errors.As(err, &fe) {
		return nil, false, &wpimport.TooLargeError{Name: name, SizeBytes: size, LimitMB: fe.LimitMB}
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", name, err)
	}
	r.hashes[sum] = m
	return m, false, nil
}

// fileName is the last segment of the address, with an extension that fits
// the sniffed type (the library refuses a name that does not).
func fileName(raw, sniffed string) string { return fileNameFor(raw, sniffed, "image") }

// fileNameFor is fileName with the name to use when the address has none.
func fileNameFor(raw, sniffed, fallback string) string {
	name := fallback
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
	if e, ok := audioExt[sniffed]; ok {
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
	name := path.Base(req.URL.Path)
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return "", 0, "", &wpimport.TooLargeError{Name: name, SizeBytes: resp.ContentLength, LimitMB: int(maxBytes >> 20)}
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
		err = &wpimport.TooLargeError{Name: name, LimitMB: int(maxBytes >> 20)}
	}
	if err != nil {
		os.Remove(f.Name())
		return "", 0, "", err
	}
	return f.Name(), n, hex.EncodeToString(h.Sum(nil)), nil
}

// audioMinRate is the slowest transfer rate, in bytes per second, an audio
// download is given time for.
const audioMinRate = 128 << 10

// newAudioClient returns a safefetch client for audio. The default 30 s limit
// covers the whole body, which is too short for a file near the size limit, so
// the timeout scales with it (5 minutes to 1 hour); waiting for response
// headers stays at 30 s. The size limit still applies while streaming.
func newAudioClient(allowPrivate bool, limit int64) *http.Client {
	timeout := time.Duration(limit/audioMinRate) * time.Second
	timeout = min(max(timeout, 5*time.Minute), time.Hour)
	return safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: allowPrivate, Timeout: timeout, HeaderTimeout: 30 * time.Second})
}
