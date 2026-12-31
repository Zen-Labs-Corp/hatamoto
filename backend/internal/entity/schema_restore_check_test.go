package entity

import (
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"testing"
)

func TestCheckRestoreFields(t *testing.T) {
	svc := NewService(nil, nil, slog.Default())
	noContent := jsontext.Value(`{"type":"object","properties":{"a":{"type":"string"}}}`)
	post := jsontext.Value(`{"editor":"post"}`)

	if err := svc.CheckRestoreFields(&EntitySchema{Slug: "doc", Schema: noContent}, noContent); err != nil {
		t.Errorf("plain type: %v", err)
	}
	if err := svc.CheckRestoreFields(&EntitySchema{Slug: "doc", Settings: post}, noContent); err == nil {
		t.Error("fields without content under the post editor must be refused")
	}
	if err := svc.CheckRestoreFields(&EntitySchema{Slug: "other", IsBuiltin: true}, noContent); !errors.Is(err, ErrCannotModifyBuiltin) {
		t.Errorf("built-in: %v, want ErrCannotModifyBuiltin", err)
	}
}
