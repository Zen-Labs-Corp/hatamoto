package historyrestore

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
)

// termPlanner restores a term as one changeset item.
type termPlanner struct{}

// redirectPlanner restores a redirect as one changeset item.
type redirectPlanner struct{}

type termSnap struct {
	Kind        string         `json:"kind"`
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	ParentID    *uuid.UUID     `json:"parent_id"`
	Locale      string         `json:"locale"`
	SEO         jsontext.Value `json:"seo"`
	SortOrder   int            `json:"sort_order"`
}

func (a termSnap) payload() changeset.TermPayload {
	return changeset.TermPayload{Kind: a.Kind, Slug: a.Slug, Name: a.Name, Description: a.Description,
		ParentID: a.ParentID, Locale: a.Locale, SEO: a.SEO}
}

func (termPlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, live, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	var was, now termSnap
	if err := unmarshal(target.Snapshot, &was); err != nil {
		return nil, fmt.Errorf("failed to decode the term: %w", err)
	}
	if err := unmarshal(live.Snapshot, &now); err != nil {
		return nil, fmt.Errorf("failed to decode the live term: %w", err)
	}
	p := &Preview{scope: conflictScope{kind: history.KindTerm, object: t.Object, base: target.Snapshot}}
	if was.ParentID != nil {
		_, err := s.History.AsOf(ctx, history.KindTerm, was.ParentID.String(), liveInstant())
		switch {
		case errors.Is(err, history.ErrNotFound):
			was.ParentID = nil
			p.LeftOut = append(p.LeftOut, "parent term")
		case err != nil:
			return nil, fmt.Errorf("failed to read the parent term: %w", err)
		}
	}
	if was.SortOrder != now.SortOrder {
		p.NotRestored = append(p.NotRestored, "sort order")
	}
	restored, err := jsonx.Marshal(was.payload())
	if err != nil {
		return nil, fmt.Errorf("failed to encode the term: %w", err)
	}
	current, err := jsonx.Marshal(now.payload())
	if err != nil {
		return nil, fmt.Errorf("failed to encode the live term: %w", err)
	}
	if bytes.Equal(restored, current) {
		return p, nil
	}
	return p, s.addItem(ctx, p, "term", changeset.KindTerm, t.Object, restored, current)
}

func (termPlanner) apply(ctx context.Context, s *Service, p *Preview, req Request) (Result, error) {
	return s.applyChangeset(ctx, p, req)
}

type redirectSnap struct {
	SourcePath string `json:"source_path"`
	TargetURL  string `json:"target_url"`
	StatusCode int    `json:"status_code"`
	IsActive   bool   `json:"is_active"`
}

func (a redirectSnap) payload() changeset.RedirectPayload {
	return changeset.RedirectPayload{SourcePath: a.SourcePath, Target: a.TargetURL, Status: a.StatusCode}
}

func (redirectPlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, live, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	var was, now redirectSnap
	if err := unmarshal(target.Snapshot, &was); err != nil {
		return nil, fmt.Errorf("failed to decode the redirect: %w", err)
	}
	if err := unmarshal(live.Snapshot, &now); err != nil {
		return nil, fmt.Errorf("failed to decode the live redirect: %w", err)
	}
	p := &Preview{scope: conflictScope{kind: history.KindRedirect, object: t.Object, base: target.Snapshot}}
	if was.IsActive != now.IsActive {
		p.NotRestored = append(p.NotRestored, "switched on or off")
	}
	restored, err := jsonx.Marshal(was.payload())
	if err != nil {
		return nil, fmt.Errorf("failed to encode the redirect: %w", err)
	}
	current, err := jsonx.Marshal(now.payload())
	if err != nil {
		return nil, fmt.Errorf("failed to encode the live redirect: %w", err)
	}
	if bytes.Equal(restored, current) {
		return p, nil
	}
	return p, s.addItem(ctx, p, "redirect", changeset.KindRedirect, t.Object, restored, current)
}

func (redirectPlanner) apply(ctx context.Context, s *Service, p *Preview, req Request) (Result, error) {
	return s.applyChangeset(ctx, p, req)
}

// addItem appends the single upsert item of a whole-object kind.
func (s *Service) addItem(ctx context.Context, p *Preview, key string, kind changeset.Kind, object string, restored, live jsontext.Value) error {
	token, err := s.Engine.LiveToken(ctx, kind, object)
	if err != nil {
		return fmt.Errorf("failed to read the live %s: %w", key, err)
	}
	p.Items = append(p.Items, Item{Key: key, Label: key, Live: live, Restored: restored, Token: token,
		CS: &changeset.BranchItem{Kind: kind, Op: changeset.OpUpsert, TargetID: object, Payload: restored}})
	return nil
}
