package entity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/database"
)

// DeleteEntity moves an entity to Trash. Its versions, terms and links stay; a restore brings it back.
func (s *Service) DeleteEntity(ctx context.Context, id uuid.UUID) error {
	ts, ok := s.entityRepo.(TrashStore)
	if !ok {
		// Repositories without a Trash (test fakes) keep deleting for good.
		return s.PurgeEntity(ctx, id)
	}
	// Asked first: a caller who may not delete must not learn whether the entity has children.
	if err := s.authorizeStored(ctx, id, authz.ActionEntityDelete); err != nil {
		return err
	}
	// A parent with live children cannot go: their URLs would change without a redirect.
	if hs, ok := s.entityRepo.(HierarchyStore); ok {
		has, err := hs.HasChildren(ctx, id)
		if err != nil {
			return err
		}
		if has {
			return ErrHasChildren
		}
	}
	// Best-effort pre-read: subscribers want the name and schema of what left.
	var deleted *Entity
	if s.events != nil {
		if prev, err := s.entityRepo.GetByID(ctx, id); err == nil {
			cp := *prev
			deleted = &cp
		}
	}
	var by *uuid.UUID
	if u, ok := database.GetUserID(ctx); ok {
		by = &u
	}
	if err := ts.Trash(ctx, id, by); err != nil {
		s.logger.Error("failed to move entity to Trash",
			slog.String("entity_id", id.String()),
			slog.String("error", err.Error()),
		)
		return err
	}
	s.logger.Info("moved entity to Trash", slog.String("entity_id", id.String()))
	if deleted == nil {
		deleted = &Entity{ID: id}
	}
	// Subscribers treat the move as a delete: the URL leaves caches, search and sitemaps.
	s.emit(ctx, EventDeleted, deleted, "", func(ev *Event) { ev.Entity = deleted })
	return nil
}

// RestoreEntity brings a trashed entity back with its previous status, slug and versions.
func (s *Service) RestoreEntity(ctx context.Context, id uuid.UUID) (*Entity, error) {
	ts, ok := s.entityRepo.(TrashStore)
	if !ok {
		return nil, ErrEntityNotFound
	}
	trashed, err := ts.GetTrashed(ctx, id)
	if err != nil {
		return nil, err
	}
	prev, err := ts.TrashedPreviousStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	trashed.Status = prev
	if err := Authorize(ctx, authz.ActionEntityDelete, trashed.AuthzObject()); err != nil {
		return nil, err
	}
	e, err := ts.Restore(ctx, id)
	if err != nil {
		return nil, err
	}
	s.logger.Info("restored entity from Trash", slog.String("entity_id", id.String()))
	schemaSlug := ""
	if e.Schema != nil {
		schemaSlug = e.Schema.Slug
	}
	s.emit(ctx, EventCreated, e, schemaSlug)
	if e.Status == StatusPublished {
		s.emit(ctx, EventPublished, e, schemaSlug, withPrevStatus(StatusTrashed))
	}
	return e, nil
}

// PurgeEntity deletes an entity for good. A live row keeps the delete checks and the
// deleted event; a row in Trash is authorized on its stored object and goes without an event.
// The trashed branch is unguarded against a concurrent restore: only call this with ids the
// caller created or owns, never with user-supplied ids (those go through PurgeTrashedEntity).
func (s *Service) PurgeEntity(ctx context.Context, id uuid.UUID) error {
	ts, _ := s.entityRepo.(TrashStore)
	if ts != nil {
		if trashed, err := ts.GetTrashed(ctx, id); err == nil {
			return s.purgeTrashed(ctx, ts, trashed, false)
		}
	}
	// Asked first: a caller who may not delete must not learn whether the entity has children.
	if err := s.authorizeStored(ctx, id, authz.ActionEntityDelete); err != nil {
		return err
	}
	// Deleting a parent would re-root its children: their URLs change without a
	// redirect, and siblings of one slug under other parents could collide.
	if hs, ok := s.entityRepo.(HierarchyStore); ok {
		has, err := hs.HasChildren(ctx, id)
		if err != nil {
			return err
		}
		if has {
			return ErrHasChildren
		}
	}
	// Best-effort pre-read: the row is gone after the delete and subscribers
	// want its name and schema.
	var deleted *Entity
	if s.events != nil {
		if prev, err := s.entityRepo.GetByID(ctx, id); err == nil {
			cp := *prev
			deleted = &cp
		}
	}

	if s.bylines != nil {
		if prev, err := s.entityRepo.GetByID(ctx, id); err == nil && prev.Schema != nil && prev.Schema.Slug == personSchemaSlug {
			if err := s.bylines.PersonDeleting(ctx, id); err != nil {
				return fmt.Errorf("failed to detach the person from their posts: %w", err)
			}
		}
	}

	announce, err := s.collectCascade(ctx, nil, id)
	if err != nil {
		return err
	}

	if ts != nil {
		err = ts.Purge(ctx, id)
	} else {
		err = s.entityRepo.Delete(ctx, id)
	}
	if err != nil {
		s.logger.Error("failed to delete entity",
			slog.String("entity_id", id.String()),
			slog.String("error", err.Error()),
		)
		return err
	}

	s.logger.Info("deleted entity",
		slog.String("entity_id", id.String()),
	)

	if announce != nil {
		announce(ctx)
	}

	if deleted == nil {
		deleted = &Entity{ID: id}
	}
	s.emit(ctx, EventDeleted, deleted, "", func(ev *Event) { ev.Entity = deleted })

	return nil
}

// PurgeTrashedEntity deletes an entity for good only while it is in Trash; a live or missing row
// gives ErrEntityNotFound and stays as it is. The Trash screen and its jobs purge through it.
func (s *Service) PurgeTrashedEntity(ctx context.Context, id uuid.UUID) error {
	ts, ok := s.entityRepo.(TrashStore)
	if !ok {
		return ErrEntityNotFound
	}
	trashed, err := ts.GetTrashed(ctx, id)
	if err != nil {
		return err
	}
	return s.purgeTrashed(ctx, ts, trashed, true)
}

// purgeTrashed deletes an entity that is in Trash. It left the site when it moved, so no event follows.
func (s *Service) purgeTrashed(ctx context.Context, ts TrashStore, trashed *Entity, guarded bool) error {
	prev, err := ts.TrashedPreviousStatus(ctx, trashed.ID)
	if err != nil {
		return err
	}
	trashed.Status = prev
	if err := Authorize(ctx, authz.ActionEntityDelete, trashed.AuthzObject()); err != nil {
		return err
	}
	announce, err := s.collectCascade(ctx, nil, trashed.ID)
	if err != nil {
		return err
	}
	purge := ts.Purge
	if guarded {
		purge = ts.PurgeTrashed
	}
	if err := purge(ctx, trashed.ID); err != nil {
		if !errors.Is(err, ErrEntityNotFound) {
			s.logger.Error("failed to purge entity",
				slog.String("entity_id", trashed.ID.String()),
				slog.String("error", err.Error()),
			)
		}
		return err
	}
	s.logger.Info("purged entity from Trash", slog.String("entity_id", trashed.ID.String()))
	if announce != nil {
		announce(ctx)
	}
	return nil
}

// ListTrashed lists the entities in Trash, newest first. It returns nothing when the repository has no Trash.
func (s *Service) ListTrashed(ctx context.Context, before *time.Time, limit int) ([]TrashedEntity, error) {
	ts, ok := s.entityRepo.(TrashStore)
	if !ok {
		return nil, nil
	}
	return ts.ListTrashed(ctx, before, limit)
}
