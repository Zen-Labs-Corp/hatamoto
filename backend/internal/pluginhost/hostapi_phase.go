package pluginhost

import (
	"context"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/sdk"
)

// phaseSet is the set of run phases a host function may be called in.
type phaseSet uint8

const (
	phNone  phaseSet = 0
	phFetch phaseSet = 1 << iota
	phTransform
	phBoth = phFetch | phTransform
)

func (p phaseSet) allows(phase string) bool {
	switch phase {
	case sdk.RunPhaseFetch:
		return p&phFetch != 0
	case sdk.RunPhaseTransform:
		return p&phTransform != 0
	}
	return false
}

// fnPhases classifies every host function by the run phase it may be called
// in. Inside a run a function missing here is denied (default deny), and a
// test fails when a registered function has no entry.
//
//   - fetch collects data from the outside: network, the owner's upload, the
//     buffer it fills. Of the site it reads only public published entities
//     and media (SDK 0.18), never drafts, terms, menus, redirects or forms.
//   - transform turns the buffer into staged content. It reads the published
//     site but cannot reach the network.
//   - plugin storage (kv, db), mail and private form data are closed in both,
//     except the store reads of an approved cron run, see phaseGate.
var fnPhases = map[string]phaseSet{
	"permissions":     phBoth,
	sdk.FnLog:         phBoth,
	sdk.FnSettingsGet: phBoth,

	sdk.FnRunInfo:       phBoth,
	sdk.FnRunCheckpoint: phBoth,
	sdk.FnRunProgress:   phBoth,
	sdk.FnRunFinish:     phBoth,
	sdk.FnRunFail:       phBoth,

	sdk.FnHTTPFetch:         phFetch,
	sdk.FnPackagesInspect:   phFetch,
	sdk.FnUploadRead:        phFetch,
	sdk.FnBufferPut:         phFetch,
	sdk.FnMediaImportURL:    phFetch,
	sdk.FnBufferGet:         phTransform,
	sdk.FnBufferList:        phTransform,
	sdk.FnSiteInfo:          phTransform,
	sdk.FnEntitiesSlugTaken: phTransform,

	// Content reads are open in fetch too, but there they see only what an
	// anonymous visitor sees (runSeesOnlyPublished and the run checks in the
	// handlers) and each step may make MaxFetchReads of them.
	sdk.FnEntitiesGet:          phBoth,
	sdk.FnEntitiesList:         phBoth,
	sdk.FnEntitiesTranslations: phBoth,
	sdk.FnTermsList:            phTransform,
	sdk.FnTermsGet:             phTransform,
	sdk.FnMenusGet:             phTransform,
	sdk.FnMenusList:            phTransform,
	sdk.FnMediaGet:             phBoth,
	sdk.FnMediaList:            phBoth,
	sdk.FnRedirectsList:        phTransform,

	sdk.FnChangesetEntityUpsert:   phTransform,
	sdk.FnChangesetTermUpsert:     phTransform,
	sdk.FnChangesetPersonUpsert:   phTransform,
	sdk.FnChangesetMediaAttach:    phTransform,
	sdk.FnChangesetMenuUpsert:     phTransform,
	sdk.FnChangesetRedirectUpsert: phTransform,
	sdk.FnChangesetDelete:         phTransform,
	sdk.FnChangesetPropose:        phTransform,
	sdk.FnChangesetMediaAlt:       phTransform,

	sdk.FnChangesetEntitySuggest:     phTransform,
	sdk.FnChangesetEntitySuggestions: phBoth,

	sdk.FnKVGet:          phNone,
	sdk.FnKVSet:          phNone,
	sdk.FnKVDelete:       phNone,
	sdk.FnKVList:         phNone,
	sdk.FnDBQuery:        phNone,
	sdk.FnDBExec:         phNone,
	sdk.FnMailSend:       phNone,
	sdk.FnFormsList:      phNone,
	sdk.FnCommentsThread: phNone,
	sdk.FnCommentsCounts: phNone,

	// SDK 0.27: writes and moderation never happen inside a run.
	sdk.FnEntitiesCreate: phNone, sdk.FnEntitiesUpdate: phNone, sdk.FnEntitiesDelete: phNone,
	sdk.FnCommentsMarkDead: phNone, sdk.FnCommentsRestore: phNone,
	sdk.FnCommentsSetRank: phNone, sdk.FnCommentsSetViewer: phNone,
	sdk.FnCommentsByAuthor: phNone, sdk.FnCommentsSubtree: phNone,
	sdk.FnFormsSubmissions: phNone,
	sdk.FnFormsFileLink:    phNone,
	sdk.FnMediaSign:        phNone,
	sdk.FnMediaBundle:      phNone,
	sdk.FnAccessVisitor:    phNone,

	// SDK 0.29: account identity is a live-request matter, never a run's.
	sdk.FnCommentsIdentityEnsure: phNone, sdk.FnCommentsIdentityRevoke: phNone,

	// SDK 0.30: sealing is plain computation, callable from any hook.
	sdk.FnDataSeal: phNone, sdk.FnDataOpen: phNone,

	// SDK 0.35: an emit belongs to a hook call, never to a run.
	sdk.FnEventsEmit: phNone,
}

// runOnly are the functions that exist only inside a run. They carry no
// permission: the run context is their gate.
var runOnly = map[string]bool{
	sdk.FnRunInfo: true, sdk.FnRunCheckpoint: true, sdk.FnRunProgress: true, sdk.FnRunFinish: true, sdk.FnRunFail: true,
	sdk.FnUploadRead: true, sdk.FnBufferPut: true, sdk.FnBufferGet: true, sdk.FnBufferList: true,
	sdk.FnMediaImportURL: true, sdk.FnEntitiesSlugTaken: true,
	sdk.FnChangesetEntityUpsert: true, sdk.FnChangesetTermUpsert: true, sdk.FnChangesetPersonUpsert: true,
	sdk.FnChangesetMediaAttach: true, sdk.FnChangesetMenuUpsert: true, sdk.FnChangesetRedirectUpsert: true,
	sdk.FnChangesetDelete: true, sdk.FnChangesetPropose: true, sdk.FnChangesetMediaAlt: true,
	sdk.FnChangesetEntitySuggest: true, sdk.FnChangesetEntitySuggestions: true,
}

// shapeChecked are the functions outside runOnly that keep the run functions'
// argument bounds: site.info had them in 0.17 and still rejects hostile
// arguments from any hook.
var shapeChecked = map[string]bool{sdk.FnSiteInfo: true}

// removedFns are the direct write functions SDK 0.17 removed, with the
// changeset function that replaces each. Calling one is `unavailable`, not
// `unknown_function`, so a plugin built for an older SDK sees why. SDK 0.27
// reuses entities.create, entities.update and entities.delete under
// entities.write.own, so they are no longer listed; the permission
// entities.write stays removed.
var removedFns = map[string]string{
	"entities.set_status": sdk.FnChangesetEntityUpsert,
	"terms.save":          sdk.FnChangesetTermUpsert,
	"terms.delete":        sdk.FnChangesetDelete,
	"menus.save":          sdk.FnChangesetMenuUpsert,
	"menus.add_item":      sdk.FnChangesetMenuUpsert,
	"menus.delete_item":   sdk.FnChangesetMenuUpsert,
	"media.upload":        sdk.FnMediaImportURL,
	"redirects.create":    sdk.FnChangesetRedirectUpsert,
	"redirects.delete":    sdk.FnChangesetDelete,
}

// MaxFetchReads is how many content reads one fetch step may make.
const MaxFetchReads = 200

// fetchReads are the content reads that count against MaxFetchReads.
var fetchReads = map[string]bool{
	sdk.FnEntitiesGet: true, sdk.FnEntitiesList: true, sdk.FnEntitiesTranslations: true,
	sdk.FnMediaGet: true, sdk.FnMediaList: true,
}

// runStoreReads are the only storage functions a run may call, in the
// transform phase of a cron started run whose approval carries read_store.
var runStoreReads = map[string]bool{sdk.FnKVGet: true, sdk.FnKVList: true, sdk.FnDBQuery: true}

// readOnlyFns are the host functions a plugin may call while the site renders from a
// read-only content source (a past view): pure reads and computation. Every other
// function is refused there, so a hook cannot write on behalf of a view of the past.
var readOnlyFns = map[string]bool{
	"permissions": true, sdk.FnLog: true, sdk.FnSettingsGet: true, sdk.FnSiteInfo: true,
	sdk.FnEntitiesGet: true, sdk.FnEntitiesList: true, sdk.FnEntitiesTranslations: true, sdk.FnEntitiesSlugTaken: true,
	sdk.FnTermsList: true, sdk.FnTermsGet: true, sdk.FnMenusGet: true, sdk.FnMenusList: true,
	sdk.FnMediaGet: true, sdk.FnMediaList: true, sdk.FnRedirectsList: true,
	sdk.FnKVGet: true, sdk.FnKVList: true, sdk.FnDBQuery: true,
	sdk.FnFormsList: true, sdk.FnFormsSubmissions: true,
	sdk.FnCommentsThread: true, sdk.FnCommentsCounts: true, sdk.FnCommentsByAuthor: true, sdk.FnCommentsSubtree: true,
	sdk.FnAccessVisitor: true, sdk.FnDataSeal: true, sdk.FnDataOpen: true,
}

// phaseGate is the single run/phase check every host call passes. Outside a
// run, run-only functions are refused and everything else behaves as it
// always did. Inside a run only the functions classified for the current
// phase are allowed.
func phaseGate(ctx context.Context, name string) error {
	if contentsource.ReadOnly(ctx) && !readOnlyFns[name] {
		return herr(sdk.ErrPhaseDenied, "%s is not available while viewing the past", name)
	}
	rc, inRun := RunFrom(ctx)
	if !inRun {
		if runOnly[name] {
			return herr(sdk.ErrPhaseDenied, "%s is only available inside a run", name)
		}
		return nil
	}
	storeRead := rc.Phase == sdk.RunPhaseTransform && rc.ReadStore && runStoreReads[name]
	if !storeRead && !fnPhases[name].allows(rc.Phase) {
		return herr(sdk.ErrPhaseDenied, "%s is not available in the %s phase", name, rc.Phase)
	}
	if rc.Phase == sdk.RunPhaseFetch && fetchReads[name] && rc.Reads != nil && rc.Reads.Add(1) > MaxFetchReads {
		return herr(sdk.ErrRateLimited, "a fetch step may make at most %d content reads", MaxFetchReads)
	}
	return nil
}
