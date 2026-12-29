// What the canvas chrome shows, as data: the toolbar's contents, the "Add section" boundaries, the size badge text and the
// padding hatch rectangles. Pure (no DOM, no screen import) so the shapes are testable; chrome.js and direct.js draw them.

import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

/**
 * The element toolbar. info (screen's toolbarState): {name, kind, parentId, parentName, canUp, canDown, hidden, canMake, editing}.
 * -> {title: {icon, name}, up: {id, text, aria, title} | null, buttons: [{act, icon, aria, disabled?, hidden?}]}. No buttons while text is edited.
 */
export function toolbarModel(info) {
  const name = info.name || info.kind || "";
  const parent = info.parentName || tx(editorT(), "admin.js.cv_parent", "parent");
  const button = (act, icon, aria, disabled, hidden) => ({ act, icon, aria, ...(disabled ? { disabled: true } : {}), ...(hidden ? { hidden: true } : {}) });
  return {
    title: { icon: info.kind, name },
    up: info.parentId ? { id: info.parentId, text: `↑ ${parent}`, aria: tx(editorT(), "admin.js.cv_parent_aria", "{name} ↑ {parent}, select parent", { name, parent }), title: tx(editorT(), "admin.js.cv_select_parent", "Select parent, {parent}", { parent }) } : null,
    buttons: info.editing
      ? []
      : [
          button("mkcomp", "component", tx(editorT(), "admin.js.cv_make_component", "Make component"), false, !info.canMake),
          button("moveup", "arrow-up", tx(editorT(), "admin.js.cv_move_up", "Move up"), !info.canUp),
          button("movedown", "arrow-down", tx(editorT(), "admin.js.cv_move_down", "Move down"), !info.canDown),
          button("duplicate", "copy", tx(editorT(), "admin.js.cv_duplicate", "Duplicate")),
          button("togglehide", info.hidden ? "eye" : "eye-off", info.hidden ? tx(editorT(), "admin.js.cv_show_device", "Show on this device") : tx(editorT(), "admin.js.cv_hide_device", "Hide on this device")),
          button("remove", "trash", tx(editorT(), "admin.js.cv_delete", "Delete")),
          button("more", "more", tx(editorT(), "admin.js.cv_more_actions", "More element actions")),
        ],
  };
}

/**
 * The boundaries between top-level elements (layout nodes with p === ""), top to bottom: n elements give n + 1.
 * -> [{y, before, after}]: y in document px (the gap's middle, the page's top, the last element's bottom), before the id above and
 * after the id below (null at the ends). An empty page has one boundary.
 */
export function pillPoints(nodes) {
  const tops = nodes.filter((n) => n.p === "").sort((a, b) => a.y - b.y);
  if (!tops.length) return [{ y: 0, before: null, after: null }];
  const out = [{ y: tops[0].y, before: null, after: tops[0].id }];
  for (let i = 1; i < tops.length; i++) out.push({ y: (tops[i - 1].y + tops[i - 1].h + tops[i].y) / 2, before: tops[i - 1].id, after: tops[i].id });
  const last = tops[tops.length - 1];
  out.push({ y: last.y + last.h, before: last.id, after: null });
  return out;
}

/**
 * The doc.nodes index a boundary inserts at: 0 at the top, `total` at the bottom, else the doc index of the element below it.
 * indexOf(id) is the doc's own order (sectionOf(doc, id).index), never the frame's, which skips nodes it does not render.
 * null when the element below is unknown to the doc.
 */
export function boundaryIndex(boundary, indexOf, total) {
  if (boundary.before === null) return 0;
  if (boundary.after === null) return total;
  const i = indexOf(boundary.after);
  return Number.isInteger(i) ? i : null;
}

export const PILL = 24; // CSS px: the pill's hit box, a 20px circle in a 2px ring (pageeditor.css .hm-pe__pill inline-size/height); keep the two in sync

/** A layout node's content box (its box less `pd` [t, r, b, l], missing = 0), document px. */
export function contentBox(n) {
  const [t = 0, r = 0, b = 0, l = 0] = n.pd ?? [];
  return { x: n.x + l, y: n.y + t, w: Math.max(0, n.w - l - r), h: Math.max(0, n.h - t - b) };
}

/**
 * A section's content box narrowed horizontally to its content column: the union of its direct children's rects (nodes with p === id) inside the padding box.
 * A full-bleed section with a centred inner column is the column, not the canvas; with no children (empty section) it stays the padding box. Vertical is the padding box's.
 */
export function columnBox(n, nodes) {
  const c = contentBox(n);
  const kids = nodes.filter((k) => k.p === n.id && k.w > 0);
  if (!kids.length) return c;
  const l = Math.max(c.x, Math.min(...kids.map((k) => k.x)));
  const r = Math.min(c.x + c.w, Math.max(...kids.map((k) => k.x + k.w)));
  return r > l ? { ...c, x: l, w: r - l } : c;
}

/**
 * Where a boundary's strip goes so its pill never covers content. The free band is the span between the content bottom of the section above and the content top of the one
 * below (their paddings and the real gap; at the page top/end only the first/last section's own padding, never the header or footer). -> {place, y, x, w, band}:
 * "gap" the band fits the pill (scaled): centred in it; "side" no band, the owner's content reaches at least as far right as the other section's and the stage has room beyond it: on the boundary, pill beside the content;
 * "tight" neither: on the boundary, the pill takes no pointer. x, w: the owner's content column (columnBox) (owner if it borders the boundary, else above, else below); null on an empty page.
 */
export function stripPlace(b, nodes, { owner = null, scale = 1, stageW = 0, pill = PILL } = {}) {
  const byId = (id) => (id ? nodes.find((n) => n.id === id) : null);
  const above = byId(b.before), below = byId(b.after);
  if (!above && !below) return { place: "gap", y: b.y, x: null, w: null, band: null };
  const ca = above && columnBox(above, nodes), cb = below && columnBox(below, nodes);
  const top = above ? ca.y + ca.h : below.y;
  const bottom = below ? cb.y : above.y + above.h;
  const own = owner && (owner === b.before || owner === b.after) ? (owner === b.before ? ca : cb) : ca ?? cb;
  const base = { x: own.x, w: own.w, band: [top, bottom] };
  if ((bottom - top) * scale >= pill) return { ...base, place: "gap", y: (top + bottom) / 2 };
  // The side pill is drawn at the OWNER's content right edge (pageeditor.css), so it only clears both sections when that edge is the furthest right.
  const right = Math.max(...[ca, cb].filter(Boolean).map((c) => c.x + c.w));
  if (stageW && own.x + own.w >= right && (stageW - right) * scale >= pill + 8) return { ...base, place: "side", y: b.y };
  return { ...base, place: "tight", y: b.y };
}

/** "1280 × 412": the page's CSS px, rounded, whatever the zoom. */
export const sizeText = (box) => `${Math.round(box.w)} × ${Math.round(box.h)}`;

/**
 * The padding bands of a box, relative to its top-left, in document px: [{side, x, y, w, h}] for top, right, bottom, left.
 * Top and bottom span the full width; left and right fill the height between them. pd is [t, r, b, l] (missing = 0).
 */
export function hatchRects(box, pd) {
  const [t, r, b, l] = [0, 1, 2, 3].map((i) => Math.max(0, pd?.[i] || 0));
  const mid = Math.max(0, box.h - t - b);
  return [
    { side: "top", x: 0, y: 0, w: box.w, h: t },
    { side: "right", x: box.w - r, y: t, w: r, h: mid },
    { side: "bottom", x: 0, y: box.h - b, w: box.w, h: b },
    { side: "left", x: 0, y: t, w: l, h: mid },
  ];
}

/**
 * Where the size badge hangs under a selection: its x (px, any unit the box is in), always the box's middle. The selection's name tag hangs from the
 * box's left edge on the same row: when the two would touch (a small element), `below` says the badge drops to a second row.
 */
export const sizeAnchor = (box, tagW = 0, badgeW = 0) => {
  const x = box.x + box.w / 2;
  return { x, align: "center", below: tagW > 0 && x - badgeW / 2 < box.x + tagW + 4 };
};

/** A handle's centre kept so a handle `half` px thick stays inside 0..max: padding 0 puts its centre on the frame's edge, where it would be cut in half. */
export const keepInside = (centre, half, max) => Math.max(half, Math.min(centre, Math.max(half, max - half)));

const clear = (r, o, gap) => r.x + r.w + gap <= o.x || o.x + o.w + gap <= r.x || r.y + r.h + gap <= o.y || o.y + o.h + gap <= r.y;

/**
 * How far a selected section's "Add section" pill moves off its row (px, + is down) so it never touches what else sits there: the padding handles, the W x H badge, the
 * toolbar and the other boundaries' pills. `pill` is its rect where the row puts it (centred, or its right end), `obstacles` the rects of those, all in one space; `bounds` (optional, same space) is the
 * visible area it must stay inside (the stage below its sticky bar), so a pill is never moved out of sight. 0 when the row is clear with `gap` to spare, or when the row itself is wholly outside the bounds (the pill stays at its boundary, out of sight). Otherwise the nearest
 * spot just outside an obstacle that clears every one, the `outward` side (+1 below a bottom edge, -1 above a top edge) favoured by a pill's height; a spot outside the bounds
 * is no spot, which leaves the inward ones. null when no spot is free: the caller keeps the default and yields to the colliding pill.
 */
export function pillShift(pill, obstacles, outward, gap = 4, bounds = null) {
  const inside = (y) => !bounds || (y >= bounds.y && y + pill.h <= bounds.y + bounds.h);
  if (bounds && (pill.y + pill.h <= bounds.y || pill.y >= bounds.y + bounds.h)) return 0; // its own row is wholly off-screen (a section taller than the pane): it stays on its boundary, off-screen too
  const free = (dy) => inside(pill.y + dy) && obstacles.every((o) => clear({ ...pill, y: pill.y + dy }, o, gap));
  if (free(0)) return 0;
  const spots = obstacles.flatMap((o) => [o.y + o.h + gap - pill.y, o.y - gap - pill.h - pill.y]).filter(free);
  const cost = (d) => Math.abs(d) + (Math.sign(d) === outward ? 0 : pill.h); // the nearest spot, the outward side favoured by a pill's height
  return spots.sort((x, y) => cost(x) - cost(y))[0] ?? null;
}

/** Whether two rects touch or overlap. */
export const overlaps = (a, b) => !clear(a, b, 0);
