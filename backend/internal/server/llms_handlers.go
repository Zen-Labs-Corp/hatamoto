package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"sync"
	"time"

	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/llmstxt"
	"hatamoto.dev/core/internal/seo"
)

const (
	llmsContentType = "text/plain; charset=utf-8"
	// llmsCacheControl is the edge window; the server cache is dropped on every
	// change, so this is the only staleness.
	llmsCacheControl = "public, max-age=300, s-maxage=300"
	llmsCacheTTL     = time.Hour
)

// llmsStaleCacheControl is sent with the last good copy served during a
// rebuild: a short edge window, so the old copy is not pinned for minutes.
const llmsStaleCacheControl = "public, max-age=60, s-maxage=60"

// llmsCopy is the last good build of one file.
type llmsCopy struct {
	base string
	body []byte
}

// llmsBuilds counts the running builds of one file per base, so a copy is
// served only while a build for its own host runs.
type llmsBuilds struct {
	mu sync.Mutex
	n  map[string]int
}

func (b *llmsBuilds) add(base string, d int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n == nil {
		b.n = map[string]int{}
	}
	if b.n[base] += d; b.n[base] <= 0 {
		delete(b.n, base)
	}
}

func (b *llmsBuilds) running(base string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.n[base] > 0
}

// llmsIndex is the slot of a file in Server.llmsLast and llmsBuilding.
func llmsIndex(full bool) int {
	if full {
		return 1
	}
	return 0
}

// llmsResult is one finished build. base lets a caller that joined another
// host's build notice and build its own.
type llmsResult struct {
	base string
	gen  uint64 // cache generation read before the build began; the only one it may be stored under
	body []byte
	busy bool // a bounded acquire of the build gave up or an input fell back to a default: serve it, never cache or record it
}

// handleLLMsTxt serves /llms.txt, the plain-words site summary.
func (s *Server) handleLLMsTxt(w http.ResponseWriter, r *http.Request) {
	s.serveLLMs(w, r, false)
}

// handleLLMsFullTxt serves /llms-full.txt, every listed page as Markdown under
// a size cap.
func (s *Server) handleLLMsFullTxt(w http.ResponseWriter, r *http.Request) {
	s.serveLLMs(w, r, true)
}

func (s *Server) aiFilesSettings(ctx context.Context) seo.AIFiles {
	if set := s.seoSettings(ctx); set != nil {
		return set.AIFiles
	}
	return seo.AIFiles{}
}

func (s *Server) serveLLMs(w http.ResponseWriter, r *http.Request, full bool) {
	s.serveLLMsWith(w, r, full, func(ctx context.Context, base string, set seo.AIFiles) (llmsResult, error) {
		return s.buildLLMsFile(ctx, base, set, full)
	})
}

// serveLLMsWith is serveLLMs with the build step given (tests fake it).
func (s *Server) serveLLMsWith(w http.ResponseWriter, r *http.Request, full bool, buildFile func(ctx context.Context, base string, set seo.AIFiles) (llmsResult, error)) {
	ctx := r.Context()
	set := s.aiFilesSettings(ctx)
	setBusy := database.PoolBusyHit(ctx) // a settings read gave up: set may be the default, so never keep this build
	if (full && set.FullOff) || (!full && set.LLMsOff) {
		http.NotFound(w, r)
		return
	}
	base := s.publicBaseURL(r)
	// Under the render: prefix, so every content or settings change drops it.
	key := cache.RenderedPageKey("llms:"+base, r.URL.Path)
	var gen uint64
	if s.infra != nil && s.infra.Cache != nil {
		gen = s.infra.Cache.Generation() // before the read: a build that raced a purge is not stored
		if body, err := s.infra.Cache.Get(ctx, key); err == nil && body != nil {
			if s.compressOn.Load() {
				if enc, packed := cachedVariant(r, s.infra.Cache, key, body, llmsCacheTTL, gen, s.logger.Warn); packed != nil {
					writeLLMsEncoded(w, r, enc, packed)
					return
				}
			}
			writeLLMs(w, r, body)
			return
		}
	}

	// A rebuild is running and the last good copy is for this host: serve it at
	// once instead of waiting. Only while a build is in flight, so it never
	// outlives the rebuild.
	if c := s.llmsLast[llmsIndex(full)].Load(); c != nil && c.base == base && s.llmsBuilding[llmsIndex(full)].running(base) {
		writeLLMsWith(w, r, c.body, llmsStaleCacheControl)
		return
	}

	flight := &s.llmsFlight
	if full {
		flight = &s.llmsFullFlight
	}
	i := llmsIndex(full)
	build := func(ctx context.Context) (llmsResult, error) {
		s.llmsBuilding[i].add(base, 1)
		defer s.llmsBuilding[i].add(base, -1)
		startGen := s.cacheGeneration() // before the reads: a purge after this makes the result stale
		res, err := buildFile(ctx, base, set)
		res.gen = startGen
		// Kept here, in the flight's own goroutine, so a build that finishes
		// after its waiter gave up is still stored for the next request.
		// ctx.Err: a build cut off by the flight cap may have fallen back
		// silently, so it is neither cached nor kept as the last good copy.
		if err == nil && ctx.Err() == nil && !setBusy && !res.busy && !database.PoolBusyHit(ctx) {
			s.keepLLMs(ctx, i, key, res)
		}
		return res, err
	}
	res, err := flight.Do(ctx, build)
	if err == nil && res.base != base {
		// Joined a build made for another host: build our own, one at a time,
		// so varying the Host header cannot start parallel builds.
		if err = lockCtx(ctx, &s.llmsHostMu); err == nil {
			res, err = build(ctx)
			s.llmsHostMu.Unlock()
		}
	}
	if err != nil {
		name := "llms.txt"
		if full {
			name = "llms-full.txt"
		}
		s.logger.Error("failed to build "+name, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to build "+name)
		return
	}
	writeLLMs(w, r, res.body)
}

// keepLLMs stores a finished build under the generation it began in and, when
// that was still current, remembers it as the last good copy of file i.
func (s *Server) keepLLMs(ctx context.Context, i int, key string, res llmsResult) {
	if s.infra == nil || s.infra.Cache == nil {
		return
	}
	if ok, _ := s.infra.Cache.SetIfGeneration(ctx, key, res.body, llmsCacheTTL, res.gen); ok {
		s.llmsLast[i].Store(&llmsCopy{base: res.base, body: res.body})
	}
}

// llmsFlightCap is how long a llms build may run: two acquire bounds (one
// growth extension) so it outlives its waiter, and never under a minute.
func llmsFlightCap(bound time.Duration) time.Duration {
	return max(2*bound, time.Minute)
}

// buildLLMsFile builds one file and records its state (hash, size, and for the
// index the snapshot diff), skipped when the build may be partial. What is
// recorded does not depend on the host the base came from: the hash ignores
// the base and the snapshot leaves out the host-derived site name.
func (s *Server) buildLLMsFile(ctx context.Context, base string, set seo.AIFiles, full bool) (llmsResult, error) {
	res := llmsResult{base: base}
	if full {
		body, stats, degraded, err := s.buildLLMsFull(ctx, base, set)
		if err != nil {
			return res, err
		}
		res.body = body
		res.busy = degraded || database.PoolBusyHit(ctx)
		if !res.busy && s.aiFilesState != nil {
			if err := s.aiFilesState.RecordFull(ctx, llmsHash(body, base), stats.Bytes, time.Now().UTC()); err != nil {
				s.logger.Warn("llms-full: record state", "error", err)
			}
		}
		return res, nil
	}
	body, m, err := s.buildLLMsIndex(ctx, base, set)
	if err != nil {
		return res, err
	}
	res.body = body
	res.busy = m.degraded || database.PoolBusyHit(ctx)
	if !res.busy && s.aiFilesState != nil {
		site := m.site
		if site.Name == hostOf(base) {
			site.Name = "" // the fallback name follows the Host header
		}
		snap := llmstxt.SnapshotOf(site, m.sections)
		if err := s.aiFilesState.RecordIndex(ctx, snap, llmsHash(body, base), len(body), m.excluded, time.Now().UTC()); err != nil {
			s.logger.Warn("llms: record state", "error", err)
		}
	}
	return res, nil
}

// llmsHash hashes body with every occurrence of base removed, so the same
// content served under another host hashes the same.
// lockCtx locks mu, giving up with the context's error when ctx ends first.
func lockCtx(ctx context.Context, mu *sync.Mutex) error {
	got := make(chan struct{})
	go func() {
		mu.Lock()
		close(got)
	}()
	select {
	case <-got:
		return nil
	case <-ctx.Done():
		go func() { <-got; mu.Unlock() }() // the lock arrives later: hand it straight back
		return ctx.Err()
	}
}

func llmsHash(body []byte, base string) string {
	if base != "" {
		body = bytes.ReplaceAll(body, []byte(base), nil)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func writeLLMs(w http.ResponseWriter, r *http.Request, body []byte) {
	writeLLMsWith(w, r, body, llmsCacheControl)
}

func writeLLMsWith(w http.ResponseWriter, r *http.Request, body []byte, cacheControl string) {
	h := w.Header()
	h.Set("Content-Type", llmsContentType)
	h.Set("Cache-Control", cacheControl)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// writeLLMsEncoded serves the stored compressed form of a cached file.
func writeLLMsEncoded(w http.ResponseWriter, r *http.Request, enc httpx.Encoding, packed []byte) {
	h := w.Header()
	h.Set("Content-Encoding", string(enc))
	h.Add("Vary", "Accept-Encoding")
	h.Set("Content-Length", strconv.Itoa(len(packed)))
	h.Set("Content-Type", llmsContentType)
	h.Set("Cache-Control", llmsCacheControl)
	if r.Method != http.MethodHead {
		_, _ = w.Write(packed)
	}
}
