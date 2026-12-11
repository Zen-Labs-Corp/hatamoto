package server

import (
	"context"
	"testing"

	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/sdk"
)

type siteInfoCounter struct{ loads int }

func (c *siteInfoCounter) Info(context.Context) (sdk.SiteInfo, error) {
	c.loads++
	return sdk.SiteInfo{Title: "T"}, nil
}

func TestInvalidateSiteSettingsClearsPluginSiteInfo(t *testing.T) {
	src := &siteInfoCounter{}
	c := pluginhost.NewSiteInfoCache(src)
	s := &Server{pluginSiteInfo: c}
	ctx := context.Background()
	_, _ = c.Cached(ctx)
	_, _ = c.Cached(ctx)
	if src.loads != 1 {
		t.Fatalf("loads=%d, want 1", src.loads)
	}
	s.invalidateSiteSettings(ctx)
	_, _ = c.Cached(ctx)
	if src.loads != 2 {
		t.Fatalf("loads=%d after a settings save, want 2", src.loads)
	}
}
