// Menu editor drag and drop, with pointer events so mouse, pen and touch work
// alike. Press the grip of an item and move: the pointer's height picks the
// gap, its sideways travel the level, and a line with a label ("inside About",
// "top level") shows where the item and its sub-items would land. Releasing
// moves them as one undo step; Escape or a cancelled pointer leaves the tree
// alone. The places come from @hm/menulogic (dropTargets), which keeps every
// level valid.
import { blockEnd, dropTargets } from "@hm/menulogic";
import { tx } from "@hm/shelllogic";

const FALLBACK_INDENT = 32;

// indentOf is how far one level moves an item sideways, read from the page: the
// grip's shift between a top-level row and a deeper one (the row's own margin
// or its padding does the indenting, depending on the layout).
function indentOf(rows) {
  const shown = rows.filter((r) => r.li.getClientRects().length);
  const grip = (r) => {
    const g = r.li.querySelector("[data-hm-handle]");
    return g ? g.getBoundingClientRect().left - r.li.getBoundingClientRect().left : 0;
  };
  const top = shown.find((r) => r.depth === 0);
  const deep = shown.find((r) => r.depth > 0);
  const px = top && deep ? (grip(deep) - grip(top)) / deep.depth : 0;
  return px > 0 ? px : FALLBACK_INDENT;
}

// init wires drag on the tree. api: rows() the current rows, place(rows) writes
// rows back, commit(before) records the undo step, maxDepth(), done(message).
export function init(tree, api) {
  const owner = tree.closest("form"); // the menu form: it carries the script texts (data-hm-t)
  const template = document.querySelector('template[data-hm-tpl="dropline"]');
  if (!template) return;
  let drag = null;

  function finish() {
    if (!drag) return;
    const { handle, line, rows, from, end } = drag;
    handle.removeEventListener("pointermove", onMove);
    handle.removeEventListener("pointerup", onUp);
    handle.removeEventListener("pointercancel", onCancel);
    document.removeEventListener("keydown", onKey, true);
    if (handle.hasPointerCapture?.(drag.pointerId)) handle.releasePointerCapture(drag.pointerId);
    for (let k = from; k < end; k++) rows[k].li.removeAttribute("data-hm-dragging");
    line.remove();
    drag = null;
  }

  function onMove(evt) {
    if (!drag || evt.pointerId !== drag.pointerId) return;
    const { rows, from, end, line } = drag;
    const pointerDepth = rows[from].depth + Math.round((evt.clientX - drag.startX) / drag.indent);
    const slots = dropTargets(rows, from, pointerDepth, api.maxDepth());
    drag.slot = null;
    line.hidden = true;
    if (slots.length === 0) return;
    const rest = rows.filter((_, k) => k < from || k >= end).map((r) => r.li);
    // Rows the view hides (collapsed or filtered) have no box: they count as passed
    // when the visible row before them is.
    let gap = 0;
    let passed = false;
    rest.forEach((li, k) => {
      if (li.getClientRects().length) {
        const box = li.getBoundingClientRect();
        passed = evt.clientY > box.top + box.height / 2;
      }
      if (passed) gap = k + 1;
    });
    const slot = slots.reduce((best, s) => (Math.abs(s.index - gap) < Math.abs(best.index - gap) ? s : best), slots[0]);
    drag.slot = slot;
    const box = tree.getBoundingClientRect();
    const shown = (li) => li?.getClientRects().length > 0;
    const before = rest.slice(slot.index).find(shown)?.getBoundingClientRect();
    const after = rest.slice(0, slot.index).reverse().find(shown)?.getBoundingClientRect();
    const y = before ? before.top : after ? after.bottom : box.top;
    const x = box.left + slot.depth * drag.indent;
    line.style.top = `${Math.round(y - (before ? 4 : -4))}px`;
    line.style.left = `${Math.round(x)}px`;
    line.style.width = `${Math.max(0, Math.round(box.right - x))}px`;
    const parent = slot.label.kind === "inside" ? rows[slot.label.index].li.querySelector(".hm-menutree__title")?.textContent : "";
    line.querySelector("[data-hm-droplabel]").textContent = slot.label.kind === "inside" ? tx(owner, "admin.js.menu_inside", "inside {name}", { name: parent }) : tx(owner, "admin.js.menu_top_level", "top level");
    line.hidden = false;
  }

  function onUp(evt) {
    if (!drag || evt.pointerId !== drag.pointerId) return;
    const { rows, from, end, slot } = drag;
    finish();
    if (!slot) return;
    const delta = slot.depth - rows[from].depth;
    if (slot.index === from && delta === 0) return;
    const rest = rows.filter((_, k) => k < from || k >= end);
    const moved = rows.slice(from, end).map((r) => ({ ...r, depth: r.depth + delta }));
    api.place([...rest.slice(0, slot.index), ...moved, ...rest.slice(slot.index)]);
    api.commit(rows);
    api.done(tx(owner, "admin.js.menu_moved", "Item moved. It is not saved yet."));
  }

  function onCancel(evt) {
    if (drag && evt.pointerId === drag.pointerId) finish();
  }

  function onKey(evt) {
    if (evt.key !== "Escape") return;
    evt.preventDefault();
    evt.stopPropagation();
    finish();
  }

  tree.addEventListener("pointerdown", (evt) => {
    const handle = evt.target.closest("[data-hm-handle]");
    if (!handle || drag || (evt.pointerType === "mouse" && evt.button !== 0)) return;
    const rows = api.rows();
    const from = rows.findIndex((r) => r.li === handle.closest("[data-hm-item]"));
    if (from < 0) return;
    evt.preventDefault();
    handle.setPointerCapture(evt.pointerId);
    const end = blockEnd(rows, from);
    const line = template.content.firstElementChild.cloneNode(true);
    line.hidden = true;
    document.body.append(line);
    for (let k = from; k < end; k++) rows[k].li.setAttribute("data-hm-dragging", "");
    drag = { handle, pointerId: evt.pointerId, rows, from, end, line, startX: evt.clientX, indent: indentOf(rows), slot: null };
    handle.addEventListener("pointermove", onMove);
    handle.addEventListener("pointerup", onUp);
    handle.addEventListener("pointercancel", onCancel);
    document.addEventListener("keydown", onKey, true);
  });
}
