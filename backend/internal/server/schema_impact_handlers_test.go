package server

import (
	"context"
	"encoding/json/jsontext"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// impactSchemaRepo keeps one schema in memory. The embedded interface is nil:
// a method the handlers should not reach panics.
type impactSchemaRepo struct {
	entity.SchemaRepository
	cur *entity.EntitySchema
}

func (r *impactSchemaRepo) GetByID(context.Context, uuid.UUID) (*entity.EntitySchema, error) {
	return r.cur, nil
}
func (r *impactSchemaRepo) GetByIDForUpdate(context.Context, pgx.Tx, uuid.UUID) (*entity.EntitySchema, error) {
	return r.cur, nil
}
func (r *impactSchemaRepo) InTx(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }
func (r *impactSchemaRepo) UpdateTx(_ context.Context, _ pgx.Tx, _ uuid.UUID, in *entity.UpdateSchemaInput) (*entity.EntitySchema, error) {
	if in.Schema != nil {
		r.cur.Schema = *in.Schema
	}
	return r.cur, nil
}

const impactOld = `{"type":"object","properties":{"venue":{"type":"string"},"seats":{"type":"integer"}},"required":["venue"]}`

func impactRig() (*Server, *impactSchemaRepo, string) {
	id := uuid.New()
	repo := &impactSchemaRepo{cur: &entity.EntitySchema{ID: id, Name: "Event", Slug: "event", Schema: jsontext.Value(impactOld), Settings: jsontext.Value(`{}`)}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &Server{logger: logger, entityService: entity.NewService(repo, nil, logger)}, repo, id.String()
}

func impactCall(h http.HandlerFunc, method, id, query, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/schemas/"+id+query, strings.NewReader(body))
	req.SetPathValue("id", id)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func schemaBody(schema string) string { return `{"schema":` + schema + `}` }

const impactBreaking = `{"type":"object","properties":{"venue":{"type":"string"}},"required":["venue"]}`

func TestSchemaImpactEndpoint(t *testing.T) {
	s, _, id := impactRig()
	rec := impactCall(s.handleSchemaImpact, "POST", id, "", `{"schema":`+impactBreaking+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var rep struct {
		Type     string `json:"type"`
		Breaking bool   `json:"breaking"`
		Confirm  string `json:"confirm"`
		Changes  []struct {
			Field string `json:"field"`
			Kind  string `json:"kind"`
		} `json:"changes"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &rep, jsonx.Stored); err != nil {
		t.Fatal(err)
	}
	if rep.Type != "event" || !rep.Breaking || rep.Confirm == "" || len(rep.Changes) != 1 || rep.Changes[0].Field != "seats" || rep.Changes[0].Kind != "removed" {
		t.Fatalf("%s", rec.Body)
	}
	// No body: the current dependents only.
	rec = impactCall(s.handleSchemaImpact, "POST", id, "", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"proposed"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestBreakingSchemaUpdateNeedsConfirm(t *testing.T) {
	s, repo, id := impactRig()
	body := schemaBody(impactBreaking)
	for _, method := range []string{"PUT", "PATCH"} {
		rec := impactCall(s.handleUpdateSchema, method, id, "", body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "breaking schema change") || !strings.Contains(rec.Body.String(), `"impact"`) {
			t.Fatalf("%s: %d %s", method, rec.Code, rec.Body)
		}
		if string(repo.cur.Schema) != impactOld {
			t.Fatalf("%s wrote the schema", method)
		}
	}
	if rec := impactCall(s.handleUpdateSchema, "PUT", id, "?confirm_breaking=0000", body); rec.Code != http.StatusConflict {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	other := `{"type":"object","properties":{"venue":{"type":"string"},"seats":{"type":"integer"},"city":{"type":"string"}},"required":["venue"]}`
	stale, err := entity.ConfirmToken(jsontext.Value(other), jsontext.Value(impactBreaking))
	if err != nil {
		t.Fatal(err)
	}
	if rec := impactCall(s.handleUpdateSchema, "PUT", id, "?confirm_breaking="+stale, body); rec.Code != http.StatusConflict {
		t.Fatalf("token of another current schema: %d", rec.Code)
	}
	token, err := entity.ConfirmToken(jsontext.Value(impactOld), jsontext.Value(impactBreaking))
	if err != nil {
		t.Fatal(err)
	}
	rec := impactCall(s.handleUpdateSchema, "PUT", id, "?confirm_breaking="+token, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body)
	}
	if string(repo.cur.Schema) != impactBreaking {
		t.Fatal("confirmed update did not write")
	}
}

func TestNonBreakingSchemaUpdateNeedsNoConfirm(t *testing.T) {
	s, _, id := impactRig()
	added := `{"type":"object","properties":{"venue":{"type":"string"},"seats":{"type":"integer"},"city":{"type":"string"}},"required":["venue"]}`
	if rec := impactCall(s.handleUpdateSchema, "PUT", id, "", schemaBody(added)); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := impactCall(s.handleUpdateSchema, "PATCH", id, "", `{"name":"Gig"}`); rec.Code != http.StatusOK {
		t.Fatalf("name only: %d %s", rec.Code, rec.Body)
	}
}

func TestBreakingUpdateOfPersonNeedsConfirm(t *testing.T) {
	s, repo, id := impactRig()
	repo.cur.Slug, repo.cur.IsBuiltin = entity.PersonSchemaSlug, true
	if rec := impactCall(s.handleUpdateSchema, "PUT", id, "", schemaBody(impactBreaking)); rec.Code != http.StatusConflict {
		t.Fatalf("person: %d %s", rec.Code, rec.Body)
	}
	repo.cur.Slug = "page"
	if rec := impactCall(s.handleUpdateSchema, "PUT", id, "", schemaBody(impactBreaking)); rec.Code == http.StatusConflict {
		t.Fatal("other built-in types are not gated")
	}
}

func TestImpactWithEmptyChunkedBody(t *testing.T) {
	s, _, id := impactRig()
	req := httptest.NewRequest("POST", "/api/v1/schemas/"+id+"/impact", strings.NewReader(""))
	req.ContentLength = -1
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	s.handleSchemaImpact(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
