package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

type countSite struct {
	mu    sync.Mutex
	loads int
	err   error
	gate  chan struct{} // when set, Info blocks until it is closed
	title string
}

func (c *countSite) Info(context.Context) (sdk.SiteInfo, error) {
	c.mu.Lock()
	c.loads++
	err, gate, title := c.err, c.gate, c.title
	c.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return sdk.SiteInfo{}, err
	}
	return sdk.SiteInfo{Title: title, TimeZone: "UTC", Language: "en", Locales: []string{"en"}}, nil
}

func (c *countSite) count() int { c.mu.Lock(); defer c.mu.Unlock(); return c.loads }

func siteCall(t *testing.T, a *API) sdk.CallResponse {
	t.Helper()
	in, _ := jsonx.MarshalPinned(sdk.CallRequest{Fn: sdk.FnSiteInfo, Args: jsontext.Value(`{}`)})
	var resp sdk.CallResponse
	if err := jsonx.UnmarshalPinned(a.Call(context.Background(), "p", in), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func siteCacheRig(t *testing.T, src *countSite) (*API, *SiteInfoCache, *time.Time) {
	t.Helper()
	c := NewSiteInfoCache(src)
	clock := time.Now()
	c.now = func() time.Time { return clock }
	return runAPI(t, Services{Site: c}), c, &clock
}

func TestSiteInfoCachedOutsideRuns(t *testing.T) {
	src := &countSite{title: "T"}
	a, c, clock := siteCacheRig(t, src)
	if resp := siteCall(t, a); !resp.OK {
		t.Fatalf("first call: %+v", resp.Error)
	}
	*clock = clock.Add(59 * time.Second)
	if resp := siteCall(t, a); !resp.OK || src.count() != 1 {
		t.Fatalf("within the TTL: ok=%v loads=%d, want 1", resp.OK, src.count())
	}
	*clock = clock.Add(2 * time.Second)
	siteCall(t, a)
	if src.count() != 2 {
		t.Fatalf("after the TTL: loads=%d, want 2", src.count())
	}
	c.Invalidate()
	siteCall(t, a)
	if src.count() != 3 {
		t.Fatalf("after Invalidate: loads=%d, want 3", src.count())
	}
}

func TestSiteInfoErrorNotCached(t *testing.T) {
	src := &countSite{title: "T", err: errors.New("boom")}
	a, _, _ := siteCacheRig(t, src)
	if resp := siteCall(t, a); resp.OK {
		t.Fatal("source error must fail the call")
	}
	siteCall(t, a)
	if src.count() != 2 {
		t.Fatalf("loads=%d, want 2: errors are not cached", src.count())
	}
}

func TestSiteInfoInvalidateDuringLoad(t *testing.T) {
	src := &countSite{title: "old", gate: make(chan struct{})}
	c := NewSiteInfoCache(src)
	done := make(chan struct{})
	go func() { _, _ = c.Cached(context.Background()); close(done) }()
	for src.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	c.Invalidate()
	close(src.gate)
	<-done
	if _, err := c.Cached(context.Background()); err != nil || src.count() != 2 {
		t.Fatalf("err=%v loads=%d, want a fresh load: the stale value must not be stored", err, src.count())
	}
}

func TestSiteInfoCacheReturnsClones(t *testing.T) {
	src := &countSite{title: "T"}
	c := NewSiteInfoCache(src)
	v, _ := c.Cached(context.Background())
	v.Locales[0] = "zz"
	if w, _ := c.Cached(context.Background()); w.Locales[0] != "en" {
		t.Fatalf("caller mutation leaked into the cache: %v", w.Locales)
	}
}

func TestSiteInfoInRunsNoCache(t *testing.T) {
	src := &countSite{title: "T"}
	a, _, _ := siteCacheRig(t, src)
	for i := 0; i < 2; i++ {
		if _, he := callRun(t, a, newRun(sdk.RunPhaseTransform), sdk.FnSiteInfo, map[string]any{}); he != nil {
			t.Fatal(he)
		}
	}
	if src.count() != 2 {
		t.Fatalf("loads=%d, want 2: no cache inside runs", src.count())
	}
	if _, he := callRun(t, a, newRun(sdk.RunPhaseFetch), sdk.FnSiteInfo, map[string]any{}); he == nil || he.Code != sdk.ErrPhaseDenied {
		t.Fatalf("fetch phase: %v, want phase_denied", he)
	}
}

func TestSiteInfoUnavailable(t *testing.T) {
	resp := siteCall(t, runAPI(t, Services{}))
	if resp.OK || resp.Error.Code != sdk.ErrUnavailable {
		t.Fatalf("no source: %+v", resp)
	}
}

// A new SiteInfo field is a contract change: it needs a line in the contract.
func TestSiteInfoJSONKeysPinned(t *testing.T) {
	raw, err := jsonx.MarshalPinned(sdk.SiteInfo{Title: "t", Tagline: "g", TimeZone: "UTC", Language: "en", Locales: []string{"en"}, URLPatterns: []string{"/x"}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := jsonx.UnmarshalPinned(raw, &m); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range m {
		got = append(got, k)
	}
	slices.Sort(got)
	want := []string{"language", "locales", "tagline", "time_zone", "title", "url_patterns"}
	if !slices.Equal(got, want) {
		t.Fatalf("SiteInfo keys %v, want %v: a new field needs a contract line", got, want)
	}
}

func TestSiteInfoArgsShapeChecked(t *testing.T) {
	a := runAPI(t, Services{Site: &countSite{title: "T"}})
	deep := strings.Repeat(`{"a":`, 40) + "1" + strings.Repeat("}", 40)
	in, _ := jsonx.MarshalPinned(sdk.CallRequest{Fn: sdk.FnSiteInfo, Args: jsontext.Value(deep)})
	var resp sdk.CallResponse
	if err := jsonx.UnmarshalPinned(a.Call(context.Background(), "p", in), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error == nil || resp.Error.Code != sdk.ErrInvalidArgument {
		t.Fatalf("deeply nested args: %+v, want invalid_argument", resp)
	}
}
