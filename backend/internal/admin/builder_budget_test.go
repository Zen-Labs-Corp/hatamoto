package admin

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/budgetfile"
)

// The builder budget is split in two. first is the first-paint JS: the static import
// closure of what the page loads eagerly (admin, the module tags, the preloads). total
// adds everything reached through a dynamic import(): lazy chunks (section-form widgets,
// the Tiptap kit, the Style tab). History of the old single ceiling (editor_js_gzip, retired
// by builder-e0-budget-split): 120 -> 128 KiB (admin design pass PR-A: styled Select) ->
// 132 KiB (admin-editors PR-C: phone builder bar), measured 133,592 B when it was split.
const (
	// builderFirstCeil is the acceptance ceiling of the first-paint JS, independent of the
	// budget file's cap (measured + 2 KiB), so a cap edit alone cannot hide growth past it.
	builderFirstCeil = 117 * 1024
	// builderFirstCap only seeds the first-paint cap in the budget file (measured 87,207 B + 2 KiB, E0);
	// the cap stored in admin.json is the one enforced.
	builderFirstCap = 87207 + 2048
	// builderTotalCap is the cap of static + lazy JS: measured 356,670 B + 1 KiB (ref-fact-embeds: the fact picker dialog, the editor factEmbed node and the builder Fact inspector branch, +4,483 B over 352,187 B; it was 352,187 B + 1 KiB, admin strings 8a: the rich text field name no longer depends on the English required marker, +136 B over 352,051 B; it was 352,051 B + 1 KiB, admin script strings 7c8b: builder device, state and base property names, controls, box model, class panel and Site styles, +1,721 B over 350,330 B; it was 350,330 B + 1 KiB, admin script strings 7c8: builder Style tab groups, property names, option names, hints and status sentences, +1,480 B over 348,850 B; it was 348,850 B + 1 KiB, admin script strings 7c7b: builder element settings, Items panel and Style tab context line, +972 B over 347,878 B; it was 347,878 B + 1 KiB, admin script strings 7c7: builder inspector, Content tab, loop filters and kind names, +1,622 B over 346,256 B; it was 346,256 B + 1 KiB, the rich text editor keeps imported layout markup, the keephtml module, and the first click into a long text no longer scrolls, +7,605 B; it was 338,651 B + 1 KiB, admin script strings 7c6: builder insert, components and layers, +2,437 B over 336,214 B; it was 336,214 B + 1 KiB, admin script strings 7c5: builder keys, commands and history labels, +1,807 B over 334,407 B; it was 334,407 B + 1 KiB, admin script strings 7c4: builder screen and save strings, +2,029 B over 332,378 B; it was 332,378 B + 1 KiB, admin script strings 7c2: canvas and the remaining editor strings, +1,517 B over 330,861 B; it was 330,861 B + 1 KiB, admin script strings 7c: editor core strings, +1,528 B over 329,333 B; it was 329,333 B + 1 KiB, admin script strings 7b: txn and the menu, upload, seo, search and order strings, +693 B over 328,640 B; it was 328,640 B + 1 KiB, admin script strings: the tx helper and the shell, passkey and backup key strings read through it, +562 B over the 328,078 B measured before and +270 B over the 328,370 B of the helper alone; it was 327,374 B + 1 KiB, editor images and asks: one modal popover for link, embed, footnote and alt text, the alt text asked after an image goes in, +3,148 B; it was 324,226 B + 1 KiB, builder canvas typing: theme section text and rich text typed in place, typing into a selected heading, text or button, the section form updated in place, +4,420 B; it was 319,806 B + 1 KiB, builder components: Make component toolbar button and inspector card, +270 B; it was 319,536 B + 1 KiB, builder components: instance panel, component icon and the Components tab, +2,170 B; it was 317,366 B + 1 KiB, builder components: Make component dialog and helpers, +5,236 B; it was 312,130 B + 1 KiB, builder chrome review fixes: Content group by kind and inspector focus, +291 B; it was 311,839 B + 1 KiB, builder chrome redesign: icon rail, canvas dock, ruler, tabless inspector, per-property menu, +2,768 B; it was 309,071 B + 1 KiB, editor link popover next to the selection, +1,469 B on top of main; it was 306,914 B + 1 KiB, media picker audio type and tile metadata, +166 B; it was 305,619 B + 1 KiB, editor text editing: Enter split, click and drag to edit, +1,555 B on top of main; it was 304,064 B + 1 KiB, editor insert points: strip placement from content boxes, edge-point crowding and the compact section plus, +2,357 B on top of main; it was 302,134 B + 1 KiB, editor Preview on drafts and unsaved published preview, +1,438 B; it was 300,514 B + 1 KiB, query loop sort and attribute filters, the loopattrs module and the inspector rows, +3,762 B; it was 296,752 B + 1 KiB, admin panels load through htmx with per-page caching, abort in-flight picker loads, +1,103 B; it was 295,649 B + 1 KiB, query loop Filters group, the loopparams module, +1,606 B; it was 294,043 B + 1 KiB, forms designer: the command log, drag source and save reply moved into their own modules, +1,342 B; it was 292,701 B + 1 KiB, builder chrome review fixes: Fit menu radio items, Add section pill placement, Preview states, +2,682 B; it was 290,019 B + 1 KiB, builder chrome match: top bar, stage bar, canvas selection marks, Insert cards, slash popover, +3,357 B; it was 286,662 B + 1 KiB, builder inspector match to the mockup: icon Align rows, one-line Fill, Wt field, +1,547 B; it was 285,115 B + 1 KiB, builder inspector restyle: Design tab, primary rows with More, 28px scrub fields, Visibility on the Advanced tab, +5,655 B; it was 279,460 B + 1 KiB, builder Layers panel, the lazy Pages tab, +1,071 B; it was 278,389 B + 1 KiB, builder Layers panel, field selection, inspector field mode and the canvas field outline, +2,802 B; it was 275,587 B + 1 KiB, builder Layers panel, navigator rows and caption, +1,349 B; it was 274,238 B + 1 KiB, builder chrome rebased onto the Translations drawer, +1,144 B; it was 273,094 B + 1 KiB, builder chrome: top bar, hint bar, Insert tab cards and the page shortcuts, +2,393 B; it was 270,267 B + 1 KiB, builder inspector visual pass: compact Style tab, size centre in the box model, +1,590 B; it was 268,677 B + 1 KiB, builder inspector redesign: header, context line, groups, box model, swatches and scrub, +6,339 B; it was 262,338 B + 1 KiB, builder canvas direct manipulation and visual fixes, +10,683 B; it was 251,655 B + 1 KiB, navigator field-row review fixes, +239 B; it was 251,416 B + 1 KiB, navigator field rows, +1,220 B; before that 249,775 B + 1 KiB, navigator review fixes; it was 248,647 B + 1 KiB, navigator redesign; before that 242,008 B + 3 KiB, SEO drawer).
	builderTotalCap = 356670 + 1024
)

// hmImportRx finds a static or dynamic import of a first-party module. Vendored
// specifiers (@tiptap/*, htmx, sortablejs) never start with @hm/, so they stay out.
var hmImportRx = regexp.MustCompile(`(?:\bfrom|\bimport)\s*\(?\s*["'](@hm/[a-z/]+)["']`)

// hmStaticRx finds static edges only (`from "x"`, `import "x"`), the same shape as the
// asset builder's staticRx: what modulepreload would fetch, so what first paint costs.
var hmStaticRx = regexp.MustCompile(`(?:\bfrom|\bimport)\s*["'](@hm/[a-z/]+)["']`)

// lazyOnly are modules that must stay out of first paint and in the total graph. A static
// import creeping back from a core module, or a builder.html module tag, fails here.
var lazyOnly = []string{"editor/kit", "editor/mount", "content", "repeater", "listlogic", "builder/style", "builder/reuse", "builder/componentstab", "builder/keys", "builder/fields", "builder/presetpanel", "builder/designops", "builder/controls", "builder/controlsui", "builder/boxmodel", "builder/presetsrc", "builder/clipops", "builder/ctxmenu", "builder/banners", "builder/drag", "builder/picker", "builder/history", "builder/historylabel", "builder/addtab", "builder/savedialog", "builder/commandk", "builder/recent", "builder/patterns", "builder/slashpop", "builder/sectioncard", "builder/startpanel", "builder/coachmarks", "builder/sitestyles", "builder/colournames", "builder/inlinehtml", "builder/inlinefield", "builder/fieldjump", "builder/elementsettings", "canvas/fmtbar", "canvas/chrome", "canvas/points", "canvas/padding", "canvas/chromemodel", "canvas/direct", "builder/inspcontent", "builder/loopparams", "builder/loopattrs", "builder/inspheader", "builder/scrub", "builder/inspctx", "builder/inspgroups", "builder/swatches", "builder/showon", "builder/columnsops", "builder/items", "builder/restoreops", "builder/noderestore", "builder/seodrawer", "builder/translationsdrawer", "builder/pagestab", "builder/propmenu", "builder/componentops", "builder/componentdialog"}

// The builder screen's first-party JS (entry, preloads and everything they
// import, the Tiptap kit modules included, the vendored libraries excluded) stays
// within the budgets. The tables are logged so growth is visible.
func TestBudgetBuilderScreenJS(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	as, _ := r.a.state()
	scripts, preloads := moduleTags(builderPage(t, r, builderOnlyDoc))
	entries := append(append([]string{"admin"}, scripts...), preloads...)

	// walk returns the gzip -9 size per module reachable from the entries along rx edges.
	walk := func(rx *regexp.Regexp) map[string]int {
		seen := map[string]int{}
		var visit func(spec string)
		visit = func(spec string) {
			name := strings.TrimPrefix(spec, "@hm/")
			if _, ok := seen[name]; ok {
				return
			}
			u := as.JSURL(name)
			f, ok := as.files[strings.TrimPrefix(u, "/admin/_/")]
			if !ok {
				t.Errorf("module %s is imported but not served", spec)
				return
			}
			body, err := f.bytes()
			if err != nil {
				t.Errorf("read %s: %v", spec, err)
				return
			}
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			_, _ = zw.Write(body)
			_ = zw.Close()
			seen[name] = buf.Len()
			for _, m := range rx.FindAllSubmatch(body, -1) {
				visit(string(m[1]))
			}
		}
		for _, n := range entries {
			visit("@hm/" + n)
		}
		return seen
	}
	sum := func(m map[string]int) (n int) {
		for _, sz := range m {
			n += sz
		}
		return n
	}
	table := func(m map[string]int) string {
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool { return m[names[i]] > m[names[j]] })
		var tbl strings.Builder
		for _, n := range names {
			fmt.Fprintf(&tbl, "\n  %-18s %6d B", n, m[n])
		}
		return tbl.String()
	}

	first, all := walk(hmStaticRx), walk(hmImportRx)
	firstB, totalB := sum(first), sum(all)
	t.Logf("builder first-paint JS (static closure), gzip -9 per file: %d B (%.1f KiB) in %d files%s", firstB, float64(firstB)/1024, len(first), table(first))
	t.Logf("builder total JS (static + lazy), gzip -9 per file: %d B (%.1f KiB) of %d KiB in %d files", totalB, float64(totalB)/1024, builderTotalCap/1024, len(all))
	if firstB > builderFirstCeil {
		t.Errorf("builder first-paint JS is %d B gzipped, over the %d B ceiling", firstB, builderFirstCeil)
	}
	if totalB > builderTotalCap {
		t.Errorf("builder total JS is %d B gzipped, over the %d B budget", totalB, builderTotalCap)
	}
	budgetfile.Check(t, "admin", "editor_js_first_gzip", int64(firstB), budgetfile.Metric{Unit: "bytes", Cap: builderFirstCap, TolAbs: 1024})
	budgetfile.Check(t, "admin", "editor_js_total_gzip", int64(totalB), budgetfile.Metric{Unit: "bytes", Cap: builderTotalCap, TolAbs: 1024})
	budgetfile.Check(t, "admin", "canvas_host_gzip", int64(all["canvas/host"]), budgetfile.Metric{Unit: "bytes", TolAbs: 512})
	for _, must := range []string{"builder/screen", "canvas/host"} {
		if _, ok := first[must]; !ok {
			t.Errorf("%s is not in the first-paint graph: the walk lost a branch", must)
		}
	}
	for _, lazy := range lazyOnly {
		if _, ok := first[lazy]; ok {
			t.Errorf("%s is in the first-paint graph: it must be reached by import() only", lazy)
		}
		if _, ok := all[lazy]; !ok {
			t.Errorf("%s is not in the total graph: the walk lost a dynamic edge", lazy)
		}
	}
}
