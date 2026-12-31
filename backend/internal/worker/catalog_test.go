package worker

import (
	"slices"
	"testing"
)

func TestCatalogIDsUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range Catalog {
		if d.ID == "" || d.Name == "" || d.Schedule == "" {
			t.Errorf("incomplete entry %+v", d)
		}
		if seen[d.ID] {
			t.Errorf("duplicate id %q", d.ID)
		}
		seen[d.ID] = true
		if IsPluginJob(d.ID) {
			t.Errorf("%q: plugin ids are not catalogue jobs", d.ID)
		}
	}
}

func TestCatalogSafeSet(t *testing.T) {
	var got []string
	for _, d := range Catalog {
		if d.Safe {
			got = append(got, d.ID)
		}
	}
	slices.Sort(got)
	want := []string{"agent_hits_maintenance", "changeset_sweep", "entity_versions", "history_retention", "plugin_event_prune", "prune", "publish",
		"retention_purge", "traffic_prune", "trash_purge", "update_check", "webhook_prune"}
	if !slices.Equal(got, want) {
		t.Fatalf("safe jobs = %v, want %v (a new job is not safe until decided)", got, want)
	}
}

func TestSwitchJobs(t *testing.T) {
	got := SwitchJobs()
	if len(got) != 27 || !slices.Contains(got, "trash_purge") || !slices.Contains(got, "history_retention") || !slices.Contains(got, "comment_notify") || slices.Contains(got, "core:preload") || !slices.Contains(got, "comment_drafts_purge") || !slices.Contains(got, "backup_offsite") || !slices.Contains(got, "entry_refs_rebuild") || !slices.Contains(got, "preview_sweep") || !slices.Contains(got, "preview_pin_digest") {
		t.Fatalf("SwitchJobs = %v", got)
	}
}

func TestCatalogClaimSet(t *testing.T) {
	var got []string
	for _, d := range Catalog {
		if d.Claim {
			got = append(got, d.ID)
		}
	}
	slices.Sort(got)
	want := []string{"agent_hits_maintenance", "agent_hits_partition", "changeset_sweep", "comment_drafts_purge",
		"entity_versions", "entry_refs_rebuild", "history_retention", "plugin_event_prune", "preview_pin_digest", "preview_sweep", "prune", "retention_purge", "traffic_prune", "trash_purge", "webhook_prune"}
	if !slices.Equal(got, want) {
		t.Fatalf("claimed jobs = %v, want %v (a claimed job is decided, not defaulted)", got, want)
	}
}
