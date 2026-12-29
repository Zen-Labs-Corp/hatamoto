// The navigator: the page as an ARIA tree (role=tree > treeitem, aria-level/-expanded/
// -selected/-setsize/-posinset) with one roving tab stop. Rows are a flat list, so the
// pure helpers below (rowsOf, step, moveOp) work on plain data and are node-tested.
// Every change goes through the screen's callbacks as a store command.
import { h } from "@hm/builder/dom";
import { locate, siblings, find } from "@hm/builder/store";
import { BPS, hiddenAt } from "@hm/builder/bp";
import { isCollapsed, rowIdOf, sectionOf } from "@hm/builder/selinfo";
import { refLabel } from "@hm/builder/reuseops";
import { makeKindNames, SEP } from "@hm/builder/kindnames";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const plain = makeKindNames();
// The names screen.js registers once, so a bare label(node) (the Inspector header) reads exactly like the tree and the announcements.
const shared = { kindName: plain, sections: [] };
export function useLabels({ kindName = plain, sections = [] } = {}) {
  Object.assign(shared, { kindName, sections });
}

/** A theme section's type as a plain name: "card_columns" is "Card columns". */
const typeName = (type) => (type ? type.charAt(0).toUpperCase() + type.slice(1).replace(/[_-]+/g, " ").trim() : tx(bsT(), "admin.js.bs_kind_section", "Section"));

/** The row text: the name given to it (navlabel), else the kind's plain name (kindName), plus the first words of its text when it has some ("Heading · Build pages"). A ref reads "Block: <name>" (blocks: [{id,name}]); a component its section's title (sections: [{type,title}]). */
export function label(n, blocks, kindName = shared.kindName, sections = shared.sections) {
  const own = n.p?.navlabel; // the name the person gave it (any kind)
  if (typeof own === "string" && own.trim()) return own.trim();
  if (n.t === "ref") return refLabel(n, blocks);
  const p = n.p ?? {};
  if (n.t === "component") return sections.find((x) => x.type === p.type)?.title || typeName(String(p.type ?? ""));
  if (n.t === "container") return p.layout === "grid" ? tx(bsT(), "admin.js.bs_kind_grid", "Grid") : p.tag === "section" ? tx(bsT(), "admin.js.bs_kind_section", "Section") : tx(bsT(), "admin.js.bs_kind_container", "Container");
  const named = [p.text, p.title, p.label, p.alt, p.caption].find((v) => typeof v === "string" && v.trim());
  const text = named ? named.trim().slice(0, 40) : "";
  // "Heading", not "Heading · Heading"
  const base = text && text.toLowerCase() !== kindName(n.t).toLowerCase() ? `${kindName(n.t)}${SEP}${text}` : kindName(n.t);
  return n.b && Object.keys(n.b).length ? tx(bsT(), "admin.js.bs_nav_bound", "{name} (bound)", { name: base }) : base;
}

/** The row's accessible text: its label (a collapsed section's: sectionName; only a top-level row collapses, `top` false for the rest), then the preset note when it has one. */
export function rowName(node, note = "", blocks, kindName, sections, top = true) {
  const text = top && isCollapsed(node) ? sectionName(node, blocks, kindName, sections) : label(node, blocks, kindName, sections);
  return note ? `${text}, ${note}` : text;
}

/** A collapsed section's row name: the name given to the container, else the component's (its navlabel, else the section title, else its type name). */
export function sectionName(container, blocks, kindName = shared.kindName, sections = shared.sections) {
  const own = container.p?.navlabel;
  if (typeof own === "string" && own.trim()) return own.trim();
  return label(container.c[0], blocks, kindName, sections);
}

/** The non-empty top-level content fields as [{key,label,kind,text}]: text is the value without HTML cut to 40 characters ("N items" for a list; an object's first string). `fields` come from the boot sections (schema order); a settings field (enum, boolean, number, url) has no row. The field keepKey (the selected one) keeps its row when its value is emptied. */
export const fieldRows = (content, fields, keepKey = null) =>
  (fields ?? []).filter((f) => !f.setting).flatMap((f) => {
    const v = content?.[[f.key, ...(f.alias ?? [])].find((k) => content && k in content)]; // the key, else its x-hm-alias (as the Inspector reads it)
    const s = typeof v === "boolean" ? "" : Array.isArray(v) ? (v.length ? `${v.length} items` : "") : v && typeof v === "object" ? (Object.values(v).find((x) => typeof x === "string") ?? "") : v == null ? "" : String(v);
    const text = s.replace(/<[^>]*>/g, "").replace(/\s+/g, " ").trim().slice(0, 40);
    return text || f.key === keepKey ? [{ ...f, text }] : [];
  });

/**
 * The visible rows in order: {id, node, level, pos, size, parentId, kids, expanded, match, section, collapsed, index}.
 * A container(tag=section) wrapping one component is ONE row (id = the container, collapsed = the component); the component's
 * children are the rows below it at level 2 with parentId = the container. section: a top-level row; index: its 1-based place
 * among the top-level rows, whatever the filter hides (null below the top).
 * A non-empty filter keeps the rows whose name (nameOf) has every word, plus their ancestors, all expanded (collapsed is ignored);
 * a collapsed row matches on the container's name or the component's.
 * A section whose component has no blocks gets one level-2 row per field from fieldsOf(component) -> [{key,label,kind,text}]: id "<container>#<key>" (a node id has no "#"), `field` set.
 */
export function rowsOf(doc, collapsed = new Set(), filter = "", nameOf = (n, top) => label(n), fieldsOf = () => []) {
  const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
  const named = (n, name) => words.every((w) => name.toLowerCase().includes(w));
  const hit = (n, top) => words.length > 0 && (named(n, nameOf(n, top)) || (top && isCollapsed(n) && named(n, nameOf(n.c[0], false))));
  const fm = (f) => words.every((w) => `${f.label} ${f.text}`.toLowerCase().includes(w));
  const fieldsFor = (n, top) => (top && isCollapsed(n) && !n.c[0].c?.length ? fieldsOf(n.c[0]).map((f) => ({ ...f, componentId: n.c[0].id })) : []);
  const kidsOf = (n, top) => (top && isCollapsed(n) ? (n.c[0].c ?? []) : (n.c ?? []));
  const keep = new Set();
  const mark = (ns, trail) =>
    ns.forEach((n) => {
      const t = [...trail, n.id];
      if (hit(n, trail.length === 0) || (words.length && fieldsFor(n, trail.length === 0).some(fm))) t.forEach((i) => keep.add(i));
      mark(kidsOf(n, trail.length === 0), t);
    });
  if (words.length) mark(doc.nodes, []);
  const shown = (ns) => (words.length ? ns.filter((n) => keep.has(n.id)) : ns);
  const out = [];
  const walk = (all, level, parentId) => {
    const ns = shown(all);
    ns.forEach((n) => {
      const top = level === 1;
      const sub = top && isCollapsed(n) ? n.c[0] : null;
      const below = sub ? (sub.c ?? []) : (n.c ?? []);
      const fa = fieldsFor(n, top);
      const fl = fa.filter((f) => !words.length || fm(f));
      const kids = shown(below).length + fl.length;
      const open = kids > 0 && (words.length > 0 || !collapsed.has(n.id));
      out.push({ id: n.id, node: n, level, pos: ns.indexOf(n) + 1, size: ns.length, parentId, kids, fields: fa.length, expanded: open, match: hit(n, top), section: top, collapsed: sub, index: top ? doc.nodes.indexOf(n) + 1 : null });
      if (open) (walk(below, level + 1, n.id), fl.forEach((f) => out.push({ id: `${n.id}#${f.key}`, node: n, level: 2, pos: fl.indexOf(f) + 1, size: fl.length, parentId: n.id, kids: 0, expanded: false, match: words.length > 0, section: false, collapsed: null, index: null, field: f })));
    });
  };
  walk(doc.nodes, 1, "");
  return out;
}

/** Every id that has children: the collapsed set after "Collapse all". */
export function collapseAll(doc, fieldsOf = () => []) {
  const out = new Set();
  const walk = (ns, top) =>
    ns.forEach((n) => {
      const below = top && isCollapsed(n) ? (n.c[0].c ?? []) : (n.c ?? []);
      if (below.length || (top && isCollapsed(n) && fieldsOf(n.c[0]).length)) (out.add(n.id), walk(below, false));
    });
  walk(doc.nodes, true);
  return out;
}

/** Whether every parent is collapsed (and there is one): the only time the toolbar button offers "Expand all". */
export function allCollapsed(doc, collapsed, fieldsOf) {
  const ids = collapseAll(doc, fieldsOf);
  return ids.size > 0 && [...ids].every((id) => collapsed.has(id));
}

/** What a row's rename field starts with, and the inner component whose name it shows: a collapsed top-level row shows the container's navlabel, else its component's. */
export function nameSource(node, top = true) {
  const given = (n) => (typeof n?.p?.navlabel === "string" ? n.p.navlabel.trim() : "");
  const inner = top && isCollapsed(node) && !given(node) && given(node.c[0]) ? node.c[0] : null;
  return { value: inner ? given(inner) : given(node), inner: inner?.id ?? null };
}

/** The device's name through the pack (BP_NAME is the English fallback). */
const deviceName = (bp) => (bp === "md" ? tx(bsT(), "admin.js.bs_ck_tablet", "Tablet") : bp === "sm" ? tx(bsT(), "admin.js.bs_ck_phone", "Phone") : tx(bsT(), "admin.js.bs_ck_desktop", "Desktop"));
const pluralBlocks = (n) => txn(bsT(), "admin.js.bs_nav_n_blocks", n, "{n} blocks", "{n} block");

/** A section row's meta line: "N blocks · <background>", or "Hidden on <Devices>" in place of the background ("Hidden" when every device; quiet: the background only, for a row that already carries the Hidden pill; colourOf(token) -> "#hex" | null names the hex a token background stands for). A section without blocks reads "Empty", so every section row has two lines; the background is omitted when none is set. "" for other rows. */
export function metaOf(row, quiet = false, colourOf = () => null) {
  if (!row.section) return "";
  const node = row.node;
  const count = (row.collapsed ? (row.collapsed.c ?? []) : (node.c ?? [])).length || row.fields; // a component without blocks counts its field rows, filtered out or not
  const off = BPS.filter((bp) => hiddenAt(node, bp) || (row.collapsed && hiddenAt(row.collapsed, bp))); // a hidden component hides the section too
  const bg = thumbOf(node, row.collapsed).bg;
  const bgText = typeof bg === "string" && bg.trim() ? (colourOf(bg.trim()) ?? bg.trim()) : "";
  const tail = quiet ? bgText : off.length === BPS.length ? tx(bsT(), "admin.js.bs_nav_hidden", "Hidden") : off.length ? tx(bsT(), "admin.js.bs_nav_hidden_on", "Hidden on {devices}", { devices: off.map(deviceName).join(", ") }) : bgText;
  return [count ? pluralBlocks(count) : tx(bsT(), "admin.js.bs_nav_empty", "Empty"), tail].filter(Boolean).join(" · ");
}

/** What a section row's thumbnail shows: the container's base background (a hex or a token name as written; null when none) and its text alignment. */
export function thumbOf(container, inner = null) {
  const set = (b) => typeof b?.bg === "string" && b.bg.trim();
  const own = [container.s?.base, inner?.s?.base].find(set) ?? {};
  const base = { ...(inner?.s?.base ?? {}), ...(container.s?.base ?? {}) };
  return { bg: set(own) ? own.bg.trim() : null, align: ["left", "center", "right"].includes(base.ta) ? base.ta : "left" };
}

/**
 * What a navigation key does on row `id`: {select}, {expand}, {collapse} or null.
 * action: prev next first last collapse expand.
 */
export function step(rows, id, action) {
  const i = rows.findIndex((r) => r.id === id);
  if (i < 0) return rows[0] ? { select: rows[0].id } : null;
  const r = rows[i];
  switch (action) {
    case "prev":
      return i > 0 ? { select: rows[i - 1].id } : null;
    case "next":
      return i < rows.length - 1 ? { select: rows[i + 1].id } : null;
    case "first":
      return { select: rows[0].id };
    case "last":
      return { select: rows[rows.length - 1].id };
    case "collapse":
      if (r.expanded) return { collapse: id };
      return r.parentId ? { select: r.parentId } : null;
    case "expand":
      if (r.kids && !r.expanded) return { expand: id };
      return r.expanded ? { select: rows[i + 1].id } : null;
    default:
      return null;
  }
}

/** The move op for Alt+arrows on id (moveup movedown outdent indent), or null when there is nowhere to go. */
export function moveOp(doc, id, action, kinds) {
  const at = locate(doc, id);
  if (!at) return null;
  const sib = siblings(doc, at.parentId);
  switch (action) {
    case "moveup":
      return at.index > 0 ? { op: "move", id, parent: at.parentId, index: at.index - 1 } : null;
    case "movedown":
      return at.index < sib.length - 1 ? { op: "move", id, parent: at.parentId, index: at.index + 1 } : null;
    case "outdent": {
      if (!at.parent) return null;
      const up = locate(doc, at.parentId);
      return { op: "move", id, parent: up.parentId, index: up.index + 1 };
    }
    case "indent": {
      const prev = sib[at.index - 1];
      return prev && (kinds ? kinds.find((k) => k.kind === prev.t)?.children === true : prev.t === "container") ? { op: "move", id, parent: prev.id, index: (prev.c ?? []).length } : null;
    }
    default:
      return null;
  }
}

/** The "Hidden" pill cloned from the server-rendered template, with its visually hidden " on <device>" suffix; plain text when the template is missing. */
export function hiddenBadge(tpl, device) {
  const suffix = h("span", { class: "hm-visually-hidden", text: " " + tx(bsT(), "admin.js.bs_nav_on_device", "on {device}", { device: deviceName(device) }) });
  const pill = tpl?.content.firstElementChild?.cloneNode(true);
  if (!pill) return h("span", {}, tx(bsT(), "admin.js.bs_nav_hidden", "Hidden"), suffix);
  pill.append(suffix);
  return pill;
}

/** The Lucide icon (by name) shown on a block row, by kind; a plugin's kind (none of the stock ones) reads as a puzzle piece. */
export const ICON_FOR = { heading: "heading", text: "file-text", button: "link", image: "image", divider: "minus", spacer: "maximize", container: "layout", component: "layers", ref: "component", loop: "list", loopempty: "list", slot: "puzzle", code: "code", columns: "layout", gallery: "image", table: "table", stat: "analytics", buttons: "link", icon: "image", video: "image", accordion: "help", tabs: "list", tabpanel: "layers", menu: "list", breadcrumbs: "list", html: "code", richtext: "file-text", form: "file-text", quote: "quote", list: "list" };
const FIELD_ICON = { richtext: "file-text", image: "image", link: "link", list: "list", object: "layers", code: "code" };
const WORDS = [
  [/eyebrow|kicker|overline/i, "tag"],
  [/button|cta|action/i, "link"],
  [/stat|metric/i, "analytics"],
  [/step|process|timeline/i, "list-ordered"],
  [/faq|question/i, "help"],
  [/table/i, "table"],
  [/card|feature/i, "layout"],
  [/head|title/i, "heading"],
];

/** The Lucide icon (by name) of a content-field row: its key or label says what it is ("eyebrow", "stats", "faqs"), else its kind. */
export const fieldIcon = (f) => WORDS.find(([re]) => re.test(`${f.key} ${f.label}`))?.[1] ?? FIELD_ICON[f.kind] ?? "file-text";

/** How wide a thumbnail line is (percent) for a block kind or a field: a heading is long, buttons short, an eyebrow shortest. */
export const lineWidth = (key) => (/eyebrow|kicker|overline/i.test(key) ? 30 : /button|cta|action/i.test(key) ? 40 : /head|title/i.test(key) ? 70 : 90);

/** A thumbnail's CSS values for a hex background: the colour and a readable foreground (keywords, no literals). Anything else (a token name no resolver knows) leaves the thumbnail at its default. */
export function thumbColours(bg) {
  const m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(bg ?? "");
  if (!m) return null;
  const x = m[1].length === 3 ? [...m[1]].map((c) => c + c).join("") : m[1];
  const [r, g, b] = [0, 2, 4].map((i) => parseInt(x.slice(i, i + 2), 16));
  return { bg, fg: 0.299 * r + 0.587 * g + 0.114 * b < 140 ? "white" : "black" };
}

/**
 * mountNavigator(root, {getDoc, getSelected, onSelect, getDevice, onToggleHide}) -> {draw, reveal, act, focus}
 * getSelection() lists every selected id (the primary one is getSelected()); onSelect(id, {shift, ctrl}) reports the modifiers of a click.
 * kindName(kind) is the plain name of a kind (kindnames.js); getSections() lists the theme sections for component rows.
 * bar holds the panel around the tree: the Filter input, the "PAGE · N SECTIONS" caption, the Collapse button and the page row (getPageName() is its title); announce(text) reports the match count.
 * getBlocks() is the synced block list for a ref row's name. getNote(node) is the preset note appended to a row's text ("preset card, differs"; no nested control).
 * onMenu(id, x, y) opens the actions menu at a page point (right-click on a row); rect(id) is a row's box.
 * getTokenColour(name) -> "#hex" | null: what a token background (muted, accent) stands for, for the thumbnail and the meta line; null (or no resolver) keeps the token's name and the default thumbnail.
 * onAdd(button) opens the layout picker from the empty page's button; onAddAt(index, el) the picker for a new section at that top-level index (the "add section here" gap on a row's edge).
 * Rows: a section is one numbered row (index, thumbnail, name, meta line); a block is a smaller row with a type icon, its opening text and its kind. The eye and more
 * buttons on a row and the gap are mouse affordances only: aria-hidden, no focus, no data-id (keyboard: h, the context menu, the footer's Add). Their icons are cloned
 * from template[data-hm-bs-ico] (UI-05); getSelected() may be a component id from the canvas: its collapsed section's row is the selected one.
 * getSelectedField() -> {componentId,key} | null is the selected content field: its row is the selected one (its section row is only banded) and keeps its row even when its value is empty.
 * onSelectField(componentId, key, {keys}) selects a content-field row (Click/Enter, or an arrow onto it with keys: true); such a row never reaches onSelect, onRename, onToggleHide or a drag, and its menu is its section's.
 * onRename(id, value, innerId) saves a name typed in a row (double-click or F2; value "" removes it); innerId is the component whose old name the row was showing (clear it too, in the same step).
 * getDevice() is the active breakpoint: rows hidden at it carry a badge. The h key on a row calls onToggleHide(id), unless typesText(id) (a heading, text or button row: the letter is typed into its text).
 * draw() repaints on the next frame (keeping focus when it was in the tree; draw(true) moves focus to the selected row);
 * act(action) runs a navigation key and returns whether it was one.
 */
export function mountNavigator(root, { getDoc, getSelected, getSelection = () => [], onSelect, getDevice = () => "base", onRename = () => {}, onMenu = () => {}, onAdd = () => {}, onAddAt = () => {}, onToggleHide = () => {}, typesText = () => false, getNote = () => "", getBlocks = () => [], kindName = plain, getSections = () => [], getSelectedField = () => null, onSelectField = () => {}, getPageName = () => "", getTokenColour = () => null, bar = null, announce = () => {} }) {
  const collapsed = new Set();
  const badgeTpl = root.closest("[data-hm-builder]")?.querySelector("template[data-hm-bs-hidden-badge]"); // the server-rendered pill
  if (!badgeTpl) console.warn("builder navigator: template[data-hm-bs-hidden-badge] not found inside [data-hm-builder]; Hidden rows lose the pill look");
  const icoTpl = root.closest("[data-hm-builder]")?.querySelector("template[data-hm-bs-ico]"); // the server-rendered type icons
  /** A fresh copy of the template's icon `name` (an empty placeholder when the template lacks it). */
  const icon = (name) => icoTpl?.content?.querySelector(`[data-ico="${name}"]`)?.cloneNode(true) ?? h("span", { "data-ico": name });
  let raf = 0;
  let wantFocus = false;
  let force = false; // draw(true): take focus whatever has it now
  let renaming = null; // the row shown as an input; paint never rebuilds a live one
  let field = null;
  let filter = "";
  const nameOf = (n, top = false) => (top && isCollapsed(n) ? sectionName(n, getBlocks(), kindName, getSections()) : label(n, getBlocks(), kindName, getSections()));
  /** A background as a hex: a hex as written, a token through getTokenColour (null when unknown). */
  const hexOf = (bg) => (thumbColours(bg) ? bg : (getTokenColour(bg) ?? null));
  const fieldsOf = (c) => {
    const sf = getSelectedField();
    return fieldRows(c.p?.content, getSections().find((s) => s.type === c.p?.type)?.fields, sf?.componentId === c.id ? sf.key : null);
  };
  const rowsNow = () => rowsOf(getDoc(), collapsed, filter, nameOf, fieldsOf);
  let ff = null; // the focused field row: it keeps the tab stop and the focus through a repaint
  const filterEl = bar?.querySelector("[data-hm-bs-filter]");
  const collapseBtn = bar?.querySelector("[data-hm-bs-collapse]");
  const countEl = bar?.querySelector("[data-hm-bs-count]");
  const pageTitleEl = bar?.querySelector("[data-hm-bs-pagetitle]");

  function paint() {
    raf = 0;
    if (field?.isConnected) return;
    const doc = getDoc();
    const sel = getSelected();
    const selRow = sel ? rowIdOf(doc, sel) : null; // the canvas selects a collapsed section by its component: the row is the container
    const members = new Set(getSelection().map((id) => rowIdOf(doc, id) ?? id));
    const rows = rowsNow();
    const sf = getSelectedField();
    const sfRow = sf && rowIdOf(doc, sf.componentId) ? `${rowIdOf(doc, sf.componentId)}#${sf.key}` : null;
    const fieldSel = sfRow && rows.some((r) => r.id === sfRow) ? sfRow : null; // a selected field row replaces its section as the selected row
    const n = doc.nodes.length;
    // typed uppercase: the design check bans text-transform
    if (countEl) countEl.textContent = txn(bsT(), "admin.js.bs_nav_page_n", n, "PAGE · {n} SECTIONS", "PAGE · {n} SECTION");
    if (pageTitleEl) pageTitleEl.textContent = getPageName();
    if (collapseBtn) {
      const all = allCollapsed(doc, collapsed, fieldsOf);
      collapseBtn.querySelector("span").textContent = all ? tx(bsT(), "admin.js.bs_nav_expand", "Expand") : tx(bsT(), "admin.js.bs_nav_collapse", "Collapse");
      collapseBtn.setAttribute("aria-label", all ? tx(bsT(), "admin.js.bs_nav_expand_all", "Expand all sections") : tx(bsT(), "admin.js.bs_nav_collapse_all", "Collapse all sections")); // the short visible word names no object
    }
    const active = document.activeElement;
    if (force && !root.contains(active)) ff = null; // focus came from elsewhere (a palette add, a canvas pick): the new selection takes the tab stop
    const hadFocus = root.contains(active) || force || (wantFocus && (!active || active === document.body));
    force = false;
    wantFocus = false;
    if (!rows.length && filter) return root.replaceChildren(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_nav_none", "No elements match.") }));
    if (!rows.length) {
      const add = h("button", { type: "button", class: "hm-btn hm-btn--sm", text: tx(bsT(), "admin.js.bs_nav_add", "Add a section") });
      add.addEventListener("click", () => onAdd(add));
      root.replaceChildren(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_nav_empty_page", "Nothing here yet. Use Add section or press / to insert something.") }), add);
      return;
    }
    if (renaming && !rows.some((r) => r.id === renaming)) renaming = field = null;
    const stop = rows.some((r) => r.id === ff) ? ff : fieldSel ? fieldSel : rows.some((r) => r.id === selRow) ? selRow : rows[0].id;
    const device = getDevice();
    const band = sel ? (sectionOf(doc, sel)?.id ?? null) : null; // the section holding the selection (once per draw)
    const last = rows.length - 1;
    const endsSection = (i) => i === last || rows[i + 1].section; // the last row of a section
    let top = "";
    const items = rows.map((r, i) => {
      if (r.section) top = r.id;
      const f = r.field; // a content-field row: presentation only, no hide/rename/drag
      const hidden = !f && (hiddenAt(r.node, device) || (r.collapsed && hiddenAt(r.collapsed, device))); // the container or its component
      const kn = f ? f.label : kindName(r.node.t);
      const name = f ? `${kn}${SEP}${f.text}` : rowName(r.node, getNote(r.node), getBlocks(), kindName, getSections(), r.section);
      const li = h("li", {
        class: ["hm-bs-row", r.section ? "hm-bs-row--section" : "hm-bs-row--block", top === band && "hm-bs-row--band", top === band && r.section && "hm-bs-row--band-first", top === band && endsSection(i) && "hm-bs-row--band-last", hidden && "hm-bs-row--hidden"].filter(Boolean).join(" "),
        role: "treeitem",
        tabindex: r.id === stop ? "0" : "-1",
        "data-id": r.id,
        "aria-level": String(r.level),
        "aria-setsize": String(r.size),
        "aria-posinset": String(r.pos),
        "aria-selected": String(fieldSel ? r.id === fieldSel : r.id === selRow || members.has(r.id)),
        "aria-expanded": r.kids ? String(r.expanded) : false,
        "data-field": f?.key ?? false,
        "data-comp": f?.componentId ?? false,
      });
      li.style.setProperty("--space-bs-level", String(r.level)); // the indent (builder.css) follows the depth, however deep; named --space-* so the design check reads it as a spacing multiplier
      if (r.id === renaming) return li.append((field = renameField(r.node, r.section))), li;
      const kids = [];
      if (r.section && !filter) kids.push(gap(doc.nodes.indexOf(r.node)));
      kids.push(r.kids ? h("span", { class: "hm-bs-row__caret", "data-caret": "", "aria-hidden": "true" }, icon(r.expanded ? "chevron-down" : "chevron-right")) : h("span", { class: "hm-bs-row__caret", "aria-hidden": "true" })); // a row without blocks keeps the slot, so siblings line up
      if (r.section) kids.push(h("span", { class: "hm-bs-row__idx", "aria-hidden": "true", text: String(r.index).padStart(2, "0") }), thumb(r.node, thumbLines(r), r.collapsed));
      else kids.push(h("span", { class: "hm-bs-row__ico", "aria-hidden": "true" }, icon(f ? fieldIcon(f) : (ICON_FOR[r.node.t] ?? "puzzle"))));
      const text = h("span", { class: "hm-bs-row__text" });
      const prefix = `${kn}${SEP}`;
      // "Heading · Build pages": the kind moves to its own muted column
      const typed = !r.section && name.startsWith(prefix);
      // The kind prefix of a typed row stays in the accessible name (rowName's "Heading · text") but not on screen: the kind has its own column.
      text.append(h("span", { class: "hm-bs-row__name" }, ...(typed ? [h("span", { class: "hm-visually-hidden", text: prefix }), name.slice(prefix.length)] : [name])));
      // A block row carries the pill. A section row keeps two lines (name, meta): its meta says "Hidden on <device>", the eye-off icon and the dimming show it too,
      // and the name carries it for a screen reader. Either way it is part of the row's name, so no aria-label can disagree with the visible text.
      if (hidden) text.append(" ", r.section ? h("span", { class: "hm-visually-hidden", text: tx(bsT(), "admin.js.bs_nav_hidden_on_device", "Hidden on {device}", { device: deviceName(device) }) }) : hiddenBadge(badgeTpl, device));
      const meta = r.section ? metaOf(r, false, hexOf) : "";
      if (meta) text.append(" ", h("span", { class: "hm-bs-row__meta", "aria-hidden": "true", text: meta }));
      if (!r.section && name !== kn) text.append(" ", h("span", { class: "hm-bs-row__kind", "aria-hidden": "true", text: kn })); // "Heading" alone is not said twice
      kids.push(text);
      if (!f) kids.push(h("span", { class: "hm-bs-row__acts", "aria-hidden": "true" }, h("span", { class: "hm-bs-row__act", "data-hm-bs-eye": "" }, icon(hidden ? "eye-off" : "eye")), h("span", { class: "hm-bs-row__act", "data-hm-bs-more": "" }, icon("more"))));
      if (i === last && !filter) kids.push(gap(doc.nodes.length));
      li.append(...kids);
      return li;
    });
    root.replaceChildren(h("ul", { class: "hm-bs-tree", role: "tree", "aria-multiselectable": "true", "aria-label": tx(bsT(), "admin.js.bs_nav_tree", "Navigator") }, ...items));
    if (field) field.focus(), field.select();
    else if (hadFocus) focus();
  }

  /** The widths (percent) of a section thumbnail's three lines: from its first blocks, else its first content fields. */
  function thumbLines(r) {
    const comp = r.collapsed ?? r.node;
    const blocks = (comp.c ?? []).map((b) => lineWidth(b.t));
    const keys = blocks.length ? blocks : fieldsOf(comp).map((f) => lineWidth(`${f.key} ${f.label}`));
    return [0, 1, 2].map((i) => keys[i] ?? 90);
  }

  /** The thumbnail of a section row: its background, text alignment and three lines through CSS custom properties (the admin CSP has no inline style attribute). */
  function thumb(node, lines = [90, 90, 90], inner = null) {
    const { bg, align } = thumbOf(node, inner);
    const e = h("span", { class: "hm-bs-row__thumb", "data-align": align, "aria-hidden": "true" });
    for (const w of lines) {
      const line = h("i");
      line.style.setProperty("--w", `${w}%`);
      e.append(line);
    }
    const c = thumbColours(bg && hexOf(bg));
    if (c) (e.style.setProperty("--bs-thumb", c.bg), e.style.setProperty("--bs-thumb-fg", c.fg));
    return e;
  }

  /** The "+ add section here" strip on a row's edge, before the section at `index` (a click opens the picker there). */
  const gap = (index) => h("span", { class: "hm-bs-gap", "aria-hidden": "true", "data-hm-bs-gap": String(index) }, h("span", { class: "hm-bs-gap__btn", title: tx(bsT(), "admin.js.bs_nav_gap", "Add section here") }, icon("plus")));

  /** The input that replaces a row's text: Enter saves, Esc cancels, leaving saves; the keymap ignores keys typed in it. */
  function renameField(node, top) {
    const input = h("input", { class: "hm-bs-rename", type: "text", maxlength: "80", "aria-label": tx(bsT(), "admin.common.name", "Name"), value: nameSource(node, top).value });
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") finish(true, true);
      else if (e.key === "Escape") finish(false, true);
    });
    input.addEventListener("blur", () => finish(true, false));
    return input;
  }

  function finish(save, refocus) {
    if (!renaming) return;
    const id = renaming;
    const value = field.value.trim();
    renaming = field = null;
    force = refocus;
    paint();
    const was = nameSource(find(getDoc(), id) ?? {}, getDoc().nodes.some((n) => n.id === id));
    if (save && value !== was.value) onRename(id, value, was.inner);
  }

  function rename(id) {
    id = id && (rowIdOf(getDoc(), id) ?? id);
    if (!id || !find(getDoc(), id)) return;
    renaming = id;
    field = null;
    paint();
    // An input that never got focus (its pane is hidden) would block every later paint: give it up.
    setTimeout(() => {
      if (field && document.activeElement !== field) cancelRename();
    }, 0);
  }

  function cancelRename() {
    renaming = field = null;
    paint();
  }

  const draw = (focus = false) => {
    if (focus === true) force = true;
    if (!raf) raf = requestAnimationFrame(paint);
  };
  function focus() {
    (root.querySelector('[tabindex="0"]') ?? null)?.focus();
  }

  /** Expands every ancestor of id so its row is visible. */
  function reveal(id) {
    let at = locate(getDoc(), id);
    while (at && at.parent) {
      collapsed.delete(at.parentId);
      at = locate(getDoc(), at.parentId);
    }
  }

  function act(action) {
    const sel = rowIdOf(getDoc(), getSelected()) ?? getSelected();
    const rows = rowsNow();
    if (action === "rename") return rename(sel), true;
    const at = document.activeElement;
    const sf = getSelectedField();
    const from = root.contains(at) && at.dataset?.field != null ? at.dataset.id : (rows.find((r) => r.field && sf && r.field.componentId === sf.componentId && r.field.key === sf.key)?.id ?? sel); // a focused or selected field row is where keys start
    if (!["prev", "next", "first", "last", "collapse", "expand"].includes(action)) return false;
    const r = step(rows, from, action);
    if (!r) return true;
    wantFocus = true;
    if (r.collapse) collapsed.add(r.collapse);
    else if (r.expand) collapsed.delete(r.expand);
    ff = null;
    if (r.select?.includes("#")) {
      // onto a field row: it becomes the selection; DOM focus stays on it (ff keeps the tab stop through the repaint)
      ff = r.select;
      const f = rows.find((x) => x.id === r.select).field;
      onSelectField(f.componentId, f.key, { keys: true });
    }
    else if (r.select && r.select === sel && from !== sel && !sf) paint(), focus(); // back to the section already selected
    else if (r.select) onSelect(r.select);
    else paint();
    return true;
  }

  function toggle(id) {
    if (!collapsed.delete(id)) collapsed.add(id);
    paint();
  }

  let said = 0;
  filterEl?.addEventListener("input", () => {
    filter = filterEl.value;
    paint();
    clearTimeout(said);
    said = setTimeout(() => {
      if (!filter.trim()) return;
      const n = rowsNow().filter((r) => r.match).length;
      announce(txn(bsT(), "admin.js.bs_n_matches", n, "{n} matches", "{n} match"));
    }, 400);
  });
  filterEl?.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && filter) (filterEl.value = filter = ""), paint(), e.stopPropagation();
  });
  collapseBtn?.addEventListener("click", () => {
    if (allCollapsed(getDoc(), collapsed, fieldsOf)) collapsed.clear();
    else collapseAll(getDoc(), fieldsOf).forEach((id) => collapsed.add(id));
    paint();
  });

  root.addEventListener("click", (e) => {
    // The hover controls first: they sit inside a row but are not the row.
    const eye = e.target.closest?.("[data-hm-bs-eye]");
    const more = !eye && e.target.closest?.("[data-hm-bs-more]");
    const gapEl = !eye && !more && e.target.closest?.("[data-hm-bs-gap]");
    if (eye || more || gapEl) {
      e.stopPropagation?.();
      const id = (eye || more) && e.target.closest("[data-id]")?.dataset.id;
      if (eye) return id && onToggleHide(id);
      if (more) {
        const box = more.getBoundingClientRect();
        return id && onMenu(id, box.left, box.bottom);
      }
      return onAddAt(Number(gapEl.dataset?.hmBsGap ?? gapEl.getAttribute("data-hm-bs-gap")), gapEl);
    }
    const row = e.target.closest?.("[data-id]");
    if (!row) return;
    if (row.dataset.field != null) return onSelectField(row.dataset.comp, row.dataset.field);
    wantFocus = true;
    if (e.target.closest("[data-caret]")) return toggle(row.dataset.id);
    // pick: a plain click or tap. Modifier clicks (multi-select) and the second click of a double-click are not a pick, and neither are keys.
    onSelect(row.dataset.id, { shift: e.shiftKey, ctrl: e.ctrlKey || e.metaKey, pick: !(e.shiftKey || e.ctrlKey || e.metaKey || e.altKey) && !(e.detail > 1) });
  });
  root.addEventListener("focusin", (e) => (ff = e.target.dataset?.field != null ? e.target.dataset.id : null));
  root.addEventListener("focusout", (e) => e.relatedTarget && !root.contains(e.relatedTarget) && (ff = null)); // focus left the tree
  root.addEventListener("pointerdown", () => root.setAttribute("data-pointer", ""));
  document.addEventListener("keydown", () => root.removeAttribute("data-pointer"), true); // any key, even one outside the tree (Tab back in, Escape out of a menu): the ring shows again
  root.addEventListener("keydown", (e) => {
    const row = e.target.closest?.("[data-id]");
    if (row?.dataset.field != null && e.target === row) return e.key === "Enter" || e.key === " " ? (e.preventDefault(), e.stopPropagation(), onSelectField(row.dataset.comp, row.dataset.field)) : undefined;
    if (!row || e.target !== row || e.key !== "h" || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || typesText(row.dataset.id)) return; // on a text row the letter is typed into the text
    e.preventDefault();
    onToggleHide(row.dataset.id);
  });
  root.addEventListener("contextmenu", (e) => {
    const row = e.target.closest?.("[data-id]");
    if (!row || e.target.closest("input")) return;
    e.preventDefault();
    onMenu(row.dataset.id.split("#")[0], e.clientX, e.clientY);
  });
  root.addEventListener("dblclick", (e) => {
    const row = e.target.closest?.("[data-id]");
    if (row && row.dataset.field == null && !e.target.closest("[data-caret], input, [data-hm-bs-eye], [data-hm-bs-more], [data-hm-bs-gap]")) rename(row.dataset.id);
  });

  return { draw, reveal, act, focus, rename, rect: (id) => {
      const rowId = rowIdOf(getDoc(), id) ?? id;
      return [...root.querySelectorAll("[data-id]")].find((r) => r.dataset.id === rowId)?.getBoundingClientRect();
    } };
}
