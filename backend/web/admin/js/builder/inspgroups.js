// The Style tab's Figma-style groups: the existing style groups (style.js GROUPS) regrouped into Layout, Spacing, Fill,
// Typography, Corners & border and Effects. Pure data and rules, no DOM and no import of style.js, so it is node-tested.
// A lazy chunk. Run: node --test scripts/admin-qa/unit/builder-inspgroups.test.mjs

import { groupDot, isLength } from "@hm/builder/controls";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** The Figma groups in display order (Typography last: a text kind moves it first). `id` is the stable key (logic, memos, PRIMARY), `name` the title, `moreLabel` the More toggle; `from` lists the style group ids each one takes (every old group lands in exactly one). */
const FIGMA = [
  { id: "Layout", name: tx(bsT(), "admin.js.bs_sg_layout", "Layout"), moreLabel: tx(bsT(), "admin.js.bs_fg_more_layout", "More layout options"), from: ["Layout", "Parent", "Size"] },
  { id: "Spacing", name: tx(bsT(), "admin.js.bs_sg_spacing", "Spacing"), moreLabel: tx(bsT(), "admin.js.bs_fg_more_spacing", "More spacing options"), from: ["Spacing"] },
  { id: "Fill", name: tx(bsT(), "admin.js.bs_fg_fill", "Fill"), moreLabel: tx(bsT(), "admin.js.bs_fg_more_fill", "More fill options"), from: ["Background"] },
  { id: "Corners", name: tx(bsT(), "admin.js.bs_fg_corners", "Corners & border"), moreLabel: tx(bsT(), "admin.js.bs_fg_more_corners", "More corners & border options"), from: ["Border"] },
  { id: "Effects", name: tx(bsT(), "admin.js.bs_sg_effects", "Effects"), moreLabel: tx(bsT(), "admin.js.bs_fg_more_effects", "More effects options"), from: ["Effects", "Position", "Transform", "Filter", "Transition", "Visibility"] },
  { id: "Typography", name: tx(bsT(), "admin.js.bs_sg_typography", "Typography"), moreLabel: tx(bsT(), "admin.js.bs_fg_more_typography", "More typography options"), from: ["Typography"] },
];

/** A text kind's order: what a text block needs first (Typography, Spacing, Effects); the groups a section is about follow, closed. */
const TEXT_ORDER = ["Typography", "Spacing", "Effects", "Layout", "Fill", "Corners"];

/** The kinds whose content is text: their Typography group comes first and starts open. */
const TEXT_KINDS = new Set(["heading", "text", "button"]);
export const isTextKind = (node) => TEXT_KINDS.has(node?.t);

/** The keys each group shows by default, in display order; the rest of the group goes behind its "More options" toggle. */
export const PRIMARY = {
  Layout: ["maxw", "ai", "gap", "minh"],
  Spacing: [],
  Fill: ["bg"],
  Typography: ["fs", "fw", "lh", "ls", "ta", "color"],
  Corners: ["radius", "bw"],
  Effects: ["shadow"],
};
/** A text kind shows only the top and bottom margin of Spacing by default (the box model is for sections). */
const TEXT_SPACING = ["mt", "mb"];

/** The width presets (Full | Wide | Text) and the `maxw` value each one writes (existing key, no new token). */
export const WIDTH_PRESETS = { full: "full", wide: "container", text: "45rem" };
/** The preset a `maxw` value is (full, wide, text), or "" when it is none of them. */
export const widthOf = (maxw) => Object.entries(WIDTH_PRESETS).find(([, v]) => v === maxw)?.[0] ?? "";

/** The keys of a group that are shown by default for node: a section's Layout rows, a text block's margins; none for other Layouts (they are all More). */
function primaryKeys(id, node) {
  if (id === "Layout" && node?.t !== "container") return [];
  if (id === "Spacing") return isTextKind(node) ? TEXT_SPACING : [];
  return PRIMARY[id] ?? [];
}

/**
 * Regroups groupsFor's output ([{id, name, entries}]): [{id, name, moreLabel, entries, primary, more, sub}] with every entry exactly once.
 * `entries` is the whole group (for the set-here dot); `sub` is [{id, name, entries}] per style group it took, in order: the UI
 * draws a sub-heading for a sub whose id differs from the group's. `primary` (in PRIMARY order) and `more` (in
 * group order) split `entries`. Empty groups are dropped.
 * For a text kind (node) the order is TEXT_ORDER (Typography, Spacing, Effects, then Layout, Fill, Corners); every other kind keeps the order above, where Typography is last so a
 * section reads Layout, Spacing, Fill, Corners, Effects.
 */
export function figmaGroups(groups, node = null) {
  const by = new Map(groups.map((g) => [g.id, g]));
  const order = isTextKind(node) ? TEXT_ORDER.map((id) => FIGMA.find((f) => f.id === id)) : FIGMA;
  return order.map((f) => {
    const sub = f.from.map((n) => by.get(n)).filter(Boolean).map((g) => ({ id: g.id, name: g.name, entries: g.entries }));
    const entries = sub.flatMap((s) => s.entries);
    const keys = primaryKeys(f.id, node);
    const primary = keys.map((k) => entries.find((e) => e.key === k)).filter(Boolean);
    return { id: f.id, name: f.name, moreLabel: f.moreLabel, entries, primary, more: entries.filter((e) => !primary.includes(e)), sub };
  }).filter((g) => g.entries.length);
}

/** Whether any entry of a group has a value set here (breakpoint + state). own(key) -> value | null. */
export const groupHasValue = (entries, own) => groupDot(entries, own);

/** Whether any entry of a group's More list has a value set here: the disclosure then starts open. */
export const moreHasValue = (g, own) => groupDot(g.more, own);

/** A group starts open when it has a value set here; Layout, Spacing and Corners also start open on a container (a section), Typography and Spacing on a text kind. */
export const initialOpen = (id, hasValue, node) => hasValue || (node?.t === "container" && (id === "Layout" || id === "Spacing" || id === "Corners")) || (isTextKind(node) && (id === "Typography" || id === "Spacing"));

/** Short field labels for the scrub handles; the full name stays the accessible name. */
export const SHORT = { w: tx(bsT(), "admin.js.bs_short_w", "W"), maxw: tx(bsT(), "admin.js.bs_short_w", "W"), h: tx(bsT(), "admin.js.bs_short_h", "H"), minh: tx(bsT(), "admin.js.bs_short_h", "H"), gap: tx(bsT(), "admin.js.bs_short_gap", "Gap"), fs: tx(bsT(), "admin.js.bs_short_sz", "Sz"), fw: tx(bsT(), "admin.js.bs_short_wt", "Wt"), lh: tx(bsT(), "admin.js.bs_short_lh", "LH"), ls: tx(bsT(), "admin.js.bs_short_ls", "LS"), radius: tx(bsT(), "admin.js.bs_short_r", "R"), bw: tx(bsT(), "admin.js.bs_short_b", "B"), mt: "↑", mb: "↓" };

/** Whether the label of entry scrubs: a length or a numeric lit key, except the box model sides (they scrub on their own number). */
const SIDES = new Set(["pt", "pr", "pb", "pl", "mt", "mr", "mb", "ml"]);
export const canScrub = (entry) => isLength(entry) && !SIDES.has(entry.key);
