package wpimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/urlpattern"
)

// Outcomes of upsertRule that count as work done; any other outcome is the
// reason the rule was left alone.
const (
	outcomeAdded     = "added"
	outcomeUpdated   = "updated"
	outcomeUnchanged = "unchanged"
)

// ruleHash fingerprints what the importer wrote for a rule. The id map keeps
// it, so a later run can tell an owner's edit (the row no longer matches) from
// its own work without comparing timestamps.
func ruleHash(target string, code int, active bool) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%t", target, code, active))
	return hex.EncodeToString(sum[:])[:16]
}

// ruleSource turns a rule's source into the normalised path it shadows. A
// source on another host cannot be answered here, so it reports false.
func (r *Runner) ruleSource(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	if u.Host != "" && !r.hosts[strings.ToLower(u.Hostname())] {
		return "", false
	}
	return redirect.Normalise(u.Path), true
}

// loadSlash reads the site's trailing-slash setting. The import may have just
// turned it on (settings step), so it is read when redirects are written.
func (r *Runner) loadSlash(ctx context.Context) {
	if r.d == nil || r.d.Site == nil {
		return
	}
	if c, err := r.d.Site.Get(ctx); err == nil {
		r.slash = c.TrailingSlash()
	}
}

// publicPath is the address a page of this site answers at: with the
// trailing slash when the setting is on. A redirect to the other form would
// answer with a second 301.
func (r *Runner) publicPath(p string) string {
	return urlpattern.PublicPath(p, r.slash)
}

// mapTarget maps a rule target to where the content lives now: an old-site URL
// goes through the imported entities and term paths, an unknown old path is
// kept as it is, and an address on another host stays absolute.
func (r *Runner) mapTarget(site, raw string) (string, bool) {
	t, ok := r.mapTargetRaw(site, raw)
	if !ok || !redirect.SafeLocation(t, true) {
		return "", false // e.g. /%2Fevil.example decodes to //evil.example
	}
	return t, true
}

func (r *Runner) mapTargetRaw(site, raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Host == "" && !strings.HasPrefix(u.Path, "/")) {
		return "", false
	}
	if u.Host != "" && !r.hosts[strings.ToLower(u.Hostname())] {
		return u.String(), true
	}
	if ref, ok := r.entityFor(site, u.Path, u.Query()); ok && ref.Path != "" {
		return r.publicPath(ref.Path), true
	}
	if np, ok := r.termPaths[normPath(u.Path)]; ok {
		return r.publicPath(np), true
	}
	p := u.Path
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p, true
}

// prepareRedirectRules decides which paths a rule holds before any page is
// written, so the content step can import a colliding page as a draft. Rules
// the owner deleted or switched off hold nothing, and active rules of earlier
// runs keep holding even when this run has no file (a resume or a re-run must
// not publish a page that a rule shadows).
func (r *Runner) prepareRedirectRules(ctx context.Context) error {
	r.heldPaths = map[string]string{}
	r.loadSlash(ctx)
	if r.st == nil {
		return nil
	}
	if err := r.loadOwnerChoices(ctx); err != nil {
		return err
	}
	if f := r.opts.RedirectsFile; f != nil {
		site, err := r.siteLanguage(ctx)
		if err != nil {
			return err
		}
		for _, rule := range f.Rules {
			src, ok := r.ruleSource(rule.Source)
			if !rule.Enabled || !ok || !r.ruleCanAnswer(site, rule, src) {
				continue
			}
			id, stored, found, err := r.st.LookupWithHash(ctx, KindRedirectRule, src)
			if err != nil {
				return err
			}
			if found {
				// The owner's deleted or edited row holds nothing; a row this
				// import switched off is switched on again by the upsert, so
				// the rule is about to answer here.
				rd, err := r.d.Redirects.GetRedirect(ctx, id)
				if err != nil || rd.SourcePath != src || (!rd.IsActive && ruleHash(rd.TargetURL, rd.StatusCode, rd.IsActive) != stored) {
					continue
				}
			} else {
				// An inactive row this import does not own keeps the rule out of
				// the way, so nothing answers here and the page is not held. An
				// active owner row answers, so the page stays held behind it.
				if off, err := r.inactiveRowAt(ctx, src); err != nil {
					return err
				} else if off {
					continue
				}
			}
			r.heldPaths[src] = rule.Target
		}
	}
	stored, err := r.st.All(ctx, KindRedirectRule)
	if err != nil {
		return err
	}
	for src, id := range stored {
		if _, ok := r.heldPaths[src]; ok {
			continue
		}
		if rd, err := r.d.Redirects.GetRedirect(ctx, id); err == nil && rd.IsActive && rd.SourcePath == src {
			r.heldPaths[src] = rd.TargetURL
		}
	}
	return nil
}

// ruleCanAnswer runs the checks of applyRule that need no write: a rule whose
// target is unsafe or points back at its own source never gets an active row,
// so it must not hold the page.
func (r *Runner) ruleCanAnswer(site string, rule RedirectRule, src string) bool {
	target, ok := r.mapTarget(site, rule.Target)
	if !ok {
		return false
	}
	if normPath(target) == src {
		return false
	}
	// Before the content step the pages are not mapped yet: a target that only
	// names the source on the old host (or without it) is the same place.
	if !strings.ContainsAny(rule.Target, "?#") {
		if self, ok := r.ruleSource(rule.Target); ok && self == src {
			return false
		}
	}
	return true
}

// inactiveRowAt reports whether an inactive redirect has this source path.
func (r *Runner) inactiveRowAt(ctx context.Context, src string) (bool, error) {
	list, _, err := r.d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: src, PerPage: 50})
	if err != nil {
		return false, err
	}
	for _, rd := range list {
		if rd.SourcePath == src && !rd.IsActive {
			return true, nil
		}
	}
	return false, nil
}

// holdForRule makes a page a draft when an active rule answers at its old
// path: the rule wins, and a published page behind a redirect would be
// unreachable. The entity import overwrites the status on every run, so this
// holds on re-runs too.
func (r *Runner) holdForRule(it *Item, ii *entity.ImportItem) {
	p := normPath(pathOf(it.Link))
	if _, held := r.heldPaths[p]; !held {
		return
	}
	if ii.Status != entity.StatusPublished && ii.Status != entity.StatusScheduled {
		return
	}
	orig := ii.Status
	ii.Status = entity.StatusDraft
	if r.keptDrafts == nil {
		r.keptDrafts = map[string]string{}
	}
	r.keptDrafts[it.ID] = p
	if r.keptStatus == nil {
		r.keptStatus = map[string]entity.EntityStatus{}
	}
	r.keptStatus[it.ID] = orig
}

// importRedirectRules writes the rules of the file as redirects. One bad rule
// never fails the run: it lands in the skipped list with its reason.
func (r *Runner) importRedirectRules(ctx context.Context) error {
	f := r.opts.RedirectsFile
	if r.st == nil || (f == nil && len(r.keptDrafts) == 0) {
		return nil
	}
	res := &RedirectRulesResult{ByOrigin: map[string]int{}}
	r.res.RedirectRules = res
	r.loadSlash(ctx)
	site, err := r.siteLanguage(ctx)
	if err != nil {
		return err
	}
	if f != nil {
		res.Skipped = append(res.Skipped, f.Skipped...)
		res.OverLimit = f.OverLimit
		if f.UnknownShape > 0 {
			res.UnknownShape = map[string]int{f.Origin: f.UnknownShape}
		}
		for _, rule := range f.Rules {
			r.applyRule(ctx, site, rule)
		}
	}
	r.releaseUnanswered(ctx)
	for id, p := range r.keptDrafts {
		if info, ok := r.infos[id]; ok && info.ent != nil {
			target, _ := r.mapTarget(site, r.heldPaths[p])
			res.KeptDrafts = append(res.KeptDrafts, KeptDraft{Path: p, Target: target, EntityID: info.ent.ID})
		}
	}
	sort.Slice(res.KeptDrafts, func(i, j int) bool { return res.KeptDrafts[i].Path < res.KeptDrafts[j].Path })
	r.say("redirect-rules", "%d added, %d updated, %d unchanged, %d skipped", res.Added, res.Updated, res.Unchanged, len(res.Skipped))
	return nil
}

// releaseUnanswered gives a page back its status when no active redirect
// answers at the path it was held for: a draft behind nothing is a 404.
func (r *Runner) releaseUnanswered(ctx context.Context) {
	for id, p := range r.keptDrafts {
		if r.d.Redirects.Peek(ctx, p) != nil {
			continue
		}
		info, ok := r.infos[id]
		if !ok || info.ent == nil {
			continue
		}
		if _, err := r.d.Entities.UpdateEntityStatus(ctx, info.ent.ID, nil, r.keptStatus[id]); err != nil {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s is a draft but no redirect answers there: %v", p, err))
			continue
		}
		delete(r.keptDrafts, id)
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s: no redirect was written for the rule that held this page, so it was published as in WordPress", p))
	}
}

// applyRule maps one rule and writes it, counting the outcome.
func (r *Runner) applyRule(ctx context.Context, site string, rule RedirectRule) {
	res := r.res.RedirectRules
	skip := func(reason string) {
		res.Skipped = append(res.Skipped, RedirectSkip{Source: rule.Source, Target: rule.Target, Reason: reason})
	}
	src, ok := r.ruleSource(rule.Source)
	if !ok {
		skip(SkipOtherHost)
		return
	}
	target, ok := r.mapTarget(site, rule.Target)
	if !ok {
		skip(SkipUnsafeTarget)
		return
	}
	if normPath(target) == src {
		skip(SkipSelf)
		return
	}
	outcome, err := r.upsertRule(ctx, rule, src, target)
	if err != nil {
		skip(err.Error())
		return
	}
	switch outcome {
	case outcomeAdded:
		res.Added++
	case outcomeUpdated:
		res.Updated++
	case outcomeUnchanged:
		res.Unchanged++
	default:
		skip(outcome)
		return
	}
	res.ByOrigin[rule.Origin]++
	if r.externalTarget(target) {
		res.External = append(res.External, RedirectTarget{Source: rule.Source, Target: target})
	}
}

// externalTarget reports whether a mapped target is an absolute URL on a host
// that is not the imported site.
func (r *Runner) externalTarget(t string) bool {
	u, err := url.Parse(t)
	return err == nil && u.Host != "" && !r.hosts[strings.ToLower(u.Hostname())]
}

// upsertRule makes the redirect at source match the rule, once. It writes only
// rows this import owns and still finds as it left them: a row the owner
// changed, deleted or wrote themselves is left alone and reported. The result is
// an outcome constant, or the reason the rule was left alone.
func (r *Runner) upsertRule(ctx context.Context, rule RedirectRule, source, target string) (string, error) {
	desired := ruleHash(target, rule.Code, rule.Enabled)
	id, stored, found, err := r.st.LookupWithHash(ctx, KindRedirectRule, source)
	if err != nil {
		return "", err
	}
	if found {
		rd, err := r.d.Redirects.GetRedirect(ctx, id)
		if errors.Is(err, redirect.ErrRedirectNotFound) {
			return KeptDeleted, nil
		}
		if err != nil {
			return "", err
		}
		if rd.SourcePath != source || ruleHash(rd.TargetURL, rd.StatusCode, rd.IsActive) != stored {
			return KeptEdited, nil
		}
		if desired == stored {
			return outcomeUnchanged, nil
		}
		if _, err := r.d.Redirects.UpdateRedirect(ctx, id, &redirect.UpdateRedirectInput{TargetURL: &target, StatusCode: &rule.Code, IsActive: &rule.Enabled}); err != nil {
			return "", err
		}
		r.ledger(ctx, LedgerEntry{Kind: LedgerRedirect, Target: id.String(), Action: ActionChanged, Label: source})
		return outcomeUpdated, r.st.Put(ctx, r.run.ID, KindRedirectRule, source, id, desired)
	}
	live, err := r.livePathSet(ctx)
	if err != nil {
		return "", err
	}
	if _, ok := live[source]; ok {
		return SkipPagePublished, nil
	}
	rd, err := r.d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{
		SourcePath: source, TargetURL: target, StatusCode: rule.Code, SourceTag: redirect.ImportTag, Inactive: !rule.Enabled,
	})
	if errors.Is(err, redirect.ErrDuplicateSourcePath) {
		return KeptOwner, nil
	}
	if err != nil {
		return "", err
	}
	r.ledger(ctx, LedgerEntry{Kind: LedgerRedirect, Target: rd.ID.String(), Action: ActionCreated, Label: source})
	return outcomeAdded, r.st.Put(ctx, r.run.ID, KindRedirectRule, source, rd.ID, desired)
}

// livePathSet is livePaths, read once per run: pages do not change while the
// rules are written.
func (r *Runner) livePathSet(ctx context.Context) (map[string]uuid.UUID, error) {
	if r.live == nil {
		live, err := r.livePaths(ctx)
		if err != nil {
			return nil, err
		}
		r.live = live
	}
	return r.live, nil
}
