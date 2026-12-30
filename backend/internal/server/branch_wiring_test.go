package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/cdnpurge"
	"hatamoto.dev/core/internal/changeset"
)

// branchPurgeTarget records the requests the purge runner sends.
type branchPurgeTarget struct {
	mu   sync.Mutex
	reqs []cdnpurge.Request
}

// Name names the recording target.
func (*branchPurgeTarget) Name() string { return "branch-test" }

// Send records r.
func (t *branchPurgeTarget) Send(_ context.Context, r cdnpurge.Request) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reqs = append(t.reqs, r)
	return nil
}

// noPurgeURLs resolves every purge item to no URL.
type noPurgeURLs struct{}

// URLs returns no URLs.
func (noPurgeURLs) URLs(context.Context, cdnpurge.Item) []string { return nil }

// TestAfterBranchLivePurgesAllForNonEntryKinds checks that only a merge of non-entity kinds queues a purge of every page.
func TestAfterBranchLivePurgesAllForNonEntryKinds(t *testing.T) {
	for name, c := range map[string]struct {
		kinds   map[changeset.Kind]int
		wantAll bool
	}{
		"entities only": {map[changeset.Kind]int{changeset.KindEntity: 3}, false},
		"menu":          {map[changeset.Kind]int{changeset.KindEntity: 1, changeset.KindMenu: 1}, true},
		"none":          {map[changeset.Kind]int{changeset.KindMenu: 0}, false},
	} {
		t.Run(name, func(t *testing.T) {
			tgt := &branchPurgeTarget{}
			s := &Server{purge: cdnpurge.New(noPurgeURLs{}, []cdnpurge.Target{tgt}, nil, cdnpurge.Options{Backoff: []time.Duration{0, 0}})}
			s.afterBranchLive(context.Background(), c.kinds)
			s.purge.Flush(context.Background())
			all := false
			for _, r := range tgt.reqs {
				all = all || r.All
			}
			if all != c.wantAll {
				t.Fatalf("purge all = %v, want %v (requests %+v)", all, c.wantAll, tgt.reqs)
			}
		})
	}
}
