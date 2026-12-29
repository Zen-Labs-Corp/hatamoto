package platformimport

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"hatamoto.dev/core/internal/safefetch"
)

// MaxFeedBytes caps a feed fetched from an address (a feed is read whole).
const MaxFeedBytes = 64 << 20

// feedFetchTimeout bounds the whole download.
const feedFetchTimeout = 60 * time.Second

// FetchFeed downloads the feed at addr through the safe fetcher into a temp
// file and returns its path; the caller removes it. Private hosts are refused
// unless allowPrivate is set. A feed over MaxFeedBytes is refused with
// ErrTooLarge.
func FetchFeed(ctx context.Context, addr string, allowPrivate bool) (string, error) {
	client := safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: allowPrivate, Timeout: feedFetchTimeout})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return "", fmt.Errorf("feed address: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch feed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch feed: the site answered %s", resp.Status)
	}
	tmp, err := os.CreateTemp("", "hatamoto-feed-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, MaxFeedBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > MaxFeedBytes {
		err = ErrTooLarge
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("fetch feed: %w", err)
	}
	return tmp.Name(), nil
}
