package sdk

import "strings"

// Action is a typed name token for a fire-and-forget hook. Actions run
// asynchronously after the event happened; a plugin's failure cannot affect
// the originating request. A plugin handles action "entity.published" by
// exporting the function "on_entity_published".
type Action[T any] struct{ Name string }

// Export is the wasm export a plugin provides to handle the action.
func (a Action[T]) Export() string { return ExportName("on_", a.Name) }

// Filter is a typed name token for a hook that transforms a value. Filters
// run synchronously in ascending priority order. A plugin handles filter
// "jsonld.enrich" by exporting "filter_jsonld_enrich": it receives the value
// as JSON and returns the (possibly modified) value as JSON.
type Filter[T any] struct{ Name string }

// Export is the wasm export a plugin provides to handle the filter.
func (f Filter[T]) Export() string { return ExportName("filter_", f.Name) }

// ExportName derives an export name from a hook name: the prefix followed by
// the hook name with every "." replaced by "_".
func ExportName(prefix, hook string) string {
	return prefix + strings.ReplaceAll(hook, ".", "_")
}

// Built-in hooks. Hook names and payload shapes are part of the SDK's
// compatibility surface (see docs/PLUGIN_API.md).
var (
	EntityCreated   = Action[EntityEvent]{"entity.created"}
	EntityUpdated   = Action[EntityEvent]{"entity.updated"}
	EntityPublished = Action[EntityEvent]{"entity.published"}
	EntityDeleted   = Action[EntityEvent]{"entity.deleted"}

	// ImportCompleted fires once after an import batch was stored. Imported
	// rows fire no entity.* action: a plugin that must see them all reacts
	// here and lists what changed through its host API.
	ImportCompleted = Action[ImportEvent]{"import.completed"}

	// AgentHit fires for every stored known-agent hit (any purpose; filter on
	// Purpose). The payload carries no IP address.
	AgentHit = Action[AgentHitEvent]{"agent.hit"}
	// AgentFirstCrawl fires once per entity, on the first served AI fetch
	// after it was recorded.
	AgentFirstCrawl = Action[AgentFirstCrawlEvent]{"agent.first_crawl"}

	// FormSubmitted fires after a public form submission was stored. It carries
	// the submitted fields, so it reaches only plugins granted forms.read.
	FormSubmitted = Action[FormSubmittedEvent]{"form.submitted"}
	// FormSubmissionPurged (SDK 0.39) fires after stored submissions were
	// removed: deleted one by one, purged at the end of the form's retention
	// period, or removed with their form. The payload holds ids only (no
	// answers, address or user agent), so a plugin that mirrors submissions
	// elsewhere can delete its copies. It reaches only plugins granted
	// forms.read.
	FormSubmissionPurged = Action[FormSubmissionPurgedEvent]{"form.submission.purged"}

	// CommentCreated fires after a comment was stored as pending or approved
	// (or its author confirmed it). It reaches only plugins granted comments.read.
	CommentCreated = Action[CommentEvent]{"comment.created"}
	// CommentApproved fires when a comment becomes approved, including auto-approval.
	// It reaches only plugins granted comments.read.
	CommentApproved = Action[CommentEvent]{"comment.approved"}
	// CommentSpam fires when a moderator marks a comment as spam. It reaches
	// only plugins granted comments.read.
	CommentSpam = Action[CommentEvent]{"comment.spam"}
	// CommentDeleted fires when a comment is trashed or deleted; the payload
	// holds ids and status only. It may arrive twice for one comment. It reaches
	// only plugins granted comments.read.
	CommentDeleted = Action[CommentEvent]{"comment.deleted"}
	// CommentUpdated (SDK 0.27) fires when a comment is edited, marked dead or
	// restored (never on a rank change). It reaches only plugins granted
	// comments.read.
	CommentUpdated = Action[CommentEvent]{"comment.updated"}

	JSONLDEnrich = Filter[JSONLDDoc]{"jsonld.enrich"}
	SitemapURLsF = Filter[SitemapURLs]{"sitemap.urls"}

	// RenderHead lets a plugin add tags to the <head> of server-rendered
	// pages. Tags are structured; the host builds and escapes the markup.
	RenderHead = Filter[HeadContext]{"render.head"}

	// RenderSiteGraph lets a plugin extend the generic site graph (since
	// 0.16.0): add keys to the Organization, LocalBusiness and WebSite nodes
	// and append nodes. It never changes an existing key, @id or @type. Not
	// called when render.head replaced the graph.
	RenderSiteGraph = Filter[SiteGraph]{"render.site_graph"}

	// RenderPage is the request-aware page filter: it sees the page's blocks
	// and the cookies the plugin declared, and may replace or hide blocks and
	// set declared cookies. A page served through it is never shared-cached.
	RenderPage = Filter[PageContext]{"render.page"}

	// RequestRedirect lets a plugin answer a public GET or HEAD request for
	// one of the exact paths it declared in its manifest (redirect_paths)
	// before routing, stored redirects and the page cache (since 0.22.0). It
	// sees the raw query, its declared cookies and the visitor's country, and
	// may return a 302 or 307 to a same-site location and set declared
	// cookies. Any error, trap, timeout, empty answer or rule violation is
	// logged and the request is handled normally (fail open).
	RequestRedirect = Filter[RedirectContext]{"request.redirect"}

	// EntityBeforeSave runs before an entity is created, updated or restored.
	// Rejecting (see RejectPrefix) refuses the save with HTTP 422 and the
	// reason. Any other error, a trap or a timeout is logged and the filter's
	// change is dropped; the save proceeds (fail open, like every filter).
	EntityBeforeSave = Filter[EntityDraft]{"entity.before_save"}

	// FormSubmitBefore (SDK 0.39) runs after a public form submission passed
	// validation and before anything is stored or sent. Returning guest.Reject
	// refuses the submission with HTTP 422 and the reason; changes to the
	// fields are ignored. Any other error, a trap or a timeout is logged and
	// the submission proceeds (fail open). The value carries no address or
	// user agent. It reaches only plugins granted forms.read, and the host
	// calls it only when a plugin registered it.
	FormSubmitBefore = Filter[FormSubmitBeforeEvent]{"form.submit.before"}

	// BuilderData answers the data-source requests a page render collected:
	// the plugin receives only requests naming its own declared
	// builder_sources (ext.<plugin>.<name>) and fills Results for them. One
	// call serves a whole render, never one per item. Needs the builder.data
	// permission; without the grant the filter is not registered. Any error,
	// trap or timeout leaves the affected values empty and the render
	// degraded (fail open).
	BuilderData = Filter[BuilderDataRequest]{"builder.data"}

	// CommentCheckF may only ADD to the spam score of a new comment. Any error,
	// trap, timeout, reject, busy plugin or open breaker holds the comment for
	// moderation (fail closed, like entity.before_save). It is registered only
	// while the plugin holds comments.read.
	CommentCheckF = Filter[CommentCheck]{"comment.check"}

	// CommentDraftF (SDK 0.27) names the author of a draft on a schema whose
	// community policy locks the name: return the canonical AuthorName or set
	// Reject. Any error, trap or timeout rejects the draft (fail closed). It is
	// registered only while the plugin holds comments.read.
	CommentDraftF = Filter[CommentDraft]{"comment.draft"}

	// AccessCheck (SDK 0.31) asks the site's access provider (the enabled
	// plugin whose manifest sets access_provider) whether the visitor may read
	// an entry that requires an access level. The host must call that
	// plugin only, once per gated entry a request renders in full, with the
	// cookies the plugin declared. The host must treat any error, trap,
	// timeout, busy plugin, open breaker or malformed answer as not granted
	// (fail closed): the visitor gets the part before the cut.
	AccessCheck = Filter[AccessCheckValue]{"access.check"}

	// AccessVisitor (SDK 0.32) asks the access provider for the current
	// visitor's level and tiers, and optionally subject and email. The host
	// calls only the provider, with its declared cookies, and treats any
	// failure as public.
	AccessVisitor = Filter[AccessVisitorValue]{"access.visitor"}

	// AccessGate (SDK 0.33) asks the access provider for the gate data of a
	// visitor who is not granted a gated entry: plans, prices, trial, the
	// viewer's plan and the checkout and signup actions. The host also calls it
	// without a session cookie. Any failure keeps the gate as it was (fail open).
	AccessGate = Filter[AccessGateValue]{"access.gate"}

	// AnswersRewriteF (SDK 0.37) asks the site's rewrite provider (the single
	// enabled plugin whose manifest sets rewrite_provider) for better wording
	// of the sentences an editor sends from the Answers page. It is registered
	// only for that plugin while it holds answers.rewrite. Any error, trap,
	// timeout, open breaker or malformed answer stages nothing (fail closed).
	AnswersRewriteF = Filter[AnswersRewriteValue]{"answers.rewrite"}
)

// ActionNames and FilterNames list every built-in hook, in a stable order.
var (
	ActionNames = []string{
		EntityCreated.Name, EntityUpdated.Name, EntityPublished.Name, EntityDeleted.Name, ImportCompleted.Name,
		AgentHit.Name, AgentFirstCrawl.Name, FormSubmitted.Name, FormSubmissionPurged.Name,
		CommentCreated.Name, CommentApproved.Name, CommentSpam.Name, CommentDeleted.Name, CommentUpdated.Name,
	}
	FilterNames = []string{
		JSONLDEnrich.Name, SitemapURLsF.Name, RenderHead.Name, RenderPage.Name, EntityBeforeSave.Name, BuilderData.Name, RenderSiteGraph.Name, RequestRedirect.Name,
		CommentCheckF.Name, CommentDraftF.Name, AccessCheck.Name, AccessVisitor.Name, AccessGate.Name, AnswersRewriteF.Name, FormSubmitBefore.Name,
	}
)

// RejectPrefix starts the error message of a guest filter export that
// refuses the operation (entity.before_save and form.submit.before); the rest of the message is
// the reason surfaced to the API client. The guest package's Reject does this.
const RejectPrefix = "hatamoto:reject:"

// Reject is the host-side error for a refused save. Reason is surfaced to
// the API client.
type Reject struct{ Reason string }

func (e *Reject) Error() string { return "rejected: " + e.Reason }
