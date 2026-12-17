package server

import (
	"encoding/json/jsontext"
	"errors"
	"mime"
	"net/http"
	"reflect"
	"strconv"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/agentpolicystate"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
)

// --- Schema Handlers ---

// handleListSchemas returns all entity schemas for the tenant.
func (s *Server) handleListSchemas(w http.ResponseWriter, r *http.Request) {
	schemas, err := s.entityService.ListSchemas(r.Context())
	if err != nil {
		s.logger.Error("failed to list schemas", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list schemas")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"schemas": schemas,
		"total":   len(schemas),
	})
}

// handleCreateSchema creates a new entity schema.
func (s *Server) handleCreateSchema(w http.ResponseWriter, r *http.Request) {

	var input entity.CreateSchemaInput
	if err := parseJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	if len(input.Schema) == 0 {
		writeError(w, http.StatusBadRequest, "schema is required")
		return
	}

	schema, err := s.entityService.CreateSchema(r.Context(), &input)
	if err != nil {
		if errors.Is(err, entity.ErrSlugAlreadyExists) {
			writeError(w, http.StatusConflict, "schema slug already exists")
			return
		}
		if errors.Is(err, entity.ErrInvalidSchema) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("failed to create schema", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create schema")
		return
	}

	writeJSON(w, http.StatusCreated, schema)
}

// handleGetSchema retrieves a schema by ID.
func (s *Server) handleGetSchema(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid schema ID")
		return
	}

	schema, err := s.entityService.GetSchema(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrSchemaNotFound) {
			writeError(w, http.StatusNotFound, "schema not found")
			return
		}
		s.logger.Error("failed to get schema", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get schema")
		return
	}

	writeJSON(w, http.StatusOK, schema)
}

// handleUpdateSchema modifies a schema.
func (s *Server) handleUpdateSchema(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid schema ID")
		return
	}

	var input entity.UpdateSchemaInput
	if err := parseJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if s.refuseUnconfirmedBreaking(w, r, id, &input) {
		return
	}

	schema, err := s.entityService.UpdateSchema(r.Context(), id, &input)
	if err != nil {
		if errors.Is(err, entity.ErrSchemaNotFound) {
			writeError(w, http.StatusNotFound, "schema not found")
			return
		}
		if errors.Is(err, entity.ErrCannotModifyBuiltin) {
			writeError(w, http.StatusForbidden, "cannot modify built-in schema")
			return
		}
		if errors.Is(err, entity.ErrInvalidSchema) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("failed to update schema", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update schema")
		return
	}

	writeJSON(w, http.StatusOK, schema)
}

// handleDeleteSchema removes a schema.
func (s *Server) handleDeleteSchema(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid schema ID")
		return
	}

	err = s.entityService.DeleteSchema(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrSchemaNotFound) {
			writeError(w, http.StatusNotFound, "schema not found")
			return
		}
		if errors.Is(err, entity.ErrCannotDeleteBuiltin) {
			writeError(w, http.StatusForbidden, "cannot delete built-in schema")
			return
		}
		if errors.Is(err, entity.ErrSchemaInUse) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		s.logger.Error("failed to delete schema", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete schema")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "schema deleted"})
}

// --- Entity Handlers ---

// handleListEntities returns entities with filtering and pagination.
// Supports both offset pagination (page param) and keyset pagination (cursor param).
func (s *Server) handleListEntities(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// limit 0 (absent) leaves the service's default of 20.
	pp := httpx.NewPaging(q, 0)
	limit := pp.Size("limit", "per_page", 0)
	if pp.Err() != nil {
		writeError(w, http.StatusBadRequest, pp.Err().Error())
		return
	}

	// Parse query parameters for filtering
	filter := &entity.ListEntitiesFilter{}

	if schemaID := q.Get("schema_id"); schemaID != "" {
		id, err := uuid.Parse(schemaID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid schema_id")
			return
		}
		filter.SchemaID = &id
	}

	if status := q.Get("status"); status != "" {
		s, err := entity.ParseStatus(status)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid status")
			return
		}
		filter.Status = &s
	}

	filter.Search = q.Get("search")

	// Check if using offset pagination (page param present)
	if pageStr := q.Get("page"); pageStr != "" {
		pageNum, err := strconv.Atoi(pageStr)
		if err != nil || pageNum < 1 {
			writeError(w, http.StatusBadRequest, "invalid page number")
			return
		}

		offsetPage := &entity.OffsetPage{
			Page:  pageNum,
			Limit: 20,
		}

		if limit > 0 {
			offsetPage.Limit = limit
		}

		result, err := s.entityService.ListEntitiesWithOffset(r.Context(), filter, offsetPage)
		if err != nil {
			s.logger.Error("failed to list entities", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to list entities")
			return
		}

		writeJSON(w, http.StatusOK, result)
		return
	}

	// Use keyset pagination (existing behavior)
	page := &entity.KeysetPage{
		Limit:     20,
		Direction: "next",
	}

	if limit > 0 {
		page.Limit = limit
	}

	if cursor := q.Get("cursor"); cursor != "" {
		page.Cursor = &cursor
	}

	if direction := q.Get("direction"); direction == "prev" {
		page.Direction = "prev"
	}

	result, err := s.entityService.ListEntities(r.Context(), filter, page)
	if err != nil {
		s.logger.Error("failed to list entities", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list entities")
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// apiKeySummary prefixes a change summary with the API key name so versions
// written through a key are attributable in the history.
func apiKeySummary(keyName string, in *string) *string {
	out := "[api-key:" + keyName + "]"
	if in != nil && *in != "" {
		out += " " + *in
	}
	return &out
}

// logAPIKeyWrite records which API key performed an entity write. It is a
// no-op for session requests.
func (s *Server) logAPIKeyWrite(r *http.Request, op string, entityID string) {
	if k, ok := middleware.GetAPIKey(r.Context()); ok {
		s.logger.Info("entity write via api key",
			"api_key_id", k.ID, "api_key_name", k.Name, "op", op, "entity_id", entityID)
	}
}

// logTookOwnership records that a REST write took a plugin's entity over: this
// API has no audit table, so the log line is the trace (api_key_* names the key
// when one made the call).
func (s *Server) logTookOwnership(r *http.Request, op string, ent *entity.Entity, userID uuid.UUID) {
	if ent == nil || !ent.TookOwnership {
		return
	}
	args := []any{"op", op, "entity_id", ent.ID.String(), "user_id", userID.String()}
	if k, ok := middleware.GetAPIKey(r.Context()); ok {
		args = append(args, "api_key_id", k.ID, "api_key_name", k.Name)
	}
	s.logger.Info("entity taken over from its plugin", args...)
}

// handleCreateEntity creates a new entity.
func (s *Server) handleCreateEntity(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetClaims(r.Context())

	// Status in the body is refused below: an entity's status only moves
	// through PATCH /entities/{id}/status (CreateEntityInput.Status decodes
	// nothing, so without the probe the member was silently dropped).
	var body struct {
		entity.CreateEntityInput
		Status jsontext.Value `json:"status"`
	}
	if err := parseJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.Status != nil {
		writeError(w, http.StatusBadRequest, "status is set through PATCH /entities/{id}/status")
		return
	}
	input := body.CreateEntityInput

	if input.SchemaID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "schema_id is required")
		return
	}

	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	s.logAPIKeyWrite(r, "create", input.Name)

	ent, err := s.entityService.CreateEntity(r.Context(), &claims.UserID, &input)
	if err != nil {
		if writeNotAllowed(w, err) {
			return
		}
		if errors.Is(err, entity.ErrSchemaNotFound) {
			writeError(w, http.StatusBadRequest, "schema not found")
			return
		}
		if writeEntityRefError(w, err) {
			return
		}
		if errors.Is(err, entity.ErrValidationFailed) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, entity.ErrRejectedByPlugin) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		s.logger.Error("failed to create entity", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create entity")
		return
	}

	writeJSON(w, http.StatusCreated, ent)
}

// handleGetEntity retrieves an entity by ID.
func (s *Server) handleGetEntity(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}

	ent, err := s.entityService.GetEntity(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			writeError(w, http.StatusNotFound, "entity not found")
			return
		}
		s.logger.Error("failed to get entity", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get entity")
		return
	}

	setETag(w, ent.Version)
	writeJSON(w, http.StatusOK, ent)
}

// handleUpdateEntity modifies an entity.
func (s *Server) handleUpdateEntity(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetClaims(r.Context())

	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}
	m, err := parseIfMatch(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dry, err := parseDryRun(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// position (1-based among the siblings) puts the entity in the manual order;
	// alone, or with parent_id/clear_parent, it is a move, not an edit.
	// Status in the body is refused: it only moves through the status endpoint
	// (UpdateEntityInput.Status decodes nothing, so it was silently dropped).
	var body struct {
		entity.UpdateEntityInput
		// Attributes shadows UpdateEntityInput.Attributes: there a JSON null
		// decodes to nil, which a merge patch must tell apart from "omitted".
		Attributes jsontext.Value `json:"attributes"`
		Position   *int           `json:"position"`
		Status     jsontext.Value `json:"status"`
	}
	if err := parseJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.Status != nil {
		writeError(w, http.StatusBadRequest, "status is set through PATCH /entities/{id}/status")
		return
	}
	if dry && body.Position != nil {
		writeError(w, http.StatusBadRequest, "dry_run does not cover moves")
		return
	}
	input := body.UpdateEntityInput
	// PUT always replaces; PATCH merges attributes only when asked (RFC 7396).
	merge := r.Method == http.MethodPatch && isMergePatch(r.Header.Get("Content-Type"))
	if a := body.Attributes; len(a) > 0 && (merge || a.Kind() != 'n') {
		input.Attributes = &a // a replace-mode null leaves the attributes alone, as before
	}
	// decided before the expected version and the API-key summary are set, which would make every request look like an edit
	moveOnly := body.Position != nil && isMoveOnly(input)
	// A move-only request stores no content version, so it does not evaluate the tag.
	input.ExpectedVersion = m.expected()
	input.MergeAttributes = merge // after moveOnly, like ExpectedVersion

	if k, ok := middleware.GetAPIKey(r.Context()); ok {
		input.ChangeSummary = apiKeySummary(k.Name, input.ChangeSummary)
	}
	op := "update"
	if dry {
		op = "update.dry_run"
	}
	s.logAPIKeyWrite(r, op, idStr)
	if dry {
		s.writeDryRun(w, r, id, &claims.UserID, &input)
		return
	}

	if body.Position != nil {
		existing, err := s.entityService.GetEntity(r.Context(), id)
		if err != nil {
			s.writeEntityUpdateError(w, err)
			return
		}
		if !middleware.Can(r.Context(), authz.ActionEntityReorder, existing.AuthzObject()) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
	}

	var ent *entity.Entity
	if moveOnly {
		res, err := s.entityService.MoveEntity(r.Context(), id, &claims.UserID, entity.MoveInput{
			ParentID: input.ParentID, ClearParent: input.ClearParent, Position: *body.Position,
		})
		if err != nil {
			s.writeEntityUpdateError(w, err)
			return
		}
		ent = res.Entity
	} else {
		ent, err = s.entityService.UpdateEntity(r.Context(), id, &claims.UserID, &input)
		if err != nil {
			s.writeEntityUpdateError(w, err)
			return
		}
		if body.Position != nil {
			took := ent.TookOwnership
			res, err := s.entityService.MoveEntity(r.Context(), id, &claims.UserID, entity.MoveInput{Position: *body.Position})
			if err != nil {
				s.writeEntityUpdateError(w, err)
				return
			}
			ent = res.Entity
			ent.TookOwnership = took
		}
	}
	s.logTookOwnership(r, "update", ent, claims.UserID)

	setETag(w, ent.Version)
	writeJSON(w, http.StatusOK, ent)
}

// isMergePatch reports whether ct is application/merge-patch+json (any case, parameters allowed).
func isMergePatch(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && mt == "application/merge-patch+json"
}

// isMoveOnly reports whether in sets nothing but a parent change.
func isMoveOnly(in entity.UpdateEntityInput) bool {
	in.ParentID, in.ClearParent, in.ChangeSummary = nil, false, nil
	return reflect.DeepEqual(in, entity.UpdateEntityInput{})
}

// writeEntityUpdateError answers a failed update or move.
func (s *Server) writeEntityUpdateError(w http.ResponseWriter, err error) {
	switch {
	case s.writeReviewOutcome(w, err):
	case writeNotAllowed(w, err):
	case errors.Is(err, entity.ErrEntityNotFound):
		writeError(w, http.StatusNotFound, "entity not found")
	case errors.Is(err, entity.ErrValidationFailed):
		writeError(w, http.StatusBadRequest, err.Error())
	case writeEntityRefError(w, err):
	case writeVersionConflict(w, err, http.StatusPreconditionFailed):
	case errors.Is(err, entity.ErrRejectedByPlugin):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		s.logger.Error("failed to update entity", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update entity")
	}
}

// handleUpdateEntityStatus changes an entity's status.
func (s *Server) handleUpdateEntityStatus(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetClaims(r.Context())

	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}
	m, err := parseIfMatch(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var input entity.UpdateStatusInput
	if err := parseJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	s.logAPIKeyWrite(r, "status", idStr)

	ent, err := s.entityService.UpdateEntityStatusIf(r.Context(), id, &claims.UserID, input.Status, m.expected())
	if err != nil {
		if s.writeReviewOutcome(w, err) || writeNotAllowed(w, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			writeError(w, http.StatusNotFound, "entity not found")
			return
		}
		if errors.Is(err, entity.ErrInvalidStatus) {
			writeError(w, http.StatusBadRequest, "invalid status")
			return
		}
		if writeVersionConflict(w, err, http.StatusPreconditionFailed) {
			return
		}
		s.logger.Error("failed to update entity status", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update entity status")
		return
	}

	setETag(w, ent.Version)
	writeJSON(w, http.StatusOK, ent)
}

// handleDeleteEntity removes an entity.
func (s *Server) handleDeleteEntity(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}

	err = s.entityService.DeleteEntity(r.Context(), id)
	if err != nil {
		if writeNotAllowed(w, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			writeError(w, http.StatusNotFound, "entity not found")
			return
		}
		if writeEntityRefError(w, err) {
			return
		}
		s.logger.Error("failed to delete entity", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete entity")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "entity deleted"})
}

// --- Version Handlers ---

// handleListEntityVersions returns version history for an entity.
func (s *Server) handleListEntityVersions(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}

	pp := httpx.NewPaging(r.URL.Query(), 0)
	limit := pp.Size("limit", "per_page", 50)
	if pp.Err() != nil {
		writeError(w, http.StatusBadRequest, pp.Err().Error())
		return
	}

	versions, err := s.entityService.ListVersions(r.Context(), id, limit)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			writeError(w, http.StatusNotFound, "entity not found")
			return
		}
		s.logger.Error("failed to list entity versions", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list versions")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"versions": versions,
		"total":    len(versions),
	})
}

// handleGetEntityVersion retrieves a specific version.
func (s *Server) handleGetEntityVersion(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}

	versionStr := r.PathValue("version")
	version, err := strconv.Atoi(versionStr)
	if err != nil || version < 1 {
		writeError(w, http.StatusBadRequest, "invalid version number")
		return
	}

	ver, err := s.entityService.GetVersion(r.Context(), id, version)
	if err != nil {
		if errors.Is(err, entity.ErrVersionNotFound) {
			writeError(w, http.StatusNotFound, "version not found")
			return
		}
		s.logger.Error("failed to get entity version", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get version")
		return
	}

	writeJSON(w, http.StatusOK, ver)
}

// handleRestoreEntityVersion restores an entity to a previous version.
func (s *Server) handleRestoreEntityVersion(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetClaims(r.Context())

	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid entity ID")
		return
	}

	versionStr := r.PathValue("version")
	version, err := strconv.Atoi(versionStr)
	if err != nil || version < 1 {
		writeError(w, http.StatusBadRequest, "invalid version number")
		return
	}
	m, err := parseIfMatch(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// The service sets the restore summary itself, so a key restore is
	// attributed through this log line (id+name) and the version's changed_by.
	s.logAPIKeyWrite(r, "restore", idStr)

	ent, err := s.entityService.RestoreVersionIf(r.Context(), id, &claims.UserID, version, m.expected())
	if err != nil {
		if s.writeReviewOutcome(w, err) || writeNotAllowed(w, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			writeError(w, http.StatusNotFound, "entity not found")
			return
		}
		if errors.Is(err, entity.ErrVersionNotFound) {
			writeError(w, http.StatusNotFound, "version not found")
			return
		}
		if writeEntityRefError(w, err) {
			return
		}
		if errors.Is(err, entity.ErrValidationFailed) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		// A named version that went stale is a failed precondition; a race
		// the caller did not name is a plain conflict.
		conflict := http.StatusConflict
		if m.strong() {
			conflict = http.StatusPreconditionFailed
		}
		if writeVersionConflict(w, err, conflict) {
			return
		}
		if errors.Is(err, entity.ErrRejectedByPlugin) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		s.logger.Error("failed to restore entity version", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to restore version")
		return
	}
	s.logTookOwnership(r, "restore", ent, claims.UserID)

	setETag(w, ent.Version)
	writeJSON(w, http.StatusOK, ent)
}

// handleValidateEntityAttributes validates attributes against a schema.
func (s *Server) handleValidateEntityAttributes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SchemaID   uuid.UUID      `json:"schema_id"`
		Attributes jsontext.Value `json:"attributes"`
	}

	if err := parseJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if input.SchemaID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "schema_id is required")
		return
	}

	result := s.entityService.ValidateEntityAttributes(r.Context(), input.SchemaID, input.Attributes)
	writeJSON(w, http.StatusOK, result)
}

// writeReviewOutcome answers the outcomes of the review gate and reports
// whether it did: 202 when the change was sent for review (nothing was
// written), 409 when another person's change to the entry is waiting, 422 when
// the change cannot be sent for review, 403 when the review policy refused it.
func (s *Server) writeReviewOutcome(w http.ResponseWriter, err error) bool {
	var sent *entity.SentForReviewError
	switch {
	case writeAgentRefusal(w, err):
	case errors.As(err, &sent):
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "pending_review", "changeset_id": sent.ChangesetID,
			"message": "Sent for review. It goes live when a reviewer approves it."})
	case errors.Is(err, entity.ErrReviewPending):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, entity.ErrReviewUnsupported):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, entity.ErrReviewHold):
		// The cause (a policy or database error) goes to the server log, not the response.
		s.logger.Error("review policy refused an entity change", "error", err)
		writeError(w, http.StatusForbidden, entity.ErrReviewHold.Error())
	default:
		return false
	}
	return true
}

// writeAgentRefusal answers 403 with the agent policy's reason when err is one
// of its refusals, and reports whether it did. The refusals only exist when a
// module registered a policy.
func writeAgentRefusal(w http.ResponseWriter, err error) bool {
	var denied *agentpolicystate.DeniedError
	switch {
	case errors.As(err, &denied):
		writeError(w, http.StatusForbidden, denied.Error())
	case errors.Is(err, agentpolicystate.ErrNeedsReview):
		writeError(w, http.StatusForbidden, agentpolicystate.ErrNeedsReview.Error())
	case errors.Is(err, agentpolicystate.ErrPolicy): // the link insert; the entity path wraps it as ErrReviewHold
		writeError(w, http.StatusForbidden, agentpolicystate.ErrPolicy.Error())
	default:
		return false
	}
	return true
}

// writeNotAllowed answers 403 with the refusal sentence when err is
// entity.ErrNotAllowed, and reports whether it did.
func writeNotAllowed(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, entity.ErrNotAllowed) {
		return false
	}
	writeError(w, http.StatusForbidden, err.Error())
	return true
}

// writeEntityRefError answers the errors of an entity's slug, parent and
// author with a stable "code" next to the message, so clients and the admin
// can react to them: they are the caller's mistakes, never a 500.
func writeEntityRefError(w http.ResponseWriter, err error) bool {
	status, code := 0, ""
	switch {
	case errors.Is(err, entity.ErrSlugAlreadyExists):
		status, code = http.StatusConflict, "slug_exists"
	case errors.Is(err, entity.ErrHasChildren):
		status, code = http.StatusConflict, "has_children"
	case errors.Is(err, entity.ErrParentNotFound):
		status, code = http.StatusUnprocessableEntity, "parent_not_found"
	case errors.Is(err, entity.ErrParentCycle):
		status, code = http.StatusUnprocessableEntity, "parent_cycle"
	case errors.Is(err, entity.ErrParentTooDeep):
		status, code = http.StatusUnprocessableEntity, "parent_too_deep"
	case errors.Is(err, entity.ErrAuthorNotFound):
		status, code = http.StatusUnprocessableEntity, "author_not_found"
	case errors.Is(err, entity.ErrInvalidDoc):
		status, code = http.StatusUnprocessableEntity, "invalid_page_doc"
	case errors.Is(err, entity.ErrPageSectionsRemoved):
		status, code = http.StatusUnprocessableEntity, "page_sections_removed"
	default:
		return false
	}
	writeJSON(w, status, map[string]string{"error": err.Error(), "code": code})
	return true
}
