// The canvas strip: breadcrumbs of the selected element, and the page width and scale readout. A lazy chunk of the canvas host (loaded after the first layout, never preloaded): the
// host keeps geometry and state, this builds the DOM once and repaints it on `update()`.
// The strip is sticky over the scroller and takes no clicks itself; only its buttons do.
import { sizeAnchor, sizeText, toolbarModel } from "@hm/canvas/chromemodel";
import { placeToolbar, withinFrame } from "@hm/canvas/layout";
import { insertionPoints, plusShift } from "@hm/canvas/points";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

const MIN_GAP = 24; // screen px: "+" buttons never sit closer than this (their hit box, pageeditor.css .hm-pe__plus)

function h(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === false || v === null || v === undefined) continue;
    if (k === "text") e.textContent = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  e.append(...kids);
  return e;
}

/**
 * mountStrip(canvas, handlers) -> {update, destroy}
 * canvas: the host (stage, viewport, scale, device, selectedId, nodeChain, setInset); handlers: {nodeLabel(id, k, t), sectionLabel(id), deviceLabel(device), onCrumb(id|null, k)}.
 */
export function mountStrip(canvas, handlers) {
  const crumbs = h("ol", { class: "hm-pe__crumbs" });
  const nav = h("nav", { "aria-label": tx(editorT(), "admin.js.cv_element_path", "Selected element path"), class: "hm-pe__crumbnav" }, crumbs);
  const dims = h("span", { class: "hm-pe__dims", "data-hm-pe-dims": "" });
  // The ruler is as wide as the stage: the device name at its start, the viewport px at its end, ticks every 100 page px.
  const rlabel = h("span", { class: "hm-pe__rlabel" });
  const rwidth = h("span", { class: "hm-pe__rwidth" });
  const ruler = h("div", { class: "hm-pe__ruler", "aria-hidden": "true" }, rlabel, rwidth); // the dims readout already says it in text
  const strip = h("div", { class: "hm-pe__strip", "data-hm-pe-strip": "" }, nav, dims, h("span", { class: "hm-pe__break" }), ruler);
  canvas.stage.parentElement?.insertBefore(strip, canvas.stage);

  let shown = "";
  const nameOf = (c) => (c.k === "s" ? handlers.sectionLabel?.(c.id) : handlers.nodeLabel?.(c.id, c.k, c.t)) || c.t;

  function update() {
    const chain = canvas.selectedId ? canvas.nodeChain(canvas.selectedId) : [];
    const items = [{ id: null, k: "p", name: tx(editorT(), "admin.js.cv_page", "Page") }, ...chain.map((c) => ({ id: c.id, k: c.k, name: nameOf(c) }))];
    const sig = items.map((i) => `${i.id}:${i.name}`).join("|");
    if (sig !== shown) {
      shown = sig;
      crumbs.replaceChildren(
        ...items.map((it, i) => {
          const last = i === items.length - 1;
          const b = h("button", { type: "button", class: "hm-pe__crumb", text: it.name, "aria-current": last ? "true" : false });
          if (!last) b.addEventListener("click", () => handlers.onCrumb?.(it.id, it.k));
          return h("li", { class: "hm-pe__crumbitem" }, b);
        }),
      );
    }
    dims.textContent = tx(editorT(), "admin.js.cv_dims", "{px}px \u00b7 {pct}%", { px: canvas.viewport, pct: Math.round(canvas.scale * 100) });
    ruler.style.flexBasis = `${Math.round(canvas.viewport * canvas.scale)}px`;
    ruler.style.setProperty("--hm-pe-tick", `${Math.max(4, 100 * canvas.scale)}px`);
    rlabel.textContent = handlers.deviceLabel?.(canvas.device) ?? "";
    rwidth.textContent = String(canvas.viewport);
    canvas.setInset(strip.offsetHeight);
  }

  update();
  return {
    update,
    destroy: () => strip.remove(),
  };
}

const TEXT_KINDS = new Set(["heading", "text"]); // edited in place
// The chip's icon by element kind (the Navigator's mapping); anything else reads as a puzzle piece.
const KIND_ICON = { section: "layers", heading: "heading", text: "file-text", button: "link", image: "image", divider: "minus", spacer: "maximize", container: "layout", component: "layers", ref: "component", loop: "list", loopempty: "list", slot: "puzzle", code: "code", columns: "layout", gallery: "image", table: "list", stat: "layers", buttons: "link", icon: "image", video: "image", accordion: "list", tabs: "list", tabpanel: "layers", menu: "list", breadcrumbs: "list", html: "code", richtext: "file-text", form: "file-text" };

/**
 * mountToolbar(canvas, handlers) -> {update, destroy}
 * The floating dark toolbar of the selected element: built once from toolbarModel and repositioned, never rebuilt by the marks redraw.
 * It also carries the W x H size badge, shown only while a padding handle is dragged.
 * canvas: the host (stage, scale, inset, selectionBox, editingId, editable, nodeChain); handlers: {nodeLabel, sectionLabel, toolbarState(id, k), isHidden(id), onAction(name), onCrumb(id, k), onMore(rect), onHandleDown}.
 */
export function mountToolbar(canvas, handlers) {
  const tpl = canvas.stage.closest?.("[data-hm-builder]")?.querySelector("template[data-hm-bs-ico]"); // the server-rendered icons
  const icon = (name) => tpl?.content?.querySelector(`[data-ico="${name}"]`)?.cloneNode(true) ?? h("span", { "data-ico": name });
  const initial = toolbarModel({ kind: "", name: "", parentId: "x" });
  const handle = h("span", { class: "hm-pe__handle", "data-id": "", "aria-hidden": "true", title: tx(editorT(), "admin.js.cv_drag_to_move", "Drag to move"), text: "\u283f" });
  const chipIcon = h("span", { "aria-hidden": "true" });
  const name = h("span", { class: "hm-pe__tname" });
  const up = h("span", { class: "hm-pe__up" });
  // one chip: the element's name, and its parent muted after it; pressing it selects the parent
  const chip = h("button", { type: "button", class: "hm-pe__tchip", "data-act": "parent", tabindex: "-1" }, chipIcon, name, up);
  const sep = h("span", { class: "hm-pe__tsep", "aria-hidden": "true" });
  const acts = initial.buttons.map((m) => h("button", { type: "button", class: "hm-pe__tbtn", "data-act": m.act, tabindex: "-1" }, icon(m.icon)));
  const buttons = [chip, ...acts];
  const actions = h("div", { class: "hm-pe__tactions" }, ...acts);
  const hint = h("span", { class: "hm-pe__thint" });
  const bar = h("div", { class: "hm-pe__toolbar", role: "toolbar", "aria-label": tx(editorT(), "admin.js.cv_element_toolbar", "Element toolbar"), "data-hm-pe-toolbar": "", hidden: true }, handle, chip, sep, actions, hint);
  const size = h("span", { class: "hm-pe__size", "data-hm-pe-size": "", "aria-hidden": "true", hidden: true });
  canvas.stage.append(bar, size);

  const enabled = () => buttons.filter((b) => !b.hidden && !b.hasAttribute("disabled"));
  const stopAt = (to) => buttons.forEach((b) => b.setAttribute("tabindex", b === to ? "0" : "-1"));
  const rove = (to) => {
    stopAt(to);
    to.focus();
  };
  bar.addEventListener("keydown", (e) => {
    const list = enabled();
    const i = list.indexOf(document.activeElement);
    const to = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: list.length - 1 }[e.key];
    if (to === undefined || i < 0) return;
    e.preventDefault();
    rove(list[(to + list.length) % list.length]);
  });
  let upId = null;
  bar.addEventListener("click", (e) => {
    const b = e.target.closest?.("[data-act]");
    if (!b || b.hasAttribute("disabled")) return;
    stopAt(b);
    const act = b.getAttribute("data-act");
    if (act === "parent") {
      if (upId) handlers.onCrumb?.(upId, canvas.nodes?.find((n) => n.id === upId)?.k);
    } else if (act === "more") handlers.onMore?.(b.getBoundingClientRect());
    else handlers.onAction?.(act);
  });

  let shown = "";
  let padSeen = "";
  /** What the toolbar shows for the selection: the screen's toolbarState when it supplies one, else what the host alone knows. */
  function stateOf(sel, nm) {
    const given = handlers.toolbarState?.(sel.id, sel.k);
    if (given) return { kind: sel.t, ...given, name: given.name || nm };
    const chain = canvas.nodeChain(sel.id);
    const parent = chain[chain.length - 2];
    return { name: nm, kind: sel.t, parentId: parent?.id ?? "", parentName: parent ? (parent.k === "s" ? handlers.sectionLabel?.(parent.id) : handlers.nodeLabel?.(parent.id, parent.k, parent.t)) || parent.t : "", canUp: true, canDown: true, hidden: !!handlers.isHidden?.(sel.id) };
  }
  function update() {
    const sel = canvas.selectionBox;
    const on = !!sel && canvas.editable;
    const editing = on && canvas.editingId === sel.id;
    bar.hidden = !on || editing; // never over the text being typed (the formatting bar owns that)
    size.hidden = !on || editing || !canvas.stage.querySelector("[data-hm-pe-pad][data-drag]");
    if (!on || editing) return;
    const nm = (sel.k === "s" ? handlers.sectionLabel?.(sel.id) : handlers.nodeLabel?.(sel.id, sel.k, sel.t)) || sel.t;
    const text = TEXT_KINDS.has(sel.t) ? tx(editorT(), "admin.js.cv_click_to_edit", "Click or Enter to edit text") : "";
    const info = stateOf(sel, nm);
    const model = toolbarModel(info);
    const sig = [sel.id, text, info.name, info.kind, info.parentId, info.parentName, info.canUp, info.canDown, info.hidden, info.canMake].join("|");
    if (sig !== shown) {
      shown = sig;
      name.textContent = model.title.name;
      chipIcon.replaceChildren(icon(KIND_ICON[model.title.icon] ?? "puzzle"));
      hint.textContent = text;
      hint.hidden = !text;
      actions.hidden = false;
      handle.hidden = !handlers.onHandleDown;
      handle.setAttribute("data-id", sel.id);
      upId = model.up?.id ?? null;
      const toParent = !!model.up;
      chip.toggleAttribute("disabled", !toParent);
      up.hidden = !toParent;
      sep.hidden = false;
      if (toParent) {
        up.textContent = model.up.text;
        chip.setAttribute("aria-label", model.up.aria); // the visible text, so the name contains the label
        chip.setAttribute("title", model.up.title);
      } else {
        chip.removeAttribute("aria-label");
        chip.removeAttribute("title");
      }
      for (const m of model.buttons) {
        const b = acts.find((x) => x.getAttribute("data-act") === m.act);
        b.setAttribute("aria-label", m.aria);
        b.setAttribute("title", m.aria); // icon-only: the name shows on hover
        b.hidden = !!m.hidden;
        if (m.disabled) b.setAttribute("disabled", "");
        else b.removeAttribute("disabled");
        if (m.act === "togglehide") b.replaceChildren(icon(m.icon));
      }
      if (document.activeElement && buttons.includes(document.activeElement) && !enabled().includes(document.activeElement) && enabled()[0]) rove(enabled()[0]);
      // the one tab stop must be a button Tab can reach: a disabled or hidden one would skip the toolbar
      const stop = buttons.find((b) => b.getAttribute("tabindex") === "0");
      if (!stop || stop.hidden || stop.hasAttribute("disabled")) stopAt(enabled()[0]);
    }
    const scroller = canvas.stage.parentElement;
    const sc = canvas.scale;
    const inset = canvas.inset ?? 0;
    const top = scroller ? scroller.scrollTop - canvas.stage.offsetTop + inset : 0;
    const left = scroller ? scroller.scrollLeft - canvas.stage.offsetLeft : 0;
    const seen = scroller ? { top, left, right: left + scroller.clientWidth, bottom: top + scroller.clientHeight - inset } : { top: 0, left: 0, right: Infinity, bottom: Infinity };
    const view = withinFrame(seen, canvas.stage.offsetWidth || Infinity);
    // a bar wider than the view (a phone) drops its hint, then the rest scrolls inside it
    bar.style.maxWidth = `${Math.max(0, view.right - view.left)}px`; // the view, not the (scaled) stage
    hint.hidden = !text;
    if (!hint.hidden && actions.scrollWidth > actions.clientWidth) hint.hidden = true; // the buttons are squeezed: the hint goes first
    const box = { x: sel.x * sc, y: sel.y * sc, w: sel.w * sc, h: sel.h * sc };
    const label = sizeText(sel); // CSS px, whatever the zoom
    if (size.textContent !== label) size.textContent = label;
    const tag = canvas.stage.querySelector(".hm-pe__tag--sel");
    const at = sizeAnchor(box, tag?.offsetWidth ?? 0, size.offsetWidth);
    size.style.left = `${at.x}px`;
    size.style.top = `calc(${box.y + box.h + (at.below ? tag.offsetHeight + 2 : 0)}px + var(--space-1))`; // under the name tag when they would overlap
    // the top padding handle (canvas/direct.js) hangs inward from the section's padding edge: the inside toolbar keeps off it
    const ph = canvas.stage.querySelector('[data-hm-pe-padh][data-side="top"]:not([hidden]):not([data-rest])');
    const pw = ph?.offsetWidth || 44;
    const avoid = ph ? { x: parseFloat(ph.style.left) - pw / 2, y: parseFloat(ph.style.top), w: pw, h: ph.offsetHeight || 24 } : null;
    const { x, y, inside } = placeToolbar({ box, bar: { w: bar.offsetWidth, h: bar.offsetHeight }, view, avoid: avoid && avoid.y === avoid.y ? avoid : null });
    const padSig = avoid ? `${avoid.x},${avoid.y}` : "";
    if (inside && padSig !== padSeen) {
      padSeen = padSig; // the direct layer paints after the toolbar: look again once it has moved the handle
      requestAnimationFrame?.(update);
    }
    bar.style.left = `${x}px`;
    bar.style.top = `${y}px`;
    if (inside) bar.setAttribute("data-inside", "");
    else bar.removeAttribute("data-inside");
  }
  canvas.stage.parentElement?.addEventListener("scroll", update, { passive: true });
  update();
  return {
    update,
    destroy: () => (bar.remove(), size.remove()),
  };
}

/**
 * mountDirectLayer(canvas, handlers) -> {update, destroy}
 * The padding handles and "Add section" lines (canvas/direct.js), loaded on their own so the toolbar does not wait for them.
 * Mounted only when the screen supplies the handlers they need (refOf).
 */
export function mountDirectLayer(canvas, handlers) {
  let part = null;
  let gone = false;
  if (handlers.refOf)
    import("@hm/canvas/direct")
      .then((m) => {
        if (!gone) part = m.mountDirect(canvas, handlers);
      })
      .catch((err) => console.error("hatamoto canvas: direct", err));
  return { update: () => part?.update(), destroy: () => ((gone = true), part?.destroy()) };
}

/**
 * mountHandles(canvas, handlers) -> {update, destroy}
 * The round "+" buttons between siblings and inside empty containers, with an insertion line on hover.
 * Built from a pool keyed by position (a button, and the layout picker anchored to it, survives the marks redraw);
 * only the buttons take clicks. The page level, the selection's container and its parent, and the container last
 * hovered get points (all visible, bold by the selection, fainter by the hover); an empty container always shows its own.
 * Points closer than MIN_GAP on screen are dropped (the page level is not in that pool: the strips draw it), and the layer is hidden while text is edited.
 * Beside a short block (a button, one line of text) the "+" sits at the end of its line, off the text (plusShift).
 * canvas: the host (stage, scale, nodes, selectedId, hoverId); handlers: {nodeLabel, sectionLabel, onAdd(point, button)}.
 */
export function mountHandles(canvas, handlers) {
  const layer = h("div", { class: "hm-pe__pluses", "data-hm-pe-pluses": "" });
  canvas.stage.append(layer);
  const pool = new Map();
  let lastHover = null;
  // leaving the canvas drops the hovered scope; a "+" is inside the stage, so reaching one keeps it
  canvas.stage.parentElement?.addEventListener("mouseleave", () => {
    if (!lastHover) return;
    lastHover = null;
    update();
  });

  const nameOf = (id) => {
    const n = canvas.nodes.find((x) => x.id === id);
    return (n && (n.k === "s" ? handlers.sectionLabel?.(n.id) : handlers.nodeLabel?.(n.id, n.k, n.t))) || n?.t || "";
  };
  const labelOf = (pt) => (pt.empty ? tx(editorT(), "admin.js.cv_add_inside_empty", "Add inside this empty container") : pt.after ? tx(editorT(), "admin.js.cv_add_after", "Add after {name}", { name: nameOf(pt.after) }) : tx(editorT(), "admin.js.cv_add_before", "Add before {name}", { name: nameOf(pt.before) }));

  function scope(id, into) {
    const n = id && canvas.nodes.find((x) => x.id === id);
    if (!n) return;
    if (n.c === 1) into.add(n.id);
    into.add(n.p);
  }

  function update() {
    const sel = new Set([""]);
    scope(canvas.selectedId, sel);
    const parents = new Set(sel);
    if (canvas.hoverId) lastHover = canvas.hoverId;
    scope(lastHover, parents);
    const sc = canvas.scale;
    layer.hidden = canvas.editingId != null; // no "+" over the text being typed or over its formatting bar
    // the page level is the "Add section" strips' (direct.js): its points are never drawn here, so they must not crowd a container's own out either
    const scoped = new Set([...parents].filter((id) => id !== ""));
    const points = layer.hidden ? [] : insertionPoints(canvas.nodes, scoped, { gap: MIN_GAP / sc });
    const stageW = canvas.stage.offsetWidth || Infinity;
    const keep = new Set();
    for (const pt of points) {
      // the page level has the "Add section" lines
      if (pt.parent === "") continue;
      keep.add(pt.key);
      let b = pool.get(pt.key);
      if (!b) {
        b = h("button", { type: "button", class: "hm-pe__plus", "data-hm-pe-plus": "", tabindex: "-1" }, h("span", { class: "hm-pe__plusline", "aria-hidden": "true" }), h("span", { class: "hm-pe__plusmark", "aria-hidden": "true", text: "+" }));
        b.addEventListener("click", () => handlers.onAdd?.(b._pt, b));
        pool.set(pt.key, b);
        layer.append(b);
      }
      b._pt = pt;
      b.setAttribute("aria-label", labelOf(pt));
      b.dataset.dir = pt.dir;
      b.setAttribute("data-show", pt.empty || sel.has(pt.parent) ? "sel" : "hover"); // every button here is visible, so every one takes clicks
      const dx = plusShift(pt, canvas.nodes, sc, stageW); // off a short block's text, to the end of its line
      b.style.left = `${pt.x * sc + dx}px`;
      b.style.top = `${pt.y * sc}px`;
      b.firstChild.style.cssText = (pt.dir === "row" ? `height:${pt.len * sc}px` : `width:${pt.len * sc}px`) + (dx ? `;left:calc(50% - ${dx}px)` : ""); // the line stays over the blocks
    }
    for (const [k, b] of pool)
      if (!keep.has(k)) {
        b.remove();
        pool.delete(k);
      }
  }
  update();
  return { update, destroy: () => layer.remove() };
}
