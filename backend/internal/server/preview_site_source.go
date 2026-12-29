package server

import (
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const previewEntitiesTable = "hatamoto_entities"

// previewSiteSource is the content state of a shared preview site: today's content with
// draft and scheduled entries read as published. It is built per request and never kept,
// so a revoked link and a live edit take effect at once.
type previewSiteSource struct {
	relation string // "" when drafts are not included

	mu   sync.Mutex
	memo map[string]any
}

func (p *previewSiteSource) At() (time.Time, bool) { return time.Time{}, false }
func (p *previewSiteSource) ReadOnly() bool        { return true }

func (p *previewSiteSource) Tables() []string {
	if p.relation == "" {
		return nil
	}
	return []string{previewEntitiesTable}
}

func (p *previewSiteSource) Relation(table string) string {
	if table == previewEntitiesTable {
		return p.relation
	}
	return ""
}

// Memo returns the value built for key; a failed build is not kept. Two racing first
// calls may both build; the first stored value wins.
func (p *previewSiteSource) Memo(key string, build func() (any, error)) (any, error) {
	p.mu.Lock()
	v, ok := p.memo[key]
	p.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if old, ok := p.memo[key]; ok {
		return old, nil
	}
	if p.memo == nil {
		p.memo = map[string]any{}
	}
	p.memo[key] = v
	return v, nil
}

// entitiesDraftsSQL is hatamoto_entities with draft and scheduled rows read as
// published; every other column, in table order, is passed through. The table is
// schema-qualified: the shadowing WITH clause is named like it.
func entitiesDraftsSQL(cols []string) string {
	var b strings.Builder
	b.WriteString("SELECT ")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		q := "e." + pgx.Identifier{c}.Sanitize()
		switch c {
		case "status":
			b.WriteString("CASE WHEN e.status IN ('draft','scheduled') THEN 'published' ELSE e.status END AS status")
		case "published_at":
			b.WriteString("CASE WHEN e.status IN ('draft','scheduled') THEN COALESCE(e.published_at, e.updated_at) ELSE e.published_at END AS published_at")
		default:
			b.WriteString(q)
		}
	}
	b.WriteString(" FROM public.hatamoto_entities e")
	return b.String()
}
