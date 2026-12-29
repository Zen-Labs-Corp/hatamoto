package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/middleware"
)

// handleListAPIKeys returns all API keys for the tenant.
func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.apiKeyService.List(r.Context())
	if err != nil {
		s.logger.Error("failed to list API keys", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list API keys")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"api_keys": keys,
		"total":    len(keys),
	})
}

// handleCreateAPIKey creates a new API key.
func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetClaims(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var input auth.CreateAPIKeyInput
	if err := parseJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	key, err := s.apiKeyService.Create(r.Context(), &claims.UserID, &input)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidScope) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("failed to create API key", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create API key")
		return
	}

	s.restUserAudit(r, admin.AuditAPIKeyCreated, restAPIKeyTarget(key.ID), restAPIKeyCreatedDetail(key))

	// Return with the plain key (only shown once)
	writeJSON(w, http.StatusCreated, key)
}

// handleGetAPIKey retrieves an API key by ID.
func (s *Server) handleGetAPIKey(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid API key ID")
		return
	}

	key, err := s.apiKeyService.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, auth.ErrAPIKeyNotFound) {
			writeError(w, http.StatusNotFound, "API key not found")
			return
		}
		s.logger.Error("failed to get API key", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get API key")
		return
	}

	writeJSON(w, http.StatusOK, key)
}

// handleUpdateAPIKey modifies an API key.
func (s *Server) handleUpdateAPIKey(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid API key ID")
		return
	}

	var input auth.UpdateAPIKeyInput
	if err := parseJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	key, err := s.apiKeyService.Update(r.Context(), id, &input)
	if err != nil {
		if errors.Is(err, auth.ErrAPIKeyNotFound) {
			writeError(w, http.StatusNotFound, "API key not found")
			return
		}
		if errors.Is(err, auth.ErrInvalidScope) || errors.Is(err, auth.ErrInvalidRateLimit) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("failed to update API key", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update API key")
		return
	}

	s.restUserAudit(r, admin.AuditAPIKeyUpdated, restAPIKeyTarget(key.ID), restAPIKeyUpdatedDetail(key, &input))

	writeJSON(w, http.StatusOK, key)
}

// handleRevokeAPIKey revokes an API key.
func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid API key ID")
		return
	}

	claims, ok := middleware.GetClaims(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	err = s.apiKeyService.Revoke(r.Context(), id, &claims.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrAPIKeyNotFound) {
			writeError(w, http.StatusNotFound, "API key not found")
			return
		}
		s.logger.Error("failed to revoke API key", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to revoke API key")
		return
	}

	s.restUserAudit(r, admin.AuditAPIKeyRevoked, restAPIKeyTarget(id), map[string]any{})

	writeJSON(w, http.StatusOK, map[string]string{"message": "API key revoked"})
}

// handleDeleteAPIKey permanently removes an API key.
func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid API key ID")
		return
	}

	err = s.apiKeyService.Delete(r.Context(), id)
	if err != nil {
		if errors.Is(err, auth.ErrAPIKeyNotFound) {
			writeError(w, http.StatusNotFound, "API key not found")
			return
		}
		s.logger.Error("failed to delete API key", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete API key")
		return
	}

	s.restUserAudit(r, admin.AuditAPIKeyDeleted, restAPIKeyTarget(id), map[string]any{})

	writeJSON(w, http.StatusOK, map[string]string{"message": "API key deleted"})
}

// handleRegenerateAPIKey generates a new key value for an existing API key.
func (s *Server) handleRegenerateAPIKey(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid API key ID")
		return
	}

	plainKey, err := s.apiKeyService.Regenerate(r.Context(), id)
	if err != nil {
		if errors.Is(err, auth.ErrAPIKeyNotFound) {
			writeError(w, http.StatusNotFound, "API key not found")
			return
		}
		s.logger.Error("failed to regenerate API key", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to regenerate API key")
		return
	}

	// Get the updated key details
	key, err := s.apiKeyService.GetByID(r.Context(), id)
	if err != nil {
		s.logger.Error("failed to get API key after regeneration", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to retrieve API key")
		return
	}

	s.restUserAudit(r, admin.AuditAPIKeyRegenerated, restAPIKeyTarget(id), map[string]any{"name": key.Name, "prefix": key.KeyPrefix})

	writeJSON(w, http.StatusOK, &auth.APIKeyWithSecret{
		APIKey:   *key,
		PlainKey: plainKey,
	})
}

// handleGetAPIKeyScopes returns available API key scopes.
func (s *Server) handleGetAPIKeyScopes(w http.ResponseWriter, r *http.Request) {
	scopes := auth.ValidScopes()
	scopeList := make([]map[string]interface{}, len(scopes))

	descriptions := map[auth.APIKeyScope]string{
		auth.ScopeReadEntities:     "Read access to entities",
		auth.ScopeWriteEntities:    "Write access to entities (includes read)",
		auth.ScopeReadCitations:    "Read access to citation events",
		auth.ScopeReadReports:      "Read access to reports",
		auth.ScopeWriteReports:     "Write access to reports (includes read)",
		auth.ScopeReadQuerySuites:  "Read access to query suites",
		auth.ScopeWriteQuerySuites: "Write access to query suites (includes read)",
		auth.ScopeReadMedia:        "List media",
		auth.ScopeWriteMedia:       "Upload media",
		auth.ScopeWriteMenus:       "Create, change and delete menus and their items (includes listing menus)",
		auth.ScopeWriteRedirects:   "Create, change and delete redirects (includes listing redirects)",
		auth.ScopeWriteTerms:       "Create, change and delete tags and categories (includes listing terms; owner-created keys only)",
		auth.ScopeReadSEO:          "Read Settings > SEO values, the AI-crawler policy and the 404 log",
		auth.ScopeWriteSEO:         "Change Settings > SEO values and the AI-crawler policy (includes read)",
		auth.ScopeReadForms:        "Read forms and their submissions (contains personal data)",
		auth.ScopeWriteForms:       "Create, change and delete forms and their notification settings (includes listing forms; cannot list or open submissions, but can redirect, stop storing or delete them; owner-created keys only)",
		auth.ScopeWriteSettings:    "Read and change site settings, theme design tokens, tracking and site access (GET/PATCH /settings/site, GET/PUT /settings/site/theme, GET/PUT /settings/tracking, GET/PUT /settings/site-access; the notification email also receives submissions of forms without their own address; owner-created keys only)",
		auth.ScopeWriteThemes:      "Install (upload or registry), activate and list themes and read and change theme setting values (GET /themes, POST /themes/upload, POST /themes/install, POST /themes/{name}/activate, GET/PUT /themes/{name}/settings; owner-created keys only)",
		auth.ScopeReadComments:     "Read comments and the moderation queue",
		auth.ScopeWriteComments:    "Moderate and reply to comments",
		auth.ScopeAll:              "Full access to all resources",
	}

	for i, scope := range scopes {
		scopeList[i] = map[string]interface{}{
			"scope":       scope,
			"description": descriptions[scope],
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"scopes": scopeList,
	})
}

// restAPIKeyTarget is the audit target of a key: its id, never its value.
func restAPIKeyTarget(id uuid.UUID) string { return "api_key:" + id.String() }

// restAPIKeyCreatedDetail describes a new key by name, scopes, expiry and the
// visible prefix. The key value is never part of it.
func restAPIKeyCreatedDetail(k *auth.APIKeyWithSecret) map[string]any {
	scopes := make([]string, 0, len(k.Scopes))
	for _, sc := range k.Scopes {
		scopes = append(scopes, string(sc))
	}
	d := map[string]any{"name": k.Name, "scopes": scopes, "prefix": k.KeyPrefix, "expires": nil}
	if k.ExpiresAt != nil {
		d["expires"] = k.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return d
}

// restAPIKeyUpdatedDetail names the key and the fields the update set.
func restAPIKeyUpdatedDetail(k *auth.APIKey, in *auth.UpdateAPIKeyInput) map[string]any {
	changed := []string{}
	if in.Name != nil {
		changed = append(changed, "name")
	}
	if in.Description != nil {
		changed = append(changed, "description")
	}
	if in.Scopes != nil {
		changed = append(changed, "scopes")
	}
	if in.RateLimit != nil {
		changed = append(changed, "rate_limit")
	}
	if in.IsActive != nil {
		changed = append(changed, "is_active")
	}
	return map[string]any{"name": k.Name, "changed": changed}
}
