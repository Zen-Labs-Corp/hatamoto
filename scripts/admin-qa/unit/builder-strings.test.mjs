// The builder's script strings (#792) read through the pack. Run: node --test scripts/admin-qa/unit/builder-strings.test.mjs
import { register } from "node:module";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/", import.meta.url).href;
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@hm/")) return { url: ${JSON.stringify(root)} + s.slice(4) + ".js", shortCircuit: true };
      return next(s, c);
    }`),
);

const pack = {
  "admin.js.bs_saved": "[p] Saved",
  "admin.js.bs_status_saved": "[p] {status} saved",
  "admin.js.bs_saved_at": "[p] at {at}",
  "admin.js.bs_session_ended": "[p] ended",
  "admin.js.bs_field_guard": "[p] guard",
  "admin.js.bs_where": "[p] {name}",
  "admin.js.saving": "[p] Saving",
  "admin.js.bs_restore_title": "[p] {name}",
  "admin.js.bs_keys_insert": "[p] Insert",
  "admin.js.bs_key_undo": "[p] Undo",
  "admin.js.bs_sheet_title": "[p] Shortcuts",
  "admin.js.bs_ck_undo": "[p] Undo",
  "admin.js.bs_menu_delete_n": "[p] {n} del",
  "admin.js.bs_menu_edit": "[p] Edit",
  "admin.js.bs_copied_n": "[p] copied {n}",
  "admin.js.bs_hl_insert": "[p] ins {name}",
  "admin.js.bs_hl_delete_n": "[p] del {n}",
  "admin.js.bs_hl_change_at": "[p] {prop}/{device}",
  "admin.js.bs_hist_original": "[p] Original",
  "admin.js.bs_hist_insert": "[p] Insert",
  "admin.js.bs_hist_min_ago": "[p] {n}m",
  "admin.js.bs_hl_insert_section": "[p] sec {name}",
  "admin.js.bs_hint_spacer": "[p] space",
  "admin.js.bs_blurb_hero": "[p] hero",
  "admin.js.bs_pick_element": "[p] el",
  "admin.js.bs_pick_n_columns": "[p] {n} cols",
  "admin.js.bs_nav_n_blocks": "[p] {n} b",
  "admin.js.bs_nav_hidden": "[p] hid",
  "admin.js.bs_nav_hidden_on": "[p] hid on {devices}",
  "admin.js.bs_nav_hidden_on_device": "[p] hid on {device}",
  "admin.js.bs_nav_on_device": "[p] on {device}",
  "admin.js.bs_nav_bound": "[p] {name} bound",
  "admin.js.bs_ck_tablet": "[p] Tab",
  "admin.js.bs_ck_phone": "[p] Ph",
  "admin.js.bs_used_on_n": "[p] used {n}",
  "admin.js.bs_component_hint": "[p] comp",
  "admin.js.bs_cols_refuse": "[p] refuse",
  "admin.js.bs_hl_split_text": "[p] split",
  "admin.js.bs_hl_change_text": "[p] Change text",
  "admin.js.bs_kind_accorditem": "[p] acc",
  "admin.js.bs_ref_name": "[p] comp {name}",
  "admin.js.bs_ref_missing_name": "[p] gone",
  "admin.js.bs_kind_grid": "[p] grid",
  "admin.js.bs_pm_use_data": "[p] data…",
  "admin.js.bs_sg_parent": "[p] parent",
  "admin.js.bs_fg_corners": "[p] corners",
  "admin.js.bs_fg_more_layout": "[p] more layout",
  "admin.js.bs_short_gap": "[p] gap",
  "admin.js.bs_cx_state": "[p] state",
  "admin.js.bs_st_inherited_from": "[p] from {from} {value}",
  "admin.js.bs_sn_ml": "[p] ml",
  "admin.js.bs_st_ease_in": "[p] ease in",
  "admin.js.bs_st_ms": "[p] {n}ms",
  "admin.js.bs_st_small": "[p] small",
  "admin.js.bs_pm_scope_set": "[p] {scope} set",
  "admin.js.bs_hdr_section_n": "[p] sec {n}",
  "admin.js.bs_pn_count": "[p] cols",
  "admin.js.bs_ord_newest": "[p] new",
  "admin.js.bs_ic_filters_n": "[p] filters {n}",
  "admin.js.bs_kind_loopempty": "[p] empty",
  "admin.js.bs_op_lt": "[p] lt",
  "admin.js.bs_cx_hover": "[p] hover",
  "admin.js.bs_cx_note_md_state": "[p] {state} md {px}",
  "admin.js.bs_cx_note_base": "[p] base",
  "admin.js.bs_it_item_n": "[p] item {n}",
  "admin.js.bs_it_move_tab_up": "[p] up tab {name}",
  "admin.js.bs_es_anchor_taken": "[p] taken {anchor}",
  "admin.js.bs_es_gallery_unnamed_n": "[p] {n} unnamed",
  "admin.js.bs_es_link_interactive": "[p] inside {name}",
  "admin.js.bs_es_anchor_hint": "[p] anchor hint",
  "admin.js.bs_bp_at": "[p] {state} @ {device}",
  "admin.js.bs_bp_device_max": "[p] {device} max {px}",
  "admin.js.bs_sn_pt": "[p] pt",
  "admin.js.bs_co_inherited_from": "[p] from {from}",
  "admin.js.bs_co_spacing_step_value": "[p] space {step} = {value}",
  "admin.js.bs_cu_aria_none": "[p] {name} none",
  "admin.js.bs_pp_drift_on": "[p] {prop}|{at}|{own}|{preset}|{from}",
  "admin.js.bs_pp_none": "[p] none",
  "admin.js.bs_ss_secondary": "[p] secondary",
  "admin.js.bs_ss_corners_md": "[p] medium corners",
  "admin.js.bs_ss_err_radius": "[p] radius",
};
let owner = "[data-hm-bs-t]";
globalThis.document = {
  querySelector: (s) => (s.split(",").includes(owner) ? { dataset: { hmT: JSON.stringify(pack) }, ownerDocument: { documentElement: { lang: "en" } } } : null),
};

const sync = await import(new URL("../../../backend/web/admin/js/builder/sync.js", import.meta.url));
const reply = await import(new URL("../../../backend/web/admin/js/builder/savereply.js", import.meta.url));
const selinfo = await import(new URL("../../../backend/web/admin/js/builder/selinfo.js", import.meta.url));
const card = await import(new URL("../../../backend/web/admin/js/builder/sectioncard.js", import.meta.url));

test("the save state line, short line and time read the pack", () => {
  assert.equal(sync.stateLine({ state: "saved" }, {}), "[p] Saved");
  assert.equal(sync.stateLine({ state: "saving" }, {}), "[p] Saving");
  assert.equal(sync.shortLine({ state: "saved" }, "Draft"), "[p] Draft saved");
  assert.equal(sync.savedTime("14:02"), "[p] at 14:02");
});

test("mapSaveReply finds the builder owner and the forms owner", () => {
  assert.equal(reply.mapSaveReply(401, {}).message, "[p] ended");
  owner = "[data-hm-fd-t]";
  assert.equal(reply.mapSaveReply(401, {}).message, "[p] ended");
  owner = "[data-hm-bs-t]";
});

test("the restore title reads the pack", async () => {
  const nr = await import(new URL("../../../backend/web/admin/js/builder/noderestore.js", import.meta.url));
  assert.equal(nr.restoreTitle("", "Heading"), "[p] Heading");
});

test("the field guard and the card tooltip read the pack", () => {
  assert.equal(selinfo.fieldGuard("remove", {}), "[p] guard");
  assert.equal(card.whereText({ name: "Hero" }), "[p] Hero");
});

test("the shortcut sheet groups and descriptions read the pack", async () => {
  const { GROUPS } = await import(new URL("../../../backend/web/admin/js/builder/keys.js", import.meta.url));
  assert.equal(GROUPS[0][0], "[p] Insert");
  assert.equal(GROUPS.at(-1)[1][0][1], "[p] Undo");
});

test("the command palette, the element menu and the clipboard announcements read the pack", async () => {
  const { commandsFor } = await import(new URL("../../../backend/web/admin/js/builder/commandk.js", import.meta.url));
  assert.equal(commandsFor({})[0].name, "[p] Undo");
  const { menuItems } = await import(new URL("../../../backend/web/admin/js/builder/ctxmenu.js", import.meta.url));
  const leaf = (id) => ({ id, t: "text", p: { text: id } });
  const doc = { v: 2, nodes: [{ id: "a", t: "container", c: [leaf("a1"), leaf("a2")] }] };
  const kinds = [{ kind: "container", children: true }, { kind: "text", children: false }];
  const rows = menuItems({ doc, selection: ["a1", "a2"], selected: "a2", kinds, reuse: false }).filter((r) => !r.sep);
  assert.equal(rows[0].label, "[p] Edit");
  assert.equal(rows.at(-1).label, "[p] 2 del");
  const clip = await import(new URL("../../../backend/web/admin/js/builder/clipops.js", import.meta.url));
  Object.defineProperty(globalThis, "navigator", { value: { clipboard: { writeText: async () => {} } }, configurable: true });
  globalThis.location = { origin: "https://x.test" };
  const said = [];
  await clip.copy({ doc, announce: (m) => said.push(m) }, ["a1"]);
  assert.equal(said.at(-1), "[p] copied 1");
});

test("history labels and the History panel rows read the pack", async () => {
  const { derive } = await import(new URL("../../../backend/web/admin/js/builder/historylabel.js", import.meta.url));
  const { historyRows, ago } = await import(new URL("../../../backend/web/admin/js/builder/history.js", import.meta.url));
  const { makeKindNames } = await import(new URL("../../../backend/web/admin/js/builder/kindnames.js", import.meta.url));
  const kindName = makeKindNames();
  const before = { v: 2, nodes: [{ id: "c", t: "container" }, { id: "h", t: "heading", p: { text: "x" } }] };
  const d = (ops, label = "") => derive(ops, before, { kindName, label });
  assert.equal(d([{ op: "insert", parent: "", index: 0, node: { id: "n", t: "heading" } }], "Insert"), "[p] ins Heading");
  assert.equal(d([{ op: "remove", id: "c" }, { op: "remove", id: "h" }]), "[p] del 2");
  assert.equal(d([{ op: "setStyle", id: "h", bp: "md", key: "color", value: "x" }], "Style"), "[p] Text colour/[p] Tab");
  const rows = historyRows({ past: [{ label: "Insert", t: 0 }], future: [] }, 300000);
  assert.deepEqual(rows.map((r) => r.label), ["[p] Original", "[p] Insert"]);
  assert.equal(ago(300000), "[p] 5m");
});

test("the Insert tab hints, pattern blurbs and picker names read the pack", async () => {
  const { addLabel, itemsOf } = await import(new URL("../../../backend/web/admin/js/builder/palette.js", import.meta.url));
  assert.equal(addLabel({ parent: "", index: 0 }, "Hero"), "[p] sec Hero");
  assert.equal(itemsOf([{ kind: "spacer" }], []).find((i) => i.key === "spacer").hint, "[p] space");
  const { BLURB } = await import(new URL("../../../backend/web/admin/js/builder/patterns.js", import.meta.url));
  assert.equal(BLURB.hero, "[p] hero");
  const { MORE, LAYOUTS } = await import(new URL("../../../backend/web/admin/js/builder/picker.js", import.meta.url));
  assert.equal(MORE[0].label, "[p] el");
  assert.equal(LAYOUTS[1].name, "[p] 2 cols");
});

test("the Layers meta line reads the pack", async () => {
  const { metaOf } = await import(new URL("../../../backend/web/admin/js/builder/navigator.js", import.meta.url));
  const node = { id: "s", t: "container", c: [{ id: "a", t: "text" }, { id: "b", t: "text" }] };
  assert.ok(metaOf({ section: true, node }).startsWith("[p] 2 b"));
  assert.equal(metaOf({ section: true, node: { ...node, s: { base: { hide: true } } } }), "[p] 2 b · [p] hid");
});

test("the Layers hidden badge, device names and bound label read the pack", async () => {
  const { metaOf, hiddenBadge, label } = await import(new URL("../../../backend/web/admin/js/builder/navigator.js", import.meta.url));
  const node = { id: "s", t: "container", c: [], s: { md: { hide: true } } };
  assert.ok(metaOf({ section: true, node }).includes("[p] hid on [p] Tab, [p] Ph"), "device names come from the pack");
  const mk = () => ({ kids: [], attrs: {}, setAttribute() {}, append(...k) { this.kids.push(...k); }, set textContent(v) { this.kids = [v]; } });
  const real = globalThis.document.createElement;
  globalThis.document.createElement = mk;
  let pill;
  try {
    pill = hiddenBadge(null, "sm");
  } finally {
    globalThis.document.createElement = real;
  }
  assert.equal(pill.kids[0], "[p] hid");
  assert.equal(pill.kids.at(-1).kids.join(""), " [p] on [p] Ph");
  assert.equal(label({ t: "text", p: {}, b: { text: "x" } }, [], () => "Text", []), "[p] Text bound");
});

test("the component usage line and the component palette hint read the pack", async () => {
  const { usageSummary } = await import(new URL("../../../backend/web/admin/js/builder/reuse.js", import.meta.url));
  assert.equal(usageSummary(2, false), "[p] used 2");
  const { reuseItems } = await import(new URL("../../../backend/web/admin/js/builder/reuseops.js", import.meta.url));
  assert.equal(reuseItems({ blocks: [{ id: "b", name: "B" }] })[0].hint, "[p] comp");
});

test("the columns refusal and the inline text history label read the pack", async () => {
  const { REFUSE } = await import(new URL("../../../backend/web/admin/js/builder/columnsops.js", import.meta.url));
  assert.equal(REFUSE, "[p] refuse");
  const { mountInline } = await import(new URL("../../../backend/web/admin/js/builder/inlinehtml.js", import.meta.url));
  let seen = "";
  const i = mountInline({ run: (ops, o) => ((seen = o.label), true), doc: () => ({ v: 2, nodes: [] }), renderer: {} });
  i.text("x", "text", "a", true);
  assert.equal(seen, "[p] Change text");
});

test("kind names, component row names and container names read the pack", async () => {
  const { makeKindNames } = await import(new URL("../../../backend/web/admin/js/builder/kindnames.js", import.meta.url));
  assert.equal(makeKindNames()("accorditem"), "[p] acc");
  assert.equal(makeKindNames()("loopempty"), "[p] empty");
  const { refLabel } = await import(new URL("../../../backend/web/admin/js/builder/reuseops.js", import.meta.url));
  assert.equal(refLabel({ p: { block: "zz" } }, []), "[p] comp [p] gone");
  const { label } = await import(new URL("../../../backend/web/admin/js/builder/navigator.js", import.meta.url));
  assert.equal(label({ id: "g", t: "container", p: { layout: "grid" } }), "[p] grid");
});

test("the property menu and the inspector header read the pack", async () => {
  const { menuModel } = await import(new URL("../../../backend/web/admin/js/builder/propmenu.js", import.meta.url));
  const items = menuModel({ device: "base", setAt: (bp) => bp === "sm", data: true });
  assert.equal(items.at(-1).text, "[p] data…");
  assert.ok(items.find((i) => i.bp === "sm").text.startsWith("[p] "));
  assert.equal(items.find((i) => i.bp === "md").text, "[p] Tab (≤1024px)");
  const el = (tag) => {
    const e = { tag, attrs: {}, kids: [], textContent: "", classList: { toggle() {}, add() {}, contains: () => false }, setAttribute(k, v) { this.attrs[k] = String(v); }, getAttribute(k) { return this.attrs[k] ?? null; }, append(...k) { this.kids.push(...k); }, replaceChildren(...k) { this.kids = k; }, addEventListener() {}, querySelector: () => null, hidePopover() {} };
    return e;
  };
  const real = globalThis.document.createElement;
  globalThis.document.createElement = el;
  try {
    const { header } = await import(new URL("../../../backend/web/admin/js/builder/inspheader.js", import.meta.url));
    const sec = { id: "s", t: "container", p: { tag: "section" }, c: [{ id: "a", t: "text", c: [] }, { id: "b", t: "text", c: [] }] };
    const out = header({ node: sec, name: "Sec", api: { getDoc: () => ({ nodes: [sec] }), select() {}, rename() {}, copyStyle() {}, pasteStyle() {} } });
    const found = [];
    const walk = (n) => (found.push(n), (n.kids ?? []).forEach(walk));
    walk(out);
    assert.ok(found.some((n) => n.attrs?.class === "hm-bs-sub" && n.textContent === "[p] sec 2"));
  } finally {
    globalThis.document.createElement = real;
  }
});

test("the Content tab prop names read the pack", async () => {
  const { propName, PROP_NAMES } = await import(new URL("../../../backend/web/admin/js/builder/inspcontent.js", import.meta.url));
  assert.equal(propName("count"), "[p] cols");
  assert.equal(propName("text"), "Text");
  assert.equal(PROP_NAMES.count, "[p] cols");
});

test("the loop filters label reads the pack", async () => {
  const { filtersLabel } = await import(new URL("../../../backend/web/admin/js/builder/loopparams.js", import.meta.url));
  assert.equal(filtersLabel(2), "[p] filters 2");
  assert.equal(filtersLabel(0), "Filters");
});

test("the loop filter operators read the pack and keep their codes", async () => {
  const { opsFor } = await import(new URL("../../../backend/web/admin/js/builder/loopattrs.js", import.meta.url));
  assert.deepEqual(opsFor("number").slice(0, 3), [["eq", "is"], ["lt", "[p] lt"], ["lte", "is at most"]]);
});

test("the Style tab context line reads the pack", async () => {
  const { overrideNote, STATE_CHOICES } = await import(new URL("../../../backend/web/admin/js/builder/inspctx.js", import.meta.url));
  assert.equal(overrideNote("md", "hover"), "[p] [p] hover md 1024");
  assert.equal(overrideNote("base"), "[p] base");
  assert.equal(overrideNote("sm"), "Values set here override Tablet on screens ≤640px.");
  assert.equal(STATE_CHOICES.find(([id]) => id === "hover")[1], "[p] hover");
});

test("the Items panel reads the pack", async () => {
  const { itemName, itemWords } = await import(new URL("../../../backend/web/admin/js/builder/items.js", import.meta.url));
  assert.equal(itemName({ t: "tabpanel", p: {} }, "label", 1), "[p] item 2");
  assert.equal(itemWords("tab").up("One"), "[p] up tab One");
  assert.equal(itemWords("image").add(), "Add image");
});

test("element settings errors and warnings read the pack", async () => {
  const { anchorProblem, lightboxWarning, linkProblem } = await import(new URL("../../../backend/web/admin/js/builder/elementsettings.js", import.meta.url));
  assert.equal(anchorProblem("buy", { id: "x" }, { nodes: [{ id: "a", t: "button", p: { anchor: "buy" } }] }), "[p] taken buy");
  const img = { t: "image", p: {} };
  assert.equal(lightboxWarning({ t: "gallery", p: { lightbox: true }, c: [img, img] }, null), "[p] 2 unnamed");
  assert.match(linkProblem({ t: "container", p: {}, c: [{ id: "b", t: "button", p: {} }] }, { button: { ia: true } }), /^\[p\] inside /);
});

// advancedExtras needs the DOM stub of builder-elementsettings-dom (no shared helper file), so the Advanced tab is checked at the source:
// each field reads its name, hint and history label through tx; the id and English sit on one call.
test("the Advanced tab fields read the pack", () => {
  const src = readFileSync(new URL("../../../backend/web/admin/js/builder/elementsettings.js", import.meta.url), "utf8");
  for (const [id, en] of [["bs_es_anchor", "Anchor"], ["bs_es_anchor_hint", "Lowercase letters, digits and hyphens. Link to it with #anchor."], ["bs_es_aria", "Accessible name"], ["bs_es_tip", "Tooltip"], ["bs_es_tip_hint", "Shown when the pointer rests on the element."]]) {
    assert.ok(src.includes(`tx(bsT(), "admin.js.${id}", ${JSON.stringify(en)})`), id);
  }
  assert.ok(src.includes('{ prop: tx(bsT(), "admin.js.bs_es_tip", "Tooltip") }'));
  assert.equal(pack["admin.js.bs_es_anchor_hint"], "[p] anchor hint");
});

test("the Style tab groups read the pack and keep their ids", async () => {
  const { groupsFor } = await import(new URL("../../../backend/web/admin/js/builder/style.js", import.meta.url));
  const { figmaGroups, SHORT, PRIMARY } = await import(new URL("../../../backend/web/admin/js/builder/inspgroups.js", import.meta.url));
  const spec = JSON.parse(readFileSync(new URL("../../../backend/testdata/stylespec/table.json", import.meta.url), "utf8"));
  const groups = groupsFor(spec, { id: "c", t: "text" }, { id: "p", t: "container" });
  assert.equal(groups.find((g) => g.id === "Parent").name, "[p] parent");
  const fg = figmaGroups(groupsFor(spec, { id: "c", t: "container" }, null), { t: "container" });
  assert.equal(fg.find((g) => g.id === "Corners").name, "[p] corners");
  assert.deepEqual(fg.find((g) => g.id === "Corners").primary.map((e) => e.key), PRIMARY.Corners);
  assert.equal(fg.find((g) => g.id === "Layout").moreLabel, "[p] more layout");
  assert.ok(figmaGroups(groups, { t: "text" }).find((g) => g.id === "Layout").sub.some((s) => s.id === "Parent"));
  assert.equal(SHORT.gap, "[p] gap");
  assert.equal(SHORT.mt, "↑");
});

test("the Style tab tables read the pack", async () => {
  const { control } = await import(new URL("../../../backend/web/admin/js/builder/style.js", import.meta.url));
  const { NAMES } = await import(new URL("../../../backend/web/admin/js/builder/bp.js", import.meta.url));
  assert.equal(NAMES.ml, "[p] ml");
  assert.equal(NAMES.mr, "Margin right");
  const ease = control({ key: "tease", kind: "enum", enum: { "ease-in": 1, linear: 1 } }).options;
  assert.ok(ease.some(([v, n]) => v === "ease-in" && n === "[p] ease in"));
  assert.ok(ease.some(([v, n]) => v === "linear" && n === "Linear"));
  assert.deepEqual(control({ key: "tdur", kind: "enum", enum: { 75: 1 } }).options, [["75", "[p] 75ms"]]);
  assert.deepEqual(control({ key: "shadow", kind: "enum", enum: { sm: 1 } }).options, [["sm", "[p] small"]]);
});

// contextLine and mountStyle need a DOM (stubs live in builder-inspctx / builder-style tests, no shared helper): checked at the source.
test("the State select and the State announcement read the pack", () => {
  const dir = "../../../backend/web/admin/js/builder/";
  const ctx = readFileSync(new URL(dir + "inspctx.js", import.meta.url), "utf8");
  assert.ok(ctx.includes('"data-hm-bs-ctx-state": "", "aria-label": tx(bsT(), "admin.js.bs_cx_state", "State")'));
  const src = readFileSync(new URL(dir + "style.js", import.meta.url), "utf8");
  assert.match(src, /case "hover": return tx\(bsT\(\), "admin\.js\.bs_st_state_hover", "State: Hover\. Canvas shows hover\."\)/);
  assert.match(src, /querySelector\("select\[data-hm-bs-ctx-state\]"\)/);
  assert.equal(pack["admin.js.bs_cx_state"], "[p] state");
});

test("the Style tab status sentences and Show on labels read the pack", () => {
  const src = readFileSync(new URL("../../../backend/web/admin/js/builder/style.js", import.meta.url), "utf8");
  for (const [id, en] of [["bs_st_set_on", "Set on {at}."], ["bs_st_inherited_from", "Inherited from {from}: {value}."], ["bs_st_not_allowed", "That value is not allowed here. {hint}"], ["bs_st_hl_show_on", "Show on {device}"]]) {
    assert.ok(src.includes(`tx(bsT(), "admin.js.${id}", ${JSON.stringify(en)}`), id);
  }
  assert.ok(!/\$\{on \? "Show"/.test(src));
  assert.equal(pack["admin.js.bs_st_inherited_from"], "[p] from {from} {value}");
});

test("breakpoint, state and base property names read the pack at call time", async () => {
  const { BP_NAME, DEVICE_LABEL, atLabel, NAMES } = await import(new URL("../../../backend/web/admin/js/builder/bp.js", import.meta.url));
  assert.equal(BP_NAME.md, "[p] Tab");
  assert.equal(DEVICE_LABEL.sm, "[p] [p] Ph max 640");
  assert.equal(atLabel("md:hover"), "[p] [p] hover @ [p] Tab");
  assert.equal(atLabel("base"), "Desktop");
  assert.equal(NAMES.pt, "[p] pt");
  assert.equal(NAMES.pb, "Padding bottom");
  owner = "none";
  try {
    assert.equal(BP_NAME.md, "Tablet");
    assert.equal(NAMES.pt, "Padding top");
  } finally {
    owner = "[data-hm-bs-t]";
  }
});

test("source chips and token labels read the pack", async () => {
  const { sourceOf, tokenLabel } = await import(new URL("../../../backend/web/admin/js/builder/controls.js", import.meta.url));
  assert.equal(sourceOf({ source: "inherited", from: "X" }).text, "[p] from X");
  assert.equal(sourceOf({ source: "local", value: 1 }).text, "Set here");
  assert.equal(tokenLabel({ kind: "space" }, "space-4", { space: { 4: "1rem" } }), "[p] space 4 = 1rem");
  assert.equal(tokenLabel({ kind: "space" }, "space-4", { space: {} }), "Spacing 4");
  const src = readFileSync(new URL("../../../backend/web/admin/js/builder/controlsui.js", import.meta.url), "utf8");
  assert.ok(src.includes('tx(bsT(), "admin.js.bs_cu_aria_none", "{name}, None, not set"'));
  assert.ok(src.includes('tx(bsT(), "admin.js.bs_cu_reset", "Reset {name}"'));
  assert.ok(src.includes('const lowerEn = (s) => (bsT()?.dataset?.hmT ? s : s.toLowerCase());'));
});

test("the box model sentences are whole and read the pack", () => {
  const src = readFileSync(new URL("../../../backend/web/admin/js/builder/boxmodel.js", import.meta.url), "utf8");
  for (const [id, en] of [["bs_bm_reset_padding", "Reset padding"], ["bs_bm_padding_tb_preset", "Padding top and bottom: {size}"], ["bs_bm_side_note", "{name}, {value}, {note}"]]) {
    assert.ok(src.includes(`tx(bsT(), "admin.js.${id}", ${JSON.stringify(en)}`), id);
  }
  assert.ok(!/Reset \$\{ring\}/.test(src));
  assert.ok(!/\\u00d7/.test(src));
});

test("the class panel reads the pack", async () => {
  const { presetOptions, driftRows } = await import(new URL("../../../backend/web/admin/js/builder/presetpanel.js", import.meta.url));
  assert.equal(presetOptions([], "")[0][1], "[p] none");
  assert.equal(driftRows({ overrides: [{ bp: "base", key: "pt", own: "a", preset: "b", at: "sm" }] })[0].text, "[p] [p] pt|Desktop|a|b|[p] Ph");
  const src = readFileSync(new URL("../../../backend/web/admin/js/builder/presetpanel.js", import.meta.url), "utf8");
  assert.ok(src.includes('tx(bsT(), "admin.js.bs_pp_reset_aria", "Reset {prop} to the class on all screen sizes", { prop: lowerEn(styleName(r.key)) })'));
});

test("Site styles reads the pack", async () => {
  const { THEME_COLOURS, CORNERS, validate } = await import(new URL("../../../backend/web/admin/js/builder/sitestyles.js", import.meta.url));
  assert.equal(THEME_COLOURS.find((c) => c[0] === "secondary")[1], "[p] secondary");
  assert.equal(CORNERS[1][1], "[p] medium corners");
  assert.equal(validate({ radius_sm: "x" }).radius_sm, "[p] radius");
});

const FILES = ["sync", "selinfo", "sectioncard", "screen", "banners", "noderestore", "phone", "startpanel", "coachmarks", "savedialog", "keys", "commandk", "ctxmenu", "clipops", "historylabel", "history", "addtab", "palette", "patterns", "picker", "slashpop", "navigator", "pagestab", "componentstab", "reuse", "componentdialog", "componentops", "reuseops", "fields", "inlinehtml", "inlinefield", "fieldjump", "columnsops", "kindnames", "inspector", "inspheader", "propmenu", "inspcontent", "loopparams", "loopattrs", "inspctx", "items", "elementsettings", "style", "inspgroups", "bp", "controls", "controlsui", "boxmodel", "presetpanel", "sitestyles"];
test("every converted file defines its owner getter with the exact selector", () => {
  for (const f of FILES) {
    const src = readFileSync(new URL(`../../../backend/web/admin/js/builder/${f}.js`, import.meta.url), "utf8");
    assert.ok(src.includes('const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");'), f);
  }
  const keys = readFileSync(new URL("../../../backend/web/admin/js/builder/keys.js", import.meta.url), "utf8");
  assert.ok(keys.includes('const ownerT = () => globalThis.document?.querySelector?.("[data-hm-bs-t],[data-hm-fd-t]");'));
  const sr = readFileSync(new URL("../../../backend/web/admin/js/builder/savereply.js", import.meta.url), "utf8");
  assert.ok(sr.includes('const ownerT = () => globalThis.document?.querySelector?.("[data-hm-bs-t],[data-hm-fd-t]");'));
});
