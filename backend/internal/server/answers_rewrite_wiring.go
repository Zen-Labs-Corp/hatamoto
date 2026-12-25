package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/wasmhost"
	"hatamoto.dev/sdk"
)

// rewriteRuntime is the part of the plugin runtime the Answers draft needs.
type rewriteRuntime interface {
	RewriteSource() (pluginhost.RewriteSourceInfo, int)
	RewriteUngranted() string
	Rewrite(ctx context.Context, plugin string, in sdk.AnswersRewriteValue) ([]sdk.RewriteText, error)
}

// answerDrafts is the admin's rewrite source for "Make a draft" (ADR 0019): the
// one rewrite plugin of the runtime, and the changeset engine that stages its
// wording as a suggested edit.
type answerDrafts struct {
	rt      rewriteRuntime
	eng     *changeset.Engine
	schemas interface {
		GetSchema(ctx context.Context, id uuid.UUID) (*entity.EntitySchema, error)
	}
	log *slog.Logger
	// inflight holds the entries a press is working on. It is per process (ADR
	// 0019 N4): across instances the open-suggestion index still allows at most
	// one open suggestion, at the cost of one extra plugin call.
	inflight sync.Map
}

func (d *answerDrafts) Source() (string, int) {
	info, n := d.rt.RewriteSource()
	return info.Plugin, n
}

func (d *answerDrafts) Ungranted() string { return d.rt.RewriteUngranted() }

func (d *answerDrafts) OpenDraft(ctx context.Context, plugin string, entry uuid.UUID) (admin.AnswerOpenDraft, bool, error) {
	id, expires, ok, err := d.eng.OpenSuggestion(ctx, plugin, entry.String())
	if err != nil || !ok {
		return admin.AnswerOpenDraft{}, false, err
	}
	return admin.AnswerOpenDraft{ChangesetID: id, ExpiresAt: expires}, true, nil
}

func (d *answerDrafts) Rewrite(ctx context.Context, plugin string, in sdk.AnswersRewriteValue) ([]sdk.RewriteText, error) {
	out, err := d.rt.Rewrite(ctx, plugin, in)
	if err != nil {
		mapped := mapRewriteErr(err)
		// Only the class is logged: the error text can quote the sentences.
		d.log.Warn("answers draft: rewrite failed", "plugin", plugin, "class", mapped.Error())
		return nil, mapped
	}
	return out, nil
}

func (d *answerDrafts) StageDraft(ctx context.Context, plugin string, e *entity.Entity, attr, body string) (int64, error) {
	sc := e.Schema
	if sc == nil {
		var err error
		if sc, err = d.schemas.GetSchema(ctx, e.SchemaID); err != nil {
			return 0, fmt.Errorf("failed to read the schema: %w", err)
		}
	}
	payload, err := jsonx.Marshal(map[string]any{"schema": sc.Slug, "attributes": map[string]any{attr: body}, "fields": []string{attr}})
	if err != nil {
		return 0, err
	}
	id, err := d.eng.SuggestOnBehalf(ctx, plugin, changeset.Item{
		Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: e.ID.String(), Suggested: true, Payload: payload,
	})
	switch {
	case errors.Is(err, changeset.ErrSuggestionOpen):
		return 0, admin.ErrAnswerDraftOpen
	case errors.Is(err, changeset.ErrSuggestOwn):
		return 0, admin.ErrAnswerDraftOwn
	}
	return id, err
}

func (d *answerDrafts) Begin(entry uuid.UUID) (func(), bool) {
	if _, held := d.inflight.LoadOrStore(entry, struct{}{}); held {
		return nil, false
	}
	return func() { d.inflight.Delete(entry) }, true
}

// mapRewriteErr maps the runtime's failure causes onto the admin's errors. The
// result never carries the original text.
func mapRewriteErr(err error) error {
	switch {
	case errors.Is(err, pluginhost.ErrNoRewriteSource):
		return admin.ErrAnswerNoSource
	case errors.Is(err, context.DeadlineExceeded):
		return admin.ErrAnswerRewriteTimeout
	case errors.Is(err, wasmhost.ErrCircuitOpen):
		return admin.ErrAnswerRewritePaused
	case errors.Is(err, wasmhost.ErrSaturated):
		return admin.ErrAnswerRewriteBusy
	}
	return admin.ErrAnswerRewriteFailed
}
