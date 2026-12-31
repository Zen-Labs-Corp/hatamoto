package historyrestore

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

// SchemaRestorer is the part of entity.Service the schema planner uses.
type SchemaRestorer interface {
	GetSchema(ctx context.Context, id uuid.UUID) (*entity.EntitySchema, error)
	CheckRestoreFields(live *entity.EntitySchema, fields jsontext.Value) error
	RestoreSchemaFields(ctx context.Context, id uuid.UUID, fields jsontext.Value, base time.Time) (*entity.EntitySchema, error)
}

// MediaRestorer is the part of media.Service the media planner uses.
type MediaRestorer interface {
	Get(ctx context.Context, id uuid.UUID) (*media.Media, error)
	MetaChanged(ctx context.Context)
}

// directWrite is what a direct restore writes, decided by the plan.
type directWrite struct {
	id     uuid.UUID
	base   time.Time      // the updated_at the plan saw
	fields jsontext.Value // entity_schema: the field definitions
	meta   media.Meta     // media_meta: the four details
}

// schemaPlanner restores the field definitions of a content type, never its entries (N2, A4).
type schemaPlanner struct{}

// mediaPlanner restores alt text, caption, credit, never a file column or the folder: moving
// a file between the private and public stores is the media service's job.
type mediaPlanner struct{}

const schemaKey = "fields"

func (schemaPlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, _, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	id, err := uuid.Parse(t.Object)
	if err != nil {
		return nil, ErrNotRestorable
	}
	var was struct {
		Schema jsontext.Value `json:"schema"`
	}
	if err := unmarshal(target.Snapshot, &was); err != nil {
		return nil, fmt.Errorf("failed to decode the content type: %w", err)
	}
	live, err := s.Schemas.GetSchema(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to read the content type: %w", err)
	}
	p := &Preview{scope: conflictScope{kind: history.KindEntitySchema, object: t.Object, base: target.Snapshot,
		touches: func(_ string, prev, cur jsontext.Value) bool {
			var a, b struct {
				Schema jsontext.Value `json:"schema"`
			}
			_ = unmarshal(prev, &a)
			_ = unmarshal(cur, &b)
			return !sameValue(a.Schema, b.Schema)
		}},
		direct: directWrite{id: id, base: live.UpdatedAt, fields: was.Schema}}
	if sameValue(live.Schema, was.Schema) {
		return p, nil
	}
	switch err := s.Schemas.CheckRestoreFields(live, was.Schema); {
	case errors.Is(err, entity.ErrCannotModifyBuiltin):
		return &Preview{Blocked: BlockedBuiltin}, nil
	case err != nil:
		return &Preview{Blocked: BlockedInvalid, Invalid: []string{err.Error()}}, nil
	}
	changes, err := entity.DiffSchemas(live.Schema, was.Schema, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to compare the field definitions: %w", err)
	}
	for _, c := range changes {
		if c.Kind == entity.ChangeRemoved {
			p.Removed = append(p.Removed, c)
		} else {
			p.Changed = append(p.Changed, c)
		}
	}
	p.Items = []Item{{Key: schemaKey, Label: schemaKey, Live: live.Schema, Restored: was.Schema, Token: live.UpdatedAt.Format(time.RFC3339Nano)}}
	return p, nil
}

func (schemaPlanner) apply(ctx context.Context, s *Service, p *Preview, _ Request) (Result, error) {
	_, err := s.Schemas.RestoreSchemaFields(ctx, p.direct.id, p.direct.fields, p.direct.base)
	switch {
	case errors.Is(err, entity.ErrSchemaMoved):
		return Result{}, ErrStale
	case errors.Is(err, entity.ErrCannotModifyBuiltin):
		return Result{}, fmt.Errorf("%w: %s", ErrNotRestorable, BlockedBuiltin)
	case err != nil:
		return Result{}, fmt.Errorf("failed to restore the field definitions: %w", err)
	}
	return Result{Items: 1}, nil
}

// mediaColumns are the details a media restore writes, in display order.
var mediaColumns = []string{"alt_text", "caption", "credit"}

func (mediaPlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, _, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	id, err := uuid.Parse(t.Object)
	if err != nil {
		return nil, ErrNotRestorable
	}
	var snap struct {
		AltText *string `json:"alt_text"`
		Caption *string `json:"caption"`
		Credit  *string `json:"credit"`
		Folder  *string `json:"folder"`
	}
	if err := unmarshal(target.Snapshot, &snap); err != nil {
		return nil, fmt.Errorf("failed to decode the media details: %w", err)
	}
	was := media.Meta{AltText: deref(snap.AltText), Caption: deref(snap.Caption), Credit: deref(snap.Credit)}
	cur, err := s.Media.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to read the media: %w", err)
	}
	now := media.Meta{AltText: deref(cur.AltText), Caption: deref(cur.Caption), Credit: deref(cur.Credit)}
	p := &Preview{scope: conflictScope{kind: history.KindMediaMeta, object: t.Object, base: target.Snapshot,
		touches: func(key string, prev, cur jsontext.Value) bool {
			var a, b map[string]any
			_ = unmarshal(prev, &a)
			_ = unmarshal(cur, &b)
			return fmt.Sprint(a[key]) != fmt.Sprint(b[key])
		}},
		direct: directWrite{id: id, base: cur.UpdatedAt, meta: was}}
	folder := deref(snap.Folder)
	if folder == "" {
		folder = "/"
	}
	if folder != cur.Folder {
		p.NotRestored = append(p.NotRestored, "folder")
	}
	token := cur.UpdatedAt.Format(time.RFC3339Nano)
	pairs := [][2]string{{was.AltText, now.AltText}, {was.Caption, now.Caption}, {was.Credit, now.Credit}}
	for i, col := range mediaColumns {
		if pairs[i][0] == pairs[i][1] {
			continue
		}
		restored, err := jsonx.Marshal(pairs[i][0])
		if err != nil {
			return nil, fmt.Errorf("failed to encode %s: %w", col, err)
		}
		live, err := jsonx.Marshal(pairs[i][1])
		if err != nil {
			return nil, fmt.Errorf("failed to encode %s: %w", col, err)
		}
		p.Items = append(p.Items, Item{Key: col, Label: col, Live: live, Restored: restored, Token: token})
	}
	return p, nil
}

func (mediaPlanner) apply(ctx context.Context, s *Service, p *Preview, _ Request) (Result, error) {
	d := p.direct
	err := database.InTx(ctx, s.DB.Pool(), func(tx pgx.Tx) error {
		return media.RestoreMetaTx(ctx, tx, d.id, d.meta, d.base)
	})
	if err := mediaWriteErr(err); err != nil {
		return Result{}, err
	}
	s.Media.MetaChanged(ctx)
	return Result{Items: len(p.Items)}, nil
}

// mediaWriteErr maps the outcome of RestoreMetaTx: nil stays nil, a moved or vanished item is stale.
func mediaWriteErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, media.ErrMetaMoved), errors.Is(err, media.ErrMediaNotFound):
		return ErrStale
	}
	return fmt.Errorf("failed to restore the media details: %w", err)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
