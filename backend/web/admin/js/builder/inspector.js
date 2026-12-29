// The inspector: Content, Design and Advanced groups in one scroll for the selected node. Native props
// come from the boot kinds table, style controls from the StyleSpec table (style.js),
// a component's content from the server-rendered form (fields.js). Every edit is a
// store command through api.commit, so undo and redo cover it.
import { h } from "@hm/builder/dom";
import { find, locate, takesParentHover } from "@hm/builder/store";
import { label } from "@hm/builder/navigator";
import { lazy } from "@hm/builder/lazy";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** Theme schema names can carry a trailing "(variant)" ("Intro (essay)"); the panel shows the plain name. */
export const plainLabel = (s) => s.replace(/\s*\([a-z]+\)$/i, "");

let uid = 0;

/** Whether next differs from prev only in its content (a theme section's field typed on the canvas): the section form can show that in place. */
export function sameButContent(next, prev) {
  if (!next || !prev || next.id !== prev.id || next.t !== "component" || prev.t !== "component" || next.s !== prev.s || next.b !== prev.b || next.c !== prev.c) return false;
  const { content: _a, ...a } = next.p ?? {};
  const { content: _b, ...b } = prev.p ?? {};
  return JSON.stringify(a) === JSON.stringify(b);
}

/**
 * mountInspector(root, api) -> {draw, show, refresh, focus, prefetch, attach}
 * api: {getDoc, getSelected, getField() -> {componentId, key} | null (the selected content field: the panel then edits that one field), kinds, sections, urls, csrf, device, styleTable, commit(ops, opts) -> bool, copyStyle(), pasteStyle(), design: {tokens, presets, canCreate}, reload(), reuse (boot.reuse), select(id), announce(msg), user (the boot user id: scopes remembered panel state)}
 */
export function mountInspector(root, api) {
  const chap = { content: true, advanced: false }; // which chapters are open: kept across draws
  let focusFor = null; // the section id whose first content field takes focus once its form mounts (one-shot)
  let state = ""; // the Design groups' State switch ("" = Normal); lives here so in-place commits keep it
  let drawnId = null;
  let drawnKey = null; // the content field the panel was drawn for (field mode), else null
  let drawnNode = null;
  let busy = false;
  let fields = null;
  let rich = []; // rich text editors of the drawn panel
  let mounted = Promise.resolve(); // settles once the latest Style panel has mounted (or failed): focus waits on it
  let gen = 0; // bumped by every draw: a late editor load for an older panel is dropped
  let noteHost = null; // the drift note's host: filled by the class chunk, mounted under the context line
  let info = null; // repaints the class drift note after a style edit
  const slot = h("div", { "data-hm-inspector-slot": "" }); // extra chrome mounted with attach(); it outlives draw()

  const kindInfo = (t) => api.kinds.find((k) => k.kind === t);

  /** Runs a commit that came from a control here: the controls keep their state, nothing redraws. */
  function commit(ops, opts) {
    busy = true;
    let ok = false;
    try {
      ok = api.commit(ops, opts);
    } finally {
      busy = false;
    }
    const n = find(api.getDoc(), api.getSelected());
    if (n) drawnNode = n;
    if (!ok) draw();
    return ok;
  }

  // The Content and Advanced bodies and the header tools are lazy chunks (first paint carries the shell only).
  const contentChunk = lazy(() => import("@hm/builder/inspcontent"));
  const headerChunk = lazy(() => import("@hm/builder/inspheader"));

  /** A panel slot filled by a lazy chunk; the busy text shows only when the chunk is slow. Settles `mounted`. */
  function lazyPanel(cls, build) {
    const slot = h("div", { class: cls });
    const mine = gen;
    const busy = setTimeout(() => {
      if (!slot.firstChild) slot.append(h("p", { class: "hm-muted", role: "status", text: tx(bsT(), "admin.js.bs_insp_loading", "Loading…") }));
    }, 150);
    mounted = contentChunk()
      .then((m) => {
        clearTimeout(busy);
        if (mine !== gen || !slot.isConnected) return;
        const body = build(m.createContent({ api, root, visibilityGroup, commit, draw, kindInfo, gen: () => gen, takeFieldFocus: (id) => (focusFor === id ? ((focusFor = null), true) : false), pushRich: (c) => rich.push(c), setFields: (f) => (fields = f) }));
        slot.replaceWith(body);
      })
      .catch((err) => {
        clearTimeout(busy);
        console.error("hatamoto builder: inspector panel", err);
        if (mine === gen) slot.replaceChildren(h("p", { class: "hm-muted", role: "alert", text: tx(bsT(), "admin.js.bs_insp_panel_failed", "This panel could not be loaded. Reload the page to try again.") }));
      });
    return slot;
  }

  const contentPanel = (node, only, chap) =>
    lazyPanel("hm-bs-content", (c) => {
      if (chap && !c.hasContent(node)) chap.hidden = true; // by kind: a section's form and the Items panel mount later
      return c.contentPanel(node, { only });
    });
  const advancedPanel = (node) => lazyPanel("hm-bs-advanced", (c) => c.advancedPanel(node));

  // The Design groups are a lazy chunk (literal import() so the budget walks see it).
  const styleChunk = lazy(() => import("@hm/builder/style"));
  // The class logic (apply, save, drift note) loads with the header; it pulls in designops.js.
  const presetChunk = lazy(() => import("@hm/builder/presetpanel"));

  /** The mountStyle options both its users share (the Design groups and the Advanced Visibility group). */
  function styleArgs(node) {
    const design = api.design;
    return {
      node,
      parent: locate(api.getDoc(), node.id)?.parent ?? null,
      table: api.styleTable(),
      bp: api.device(),
      onDevice: api.setDevice ?? null,
      display: kindInfo(node.t)?.display,
      presets: design.presets,
      palette: design.palette,
      user: api.user ?? "",
      onEditSiteColours: api.canStyle ? api.editSiteStyles : null,
      announce: api.announce,
      size: () => api.size?.() ?? null,
      commit: (key, value, bp = api.device(), opts) => {
        const ok = commit([{ op: "setStyle", id: node.id, bp, key, value }], { label: "Style", ...opts });
        if (ok) info?.();
        return ok;
      },
      commitMany: (writes, bp = api.device(), opts) => {
        const ok = commit(writes.map(({ key, value, bp: at = bp }) => ({ op: "setStyle", id: node.id, bp: at, key, value })), { label: "Style", ...opts });
        if (ok) info?.();
        return ok;
      },
    };
  }

  /** The Advanced Visibility group (the same style code as the Design groups, Show on and Show as only); resolves to its element. */
  const visibilityGroup = (node) => styleChunk().then(({ mountStyle }) => mountStyle({ ...styleArgs(node), only: "visibility" }));

  /** A collapsible chapter of the one-scroll panel (same markup as the Design groups). */
  function chapter(key, name, body) {
    const gid = `hm-bs-c${++uid}`;
    const head = h("button", { type: "button", class: "hm-bs-grp__t", id: `${gid}-t`, "aria-expanded": String(chap[key]), "aria-controls": `${gid}-r`, "data-hm-bs-chap": key }, h("span", { text: name }));
    const box = h("div", { class: "hm-bs-grp__b", id: `${gid}-r`, hidden: !chap[key] }, body);
    head.addEventListener("click", () => {
      chap[key] = !chap[key];
      head.setAttribute("aria-expanded", String(chap[key]));
      box.hidden = !chap[key];
    });
    return h("div", { class: "hm-bs-grp hm-bs-chap" }, h("div", { class: "hm-bs-grp__h" }, h("h4", { class: "hm-bs-grp__hd" }, head)), box);
  }

  function stylePanel(node, ctxHost) {
    const slot = h("div", { class: "hm-bs-styleslot" });
    const mine = gen;
    // Busy text only when the chunk is slow (usually it was prefetched when idle).
    const busy = setTimeout(() => {
      if (!slot.firstChild) slot.append(h("p", { class: "hm-muted", role: "status", text: tx(bsT(), "admin.js.bs_insp_style_loading", "Loading style options…") }));
    }, 150);
    mounted = styleChunk()
      .then(({ mountStyle }) => {
        clearTimeout(busy);
        if (mine !== gen || !slot.isConnected) return;
        const body = mountStyle({ ...styleArgs(node), state, onState: (next) => (setState(next), draw()) });
        const ctx = body.querySelector?.(".hm-bs-ctx");
        if (ctx) ctxHost.replaceChildren(ctx, noteHost);
        else body.prepend?.(noteHost);
        slot.replaceChildren(body);
      })
      .catch((err) => {
        clearTimeout(busy);
        console.error("hatamoto builder: style panel", err);
        if (mine === gen) slot.replaceChildren(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_insp_style_failed", "Style options could not be loaded. Reload the page to try again.") }));
      });
    return slot;
  }

  function setState(next) {
    if (state === next) return;
    state = next;
    api.force(drawnId, next || null);
  }

  function draw() {
    fields?.destroy();
    fields = null;
    for (const r of rich) r.destroy();
    rich = [];
    gen++;
    mounted = Promise.resolve();
    const sel = api.getSelected();
    const node = sel && find(api.getDoc(), sel);
    if ((node ? sel : null) !== drawnId) setState("");
    if (state === "parent-hover" && !takesParentHover(locate(api.getDoc(), sel)?.parent)) setState("");
    const fld = node ? api.getField?.() : null;
    const def = fld && fld.componentId === sel ? api.sections.find((s) => s.type === node.p?.type)?.fields?.find((f) => f.key === fld.key) : null;
    if (focusFor !== null && focusFor !== sel) focusFor = null; // a stale one-shot must not fire on a later visit
    drawnId = node ? sel : null;
    drawnKey = def ? def.key : null;
    drawnNode = node || null;
    info = null;
    noteHost = h("div", { class: "hm-bs-classhost" });
    if (!node) {
      root.replaceChildren(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_insp_select_hint", "Select an element on the page or in the structure to edit it.") }), slot);
      return;
    }
    if (def) return drawField(node, def);
    const picked = api.getSelectionCount?.() ?? 1;
    const note = picked > 1 ? [h("p", { class: "hm-muted hm-bs-multi", role: "status", text: txn(bsT(), "admin.js.bs_insp_n_selected", picked, "{n} elements selected. Editing the last one picked.", "{n} element selected. Editing the last one picked.") })] : [];
    const name = plainLabel(label(node, api.reuse?.blocks));
    const head = h("div", { class: "hm-bs-header" }, h("h3", { class: "hm-bs-name", text: name })); // the lazy header replaces it, name first
    const classEditor = h("div", { class: "hm-bs-classhost" }); // the class editor, revealed by the header menu
    const drawn = gen;
    // The header waits for the class logic (a component has none) so its chip and menu rows appear with it.
    Promise.all([headerChunk(), node.t === "component" ? null : presetChunk()])
      .then(([m, p]) => {
        if (drawn !== gen || !head.isConnected) return;
        let classes = null;
        if (p) {
          const row = p.presetPanel(node, () => find(api.getDoc(), node.id), { api, commit, draw, root, id: `hm-bs-pr${++uid}`, ready: () => mounted });
          info = row.paint;
          noteHost.append(row.note);
          classEditor.append(row.el);
          classes = { label: row.label, apply: row.actions.apply, save: api.design.canCreate ? row.actions.save : null };
        }
        head.replaceWith(m.header({ node, api, name, classes }));
      })
      .catch(console.error);
    // "Editing for <device>" and the drift note, over the groups
    const ctxHost = h("div", { class: "hm-bs-ctxhost" });
    const contentChap = chapter("content", tx(bsT(), "admin.js.bs_insp_content", "Content"), null);
    const contentSlot = contentPanel(node, undefined, contentChap);
    contentChap.querySelector(".hm-bs-grp__b").append(contentSlot);
    const contentDone = mounted;
    const styleSlot = stylePanel(node, ctxHost);
    const styleDone = mounted;
    const advancedSlot = advancedPanel(node);
    mounted = Promise.all([contentDone, styleDone, mounted]);
    const panel = h("div", { class: "hm-bs-panel" }, contentChap, styleSlot, chapter("advanced", tx(bsT(), "admin.js.bs_insp_advanced", "Advanced"), advancedSlot));
    const mk = api.makeComponent && api.canMake?.(node.id) ? h("button", { type: "button", class: "hm-bs-mkcta", onclick: () => api.makeComponent() }, document.querySelector("template[data-hm-bs-ico]")?.content?.querySelector('[data-ico="component"]')?.cloneNode(true) ?? null, h("b", { text: tx(bsT(), "admin.js.bs_insp_make", "Make component") }), h("span", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_insp_make_text", "Save this element, pick what can change, reuse it anywhere.") })) : null;
    root.replaceChildren(head, slot, ...note, ctxHost, classEditor, ...(mk ? [mk] : []), panel);
  }

  /** Field mode: the header names the field and its section, then that field's editor alone (no chapters, class row or style). */
  function drawField(node, def) {
    const name = plainLabel(label(node, api.reuse?.blocks));
    const alias = def.alias ?? [];
    const panel = h("div", { class: "hm-bs-panel", tabindex: "0" }, contentPanel(node, [def.key, ...alias]));
    const head = h("div", { class: "hm-bs-header" }, h("h3", { class: "hm-bs-name", text: plainLabel(def.label || def.key) }));
    const drawn = gen;
    headerChunk()
      .then((m) => drawn === gen && head.isConnected && head.replaceWith(m.header({ node, api, name, field: { ...def, sectionId: node.id, sectionName: name } })))
      .catch(console.error);
    root.replaceChildren(head, slot, panel);
  }

  return {
    draw,
    /** Loads the Style chunk ahead of the first draw (never rejects). */
    prefetch: () => Promise.all([styleChunk(), presetChunk(), contentChunk(), headerChunk(), import("@hm/builder/propmenu")]).catch(() => {}),
    /** UX-1 contract (screen.mountInspector): extra chrome kept across draw(); returns the remover. */
    attach(el) {
      slot.append(el);
      return () => el.remove();
    },
    /** A theme section was just inserted: open its Content group and focus the first field once the form mounts. select() then draws. */
    openContent(id) {
      focusFor = id;
      chap.content = true;
    },
    /** Selection changed: redraw only when it is another element. */
    show() {
      if (api.getSelected() !== drawnId || (api.getField?.()?.key ?? null) !== drawnKey) draw();
    },
    /** After any commit: redraw when the selected element changed from outside. */
    refresh() {
      if (busy) return;
      const n = api.getSelected() && find(api.getDoc(), api.getSelected());
      if (n === drawnNode) return;
      if (rich.some((c) => c.sync?.(n, drawnNode)) || (sameButContent(n, drawnNode) && fields?.sync?.(n, drawnNode))) drawnNode = n; // typed on the canvas: no redraw
      else draw();
    },
    /** Moves focus into the visible panel (first control), or the first chapter header. */
    focus() {
      const panel = root.querySelector(".hm-bs-panel");
      const field = "input:not([readonly]), select, textarea, button:not([data-hm-bs-chap])"; // a chapter header is no field
      const first = panel?.querySelector('.hm-bs-grp__b:not([hidden]) [contenteditable="true"]') ?? panel?.querySelector(`.hm-bs-grp__b:not([hidden]) :is(${field})`); // the Text editor first: its toolbar buttons come before it in the page
      if (first) first.focus();
      else root.querySelector("[data-hm-bs-chap]:not(:is([hidden], [hidden] *))")?.focus();
      // a lazy panel may be pending: once mounted, focus its first control unless focus went elsewhere
      if (!first) {
        const gen0 = gen;
        mounted.then(() => {
          const at = document.activeElement;
          if (gen0 !== gen || (at && at !== document.body && !at.closest?.("[data-hm-bs-chap]"))) return;
          root.querySelector(".hm-bs-panel")?.querySelector(`.hm-bs-grp__b:not([hidden]) :is(${field})`)?.focus();
        });
      }
    },
  };
}
