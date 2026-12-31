// Package trash coordinates the Trash of entries and media: one list, restore, delete for good and the
// retention that empties it.
package trash

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
)

// Kind names what a Trash item is.
type Kind string

// The kinds of item the Trash holds.
const (
	// KindEntity is a content entry.
	KindEntity Kind = "entity"
	// KindMedia is a media item.
	KindMedia Kind = "media"
)

const (
	// listLimit caps each list the Trash page shows.
	listLimit = 1000
	// batchSize is how many items one purge round takes.
	batchSize = 200
	day       = 24 * time.Hour
)

// ErrOwnerOnly refuses Delete forever and Empty trash to anyone but an owner.
var ErrOwnerOnly = errors.New("only an owner can delete items for good")

// ErrUnknownKind is returned for a Kind the Trash does not hold.
var ErrUnknownKind = errors.New("unknown trash item kind")

// Item is one row of the Trash list.
type Item struct {
	// Kind says whether the item is an entry or a media item.
	Kind Kind
	// ID identifies the item.
	ID uuid.UUID
	// Title is the entry name or the media file name.
	Title string
	// TypeLabel is the schema name for entries and empty for media.
	TypeLabel string
	// TrashedAt is when the item moved to Trash.
	TrashedAt time.Time
	// TrashedBy is the name of the user who trashed it, when known.
	TrashedBy string
	// DaysLeft is how many days remain before the item is deleted for good.
	DaysLeft int
	// Object is what the admin asks the authorizer about for this row.
	Object authz.Object
}

// Entities is the entity service seen by the Trash.
type Entities interface {
	// ListTrashed lists trashed entries, newest first, older than before when it is set.
	ListTrashed(ctx context.Context, before *time.Time, limit int) ([]entity.TrashedEntity, error)
	// RestoreEntity brings an entry back from Trash.
	RestoreEntity(ctx context.Context, id uuid.UUID) (*entity.Entity, error)
	// PurgeTrashedEntity deletes an entry for good only while it is in Trash, else entity.ErrEntityNotFound.
	PurgeTrashedEntity(ctx context.Context, id uuid.UUID) error
}

// Media is the media service seen by the Trash.
type Media interface {
	// ListTrashed lists trashed media, newest first, older than before when it is set.
	ListTrashed(ctx context.Context, before *time.Time, limit int) ([]media.TrashedMedia, error)
	// Restore brings a media item back from Trash.
	Restore(ctx context.Context, id uuid.UUID) (*media.Media, error)
	// Purge deletes a media item in Trash for good.
	Purge(ctx context.Context, id uuid.UUID) error
}

// Retention reads and stores the number of days an item stays in Trash.
type Retention interface {
	// TrashRetentionDays returns the number of days.
	TrashRetentionDays(ctx context.Context) (int, error)
	// SetTrashRetentionDays stores the number of days.
	SetTrashRetentionDays(ctx context.Context, days int) error
}

// Service is the Trash coordinator over entries and media.
type Service struct {
	ents   Entities
	med    Media
	ret    Retention
	now    func() time.Time
	logger *slog.Logger
}

// New builds the coordinator; a nil entity or media dependency is skipped.
func New(e Entities, m Media, r Retention, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{ents: e, med: m, ret: r, now: time.Now, logger: logger}
}

// requirePurgeRight refuses anyone without the settings.manage capability (owners only); a call with no subject is the system and passes.
func requirePurgeRight(ctx context.Context) error {
	if entity.Authorize(ctx, authz.ActionSettingsManage, authz.Object{}) != nil {
		return ErrOwnerOnly
	}
	return nil
}

// List returns what is in Trash, entries and media merged, newest first.
func (s *Service) List(ctx context.Context) ([]Item, error) {
	days, err := s.ret.TrashRetentionDays(ctx)
	if err != nil {
		return nil, fmt.Errorf("read trash retention: %w", err)
	}
	var items []Item
	now := s.now()
	if s.ents != nil {
		rows, err := s.ents.ListTrashed(ctx, nil, listLimit)
		if err != nil {
			return nil, fmt.Errorf("list trashed entries: %w", err)
		}
		for _, r := range rows {
			o := authz.Object{Kind: "entity", ID: r.ID.String(), Schema: r.SchemaSlug, Locale: r.Locale, Status: string(r.PrevStatus)}
			if r.CreatedBy != nil {
				o.CreatedBy = r.CreatedBy.String()
			}
			items = append(items, Item{Kind: KindEntity, ID: r.ID, Title: r.Name, TypeLabel: r.SchemaName,
				TrashedAt: r.TrashedAt, TrashedBy: r.TrashedByName, DaysLeft: daysLeft(now, r.TrashedAt, days), Object: o})
		}
	}
	if s.med != nil {
		rows, err := s.med.ListTrashed(ctx, nil, listLimit)
		if err != nil {
			return nil, fmt.Errorf("list trashed media: %w", err)
		}
		for _, r := range rows {
			o := authz.Object{Kind: "media", ID: r.ID.String()}
			if r.UploadedBy != nil {
				o.CreatedBy = r.UploadedBy.String()
			}
			items = append(items, Item{Kind: KindMedia, ID: r.ID, Title: r.Name,
				TrashedAt: r.TrashedAt, TrashedBy: r.TrashedByName, DaysLeft: daysLeft(now, r.TrashedAt, days), Object: o})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].TrashedAt.After(items[j].TrashedAt) })
	return items, nil
}

// daysLeft is the retention minus the whole days spent in Trash, never below zero.
func daysLeft(now, trashedAt time.Time, days int) int {
	return max(0, days-int(now.Sub(trashedAt)/day))
}

// Count returns how many items are in Trash.
func (s *Service) Count(ctx context.Context) (int, error) {
	items, err := s.List(ctx)
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

// Restore brings one item back from Trash.
func (s *Service) Restore(ctx context.Context, k Kind, id uuid.UUID) error {
	switch k {
	case KindEntity:
		if s.ents == nil {
			return ErrUnknownKind
		}
		_, err := s.ents.RestoreEntity(ctx, id)
		return err
	case KindMedia:
		if s.med == nil {
			return ErrUnknownKind
		}
		_, err := s.med.Restore(ctx, id)
		return err
	}
	return fmt.Errorf("%w: %q", ErrUnknownKind, k)
}

// Purge deletes one item for good; only an owner may.
func (s *Service) Purge(ctx context.Context, k Kind, id uuid.UUID) error {
	if err := requirePurgeRight(ctx); err != nil {
		return err
	}
	return s.purge(ctx, k, id)
}

// purge deletes one item for good without an owner check.
func (s *Service) purge(ctx context.Context, k Kind, id uuid.UUID) error {
	switch k {
	case KindEntity:
		if s.ents == nil {
			return ErrUnknownKind
		}
		return s.ents.PurgeTrashedEntity(ctx, id)
	case KindMedia:
		if s.med == nil {
			return ErrUnknownKind
		}
		return s.med.Purge(ctx, id)
	}
	return fmt.Errorf("%w: %q", ErrUnknownKind, k)
}

// Empty deletes everything in Trash for good and returns how many items went; only an owner may.
func (s *Service) Empty(ctx context.Context) (int, error) {
	if err := requirePurgeRight(ctx); err != nil {
		return 0, err
	}
	return s.purgeBefore(ctx, nil)
}

// PurgeExpired deletes what has stayed in Trash longer than the retention. It is the system job and needs
// no subject on ctx.
func (s *Service) PurgeExpired(ctx context.Context) (int, error) {
	days, err := s.ret.TrashRetentionDays(ctx)
	if err != nil {
		return 0, fmt.Errorf("read trash retention: %w", err)
	}
	cutoff := s.now().Add(-time.Duration(days) * day)
	return s.purgeBefore(ctx, &cutoff)
}

// purgeBefore deletes entries, then media, trashed before the given time (all when nil), in batches.
func (s *Service) purgeBefore(ctx context.Context, before *time.Time) (int, error) {
	total := 0
	if s.ents != nil {
		// Entries that failed stay listed, so each batch reaches past them.
		failed := map[uuid.UUID]bool{}
		for {
			rows, err := s.ents.ListTrashed(ctx, before, batchSize+len(failed))
			if err != nil {
				return total, fmt.Errorf("list trashed entries: %w", err)
			}
			progress := false
			for _, r := range rows {
				if failed[r.ID] {
					continue
				}
				progress = true
				// An entry purged with its parent, or restored meanwhile, is not ours to delete.
				err := s.ents.PurgeTrashedEntity(ctx, r.ID)
				if errors.Is(err, entity.ErrEntityNotFound) {
					continue
				}
				if err != nil {
					// One stuck entry must not stop the rest; it stays in Trash for the next run.
					slog.Error("trash purge: entry skipped", slog.String("id", r.ID.String()), slog.String("error", err.Error()))
					failed[r.ID] = true
					continue
				}
				total++
			}
			if !progress {
				break
			}
		}
	}
	if s.med != nil {
		for {
			rows, err := s.med.ListTrashed(ctx, before, batchSize)
			if err != nil {
				return total, fmt.Errorf("list trashed media: %w", err)
			}
			if len(rows) == 0 {
				break
			}
			for _, r := range rows {
				if err := s.med.Purge(ctx, r.ID); err != nil {
					return total, fmt.Errorf("purge media %s: %w", r.ID, err)
				}
				total++
			}
		}
	}
	return total, nil
}

// RetentionDays returns how many days an item stays in Trash.
func (s *Service) RetentionDays(ctx context.Context) (int, error) {
	return s.ret.TrashRetentionDays(ctx)
}

// SetRetentionDays stores how many days an item stays in Trash; only an owner may. The store checks the bounds.
func (s *Service) SetRetentionDays(ctx context.Context, days int) error {
	if err := requirePurgeRight(ctx); err != nil {
		return err
	}
	return s.ret.SetTrashRetentionDays(ctx, days)
}
