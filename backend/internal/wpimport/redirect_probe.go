package wpimport

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/safefetch"
)

// probeLimits bounds what the old site is asked.
type probeLimits struct {
	Max, Workers int
	PerRequest   time.Duration
	Total        time.Duration
}

var defaultProbeLimits = probeLimits{Max: maxProbeURLs, Workers: 4, PerRequest: 10 * time.Second, Total: 3 * time.Minute}

func (l probeLimits) withDefaults() probeLimits {
	d := defaultProbeLimits
	if l.Max > 0 {
		d.Max = l.Max
	}
	if l.Workers > 0 {
		d.Workers = l.Workers
	}
	if l.PerRequest > 0 {
		d.PerRequest = l.PerRequest
	}
	if l.Total > 0 {
		d.Total = l.Total
	}
	return d
}

type probeClass int

const (
	probeNotChecked probeClass = iota
	probeRedirect
	probeNotFound
	probeNotImported
	probeUnreachable
)

type probeOutcome struct {
	path     string
	class    probeClass
	code     int
	location string // raw Location of a 301/308
}

// probeRedirects asks the old site where the unresolved internal links went:
// a 301/308 to an imported path becomes a redirect rule. First hop only, one
// host, every request through safefetch. One failing URL never fails the run.
func (r *Runner) probeRedirects(ctx context.Context) error {
	if r.opts.NoProbeRedirects || r.dump == nil || r.dump.Site.URL == "" || len(r.unresolvedOrder) == 0 || (r.st == nil && r.writeRule == nil) {
		return nil
	}
	base, err := url.Parse(r.dump.Site.URL)
	if err != nil || safefetch.CheckScheme(base) != nil {
		return nil
	}
	lim := r.probe.withDefaults()
	paths := r.probePaths(lim.Max)
	if len(paths) == 0 {
		return nil
	}
	client := safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: r.opts.AllowPrivate, Timeout: lim.PerRequest})
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	pctx, cancel := context.WithTimeout(ctx, lim.Total)
	defer cancel()
	jobs := make(chan string)
	out := make(chan probeOutcome)
	var wg sync.WaitGroup
	for range min(lim.Workers, len(paths)) {
		wg.Go(func() {
			for p := range jobs {
				out <- probeOne(pctx, client, base, p, r.unresolvedLinks[p])
			}
		})
	}
	go func() {
		defer close(jobs)
		for _, p := range paths {
			select {
			case jobs <- p:
			case <-pctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(out) }()

	res := r.res.RedirectRules
	if res == nil {
		res = &RedirectRulesResult{}
		r.res.RedirectRules = res
	}
	if res.ByOrigin == nil {
		res.ByOrigin = map[string]int{}
	}
	pr := &ProbeResult{}
	res.Probe = pr
	site := ""
	if r.d != nil && r.d.Site != nil {
		site, _ = r.siteLanguage(ctx)
	}
	done := 0
	for o := range out {
		done++
		switch o.class {
		case probeNotChecked:
			pr.NotChecked++
		case probeUnreachable:
			pr.Unreachable++
		case probeNotFound:
			pr.NotFound++
		case probeNotImported:
			pr.NotImported++
		case probeRedirect:
			if r.addProbedRule(ctx, site, o) {
				pr.Added++
			} else {
				pr.NotImported++
			}
		}
	}
	pr.NotChecked += len(paths) - done // never handed to a worker
	pr.Checked = len(paths) - pr.NotChecked
	r.say("redirect-probe", "%d links checked on the old site: %d redirects added, %d unreachable", pr.Checked, pr.Added, pr.Unreachable)
	return ctx.Err()
}

// probePaths is the unresolved links worth asking about, at most max: not
// already answered by a rule of the file or held by an earlier run.
func (r *Runner) probePaths(max int) []string {
	file := map[string]bool{}
	if f := r.opts.RedirectsFile; f != nil {
		for _, rule := range f.Rules {
			if src, ok := r.ruleSource(rule.Source); ok {
				file[src] = true
			}
		}
	}
	var out []string
	for _, p := range r.unresolvedOrder {
		if _, held := r.heldPaths[p]; held || file[p] {
			continue
		}
		if out = append(out, p); len(out) == max {
			break
		}
	}
	return out
}

// probeOne asks the old site about one path, requesting it as the link wrote it
// (ask, when known): HEAD, then GET when HEAD is not allowed.
func probeOne(ctx context.Context, client *http.Client, base *url.URL, p, ask string) probeOutcome {
	o := probeOutcome{path: p}
	if ctx.Err() != nil {
		return o
	}
	u := *base
	u.Path, u.RawPath, u.RawQuery, u.Fragment = firstNonEmpty(ask, p), "", "", ""
	if safefetch.CheckScheme(&u) != nil {
		o.class = probeUnreachable
		return o
	}
	resp, err := probeRequest(ctx, client, http.MethodHead, u.String())
	if err == nil && (resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented) {
		resp, err = probeRequest(ctx, client, http.MethodGet, u.String())
	}
	if err != nil {
		if ctx.Err() != nil {
			return o // the total deadline, not this URL, ended it
		}
		o.class = probeUnreachable
		return o
	}
	o.code = resp.StatusCode
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusPermanentRedirect:
		o.class, o.location = probeRedirect, resp.Header.Get("Location")
		if l, err := u.Parse(o.location); err == nil && o.location != "" {
			o.location = l.String()
		} else {
			o.class = probeNotImported
		}
	case http.StatusFound, http.StatusTemporaryRedirect:
		o.class = probeNotImported
	default:
		o.class = probeNotFound
	}
	return o
}

// probeRequest sends one request and drops the body unread.
func probeRequest(ctx context.Context, client *http.Client, method, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "hatamoto-importer/1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 0))
	_ = resp.Body.Close()
	return resp, nil
}

// addProbedRule writes the rule for a 301/308 whose target is an imported
// entity or term path; it reports whether a rule was added or updated.
func (r *Runner) addProbedRule(ctx context.Context, site string, o probeOutcome) bool {
	loc, err := url.Parse(o.location)
	if err != nil || (loc.Host != "" && !r.hosts[strings.ToLower(loc.Hostname())]) {
		return false
	}
	target := ""
	if ref, ok := r.entityFor(site, loc.Path, loc.Query()); ok && ref.Path != "" {
		target = r.publicPath(ref.Path)
	} else if np, ok := r.termPaths[normPath(loc.Path)]; ok {
		target = r.publicPath(np)
	}
	if target == "" || normPath(target) == o.path || !redirect.SafeLocation(target, true) {
		return false
	}
	rule := RedirectRule{Source: o.path, Target: target, Code: o.code, Enabled: true, Origin: OriginOldSite}
	write := r.upsertRule
	if r.writeRule != nil {
		write = r.writeRule
	}
	outcome, err := write(ctx, rule, o.path, target)
	if err != nil || (outcome != outcomeAdded && outcome != outcomeUpdated) {
		return false
	}
	res := r.res.RedirectRules
	res.Added++
	res.ByOrigin[OriginOldSite]++
	return true
}
