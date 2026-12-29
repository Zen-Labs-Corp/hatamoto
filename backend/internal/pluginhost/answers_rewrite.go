package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/core/internal/wasmhost"
	"hatamoto.dev/sdk"
)

// RewriteCallBudget bounds one Rewrite call as a whole: the slot wait (2 s) and
// a cold start (5 s) on top of the largest hook timeout (45 s). A caller that
// sets its own deadline should allow at least this long.
const RewriteCallBudget = time.Duration(sdk.MaxRewriteTimeoutMS)*time.Millisecond + 7*time.Second

var (
	// ErrNoRewriteSource means there is not exactly one rewrite provider.
	ErrNoRewriteSource = errors.New("answers.rewrite: no single rewrite provider")
	// ErrRewriteFailed means the provider did not give a usable answer.
	ErrRewriteFailed = errors.New("answers.rewrite: the rewrite plugin did not answer")
	// ErrRewriteInput means the sentences are outside the limits.
	ErrRewriteInput = errors.New("answers.rewrite: input outside the limits")
)

// RewriteSourceInfo identifies the site's rewrite provider.
type RewriteSourceInfo struct {
	Plugin string // manifest name
	SDK    string // manifest sdk range
}

// RewriteSource returns the rewrite provider and how many loaded plugins
// qualify: rewrite_provider set and the answers.rewrite filter registered,
// which needs the permission grant and the export. info is valid only when
// n == 1; with two, there is no source.
func (r *Runtime) RewriteSource() (info RewriteSourceInfo, n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.statuses {
		if s.Loaded && s.Manifest.RewriteProvider && slices.Contains(s.Hooks, sdk.AnswersRewriteF.Name) {
			info = RewriteSourceInfo{Plugin: s.Name, SDK: s.Manifest.SDK}
			n++
		}
	}
	return info, n
}

// RewriteUngranted names a loaded rewrite provider whose answers.rewrite filter
// is not registered, which is the state before the owner grants the permission.
// It is "" when there is none.
func (r *Runtime) RewriteUngranted() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.statuses {
		if s.Loaded && s.Manifest.RewriteProvider && !slices.Contains(s.Hooks, sdk.AnswersRewriteF.Name) {
			return s.Name
		}
	}
	return ""
}

// Rewrite asks the plugin named plugin, the one the user was shown, for better
// wording of in.Sentences. It calls only that plugin's filter, never the engine
// chain, and only while it is still the single rewrite provider: otherwise it
// is ErrNoRewriteSource and nothing is called. It fails closed: an error, trap,
// timeout, open breaker, malformed, empty or oversize answer is
// ErrRewriteFailed and no rewrites. Input outside the limits is
// ErrRewriteInput and calls no plugin. The texts returned are cleaned plain
// text, not escaped: whoever inserts them escapes them.
func (r *Runtime) Rewrite(ctx context.Context, plugin string, in sdk.AnswersRewriteValue) (out []sdk.RewriteText, err error) {
	if !validRewriteInput(in) {
		return nil, ErrRewriteInput
	}
	info, n := r.RewriteSource()
	if n != 1 || info.Plugin != plugin || r.engine.FilterCount(sdk.AnswersRewriteF.Name) != 1 {
		return nil, ErrNoRewriteSource
	}
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("answers.rewrite: panicked", "plugin", plugin, "hook", sdk.AnswersRewriteF.Name, "panic", p)
			out, err = nil, fmt.Errorf("%w: panic", ErrRewriteFailed)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, RewriteCallBudget)
	defer cancel()
	in.Rewrites = nil
	call := r.answersRewriteFilter(sdk.Manifest{Name: plugin}, r.filter(plugin, sdk.AnswersRewriteF.Export()))
	res, err := call(ctx, in)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		class, cause := rewriteFailureClass(err)
		r.log.Warn("answers.rewrite: failed", "plugin", plugin, "hook", sdk.AnswersRewriteF.Name, "class", class)
		return nil, fmt.Errorf("%w: %w", ErrRewriteFailed, cause)
	}
	got, ok := res.(sdk.AnswersRewriteValue)
	if !ok || len(got.Rewrites) == 0 {
		return nil, fmt.Errorf("%w: no rewrites", ErrRewriteFailed)
	}
	return got.Rewrites, nil
}

// errRewritePlugin is the cause of every failure that has no class of its own.
var errRewritePlugin = errors.New("plugin failed")

// rewriteFailureClass names why a call failed in a fixed word and as a
// sentinel callers can test with errors.Is (wasmhost.ErrCircuitOpen,
// wasmhost.ErrSaturated, context.Canceled, context.DeadlineExceeded,
// wasmhost.ErrOutputTooLarge). A plugin's own error text can carry the
// sentences it was sent (an upstream API echoing its input), so the text
// itself never reaches a log or a returned error.
func rewriteFailureClass(err error) (class string, cause error) {
	switch {
	case errors.Is(err, wasmhost.ErrCircuitOpen):
		return "circuit open", wasmhost.ErrCircuitOpen
	case errors.Is(err, wasmhost.ErrSaturated):
		return "saturated", wasmhost.ErrSaturated
	case errors.Is(err, context.Canceled):
		return "canceled", context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", context.DeadlineExceeded
	case errors.Is(err, wasmhost.ErrOutputTooLarge):
		return "output too large", wasmhost.ErrOutputTooLarge
	}
	return "plugin failed", errRewritePlugin
}

// validRewriteInput reports whether in is within the sdk.MaxRewrite* limits
// with non-empty, unique ids.
func validRewriteInput(in sdk.AnswersRewriteValue) bool {
	if n := len(in.Sentences); n < 1 || n > sdk.MaxRewriteSentences {
		return false
	}
	seen := make(map[string]bool, len(in.Sentences))
	for _, s := range in.Sentences {
		if s.ID == "" || seen[s.ID] || len(s.Text) < 1 || len(s.Text) > sdk.MaxRewriteSentenceBytes {
			return false
		}
		seen[s.ID] = true
	}
	return true
}

// answersRewriteFilter is the answers.rewrite adapter for the provider. The
// plugin sees only the locale and the sentences; from its answer only rewrites
// for a sent id are taken (the first per id), cleaned to plain text. A rewrite
// over sdk.MaxRewriteTextBytes, or an answer without a usable rewrite, is an
// error. It is wired in register and not through hookFilter, so a failure never
// marks a page degraded.
func (r *Runtime) answersRewriteFilter(m sdk.Manifest, generic func(context.Context, any) (any, error)) func(context.Context, any) (any, error) {
	return func(ctx context.Context, v any) (any, error) {
		in, ok := v.(sdk.AnswersRewriteValue)
		if !ok {
			return v, fmt.Errorf("answers.rewrite: payload %T", v)
		}
		send := sdk.AnswersRewriteValue{Locale: in.Locale, Sentences: make([]sdk.RewriteSentence, len(in.Sentences))}
		for i, s := range in.Sentences {
			send.Sentences[i] = sdk.RewriteSentence{ID: s.ID, Text: s.Text, Reason: s.Reason, Phrase: s.Phrase}
		}
		res, err := generic(ctx, send)
		if err != nil {
			return v, err
		}
		got, ok := res.(sdk.AnswersRewriteValue)
		if !ok {
			return v, fmt.Errorf("answers.rewrite: %s returned %T", m.Name, res)
		}
		first := make(map[string]string, len(got.Rewrites))
		for _, rw := range got.Rewrites {
			if len(rw.Text) > sdk.MaxRewriteTextBytes {
				return v, fmt.Errorf("answers.rewrite: %s returned a rewrite over %d bytes", m.Name, sdk.MaxRewriteTextBytes)
			}
			if _, dup := first[rw.ID]; !dup {
				first[rw.ID] = rw.Text
			}
		}
		var kept []sdk.RewriteText
		for _, s := range send.Sentences {
			raw, ok := first[s.ID]
			if !ok {
				continue
			}
			text := cleanRewriteText(raw)
			if text == "" || text == s.Text || text == cleanRewriteText(s.Text) {
				continue
			}
			kept = append(kept, sdk.RewriteText{ID: s.ID, Text: text})
		}
		if len(kept) == 0 {
			return v, fmt.Errorf("answers.rewrite: %s returned no usable rewrite", m.Name)
		}
		in.Rewrites = kept
		return in, nil
	}
}

// cleanRewriteText makes s valid UTF-8 plain text on one line: control
// and format characters (bidi controls, zero-width) are dropped (line breaks
// and tabs count as spaces) and runs of whitespace collapse to one space. The
// zero-width non-joiner and joiner stay: spelling in Persian and Indic scripts
// and emoji sequences need them. Markup is left as it is.
func cleanRewriteText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '\u200C' || r == '\u200D':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.Join(strings.Fields(s), " ")
}
