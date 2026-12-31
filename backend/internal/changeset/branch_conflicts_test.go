package changeset

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func mustEntityPayload(t *testing.T, m map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBranchExcludedLiveIDsIncludesDeletesAndValidUpserts(t *testing.T) {
	delID := uuid.New()
	movedID := uuid.New()
	badPayloadID := uuid.New()

	items := []BranchItem{
		{ID: 1, Kind: KindEntity, Op: OpDelete, TargetID: delID.String()},
		{
			ID:       2,
			Kind:     KindEntity,
			Op:       OpUpsert,
			TargetID: movedID.String(),
			Payload:  mustEntityPayload(t, map[string]any{"schema": "page", "slug": "new-url", "locale": "en"}),
		},
		{
			ID:       3,
			Kind:     KindEntity,
			Op:       OpUpsert,
			TargetID: badPayloadID.String(),
			Payload:  json.RawMessage(`{invalid`),
		},
		{
			ID:        4,
			Kind:      KindEntity,
			Op:        OpUpsert,
			SourceKey: "new-entry",
			Payload:   mustEntityPayload(t, map[string]any{"schema": "page", "slug": "old-url", "locale": "en"}),
		},
	}

	got := branchExcludedLiveIDs(items)
	gotSet := map[uuid.UUID]bool{}
	for _, id := range got {
		gotSet[id] = true
	}
	if !gotSet[delID] {
		t.Errorf("deleted id %s missing from excluded live ids", delID)
	}
	if !gotSet[movedID] {
		t.Errorf("upserted id %s missing from excluded live ids", movedID)
	}
	if gotSet[badPayloadID] {
		t.Errorf("unreadable payload id %s should not be excluded", badPayloadID)
	}
	if len(got) != 2 {
		t.Errorf("len(excluded) = %d, want 2", len(got))
	}
}

func TestBranchPeerURLClashes(t *testing.T) {
	parentA := uuid.New()
	parentB := uuid.New()
	movedID := uuid.New()

	t.Run("two new pages claiming the same URL clash", func(t *testing.T) {
		items := []BranchItem{
			{ID: 10, Kind: KindEntity, Op: OpUpsert, SourceKey: "new-1", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "about", "locale": "en"})},
			{ID: 11, Kind: KindEntity, Op: OpUpsert, SourceKey: "new-2", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "about", "locale": "en"})},
		}
		claims := extractURLClaims(items)
		got := branchPeerURLClashes(claims, claims, map[string]bool{"page": false}, "en")
		if got[10] != "new-2" || got[11] != "new-1" {
			t.Fatalf("clashes = %v, want 10->new-2 and 11->new-1", got)
		}
	})

	t.Run("page A moves off /x and page B takes /x has no peer clash", func(t *testing.T) {
		items := []BranchItem{
			{ID: 20, Kind: KindEntity, Op: OpUpsert, TargetID: movedID.String(), Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "y", "locale": "en"})},
			{ID: 21, Kind: KindEntity, Op: OpUpsert, SourceKey: "new-b", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "x", "locale": "en"})},
		}
		claims := extractURLClaims(items)
		got := branchPeerURLClashes(claims, claims, map[string]bool{"page": false}, "en")
		if len(got) != 0 {
			t.Fatalf("clashes = %v, want none", got)
		}
	})

	t.Run("different languages allowed, und clashes with language", func(t *testing.T) {
		items := []BranchItem{
			{ID: 30, Kind: KindEntity, Op: OpUpsert, SourceKey: "p-fr", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "news", "locale": "fr"})},
			{ID: 31, Kind: KindEntity, Op: OpUpsert, SourceKey: "p-es", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "news", "locale": "es"})},
		}
		claims := extractURLClaims(items)
		if got := branchPeerURLClashes(claims, claims, map[string]bool{}, "en"); len(got) != 0 {
			t.Fatalf("fr vs es clashes = %v, want none", got)
		}
		items = append(items, BranchItem{
			ID: 32, Kind: KindEntity, Op: OpUpsert, SourceKey: "p-und", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "news", "locale": "und"}),
		})
		claims = extractURLClaims(items)
		got := branchPeerURLClashes(claims, claims, map[string]bool{}, "en")
		if got[32] == "" || got[30] == "" {
			t.Fatalf("und vs fr clashes = %v, want both to clash", got)
		}
	})

	t.Run("nested schema scopes clashes by parent", func(t *testing.T) {
		items := []BranchItem{
			{ID: 40, Kind: KindEntity, Op: OpUpsert, SourceKey: "c1", Payload: mustEntityPayload(t, map[string]any{"schema": "doc", "slug": "intro", "parent_id": parentA})},
			{ID: 41, Kind: KindEntity, Op: OpUpsert, SourceKey: "c2", Payload: mustEntityPayload(t, map[string]any{"schema": "doc", "slug": "intro", "parent_id": parentB})},
			{ID: 42, Kind: KindEntity, Op: OpUpsert, SourceKey: "c3", Payload: mustEntityPayload(t, map[string]any{"schema": "doc", "slug": "intro", "parent_id": parentA})},
		}
		claims := extractURLClaims(items)
		got := branchPeerURLClashes(claims, claims, map[string]bool{"doc": true}, "en")
		if got[40] != "c3" || got[42] != "c1" || got[41] != "" {
			t.Fatalf("nested clashes = %v, want 40<->42 only", got)
		}
	})

	t.Run("single-item check detects peer clash", func(t *testing.T) {
		items := []BranchItem{
			{ID: 50, Kind: KindEntity, Op: OpUpsert, SourceKey: "k1", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "dup"})},
			{ID: 51, Kind: KindEntity, Op: OpUpsert, SourceKey: "k2", Payload: mustEntityPayload(t, map[string]any{"schema": "page", "slug": "dup"})},
		}
		peers := extractURLClaims(items)
		got := branchPeerURLClashes(peers[:1], peers, map[string]bool{}, "en")
		if len(got) != 1 || got[50] != "k2" {
			t.Fatalf("single-item peer clash = %v, want 50->k2", got)
		}
	})
}
