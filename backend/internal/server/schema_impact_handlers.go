package server

import (
	"bufio"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/schemaimpact"
)

// schemaImpact returns the server's shared analyzer. It is created on first
// use and keeps the template references of each installed package.
func (s *Server) schemaImpact() *schemaimpact.Analyzer {
	s.impactOnce.Do(func() {
		var src schemaimpact.Source
		if s.packages != nil {
			src = schemaimpact.StoreSource(s.packages.Store())
		}
		s.impact = schemaimpact.New(src)
	})
	return s.impact
}

// handleSchemaImpact answers POST /schemas/{id}/impact: the fingerprint, the
// field changes of an optional proposed schema and what depends on them. It
// writes nothing.
func (s *Server) handleSchemaImpact(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid schema ID")
		return
	}
	var body struct {
		Schema  jsontext.Value    `json:"schema"`
		Renames map[string]string `json:"renames"`
	}
	// The body is optional. Peek a byte instead of trusting ContentLength,
	// which is -1 for a chunked request.
	if r.Body != nil {
		br := bufio.NewReader(r.Body)
		if _, err := br.Peek(1); err == nil {
			r.Body = io.NopCloser(br)
			if err := parseJSON(r, &body); err != nil {
				writeError(w, http.StatusBadRequest, "invalid request body")
				return
			}
		}
	}
	cur, err := s.entityService.GetSchema(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrSchemaNotFound) {
			writeError(w, http.StatusNotFound, "schema not found")
			return
		}
		s.logger.Error("failed to load schema", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load schema")
		return
	}
	rep, err := s.schemaImpact().Impact(r.Context(), cur, body.Schema, body.Renames)
	if err != nil {
		if errors.Is(err, entity.ErrInvalidSchema) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("failed to build schema impact", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to build impact report")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// refuseUnconfirmedBreaking answers 409 with the impact report when the
// update changes the schema in a breaking way and ?confirm_breaking is not the
// confirm token of the proposed schema. It reports whether it wrote the
// answer. Errors are left to UpdateSchema, which reports them properly.
func (s *Server) refuseUnconfirmedBreaking(w http.ResponseWriter, r *http.Request, id uuid.UUID, input *entity.UpdateSchemaInput) bool {
	if input.Schema == nil {
		return false
	}
	cur, err := s.entityService.GetSchema(r.Context(), id)
	if err != nil || (cur.IsBuiltin && cur.Slug != entity.PersonSchemaSlug) {
		return false
	}
	changes, err := entity.DiffSchemas(cur.Schema, *input.Schema, nil)
	if err != nil || !entity.BreakingChanges(changes) {
		return false
	}
	token, err := entity.ConfirmToken(cur.Schema, *input.Schema)
	if err != nil || r.URL.Query().Get("confirm_breaking") == token {
		return false
	}
	rep, err := s.schemaImpact().Impact(r.Context(), cur, *input.Schema, nil)
	if err != nil {
		s.logger.Error("failed to build schema impact", "error", err)
		rep = &schemaimpact.Report{Type: cur.Slug, Confirm: token, Breaking: true, Changes: changes}
	}
	writeJSON(w, http.StatusConflict, map[string]any{"error": "breaking schema change", "impact": rep})
	return true
}
