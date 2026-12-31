package historyrestore

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/media"
)

type fakeSchemas struct {
	check   error
	live    entity.EntitySchema
	restore error
	wrote   jsontext.Value
}

func (f *fakeSchemas) GetSchema(context.Context, uuid.UUID) (*entity.EntitySchema, error) {
	return &f.live, nil
}

func (f *fakeSchemas) CheckRestoreFields(*entity.EntitySchema, jsontext.Value) error { return f.check }

func (f *fakeSchemas) RestoreSchemaFields(_ context.Context, _ uuid.UUID, fields jsontext.Value, _ time.Time) (*entity.EntitySchema, error) {
	f.wrote = fields
	return &f.live, f.restore
}

type fakeMedia struct{ live media.Media }

func (f fakeMedia) Get(context.Context, uuid.UUID) (*media.Media, error) { return &f.live, nil }
func (fakeMedia) MetaChanged(context.Context)                            {}

func TestPlanSchema(t *testing.T) {
	id := uuid.New()
	h := &fakeHistory{}
	h.add(history.KindEntitySchema, id.String(), t0, t1, `{"name":"Post","schema":{"properties":{"a":{"type":"string"},"b":{"type":"string"}}}}`)
	h.add(history.KindEntitySchema, id.String(), t1, time.Time{}, `{"name":"Post","schema":{"properties":{"a":{"type":"number"},"c":{"type":"string"}}}}`)
	live := entity.EntitySchema{ID: id, UpdatedAt: t2, Schema: jsontext.Value(`{"properties":{"a":{"type":"number"},"c":{"type":"string"}}}`)}
	schemas := &fakeSchemas{live: live}
	s := newService(h)
	s.Schemas = schemas

	p := preview(t, s, history.KindEntitySchema, id.String(), t0)
	if len(p.Items) != 1 || p.Items[0].Key != "fields" || p.Items[0].CS != nil {
		t.Fatalf("items = %+v", p.Items)
	}
	if len(p.Removed) != 1 || p.Removed[0].Field != "c" || p.Removed[0].Kind != entity.ChangeRemoved {
		t.Errorf("Removed = %+v", p.Removed)
	}
	var changed []string
	for _, c := range p.Changed {
		changed = append(changed, c.Field+":"+string(c.Kind))
	}
	if !slices.Equal(changed, []string{"a:retyped", "b:added"}) {
		t.Errorf("Changed = %v", changed)
	}

	res, err := s.Apply(context.Background(), Request{Target: p.Target, Basis: p.Basis, User: user})
	if err != nil || res.Items != 1 {
		t.Fatalf("Apply = %+v, %v", res, err)
	}
	if string(schemas.wrote) != `{"properties":{"a":{"type":"string"},"b":{"type":"string"}}}` {
		t.Errorf("wrote %s", schemas.wrote)
	}

	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"moved", entity.ErrSchemaMoved, ErrStale},
		{"builtin", entity.ErrCannotModifyBuiltin, ErrNotRestorable},
	} {
		schemas.restore = tc.err
		if _, err := s.Apply(context.Background(), Request{Target: p.Target, Basis: p.Basis, User: user}); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestPlanMedia(t *testing.T) {
	id := uuid.New()
	h := &fakeHistory{}
	h.add(history.KindMediaMeta, id.String(), t0, t1,
		`{"alt_text":"a cat","caption":"same","credit":null,"folder":"/pets","public_url":"/x.jpg","width":10}`)
	h.add(history.KindMediaMeta, id.String(), t1, time.Time{},
		`{"alt_text":"a dog","caption":"same","credit":"Bob","folder":"/","public_url":"/y.jpg","width":20}`)
	bob, dog, same, root := "Bob", "a dog", "same", "/"
	s := newService(h)
	s.Media = fakeMedia{live: media.Media{AltText: &dog, Caption: &same, Credit: &bob, Folder: root, UpdatedAt: t2}}

	p := preview(t, s, history.KindMediaMeta, id.String(), t0)
	var keys []string
	for _, it := range p.Items {
		keys = append(keys, it.Key)
		if it.CS != nil {
			t.Errorf("%s has a changeset item", it.Key)
		}
	}
	if !slices.Equal(keys, []string{"alt_text", "credit"}) {
		t.Errorf("keys = %v, want only the differing details (no file column)", keys)
	}
	if want := (media.Meta{AltText: "a cat", Caption: "same", Credit: ""}); p.direct.meta != want {
		t.Errorf("meta = %+v, want %+v", p.direct.meta, want)
	}
	if !slices.Equal(p.NotRestored, []string{"folder"}) {
		t.Errorf("NotRestored = %v, want the folder listed, never written", p.NotRestored)
	}
	if !p.direct.base.Equal(t2) {
		t.Errorf("base = %v", p.direct.base)
	}
}

func TestMediaWriteErr(t *testing.T) {
	if mediaWriteErr(nil) != nil {
		t.Error("nil is not nil")
	}
	for _, e := range []error{media.ErrMetaMoved, media.ErrMediaNotFound} {
		if err := mediaWriteErr(fmt.Errorf("wrapped: %w", e)); !errors.Is(err, ErrStale) {
			t.Errorf("%v -> %v, want ErrStale", e, err)
		}
	}
	if err := mediaWriteErr(errors.New("boom")); errors.Is(err, ErrStale) || err == nil {
		t.Errorf("other error -> %v", err)
	}
}

func TestPlanSchemaBlocked(t *testing.T) {
	id := uuid.New()
	h := &fakeHistory{}
	h.add(history.KindEntitySchema, id.String(), t0, t1, `{"schema":{"properties":{"a":{"type":"string"}}}}`)
	h.add(history.KindEntitySchema, id.String(), t1, time.Time{}, `{"schema":{"properties":{"b":{"type":"string"}}}}`)
	live := entity.EntitySchema{ID: id, UpdatedAt: t2, Schema: jsontext.Value(`{"properties":{"b":{"type":"string"}}}`)}
	for _, tc := range []struct {
		name    string
		check   error
		want    Blocked
		invalid []string
	}{
		{"built in", fmt.Errorf("%w: no", entity.ErrCannotModifyBuiltin), BlockedBuiltin, nil},
		{"invalid", errors.New("editor needs content"), BlockedInvalid, []string{"editor needs content"}},
	} {
		s := newService(h)
		s.Schemas = &fakeSchemas{live: live, check: tc.check}
		p := preview(t, s, history.KindEntitySchema, id.String(), t0)
		if p.Blocked != tc.want || !slices.Equal(p.Invalid, tc.invalid) {
			t.Errorf("%s: Blocked = %q, Invalid = %v", tc.name, p.Blocked, p.Invalid)
		}
	}
}
