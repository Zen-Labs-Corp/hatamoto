package pluginhost

import (
	"context"
	"errors"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/sdk"
)

// readOnlySource is a content source that refuses writes.
type readOnlySource struct{}

func (readOnlySource) At() (time.Time, bool)                         { return time.Time{}, true }
func (readOnlySource) ReadOnly() bool                                { return true }
func (readOnlySource) Relation(string) string                        { return "" }
func (readOnlySource) Tables() []string                              { return nil }
func (readOnlySource) Memo(string, func() (any, error)) (any, error) { return nil, nil }

// readOnlyDenied lists every registered function that is refused while viewing the past.
// A new host function must be added here or to readOnlyFns, so each gets a decision.
var readOnlyDenied = []string{
	sdk.FnRunInfo, sdk.FnRunCheckpoint, sdk.FnRunProgress, sdk.FnRunFinish, sdk.FnRunFail,
	sdk.FnHTTPFetch, sdk.FnPackagesInspect, sdk.FnUploadRead, sdk.FnBufferPut, sdk.FnMediaImportURL,
	sdk.FnBufferGet, sdk.FnBufferList,
	sdk.FnChangesetEntityUpsert, sdk.FnChangesetTermUpsert, sdk.FnChangesetPersonUpsert,
	sdk.FnChangesetMediaAttach, sdk.FnChangesetMenuUpsert, sdk.FnChangesetRedirectUpsert,
	sdk.FnChangesetDelete, sdk.FnChangesetPropose, sdk.FnChangesetMediaAlt,
	sdk.FnChangesetEntitySuggest, sdk.FnChangesetEntitySuggestions,
	sdk.FnKVSet, sdk.FnKVDelete, sdk.FnDBExec, sdk.FnMailSend,
	sdk.FnEntitiesCreate, sdk.FnEntitiesUpdate, sdk.FnEntitiesDelete,
	sdk.FnCommentsMarkDead, sdk.FnCommentsRestore, sdk.FnCommentsSetRank, sdk.FnCommentsSetViewer,
	sdk.FnCommentsIdentityEnsure, sdk.FnCommentsIdentityRevoke,
	sdk.FnFormsFileLink, sdk.FnMediaSign, sdk.FnMediaBundle, sdk.FnEventsEmit,
}

func TestReadOnlyGateCoversEveryFunction(t *testing.T) {
	denied := map[string]bool{}
	for _, fn := range readOnlyDenied {
		if readOnlyFns[fn] {
			t.Errorf("%s is both allowed and denied while viewing the past", fn)
		}
		denied[fn] = true
	}
	for fn := range hostFns {
		if !readOnlyFns[fn] && !denied[fn] {
			t.Errorf("host function %q has no read-only decision: add it to readOnlyFns or readOnlyDenied", fn)
		}
	}
	for fn := range fnPhases {
		if !readOnlyFns[fn] && !denied[fn] {
			t.Errorf("classified function %q has no read-only decision", fn)
		}
	}
	for fn := range readOnlyFns {
		if _, ok := fnPhases[fn]; !ok {
			t.Errorf("read-only function %q is not a known host function", fn)
		}
	}
}

func TestReadOnlyGate(t *testing.T) {
	ro := contentsource.With(context.Background(), readOnlySource{})
	for _, fn := range readOnlyDenied {
		err := phaseGate(ro, fn)
		var he *sdk.HostError
		if err == nil || !errors.As(err, &he) || he.Code != sdk.ErrPhaseDenied {
			t.Errorf("%s while viewing the past: %v, want %s", fn, err, sdk.ErrPhaseDenied)
		}
	}
	for fn := range readOnlyFns {
		if err := phaseGate(ro, fn); err != nil && !isRunOnlyRefusal(fn) {
			t.Errorf("%s while viewing the past: %v, want allowed", fn, err)
		}
	}

	// Live behaviour is unchanged: writes pass the gate outside a run.
	live := context.Background()
	if err := phaseGate(live, sdk.FnKVSet); err != nil {
		t.Errorf("live kv.set: %v", err)
	}
	if err := phaseGate(live, sdk.FnEntitiesCreate); err != nil {
		t.Errorf("live entities.create: %v", err)
	}
}

// isRunOnlyRefusal: a run-only read (entities.slug_taken) stays refused outside a run.
func isRunOnlyRefusal(fn string) bool { return runOnly[fn] }
