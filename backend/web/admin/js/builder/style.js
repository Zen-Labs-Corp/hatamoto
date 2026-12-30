// The Style tab: controls generated from the server's StyleSpec table (GET
// <admin>/builder/stylespec), never from a client copy of the vocabulary. The pure
// helpers (groupsFor, control, check) are node-tested; the breakpoint helpers live in
// builder/bp (first paint), this module is a lazy chunk. mountStyle builds the DOM. Values are validated with the table (styleCSS) before a commit.
import { styleCSS } from "@hm/canvas/host";
import { h } from "@hm/builder/dom";
import { BP_NAME, BPS, NAMES, atLabel, ownValue, inheritedValue, hiddenAt } from "@hm/builder/bp";
import { showOnWrites } from "@hm/builder/showon";
import { contextLine, stateChoices } from "@hm/builder/inspctx";
import { rowState, groupDot, isLength, buildPalette, linkSets, probe, splitValue, joinValue, stepFor, boundsFor } from "@hm/builder/controls";
import { row, lengthControl, colourControl, stopSlider, tplIcon, shortLabel } from "@hm/builder/controlsui";
import { boxModel } from "@hm/builder/boxmodel";
import { presetOf, presetValueAt, presetStateValueAt } from "@hm/builder/presetsrc";
import { swatchRow } from "@hm/builder/swatches";
import { tx } from "@hm/shelllogic";
import { figmaGroups, groupHasValue, moreHasValue, initialOpen, canScrub, isTextKind, SHORT, WIDTH_PRESETS, widthOf } from "@hm/builder/inspgroups";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

// Labels of the keys added by StyleSpec v2. They live here, in the lazy chunk, so first paint does not carry them;
// the first-paint inspector reads NAMES[key] ?? key and runs after this chunk has loaded.
const NEW_NAMES = {
  ml: tx(bsT(), "admin.js.bs_sn_ml", "Margin left"),
  mr: tx(bsT(), "admin.js.bs_sn_mr", "Margin right"),
  h: tx(bsT(), "admin.js.bs_sn_h", "Height"),
  maxh: tx(bsT(), "admin.js.bs_sn_maxh", "Max height"),
  minw: tx(bsT(), "admin.js.bs_sn_minw", "Min width"),
  aspect: tx(bsT(), "admin.js.bs_sn_aspect", "Aspect ratio"),
  fit: tx(bsT(), "admin.js.bs_sn_fit", "Image fit"),
  objpos: tx(bsT(), "admin.js.bs_sn_objpos", "Image position"),
  overflow: tx(bsT(), "admin.js.bs_sn_overflow", "Overflow"),
  pos: tx(bsT(), "admin.js.bs_sn_pos", "Position"),
  top: tx(bsT(), "admin.js.bs_sn_top", "Offset top"),
  right: tx(bsT(), "admin.js.bs_sn_right", "Offset right"),
  bottom: tx(bsT(), "admin.js.bs_sn_bottom", "Offset bottom"),
  left: tx(bsT(), "admin.js.bs_sn_left", "Offset left"),
  z: tx(bsT(), "admin.js.bs_sn_z", "Stack order"),
  scrollmt: tx(bsT(), "admin.js.bs_sn_scrollmt", "Scroll margin top"),
  ff: tx(bsT(), "admin.js.bs_sn_ff", "Font"),
  fw: tx(bsT(), "admin.js.bs_sn_fw", "Font weight"),
  lh: tx(bsT(), "admin.js.bs_sn_lh", "Line height"),
  ls: tx(bsT(), "admin.js.bs_sn_ls", "Letter spacing"),
  tt: tx(bsT(), "admin.js.bs_sn_tt", "Text case"),
  td: tx(bsT(), "admin.js.bs_sn_td", "Text decoration"),
  fst: tx(bsT(), "admin.js.bs_sn_fst", "Font style"),
  bw: tx(bsT(), "admin.js.bs_sn_bw", "Border width"),
  bwt: tx(bsT(), "admin.js.bs_sn_bwt", "Border width top"),
  bwr: tx(bsT(), "admin.js.bs_sn_bwr", "Border width right"),
  bwb: tx(bsT(), "admin.js.bs_sn_bwb", "Border width bottom"),
  bwl: tx(bsT(), "admin.js.bs_sn_bwl", "Border width left"),
  bs: tx(bsT(), "admin.js.bs_sn_bs", "Border style"),
  bc: tx(bsT(), "admin.js.bs_sn_bc", "Border colour"),
  rtl: tx(bsT(), "admin.js.bs_sn_rtl", "Corner top left"),
  rtr: tx(bsT(), "admin.js.bs_sn_rtr", "Corner top right"),
  rbr: tx(bsT(), "admin.js.bs_sn_rbr", "Corner bottom right"),
  rbl: tx(bsT(), "admin.js.bs_sn_rbl", "Corner bottom left"),
  bgimg: tx(bsT(), "admin.js.bs_sn_bgimg", "Background image"),
  bgpos: tx(bsT(), "admin.js.bs_sn_bgpos", "Background position"),
  bgsize: tx(bsT(), "admin.js.bs_sn_bgsize", "Background size"),
  bgrep: tx(bsT(), "admin.js.bs_sn_bgrep", "Background repeat"),
  bgatt: tx(bsT(), "admin.js.bs_sn_bgatt", "Background attachment"),
  grad: tx(bsT(), "admin.js.bs_sn_grad", "Gradient"),
  tx: tx(bsT(), "admin.js.bs_sn_tx", "Move X"),
  ty: tx(bsT(), "admin.js.bs_sn_ty", "Move Y"),
  sc: tx(bsT(), "admin.js.bs_sn_sc", "Scale"),
  rot: tx(bsT(), "admin.js.bs_sn_rot", "Rotate"),
  skx: tx(bsT(), "admin.js.bs_sn_skx", "Skew X"),
  sky: tx(bsT(), "admin.js.bs_sn_sky", "Skew Y"),
  torigin: tx(bsT(), "admin.js.bs_sn_torigin", "Transform origin"),
  blur: tx(bsT(), "admin.js.bs_sn_blur", "Blur"),
  bright: tx(bsT(), "admin.js.bs_sn_bright", "Brightness"),
  contrast: tx(bsT(), "admin.js.bs_sn_contrast", "Contrast"),
  sat: tx(bsT(), "admin.js.bs_sn_sat", "Saturation"),
  gray: tx(bsT(), "admin.js.bs_sn_gray", "Grayscale"),
  hue: tx(bsT(), "admin.js.bs_sn_hue", "Hue rotate"),
  bblur: tx(bsT(), "admin.js.bs_sn_bblur", "Backdrop blur"),
  blend: tx(bsT(), "admin.js.bs_sn_blend", "Blend mode"),
  trans: tx(bsT(), "admin.js.bs_sn_trans", "Transition"),
  tdur: tx(bsT(), "admin.js.bs_sn_tdur", "Transition duration"),
  tease: tx(bsT(), "admin.js.bs_sn_tease", "Transition easing"),
  tdelay: tx(bsT(), "admin.js.bs_sn_tdelay", "Transition delay"),
  op: tx(bsT(), "admin.js.bs_sn_op", "Opacity"),
  display: tx(bsT(), "admin.js.bs_sn_display", "Display"),
  order: tx(bsT(), "admin.js.bs_sn_order", "Order"),
  rgap: tx(bsT(), "admin.js.bs_sn_rgap", "Row gap"),
  cgap: tx(bsT(), "admin.js.bs_sn_cgap", "Column gap"),
  gtc: tx(bsT(), "admin.js.bs_sn_gtc", "Column tracks"),
  cs: tx(bsT(), "admin.js.bs_sn_cs", "Column start"),
  rs: tx(bsT(), "admin.js.bs_sn_rs", "Row span"),
  js: tx(bsT(), "admin.js.bs_sn_js", "Justify self"),
  ac: tx(bsT(), "admin.js.bs_sn_ac", "Align content"),
  shadow: tx(bsT(), "admin.js.bs_sn_shadow", "Shadow"),
};
Object.assign(NAMES, NEW_NAMES);

// What a refused value should have been, by kind; a hint is shown as the placeholder of free-text keys.
const ERRORS = {
  enum: tx(bsT(), "admin.js.bs_st_err_enum", "Pick one of the listed values."),
  media: tx(bsT(), "admin.js.bs_st_err_media", "Use an image path from the media library, like /media/photo.jpg."),
  grad: tx(bsT(), "admin.js.bs_st_err_grad", "Use linear-180-000-accent or radial-fff-000: an angle, then colours (tokens or hex without #)."),
  gtc: tx(bsT(), "admin.js.bs_st_err_gtc", "Use up to six tracks, like 1fr 2fr."),
  lit: tx(bsT(), "admin.js.bs_st_err_lit", "Use a suggestion or a valid number or length."),
  color: tx(bsT(), "admin.js.bs_st_err_color", "Use a palette colour or a hex value like #1e293b."),
};
/** The hint for a refused value of entry: the count range and the scroll-margin length are named in the message. */
function errorHint(entry) {
  if (entry.kind === "count") return tx(bsT(), "admin.js.bs_st_err_count", "Use a whole number from {min} to {max}.", { min: entry.min ?? 1, max: entry.max ?? 12 });
  if (entry.key === "scrollmt") return tx(bsT(), "admin.js.bs_st_err_scrollmt", "Use a length like 80px or 5rem.");
  return ERRORS[entry.kind] ?? tx(bsT(), "admin.js.bs_st_err_length", "Use a suggestion or a valid length.");
}
const HINTS = { grad: "linear-180-000-accent", bgimg: "/media/photo.jpg", gtc: "1fr 2fr" };
const GROUP_HINTS = { Corners: tx(bsT(), "admin.js.bs_st_hint_border", "A width shows only once a border style is set.") };
// Labels of the options whose value is not readable as it is (the docs name these).
/** "75 ms" per duration, keyed by the value (object keys stay numeric). */
const msNames = (list) => Object.fromEntries(list.map((n) => [n, tx(bsT(), "admin.js.bs_st_ms", "{n} ms", { n })]));
const OPTION_NAMES = {
  shadow: { none: tx(bsT(), "admin.js.bs_st_none", "None"), sm: tx(bsT(), "admin.js.bs_st_small", "Small"), md: tx(bsT(), "admin.js.bs_st_medium", "Medium"), lg: tx(bsT(), "admin.js.bs_st_large", "Large") },
  trans: { none: tx(bsT(), "admin.js.bs_st_none", "None"), colors: tx(bsT(), "admin.js.bs_st_tr_colors", "Colors"), opacity: tx(bsT(), "admin.js.bs_st_tr_opacity", "Opacity"), shadow: tx(bsT(), "admin.js.bs_st_tr_shadow", "Shadow"), transform: tx(bsT(), "admin.js.bs_st_tr_transform", "Transform"), "transform-shadow": tx(bsT(), "admin.js.bs_st_tr_transform_shadow", "Transform and shadow"), all: tx(bsT(), "admin.js.bs_st_tr_all", "All") },
  tdur: msNames([75, 100, 150, 200, 300, 500, 700, 1000]),
  tdelay: msNames([0, 75, 100, 150, 200, 300, 500]),
  tease: { linear: tx(bsT(), "admin.js.bs_st_ease_linear", "Linear"), ease: tx(bsT(), "admin.js.bs_st_ease", "Ease"), "ease-in": tx(bsT(), "admin.js.bs_st_ease_in", "Ease in"), "ease-out": tx(bsT(), "admin.js.bs_st_ease_out", "Ease out"), "ease-in-out": tx(bsT(), "admin.js.bs_st_ease_in_out", "Ease in and out") },
};
// Enum keys edited as a row of toggle buttons (the others stay selects).
const BUTTON_KEYS = new Set(["dir", "ai", "jc", "wrap", "as"]);
// Count keys edited as presets 1..PRESETS plus a bounded number field.
const PRESETS = 4;
// Enum keys edited as a short row of buttons: [value, visible text, accessible name, icon]. An empty value is "Auto": pressing it unsets. A button with an icon shows the glyph and no text.
// The rest of ai (baseline, stretch) and ta (justify) stay reachable in the group's More, through the full row.
const BUTTON_ROWS = {
  shadow: [["none", tx(bsT(), "admin.js.bs_st_none", "None"), tx(bsT(), "admin.js.bs_st_none", "None")], ["sm", tx(bsT(), "admin.js.bs_st_shadow_s", "S"), tx(bsT(), "admin.js.bs_st_small", "Small")], ["md", tx(bsT(), "admin.js.bs_st_shadow_m", "M"), tx(bsT(), "admin.js.bs_st_medium", "Medium")], ["lg", tx(bsT(), "admin.js.bs_st_shadow_l", "L"), tx(bsT(), "admin.js.bs_st_large", "Large")]],
  ta: [["", tx(bsT(), "admin.js.bs_st_auto", "Auto"), tx(bsT(), "admin.js.bs_st_auto", "Auto")], ["left", "", tx(bsT(), "admin.js.bs_st_left", "Left"), "align-left"], ["center", "", tx(bsT(), "admin.js.bs_st_center", "Center"), "align-center"], ["right", "", tx(bsT(), "admin.js.bs_st_right", "Right"), "align-right"]],
  ai: [["start", "", tx(bsT(), "admin.js.bs_st_align_start", "Align start"), "align-left"], ["center", "", tx(bsT(), "admin.js.bs_st_align_center", "Align center"), "align-center"], ["end", "", tx(bsT(), "admin.js.bs_st_align_end", "Align end"), "align-right"]],
};
const ALSO_IN_MORE = new Set(["ai", "ta"]); // keys whose primary row is the icon row above: the full control is in More too
// Parents whose children are laid out by the container controls (span, align self).
const HOSTS = new Set(["container", "columns"]);

const FLEX = ["dir", "ai", "jc", "ac", "wrap", "gap", "rgap", "cgap"];
const GRID = ["cols", "gtc", "rows", "gap", "rgap", "cgap", "ai", "jc", "ac"];
const OFFSETS = ["top", "right", "bottom", "left", "z", "scrollmt"];

/** What choosing a State says: one whole sentence per state (a pack cannot lowercase a name). */
function stateSaid(id) {
  switch (id) {
    case "": return tx(bsT(), "admin.js.bs_st_state_normal", "State: Normal.");
    case "hover": return tx(bsT(), "admin.js.bs_st_state_hover", "State: Hover. Canvas shows hover.");
    case "focus": return tx(bsT(), "admin.js.bs_st_state_focus", "State: Focus. Canvas shows focus.");
    case "active": return tx(bsT(), "admin.js.bs_st_state_pressed", "State: Pressed. Canvas shows pressed.");
    case "parent-hover": return tx(bsT(), "admin.js.bs_st_state_parent_hover", "State: Parent hover. Canvas shows parent hover.");
    default: return tx(bsT(), "admin.js.bs_st_state_other", "State: {state}. Canvas shows {state}.", { state: id });
  }
}

/** The Width button names. */
const widthName = (k) => (k === "full" ? tx(bsT(), "admin.js.bs_st_width_full", "Full") : k === "wide" ? tx(bsT(), "admin.js.bs_st_width_wide", "Wide") : tx(bsT(), "admin.js.bs_st_width_text", "Text"));

/** Whether any breakpoint of node positions it (offsets and stack order only matter then). */
export const positioned = (node) => Object.values(node.s ?? {}).some((s) => s?.pos && s.pos !== "static");

// Group id (the stable key), title, keys (a list, or a function of node and parent), and whether it applies.
const GROUPS = [
  ["Layout", tx(bsT(), "admin.js.bs_sg_layout", "Layout"), (n) => (n.p?.layout === "grid" ? GRID : FLEX), (n) => n.t === "container"],
  ["Parent", tx(bsT(), "admin.js.bs_sg_parent", "In its parent"), (_n, parent) => (parent.t === "columns" || parent.p?.layout === "grid" ? ["span", "cs", "rs", "as", "js", "order"] : ["as", "order"]), (_n, parent) => !!parent && HOSTS.has(parent.t)],
  ["Spacing", tx(bsT(), "admin.js.bs_sg_spacing", "Spacing"), ["pt", "pb", "pl", "pr", "mt", "mb", "ml", "mr"], () => true],
  ["Size", tx(bsT(), "admin.js.bs_sg_size", "Size"), ["w", "minw", "maxw", "h", "minh", "maxh", "aspect", "fit", "objpos", "overflow"], () => true],
  ["Position", tx(bsT(), "admin.js.bs_sg_position", "Position"), (n) => ["pos", ...(positioned(n) ? OFFSETS : [])], () => true],
  ["Typography", tx(bsT(), "admin.js.bs_sg_typography", "Typography"), ["ff", "fs", "fw", "lh", "ls", "ta", "tt", "td", "fst", "color"], () => true],
  ["Background", tx(bsT(), "admin.js.bs_sg_background", "Background"), ["bg", "bgimg", "grad", "bgsize", "bgpos", "bgrep", "bgatt"], () => true],
  ["Border", tx(bsT(), "admin.js.bs_sg_border", "Border"), ["radius", "rtl", "rtr", "rbr", "rbl", "bw", "bwt", "bwr", "bwb", "bwl", "bs", "bc"], () => true],
  ["Effects", tx(bsT(), "admin.js.bs_sg_effects", "Effects"), ["shadow", "op", "tx", "ty", "sc"], () => true],
  ["Transform", tx(bsT(), "admin.js.bs_sg_transform", "Transform"), ["rot", "skx", "sky", "torigin"], () => true],
  ["Filter", tx(bsT(), "admin.js.bs_sg_filter", "Filter"), ["blur", "bright", "contrast", "sat", "gray", "hue", "blend", "bblur"], () => true],
  ["Transition", tx(bsT(), "admin.js.bs_sg_transition", "Transition"), ["trans", "tdur", "tease", "tdelay"], () => true], // states:false in the table, so only the Normal view lists them
  ["Visibility", tx(bsT(), "admin.js.bs_sg_visibility", "Visibility"), ["display"], () => true],
];

/** [{id, name, entries}] of the table entries that apply to node (inside parent, or null at the top), in display order.
 * In a state (hover, focus, active, parent-hover) only the entries the table flags `states` are listed. `skip` is a set of keys left out. */
export function groupsFor(table, node, parent = null, state = "", skip = new Set()) {
  const by = new Map(table.filter((e) => (!state || e.states) && !skip.has(e.key)).map((e) => [e.key, e]));
  return GROUPS.filter(([, , , when]) => when(node, parent))
    .map(([id, name, keys]) => ({ id, name, entries: (typeof keys === "function" ? keys(node, parent) : keys).map((k) => by.get(k)).filter(Boolean) }))
    .filter((g) => g.entries.length);
}

/**
 * How an entry is edited: number + unit + slider (lengths), toggle buttons (small enums, count presets with a number
 * field), a select of fixed values, or free text with token suggestions.
 */
export function control(entry) {
  const names = entry.enum ? Object.keys(entry.enum) : [];
  if (names.length && names.every((v) => v !== "" && !Number.isNaN(Number(v)))) names.sort((a, b) => a - b); // object keys put whole numbers first: opacity would list 0, 1, 0.05…
  if (entry.kind === "enum" && BUTTON_KEYS.has(entry.key)) return { kind: "buttons", options: names.map((v) => [v, v]) };
  if (entry.kind === "enum") return { kind: "select", options: names.map((v) => [v, OPTION_NAMES[entry.key]?.[v] ?? v]) };
  if (entry.kind === "count" || entry.kind === "cols") {
    const min = entry.min ?? 1;
    const max = entry.max ?? 12;
    const presets = [];
    if (min >= 1) for (let i = min; i <= Math.min(max, min + PRESETS - 1); i++) presets.push([String(i), String(i)]); // z and order: the number field only
    return { kind: "buttons", options: presets, min, max, number: true };
  }
  if (isLength(entry)) return { kind: "length" };
  if (entry.kind === "color") return { kind: "colour" };
  return { kind: "text", suggestions: Object.keys(entry.tokens ?? {}) };
}

/** Whether the table allows value for entry. */
export const check = (entry, value) => styleCSS(entry, value) !== null;

export { stateChoices as stateOptions };

/** The nearest value inherited at a style-map key (a breakpoint, or a breakpoint plus a state): wider breakpoints of the same state first, then Normal at this width and wider. */
export function inheritedAt(node, at, key) {
  const [b, st] = at.split(":");
  if (!st) return inheritedValue(node, b, key);
  const i = BPS.indexOf(b);
  for (const k of [...BPS.slice(0, i).reverse().map((x) => `${x}:${st}`), ...BPS.slice(0, i + 1).reverse()]) {
    const value = ownValue(node, k, key);
    if (value !== null) return { value, bp: k };
  }
  return null;
}

// Which groups the user opened or closed, per element (`id:group`), kept for the page session (not stored): a group otherwise starts open per the kind's defaults or when it has a value set here. A new selection starts from the defaults again.
const openGroups = new Map();

let uid = 0;
let refocus = false; // a State choice remounts the panel: the new State select takes focus back

/**
 * mountStyle({node, parent, table, bp, onDevice(bp) (switches the editing device; adds a sizes menu to each row), user, display, presets, palette, commit, commitMany, announce}); display is the kind's natural display (boot kinds table) -> element. presets is the boot presets: a row whose value only the node's class gives says "From class .<name>"; a value that differs from the class's says "Custom value".
 * commitMany([{key, value, bp?}], bp) -> bool is the same as one undo step (Show on writes several widths at once). commit(key, value|null, bp?) -> bool is
 * the screen's setStyle command (bp defaults to the one being edited); a refused value is
 * flagged and never committed. Controls update in place after a commit: nothing redraws.
 */
export function mountStyle({ node, parent = null, table, bp: device, state = "", onState = () => {}, onDevice = null, display, presets = [], palette: bootPalette = null, only = "", user = "", size = () => null, onEditSiteColours = null, commit: commitStyle, commitMany, announce = () => {} }) {
  if (!table) return h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_st_loading", "Loading style options…") });
  const notSet = tx(bsT(), "admin.js.bs_st_not_set", "Not set"); // read once per mount: field() runs per entry
  const bp = state ? `${device}:${state}` : device; // the style-map key every control reads and writes
  const sizesMenu = onDevice ? import("@hm/builder/propmenu") : null; // the per-row sizes menu is a lazy chunk, loaded once per mount
  const lab = (k) => (state && !k.includes(":") ? tx(bsT(), "admin.js.bs_st_normal_at", "Normal, {at}", { at: atLabel(k) }) : atLabel(k));
  const pick = (id) => {
    refocus = true;
    announce(stateSaid(id));
    onState(id);
  };
  const root = h("div", { class: "hm-bs-style" }, ...(only ? [] : [contextLine({ device, state, choices: stateChoices(parent), onState: pick })]));
  const preset = presetOf(node, presets);
  const palette = buildPalette(bootPalette, table); // site colours, spacing and font sizes: token labels and swatches
  const cur = { ...node, s: Object.fromEntries(Object.entries(node.s ?? {}).map(([b, m]) => [b, { ...m }])) }; // follows the commits made here
  const remember = (key, value, at) => {
    const m = (cur.s[at] ??= {});
    if (value === null) delete m[key];
    else m[key] = value;
  };
  /** After a hide or display write the two Visibility controls must agree: the Show on switches repaint in place, the "Show as" field is rebuilt (unless it made the write). */
  function syncVisibility(keys, from) {
    if (!keys.some((k) => k === "hide" || k === "display")) return;
    visibility.paint?.();
    if (from !== "display" && visibility.show) {
      const next = field(visibility.show.entry);
      visibility.show.box.replaceWith(next);
      visibility.show.box = next;
    }
  }
  /** "Change Font size (Tablet)": the history label of a write at a width and state; several keys read "Change style". */
  const styleLabel = (keys, at) => {
    if (keys.length !== 1) return tx(bsT(), "admin.js.bs_hl_change_style", "Change style");
    const prop = NAMES[keys[0]] ?? keys[0];
    return at === "base" ? tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop }) : tx(bsT(), "admin.js.bs_hl_change_at", "Change {prop} ({device})", { prop, device: atLabel(at) });
  };
  /** The screen's commit, remembering the value so the Position group can show its offsets once a pos is set. */
  function commit(key, value, at = bp, opts) {
    if (!commitStyle(key, value, at, { label: styleLabel([key], at), ...opts })) return false;
    remember(key, value, at);
    if (key === "pos") showOffsets();
    syncVisibility([key], key);
    paintGroups();
    const twins = repaints.get(key); // a key with two rows (the icon row and its full row in More): the other one follows
    if (twins?.length > 1) twins.forEach((f) => f());
    return true;
  }
  /** Several writes as one commit (one undo step); a write may carry its own bp, and a null that has nothing to clear is dropped. */
  function commitBatch(writes, at, opts) {
    const todo = writes.filter(({ key, value, bp: b = at }) => !(value === null && cur.s[b]?.[key] === undefined));
    if (!todo.length) return true;
    const labelled = { label: styleLabel([...new Set(todo.map((w) => w.key))], new Set(todo.map((w) => w.bp ?? at)).size === 1 ? (todo[0].bp ?? at) : "base"), ...opts };
    if (!(commitMany ? commitMany(todo, at, labelled) : todo.every(({ key, value, bp: b = at }) => commitStyle(key, value, b, labelled)))) return false;
    for (const { key, value, bp: b = at } of todo) remember(key, value, b);
    syncVisibility(todo.map((w) => w.key), "hide");
    paintGroups();
    for (const { key } of todo) repaints.get(key)?.forEach((f) => f());
    return true;
  }
  /** The group headers' "set here" dot: any key of the group has a value at the style-map key being edited. */
  function paintGroups() {
    for (const { entries, dot, vh } of groups) dot.hidden = vh.hidden = !groupDot(entries, (k) => ownValue(cur, bp, k));
    for (const b of boxModels) b.paint();
    for (const paint of [...widthRows, ...typePresets]) paint();
  }
  const visibility = { paint: null, show: null }; // the Show on paint function and the Show as field
  const groups = []; // [{entries, dot}] of the group headers
  const boxModels = []; // the Spacing group's box model
  const typePresets = []; // the Text style select's paint: it follows fs and fw
  const widthRows = []; // the paint functions of the Width buttons: they follow every maxw write
  const repaints = new Map(); // key -> repaint of its field from the node's value, for a batch that wrote the key behind the field's back
  const applies = new Map(); // key -> the apply function of its field, for a control that writes another control's key
  let position = null; // the Position block: its pos field stays, the offsets after it follow pos
  if (only === "visibility") {
    // the Advanced tab's Visibility group: Show on and "Show as", with the sync between them (the Design tab leaves both out)
    const entry = table.find((e) => e.key === "display");
    if (entry && table.some((e) => e.key === "hide")) {
      const show = showOnRow();
      visibility.show = { entry, box: field(entry) };
      root.append(h("div", { class: "hm-bs-grp" }, h("h4", { class: "hm-bs-grp__hd", text: tx(bsT(), "admin.js.bs_sg_visibility", "Visibility") }), h("div", { class: "hm-bs-grp__b" }, show, visibility.show.box)));
    }
    return root;
  }
  for (const g of figmaGroups(groupsFor(table, cur, parent, state, new Set(["display"])), cur)) {
    const dot = h("span", { class: "hm-bs-dot", "data-dot": "set", hidden: true, "aria-hidden": "true" });
    const vh = h("span", { class: "hm-visually-hidden", hidden: true, text: tx(bsT(), "admin.js.bs_st_value_set_here", "A value is set here") });
    const gid = `hm-bs-g${++uid}`;
    const memo = `${cur.id}:${g.id}`;
    const open = openGroups.get(memo) ?? initialOpen(g.id, groupHasValue(g.entries, (k) => ownValue(cur, bp, k)), cur);
    const head = h("button", { type: "button", class: "hm-bs-grp__t", id: `${gid}-t`, "aria-expanded": String(open), "aria-controls": `${gid}-r` }, h("span", { text: g.name }), dot, vh);
    const body = h("div", { class: "hm-bs-grp__b", id: `${gid}-r`, hidden: !open }); // collapsed, not removed: the controls keep painting, so a closed header's dot stays right
    head.addEventListener("click", () => {
      const now = head.getAttribute("aria-expanded") !== "true";
      head.setAttribute("aria-expanded", String(now));
      body.hidden = !now;
      openGroups.set(memo, now);
    });
    root.append(h("div", { class: "hm-bs-grp" }, h("div", { class: "hm-bs-grp__h" }, h("h4", { class: "hm-bs-grp__hd" }, head)), body)); // plain blocks: six named regions would crowd the landmark list
    groups.push({ entries: g.entries, dot, vh });
    const boxed = g.id === "Spacing" && !isTextKind(cur); // the box model shows every side: nothing goes behind More
    body.append(...primaryRows(g, boxed));
    const more = boxed ? [] : g.more;
    const again = boxed ? [] : g.primary.filter((e) => ALSO_IN_MORE.has(e.key));
    if (more.length || again.length) body.append(moreBlock(g, more, gid, again));
    else if (GROUP_HINTS[g.id]) body.append(h("p", { class: "hm-muted", text: GROUP_HINTS[g.id] }));
  }
  paintGroups();
  if (refocus) {
    refocus = false;
    queueMicrotask(() => (root.querySelector("select[data-hm-bs-ctx-state]") ?? root.ownerDocument.querySelector(".hm-bs-ctxhost select[data-hm-bs-ctx-state]"))?.focus()); // after the caller has attached the panel (the inspector moves the context line, State select included, out of this body)
  }
  return root;

  /** The rows of a group that show without opening More: the Layout rows of a section, the box model of Spacing, else the group's own rows (two-up where the keys pair). */
  function primaryRows(g, boxed) {
    if (boxed) return spacingRows(g.entries);
    const by = new Map(g.primary.map((e) => [e.key, e]));
    const one = (k, title, opts) => (by.has(k) ? [field(by.get(k), title, opts)] : []);
    const pair = (...keys) => {
      const fields = keys.flatMap((k) => one(k, undefined, { inline: true }));
      return fields.length ? [h("div", { class: "hm-bs-r2" }, ...fields)] : [];
    };
    switch (g.id) {
      case "Layout": {
        const maxw = one("maxw", undefined, { inline: true }); // before the buttons: they write through its apply
        return [...(maxw.length ? [widthRow(by.get("maxw")), labelled(NAMES.maxw, maxw[0])] : []), ...one("ai", tx(bsT(), "admin.js.bs_st_align", "Align"), { buttons: BUTTON_ROWS.ai }), ...pair("gap", "minh")];
      }
      case "Corners":
        return pair("radius", "bw");
      case "Effects":
        return one("shadow", undefined, { buttons: BUTTON_ROWS.shadow });
      case "Typography":
        return [...typeRow(by), ...pair("fs", "fw"), ...pair("lh", "ls"), ...one("ta", tx(bsT(), "admin.js.bs_st_align", "Align"), { buttons: BUTTON_ROWS.ta }), ...one("color")];
      case "Spacing":
        return [...pair("mt", "mb"), ...gapHint(by)];
      default:
        return g.primary.map((e) => field(e));
    }
  }

  /** The label column of the other rows beside an inline field, which has no row chrome of its own; its short label ("W") names the field, so this one is for the eye only. */
  function labelled(text, box) {
    return h("div", { class: "hm-field hm-bs-field hm-bs-lrow" }, h("span", { class: "hm-field__label hm-bs-lbl", "aria-hidden": "true", text }), box);
  }

  /** "Space between blocks comes from the section's Gap (16px)." under a text block's margins: the parent's gap at this width, when there is a section. */
  function gapHint(by) {
    if (!by.size || !parent) return [];
    const v = ownValue(parent, device, "gap") ?? inheritedAt(parent, device, "gap")?.value ?? null;
    const t = /^space-\d+$/.test(v ?? "") ? palette.space?.[v.slice(6)] : v;
    const m = /^(\d+(?:\.\d+)?)(px|rem|em)$/.exec(t ?? "");
    const shown = m ? `${Math.round(Number(m[1]) * (m[2] === "px" ? 1 : 16))}px` : null;
    return [h("p", { class: "hm-bs-hintline", text: shown ? tx(bsT(), "admin.js.bs_st_gap_hint_px", "Space between blocks comes from the section's Gap ({gap}).", { gap: shown }) : tx(bsT(), "admin.js.bs_st_gap_hint", "Space between blocks comes from the section's Gap.") })];
  }

  /** The Text style select: one option per site font size (palette.fs), writing fs and fw together (one undo step). Bigger sizes are bold, smaller regular; "Custom" when the two do not match one. */
  function typeRow(by) {
    if (!by.has("fs") || !by.has("fw")) return [];
    const px = (v) => {
      const m = /^(\d+(?:\.\d+)?)(px|rem|em)$/.exec(v ?? "");
      return m ? Number(m[1]) * (m[2] === "px" ? 1 : 16) : 0;
    };
    const steps = Object.entries(palette.fs ?? {}).sort((x, y) => px(y[1]) - px(x[1])).filter(([t]) => Object.hasOwn(by.get("fs").tokens ?? {}, t));
    if (!steps.length) return [];
    const weight = (v) => (px(v) >= 24 ? "bold" : "normal");
    const id = `hm-bs-s${++uid}`;
    const sel = h("select", { id, class: "hm-field__control hm-bs-ctl" }, h("option", { value: "", text: tx(bsT(), "admin.js.bs_st_custom", "Custom") }), ...steps.map(([t, v]) => h("option", { value: t, text: `${t} (${v})` })));
    const paint = () => {
      const fs = ownValue(cur, bp, "fs");
      sel.value = steps.some(([t, v]) => t === fs && ownValue(cur, bp, "fw") === weight(v)) ? fs : "";
    };
    sel.addEventListener("change", () => {
      const step = steps.find(([t]) => t === sel.value);
      if (!step) return paint();
      if (!commitBatch([{ key: "fs", value: step[0] }, { key: "fw", value: weight(step[1]) }], bp, { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: tx(bsT(), "admin.js.bs_st_text_style", "Text style") }) })) paint();
    });
    typePresets.push(paint);
    paint();
    return [h("div", { class: "hm-field hm-bs-field" }, h("div", { class: "hm-bs-head" }, h("label", { class: "hm-field__label hm-bs-lbl", for: id, text: tx(bsT(), "admin.js.bs_st_text_style", "Text style") })), sel)];
  }

  /** The legacy full rows of the keys behind a group's More toggle, shown or hidden by the toggle (closed, not removed: the controls keep painting). */
  function moreBlock(g, entries, gid, again = []) {
    const keep = new Set([...entries, ...again]); // `again`: primary keys shown here in full too; a value of theirs the icon row cannot show opens it too
    const key = `${cur.id}:${g.id}:more`;
    // A value only More can show (or that the icon row has no button for) opens it, whatever was closed by hand before.
    const hidden = moreHasValue({ more: entries }, (k) => ownValue(cur, bp, k)) || again.some((e) => { const v = ownValue(cur, bp, e.key); return v !== null && !BUTTON_ROWS[e.key].some(([b]) => b === v); });
    const open = hidden || (openGroups.get(key) ?? false);
    const toggle = h("button", { type: "button", class: "hm-bs-morebtn", "aria-expanded": String(open), "aria-controls": `${gid}-m`, text: g.moreLabel });
    const box = h("div", { class: "hm-bs-grp__more", id: `${gid}-m`, hidden: !open }, ...(GROUP_HINTS[g.id] ? [h("p", { class: "hm-muted", text: GROUP_HINTS[g.id] })] : [])); // the hint sits with the rows it is about (border style and sides)
    toggle.addEventListener("click", () => {
      const now = toggle.getAttribute("aria-expanded") !== "true";
      toggle.setAttribute("aria-expanded", String(now));
      box.hidden = !now;
      openGroups.set(key, now);
    });
    const subs = g.sub.map((sub) => ({ id: sub.id, name: sub.name, entries: sub.entries.filter((e) => keep.has(e)) })).filter((sub) => sub.entries.length);
    for (const sub of subs) {
      const boxes = sub.entries.map((e) => field(e));
      const block = h("div", { class: "hm-bs-grp__sub" }, ...(subs.length > 1 && sub.id !== g.id ? [h("h4", { class: "hm-bs-subhead", text: sub.name })] : []), ...boxes);
      box.append(block);
      if (sub.id === "Position") position = { fs: block, boxes };
    }
    return h("div", { class: "hm-bs-more__w" }, toggle, box);
  }

  /** The Spacing group as the box model (margin and padding rings) plus a field for any side that is not part of a ring. */
  function spacingRows(entries) {
    const box = linkSets(entries.map((e) => e.key)).length ? spacingBox(entries) : null;
    return [...(box ? [box.el] : []), ...entries.filter((e) => !box?.keys.includes(e.key)).map((e) => field(e))];
  }

  /** Full | Wide | Text: three buttons writing the existing maxw key (Full = full, Wide = container, Text = 45rem); pressing the active one unsets it. */
  function widthRow(entry) {
    const id = `hm-bs-s${++uid}`;
    const buttons = Object.keys(WIDTH_PRESETS).map((k) => h("button", { type: "button", class: "hm-bs-opt", "data-v": k, "aria-pressed": "false", text: widthName(k) }));
    const el = h("div", { class: "hm-field hm-bs-field hm-bs-width" }, h("span", { class: "hm-field__label hm-bs-lbl", id: `${id}-l`, text: NAMES.w }), h("div", { class: "hm-bs-opts", role: "group", "aria-labelledby": `${id}-l` }, ...buttons));
    const paint = () => {
      const now = widthOf(stateFor(entry.key).value);
      for (const b of buttons) b.setAttribute("aria-pressed", String(b.dataset.v === now));
    };
    for (const b of buttons) {
      b.addEventListener("click", () => {
        const v = WIDTH_PRESETS[b.dataset.v];
        applies.get(entry.key)?.(ownValue(cur, bp, entry.key) === v ? null : v); // through the Max width field: it validates, commits and repaints
      });
    }
    widthRows.push(paint);
    paint();
    return el;
  }

  function showOffsets() {
    if (!position) return;
    const want = groupsFor(table, cur, parent).find((g) => g.id === "Position").entries.slice(1);
    if ((want.length > 0) === (position.boxes.length > 1)) return;
    for (const b of position.boxes.splice(1)) b.remove();
    const added = want.map((e) => field(e));
    position.fs.append(...added);
    position.boxes.push(...added);
    if (added.length) announce(tx(bsT(), "admin.js.bs_st_offsets_added", "Offsets added to Position"));
  }

  /** The where-from state of a key, as the row's dot and source label read it. */
  function stateFor(key, own = ownValue(cur, bp, key)) {
    const inh = inheritedAt(cur, bp, key);
    const presetState = state ? presetStateValueAt(preset, device, state, key) : null;
    const presetVal = presetValueAt(preset, device, "", key);
    return {
      ...rowState({
        own,
        inh: inh && { value: inh.value, from: lab(inh.bp), normal: state !== "" && !inh.bp.includes(":") },
        presetState,
        presetVal,
        presetName: preset?.name,
      }),
      classValue: state ? presetState : presetVal, // what the class gives at the style-map key being edited
    };
  }

  /** The Spacing group as margin and padding rings; every write goes through commit / commitBatch like a row's. */
  function spacingBox(entries) {
    const box = boxModel({
      entries,
      name: (k) => NAMES[k] ?? k,
      palette,
      stateOf: stateFor,
      commit: (key, value, opts) => commit(key, value, bp, opts),
      commitBatch: (writes, opts) => commitBatch(writes, bp, opts),
      valid: check,
      hint: errorHint(entries[0]),
      announce,
      size,
    });
    boxModels.push(box);
    return box;
  }

  /** Show on: one switch per width (on = shown there), independent of each other; the width being edited is ringed. */
  function showOnRow() {
    const id = `hm-bs-s${++uid}`;
    const box = h("div", { class: "hm-field hm-bs-field hm-bs-showon", role: "group", "aria-labelledby": `${id}-l` }, h("span", { class: "hm-field__label", id: `${id}-l`, text: tx(bsT(), "admin.js.bs_st_show_on", "Show on") }));
    const rows = BPS.map((b) => {
      const cb = h("input", { id: `${id}-${b}`, type: "checkbox", class: "hm-field__box", role: "switch", "aria-current": b === device ? "true" : false });
      cb.addEventListener("change", () => {
        const on = cb.checked;
        const writes = showOnWrites(cur, b, on, display);
        if (!commitBatch(writes, device, { label: on ? tx(bsT(), "admin.js.bs_st_hl_show_on", "Show on {device}", { device: BP_NAME[b] }) : tx(bsT(), "admin.js.bs_st_hl_hide_on", "Hide on {device}", { device: BP_NAME[b] }) })) cb.checked = !on;
        else announce(on ? tx(bsT(), "admin.js.bs_st_shown_on", "Shown on {device}", { device: BP_NAME[b] }) : tx(bsT(), "admin.js.bs_st_hidden_on", "Hidden on {device}", { device: BP_NAME[b] }));
        paint();
      });
      box.append(h("label", { class: "hm-field__check hm-switch", for: cb.id }, cb, h("span", { text: BP_NAME[b] })));
      return { b, cb };
    });
    function paint() {
      for (const { b, cb } of rows) cb.checked = !hiddenAt(cur, b);
    }
    paint();
    visibility.paint = paint;
    return box;
  }

  /** Adds the sizes menu (Desktop, Tablet, Phone) to a row's label line once its chunk has loaded; choosing a size switches the editing device. */
  function addSizesMenu(box, entry, name) {
    sizesMenu
      .then((m) => {
        const head = box.querySelector?.(".hm-bs-head");
        const x = head && m.propMenu({ name, device, setAt: (b) => ownValue(cur, state ? `${b}:${state}` : b, entry.key) != null, onDevice });
        if (!x) return;
        const reset = head.querySelector(".hm-bs-reset");
        head.insertBefore(x.button, reset);
        head.insertBefore(x.menu, reset);
      })
      .catch(console.error);
  }

  /** One control for entry. inline (a length, or a select: the Wt field): the 28px scrub field of the primary rows, no row chrome (the dot, reset and source chip are the legacy row's); clearing the text unsets it. */
  function field(entry, title, { inline = false, buttons: asButtons = null } = {}) {
    const id = `hm-bs-s${++uid}`;
    const c = asButtons ? { kind: "buttons", options: asButtons.filter(([v]) => v === "" || Object.hasOwn(entry.enum ?? {}, v)) } : control(entry);
    inline &&= c.kind === "length" || c.kind === "select";
    const name = title ?? NAMES[entry.key] ?? entry.key;
    let own = ownValue(cur, bp, entry.key);
    const unsetSrc = stateFor(entry.key, null); // where the value comes from when nothing is set here (the server's cascade)
    const inh = unsetSrc.source === "inherited" ? unsetSrc : null;
    const grouped = c.kind === "buttons";
    const status = h("span", { class: "hm-visually-hidden hm-bs-status", id: `${id}-s` }); // the source chip says it on screen; this is the full sentence for a screen reader
    const note = h("span", { class: "hm-bs-err", id: `${id}-e`, hidden: true, text: tx(bsT(), "admin.js.bs_st_not_allowed", "That value is not allowed here. {hint}", { hint: errorHint(entry) }) });
    const describe = `${id}-s ${id}-e`;
    const fromPreset = unsetSrc.source === "preset" ? unsetSrc.value : null;
    const unset = inh ? tx(bsT(), "admin.js.bs_st_inherited_value", "Inherited: {value}", { value: inh.value }) : notSet;
    let el; // the select or text input, or the row of a button group
    let fld = null; // the 28px field around an inline select
    let num = null; // the number field of a count group
    let box = null; // the field's row, set once built
    let sync = () => {}; // repaints the control from `own`
    let len = null; // the number + unit + slider control of a length key
    let col = null; // the swatch and popover of a colour key
    let stops = null; // the slider of an enum with ordered stops (opacity)
    let pills = null; // the Fill group's theme colour pills (the background only)

    if (c.kind === "select") {
      el = h("select", { id, class: "hm-field__control hm-bs-ctl", "aria-describedby": describe }, h("option", { value: "", text: inline && fromPreset !== null ? tx(bsT(), "admin.js.bs_st_from_class_value", "From class: {value}", { value: c.options.find(([v]) => v === fromPreset)?.[1] ?? fromPreset }) : unset })); // the inline field has no source chip: the empty option says where the value comes from
      for (const [v, label] of c.options) el.append(h("option", { value: v, text: label }));
      sync = () => {
        if (own !== null && !c.options.some(([v]) => v === own) && !el.querySelector(`option[value="${CSS.escape(own)}"]`)) el.append(h("option", { value: own, text: tx(bsT(), "admin.js.bs_st_custom_value", "{value} (custom)", { value: own }) }));
        el.value = own ?? "";
        stops?.sync(own, inh?.value ?? fromPreset);
      };
      if (entry.key === "op") stops = stopSlider({ name, options: c.options.map(([v]) => v), apply });
      if (inline) {
        // [Wt  500 v]: the short name at the left of the select, inside the one 28px field
        const lb = h("label", { class: "hm-field__label hm-bs-fld__lb", for: id, text: name });
        shortLabel(lb, name, SHORT[entry.key]);
        el.classList.add("hm-bs-fld__n");
        fld = h("div", { class: "hm-bs-fld" }, lb, el);
      }
    } else if (grouped) {
      const buttons = c.options.map(([v, label, aria, ico]) => {
        const b = h("button", { type: "button", class: "hm-bs-opt", "data-v": v, "aria-pressed": "false", "aria-label": aria, text: label });
        if (ico) (b.setAttribute("title", aria), b.append(tplIcon(ico)));
        return b;
      });
      num = c.number ? h("input", { id, class: "hm-field__control hm-bs-ctl hm-bs-num", type: "number", min: String(c.min), max: String(c.max), step: "1", "aria-label": c.options.length ? tx(bsT(), "admin.js.bs_st_other_number", "{name}, other number", { name }) : name, "aria-describedby": describe }) : null;
      sync = () => {
        for (const b of buttons) {
          b.setAttribute("aria-pressed", String((own ?? "") === b.dataset.v));
          b.classList.toggle("hm-bs-opt--inherited", own === null && inh?.value === b.dataset.v);
        }
        if (num) num.value = own !== null && !c.options.some(([v]) => v === own) ? own : "";
      };
      for (const b of buttons) {
        b.addEventListener("click", () => {
          const v = (own ?? "") === b.dataset.v ? null : b.dataset.v || null; // pressing the active one unsets it; Auto (no value) unsets too
          if (commit(entry.key, v)) {
            own = v;
            paint();
          }
        });
      }
      el = h("div", { class: "hm-bs-opts", role: "group", "aria-labelledby": `${id}-l`, "aria-describedby": describe }, ...buttons);
      if (num) el.append(num);
    } else if (c.kind === "length") {
      len = lengthControl({ id, entry, name, palette, describe, apply, inline, short: SHORT[entry.key], scrub: inline && canScrub(entry) ? scrubOf(entry, () => own ?? inh?.value ?? fromPreset, apply, palette) : undefined });
      el = len.el;
      sync = () => {
        len.sync(own, inh ? String(inh.value) : fromPreset !== null ? String(fromPreset) : "");
      };
    } else if (c.kind === "colour") {
      col = colourControl({ id, entry, name, palette, describe, apply, user, onEditSiteColours });
      el = col.el;
      pills = entry.key === "bg" ? swatchRow({ name, palette, current: own, apply: (token) => apply(token) }) : null;
      sync = () => {
        col.sync(own, inh?.value ?? fromPreset);
        pills?.sync(own);
      };
    } else {
      el = h("input", { id, class: "hm-field__control", type: "text", autocomplete: "off", spellcheck: "false", list: `${id}-l`, placeholder: inh ? String(inh.value) : fromPreset !== null ? String(fromPreset) : (HINTS[entry.key] ?? notSet), "aria-describedby": describe });
      sync = () => {
        el.value = own ?? "";
      };
    }
    const input = grouped ? num : len ? len.num : col ? col.hex : el;
    const datalist = c.kind === "text" ? h("datalist", { id: `${id}-l` }, ...c.suggestions.map((s) => h("option", { value: s }))) : null;

    function paint() {
      sync();
      const inherits = own === null && inh;
      el.classList.toggle("hm-bs-inherited", !!inherits);
      view.paint(stateFor(entry.key, own));
      status.textContent = own !== null ? tx(bsT(), "admin.js.bs_st_set_on", "Set on {at}.", { at: atLabel(bp) }) : inh ? tx(bsT(), "admin.js.bs_st_inherited_from", "Inherited from {from}: {value}.", { from: inh.from, value: inh.value }) : fromPreset !== null ? tx(bsT(), "admin.js.bs_st_from_class", "From class {name}: {value}.", { name: preset.label || preset.name, value: fromPreset }) : "";
    }
    /** Validates v (null clears) against the table, flags a refused one, commits and repaints; opts is the commit option (a drag session). */
    function apply(v, opts) {
      const bad = v !== null && !check(entry, v);
      if (bad) input.setAttribute("aria-invalid", "true");
      else input.removeAttribute("aria-invalid");
      note.hidden = !bad;
      if (bad || !commit(entry.key, v, bp, opts)) return false;
      own = v;
      paint();
      return true;
    }
    if (input && !len && !col) input.addEventListener("change", () => apply(input.value.trim() || null));
    const label = inline ? null : grouped ? h("span", { class: "hm-field__label hm-bs-lbl", id: `${id}-l`, text: name }) : h("label", { class: "hm-field__label hm-bs-lbl", for: id, text: name });
    applies.set(entry.key, apply);
    repaints.set(entry.key, [...(repaints.get(entry.key) ?? []), () => {
      own = ownValue(cur, bp, entry.key);
      paint();
    }]);
    const view = inline ? inlineView() : row({
      id,
      name,
      label,
      scrub: len && !inline && canScrub(entry) ? scrubOf(entry, () => own ?? inh?.value ?? fromPreset, apply, palette) : undefined,
      body: [...(pills ? [] : [el]), pills?.el, stops?.el, datalist],
      compact: pills ? [el, col.text] : null, // the Fill row: [swatch  Brand], no label (the group says it), the pills under it
      status,
      note,
      onReset: () => {
        if (commit(entry.key, null)) {
          own = null;
          note.hidden = true;
          input?.removeAttribute("aria-invalid");
          paint();
        }
      },
    });
    box = view.el;
    paint();
    if (onDevice && !inline && !only) addSizesMenu(box, entry, name);
    return box;

    /** The inline field's wrapper: the field, the screen-reader status and the refusal note; paint marks the field's dot for the CSS. */
    function inlineView() {
      return { el: h("div", { class: "hm-bs-fldbox" }, fld ?? el, status, note), paint: (state) => ((fld ?? el).dataset.dot = state.dot) };
    }
  }
}

/**
 * What dragging a length label does: starts from the value shown (set, inherited or from the class) with a token resolved
 * through the palette (space steps, font sizes) or the entry's own token map, and writes in that value's unit (px when none).
 * A value that is not a number (auto, custom) does not scrub. The unit, step and bounds are read when a drag starts.
 */
export function scrubOf(entry, shown, apply, palette = null) {
  const p = probe(entry);
  const fallback = p.units.includes("px") ? "px" : (p.units[0] ?? "");
  const resolve = (value) => {
    const s = splitValue(entry, value);
    if (s.kind !== "token") return s;
    const t = /^space-\d+$/.test(s.token) ? palette?.space?.[s.token.slice(6)] : entry.kind === "fs" ? (palette?.fs?.[s.token] ?? entry.tokens[s.token]) : entry.tokens[s.token];
    return t === undefined ? { kind: "custom" } : splitValue({ ...entry, tokens: {} }, t);
  };
  let at = { n: 0, unit: fallback };
  const get = () => {
    const s = resolve(shown());
    if (s.kind !== "num") return null;
    at = s.num === "" ? { n: 0, unit: fallback } : { n: Number(s.num), unit: s.unit };
    return at.n;
  };
  return { short: SHORT[entry.key], get, apply: (n, opts) => apply(joinValue({ kind: "num", num: String(n), unit: at.unit }), opts), step: () => stepFor(entry, at.unit), bounds: () => boundsFor(entry.key, entry, at.unit) };
}
