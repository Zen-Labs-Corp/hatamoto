package wpimport

import (
	"context"
	"fmt"
	"time"
)

// redirectCacheWait outlasts the time a running site keeps its redirects in
// memory (redirect.cacheTTL, one minute).
const redirectCacheWait = 65 * time.Second

// WaitForRedirects returns an HTTPProber.Again that says why it waits and then
// waits until the running site has read the redirects of this import.
func WaitForRedirects(say func(string)) func(ctx context.Context, failed int) error {
	return func(ctx context.Context, failed int) error {
		say(fmt.Sprintf("%s not found yet: a running site reads new redirects once a minute, so they are asked for again in %d seconds",
			plural(failed, "address was", "addresses were"), int(redirectCacheWait.Seconds())))
		return sleepCtx(ctx, redirectCacheWait)
	}
}

// askAgain checks the failed addresses of res once more when the prober talks
// to a running site. The import wrote its redirects from another process, and
// that site answers 404 at the old addresses until it reads them.
func (res *AuditResult) askAgain(ctx context.Context, siteURL string, p Prober) {
	hp, ok := p.(HTTPProber)
	if !ok || hp.Again == nil {
		return
	}
	var urls []string
	for _, f := range res.Failures {
		if f.Status != 0 { // 0: the site did not answer at all
			urls = append(urls, f.URL)
		}
	}
	if len(urls) == 0 || hp.Again(ctx, len(urls)) != nil {
		return
	}
	hp.Again = nil
	second := Audit(ctx, siteURL, urls, hp)
	still := map[string]AuditFailure{}
	for _, f := range second.Failures {
		still[f.URL] = f
	}
	kept := res.Failures[:0]
	for _, f := range res.Failures {
		if f.Status != 0 {
			var failed bool
			if f, failed = still[f.URL]; !failed {
				continue
			}
		}
		kept = append(kept, f)
	}
	res.Failures = kept
	res.OK += second.OK
	res.Redirected += second.Redirected
}
