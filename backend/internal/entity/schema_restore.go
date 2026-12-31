package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrSchemaMoved is returned by RestoreSchemaFields when the content type changed after the
// caller read it.
var ErrSchemaMoved = errors.New("content type changed since the restore was prepared")

// RestoreSchemaFields replaces only the field definitions (the `schema` json) of one content type.
// base is the updated_at the caller saw; a later updated_at is ErrSchemaMoved. The name,
// description and settings stay as they are, and no entry of the type is touched. The write runs
// in one transaction under the row lock, stamped with the user on ctx.
func (s *Service) RestoreSchemaFields(ctx context.Context, id uuid.UUID, fields jsontext.Value, base time.Time) (*EntitySchema, error) {
	var existing, schema *EntitySchema
	err := s.schemaRepo.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		if existing, err = s.schemaRepo.GetByIDForUpdate(ctx, tx, id); err != nil {
			return err
		}
		if !existing.UpdatedAt.Equal(base) {
			return ErrSchemaMoved
		}
		schema, err = s.writeSchemaTx(ctx, tx, existing, &UpdateSchemaInput{Schema: &fields}, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.schemaChanged()
	if s.patternChanged != nil && urlRouting(existing.Settings) != urlRouting(schema.Settings) {
		s.patternChanged(ctx, existing, schema)
	}

	s.logger.Info("restored entity schema fields",
		slog.String("schema_id", schema.ID.String()),
		slog.String("name", schema.Name),
	)
	return schema, nil
}
