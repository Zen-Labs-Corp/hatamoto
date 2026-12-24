package wpimport

import (
	"context"
	"net/url"
	"sync"

	"github.com/google/uuid"
)

// FailedMedia returns the media failures recorded in res, in report order.
func FailedMedia(res *Result) []ItemError {
	if res == nil {
		return nil
	}
	var out []ItemError
	for _, e := range res.Errors {
		if e.Kind == "media" {
			out = append(out, e)
		}
	}
	return out
}

type retryOutcome struct {
	idx     int   // index into prev.Errors
	err     error // nil: imported or reused
	reused  bool
	library bool // had a source id (counted in MediaFailed)
	tried   bool // false: the retry stopped before it
}

// applyRetry returns a copy of prev: retried failures that import leave Errors
// and move to the media counts, those that still fail carry their new reason,
// everything else is as it was.
func applyRetry(prev *Result, outs []retryOutcome) *Result {
	res := *prev
	res.Errors = nil // a new slice; never alias prev.Errors
	byIdx := make(map[int]retryOutcome, len(outs))
	for _, o := range outs {
		if o.tried {
			byIdx[o.idx] = o
		}
	}
	for i, e := range prev.Errors {
		o, ok := byIdx[i]
		if !ok || e.Kind != "media" {
			res.Errors = append(res.Errors, e)
			continue
		}
		if o.err != nil {
			res.Errors = append(res.Errors, mediaError(e.ID, e.Title, o.err))
			continue
		}
		if o.library && res.MediaFailed > 0 {
			res.MediaFailed--
		}
		if o.reused {
			res.MediaReused++
		} else {
			res.MediaImported++
		}
		res.MediaRetried++
	}
	return &res
}

// RetryMedia fetches again only the media files prev recorded as failed and
// returns prev updated. Nothing else is read or written: no content, term,
// menu, redirect or setting. A file mapped since is reused, not fetched.
func (r *Runner) RetryMedia(ctx context.Context, runID uuid.UUID, prev *Result) *Result {
	r.run = &Run{ID: runID}
	sem := make(chan struct{}, r.opts.MediaConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var outs []retryOutcome
	for i, e := range prev.Errors {
		if e.Kind != "media" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			o := retryOutcome{idx: i, library: e.ID != "", tried: true}
			if o.library {
				_, o.reused, o.err = r.fetchMedia(ctx, &Media{ID: e.ID, URL: e.Title})
			} else {
				o.reused, o.err = r.retryLinkedFile(ctx, e.Title)
			}
			if o.err != nil && ctx.Err() != nil {
				o.tried = false
			}
			mu.Lock()
			defer mu.Unlock()
			if o.tried {
				if o.err != nil {
					r.say("media", "retried %s: %v", e.Title, o.err)
				} else {
					r.say("media", "retried %s: imported", e.Title)
				}
			}
			outs = append(outs, o)
		}()
	}
	wg.Wait()
	return applyRetry(prev, outs)
}

// retryLinkedFile fetches a file only page text linked to: the address, then
// its original size; it maps the file as "file:"+mediaKey so a re-sync reuses
// it by its bytes instead of storing a second copy.
func (r *Runner) retryLinkedFile(ctx context.Context, raw string) (bool, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return false, err
	}
	m, reused, sum, err := r.download(ctx, raw, "", "")
	if err != nil {
		if orig := originalURL(u); orig != raw {
			m, reused, sum, err = r.download(ctx, orig, "", "")
		}
	}
	if err != nil {
		return false, err
	}
	if sum != "" {
		// Recorded even when a stop came in after the upload (no second copy on the next retry).
		if err := r.st.Put(context.WithoutCancel(ctx), r.run.ID, KindMedia, "file:"+mediaKey(u), m.ID, sum); err != nil {
			return false, err
		}
	}
	return reused, nil
}
