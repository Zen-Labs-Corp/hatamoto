package admin

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/redirect"
)

// Admin text of the redirect rules list, the rule form and their replies.
var (
	msgRedirUnavailable      = i18n.AM("admin.redirects.unavailable", "Redirects is not available on this server.")
	msgRedirRules            = i18n.AM("admin.redirects.rules", "Redirect rules")
	msgRedirTab404           = i18n.AM("admin.redirects.tab_404", "404 log")
	msgRedirTabExplain       = i18n.AM("admin.redirects.tab_explain", "Explain a URL")
	msgRedirLoadFail         = i18n.AM("admin.redirects.load_fail", "The redirects could not be loaded.")
	msgRedirFrom             = i18n.AM("admin.redirects.from", "From")
	msgRedirTo               = i18n.AM("admin.redirects.to", "To")
	msgRedirType             = i18n.AM("admin.redirects.type", "Type")
	msgRedirHits             = i18n.AM("admin.redirects.hits", "Hits")
	msgRedirState            = i18n.AM("admin.redirects.state", "State")
	msgRedirSearch           = i18n.AM("admin.redirects.search", "Search redirects")
	msgRedirRowsPerPage      = i18n.AM("admin.redirects.rows_per_page", "Rows per page")
	msgRedirTurnOn           = i18n.AM("admin.redirects.turn_on", "Turn on")
	msgRedirTurnOff          = i18n.AM("admin.redirects.turn_off", "Turn off")
	msgRedirEmpty            = i18n.AM("admin.redirects.empty", "No redirects")
	msgRedirEmptyBody        = i18n.AM("admin.redirects.empty_body", "A redirect sends visitors from an old address to a new one. Create one, or start from the 404 log.")
	msgRedirNew              = i18n.AM("admin.redirects.new_redirect", "New redirect")
	msgRedirOn               = i18n.AM("admin.redirects.on", "On")
	msgRedirOff              = i18n.AM("admin.redirects.off", "Off")
	msgRedirWildcard         = i18n.AM("admin.redirects.wildcard", "{source} (wildcard)")
	msgRedirRowLabel         = i18n.AM("admin.redirects.row_label", "redirect from {source}")
	msgRedirDeleteRedirect   = i18n.AM("admin.redirects.delete_redirect", "Delete redirect")
	msgRedirDeleteConfirm    = i18n.AM("admin.redirects.delete_confirm", "Visitors to {source} are no longer sent anywhere.")
	msgRedirExportCSV        = i18n.AM("admin.redirects.export_csv", "Export CSV")
	msgRedirImport           = i18n.AM("admin.redirects.import", "Import")
	msgRedirTitle            = i18n.AM("admin.redirects.title", "Redirects")
	msgRedirCodePermanent    = i18n.AM("admin.redirects.code_permanent", "{code} Permanent")
	msgRedirCodeTemporary    = i18n.AM("admin.redirects.code_temporary", "{code} Temporary")
	msgRedirHitsN            = i18n.AP("admin.redirects.hits_n", "{n} hits", "one", "{n} hit")
	msgRedirLoadOneFail      = i18n.AM("admin.redirects.load_one_fail", "The redirect could not be loaded.")
	msgRedirNotFound         = i18n.AM("admin.redirects.not_found", "Redirect not found")
	msgRedirNotFoundBody     = i18n.AM("admin.redirects.not_found_body", "That redirect does not exist.")
	msgRedirBack             = i18n.AM("admin.redirects.back", "Back to redirects")
	msgRedirToggleFail       = i18n.AM("admin.redirects.toggle_fail", "The redirect could not be changed.")
	msgRedirTurnedOff        = i18n.AM("admin.redirects.turned_off", "Redirect turned off.")
	msgRedirTurnedOn         = i18n.AM("admin.redirects.turned_on", "Redirect turned on.")
	msgRedirDeleteTitle      = i18n.AM("admin.redirects.delete_title", "Delete the redirect from {source}?")
	msgRedirDeleteFail       = i18n.AM("admin.redirects.delete_fail", "The redirect could not be deleted.")
	msgRedirDeleted          = i18n.AM("admin.redirects.deleted", "Redirect deleted.")
	msgRedirTickFirst        = i18n.AM("admin.redirects.tick_first", "Tick at least one redirect first.")
	msgRedirBadRequest       = i18n.AM("admin.redirects.bad_request", "Bad request")
	msgRedirBulkInvalid      = i18n.AM("admin.redirects.bulk_invalid", "That is not a bulk action.")
	msgRedirBulkTitle        = i18n.AM("admin.redirects.bulk_title", "Delete redirects")
	msgRedirBulkDeleteTitle  = i18n.AP("admin.redirects.bulk_delete_title", "Delete {n} redirects?", "one", "Delete {n} redirect?")
	msgRedirBulkDeleteBody   = i18n.AP("admin.redirects.bulk_delete_body", "These redirects are deleted for good.", "one", "This redirect is deleted for good.")
	msgRedirBulkDeleteButton = i18n.AP("admin.redirects.bulk_delete_button", "Delete {n} redirects", "one", "Delete {n} redirect")
	msgRedirBulkDeleted      = i18n.AP("admin.redirects.bulk_deleted", "{n} redirects deleted.", "one", "{n} redirect deleted.")
	msgRedirBulkOn           = i18n.AP("admin.redirects.bulk_on", "{n} redirects turned on.", "one", "{n} redirect turned on.")
	msgRedirBulkOff          = i18n.AP("admin.redirects.bulk_off", "{n} redirects turned off.", "one", "{n} redirect turned off.")
	msgRedirExportFail       = i18n.AM("admin.redirects.export_fail", "The redirects could not be exported.")

	msgRedirSourceExists   = i18n.AM("admin.redirects.source_exists", "A redirect from this address already exists")
	msgRedirCode301        = i18n.AM("admin.redirects.code_301", "301: moved permanently")
	msgRedirCode302        = i18n.AM("admin.redirects.code_302", "302: moved temporarily")
	msgRedirCode307        = i18n.AM("admin.redirects.code_307", "307: temporary, keeps the request method")
	msgRedirCode308        = i18n.AM("admin.redirects.code_308", "308: permanent, keeps the request method")
	msgRedirEdit           = i18n.AM("admin.redirects.edit_redirect", "Edit redirect")
	msgRedirErrSourceEmpty = i18n.AM("admin.redirects.err_source_empty", "Enter the address to redirect from")
	msgRedirErrSourceShape = i18n.AM("admin.redirects.err_source_shape", "Start with / and leave out spaces, ? and #. Example: /old-page or /blog/**")
	msgRedirErrTargetEmpty = i18n.AM("admin.redirects.err_target_empty", "Enter where visitors should go")
	msgRedirErrTargetShape = i18n.AM("admin.redirects.err_target_shape", "Enter a path starting with / or a full address starting with https://")
	msgRedirErrSelf        = i18n.AM("admin.redirects.err_self", "A redirect cannot point to itself. Choose a different address.")
	msgRedirErrCode        = i18n.AM("admin.redirects.err_code", "Choose a redirect type")
	msgRedirErrPattern     = i18n.AM("admin.redirects.err_pattern", "Wildcards must be whole segments: * for one segment, ** as the last segment to match the rest. Example: /blog/*/old")
	msgRedirErrUnsafe      = i18n.AM("admin.redirects.err_unsafe", "This wildcard rule is unsafe: start with a fixed segment (not * or **) and do not send visitors to an address the rule matches itself")
	msgRedirErrExternal    = i18n.AM("admin.redirects.err_external", "The public demo only redirects to a path on this site, such as /new-page.")
	msgRedirCreateFail     = i18n.AM("admin.redirects.create_fail", "The redirect could not be created.")
	msgRedirCreated        = i18n.AM("admin.redirects.created", "Redirect created.")
	msgRedirSaveFail       = i18n.AM("admin.redirects.save_fail", "The redirect could not be saved.")
	msgRedirSaved          = i18n.AM("admin.redirects.saved", "Redirect saved.")

	// Admin text of the 404 log.
	msgRedirCreateRedirect   = i18n.AM("admin.redirects.create_redirect", "Create redirect")
	msgRedirLogLoadFail      = i18n.AM("admin.redirects.log_load_fail", "The 404 log could not be loaded.")
	msgRedirLogCaption       = i18n.AM("admin.redirects.log_caption", "Addresses that returned 404")
	msgRedirLogAddress       = i18n.AM("admin.redirects.log_address", "Address")
	msgRedirLogLastSeen      = i18n.AM("admin.redirects.log_last_seen", "Last seen")
	msgRedirLogCameFrom      = i18n.AM("admin.redirects.log_came_from", "Came from")
	msgRedirLogLastVisitor   = i18n.AM("admin.redirects.log_last_visitor", "Last visitor")
	msgRedirLogSearch        = i18n.AM("admin.redirects.log_search", "Search the 404 log")
	msgRedirLogShow          = i18n.AM("admin.redirects.log_show", "Show")
	msgRedirLogAll           = i18n.AM("admin.redirects.log_all", "All")
	msgRedirLogPeople        = i18n.AM("admin.redirects.log_people", "People")
	msgRedirLogBots          = i18n.AM("admin.redirects.log_bots", "Bots")
	msgRedirLogEmpty         = i18n.AM("admin.redirects.log_empty", "No missing pages logged")
	msgRedirLogEmptyBody     = i18n.AM("admin.redirects.log_empty_body", "Addresses visitors asked for that did not exist show up here.")
	msgRedirLogOpen          = i18n.AM("admin.redirects.log_open", "Open")
	msgRedirLogHasRedirect   = i18n.AM("admin.redirects.log_has_redirect", "Has a redirect")
	msgRedirLogIgnored       = i18n.AM("admin.redirects.log_ignored", "Ignored")
	msgRedirLogPerson        = i18n.AM("admin.redirects.log_person", "Person")
	msgRedirLogBot           = i18n.AM("admin.redirects.log_bot", "Bot")
	msgRedirExplain          = i18n.AM("admin.redirects.explain", "Explain")
	msgRedirLogIgnore        = i18n.AM("admin.redirects.log_ignore", "Ignore")
	msgRedirLogDeleteEntry   = i18n.AM("admin.redirects.log_delete_entry", "Delete entry")
	msgRedirLogDeleteConfirm = i18n.AM("admin.redirects.log_delete_confirm", "The entry for {path} is deleted from the log. It returns if the address is requested again.")
	msgRedirLogTopLabel      = i18n.AM("admin.redirects.log_top_label", "Most requested missing pages. Select an address to create a redirect for it")
	msgRedirLogTopName       = i18n.AM("admin.redirects.log_top_name", "Address (select to create a redirect)")
	msgRedirLogEntryMissing  = i18n.AM("admin.redirects.log_entry_missing", "That entry does not exist.")
	msgRedirLogBack          = i18n.AM("admin.redirects.log_back", "Back to the 404 log")
	msgRedirLogIgnoreFail    = i18n.AM("admin.redirects.log_ignore_fail", "The entry could not be ignored.")
	msgRedirLogEntryIgnored  = i18n.AM("admin.redirects.log_entry_ignored", "Entry ignored.")
	msgRedirLogDeleteTitle   = i18n.AM("admin.redirects.log_delete_title", "Delete this entry from the 404 log?")
	msgRedirLogDeleteMessage = i18n.AM("admin.redirects.log_delete_message", "It returns if the address is requested again.")
	msgRedirLogDeleteFail    = i18n.AM("admin.redirects.log_delete_fail", "The entry could not be deleted.")
	msgRedirLogEntryDeleted  = i18n.AM("admin.redirects.log_entry_deleted", "Entry deleted.")

	// Admin text of the Explain a URL page.
	msgRedirExplainUnavailable     = i18n.AM("admin.redirects.explain_unavailable", "Explaining addresses is not available on this server.")
	msgRedirExplainBadPath         = i18n.AM("admin.redirects.explain_bad_path", "Enter an address path starting with /, without a query string or fragment, for example /old-page.")
	msgRedirExplainCheckFail       = i18n.AM("admin.redirects.explain_check_fail", "The address could not be checked.")
	msgRedirExplainRedirected      = i18n.AM("admin.redirects.explain_redirected", "Redirected")
	msgRedirExplainPageFound       = i18n.AM("admin.redirects.explain_page_found", "Page found")
	msgRedirExplainNothing         = i18n.AM("admin.redirects.explain_nothing", "Nothing answers this address")
	msgRedirExplainNoMatch         = i18n.AM("admin.redirects.explain_no_match", "No match")
	msgRedirExplainMatched         = i18n.AM("admin.redirects.explain_matched", "Matched: redirects to {target} ({status})")
	msgRedirProviderRules          = i18n.AM("admin.redirects.provider_rules", "Your redirect rules")
	msgRedirProviderWP             = i18n.AM("admin.redirects.provider_wp", "Built-in WordPress addresses")
	msgRedirProviderBareSlug       = i18n.AM("admin.redirects.provider_bare_slug", "Bare post address to blog")
	msgRedirExplainVerdictRedirect = i18n.AM("admin.redirects.explain_verdict_redirect", "{path} is redirected to {target} with status {status}, by {provider}.")
	msgRedirExplainVerdictHome     = i18n.AM("admin.redirects.explain_verdict_home", "{path} shows the home page.")
	msgRedirExplainVerdictArchive  = i18n.AM("admin.redirects.explain_verdict_archive", "{path} shows the archive {name}.")
	msgRedirExplainVerdictPage     = i18n.AM("admin.redirects.explain_verdict_page", "{path} shows the page {name}.")
	msgRedirExplainVerdictNone     = i18n.AM("admin.redirects.explain_verdict_none", "Nothing answers {path}: no redirect matches and no page or archive lives there, so visitors get a 404. (Category and tag archives, author pages, search and feeds are not checked here.)")
)

const redirectsPerPage = 25

// redirectPageSizes are the rules list's rows-per-page choices; 200 is the bulk action cap.
var redirectPageSizes = []int{redirectsPerPage, 50, 100, 200}

// redirectsPageSize reads ?per_page=, falling back to the default for anything off the list.
func redirectsPageSize(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("per_page"))
	if err != nil || !slices.Contains(redirectPageSizes, n) {
		return redirectsPerPage
	}
	return n
}

func redirectPageSizeOptions(size int) []ui.Option {
	opts := make([]ui.Option, 0, len(redirectPageSizes))
	for _, n := range redirectPageSizes {
		v := strconv.Itoa(n)
		opts = append(opts, ui.Option{Value: v, Label: v, Selected: n == size})
	}
	return opts
}

func (a *Admin) mountRedirects(authed *httpx.Group) {
	authed.HandleFunc("GET /settings/redirects", a.handleRedirects)
	authed.HandleFunc("GET /settings/redirects/404", a.handleNotFoundLog)
	authed.HandleFunc("POST /settings/redirects/404/{id}/ignore", a.handle404Ignore)
	authed.HandleFunc("GET /settings/redirects/404/{id}/delete", a.handle404DeleteForm)
	authed.HandleFunc("POST /settings/redirects/404/{id}/delete", a.handle404Delete)
	authed.HandleFunc("GET /settings/redirects/explain", a.handleRedirectExplain)
	authed.HandleFunc("GET /settings/redirects/export.csv", a.handleRedirectsExport)
	authed.HandleFunc("GET /settings/redirects/import", a.handleRedirectsImportForm)
	authed.HandleFunc("POST /settings/redirects/import", a.handleRedirectsImportPreview)
	authed.HandleFunc("POST /settings/redirects/import/confirm", a.handleRedirectsImportConfirm)
	authed.HandleFunc("GET /settings/redirects/new", a.handleRedirectNew)
	authed.HandleFunc("POST /settings/redirects", a.handleRedirectCreate)
	authed.HandleFunc("POST /settings/redirects/bulk", a.handleRedirectsBulk)
	authed.HandleFunc("GET /settings/redirects/{id}/edit", a.handleRedirectEdit)
	authed.HandleFunc("POST /settings/redirects/{id}/edit", a.handleRedirectSave)
	authed.HandleFunc("POST /settings/redirects/{id}/toggle", a.handleRedirectToggle)
	authed.HandleFunc("GET /settings/redirects/{id}/delete", a.handleRedirectDeleteForm)
	authed.HandleFunc("POST /settings/redirects/{id}/delete", a.handleRedirectDelete)
}

func (a *Admin) redirectStore(w http.ResponseWriter, r *http.Request) (RedirectStore, bool) {
	if a.deps.Growth.Redirects == nil {
		a.unavailableT(w, r, msgRedirUnavailable)
		return nil, false
	}
	return a.deps.Growth.Redirects, true
}

func (a *Admin) redirectTabs(l i18n.Localizer, active string) []ui.Tab {
	tabs := []ui.Tab{
		{Label: l.T(msgRedirRules), Href: a.adminPath + "/settings/redirects"},
		{Label: l.T(msgRedirTab404), Href: a.adminPath + "/settings/redirects/404"},
		{Label: l.T(msgRedirTabExplain), Href: a.adminPath + "/settings/redirects/explain"},
	}
	for i := range tabs {
		tabs[i].Active = tabs[i].Href == active
	}
	return tabs
}

func pageParam(r *http.Request) int {
	p, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return min(max(p, 1), maxListPage)
}

// maxListPage caps a ?page= value so (page-1)*perPage cannot overflow into a negative OFFSET.
const maxListPage = 10000

type redirectsPage struct {
	Tabs    []ui.Tab
	Table   ui.Table
	Actions []ui.Button
	Codes   []ui.Option
	Host    string     // site host shown before the "Test a URL" path
	Top     ui.BarList // 404 log only: the busiest open addresses
}

// notFoundTop is how many open addresses the 404 log's top list shows.
const notFoundTop = 8

func (a *Admin) handleRedirects(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := pageParam(r)
	size := redirectsPageSize(r)
	list, total, err := rs.ListRedirects(r.Context(), redirect.RedirectListParams{Search: q, Page: page, PerPage: size})
	if err != nil {
		a.logger().Error("list redirects failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirLoadFail)
		return
	}
	query := url.Values{}
	if q != "" {
		query.Set("q", q)
	}
	if size != redirectsPerPage {
		query.Set("per_page", strconv.Itoa(size))
	}
	marks := a.branchMarks(r.Context(), changeset.KindRedirect)
	t := ui.Table{
		ID: "redirects", Caption: l.T(msgRedirRules), BaseURL: a.adminPath + "/settings/redirects", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "source", Label: l.T(msgRedirFrom)}, {Key: "target", Label: l.T(msgRedirTo)}, {Key: "code", Label: l.T(msgRedirType)}, {Key: "hits", Label: l.T(msgRedirHits), Align: "right"}, {Key: "state", Label: l.T(msgRedirState)}},
		Query:   q, SearchLabel: l.T(msgRedirSearch),
		Filters: []ui.Filter{{Name: "per_page", Label: l.T(msgRedirRowsPerPage), ShowLabel: true, Options: redirectPageSizeOptions(size)}},
		Bulk:    []ui.BulkAction{{Label: l.T(msgRedirTurnOn), Action: a.adminPath + "/settings/redirects/bulk", Value: "on"}, {Label: l.T(msgRedirTurnOff), Action: a.adminPath + "/settings/redirects/bulk", Value: "off"}, {Label: l.T(msgCommonDelete), Action: a.adminPath + "/settings/redirects/bulk", Value: "delete", Danger: true}},
		BulkURL: a.adminPath + "/settings/redirects/bulk",
		Page:    ui.Pagination{Page: page, PerPage: size, Total: total, BaseURL: a.adminPath + "/settings/redirects", Query: query},
		Empty:   ui.Empty{Icon: "corner-up-right", Title: l.T(msgRedirEmpty), Body: l.T(msgRedirEmptyBody), Actions: []ui.Button{{Label: l.T(msgRedirNew), Href: a.adminPath + "/settings/redirects/new", Variant: "primary"}}},
	}
	t.CreatedID = createdID(r)
	maxHits := 0
	for _, rd := range list {
		maxHits = max(maxHits, rd.HitCount)
	}
	for _, rd := range list {
		id := rd.ID.String()
		state := &ui.Badge{Label: l.T(msgRedirOn), Kind: "success"}
		toggle := l.T(msgRedirTurnOff)
		if !rd.IsActive {
			state, toggle = &ui.Badge{Label: l.T(msgRedirOff), Kind: "muted"}, l.T(msgRedirTurnOn)
		}
		source := ui.Cell{Text: rd.SourcePath, Link: a.adminPath + "/settings/redirects/" + id + "/edit"}
		if redirect.IsPatternSource(rd.SourcePath) {
			source.Text = l.T(msgRedirWildcard, i18n.A("source", rd.SourcePath))
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: l.T(msgRedirRowLabel, i18n.A("source", rd.SourcePath)), Cells: []ui.Cell{
			source, {Text: rd.TargetURL}, {Badge: codeBadge(l, rd.StatusCode)}, hitsCell(l, rd.HitCount, maxHits), {Badge: state},
		}, Actions: []ui.Action{
			{Label: l.T(msgCommonEdit), Href: a.adminPath + "/settings/redirects/" + id + "/edit"},
			{Label: toggle, Post: a.adminPath + "/settings/redirects/" + id + "/toggle"},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/settings/redirects/" + id + "/delete", Post: a.adminPath + "/settings/redirects/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgRedirDeleteRedirect),
				Confirm: l.T(msgRedirDeleteConfirm, i18n.A("source", rd.SourcePath))},
		}})
	}
	if page == 1 {
		t.Rows = pinFirst(t.Rows, t.CreatedID)
	}
	a.markTable(r, &t, marks)
	exportURL := a.adminPath + "/settings/redirects/export.csv"
	if q != "" {
		exportURL += "?" + url.Values{"q": {q}}.Encode()
	}
	v := a.NewView(w, r, l.T(msgRedirTitle))
	host := ""
	if a.deps.BaseURL != nil {
		if u, err := url.Parse(a.deps.BaseURL(r)); err == nil {
			host = u.Host
		}
	}
	v.Data = redirectsPage{Host: host, Tabs: a.redirectTabs(l, a.adminPath+"/settings/redirects"), Table: t, Codes: codeOptions(l, ""), Actions: []ui.Button{
		{Label: l.T(msgRedirExportCSV), Href: exportURL, Icon: "download"},
		{Label: l.T(msgRedirImport), Href: a.adminPath + "/settings/redirects/import", Icon: "upload", Attrs: map[string]string{"data-hm-open": "import-redirects"}},
		{Label: l.T(msgRedirNew), Href: a.adminPath + "/settings/redirects/new", Variant: "primary", Icon: "plus", Attrs: map[string]string{"data-hm-open": "new-redirect"}},
	}}
	a.Render(w, r, http.StatusOK, "redirects/list", v)
}

// codeBadge names a redirect type. Permanent ones are info, temporary ones
// neutral, so colour does not suggest one is better.
func codeBadge(l i18n.Localizer, c int) *ui.Badge {
	if c == 301 || c == 308 {
		return &ui.Badge{Label: l.T(msgRedirCodePermanent, i18n.A("code", strconv.Itoa(c))), Kind: "info"}
	}
	return &ui.Badge{Label: l.T(msgRedirCodeTemporary, i18n.A("code", strconv.Itoa(c))), Kind: "neutral"}
}

// hitsCell shows the hit count with a bar relative to the busiest redirect on
// the page; a redirect nobody used gets the number only.
func hitsCell(l i18n.Localizer, n, maxN int) ui.Cell {
	c := ui.Cell{Text: strconv.Itoa(n)}
	if n > 0 && maxN > 0 {
		c.Bar = &ui.Bar{Label: l.Plural(msgRedirHitsN, n), Pct: float64(n) / float64(maxN) * 100}
	}
	return c
}

// ---- 404 log ----

func (a *Admin) handleNotFoundLog(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := pageParam(r)
	show := r.URL.Query().Get("show")
	if show != redirect.VisitorPeople && show != redirect.VisitorBots {
		show = ""
	}
	l := a.requestLocalizer(r)
	list, total, err := rs.List404Entries(r.Context(), redirect.NotFoundListParams{Search: q, Visitor: show, Page: page, PerPage: redirectsPerPage})
	if err != nil {
		a.logger().Error("list 404 log failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirLogLoadFail)
		return
	}
	query := url.Values{}
	if q != "" {
		query.Set("q", q)
	}
	if show != "" {
		query.Set("show", show)
	}
	t := ui.Table{
		ID: "notfound", Caption: l.T(msgRedirLogCaption), BaseURL: a.adminPath + "/settings/redirects/404", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "path", Label: l.T(msgRedirLogAddress)}, {Key: "hits", Label: l.T(msgRedirHits), Align: "right"}, {Key: "last", Label: l.T(msgRedirLogLastSeen)}, {Key: "referrer", Label: l.T(msgRedirLogCameFrom)}, {Key: "visitor", Label: l.T(msgRedirLogLastVisitor)}, {Key: "state", Label: l.T(msgRedirState)}},
		Query:   q, SearchLabel: l.T(msgRedirLogSearch),
		Filters: []ui.Filter{{Name: "show", Label: l.T(msgRedirLogShow), Options: []ui.Option{
			{Value: "", Label: l.T(msgRedirLogAll), Selected: show == ""},
			{Value: redirect.VisitorPeople, Label: l.T(msgRedirLogPeople), Selected: show == redirect.VisitorPeople},
			{Value: redirect.VisitorBots, Label: l.T(msgRedirLogBots), Selected: show == redirect.VisitorBots},
		}}},
		Page:  ui.Pagination{Page: page, PerPage: redirectsPerPage, Total: total, BaseURL: a.adminPath + "/settings/redirects/404", Query: query},
		Empty: ui.Empty{Icon: "check", Title: l.T(msgRedirLogEmpty), Body: l.T(msgRedirLogEmptyBody)},
	}
	for _, e := range list {
		id := e.ID.String()
		state := &ui.Badge{Label: l.T(msgRedirLogOpen), Kind: "warning"}
		switch {
		case e.RedirectID != nil:
			state = &ui.Badge{Label: l.T(msgRedirLogHasRedirect), Kind: "success"}
		case e.Ignored:
			state = &ui.Badge{Label: l.T(msgRedirLogIgnored), Kind: "neutral"}
		}
		ref := ""
		if e.LastReferrer != nil {
			ref = truncate(*e.LastReferrer, 60)
		}
		visitor := &ui.Badge{Label: l.T(msgRedirLogPerson), Kind: "neutral"}
		if e.LastUserAgent != nil && agents.Default().LooksLikeBot(*e.LastUserAgent) {
			visitor = &ui.Badge{Label: l.T(msgRedirLogBot), Kind: "info"}
		}
		var acts []ui.Action
		if e.RedirectID == nil {
			acts = append(acts, ui.Action{Label: l.T(msgRedirCreateRedirect), Href: a.adminPath + "/settings/redirects/new?" + url.Values{"source": {e.Path}, "log": {id}}.Encode()})
		}
		acts = append(acts, ui.Action{Label: l.T(msgRedirExplain), Href: a.adminPath + "/settings/redirects/explain?" + url.Values{"path": {e.Path}}.Encode()})
		if !e.Ignored && e.RedirectID == nil {
			acts = append(acts, ui.Action{Label: l.T(msgRedirLogIgnore), Post: a.adminPath + "/settings/redirects/404/" + id + "/ignore"})
		}
		acts = append(acts, ui.Action{Label: l.T(msgCommonDelete), Href: a.adminPath + "/settings/redirects/404/" + id + "/delete", Post: a.adminPath + "/settings/redirects/404/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgRedirLogDeleteEntry),
			Confirm: l.T(msgRedirLogDeleteConfirm, i18n.A("path", e.Path))})
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: e.Path, Cells: []ui.Cell{
			{Text: e.Path}, {Text: strconv.Itoa(e.HitCount)}, {Text: fmtDateTime(e.LastSeenAt)}, {Text: ref}, {Badge: visitor}, {Badge: state},
		}, Actions: acts})
	}
	d := redirectsPage{Tabs: a.redirectTabs(l, a.adminPath+"/settings/redirects/404"), Table: t}
	// Page 1 is ordered by hits, so its open entries are the busiest; past it,
	// or while searching or filtering, a "top" list would be wrong.
	if page == 1 && q == "" && show == "" {
		d.Top = ui.BarList{Label: l.T(msgRedirLogTopLabel), NameHeading: l.T(msgRedirLogTopName), ValueHeading: l.T(msgRedirHits)}
		for _, e := range list {
			if e.RedirectID != nil || e.Ignored || len(d.Top.Items) == notFoundTop {
				continue
			}
			d.Top.Items = append(d.Top.Items, ui.BarItem{Label: e.Path, N: float64(e.HitCount), Value: l.Plural(msgRedirHitsN, e.HitCount),
				Href: a.adminPath + "/settings/redirects/new?" + url.Values{"source": {e.Path}, "log": {e.ID.String()}}.Encode()})
		}
	}
	v := a.NewView(w, r, l.T(msgRedirTab404))
	v.Data = d
	a.Render(w, r, http.StatusOK, "redirects/notfound", v)
}

func (a *Admin) entryID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		a.errorBackT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgRedirLogEntryMissing, a.adminPath+"/settings/redirects/404", msgRedirLogBack)
		return uuid.Nil, false
	}
	return id, true
}

func (a *Admin) handle404Ignore(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	id, ok := a.entryID(w, r)
	if !ok {
		return
	}
	err := rs.Ignore404Entry(r.Context(), id)
	if err != nil && !errors.Is(err, redirect.ErrNotFoundEntryNotFound) {
		a.logger().Error("ignore 404 failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirLogIgnoreFail)
		return
	}
	if err == nil {
		a.audit(r, AuditNotFoundIgnored, id.String(), nil)
	}
	a.flashT(w, r, "success", msgRedirLogEntryIgnored)
	Redirect(w, r, a.adminPath+"/settings/redirects/404")
}

func (a *Admin) handle404DeleteForm(w http.ResponseWriter, r *http.Request) {
	id, ok := a.entryID(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgRedirLogDeleteTitle), Message: l.T(msgRedirLogDeleteMessage),
		Post: a.adminPath + "/settings/redirects/404/" + id.String() + "/delete", Label: l.T(msgRedirLogDeleteEntry), Back: a.adminPath + "/settings/redirects/404", Danger: true})
}

func (a *Admin) handle404Delete(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	id, ok := a.entryID(w, r)
	if !ok {
		return
	}
	err := rs.Delete404Entry(r.Context(), id)
	if err != nil && !errors.Is(err, redirect.ErrNotFoundEntryNotFound) {
		a.logger().Error("delete 404 failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirLogDeleteFail)
		return
	}
	if err == nil {
		a.audit(r, AuditNotFoundDeleted, id.String(), nil)
	}
	a.flashT(w, r, "success", msgRedirLogEntryDeleted)
	Redirect(w, r, a.adminPath+"/settings/redirects/404")
}

// ---- explain ----

type explainStage struct {
	Provider, Result, Target, Rule, Variant string
	Matched                                 bool
}

type explainData struct {
	Tabs                      []ui.Tab
	Path                      string
	Asked                     bool
	Err                       string
	Inline                    bool // answered into the Test a URL card: the error shows in the answer, with status 200 so htmx swaps it
	Normalised                string
	Verdict                   string // one sentence: what happens to the URL
	Kind                      string // redirect | page | notfound
	VerdictKind, VerdictTitle string // callout kind and title for Kind
	Stages                    []explainStage
	PageName                  string
	PageSchema                string
	PagePath                  string
	PageID                    string
	CreateURL                 string
}

func providerLabel(l i18n.Localizer, name string) string {
	switch name {
	case "db_rules", "db", "DBRules":
		return l.T(msgRedirProviderRules)
	case "wp_patterns", "wp", "WPPatterns":
		return l.T(msgRedirProviderWP)
	case "bare_slug_to_blog", "BareSlugToBlog":
		return l.T(msgRedirProviderBareSlug)
	}
	return name
}

func (a *Admin) handleRedirectExplain(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	d := explainData{Tabs: a.redirectTabs(l, a.adminPath+"/settings/redirects/explain"), Path: strings.TrimSpace(r.URL.Query().Get("path"))}
	status := http.StatusOK
	if d.Path != "" {
		d.Asked = true
		switch {
		case a.deps.Growth.Explain == nil:
			d.Err = l.T(msgRedirExplainUnavailable)
		case !strings.HasPrefix(d.Path, "/") || strings.ContainsAny(d.Path, "?# \t\r\n") || utf8.RuneCountInString(d.Path) > 2000:
			d.Err = l.T(msgRedirExplainBadPath)
			status = http.StatusUnprocessableEntity
		default:
			ex, err := a.deps.Growth.Explain.ExplainURL(r.Context(), d.Path)
			if err != nil {
				a.logger().Error("explain url failed", "err", err)
				d.Err = l.T(msgRedirExplainCheckFail)
				status = http.StatusInternalServerError
				break
			}
			a.fillExplanation(l, &d, ex)
		}
	}
	if IsHTMX(r) {
		d.Inline, status = true, http.StatusOK
	}
	v := a.NewView(w, r, l.T(msgRedirTabExplain))
	v.Data = d
	a.Render(w, r, status, "redirects/explain", v)
}

func (a *Admin) fillExplanation(l i18n.Localizer, d *explainData, ex URLExplanation) {
	defer func() {
		switch d.Kind {
		case "redirect":
			d.VerdictKind, d.VerdictTitle = "info", l.T(msgRedirExplainRedirected)
		case "page":
			d.VerdictKind, d.VerdictTitle = "success", l.T(msgRedirExplainPageFound)
		default:
			d.VerdictKind, d.VerdictTitle = "warning", l.T(msgRedirExplainNothing)
		}
	}()
	if ans := ex.Redirects; ans != nil {
		d.Normalised = ans.Normalised
		for _, st := range ans.Stages {
			res := l.T(msgRedirExplainNoMatch)
			if st.Matched {
				res = l.T(msgRedirExplainMatched, i18n.A("target", st.Target), i18n.A("status", strconv.Itoa(st.Status)))
			}
			d.Stages = append(d.Stages, explainStage{Provider: providerLabel(l, st.Provider), Result: res, Target: st.Target, Rule: st.Rule, Variant: st.Variant, Matched: st.Matched})
		}
		if ans.Found() {
			d.Kind = "redirect"
			d.Verdict = l.T(msgRedirExplainVerdictRedirect, i18n.A("path", d.Path), i18n.A("target", ans.Redirect.Target), i18n.A("status", strconv.Itoa(ans.Redirect.Status)), i18n.A("provider", providerLabel(l, ans.MatchedBy)))
			return
		}
	}
	if p := ex.Page; p.Kind != "" {
		d.Kind, d.PageName, d.PageSchema, d.PagePath, d.PageID = "page", p.Name, p.Schema, p.Path, p.EntityID
		switch p.Kind {
		case "home":
			d.Verdict = l.T(msgRedirExplainVerdictHome, i18n.A("path", d.Path))
		case "archive":
			d.Verdict = l.T(msgRedirExplainVerdictArchive, i18n.A("path", d.Path), i18n.A("name", p.Name))
		default:
			d.Verdict = l.T(msgRedirExplainVerdictPage, i18n.A("path", d.Path), i18n.A("name", p.Name))
		}
		return
	}
	d.Kind = "notfound"
	d.Verdict = l.T(msgRedirExplainVerdictNone, i18n.A("path", d.Path))
	d.CreateURL = a.adminPath + "/settings/redirects/new?" + url.Values{"source": {d.Path}}.Encode()
}

// ---- create, edit ----

type redirectForm struct {
	ID, Source, Target, Code, Log string
	Active                        bool
	New                           bool
	Errors                        map[string]string
	Summary                       []ui.FieldError
	Codes                         []ui.Option
	Actions                       []ui.Button
}

func codeOptions(l i18n.Localizer, selected string) []ui.Option {
	if selected == "" {
		selected = "301"
	}
	return []ui.Option{
		{Value: "301", Label: l.T(msgRedirCode301), Selected: selected == "301"},
		{Value: "302", Label: l.T(msgRedirCode302), Selected: selected == "302"},
		{Value: "307", Label: l.T(msgRedirCode307), Selected: selected == "307"},
		{Value: "308", Label: l.T(msgRedirCode308), Selected: selected == "308"},
	}
}

func (a *Admin) renderRedirectForm(w http.ResponseWriter, r *http.Request, status int, f redirectForm) {
	l := a.requestLocalizer(r)
	f.Codes = codeOptions(l, f.Code)
	f.Summary = nil
	for _, k := range []struct{ id, label string }{{"source", msgRedirFrom}, {"target", msgRedirTo}, {"code", msgRedirType}} {
		if m := f.Errors[k.id]; m != "" {
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: l.T(k.label), Message: m})
		}
	}
	title := l.T(msgRedirEdit)
	if f.New {
		title = l.T(msgRedirNew)
	} else if b := a.historyButton(r.Context(), "redirects", f.ID); b != nil {
		f.Actions = []ui.Button{*b}
	}
	v := a.NewView(w, r, title)
	v.Crumbs = a.areaCrumbs("redirects", Crumb{Label: title})
	v.Data = f
	v.Width = "narrow"
	a.Render(w, r, status, "redirects/edit", v)
}

func (a *Admin) handleRedirectNew(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.redirectStore(w, r); !ok {
		return
	}
	q := r.URL.Query()
	log := ""
	if id, err := uuid.Parse(q.Get("log")); err == nil {
		log = id.String()
	}
	a.renderRedirectForm(w, r, http.StatusOK, redirectForm{New: true, Source: strings.TrimSpace(q.Get("source")), Code: "301", Active: true, Log: log})
}

// validateRedirect checks what the form can check; the service adds the
// wildcard rules.
func validateRedirect(l i18n.Localizer, f *redirectForm, host string) {
	f.Errors = map[string]string{}
	switch {
	case f.Source == "":
		f.Errors["source"] = l.T(msgRedirErrSourceEmpty)
	case !strings.HasPrefix(f.Source, "/") || strings.ContainsAny(f.Source, "?# \t\r\n\\") || utf8.RuneCountInString(f.Source) > 2000:
		f.Errors["source"] = l.T(msgRedirErrSourceShape)
	}
	switch {
	case f.Target == "":
		f.Errors["target"] = l.T(msgRedirErrTargetEmpty)
	case !redirect.SafeLocation(f.Target, true) || utf8.RuneCountInString(f.Target) > 2000:
		f.Errors["target"] = l.T(msgRedirErrTargetShape)
	}
	if f.Errors["target"] == "" && f.Source != "" && redirectsToItself(f.Source, f.Target, host) {
		f.Errors["target"] = l.T(msgRedirErrSelf)
	}
	if c, err := strconv.Atoi(f.Code); err != nil || !redirect.ValidStatusCode(c) {
		f.Errors["code"] = l.T(msgRedirErrCode)
	}
}

// redirectsToItself reports whether the target lands on the source after the
// resolver's normalising: a trailing slash, doubled slashes, or the site's own
// host in front make no difference.
func redirectsToItself(source, target, host string) bool {
	if u, err := url.Parse(target); err == nil && u.IsAbs() && host != "" && strings.EqualFold(u.Host, host) {
		target = u.Path
	}
	// A query or fragment does not change which source matches.
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		target = target[:i]
	}
	return strings.HasPrefix(target, "/") && redirect.Normalise(source) == redirect.Normalise(target)
}

// siteHost is the host this request is served on, for comparing absolute targets.
func (a *Admin) siteHost(r *http.Request) string {
	if a.deps.BaseURL != nil {
		if u, err := url.Parse(a.deps.BaseURL(r)); err == nil {
			return u.Host
		}
	}
	return ""
}

// redirectErr maps a service error to a field message; ok is false for an
// error that is not the editor's to fix.
func redirectErr(l i18n.Localizer, err error) (field, msg string, ok bool) {
	switch {
	case errors.Is(err, redirect.ErrInvalidPattern):
		return "source", l.T(msgRedirErrPattern), true
	case errors.Is(err, redirect.ErrUnsafePattern):
		return "source", l.T(msgRedirErrUnsafe), true
	case errors.Is(err, redirect.ErrExternalTarget):
		return "target", l.T(msgRedirErrExternal), true
	case errors.Is(err, redirect.ErrDuplicateSourcePath):
		return "source", l.T(msgRedirSourceExists), true
	case errors.Is(err, redirect.ErrInvalidStatusCode):
		return "code", l.T(msgRedirErrCode), true
	}
	return "", "", false
}

// auditPathOnly drops a query string: it can carry a token.
func auditPathOnly(s string) string {
	before, _, _ := strings.Cut(s, "?")
	return before
}

func redirectAuditDetail(source, target string, code int, enabled bool) map[string]any {
	return map[string]any{"source": auditPathOnly(source), "target": auditPathOnly(target), "status_code": code, "enabled": enabled}
}

func (a *Admin) handleRedirectCreate(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	f := redirectForm{New: true, Source: strings.TrimSpace(r.PostFormValue("source")), Target: strings.TrimSpace(r.PostFormValue("target")), Code: r.PostFormValue("code"), Active: true}
	if id, err := uuid.Parse(r.PostFormValue("log")); err == nil {
		f.Log = id.String()
	}
	validateRedirect(a.requestLocalizer(r), &f, a.siteHost(r))
	if len(f.Errors) > 0 {
		a.renderRedirectForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	code, _ := strconv.Atoi(f.Code)
	in := &redirect.CreateRedirectInput{SourcePath: f.Source, TargetURL: f.Target, StatusCode: code}
	if id, err := uuid.Parse(f.Log); err == nil {
		in.NotFoundLogID = &id
	}
	created, err := rs.CreateRedirect(r.Context(), in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if field, msg, ok := redirectErr(a.requestLocalizer(r), err); ok {
			f.Errors[field] = msg
			a.renderRedirectForm(w, r, http.StatusUnprocessableEntity, f)
			return
		}
		a.logger().Error("create redirect failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirCreateFail)
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditRedirectCreated, created.ID.String(), redirectAuditDetail(f.Source, f.Target, code, true))
	a.flashT(w, r, "success", msgRedirCreated)
	Redirect(w, r, createdRedirect(a.adminPath+"/settings/redirects", created.ID.String()))
}

func (a *Admin) loadRedirect(w http.ResponseWriter, r *http.Request) (*redirect.Redirect, bool) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		var rd *redirect.Redirect
		if rd, err = rs.GetRedirect(r.Context(), id); err == nil {
			return rd, true
		}
		if !errors.Is(err, redirect.ErrRedirectNotFound) {
			a.logger().Error("load redirect failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirLoadOneFail)
			return nil, false
		}
	}
	a.errorBackT(w, r, http.StatusNotFound, msgRedirNotFound, msgRedirNotFoundBody, a.adminPath+"/settings/redirects", msgRedirBack)
	return nil, false
}

func (a *Admin) handleRedirectEdit(w http.ResponseWriter, r *http.Request) {
	rd, ok := a.loadRedirect(w, r)
	if !ok {
		return
	}
	a.renderRedirectForm(w, r, http.StatusOK, redirectForm{ID: rd.ID.String(), Source: rd.SourcePath, Target: rd.TargetURL, Code: strconv.Itoa(rd.StatusCode), Active: rd.IsActive})
}

func (a *Admin) handleRedirectSave(w http.ResponseWriter, r *http.Request) {
	rd, ok := a.loadRedirect(w, r)
	if !ok {
		return
	}
	f := redirectForm{ID: rd.ID.String(), Source: strings.TrimSpace(r.PostFormValue("source")), Target: strings.TrimSpace(r.PostFormValue("target")), Code: r.PostFormValue("code"), Active: r.PostFormValue("active") != ""}
	validateRedirect(a.requestLocalizer(r), &f, a.siteHost(r))
	if len(f.Errors) > 0 {
		a.renderRedirectForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	code, _ := strconv.Atoi(f.Code)
	if _, err := a.deps.Growth.Redirects.UpdateRedirect(r.Context(), rd.ID, &redirect.UpdateRedirectInput{SourcePath: &f.Source, TargetURL: &f.Target, StatusCode: &code, IsActive: &f.Active}); err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if field, msg, ok := redirectErr(a.requestLocalizer(r), err); ok {
			f.Errors[field] = msg
			a.renderRedirectForm(w, r, http.StatusUnprocessableEntity, f)
			return
		}
		a.logger().Error("save redirect failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirSaveFail)
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditRedirectUpdated, rd.ID.String(), redirectAuditDetail(f.Source, f.Target, code, f.Active))
	a.flashT(w, r, "success", msgRedirSaved)
	http.Redirect(w, r, a.adminPath+"/settings/redirects", http.StatusSeeOther)
}

func (a *Admin) handleRedirectToggle(w http.ResponseWriter, r *http.Request) {
	rd, ok := a.loadRedirect(w, r)
	if !ok {
		return
	}
	on := !rd.IsActive
	if _, err := a.deps.Growth.Redirects.UpdateRedirect(r.Context(), rd.ID, &redirect.UpdateRedirectInput{IsActive: &on}); err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		a.logger().Error("toggle redirect failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirToggleFail)
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditRedirectUpdated, rd.ID.String(), map[string]any{"enabled": on})
	msg := msgRedirTurnedOff
	if on {
		msg = msgRedirTurnedOn
	}
	a.flashT(w, r, "success", msg)
	Redirect(w, r, a.adminPath+"/settings/redirects")
}

func (a *Admin) handleRedirectDeleteForm(w http.ResponseWriter, r *http.Request) {
	rd, ok := a.loadRedirect(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgRedirDeleteTitle, i18n.A("source", rd.SourcePath)), Message: l.T(msgRedirDeleteConfirm, i18n.A("source", rd.SourcePath)),
		Post: a.adminPath + "/settings/redirects/" + rd.ID.String() + "/delete", Label: l.T(msgRedirDeleteRedirect), Back: a.adminPath + "/settings/redirects", Danger: true})
}

func (a *Admin) handleRedirectDelete(w http.ResponseWriter, r *http.Request) {
	rd, ok := a.loadRedirect(w, r)
	if !ok {
		return
	}
	err := a.deps.Growth.Redirects.DeleteRedirect(r.Context(), rd.ID)
	if a.branchRefused(w, r, err) {
		return
	}
	if err != nil && !errors.Is(err, redirect.ErrRedirectNotFound) {
		a.logger().Error("delete redirect failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirDeleteFail)
		return
	}
	a.invalidate(r.Context())
	if err == nil {
		a.audit(r, AuditRedirectDeleted, rd.ID.String(), map[string]any{
			"source": auditPathOnly(rd.SourcePath), "target": auditPathOnly(rd.TargetURL), "status_code": rd.StatusCode,
		})
	}
	a.flashT(w, r, "success", msgRedirDeleted)
	Redirect(w, r, a.adminPath+"/settings/redirects")
}

// handleRedirectsBulk deletes, turns on or turns off the ticked rules. Delete
// shows a confirmation page first.
func (a *Admin) handleRedirectsBulk(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	action := r.PostFormValue("action")
	var ids []uuid.UUID
	for _, s := range r.PostForm["id"] {
		if id, err := uuid.Parse(s); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		a.flashT(w, r, "error", msgRedirTickFirst)
		http.Redirect(w, r, a.adminPath+"/settings/redirects", http.StatusSeeOther)
		return
	}
	if len(ids) > 200 {
		ids = ids[:200]
	}
	switch action {
	case "delete":
		if r.PostFormValue("confirm") == "" {
			var hidden []string
			for _, id := range ids {
				hidden = append(hidden, id.String())
			}
			v := a.NewView(w, r, a.T(r, msgRedirBulkTitle))
			v.Data = bulkDelete{Count: len(ids), Post: a.adminPath + "/settings/redirects/bulk", Back: a.adminPath + "/settings/redirects", IDs: hidden, Text: bulkDeleteText{msgRedirBulkDeleteTitle, msgRedirBulkDeleteBody, msgRedirBulkDeleteButton}, Action: "delete"}
			v.Width = "narrow"
			a.Render(w, r, http.StatusOK, "bulkdelete", v)
			return
		}
	case "on", "off":
	default:
		a.errorT(w, r, http.StatusBadRequest, msgRedirBadRequest, msgRedirBulkInvalid)
		return
	}
	done := 0
	for _, id := range ids {
		var err error
		switch action {
		case "delete":
			err = rs.DeleteRedirect(r.Context(), id)
		default:
			on := action == "on"
			_, err = rs.UpdateRedirect(r.Context(), id, &redirect.UpdateRedirectInput{IsActive: &on})
		}
		if err != nil {
			a.logger().Error("bulk redirect action failed", "action", action, "err", err)
			continue
		}
		if action == "delete" {
			a.audit(r, AuditRedirectDeleted, id.String(), nil)
		} else {
			a.audit(r, AuditRedirectUpdated, id.String(), map[string]any{"enabled": action == "on"})
		}
		done++
	}
	a.invalidate(r.Context())
	msg := map[string]string{"delete": msgRedirBulkDeleted, "on": msgRedirBulkOn, "off": msgRedirBulkOff}[action]
	a.SetFlash(w, r, "success", a.requestLocalizer(r).Plural(msg, done))
	http.Redirect(w, r, a.adminPath+"/settings/redirects", http.StatusSeeOther)
}
