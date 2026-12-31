package trash

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/authzctx"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
)

type fakeEnts struct {
	rows       []entity.TrashedEntity
	purged     []uuid.UUID
	restored   []uuid.UUID
	lastBefore *time.Time
	failing    map[uuid.UUID]bool
}

func (f *fakeEnts) ListTrashed(_ context.Context, before *time.Time, _ int) ([]entity.TrashedEntity, error) {
	f.lastBefore = before
	var out []entity.TrashedEntity
	for _, r := range f.rows {
		gone := false
		for _, p := range f.purged {
			gone = gone || p == r.ID
		}
		if !gone && (before == nil || r.TrashedAt.Before(*before)) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeEnts) RestoreEntity(_ context.Context, id uuid.UUID) (*entity.Entity, error) {
	f.restored = append(f.restored, id)
	return &entity.Entity{ID: id}, nil
}

func (f *fakeEnts) PurgeTrashedEntity(_ context.Context, id uuid.UUID) error {
	if f.failing[id] {
		return errors.New("boom")
	}
	f.purged = append(f.purged, id)
	return nil
}

type fakeMedia struct {
	rows     []media.TrashedMedia
	purged   []uuid.UUID
	restored []uuid.UUID
}

func (f *fakeMedia) ListTrashed(_ context.Context, before *time.Time, _ int) ([]media.TrashedMedia, error) {
	var out []media.TrashedMedia
	for _, r := range f.rows {
		gone := false
		for _, p := range f.purged {
			gone = gone || p == r.ID
		}
		if !gone && (before == nil || r.TrashedAt.Before(*before)) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeMedia) Restore(_ context.Context, id uuid.UUID) (*media.Media, error) {
	f.restored = append(f.restored, id)
	return &media.Media{ID: id}, nil
}

func (f *fakeMedia) Purge(_ context.Context, id uuid.UUID) error {
	f.purged = append(f.purged, id)
	return nil
}

type fakeRet struct{ days int }

func (f *fakeRet) TrashRetentionDays(context.Context) (int, error) { return f.days, nil }
func (f *fakeRet) SetTrashRetentionDays(_ context.Context, d int) error {
	f.days = d
	return nil
}

var testNow = time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC)

func newRig(days int) (*Service, *fakeEnts, *fakeMedia, *fakeRet) {
	e, m, r := &fakeEnts{}, &fakeMedia{}, &fakeRet{days: days}
	s := New(e, m, r, nil)
	s.now = func() time.Time { return testNow }
	return s, e, m, r
}

func asRole(role string) context.Context {
	return authzctx.With(context.Background(), authzsubject.ForSession(uuid.NewString(), role))
}

func ago(d int) time.Time { return testNow.Add(-time.Duration(d) * 24 * time.Hour) }

func TestListMergesAndCountsDays(t *testing.T) {
	s, e, m, _ := newRig(30)
	old, mid, young := uuid.New(), uuid.New(), uuid.New()
	e.rows = []entity.TrashedEntity{
		{ID: old, Name: "Old", SchemaName: "Post", TrashedAt: ago(40)},
		{ID: young, Name: "Young", SchemaName: "Page", TrashedAt: ago(29)},
	}
	m.rows = []media.TrashedMedia{{ID: mid, Name: "a.png", TrashedAt: ago(10)}}

	items, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].ID != mid || items[1].ID != young || items[2].ID != old {
		t.Fatalf("order = %+v", items)
	}
	if items[0].Kind != KindMedia || items[0].TypeLabel != "" || items[0].Object.Kind != "media" {
		t.Fatalf("media item = %+v", items[0])
	}
	if items[1].DaysLeft != 1 || items[2].DaysLeft != 0 || items[0].DaysLeft != 20 {
		t.Fatalf("days left = %d %d %d", items[0].DaysLeft, items[1].DaysLeft, items[2].DaysLeft)
	}
	if n, err := s.Count(context.Background()); err != nil || n != 3 {
		t.Fatalf("Count = %d, %v", n, err)
	}
}

func TestPurgeAndEmptyAreOwnerOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx     context.Context
		refused bool
	}{
		"editor":     {asRole("editor"), true},
		"owner":      {asRole("owner"), false},
		"no-subject": {context.Background(), false},
	} {
		t.Run(name, func(t *testing.T) {
			s, e, m, _ := newRig(30)
			e.rows = []entity.TrashedEntity{{ID: uuid.New(), TrashedAt: ago(1)}}
			m.rows = []media.TrashedMedia{{ID: uuid.New(), TrashedAt: ago(1)}}

			perr := s.Purge(tc.ctx, KindEntity, e.rows[0].ID)
			n, eerr := s.Empty(tc.ctx)
			if tc.refused {
				if !errors.Is(perr, ErrOwnerOnly) || !errors.Is(eerr, ErrOwnerOnly) || n != 0 {
					t.Fatalf("errs = %v, %v, n = %d", perr, eerr, n)
				}
				if len(e.purged)+len(m.purged) != 0 {
					t.Fatal("a refused call reached the services")
				}
				return
			}
			if perr != nil || eerr != nil {
				t.Fatalf("errs = %v, %v", perr, eerr)
			}
			if len(e.purged) < 1 || len(m.purged) != 1 {
				t.Fatalf("purged = %d entries, %d media", len(e.purged), len(m.purged))
			}
		})
	}
}

func TestPurgeExpiredUsesCutoff(t *testing.T) {
	s, e, m, _ := newRig(30)
	e.rows = []entity.TrashedEntity{{ID: uuid.New(), TrashedAt: ago(31)}, {ID: uuid.New(), TrashedAt: ago(29)}}
	m.rows = []media.TrashedMedia{{ID: uuid.New(), TrashedAt: ago(31)}}

	n, err := s.PurgeExpired(asRole("editor"))
	if err != nil || n != 2 {
		t.Fatalf("PurgeExpired = %d, %v; want 2", n, err)
	}
	if e.lastBefore == nil || !e.lastBefore.Equal(ago(30)) {
		t.Fatalf("before = %v, want %v", e.lastBefore, ago(30))
	}
	if len(e.purged) != 1 || e.purged[0] != e.rows[0].ID {
		t.Fatalf("purged %v", e.purged)
	}
}

func TestRestoreRoutesByKind(t *testing.T) {
	s, e, m, _ := newRig(30)
	ei, mi := uuid.New(), uuid.New()
	if err := s.Restore(context.Background(), KindEntity, ei); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(context.Background(), KindMedia, mi); err != nil {
		t.Fatal(err)
	}
	if len(e.restored) != 1 || e.restored[0] != ei || len(m.restored) != 1 || m.restored[0] != mi {
		t.Fatalf("restored %v %v", e.restored, m.restored)
	}
	if err := s.Restore(context.Background(), Kind("x"), ei); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("unknown kind = %v", err)
	}
}

func TestSetRetentionOwnerOnly(t *testing.T) {
	s, _, _, r := newRig(30)
	if err := s.SetRetentionDays(asRole("editor"), 7); !errors.Is(err, ErrOwnerOnly) || r.days != 30 {
		t.Fatalf("editor: %v, days %d", err, r.days)
	}
	if err := s.SetRetentionDays(asRole("owner"), 7); err != nil || r.days != 7 {
		t.Fatalf("owner: %v, days %d", err, r.days)
	}
}

func TestPurgeExpiredSkipsEntryThatFails(t *testing.T) {
	s, e, _, _ := newRig(30)
	bad := uuid.New()
	e.rows = []entity.TrashedEntity{{ID: bad, TrashedAt: ago(40)}, {ID: uuid.New(), TrashedAt: ago(35)}}
	e.failing = map[uuid.UUID]bool{bad: true}

	n, err := s.PurgeExpired(asRole("editor"))
	if err != nil || n != 1 {
		t.Fatalf("PurgeExpired = %d, %v; want 1, nil", n, err)
	}
	if len(e.purged) != 1 || e.purged[0] != e.rows[1].ID {
		t.Fatalf("purged %v, want only the second entry", e.purged)
	}
}
