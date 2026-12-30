package platformimport

import (
	"context"
	"testing"
)

func TestFetchFeedRefusesBadAddress(t *testing.T) {
	for _, addr := range []string{"file:///etc/passwd", "ftp://example.com/feed", "http://user:pw@example.com/feed", "https:///feed", "://bad"} {
		if p, err := FetchFeed(context.Background(), addr, true); err == nil {
			t.Errorf("FetchFeed(%q) accepted, wrote %s", addr, p)
		}
	}
}
