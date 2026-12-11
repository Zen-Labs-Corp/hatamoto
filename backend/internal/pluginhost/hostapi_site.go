package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"sync"
	"time"

	"hatamoto.dev/sdk"
)

// site.info answers from any hook, with no permission: the data is public
// site metadata. Inside a run fnPhases still limits it to the transform phase.
func init() { hostFns[sdk.FnSiteInfo] = hostFn{run: fnSiteInfo} }

const siteInfoTTL = 60 * time.Second

// SiteInfoCache holds site.info for calls outside runs for siteInfoTTL, per
// process. Call Invalidate after a site settings save.
type SiteInfoCache struct {
	src SiteSource
	now func() time.Time

	mu  sync.Mutex
	val sdk.SiteInfo
	at  time.Time
	ok  bool
	gen uint64 // bumped by Invalidate so a load in flight is not stored
}

func NewSiteInfoCache(src SiteSource) *SiteInfoCache {
	return &SiteInfoCache{src: src, now: time.Now}
}

// Info reads fresh from the source; runs use it.
func (c *SiteInfoCache) Info(ctx context.Context) (sdk.SiteInfo, error) { return c.src.Info(ctx) }

// Cached serves from the cache, loading on a miss. Errors are never cached.
func (c *SiteInfoCache) Cached(ctx context.Context) (sdk.SiteInfo, error) {
	c.mu.Lock()
	if c.ok && c.now().Sub(c.at) < siteInfoTTL {
		v := cloneSiteInfo(c.val)
		c.mu.Unlock()
		return v, nil
	}
	gen := c.gen
	c.mu.Unlock()

	v, err := c.src.Info(ctx)
	if err != nil {
		return sdk.SiteInfo{}, err
	}
	c.mu.Lock()
	if c.gen == gen {
		c.val, c.at, c.ok = cloneSiteInfo(v), c.now(), true
	}
	c.mu.Unlock()
	return v, nil
}

// Invalidate drops the cached value; the next Cached call reloads.
func (c *SiteInfoCache) Invalidate() {
	c.mu.Lock()
	c.gen++
	c.ok = false
	c.mu.Unlock()
}

func cloneSiteInfo(v sdk.SiteInfo) sdk.SiteInfo {
	v.Locales = slices.Clone(v.Locales)
	v.URLPatterns = slices.Clone(v.URLPatterns)
	return v
}

func fnSiteInfo(ctx context.Context, a *API, _ *callEnv, _ jsontext.Value) (any, error) {
	if a.svc.Site == nil {
		return nil, unavailable("site.info")
	}
	if _, inRun := RunFrom(ctx); !inRun {
		if c, ok := a.svc.Site.(interface {
			Cached(context.Context) (sdk.SiteInfo, error)
		}); ok {
			return c.Cached(ctx)
		}
	}
	return a.svc.Site.Info(ctx)
}
