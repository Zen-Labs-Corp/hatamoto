package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seo"
)

type secretRow struct{}

func (secretRow) Scan(...any) error { return errors.New("pg: password=secret unreachable") }

// brokenSEODB makes every SEO settings read fail.
type brokenSEODB struct{}

func (brokenSEODB) QueryRow(context.Context, string, ...any) pgx.Row { return secretRow{} }
func (brokenSEODB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("unreachable")
}

// listOnlyRepo is a schema repository that only lists; any other call panics.
type listOnlyRepo struct {
	entity.SchemaRepository
	lister func(context.Context) ([]*entity.EntitySchema, error)
}

func (r listOnlyRepo) List(ctx context.Context) ([]*entity.EntitySchema, error) { return r.lister(ctx) }

// When the SEO settings or the URL snapshot cannot be read, the public content
// routes must not guess "indexable": they answer a generic, uncached 503 and
// never reach the entity store (the Server has no database, so a fail-open
// handler would panic or answer 200).
func TestPublicContentFailsClosedWhenVisibilityUnreadable(t *testing.T) {
	post := &entity.EntitySchema{Slug: "post"}
	good := func(context.Context) ([]*entity.EntitySchema, error) { return []*entity.EntitySchema{post}, nil }
	bad := func(context.Context) ([]*entity.EntitySchema, error) { return nil, errors.New("pg: password=secret") }

	cases := []struct {
		name    string
		lister  func(context.Context) ([]*entity.EntitySchema, error)
		seoDown bool
		paths   []string
	}{
		{"seo settings unreadable", good, true, []string{"/content/post", "/content/post/hello"}},
		{"url snapshot unreadable", bad, false, []string{"/content/post", "/content/post/hello", "/terms/tag"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := entity.NewService(listOnlyRepo{lister: tc.lister}, nil, slog.Default())
			s := &Server{logger: slog.Default(), entityService: svc}
			if tc.seoDown {
				s.seoStore = seo.NewStore(brokenSEODB{})
			}
			mux := http.NewServeMux()
			mux.HandleFunc("GET /content/{schema}", s.handlePublicContentList)
			mux.HandleFunc("GET /content/{schema}/{slug}", s.handlePublicContentItem)
			mux.HandleFunc("GET /terms/{kind}", s.handlePublicTermsList)
			for _, p := range tc.paths {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
				if rec.Code != http.StatusServiceUnavailable {
					t.Errorf("%s: status %d, want 503", p, rec.Code)
				}
				if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
					t.Errorf("%s: Cache-Control %q, want no-store", p, cc)
				}
				if rec.Header().Get("ETag") != "" || strings.Contains(rec.Body.String(), "secret") ||
					strings.TrimSpace(rec.Body.String()) != `{"error":"service unavailable"}` {
					t.Errorf("%s: body %q (etag %q)", p, rec.Body, rec.Header().Get("ETag"))
				}
			}
		})
	}
}
