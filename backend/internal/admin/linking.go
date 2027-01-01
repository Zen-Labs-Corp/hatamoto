package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
)

const (
	rulesPerPage     = 25
	maxBulkImport    = 500
	maxPhraseLen     = 200
	defaultPriority  = 50
	bulkImportSource = "bulk_import"
)

// Admin text of the linking pages.
var (
	msgLinkingBulkTitle        = i18n.AM("admin.linking.bulk_title", "Delete rules")
	msgLinkingBulkDeleteTitle  = i18n.AP("admin.linking.bulk_delete_title", "Delete {n} rules?", "one", "Delete {n} rule?")
	msgLinkingBulkDeleteBody   = i18n.AP("admin.linking.bulk_delete_body", "These rules are deleted for good.", "one", "This rule is deleted for good.")
	msgLinkingBulkDeleteButton = i18n.AP("admin.linking.bulk_delete_button", "Delete {n} rules", "one", "Delete {n} rule")

	// The rules list.
	msgLinkingUnavailable       = i18n.AM("admin.linking.unavailable", "Internal linking is not available on this server.")
	msgLinkingTitle             = i18n.AM("admin.linking.title", "Internal linking")
	msgLinkingTabRules          = i18n.AM("admin.linking.tab_rules", "Rules")
	msgLinkingTabSuggestions    = i18n.AM("admin.linking.tab_suggestions", "Suggestions")
	msgLinkingTabEquity         = i18n.AM("admin.linking.tab_equity", "Link equity")
	msgLinkingTabImport         = i18n.AM("admin.linking.tab_import", "Bulk import")
	msgLinkingSourceManual      = i18n.AM("admin.linking.source_manual", "Manual")
	msgLinkingSourceBulkImport  = i18n.AM("admin.linking.source_bulk_import", "Bulk import")
	msgLinkingSourceAutoCity    = i18n.AM("admin.linking.source_auto_city", "Auto (city)")
	msgLinkingSourceAutoPartial = i18n.AM("admin.linking.source_auto_partial", "Auto (partial)")
	msgLinkingSourceAutoSibling = i18n.AM("admin.linking.source_auto_sibling", "Auto (sibling)")
	msgLinkingSourceAutoTag     = i18n.AM("admin.linking.source_auto_tag", "Auto (tag)")
	msgLinkingLoadFail          = i18n.AM("admin.linking.load_fail", "The rules could not be loaded.")
	msgLinkingAllSources        = i18n.AM("admin.linking.all_sources", "All sources")
	msgLinkingCaption           = i18n.AM("admin.linking.caption", "Linking rules")
	msgLinkingColPhrase         = i18n.AM("admin.linking.col_phrase", "Phrase")
	msgLinkingColTarget         = i18n.AM("admin.linking.col_target", "Links to")
	msgLinkingColPriority       = i18n.AM("admin.linking.col_priority", "Priority")
	msgLinkingColLinkCount      = i18n.AM("admin.linking.col_link_count", "Links to target")
	msgLinkingColSource         = i18n.AM("admin.linking.col_source", "Source")
	msgLinkingColState          = i18n.AM("admin.linking.col_state", "State")
	msgLinkingSearch            = i18n.AM("admin.linking.search", "Search phrases and targets")
	msgLinkingStateAny          = i18n.AM("admin.linking.state_any", "On and off")
	msgLinkingOn                = i18n.AM("admin.linking.on", "On")
	msgLinkingOff               = i18n.AM("admin.linking.off", "Off")
	msgLinkingEmpty             = i18n.AM("admin.linking.empty", "No linking rules")
	msgLinkingEmptyBody         = i18n.AM("admin.linking.empty_body", "A rule names a phrase and the page it should link to. Suggestions then offer the link wherever the phrase appears.")
	msgLinkingNewRule           = i18n.AM("admin.linking.new_rule", "New rule")
	msgLinkingTurnOff           = i18n.AM("admin.linking.turn_off", "Turn off")
	msgLinkingTurnOn            = i18n.AM("admin.linking.turn_on", "Turn on")
	msgLinkingPhraseAnchor      = i18n.AM("admin.linking.phrase_anchor", "{phrase} (anchor: {anchor})")
	msgLinkingRowLabel          = i18n.AM("admin.linking.row_label", "rule {phrase}")
	msgLinkingPriorityBar       = i18n.AM("admin.linking.priority_bar", "Priority {priority} of 100")
	msgLinkingDeleteRule        = i18n.AM("admin.linking.delete_rule", "Delete rule")
	msgLinkingDeleteConfirm     = i18n.AM("admin.linking.delete_confirm", "The rule for {phrase} is deleted. Links already in your content stay.")
	msgLinkingDeleteAll         = i18n.AM("admin.linking.delete_all", "Delete all rules")

	// The rule replies.
	msgLinkingRuleLoadFail      = i18n.AM("admin.linking.rule_load_fail", "The rule could not be loaded.")
	msgLinkingRuleNotFound      = i18n.AM("admin.linking.rule_not_found", "Rule not found")
	msgLinkingRuleMissing       = i18n.AM("admin.linking.rule_missing", "That linking rule does not exist.")
	msgLinkingBackRules         = i18n.AM("admin.linking.back_rules", "Back to the rules")
	msgLinkingToggleFail        = i18n.AM("admin.linking.toggle_fail", "The rule could not be changed.")
	msgLinkingTurnedOff         = i18n.AM("admin.linking.turned_off", "Rule turned off.")
	msgLinkingTurnedOn          = i18n.AM("admin.linking.turned_on", "Rule turned on.")
	msgLinkingDeleteRuleTitle   = i18n.AM("admin.linking.delete_rule_title", "Delete the rule for {phrase}?")
	msgLinkingDeleteRuleBody    = i18n.AM("admin.linking.delete_rule_body", "Links already in your content stay.")
	msgLinkingDeleteFail        = i18n.AM("admin.linking.delete_fail", "The rule could not be deleted.")
	msgLinkingDeleted           = i18n.AM("admin.linking.deleted", "Rule deleted.")
	msgLinkingBadRequest        = i18n.AM("admin.linking.bad_request", "Bad request")
	msgLinkingFormUnreadable    = i18n.AM("admin.linking.form_unreadable", "The form could not be read.")
	msgLinkingTickOne           = i18n.AM("admin.linking.tick_one", "Tick at least one rule first.")
	msgLinkingNotBulkAction     = i18n.AM("admin.linking.not_bulk_action", "That is not a bulk action.")
	msgLinkingRulesDeleteFail   = i18n.AM("admin.linking.rules_delete_fail", "The rules could not be deleted.")
	msgLinkingRulesDeleted      = i18n.AP("admin.linking.rules_deleted", "{n} rules deleted.", "one", "{n} rule deleted.")
	msgLinkingDeleteAllTitle    = i18n.AM("admin.linking.delete_all_title", "Delete every linking rule?")
	msgLinkingDeleteAllBody     = i18n.AM("admin.linking.delete_all_body", "All rules are deleted, whatever their source. Links already in your content stay. This cannot be undone.")
	msgLinkingChooseSource      = i18n.AM("admin.linking.choose_source", "Choose which source to delete.")
	msgLinkingDeleteSourceTitle = i18n.AM("admin.linking.delete_source_title", "Delete every rule from the source {source}?")
	msgLinkingDeleteSourceBody  = i18n.AM("admin.linking.delete_source_body", "Links already in your content stay. This cannot be undone.")
	msgLinkingDeleteThese       = i18n.AM("admin.linking.delete_these", "Delete these rules")

	// The rule form and its preview.
	msgLinkingErrPhraseEmpty     = i18n.AM("admin.linking.err_phrase_empty", "Enter the phrase to link")
	msgLinkingErrTooLong         = i18n.AM("admin.linking.err_too_long", "Use at most 200 characters")
	msgLinkingErrTarget          = i18n.AM("admin.linking.err_target", "Choose the page the phrase links to")
	msgLinkingErrPriority        = i18n.AM("admin.linking.err_priority", "Enter a number from 1 to 100")
	msgLinkingErrMaxLinks        = i18n.AM("admin.linking.err_max_links", "Enter a number from 1 to 20")
	msgLinkingErrPreviewNeeds    = i18n.AM("admin.linking.err_preview_needs", "Enter a phrase and choose a page to preview")
	msgLinkingPreviewFail        = i18n.AM("admin.linking.preview_fail", "The preview could not be computed.")
	msgLinkingErrDuplicate       = i18n.AM("admin.linking.err_duplicate", "A rule with this phrase already exists for this page")
	msgLinkingErrPhraseTarget    = i18n.AM("admin.linking.err_phrase_target", "Enter a phrase and choose a page")
	msgLinkingSaveFail           = i18n.AM("admin.linking.save_fail", "The rule could not be saved.")
	msgLinkingCreated            = i18n.AM("admin.linking.created", "Linking rule created.")
	msgLinkingSaved              = i18n.AM("admin.linking.saved", "Linking rule saved.")
	msgLinkingEditRule           = i18n.AM("admin.linking.edit_rule", "Edit linking rule")
	msgLinkingNewRuleTitle       = i18n.AM("admin.linking.new_rule_title", "New linking rule")
	msgLinkingAnchorText         = i18n.AM("admin.linking.anchor_text", "Anchor text")
	msgLinkingLinksPerPage       = i18n.AM("admin.linking.links_per_page", "Links per page")
	msgLinkingPreviewMentions    = i18n.AP("admin.linking.preview_mentions", "Pages that mention it", "one", "Page that mentions it")
	msgLinkingCanBeLinked        = i18n.AM("admin.linking.can_be_linked", "Can be linked")
	msgLinkingAlreadyLinkTarget  = i18n.AM("admin.linking.already_link_target", "Already link to the target")
	msgLinkingAlreadyLinksTarget = i18n.AM("admin.linking.already_links_target", "Already links to the target")
	msgLinkingSkipped            = i18n.AM("admin.linking.skipped", "Skipped")
	msgLinkingSkipNoMatch        = i18n.AM("admin.linking.skip_no_match", "The phrase does not appear in this content")
	msgLinkingSkipInHeading      = i18n.AM("admin.linking.skip_in_heading", "The phrase only appears in headings")
	msgLinkingSkipAlreadyLinked  = i18n.AM("admin.linking.skip_already_linked", "This content already links to the page")
	msgLinkingSkipInCode         = i18n.AM("admin.linking.skip_in_code", "The phrase only appears in code")
	msgLinkingSkipInLink         = i18n.AM("admin.linking.skip_in_link", "The phrase is already inside another link")

	// The bulk import.
	msgLinkingImportTitle      = i18n.AM("admin.linking.import_title", "Bulk import linking rules")
	msgLinkingImportBadLine    = i18n.AM("admin.linking.import_bad_line", "Line {line}: expected phrase, page slug[, priority]")
	msgLinkingImportEmptyLine  = i18n.AM("admin.linking.import_empty_line", "Line {line}: the phrase or page is empty or too long")
	msgLinkingImportNeedLine   = i18n.AM("admin.linking.import_need_line", "Enter at least one line.")
	msgLinkingImportTooMany    = i18n.AM("admin.linking.import_too_many", "Import at most 500 rules at a time.")
	msgLinkingImportNoPage     = i18n.AM("admin.linking.import_no_page", "Line {line}: no page with the slug {slug}")
	msgLinkingImportCreateFail = i18n.AM("admin.linking.import_create_fail", "Line {line}: the rule could not be created")
	msgLinkingImportCreated    = i18n.AP("admin.linking.import_created", "{n} rules created.", "one", "{n} rule created.")
	msgLinkingImportCreatedDup = i18n.AP("admin.linking.import_created_dup", "{n} rules created, {dup} already existed.", "one", "{n} rule created, {dup} already existed.")
	// The suggestions page and the suggestion insert.
	msgLinkingSuggChoosePage      = i18n.AM("admin.linking.sugg_choose_page", "Choose the page to find link suggestions for.")
	msgLinkingPageMissing         = i18n.AM("admin.linking.page_missing", "That page does not exist.")
	msgLinkingSuggFail            = i18n.AM("admin.linking.sugg_fail", "Suggestions could not be computed. Try again in a moment.")
	msgLinkingSuggByResult        = i18n.AM("admin.linking.sugg_by_result", "Suggestions by result")
	msgLinkingAlreadyLinked       = i18n.AM("admin.linking.already_linked", "Already linked")
	msgLinkingSuggestionsTitle    = i18n.AM("admin.linking.suggestions_title", "Link suggestions")
	msgLinkingSuggIncomplete      = i18n.AM("admin.linking.sugg_incomplete", "That suggestion is incomplete.")
	msgLinkingSourceGone          = i18n.AM("admin.linking.source_gone", "The page you were linking from no longer exists.")
	msgLinkingBackSuggestions     = i18n.AM("admin.linking.back_suggestions", "Back to suggestions")
	msgLinkingInsertFail          = i18n.AM("admin.linking.insert_fail", "The link could not be inserted.")
	msgLinkingInserted            = i18n.AM("admin.linking.inserted", "Link inserted. It is part of the page's saved content now.")
	msgLinkingNotInserted         = i18n.AM("admin.linking.not_inserted", "No link was inserted: {reason}.")
	msgLinkingReasonNoMatch       = i18n.AM("admin.linking.reason_no_match", "the phrase does not appear in this content")
	msgLinkingReasonInHeading     = i18n.AM("admin.linking.reason_in_heading", "the phrase only appears in headings")
	msgLinkingReasonAlreadyLinked = i18n.AM("admin.linking.reason_already_linked", "this content already links to the page")
	msgLinkingReasonInCode        = i18n.AM("admin.linking.reason_in_code", "the phrase only appears in code")
	msgLinkingReasonInLink        = i18n.AM("admin.linking.reason_in_link", "the phrase is already inside another link")
	// Link equity and inbound links.
	msgLinkingEquityFail      = i18n.AM("admin.linking.equity_fail", "The link equity report could not be computed.")
	msgLinkingTierPrimary     = i18n.AM("admin.linking.tier_primary", "Primary")
	msgLinkingTierSecondary   = i18n.AM("admin.linking.tier_secondary", "Secondary")
	msgLinkingTierCluster     = i18n.AM("admin.linking.tier_cluster", "Cluster")
	msgLinkingTierNoTier      = i18n.AM("admin.linking.tier_no_tier", "No tier")
	msgLinkingTierNone        = i18n.AM("admin.linking.tier_none", "None")
	msgLinkingTierCount       = i18n.AM("admin.linking.tier_count", "{tier} ({n})")
	msgLinkingLinksInBar      = i18n.AP("admin.linking.links_in_bar", "{n} links in", "one", "{n} link in")
	msgLinkingAllTypes        = i18n.AM("admin.linking.all_types", "All types")
	msgLinkingMostLinked      = i18n.AM("admin.linking.most_linked", "Most linked pages")
	msgLinkingColPage         = i18n.AM("admin.linking.col_page", "Page")
	msgLinkingColLinksIn      = i18n.AM("admin.linking.col_links_in", "Links in")
	msgLinkingTopEmpty        = i18n.AM("admin.linking.top_empty", "No page has links pointing at it yet.")
	msgLinkingTiersLabel      = i18n.AM("admin.linking.tiers_label", "Pages by link equity tier")
	msgLinkingEquityCaption   = i18n.AM("admin.linking.equity_caption", "Pages and the links pointing at them")
	msgLinkingColType         = i18n.AM("admin.linking.col_type", "Type")
	msgLinkingColTier         = i18n.AM("admin.linking.col_tier", "Tier")
	msgLinkingColComingFrom   = i18n.AM("admin.linking.col_coming_from", "Coming from")
	msgLinkingSearchPages     = i18n.AM("admin.linking.search_pages", "Search pages")
	msgLinkingAllTiers        = i18n.AM("admin.linking.all_tiers", "All tiers")
	msgLinkingPageType        = i18n.AM("admin.linking.page_type", "Page type")
	msgLinkingEquityEmpty     = i18n.AM("admin.linking.equity_empty", "No internal links yet")
	msgLinkingEquityEmptyBody = i18n.AM("admin.linking.equity_empty_body", "Links between your pages appear here after pages are saved.")
	msgLinkingInboundLinks    = i18n.AM("admin.linking.inbound_links", "Inbound links")
	msgLinkingStatLinks       = i18n.AM("admin.linking.stat_links", "Internal links")
	msgLinkingStatSources     = i18n.AM("admin.linking.stat_sources", "Pages with links")
	msgLinkingBackEquity      = i18n.AM("admin.linking.back_equity", "Back to link equity")
	msgLinkingInboundFail     = i18n.AM("admin.linking.inbound_fail", "The inbound links could not be loaded.")
	msgLinkingInboundCaption  = i18n.AM("admin.linking.inbound_caption", "Links pointing at {page}")
	msgLinkingColFromPage     = i18n.AM("admin.linking.col_from_page", "From page")
	msgLinkingColLinkText     = i18n.AM("admin.linking.col_link_text", "Link text")
	msgLinkingColLinkAddress  = i18n.AM("admin.linking.col_link_address", "Link address")
	msgLinkingInboundEmpty    = i18n.AM("admin.linking.inbound_empty", "No page links to this one yet.")
	msgLinkingInboundTitle    = i18n.AM("admin.linking.inbound_title", "Links to {page}")
)

// sourceLabels names the label id of each rule source.
var sourceLabels = map[string]string{"manual": msgLinkingSourceManual, "bulk_import": msgLinkingSourceBulkImport, "auto_city": msgLinkingSourceAutoCity, "auto_partial": msgLinkingSourceAutoPartial, "auto_sibling": msgLinkingSourceAutoSibling, "auto_tag": msgLinkingSourceAutoTag}

func sourceLabel(l i18n.Localizer, s string) string {
	if id, ok := sourceLabels[s]; ok {
		return l.T(id)
	}
	return s
}

func (a *Admin) mountLinking(authed *httpx.Group) {
	authed.HandleFunc("GET /settings/linking", a.handleRules)
	authed.HandleFunc("GET /settings/linking/rules/new", a.handleRuleNew)
	authed.HandleFunc("POST /settings/linking/rules", a.handleRuleSave)
	authed.HandleFunc("POST /settings/linking/rules/bulk", a.handleRulesBulk)
	authed.HandleFunc("GET /settings/linking/rules/delete-all", a.handleRulesDeleteAllForm)
	authed.HandleFunc("POST /settings/linking/rules/delete-all", a.handleRulesDeleteAll)
	authed.HandleFunc("POST /settings/linking/rules/delete-source", a.handleRulesDeleteSource)
	authed.HandleFunc("GET /settings/linking/rules/{id}", a.handleRuleEdit)
	authed.HandleFunc("POST /settings/linking/rules/{id}", a.handleRuleSave)
	authed.HandleFunc("POST /settings/linking/rules/{id}/toggle", a.handleRuleToggle)
	authed.HandleFunc("GET /settings/linking/rules/{id}/delete", a.handleRuleDeleteForm)
	authed.HandleFunc("POST /settings/linking/rules/{id}/delete", a.handleRuleDelete)
	authed.HandleFunc("GET /settings/linking/import", a.handleImportForm)
	authed.HandleFunc("POST /settings/linking/import", a.handleImport)
	authed.HandleFunc("GET /settings/linking/suggestions", a.handleSuggestions)
	authed.HandleFunc("POST /settings/linking/suggestions/insert", a.handleSuggestionInsert)
	authed.HandleFunc("GET /settings/linking/equity", a.handleEquity)
	authed.HandleFunc("GET /settings/linking/equity/{id}", a.handleInbound)
}

func (a *Admin) linkStore(w http.ResponseWriter, r *http.Request) (LinkingStore, bool) {
	if a.deps.Growth.Linking == nil {
		a.unavailableT(w, r, msgLinkingUnavailable)
		return nil, false
	}
	return a.deps.Growth.Linking, true
}

func (a *Admin) linkTabs(l i18n.Localizer, active string) []ui.Tab {
	tabs := []ui.Tab{
		{Label: l.T(msgLinkingTabRules), Href: a.adminPath + "/settings/linking"},
		{Label: l.T(msgLinkingTabSuggestions), Href: a.adminPath + "/settings/linking/suggestions"},
		{Label: l.T(msgLinkingTabEquity), Href: a.adminPath + "/settings/linking/equity"},
		{Label: l.T(msgLinkingTabImport), Href: a.adminPath + "/settings/linking/import"},
	}
	for i := range tabs {
		tabs[i].Active = tabs[i].Href == active
	}
	return tabs
}

// ---- rules list ----

type rulesPage struct {
	Tabs     []ui.Tab
	Table    ui.Table
	Actions  []ui.Button
	Menu     []ui.Action
	Sources  []ui.Option
	Total    int
	CSRFHint string
}

var ruleSortCols = map[string]bool{"priority": true, "created_at": true, "match_value": true, "link_count": true}

func (a *Admin) handleRules(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	qv := r.URL.Query()
	q, source, active := strings.TrimSpace(qv.Get("q")), qv.Get("source"), qv.Get("active")
	sortKey, dir := qv.Get("sort"), qv.Get("dir")
	if !ruleSortCols[sortKey] {
		sortKey, dir = "created_at", "desc"
	}
	if dir != "asc" {
		dir = "desc"
	}
	page := pageParam(r)
	f := &linkingv2.RuleFilter{Query: q, Source: source, Page: page, PerPage: rulesPerPage, Sort: sortKey, Order: dir}
	switch active {
	case "on":
		t := true
		f.IsActive = &t
	case "off":
		t := false
		f.IsActive = &t
	}
	res, err := ls.ListRules(r.Context(), f)
	if err != nil {
		a.logger().Error("list link rules failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingLoadFail)
		return
	}
	query := url.Values{}
	for k, v := range map[string]string{"q": q, "source": source, "active": active} {
		if v != "" {
			query.Set(k, v)
		}
	}
	if sortKey != "created_at" || dir != "desc" {
		query.Set("sort", sortKey)
		query.Set("dir", dir)
	}
	srcOpts := []ui.Option{{Value: "", Label: l.T(msgLinkingAllSources), Selected: source == ""}}
	srcNames := make([]string, 0, len(sourceLabels))
	for k := range sourceLabels {
		srcNames = append(srcNames, k)
	}
	sort.Strings(srcNames)
	for _, k := range srcNames {
		srcOpts = append(srcOpts, ui.Option{Value: k, Label: sourceLabel(l, k), Selected: k == source})
	}
	t := ui.Table{
		ID: "rules", Caption: l.T(msgLinkingCaption), BaseURL: a.adminPath + "/settings/linking", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "match_value", Label: l.T(msgLinkingColPhrase), Sortable: true}, {Key: "target", Label: l.T(msgLinkingColTarget)}, {Key: "priority", Label: l.T(msgLinkingColPriority), Sortable: true, Align: "right"}, {Key: "link_count", Label: l.T(msgLinkingColLinkCount), Sortable: true, Align: "right"}, {Key: "source", Label: l.T(msgLinkingColSource)}, {Key: "state", Label: l.T(msgLinkingColState)}},
		SortKey: sortKey, SortDir: dir, Query: q, SearchLabel: l.T(msgLinkingSearch),
		Filters: []ui.Filter{
			{Name: "source", Label: l.T(msgLinkingColSource), Options: srcOpts},
			{Name: "active", Label: l.T(msgLinkingColState), Options: []ui.Option{{Value: "", Label: l.T(msgLinkingStateAny), Selected: active == ""}, {Value: "on", Label: l.T(msgLinkingOn), Selected: active == "on"}, {Value: "off", Label: l.T(msgLinkingOff), Selected: active == "off"}}},
		},
		Bulk:    []ui.BulkAction{{Label: l.T(msgCommonDelete), Action: a.adminPath + "/settings/linking/rules/bulk", Value: "delete", Danger: true}},
		BulkURL: a.adminPath + "/settings/linking/rules/bulk",
		Page:    ui.Pagination{Page: page, PerPage: rulesPerPage, Total: res.Total, BaseURL: a.adminPath + "/settings/linking", Query: query},
		Empty:   ui.Empty{Icon: "link", Title: l.T(msgLinkingEmpty), Body: l.T(msgLinkingEmptyBody), Actions: []ui.Button{{Label: l.T(msgLinkingNewRule), Href: a.adminPath + "/settings/linking/rules/new", Variant: "primary"}}},
	}
	for _, rl := range res.Rules {
		id := rl.ID.String()
		state, toggle := &ui.Badge{Label: l.T(msgLinkingOn), Kind: "success"}, l.T(msgLinkingTurnOff)
		if !rl.IsActive {
			state, toggle = &ui.Badge{Label: l.T(msgLinkingOff), Kind: "muted"}, l.T(msgLinkingTurnOn)
		}
		phrase := rl.MatchValue
		if rl.AnchorText != nil && *rl.AnchorText != "" && *rl.AnchorText != rl.MatchValue {
			phrase = l.T(msgLinkingPhraseAnchor, i18n.A("phrase", rl.MatchValue), i18n.A("anchor", *rl.AnchorText))
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: l.T(msgLinkingRowLabel, i18n.A("phrase", rl.MatchValue)), Cells: []ui.Cell{
			{Text: phrase, Link: a.adminPath + "/settings/linking/rules/" + id}, {Text: rl.TargetEntityName}, {Text: strconv.Itoa(rl.Priority), Bar: &ui.Bar{Label: l.T(msgLinkingPriorityBar, i18n.A("priority", strconv.Itoa(rl.Priority))), Pct: float64(rl.Priority), Kind: "ink"}}, {Text: strconv.Itoa(rl.LinkCount)}, {Text: sourceLabel(l, rl.Source)}, {Badge: state},
		}, Actions: []ui.Action{
			{Label: l.T(msgCommonEdit), Href: a.adminPath + "/settings/linking/rules/" + id},
			{Label: toggle, Post: a.adminPath + "/settings/linking/rules/" + id + "/toggle"},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/settings/linking/rules/" + id + "/delete", Post: a.adminPath + "/settings/linking/rules/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgLinkingDeleteRule),
				Confirm: l.T(msgLinkingDeleteConfirm, i18n.A("phrase", rl.MatchValue))},
		}})
	}
	v := a.NewView(w, r, l.T(msgLinkingTitle))
	v.Data = rulesPage{Tabs: a.linkTabs(l, a.adminPath+"/settings/linking"), Table: t, Total: res.Total, Actions: []ui.Button{{Label: l.T(msgLinkingNewRule), Href: a.adminPath + "/settings/linking/rules/new", Variant: "primary", Icon: "plus"}}, Menu: []ui.Action{{Label: l.T(msgLinkingDeleteAll), Href: a.adminPath + "/settings/linking/rules/delete-all", Danger: true}}, Sources: srcOpts[1:]}
	a.Render(w, r, http.StatusOK, "linking/rules", v)
}

// ---- rule form ----

type ruleForm struct {
	ID, Phrase, Anchor, Priority, MaxLinks string
	Target, TargetLabel, TargetQ           string
	Active, New                            bool
	Errors                                 map[string]string
	Summary                                []ui.FieldError
	Preview                                *linkingv2.RulePreviewResult
	PreviewRows                            []previewRow
	PreviewStats                           []ui.Stat
}

// previewRow is one page of a rule preview.
type previewRow struct {
	Name, Slug, Schema, Reason string
	Badge                      *ui.Badge
}

// linkAlreadyLinked reports whether a suggestion or preview status means the
// page already links to the target, whether the status or the skip reason says so.
func linkAlreadyLinked(status, reason string) bool {
	return status == "already_linked" || reason == "already_linked"
}

// linkStatusBadge is the one mapping from a suggestion or preview status to its
// badge, shared by both pages. A page that already links to the target counts
// as already linked whether the status or the skip reason says so.
func linkStatusBadge(l i18n.Localizer, status, reason string) *ui.Badge {
	switch {
	case status == "insertable":
		return &ui.Badge{Label: l.T(msgLinkingCanBeLinked), Kind: "success"}
	case linkAlreadyLinked(status, reason):
		return &ui.Badge{Label: l.T(msgLinkingAlreadyLinksTarget), Kind: "info"}
	}
	return &ui.Badge{Label: l.T(msgLinkingSkipped), Kind: "neutral"}
}

func (a *Admin) renderRuleForm(w http.ResponseWriter, r *http.Request, status int, f ruleForm) {
	l := a.requestLocalizer(r)
	f.Summary = nil
	for _, k := range []struct{ id, label string }{{"phrase", msgLinkingColPhrase}, {"anchor", msgLinkingAnchorText}, {"target", msgLinkingColTarget}, {"priority", msgLinkingColPriority}, {"maxlinks", msgLinkingLinksPerPage}} {
		if m := f.Errors[k.id]; m != "" {
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: l.T(k.label), Message: m})
		}
	}
	title := l.T(msgLinkingEditRule)
	if f.New {
		title = l.T(msgLinkingNewRuleTitle)
	}
	f.PreviewRows, f.PreviewStats = nil, nil
	if f.Preview != nil {
		f.PreviewStats = []ui.Stat{
			{Label: l.Plural(msgLinkingPreviewMentions, f.Preview.MatchCount), Value: fmtNum(int64(f.Preview.MatchCount))},
			{Label: l.T(msgLinkingCanBeLinked), Value: fmtNum(int64(f.Preview.InsertableCount))},
			{Label: l.T(msgLinkingAlreadyLinkTarget), Value: fmtNum(int64(f.Preview.LinkedCount))},
		}
		for _, m := range f.Preview.Matches {
			row := previewRow{Name: m.EntityName, Slug: m.EntitySlug, Schema: m.SchemaSlug, Badge: linkStatusBadge(l, m.Status, m.SkipReason)}
			if m.Status != "insertable" && !linkAlreadyLinked(m.Status, m.SkipReason) && m.SkipReason != "" {
				row.Reason = skipReason(l, m.SkipReason)
			}
			f.PreviewRows = append(f.PreviewRows, row)
		}
	}
	v := a.NewView(w, r, title)
	v.Crumbs = a.areaCrumbs("linking", Crumb{Label: title})
	v.Data = f
	v.Width = "narrow"
	a.Render(w, r, status, "linking/rule", v)
}

func (a *Admin) handleRuleNew(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.linkStore(w, r); !ok {
		return
	}
	a.renderRuleForm(w, r, http.StatusOK, ruleForm{New: true, Priority: "50", MaxLinks: "1", Active: true})
}

func (a *Admin) loadRule(w http.ResponseWriter, r *http.Request) (*linkingv2.LinkRule, bool) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		var rl *linkingv2.LinkRule
		if rl, err = ls.GetRule(r.Context(), id); err == nil {
			return rl, true
		}
		if !errors.Is(err, linkingv2.ErrRuleNotFound) {
			a.logger().Error("load link rule failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingRuleLoadFail)
			return nil, false
		}
	}
	a.errorBackT(w, r, http.StatusNotFound, msgLinkingRuleNotFound, msgLinkingRuleMissing, a.adminPath+"/settings/linking", msgLinkingBackRules)
	return nil, false
}

func (a *Admin) handleRuleEdit(w http.ResponseWriter, r *http.Request) {
	rl, ok := a.loadRule(w, r)
	if !ok {
		return
	}
	f := ruleForm{ID: rl.ID.String(), Phrase: rl.MatchValue, Priority: strconv.Itoa(rl.Priority), MaxLinks: strconv.Itoa(rl.MaxLinksPerSource), Active: rl.IsActive,
		Target: rl.TargetEntityID.String(), TargetLabel: rl.TargetEntityName}
	if rl.AnchorText != nil {
		f.Anchor = *rl.AnchorText
	}
	a.renderRuleForm(w, r, http.StatusOK, f)
}

// handleRuleSave creates (no {id}) or updates a rule. The "Preview" button
// posts the same form with _op=preview and shows which pages the phrase would
// link in, without saving.
func (a *Admin) handleRuleSave(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	var cur *linkingv2.LinkRule
	f := ruleForm{New: true}
	if r.PathValue("id") != "" {
		if cur, ok = a.loadRule(w, r); !ok {
			return
		}
		f.New, f.ID = false, cur.ID.String()
	}
	l := a.requestLocalizer(r)
	t := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	f.Phrase, f.Anchor, f.Priority, f.MaxLinks, f.Active = t("phrase"), t("anchor"), t("priority"), t("maxlinks"), r.PostFormValue("active") != ""
	f.Target, f.TargetLabel, f.TargetQ = t("target"), t("target_prev"), t("target_q")
	f.Errors = map[string]string{}
	id, label := a.resolvePick(r.Context(), "entity", f.Target, f.TargetLabel, f.TargetQ)
	f.Target, f.TargetLabel = id, label
	tid, terr := uuid.Parse(id)
	switch {
	case f.Phrase == "":
		f.Errors["phrase"] = l.T(msgLinkingErrPhraseEmpty)
	case utf8.RuneCountInString(f.Phrase) > maxPhraseLen:
		f.Errors["phrase"] = l.T(msgLinkingErrTooLong)
	}
	if utf8.RuneCountInString(f.Anchor) > maxPhraseLen {
		f.Errors["anchor"] = l.T(msgLinkingErrTooLong)
	}
	if terr != nil {
		f.Errors["target"] = l.T(msgLinkingErrTarget)
	}
	prio, perr := strconv.Atoi(f.Priority)
	if perr != nil || prio < 1 || prio > 100 {
		f.Errors["priority"] = l.T(msgLinkingErrPriority)
	}
	maxl, merr := strconv.Atoi(f.MaxLinks)
	if merr != nil || maxl < 1 || maxl > 20 {
		f.Errors["maxlinks"] = l.T(msgLinkingErrMaxLinks)
	}
	if r.PostFormValue("_op") == "preview" {
		if f.Phrase == "" || terr != nil {
			f.Errors["phrase"] = orDefault(f.Errors["phrase"], l.T(msgLinkingErrPreviewNeeds))
			a.renderRuleForm(w, r, http.StatusUnprocessableEntity, f)
			return
		}
		phrase := f.Phrase
		if f.Anchor != "" {
			phrase = f.Anchor
		}
		res, err := ls.PreviewRule(r.Context(), phrase, tid)
		if err != nil {
			a.logger().Error("preview link rule failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingPreviewFail)
			return
		}
		f.Errors = nil
		f.Preview = &res
		a.renderRuleForm(w, r, http.StatusOK, f)
		return
	}
	if len(f.Errors) > 0 {
		a.renderRuleForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	anchor := f.Anchor
	var err error
	var created *linkingv2.LinkRule
	if f.New {
		in := &linkingv2.CreateRuleInput{TargetEntityID: tid, RuleType: linkingv2.RuleTypeKeyword, MatchValue: f.Phrase, Priority: prio, MaxLinksPerSource: maxl, IsActive: f.Active}
		if anchor != "" {
			in.AnchorText = &anchor
		}
		created, err = ls.CreateRule(r.Context(), in)
	} else {
		_, err = ls.UpdateRule(r.Context(), cur.ID, &linkingv2.UpdateRuleInput{TargetEntityID: &tid, MatchValue: &f.Phrase, Priority: &prio, MaxLinksPerSource: &maxl, IsActive: &f.Active, AnchorText: &anchor})
	}
	switch {
	case errors.Is(err, linkingv2.ErrDuplicateRule):
		f.Errors["phrase"] = l.T(msgLinkingErrDuplicate)
		a.renderRuleForm(w, r, http.StatusUnprocessableEntity, f)
		return
	case errors.Is(err, linkingv2.ErrMatchValueRequired), errors.Is(err, linkingv2.ErrTargetEntityRequired):
		f.Errors["phrase"] = l.T(msgLinkingErrPhraseTarget)
		a.renderRuleForm(w, r, http.StatusUnprocessableEntity, f)
		return
	case err != nil:
		a.logger().Error("save link rule failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingSaveFail)
		return
	}
	if created != nil {
		a.audit(r, AuditLinkRuleSaved, created.ID.String(), map[string]any{"enabled": f.Active})
		a.flashT(w, r, "success", msgLinkingCreated)
		http.Redirect(w, r, a.adminPath+"/settings/linking/rules/"+created.ID.String(), http.StatusSeeOther)
		return
	}
	a.audit(r, AuditLinkRuleSaved, cur.ID.String(), map[string]any{"enabled": f.Active})
	a.flashT(w, r, "success", msgLinkingSaved)
	http.Redirect(w, r, a.adminPath+"/settings/linking", http.StatusSeeOther)
}

func (a *Admin) handleRuleToggle(w http.ResponseWriter, r *http.Request) {
	rl, ok := a.loadRule(w, r)
	if !ok {
		return
	}
	on := !rl.IsActive
	if _, err := a.deps.Growth.Linking.UpdateRule(r.Context(), rl.ID, &linkingv2.UpdateRuleInput{IsActive: &on}); err != nil {
		a.logger().Error("toggle link rule failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingToggleFail)
		return
	}
	a.audit(r, AuditLinkRuleToggled, rl.ID.String(), map[string]any{"enabled": on})
	id := msgLinkingTurnedOff
	if on {
		id = msgLinkingTurnedOn
	}
	a.flashT(w, r, "success", id)
	Redirect(w, r, a.adminPath+"/settings/linking")
}

func (a *Admin) handleRuleDeleteForm(w http.ResponseWriter, r *http.Request) {
	rl, ok := a.loadRule(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgLinkingDeleteRuleTitle, i18n.A("phrase", rl.MatchValue)), Message: l.T(msgLinkingDeleteRuleBody),
		Post: a.adminPath + "/settings/linking/rules/" + rl.ID.String() + "/delete", Label: l.T(msgLinkingDeleteRule), Back: a.adminPath + "/settings/linking", Danger: true})
}

func (a *Admin) handleRuleDelete(w http.ResponseWriter, r *http.Request) {
	rl, ok := a.loadRule(w, r)
	if !ok {
		return
	}
	if _, err := a.deps.Growth.Linking.DeleteRules(r.Context(), []uuid.UUID{rl.ID}); err != nil {
		a.logger().Error("delete link rule failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingDeleteFail)
		return
	}
	a.audit(r, AuditLinkRuleDeleted, rl.ID.String(), nil)
	a.flashT(w, r, "success", msgLinkingDeleted)
	Redirect(w, r, a.adminPath+"/settings/linking")
}

func (a *Admin) handleRulesBulk(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgLinkingBadRequest, msgLinkingFormUnreadable)
		return
	}
	var ids []uuid.UUID
	for _, s := range r.PostForm["id"] {
		if id, err := uuid.Parse(s); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		a.flashT(w, r, "error", msgLinkingTickOne)
		http.Redirect(w, r, a.adminPath+"/settings/linking", http.StatusSeeOther)
		return
	}
	if r.PostFormValue("action") != "delete" {
		a.errorT(w, r, http.StatusBadRequest, msgLinkingBadRequest, msgLinkingNotBulkAction)
		return
	}
	if len(ids) > 200 {
		ids = ids[:200]
	}
	if r.PostFormValue("confirm") == "" {
		hidden := make([]string, len(ids))
		for i, id := range ids {
			hidden[i] = id.String()
		}
		v := a.NewView(w, r, a.T(r, msgLinkingBulkTitle))
		v.Data = bulkDelete{Count: len(ids), Post: a.adminPath + "/settings/linking/rules/bulk", Back: a.adminPath + "/settings/linking", IDs: hidden, Text: bulkDeleteText{msgLinkingBulkDeleteTitle, msgLinkingBulkDeleteBody, msgLinkingBulkDeleteButton}, Action: "delete"}
		v.Width = "narrow"
		a.Render(w, r, http.StatusOK, "bulkdelete", v)
		return
	}
	n, err := ls.DeleteRules(r.Context(), ids)
	if err != nil {
		a.logger().Error("bulk delete link rules failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingRulesDeleteFail)
		return
	}
	a.auditRulesChanged(r, "bulk", n)
	a.SetFlash(w, r, "success", a.requestLocalizer(r).Plural(msgLinkingRulesDeleted, n))
	http.Redirect(w, r, a.adminPath+"/settings/linking", http.StatusSeeOther)
}

// auditRulesChanged records a change of many rules at once; nothing changed, no row.
func (a *Admin) auditRulesChanged(r *http.Request, op string, n int) {
	if n > 0 {
		a.audit(r, AuditLinkRulesChanged, "linking", map[string]any{"op": op, "count": n})
	}
}

func (a *Admin) handleRulesDeleteAllForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.linkStore(w, r); !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgLinkingDeleteAllTitle), Message: l.T(msgLinkingDeleteAllBody),
		Post: a.adminPath + "/settings/linking/rules/delete-all", Label: l.T(msgLinkingDeleteAll), Back: a.adminPath + "/settings/linking", Danger: true})
}

func (a *Admin) handleRulesDeleteAll(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	n, err := ls.DeleteAllRules(r.Context())
	if err != nil {
		a.logger().Error("delete all link rules failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingRulesDeleteFail)
		return
	}
	a.auditRulesChanged(r, "delete_all", n)
	a.SetFlash(w, r, "success", a.requestLocalizer(r).Plural(msgLinkingRulesDeleted, n))
	http.Redirect(w, r, a.adminPath+"/settings/linking", http.StatusSeeOther)
}

// handleRulesDeleteSource clears one cohort (for example the rules the old
// generators made). The first post shows the confirmation.
func (a *Admin) handleRulesDeleteSource(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	src := r.PostFormValue("source")
	if _, known := sourceLabels[src]; !known {
		a.flashT(w, r, "error", msgLinkingChooseSource)
		http.Redirect(w, r, a.adminPath+"/settings/linking", http.StatusSeeOther)
		return
	}
	if r.PostFormValue("confirm") == "" {
		a.renderConfirm(w, r, confirmData{Title: l.T(msgLinkingDeleteSourceTitle, i18n.A("source", sourceLabel(l, src))), Message: l.T(msgLinkingDeleteSourceBody),
			Post: a.adminPath + "/settings/linking/rules/delete-source", Label: l.T(msgLinkingDeleteThese), Back: a.adminPath + "/settings/linking", Danger: true,
			Hidden: []hiddenField{{"source", src}, {"confirm", "1"}}})
		return
	}
	n, err := ls.DeleteRulesBySource(r.Context(), src)
	if err != nil {
		a.logger().Error("delete link rules by source failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingRulesDeleteFail)
		return
	}
	a.auditRulesChanged(r, "delete_source", n)
	a.SetFlash(w, r, "success", a.requestLocalizer(r).Plural(msgLinkingRulesDeleted, n))
	http.Redirect(w, r, a.adminPath+"/settings/linking", http.StatusSeeOther)
}

// ---- bulk import ----

type importForm struct {
	Tabs    []ui.Tab
	Text    string
	Err     string
	Result  string
	Skipped []string
}

func (a *Admin) renderImport(w http.ResponseWriter, r *http.Request, status int, f importForm) {
	l := a.requestLocalizer(r)
	f.Tabs = a.linkTabs(l, a.adminPath+"/settings/linking/import")
	v := a.NewView(w, r, l.T(msgLinkingImportTitle))
	v.Data = f
	a.Render(w, r, status, "linking/import", v)
}

func (a *Admin) handleImportForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.linkStore(w, r); !ok {
		return
	}
	a.renderImport(w, r, http.StatusOK, importForm{})
}

// handleImport reads "phrase, entity-slug, priority" lines (blank lines and
// lines starting with # are skipped), resolves each slug to a page and creates
// the rules one by one, so one bad line never blocks the rest.
func (a *Admin) handleImport(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	f := importForm{Text: r.PostFormValue("rules")}
	type row struct {
		phrase, slug string
		prio         int
		line         int
	}
	var rows []row
	for i, line := range strings.Split(strings.ReplaceAll(f.Text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			f.Skipped = append(f.Skipped, l.T(msgLinkingImportBadLine, i18n.A("line", strconv.Itoa(i+1))))
			continue
		}
		rw := row{phrase: strings.TrimSpace(parts[0]), slug: strings.TrimSpace(parts[1]), prio: defaultPriority, line: i + 1}
		if len(parts) > 2 {
			if p, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil && p >= 1 && p <= 100 {
				rw.prio = p
			}
		}
		if rw.phrase == "" || rw.slug == "" || utf8.RuneCountInString(rw.phrase) > maxPhraseLen {
			f.Skipped = append(f.Skipped, l.T(msgLinkingImportEmptyLine, i18n.A("line", strconv.Itoa(i+1))))
			continue
		}
		rows = append(rows, rw)
	}
	switch {
	case len(rows) == 0 && len(f.Skipped) == 0:
		f.Err = l.T(msgLinkingImportNeedLine)
	case len(rows) > maxBulkImport:
		f.Err = l.T(msgLinkingImportTooMany)
	}
	if f.Err != "" {
		a.renderImport(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	created, dup := 0, 0
	for _, rw := range rows {
		id := a.entityBySlug(r.Context(), rw.slug)
		if id == uuid.Nil {
			f.Skipped = append(f.Skipped, l.T(msgLinkingImportNoPage, i18n.A("line", strconv.Itoa(rw.line)), i18n.A("slug", rw.slug)))
			continue
		}
		_, err := ls.CreateRule(r.Context(), &linkingv2.CreateRuleInput{TargetEntityID: id, RuleType: linkingv2.RuleTypeKeyword, MatchValue: rw.phrase, Priority: rw.prio, MaxLinksPerSource: 1, IsActive: true, Source: bulkImportSource})
		switch {
		case err == nil:
			created++
		case errors.Is(err, linkingv2.ErrDuplicateRule):
			dup++
		default:
			a.logger().Error("bulk import rule failed", "err", err)
			f.Skipped = append(f.Skipped, l.T(msgLinkingImportCreateFail, i18n.A("line", strconv.Itoa(rw.line))))
		}
	}
	a.auditRulesChanged(r, "import", created)
	f.Result = l.Plural(msgLinkingImportCreated, created)
	if dup > 0 {
		f.Result = l.Plural(msgLinkingImportCreatedDup, created, i18n.A("dup", strconv.Itoa(dup)))
	}
	f.Text = ""
	if len(f.Skipped) > 0 {
		f.Text = r.PostFormValue("rules")
	}
	a.renderImport(w, r, http.StatusOK, f)
}

// entityBySlug finds a page by its exact slug through the entity picker.
func (a *Admin) entityBySlug(ctx context.Context, slug string) uuid.UUID {
	if a.deps.Growth.Pickers == nil {
		return uuid.Nil
	}
	opts, err := a.deps.Growth.Pickers.SearchEntities(ctx, slug, 10)
	if err != nil {
		return uuid.Nil
	}
	for _, o := range opts {
		if o.Slug == slug {
			if id, err := uuid.Parse(o.Value); err == nil {
				return id
			}
		}
	}
	return uuid.Nil
}

// ---- suggestions ----

type suggestionsPage struct {
	Tabs   []ui.Tab
	Entity string
	Label  string
	Query  string
	Asked  bool
	Err    string
	Rows   []suggestionRow
	Counts struct{ Insertable, Linked, Skipped int }
	Mix    ui.CategoryBar
}

type suggestionRow struct {
	Anchor, Target, URL, Reason string
	TargetID                    string
	Insertable                  bool
	Badge                       *ui.Badge
}

var skipReasons = map[string]string{
	"no_match": msgLinkingSkipNoMatch, "in_heading": msgLinkingSkipInHeading, "already_linked": msgLinkingSkipAlreadyLinked,
	"in_code": msgLinkingSkipInCode, "in_link": msgLinkingSkipInLink,
}

func skipReason(l i18n.Localizer, s string) string {
	if id, ok := skipReasons[s]; ok {
		return l.T(id)
	}
	return strings.ReplaceAll(s, "_", " ")
}

// insertReasons are the skip reasons as the middle of the not-inserted
// sentence: their own ids, so no language has its text case-folded.
var insertReasons = map[string]string{
	"no_match": msgLinkingReasonNoMatch, "in_heading": msgLinkingReasonInHeading, "already_linked": msgLinkingReasonAlreadyLinked,
	"in_code": msgLinkingReasonInCode, "in_link": msgLinkingReasonInLink,
}

// insertReason is a skip reason inside "No link was inserted: {reason}.";
// an unknown code stays data, in lower case as before.
func insertReason(l i18n.Localizer, s string) string {
	if id, ok := insertReasons[s]; ok {
		return l.T(id)
	}
	return strings.ToLower(strings.ReplaceAll(s, "_", " "))
}

func (a *Admin) handleSuggestions(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	d := suggestionsPage{Tabs: a.linkTabs(l, a.adminPath+"/settings/linking/suggestions")}
	q := r.URL.Query()
	d.Entity, d.Label, d.Query = strings.TrimSpace(q.Get("entity")), strings.TrimSpace(q.Get("entity_prev")), strings.TrimSpace(q.Get("entity_q"))
	status := http.StatusOK
	if d.Entity != "" || d.Query != "" {
		d.Asked = true
		id, label := a.resolvePick(r.Context(), "entity", d.Entity, d.Label, d.Query)
		d.Entity, d.Label = id, label
		eid, err := uuid.Parse(id)
		if err == nil && d.Label == "" {
			// Opened with ?entity=<id> only: show the page's name in the picker and heading.
			d.Label = ls.EntityName(r.Context(), eid)
		}
		if err != nil {
			d.Err = l.T(msgLinkingSuggChoosePage)
			status = http.StatusUnprocessableEntity
		} else {
			sugg, err := ls.Suggest(r.Context(), eid)
			switch {
			case errors.Is(err, linkingv2.ErrSourceNotFound):
				d.Err = l.T(msgLinkingPageMissing)
				status = http.StatusNotFound
			case err != nil:
				a.logger().Error("link suggestions failed", "err", err)
				d.Err = l.T(msgLinkingSuggFail)
				status = http.StatusInternalServerError
			default:
				for _, s := range sugg {
					row := suggestionRow{Anchor: s.AnchorPhrase, Target: s.TargetName, URL: s.URL, TargetID: s.TargetEntityID.String(), Insertable: s.Status == "insertable"}
					row.Badge = linkStatusBadge(l, s.Status, s.SkipReason)
					switch {
					case row.Insertable:
						d.Counts.Insertable++
					case linkAlreadyLinked(s.Status, s.SkipReason):
						d.Counts.Linked++
					default:
						row.Reason = skipReason(l, s.SkipReason)
						d.Counts.Skipped++
					}
					d.Rows = append(d.Rows, row)
				}
			}
		}
	}
	d.Mix = ui.CategoryBar{Label: l.T(msgLinkingSuggByResult), Segments: []ui.CategorySegment{
		{Label: l.T(msgLinkingCanBeLinked), Value: strconv.Itoa(d.Counts.Insertable), Kind: "success", N: float64(d.Counts.Insertable)},
		{Label: l.T(msgLinkingAlreadyLinked), Value: strconv.Itoa(d.Counts.Linked), Kind: "info", N: float64(d.Counts.Linked)},
		{Label: l.T(msgLinkingSkipped), Value: strconv.Itoa(d.Counts.Skipped), Kind: "neutral", N: float64(d.Counts.Skipped)},
	}}
	v := a.NewView(w, r, l.T(msgLinkingSuggestionsTitle))
	v.Data = d
	a.Render(w, r, status, "linking/suggestions", v)
}

// handleSuggestionInsert links one suggested phrase in the page's saved content.
func (a *Admin) handleSuggestionInsert(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	src, e1 := uuid.Parse(r.PostFormValue("source"))
	tgt, e2 := uuid.Parse(r.PostFormValue("target"))
	anchor := strings.TrimSpace(r.PostFormValue("anchor"))
	back := a.adminPath + "/settings/linking/suggestions?" + url.Values{"entity": {src.String()}, "entity_prev": {r.PostFormValue("label")}}.Encode()
	if e1 != nil || e2 != nil || anchor == "" {
		a.errorT(w, r, http.StatusBadRequest, msgLinkingBadRequest, msgLinkingSuggIncomplete)
		return
	}
	out, err := ls.Insert(r.Context(), src, tgt, anchor)
	switch {
	case errors.Is(err, linkingv2.ErrSourceNotFound):
		a.errorBackT(w, r, http.StatusNotFound, msgErrNotFound, msgLinkingSourceGone, a.adminPath+"/settings/linking/suggestions", msgLinkingBackSuggestions)
		return
	case err != nil:
		a.logger().Error("insert link failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingInsertFail)
		return
	}
	if out.Inserted {
		// Insert rewrote the page's saved content: rendered pages are stale.
		a.invalidate(r.Context())
		a.audit(r, AuditEntityLinksInserted, src.String(), map[string]any{"count": 1})
		a.flashT(w, r, "success", msgLinkingInserted)
	} else {
		l := a.requestLocalizer(r)
		msg := l.T(msgLinkingNotInserted, i18n.A("reason", insertReason(l, out.SkipReason)))
		a.SetFlash(w, r, "error", msg)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// ---- equity and inbound links ----

type equityPage struct {
	Tabs  []ui.Tab
	Stats []ui.Stat
	Top   ui.BarList
	Tiers ui.CategoryBar
	Table ui.Table
}

// equityTop is how many pages the most-linked list shows.
const equityTop = 8

// equityTierKinds colours the tier mix like tierBadge colours the tier.
var equityTierKinds = []struct{ key, label, kind string }{
	{"primary", msgLinkingTierPrimary, "info"}, {"secondary", msgLinkingTierSecondary, "success"}, {"cluster", msgLinkingTierCluster, "warning"}, {"none", msgLinkingTierNoTier, "neutral"},
}

func tierBadge(l i18n.Localizer, t string) *ui.Badge {
	switch t {
	case "primary":
		return &ui.Badge{Label: l.T(msgLinkingTierPrimary), Kind: "info"}
	case "secondary":
		return &ui.Badge{Label: l.T(msgLinkingTierSecondary), Kind: "success"}
	case "cluster":
		return &ui.Badge{Label: l.T(msgLinkingTierCluster), Kind: "warning"}
	}
	return &ui.Badge{Label: l.T(msgLinkingTierNone), Kind: "neutral"}
}

// inboundBar sizes a "Links in" cell against the busiest page; none at zero.
func inboundBar(l i18n.Localizer, n, maxN int) *ui.Bar {
	if n <= 0 || maxN <= 0 {
		return nil
	}
	return &ui.Bar{Label: l.Plural(msgLinkingLinksInBar, n), Pct: float64(n) / float64(maxN) * 100}
}

func (a *Admin) handleEquity(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	rep, err := ls.Equity(r.Context())
	if err != nil {
		a.logger().Error("link equity failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingEquityFail)
		return
	}
	tier, schema, q := r.URL.Query().Get("tier"), r.URL.Query().Get("schema"), strings.TrimSpace(r.URL.Query().Get("q"))
	page := pageParam(r)
	// Tier counts and schema choices come from the unfiltered report, so they
	// stay put while a filter is active.
	tierCount := map[string]int{}
	schemas := map[string]bool{}
	var rows []linkingv2.EquityTargetRow
	for _, t := range rep.Targets {
		key := t.Tier
		if key == "" {
			key = "none"
		}
		tierCount[key]++
		schemas[t.TargetSchema] = true
		if (tier == "" || key == tier) && (schema == "" || t.TargetSchema == schema) &&
			(q == "" || strings.Contains(strings.ToLower(t.TargetName+" "+t.TargetSlug), strings.ToLower(q))) {
			rows = append(rows, t)
		}
	}
	schemaOpts := []ui.Option{{Value: "", Label: l.T(msgLinkingAllTypes), Selected: schema == ""}}
	names := make([]string, 0, len(schemas))
	for s := range schemas {
		names = append(names, s)
	}
	sort.Strings(names)
	for _, s := range names {
		schemaOpts = append(schemaOpts, ui.Option{Value: s, Label: s, Selected: s == schema})
	}
	top := ui.BarList{Label: l.T(msgLinkingMostLinked), NameHeading: l.T(msgLinkingColPage), ValueHeading: l.T(msgLinkingColLinksIn), Empty: l.T(msgLinkingTopEmpty)}
	ranked := append([]linkingv2.EquityTargetRow(nil), rep.Targets...)
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].InboundTotal > ranked[j].InboundTotal })
	for _, t := range ranked[:min(equityTop, len(ranked))] {
		if t.InboundTotal == 0 {
			break
		}
		top.Items = append(top.Items, ui.BarItem{Label: t.TargetName, Href: a.adminPath + "/settings/linking/equity/" + t.TargetEntityID.String(), Value: fmtNum(int64(t.InboundTotal)), N: float64(t.InboundTotal)})
	}
	tiers := ui.CategoryBar{Label: l.T(msgLinkingTiersLabel)}
	for _, k := range equityTierKinds {
		if len(rep.Targets) == 0 {
			break
		}
		tiers.Segments = append(tiers.Segments, ui.CategorySegment{Label: l.T(k.label), Value: fmtNum(int64(tierCount[k.key])), Kind: k.kind, N: float64(tierCount[k.key])})
	}
	maxIn := 0
	for _, t := range rep.Targets {
		maxIn = max(maxIn, t.InboundTotal)
	}
	total := len(rows)
	lo, hi := min((page-1)*rulesPerPage, total), min(page*rulesPerPage, total)
	query := url.Values{}
	for k, v := range map[string]string{"tier": tier, "schema": schema, "q": q} {
		if v != "" {
			query.Set(k, v)
		}
	}
	tierOpt := func(value, id string) ui.Option {
		label := l.T(id)
		if value != "" {
			label = l.T(msgLinkingTierCount, i18n.A("tier", label), i18n.A("n", strconv.Itoa(tierCount[value])))
		}
		return ui.Option{Value: value, Label: label, Selected: tier == value}
	}
	t := ui.Table{
		ID: "equity", Caption: l.T(msgLinkingEquityCaption), BaseURL: a.adminPath + "/settings/linking/equity", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "target", Label: l.T(msgLinkingColPage)}, {Key: "type", Label: l.T(msgLinkingColType)}, {Key: "tier", Label: l.T(msgLinkingColTier)}, {Key: "inbound", Label: l.T(msgLinkingColLinksIn), Align: "right"}, {Key: "from", Label: l.T(msgLinkingColComingFrom)}},
		Query:   q, SearchLabel: l.T(msgLinkingSearchPages),
		Filters: []ui.Filter{
			{Name: "tier", Label: l.T(msgLinkingColTier), Options: []ui.Option{tierOpt("", msgLinkingAllTiers), tierOpt("primary", msgLinkingTierPrimary), tierOpt("secondary", msgLinkingTierSecondary), tierOpt("cluster", msgLinkingTierCluster), tierOpt("none", msgLinkingTierNoTier)}},
			{Name: "schema", Label: l.T(msgLinkingPageType), Options: schemaOpts},
		},
		Page:  ui.Pagination{Page: page, PerPage: rulesPerPage, Total: total, BaseURL: a.adminPath + "/settings/linking/equity", Query: query},
		Empty: ui.Empty{Icon: "link", Title: l.T(msgLinkingEquityEmpty), Body: l.T(msgLinkingEquityEmptyBody)},
	}
	for _, row := range rows[lo:hi] {
		var parts []string
		keys := make([]string, 0, len(row.InboundBySourceSchema))
		for k := range row.InboundBySourceSchema {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+" "+strconv.Itoa(row.InboundBySourceSchema[k]))
		}
		id := row.TargetEntityID.String()
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: row.TargetName, Cells: []ui.Cell{
			{Text: row.TargetName + " (/" + row.TargetSlug + ")", Link: a.adminPath + "/settings/linking/equity/" + id}, {Text: row.TargetSchema}, {Badge: tierBadge(l, row.Tier)}, {Text: strconv.Itoa(row.InboundTotal), Bar: inboundBar(l, row.InboundTotal, maxIn)}, {Text: strings.Join(parts, ", ")},
		}, Actions: []ui.Action{{Label: l.T(msgLinkingInboundLinks), Href: a.adminPath + "/settings/linking/equity/" + id}}})
	}
	v := a.NewView(w, r, l.T(msgLinkingTabEquity))
	v.Data = equityPage{
		Tabs: a.linkTabs(l, a.adminPath+"/settings/linking/equity"), Table: t, Top: top, Tiers: tiers,
		Stats: []ui.Stat{{Label: l.T(msgLinkingStatLinks), Value: fmtNum(int64(rep.LinksTotal))}, {Label: l.T(msgLinkingStatSources), Value: fmtNum(int64(rep.UniqueSources))}},
	}
	a.Render(w, r, http.StatusOK, "linking/equity", v)
}

type inboundPage struct {
	Target  string
	Table   ui.DataTable
	Total   int
	Actions []ui.Button
}

func (a *Admin) handleInbound(w http.ResponseWriter, r *http.Request) {
	ls, ok := a.linkStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		a.errorBackT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgLinkingPageMissing, a.adminPath+"/settings/linking/equity", msgLinkingBackEquity)
		return
	}
	rows, err := ls.Inbound(r.Context(), id)
	if err != nil {
		a.logger().Error("inbound links failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLinkingInboundFail)
		return
	}
	name := ls.EntityName(r.Context(), id)
	if name == "" && len(rows) == 0 {
		a.errorBackT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgLinkingPageMissing, a.adminPath+"/settings/linking/equity", msgLinkingBackEquity)
		return
	}
	d := inboundPage{Target: name, Total: len(rows), Actions: []ui.Button{{Label: l.T(msgLinkingBackEquity), Href: a.adminPath + "/settings/linking/equity"}}, Table: ui.DataTable{Caption: l.T(msgLinkingInboundCaption, i18n.A("page", name)), Columns: []string{l.T(msgLinkingColFromPage), l.T(msgLinkingColType), l.T(msgLinkingColLinkText), l.T(msgLinkingColLinkAddress)}, Empty: l.T(msgLinkingInboundEmpty)}}
	for _, row := range rows {
		d.Table.Rows = append(d.Table.Rows, ui.DataRow{Label: row.SourceName + " (/" + row.SourceSlug + ")", Cells: []string{row.SourceSchema, row.AnchorText, row.Href}})
	}
	v := a.NewView(w, r, l.T(msgLinkingInboundTitle, i18n.A("page", name)))
	v.Crumbs = a.areaCrumbs("linking", Crumb{Label: l.T(msgLinkingTabEquity), Href: a.adminPath + "/settings/linking/equity"}, Crumb{Label: name})
	v.Data = d
	a.Render(w, r, http.StatusOK, "linking/inbound", v)
}
