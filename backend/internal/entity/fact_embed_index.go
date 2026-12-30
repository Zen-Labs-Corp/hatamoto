package entity

import (
	"bytes"
	"encoding/json/jsontext"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/refindex"
)

func init() { refindex.SetEmbeds(indexEmbeds) }

// indexEmbeds adapts FactEmbeds to the ref index; attributes without "fact" are skipped undecoded.
func indexEmbeds(attrs jsontext.Value) []refindex.Ref {
	if !bytes.Contains(attrs, []byte("fact")) {
		return nil
	}
	var m map[string]any
	if err := jsonx.Unmarshal(attrs, &m, jsonx.StoredLoose); err != nil {
		return nil
	}
	facts := FactEmbeds(m)
	out := make([]refindex.Ref, 0, len(facts))
	for _, f := range facts {
		out = append(out, refindex.Ref{Path: f.Field, Value: f.Entry})
	}
	return out
}
