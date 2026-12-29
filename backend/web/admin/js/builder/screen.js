// The builder screen: boot JSON -> immutable store -> canvas (render queue, sync.js) and saves (autosave or Update).
import { hmTime } from "@hm/dates";
import { createCanvas, styleDecls } from "@hm/canvas/host";
import { createStore, commit, undo, redo, jump, canUndo, canRedo, find, moveSubject, canEditText, ownsText, setChildKinds, locate, takesParentHover, siblings, newId, v1Shaped, duplicateOps, flat } from "@hm/builder/store";
import { makeKindNames } from "@hm/builder/kindnames";
import { mountNavigator, moveOp, label as rowLabel, nameSource, useLabels } from "@hm/builder/navigator";
import { hideTarget, selectionInfo, sectionOf, parentOf, stepSection, firstChildOf, fieldId, escapeTarget, fieldGuard } from "@hm/builder/selinfo";
import { presetNote, clipboard } from "@hm/builder/design";
import { resolveKey } from "@hm/builder/keymap";
import { BP_NAME, BREAKPOINT_MAX, hiddenAt, ownValue, inheritedValue } from "@hm/builder/bp";
import { mountInspector as drawInspector } from "@hm/builder/inspector";
import { idle, lazy } from "@hm/builder/lazy";
import { insertPoint, sectionPoint, isSectionItem, isLayoutItem, layoutPoint, makeNode, itemsOf, docPos, posValid, addLabel } from "@hm/builder/palette";
import { paletteExtra, wantsSlot } from "@hm/builder/reusecore";
import { canMakeBlock, insertOps, insertAll } from "@hm/builder/reuseops";
import { innerRef, loopAbove } from "@hm/builder/bridge";
import { createRenderer, createSaver, stateLine, shortLine, updateState, savedTime } from "@hm/builder/sync";
import { mountPanes, mountLeftTabs } from "@hm/builder/panes";
import { createPreviewState, mountDock, mountToolItems, shouldOpenInspector } from "@hm/builder/phone";
import { h, $, $$ } from "@hm/builder/dom";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const CLIP = { copynode: "copy", cutnode: "cut", pastenode: "paste", wrap: "wrap", unwrap: "unwrap", selectsiblings: "selectSiblings" };
const WIDTHS = { base: 1280, md: 768, sm: 390 };
// UX-2 contract; api is set at the end of start().
let api = null;
const selectCbs = new Set();

/** Mounts extra inspector chrome into el. */
export function mountInspector(el) {
  return api ? api.mountInspector(el) : null;
}

/** cb(selectedIdOrNull, {fromCanvas}) on every selection change; returns an unsubscribe. */
export function onSelect(cb) {
  selectCbs.add(cb);
  return () => selectCbs.delete(cb);
}

/** pos = {parent, index}; what = item key, kind or {pattern}. Resolves true once the element is in the page, false when nothing was inserted (unknown item, refused position, a template or block that did not load). */
export function insertAt(pos, what) {
  return api ? api.insertAt(pos, what) : Promise.resolve(false);
}

const csrf = () => document.querySelector('meta[name="csrf-token"]')?.content ?? "";

function start(root, boot) {
  let st = createStore(boot.doc);
  let selected = null; // the primary selection: the element the inspector shows (the last one picked)
  let selection = new Set(); // every selected id, the primary included
  let selectedField = null; // {componentId, key} | null: a content field picked in the Navigator, UI-only (never in the document); selected stays its component
  let addTarget = null; // {parent, index}: where a "+" asked the Insert tab to insert; the next insert uses it
  let anchor = null; // where a Shift-click range starts
  let device = "base";
  let styleTable = null;

  const bar = document;
  const stateEl = $(bar, "[data-hm-bs-state]");
  const say = $(stateEl, ".hm-savestate__text");
  // One chip says it all ("Draft · Saved 14:02"): the server badge steps aside. A block or part has no badge, so just "Saved 14:02".
  const statusEl = $(bar, "[data-hm-bs-status]");
  const status = statusEl?.textContent.trim() ?? "";
  if (statusEl) (statusEl.hidden = true), (say.textContent = stateLine({ state: "saved" }, { status }));
  const savestate = $(stateEl, ".hm-savestate");
  savestate.dataset.short = shortLine({ state: "saved" }, status);
  // The one save button ("Update" on a published page, the custom label on a block or part) flags changes that are not saved or live yet.
  const updateBtn = $(bar, "[data-hm-bs-save=save]");
  const updateName = updateBtn?.textContent.trim() ?? "";
  // The shared hm/savestate partial: only data-state and the text change.
  const SAVE_STATE = { pending: "unsaved", saving: "saving", saved: "saved", error: "error", conflict: "error", stopped: "error" };
  const banner = $(bar, "[data-hm-bs-banner]");
  const panel = $(root, "[data-hm-bs-panel]");
  const nameInput = $(bar, "[data-hm-bs-title]");
  const undoBtn = $(bar, "[data-hm-bs-undo]");
  const redoBtn = $(bar, "[data-hm-bs-redo]");
  const historyBtn = $(bar, "[data-hm-bs-history]");
  const canvasEl = $(root, "[data-hm-bs-canvas]");
  const seoBtn = $(bar, "[data-hm-bs-seo]");
  const seoRoot = $(root, "[data-hm-bs-seo-drawer]");
  const trBtn = $(bar, "[data-hm-bs-translations]");
  const trRoot = $(root, "[data-hm-bs-translations-drawer]");
  const live = h("div", { class: "hm-visually-hidden", role: "status", "aria-live": "polite" });
  root.append(live);
  const announce = (msg) => {
    live.textContent = "";
    live.textContent = msg;
  };
  /** A refusal or failure: heard through the live region and seen on the status line (as a store refusal is). */
  const warn = (msg) => {
    announce(msg);
    say.textContent = msg;
    savestate.dataset.state = "error";
    savestate.dataset.short = tx(bsT(), "admin.js.bs_problem", "Problem");
  };
  let sheet = null;
  const designOps = lazy(() => import("@hm/builder/designops"));
  const showOnChunk = lazy(() => import("@hm/builder/showon")); // Show on: one width at a time
  const sheetChunk = lazy(() => import("@hm/builder/keys"));
  const historyChunk = lazy(() => import("@hm/builder/history"));
  const pickChunk = lazy(() => import("@hm/builder/picker"));
  const slashChunk = lazy(() => import("@hm/builder/slashpop"));
  const menuChunk = lazy(() => import("@hm/builder/ctxmenu"));
  const clipChunk = lazy(() => import("@hm/builder/clipops")); // multi-selection ops, node clipboard
  const commandChunk = lazy(() => import("@hm/builder/commandk")); // the Ctrl/Cmd+K palette
  const startChunk = lazy(() => import("@hm/builder/startpanel")); // the empty-page start panel
  const hintChunk = lazy(() => import("@hm/builder/coachmarks")); // the two one-time hints
  const siteChunk = lazy(() => import("@hm/builder/sitestyles")); // Site styles, owners only
  const seoChunk = lazy(() => import("@hm/builder/seodrawer")); // the page's SEO drawer (a page only)
  const trChunk = lazy(() => import("@hm/builder/translationsdrawer")); // the Translations drawer (multi-locale pages only)
  $$(bar, "[data-hm-bs-js]").forEach((el) => {
    el.hidden = false;
  });

  const kindName = makeKindNames(boot.kinds);
  useLabels({ kindName, sections: boot.sections });
  let relabel = null; // historylabel.js once loaded (idle); until then a commit keeps its caller's label
  const labelChunk = lazy(() => import("@hm/builder/historylabel").then((m) => (relabel = m)));
  const label = (id) => {
    const n = find(st.doc, id);
    return n ? rowLabel(n, boot.reuse?.blocks, kindName, boot.sections) : "";
  };

  setChildKinds(boot.kinds);
  const design = boot.design ?? { tokens: false, presets: [], canCreate: false };

  const rename = (id, value, inner) => run([{ op: "setProp", id, key: "navlabel", value: value || null }, ...(inner ? [{ op: "setProp", id: inner, key: "navlabel", value: null }] : [])], { label: tx(bsT(), "admin.js.bs_hl_rename", "Rename") }) && announce(value ? tx(bsT(), "admin.js.bs_renamed", "Renamed to {name}", { name: value }) : tx(bsT(), "admin.js.bs_name_removed", "Name removed"));

  // Templates and blocks: only when the site can use them (boot.reuse.available).
  const reuse = boot.reuse?.available ? boot.reuse : null;
  const tree = mountNavigator($(root, "[data-hm-bs-tree]"), {
    getDoc: () => st.doc,
    getSelected: () => selected,
    getSelection: () => [...selection],
    onSelect: (id, mods) => select(id, false, mods), // mods.pick: a plain click or tap (not keys, not Ctrl/Shift)
    getDevice: () => device,
    onToggleHide: (id) => toggleHide(id),
    typesText: (id) => ownsText(find(st.doc, id)), // a letter on its row types into its text (typeStart), it is no shortcut
    onMenu: (id, x, y) => showMenu(id, x, y),
    onAdd: (btn) => addAt({ parent: "", index: 0 }, btn),
    onAddAt: (index, el) => addAt({ parent: "", index }, el),
    getSelectedField: () => selectedField,
    onSelectField: (id, key, o) => toField(id, key, o), // a field row of a theme section: it becomes the selection and the Inspector focuses that field
    onRename: rename,
    getNote: (n) => presetNote(n, design.presets),
    getBlocks: () => boot.reuse?.blocks ?? [],
    kindName,
    getSections: () => boot.sections ?? [],
    getTokenColour: (name) => {
      const hex = design.palette?.colors?.[name] ?? /^var\([^,]+,\s*(#[0-9a-f]{3,6})\)$/i.exec(styleTable?.find((e) => e.key === "bg")?.tokens?.[name] ?? "")?.[1]; // the site's colour, else the table's default
      return typeof hex === "string" ? hex : null;
    },
    bar: $(root, '[data-hm-bs-lpanel="nav"]'),
    getPageName: () => nameInput?.value ?? boot.name,
    announce,
  });

  const inspector = drawInspector(panel, {
    getDoc: () => st.doc,
    getSelected: () => selected,
    getSelectionCount: () => selection.size,
    getField: () => selectedField,
    kinds: boot.kinds,
    sections: boot.sections,
    options: boot.options ?? {},
    loopSources: boot.loopSources ?? [],
    schemaAttrs: boot.schemaAttrs ?? {},
    user: boot.user ?? "",
    canStyle: !!(boot.canStyle && boot.siteStyles),
    editSiteStyles: () => siteBtn?.click(),
    bindSources: boot.bindSources ?? [],
    urls: boot.urls,
    csrf,
    makeComponent: reuse ? () => dispatch("mkblock") : null,
    canMake: (id) => !!reuse && canMakeBlock(st.doc, id, boot.kinds),
    device: () => device,
    setDevice: (d) => $(document, `[data-hm-bs-device="${d}"]`)?.click(),
    styleTable: () => styleTable,
    commit: (ops, opts) => run(ops, opts),
    design,
    reload: () => renderer.stage(),
    copyStyle: () => copySelected(),
    pasteStyle: () => pasteSelected(),
    restore: boot.urls.nodeVersions ? (id) => restoreNode(id) : null,
    force: (id, state) => {
      const { sel, key } = id && find(st.doc, id) ? innerRef(st.doc, id) : {};
      canvas.force(sel, key, sel ? state : null);
    },
    reuse: boot.reuse,
    select: (id) => select(id),
    rename: (id, value) => rename(id, value, nameSource(find(st.doc, id) ?? {}, st.doc.nodes.some((n) => n.id === id)).inner),
    size: () => {
      const b = canvas.selectionBox;
      return b ? { w: b.w, h: b.h } : null;
    },
    announce,
  });

  const paneWidth = () => Math.max(0, canvasEl.clientWidth - 24);
  const loopTyped = new Map(); // node id -> prop, typed in on the canvas under a loop and pending the loop re-render
  // Typing under a loop sent nothing: re-render the loop when the edit ends so items 2..n match.
  const flushLoopText = (only) => {
    for (const [id, prop] of [...loopTyped]) {
      if (only && only !== id) continue;
      loopTyped.delete(id);
      const n = find(st.doc, id);
      if (n && loopAbove(st.doc, id)) renderer.commit(st.doc, st.doc, [{ op: "setProp", id, key: prop, value: n.p?.[prop] ?? "" }]);
    }
  };
  let quiet = false; // a canvas text edit just ended: single keys do nothing until a fresh selection or Esc
  let ui = {}; // the inline session and the formatting bar, once loaded
  const inline = lazy(() => import("@hm/builder/inlinehtml").then((m) => (ui.i = m.mountInline({ run, doc: () => st.doc, renderer, kinds: boot.kinds, select: (id) => (select(id), (quiet = true)), edit: (id) => canvas.edit(id, "node", { caret: "start" }), refused: () => warn(tx(bsT(), "admin.js.bs_cannot_split", "This text cannot be split here.")), announce }))));
  const repatch = (id) => inline().then((i) => i.repatch(id)).catch(() => renderer.stage());
  const fieldJump = lazy(() => import("@hm/builder/fieldjump"));
  /** Selects a content field of a component (a Navigator field row); keys: arrowing onto it, so focus stays in the tree. */
  const toField = (id, key, { keys = false } = {}) => {
    select(id, false, { pick: !keys }, true, { componentId: id, key });
    if (keys) return;
    panes.toggle("insp", true);
    phonePane("insp");
    fieldJump().then((m) => m.focusField(panel, id, key, announce));
  };
  const jumpTo = (id, path, fix) => {
    select(id);
    panes.toggle("insp", true); // not dispatch("inspect"): that focuses the panel's first editor (the Body), which then takes the keys typed before focusField reaches the field
    phonePane("insp");
    if (fix) repatch(id);
    fieldJump().then((m) => m.focusField(panel, id, path, announce));
  };
  const edited = (id, path) => jumpTo(id, path, 1);
  // A theme section's text typed on the canvas goes into the node's content where it was typed (fieldjump.js typingTo);
  // what cannot be applied that way still goes to the inspector (edited).
  let typing = null;
  const typer = () => fieldJump().then((m) => (typing ??= m.typingTo({ node: (id) => find(st.doc, id), url: boot.urls?.component, csrf, edited, commit: (id, value, coalesce) => run([{ op: "setProp", id, key: "content", value }], { coalesce, label: tx(bsT(), "admin.js.bs_hl_change_text", "Change Text") }, { inline: true }) })));
  const typedField = (id, path, value) => typer().then((t) => t.field(id, path, value)).catch(() => edited(id, path));
  const typedText = (id, path, index, value, expect) => typer().then((t) => t.text(id, path, index, value, expect)).catch(() => edited(id, path));
  // The bar needs the page list only for its link row: that chunk failing leaves the bar working with no list.
  let linkPages = null;
  const fmtBar = lazy(() => {
    import("@hm/builder/elementsettings").then((es) => (linkPages = es.linkChoices)).catch(() => {});
    return import("@hm/canvas/fmtbar").then((m) => (ui.b = m.mountBar(canvas, { announce, pages: () => (linkPages ? linkPages(st.doc, boot.options?.pages, boot.kinds) : []) })));
  });
  setTimeout(() => fmtBar().catch(() => {}));
  const withBar = (f) => fmtBar().then(f).catch(() => warn(tx(bsT(), "admin.js.bs_fmtbar_failed", "The formatting bar did not load. Reload the page.")));
  // The text chunk did not load: say so, keep what was typed as plain text.
  const textLost = (id, prop, v) => {
    run([{ op: "setProp", id, key: "text", value: prop === "html" ? new DOMParser().parseFromString(v.replace(/<br>/g, "\n"), "text/html").body.textContent : v }, { op: "setProp", id, key: "html", value: null }], { coalesce: "lost" + id }, { inline: true });
    warn(tx(bsT(), "admin.js.bs_typing_plain", "Text editing did not load. Typing is kept as plain text; reload to format it."));
  };
  // focus or a click in the host UI also ends the edit (a browser may not blur the frame's editor)
  for (const type of ["pointerdown", "focusin"]) document.addEventListener(type, () => flushLoopText(), true);
  const isHiddenAt = (id) => {
    const n = find(st.doc, hideTarget(st.doc, id, device) ?? id); // the node the toolbar's Hide toggles
    return !!n && hiddenAt(n, device);
  };
  let zoomSync = () => {}; // set with the Fit menu below; the canvas calls it whenever its zoom or scale changes
  const canvas = createCanvas(
    canvasEl,
    {
      onSelect: (id, _path, mods) => select(id, true, mods),
      onSelectNode: (id, mods) => select(id, true, mods),
      getSelection: () => [...selection].map((id) => frameRef(find(st.doc, id), locate(st.doc, id)).key), // the frame's keys
      onHandleDown: (e, id) => {
        if (selection.size > 1) return warn(tx(bsT(), "admin.js.bs_drag_one", "Drag one element at a time"));
        const spec = { id: moveSubject(st.doc, id) };
        if (drag) drag.start(e, spec);
        else handleDown = { e, spec }; // pressed before the drag chunk arrived: it starts when it does, if still held
      },
      onLayout: () => panel.querySelectorAll("[data-hm-size]").forEach((el) => el.dispatchEvent(new CustomEvent("hm-layout"))), // the box model's centre shows the selection's size
      onNodeText: (id, prop, value) => {
        if (!canEditText(boot.kinds, find(st.doc, id), prop)) return;
        const loop = loopAbove(st.doc, id);
        if (loop) loopTyped.set(id, prop);
        inline().then((i) => i.text(id, prop, value, !loop)).catch(() => textLost(id, prop, value));
      },
      onEdit: typedField,
      onEditText: typedText,
      onRichOpen: (id, path) => jumpTo(id, path),
      onSelection: (m) => withBar((b) => b.show(m)),
      onNodeTextLimit: () => warn(tx(bsT(), "admin.js.bs_text_limit", "This text is at the 20,000-character limit. Nothing more can be added.")),
      onSplit: (id, prop, before, after) => inline().then((i) => i.split(id, prop, before, after)).catch(() => (warn(tx(bsT(), "admin.js.bs_typing_failed", "Text editing did not load. Reload the page.")), renderer.stage())),
      onNodeTextEnd: (id) => {
        quiet = selected === id; // a pick elsewhere ended this edit: that selection is fresh
        inline().then((i) => (flushLoopText(id), i.end(id))).catch(() => (flushLoopText(id), warn(tx(bsT(), "admin.js.bs_typing_failed", "Text editing did not load. Reload the page."))));
        withBar((b) => b.hide());
      },
      onContextMenu: (id, _k, x, y) => showMenu(id, x, y, true),
      // "k" from a text edit is "insert link"; from the page it is the command palette (keyAction)
      onKey: (key, shift, ctx) => (key === "k" && ctx?.editing ? withBar((b) => b.link()) : keyAction(key, shift, ctx)),
      onDrift: () => renderer.stage(),
      onFrameLost: () => renderer.stage(),
      onSwap: () => (ui.b?.hide(), ui.i?.reset(), preview.ready()), // a new frame has no edit: no bar, and the next one is a new undo step
      nodeLabel: (id, _k, type) => label(id) || type,
      deviceLabel: (d) => BP_NAME[d] ?? "",
      sectionLabel: (id) => label(id),
      onAction: (name) => dispatch(name, true), // the element toolbar: duplicate, wrap, togglehide, remove
      onMore: (r) => showMenu(selected, r.left, r.bottom, true),
      isHidden: (id) => isHiddenAt(id),
      // the toolbar's contents: the parent for "↑", the moves that would do something (the whole section, as a move acts on it)
      toolbarState: (id, k) => {
        const info = selectionInfo(st.doc, id);
        if (!info) return null;
        const can = (a) => moveOp(st.doc, info.subject, a, boot.kinds) !== null;
        return { name: label(id) || info.kind, parentId: info.parentId ?? "", parentName: info.parentId ? label(info.parentId) : "", canUp: can("moveup"), canDown: can("movedown"), hidden: !!isHiddenAt(id), canMake: !!reuse && canMakeBlock(st.doc, id, boot.kinds), k };
      },
      // direct manipulation (canvas/direct): padding handles and the "Add section" lines between sections
      // not a collapsed theme section: its component's styles do not render, so a padding drag there would only remove the theme padding
      isSection: (id) => {
        const info = selectionInfo(st.doc, id);
        return !!info?.isSection && !info.section.collapsed && info.kind !== "component"; // a bare top-level component renders no styles either
      },
      refOf: (id) => innerRef(st.doc, id),
      styleEntry: (key) => styleTable?.find((e) => e.key === key),
      indexOf: (id) => sectionOf(st.doc, id)?.index,
      total: () => st.doc.nodes.length,
      nameOf: (id) => label(id),
      padState: () => ({ bp: device }), // spacing is Normal-only: never at a state key, whatever the inspector's State is
      // what the node itself says (own, else the wider width's), for a frame that gives no measured padding
      authored: (id, side) => {
        const n = find(st.doc, id);
        const key = { top: "pt", right: "pr", bottom: "pb", left: "pl" }[side];
        return n ? (ownValue(n, device, key) ?? inheritedValue(n, device, key)?.value ?? null) : null;
      },
      onPadCommit: ({ id, writes, label: name, coalesce }) => run(writes, { label: name, coalesce }), // false (refused) restores the preview; arrow-key presses carry a session key
      stamp: () => st.past[st.past.length - 1],
      onAddSection: (index, el) => addAt({ parent: "", index }, el),
      onCrumb: (id) => select(id, false, { pick: true }), // null is the Page crumb: nothing selected; not "from the canvas", so the frame follows
      onAdd: (pt, btn) => {
        const pos = docPos(st.doc, pt);
        if (pos) addAt(pos, btn);
        else announce(tx(bsT(), "admin.js.bs_spot_moved", "That spot has moved. Select the element and use Insert after in the More menu."));
      }, // the "+" between elements and inside empty containers
    },
    { v2: true, minScale: () => (dock.stacked() ? 0.1 : undefined), onZoom: () => zoomSync() }, // the phone shell has no room to scroll a 0.5 stage: Fit may go lower
  );

  // The first render: a loading state until a frame is swapped in, then "Preview unavailable" with
  // Try again if it errors or takes longer than PREVIEW_TIMEOUT. Later re-renders keep the old frame.
  const preview = createPreviewState(canvasEl, () => renderer.stage());

  // Splitters and collapse buttons; the ResizeObserver below refits the preview scale.
  const panes = mountPanes(root, { user: boot.user ?? "", announce });
  const insertFrom = (item, o) => {
    let pos = posValid(st.doc, addTarget) ? addTarget : null; // a position the doc has outgrown falls back to the usual insert point
    addTarget = null;
    if (!pos && isSectionItem(item)) pos = sectionPoint(st.doc, selected); // a section lands after the selected one, never inside it
    else if (!pos && isLayoutItem(item)) pos = layoutPoint(st.doc, selected, boot.kinds);
    if (item.kind === "template" || item.kind === "block") return insertReuse(item, pos, o);
    const ok = insertItem(item, pos, o);
    if (ok && !o?.keepOpen) afterInsert(selected, { edit: o?.keyboard === false }); // a pointer click on a tile (addtab passes keyboard: e.detail === 0)
    return ok;
  };
  /** After an Insert-tab insert: once the frame has the node, scroll to it and flash it; a clicked Text or Heading then starts editing with its placeholder selected. */
  function afterInsert(id, { edit = false } = {}) {
    let touched = false; // the user pressed or typed in the host after the click: the edit must not take that focus
    const touch = () => (touched = true);
    // Armed inside the click handler, so the click's own pointerdown/keydown (already dispatched) cannot set it.
    document.addEventListener("pointerdown", touch, true);
    document.addEventListener("keydown", touch, true);
    const disarm = () => {
      document.removeEventListener("pointerdown", touch, true);
      document.removeEventListener("keydown", touch, true);
    };
    // The palette repaints after an insert, so the clicked tile is gone and focus is on body: that, or still in the palette, is fine.
    const focusFree = () => {
      const a = document.activeElement;
      return !a || a === document.body || !!a.closest("[data-hm-bs-palette]") || !a.closest("input, textarea, select, button, [contenteditable]");
    };
    renderer.idle().then(() => {
      disarm();
      if (selected !== id) return; // the user moved on
      const n = find(st.doc, id);
      if (!n) return;
      const { sel, key } = frameRef(n, locate(st.doc, id));
      canvas.reveal(key);
      if (edit && !touched && focusFree() && (n.t === "text" || n.t === "heading") && ownsText(n)) canvas.edit(key, sel, { caret: "all" }); // the frame takes focus, typing replaces the placeholder
    }).finally(disarm); // a rejected idle() leaves no listeners behind either
  }
  // The left pane's tabs; the Insert tab's body is the lazy addtab.js, mounted the first time the tab shows.
  let palette = null;
  const paletteChunk = lazy(() =>
    import("@hm/builder/addtab").then((m) => {
      palette = m.mountPalette($(root, "[data-hm-bs-palette]"), {
        kinds: boot.kinds,
        sections: boot.sections,
        onInsert: insertFrom,
        announce,
        slot: !!reuse && wantsSlot(reuse),
        user: boot.user ?? "",
        urls: reuse?.urls,
        extra: () => (reuse ? paletteExtra(reuse, boot.entity) : []),
      });
      bindPaletteDrag();
      return palette;
    }),
  );
  const openPalette = (patterns = false) => paletteChunk().then((p) => (patterns ? p.showPatterns() : p.open())).catch(() => warn(tx(bsT(), "admin.js.bs_insert_tab_failed", "The Insert tab did not load. Reload the page.")));
  // Phone: the dock opens the left pane (on its Layers, Insert, Components or Pages tab) or the Inspector as a sheet over the page.
  const dock = mountDock(root, (name) => name !== "insp" && leftTabs.pick(name));
  const phonePane = (name) => dock.stacked() && dock.pick(name);
  // The Pages tab body is a lazy chunk too, mounted the first time the tab shows.
  let pagesUI = null;
  let compsUI = null;
  const leftTabs = mountLeftTabs(
    root,
    (name) => {
      if (!dock.stacked()) panes.toggle("nav", true); // a pick always shows its panel
      if (name === "add") paletteChunk().catch(() => warn(tx(bsT(), "admin.js.bs_insert_tab_failed", "The Insert tab did not load. Reload the page.")));
      if (name === "pages" && !pagesUI)
        import("@hm/builder/pagestab")
          .then((m) => (pagesUI ??= m.mountPages($(root, "[data-hm-bs-pages]"), { pages: boot.pageList ?? [], announce })))
          .catch(() => warn(tx(bsT(), "admin.js.bs_pages_tab_failed", "The Pages tab did not load. Reload the page.")));
      if (name === "comps" && !compsUI)
        import("@hm/builder/componentstab")
          .then((m) => (compsUI ??= m.mountComponents($(root, "[data-hm-bs-comps]"), { items: () => (reuse ? paletteExtra(reuse, boot.entity).filter((i) => i.kind === "block") : []), onInsert: insertFrom, announce })))
          .catch(() => warn(tx(bsT(), "admin.js.bs_components_tab_failed", "The Components tab did not load. Reload the page.")));
      if (dock.stacked() && ["nav", "add", "comps", "pages"].includes(root.dataset.hmBsTab)) dock.show(name); // the tab inside the sheet follows the dock
    },
    { onActive: () => !dock.stacked() && panes.toggle("nav") }, // the selected rail tab hides or shows the panel
  );
  $$(root, "[data-hm-bs-hide]").forEach((b) =>
    b.addEventListener("click", () => {
      panes.toggle(b.dataset.hmBsHide, false);
      $(root, '[data-hm-bs-ltab][aria-selected="true"]')?.focus();
    }),
  );
  $(root, "[data-hm-bs-addbtn]")?.addEventListener("click", () => dispatch("palette"));
  // The reuse UI is a lazy chunk, mounted on arrival; the palette's groups come from reusecore.js.
  let reuseUI = null;
  const RELOAD_REUSE = tx(bsT(), "admin.js.bs_reuse_failed", "Templates and components did not load. Reload the page.");
  const reuseReady = reuse
    ? import("@hm/builder/reuse")
        .then((m) => {
          reuseUI = m.mountReuse($(root, "[data-hm-bs-reuse]"), { reuse, kinds: boot.kinds, csrf, getDoc: () => st.doc, getSelected: () => selected, run: (ops, o) => run(ops, o), select: (id) => select(id), announce, repaint: () => (palette?.repaint(), compsUI?.repaint()) });
          reuseUI.refresh();
          return reuseUI;
        })
        .catch((err) => {
          console.error("hatamoto builder: reuse", err);
          $(root, "[data-hm-bs-reuse]").append(h("p", { class: "hm-muted hm-bs-reuse__s", role: "alert", text: RELOAD_REUSE }));
          return null;
        })
    : null;
  // Dragging is a lazy chunk (drag.js): bound as soon as it arrives, a moment after first paint.
  let drag = null;
  let dragSrc = null;
  let paletteBound = false;
  const bindPaletteDrag = () => {
    if (!drag || !palette || paletteBound) return;
    paletteBound = true;
    dragSrc(palette.el, { pick: palette.pick, start: drag.start });
  };
  let handleDown = null; // {e, spec}: a move-handle press waiting for the chunk
  for (const type of ["pointerup", "pointercancel"]) document.addEventListener(type, () => (handleDown = null), true);
  import("@hm/builder/drag")
    .then(({ createDrag, dragSource }) => {
      drag = createDrag({ canvas, getDoc: () => st.doc, scroller: canvasEl, onDrop: (target, spec) => drop(target, spec) });
      if (handleDown) {
        const { e, spec } = handleDown;
        handleDown = null;
        drag.start(e, spec);
      }
      dragSrc = dragSource;
      bindPaletteDrag();
      dragSource($(root, "[data-hm-bs-tree]"), {
        pick: (e) => {
          const row = e.target.closest?.("input, [data-field], [data-hm-bs-eye], [data-hm-bs-more], [data-hm-bs-gap]") ? null : e.target.closest?.("[data-id]"); // the hover controls are clicks, not drag handles
          if (row && selection.size > 1) return warn(tx(bsT(), "admin.js.bs_drag_one", "Drag one element at a time")), null;
          return row ? () => ({ id: row.dataset.id }) : null;
        },
        start: drag.start,
      });
    })
    .catch((err) => {
      console.error("hatamoto builder: drag", err);
      warn(tx(bsT(), "admin.js.bs_drag_failed", "Dragging did not load. Reload the page."));
    });

  // The inline style preview needs the style table; until it loads (or for a value it
  // does not allow) the plan asks for a full reload instead.
  fetch(boot.urls.stylespec, { credentials: "same-origin" })
    .then((r) => (r.ok ? r.json() : null))
    .then((t) => {
      styleTable = t;
      inspector.draw();
    })
    .catch(() => {});
  // The library picker lives in content.js (a lazy chunk). Until it has loaded, a click on a picker
  // opener (Image field, rich-text toolbar) is held back, the chunk fetched, the click replayed.
  const loadContent = lazy(() => import("@hm/content"));
  let contentLoaded = false;
  document.addEventListener(
    "click",
    (evt) => {
      const opener = evt.target.closest?.("[data-hm-media-picker]");
      if (!opener || contentLoaded) return;
      evt.preventDefault();
      evt.stopImmediatePropagation();
      loadContent()
        .then(() => {
          contentLoaded = true;
          opener.click();
        })
        .catch((err) => console.error("hatamoto builder: media picker", err));
    },
    true,
  );
  idle(inspector.prefetch); // the Style chunk, after first paint (import(), never modulepreload)
  idle(() => designOps().catch(() => {}));
  idle(() => labelChunk().catch(() => {}));
  idle(() => fieldJump().catch(() => {})); // a theme section's text typed on the canvas goes through it: ready before the first key
  idle(() => clipChunk().catch(() => {}));
  idle(() => sheetChunk().catch(() => {})); // the shortcut sheet, so "?" opens it at once
  idle(() => commandChunk().then(paletteChunk).catch(() => {})); // + the Insert tab
  idle(() => import("@hm/builder/fields").then((m) => m.prefetch()).catch(() => {})); // the section-form chunks (editor kit, repeater, content), likewise
  const decls = (_node, bp, key, value) => {
    const entry = styleTable?.find((e) => e.key === key);
    if (!entry) return null;
    if (bp.includes(":")) return []; // a state: inline values would paint it on Normal; the canvas-only force selectors in the server's css show it
    if (bp !== "base" && bp !== device) return []; // no visible effect at this width: the server's css alone settles it
    return styleDecls(entry, value); // settle keys give []: only the server's css message shows them
  };

  const renderer = createRenderer({
    urls: boot.urls,
    csrf,
    canvas,
    getDoc: () => st.doc,
    decls,
    onError: (msg, err) => {
      console.error("hatamoto builder:", msg, err);
      preview.fail();
    },
  });

  let seoDrawer = null; // the SEO drawer once mounted
  let seoBadge = null; // the score on the SEO button, once the builder is idle
  let seoState = null; // the drawer's values once a field was edited; null keeps the stored ones out of every save
  const saver = createSaver({
    urls: boot.urls,
    csrf,
    boot,
    getDoc: () => st.doc,
    getName: () => nameInput?.value ?? boot.name,
    getSEO: () => seoState,
    onAdopt: (doc) => {
      st = createStore(doc); // the server's sanitiser changed the doc: it is the truth, history restarts
      clipboard.clear();
      select(null);
      renderer.stage();
      paintTools();
    },
    onState: (q) => {
      say.textContent = stateLine(q, { draft: saver.draft, status });
      say.title = say.textContent; // the bar may cut the line short with an ellipsis
      savestate.title = q.state === "saved" ? savedTime(hmTime(new Date())) : "";
      savestate.dataset.short = shortLine(q, status); // the phone bar shows this, not the full line
      savestate.dataset.state = SAVE_STATE[q.state] ?? "saved";
      if (updateBtn && status !== "Draft") {
        const open = status ? updateState(q, { status, dirty: saver.dirty }).unpublished : q.state !== "saved" && saver.dirty;
        updateBtn.toggleAttribute("data-hm-bs-dirty", open);
        if (open) updateBtn.setAttribute("aria-label", status ? tx(bsT(), "admin.js.bs_update_unpublished", "{name}, unpublished changes", { name: updateName }) : tx(bsT(), "admin.js.bs_update_unsaved", "{name}, unsaved changes", { name: updateName }));
        else updateBtn.removeAttribute("aria-label");
      }
      if (q.state === "conflict") showConflict(q.conflict?.message);
      else if (q.state === "error" || q.state === "stopped") {
        showSaveProblem(stateLine(q, { draft: saver.draft }));
        if (q.code === "invalid_canonical") seoDrawer?.showFieldError("canonical", q.message, { focus: !q.auto }); // only an explicit save may pull the person into the drawer
      }
      else if (q.state === "saved") {
        seoBadge?.refresh();
        clearBanner("problem", "conflict", "recovery", "note"); // a saved page has no use for an old browser copy: a late Restore would wipe this session
      }
    },
  });

  // Banners float over the canvas; each kind (problem, conflict, recovery, note) is shown once.
  function putBanner(kind, node) {
    clearBanner(kind);
    node.dataset.banner = kind;
    banner.append(node);
  }
  const clearBanner = (...kinds) => kinds.forEach((k) => banner.querySelector(`[data-banner="${k}"]`)?.remove());
  // The bar's short state can't hold a reason on a phone; show it in full where it is always visible.
  function showSaveProblem(text) {
    putBanner("problem", h("div", { class: "hm-flash hm-flash--error", role: "alert", text }));
  }

  // The conflict and recovery banners are a lazy chunk; if it cannot load, the plain problem line shows.
  const banners = lazy(() => import("@hm/builder/banners"));
  idle(() => banners().catch(() => {})); // so the conflict banner appears in the same tick as the status chip
  function showConflict(message) {
    clearBanner("problem");
    banners()
      .then((m) => m.conflict(banner, saver, { versionsUrl: boot.urls.versions }))
      .catch(() => showSaveProblem(message || tx(bsT(), "admin.js.bs_conflict_reload", "This page was changed somewhere else. Reload the page.")));
  }

  // A note (not published, slug taken) stays until it is dismissed or the next save; plain text if the chunk cannot load.
  const showNote = (text) => banners().then((m) => m.note(banner, text)).catch(() => putBanner("note", h("div", { class: "hm-flash hm-flash--info", role: "status", text })));

  function offerRecovery() {
    const found = saver.restorable();
    if (!found) return;
    const restore = () => {
      try {
        st = createStore(JSON.parse(found.copy.content));
        clipboard.clear();
      } catch {
        return false;
      }
      if (nameInput && found.copy.name) nameInput.value = found.copy.name;
      select(null);
      renderer.stage();
      paintTools();
      saver.changed();
      return true;
    };
    banners().then((m) => m.recovery(banner, saver, found, restore)).catch(() => {});
  }

  function paintTools() {
    if (undoBtn) undoBtn.disabled = !canUndo(st);
    if (redoBtn) redoBtn.disabled = !canRedo(st);
    for (const id of selection) if (!find(st.doc, id)) selection.delete(id);
    if (selected && !find(st.doc, selected)) select(null);
    if (startUI && st.doc.nodes.length) (startUI.destroy(), (startUI = null)); // content arrived by any route (insert, restore, undo, paste): the panel must not cover it
    tree.draw();
    inspector.refresh();
    reuseUI?.refresh();
    historyUI?.refresh();
  }

  function afterChange(before, opts) {
    renderer.commit(before, st.doc, st.applied, opts);
    saver.changed();
    paintTools();
  }

  /** Applies ops as one history entry; an invalid op is refused with its reason. */
  function run(ops, commitOpts = {}, syncOpts = {}) {
    const before = st.doc;
    try {
      const { label } = commitOpts;
      st = commit(st, ops, relabel?.isGeneric(label) ? { ...commitOpts, label: relabel.derive(ops, before, { kindName, label }) } : commitOpts);
    } catch (err) {
      say.textContent = err.message;
      savestate.dataset.state = "error";
      savestate.dataset.short = tx(bsT(), "admin.js.bs_problem", "Problem");
      return false;
    }
    afterChange(before, syncOpts);
    // Only a person's own commit is a first insert; undoing a delete (step) re-inserts but is not one.
    if (!inserted && ops.some((o) => o.op === "insert")) (inserted = true), hints?.done();
    return true;
  }

  function step(fn) {
    const before = st.doc;
    const next = fn(st);
    if (next.applied.length === 0) return;
    st = next;
    afterChange(before, {});
  }

  let historyUI = null; // the open history panel
  let startUI = null; // the start panel, while the page is empty
  let hints = null; // the one-time hints
  let inserted = false; // a first insert has been made: the start panel and hints are done
  const doUndo = () => step(undo);
  const doRedo = () => step(redo);

  /** Adds a layout at pos ({parent, index}); with an anchor a picker opens first (layouts, "Choose an element...", "Insert a ready-made section..."). */
  function addAt(pos, anchor) {
    const add = (node, name) => {
      if (!run([{ op: "insert", parent: pos.parent, index: pos.index, node }], { label: addLabel(pos, name) })) return;
      select(node.id);
      announce(tx(bsT(), "admin.js.bs_inserted_at", "Inserted {name} at position {n}", { name, n: pos.index + 1 }));
    };
    pickChunk()
      .then((P) =>
        P.openPicker({
          anchor,
          restore: () => tree.focus(),
          onPick: (l) => add(l.make(), l.name),
          onChoose: (r) => {
            addTarget = pos; // the next insert from the Insert tab goes here
            announce(r.mode === "pattern" ? tx(bsT(), "admin.js.bs_choose_section_at", "Choose a ready-made section to insert at position {n}", { n: pos.index + 1 }) : tx(bsT(), "admin.js.bs_choose_element_at", "Choose an element to insert at position {n}", { n: pos.index + 1 }));
            showAdd(r.mode === "pattern");
          },
        }),
      )
      .catch(() => warn(tx(bsT(), "admin.js.bs_layout_failed", "The layout picker did not load. Reload the page.")));
  }

  /** keepOpen (Shift+Enter in the Insert tab): the search keeps the focus and the filter, ready for the next one. */
  function insertItem(item, pos, { keepOpen = false } = {}) {
    const node = makeNode(item, boot.kinds);
    const wasEmpty = !st.doc.nodes.length;
    const at = pos ?? insertPoint(st.doc, selected, boot.kinds);
    if (!run([{ op: "insert", parent: at.parent, index: at.index, node }], { label: "Insert" })) return false;
    if (item.kind === "component" && !keepOpen) inspector.openContent(node.id); // a theme section: Content tab, first field focused
    select(node.id);
    settle(keepOpen, wasEmpty);
    announce(tx(bsT(), "admin.js.bs_inserted_to", "Inserted {name} to {position}", { name: label(node.id), position: position(node.id) }));
    return true;
  }

  // wasEmpty: the page had no content before this insert. Its first content shows in Layers, which an empty page hid
  // behind the Insert tab.
  function settle(keepOpen, wasEmpty = false) {
    if (keepOpen) return palette?.open();
    palette?.reset();
    if (wasEmpty) leftTabs.pick("nav");
    tree.draw(true);
  }

  async function insertReuse(item, pos, { keepOpen = false } = {}) {
    let nodes;
    try {
      const ui = reuseUI ?? (await reuseReady);
      if (!ui) return announce(RELOAD_REUSE), false;
      nodes = await ui.nodes(item);
    } catch (err) {
      reuseUI?.say(err.message);
      return announce(err.message), false;
    }
    const wasEmpty = !st.doc.nodes.length;
    if (!run(pos ? insertAll(pos.parent, pos.index, nodes) : insertOps(st.doc, selected, nodes, boot.kinds), { label: tx(bsT(), "admin.js.bs_hl_insert", "Insert {name}", { name: item.name }) })) return false;
    select(nodes[0].id);
    settle(keepOpen, wasEmpty);
    announce(tx(bsT(), "admin.js.bs_inserted", "Inserted {name}", { name: item.name }));
    return true;
  }

  function drop(target, spec) {
    if (spec.id) {
      const at = locate(st.doc, spec.id);
      if (!at || (at.parentId === target.parent && at.index === target.index)) return;
      if (run([target.op], { label: "Move" })) {
        select(spec.id);
        announce(tx(bsT(), "admin.js.bs_moved_to", "Moved {name} to {position}", { name: label(spec.id), position: position(spec.id) }));
      }
    } else if (run([target.op], { label: "Insert" })) {
      palette?.used(spec.key); // a dragged item counts for Recent too
      if (spec.node.t === "component") inspector.openContent(spec.node.id);
      select(spec.node.id);
      announce(tx(bsT(), "admin.js.bs_inserted_to", "Inserted {name} to {position}", { name: label(spec.node.id), position: position(spec.node.id) }));
    }
  }

  // The frame names a section or component by its section key, anything else by node id.
  function frameRef(n, l) {
    const sel = n && ((!l.parent && v1Shaped(n)) || n.t === "component") ? "section" : "node";
    return { sel, key: n && sel === "section" && n.t !== "component" ? n.c[0].id : n?.id };
  }

  /** Selects id; Ctrl/Cmd toggles, Shift extends the sibling range (clipops chunk). */
  function select(id, fromCanvas = false, mods = {}, scroll = !fromCanvas, field = null) {
    addTarget = null;
    const known = id && find(st.doc, id);
    const user = fromCanvas || !!mods.pick; // a person's own pick, not an insert or an undo selecting something
    if (known && (mods.shift || mods.ctrl)) return loadClip().then((C) => C && choose(C.pickSelection(st.doc, selection, anchor, id, mods), fromCanvas, scroll, user));
    choose(known ? { selection: new Set([id]), primary: id, anchor: id } : { selection: new Set(), primary: null, anchor: null }, fromCanvas, scroll, user, known ? field : null);
  }

  /** The frame message for a selected field: its section and the data-hm-field paths that make it up (the key, then its aliases). */
  function fieldRef({ componentId, key }) {
    const comp = find(st.doc, componentId);
    const def = boot.sections?.find((x) => x.type === comp?.p?.type)?.fields?.find((f) => f.key === key);
    return { sel: "section", key: componentId, paths: [key, ...(def?.alias ?? [])].slice(0, 6) };
  }

  // scroll: bring the node into view in the frame; off when the pointer is already on it.
  function choose(r, fromCanvas = false, scroll = !fromCanvas, userPick = false, field = null) {
    const was = selection.size;
    selectedField = field; // every other way of selecting passes none, which clears it
    selection = r.selection;
    if (userPick || r.primary !== selected) quiet = false;
    selected = r.primary;
    anchor = r.anchor;
    if (was > 1 || selection.size > 1) inspector.draw();
    if (selected) tree.reveal(selected);
    tree.draw();
    if (!fromCanvas || was > 1 || selection.size > 1) {
      const n = selected && find(st.doc, selected);
      const l = n && locate(st.doc, selected);
      const { sel, key } = frameRef(n, l);
      canvas.setSelectedNode(selected && key, { sel, scroll });
    }
    canvas.setSelectedField(selectedField && fieldRef(selectedField));
    inspector.show();
    if (shouldOpenInspector({ stacked: dock.stacked(), selected, userPick })) dock.pick("insp");
    reuseUI?.refresh();
    for (const cb of selectCbs) cb(selected, { fromCanvas });
  }

  const position = (id) => {
    const at = locate(st.doc, id);
    return at ? tx(bsT(), "admin.js.bs_position", "position {n} of {total}", { n: at.index + 1, total: siblings(st.doc, at.parentId).length }) : "";
  };

  /** The clipops chunk, or null after announcing that it did not load. */
  const loadClip = () =>
    clipChunk().catch((err) => {
      console.error("hatamoto builder: clipops", err);
      warn(tx(bsT(), "admin.js.bs_clip_failed", "Copy, paste and multi-select actions did not load. Reload the page."));
      return null;
    });

  /** Runs a clipops bulk function on the selection; the chunk loads on first use. */
  const bulk = (fn, opts) =>
    loadClip().then((C) => C?.[fn]({ doc: st.doc, run, select: (id) => select(id), selectAll: (ids) => choose({ selection: new Set(ids), primary: ids[ids.length - 1], anchor: ids[0] }), announce, refuse: warn, selected, kinds: boot.kinds, csrf, url: boot.urls.paste }, [...selection], opts));

  function removeSelected() {
    const note = fieldGuard("remove", selectedField);
    if (note) return announce(note);
    if (selection.size > 1) return bulk("removeMany");
    const target = selectionInfo(st.doc, selected)?.subject ?? selected; // a collapsed section selected as its component goes whole (as Move does), never leaving an empty shell
    const at = locate(st.doc, target);
    if (!at) return;
    const sib = siblings(st.doc, at.parentId);
    const next = sib[at.index + 1] ?? sib[at.index - 1] ?? at.parent;
    const name = label(target);
    if (run([{ op: "remove", id: target }], { label: "Delete" })) {
      select(next ? next.id : null);
      announce(tx(bsT(), "admin.js.bs_deleted", "Deleted {name}.", { name }));
    }
  }

  function duplicateSelected() {
    if (selection.size > 1) return bulk("duplicateMany");
    const target = selectionInfo(st.doc, selected)?.subject ?? selected;
    const ops = duplicateOps(st.doc, target);
    if (run(ops, { label: "Duplicate" })) {
      select(ops[0].node.id);
      announce(tx(bsT(), "admin.js.bs_duplicated", "Duplicated {name}", { name: label(target) }));
    }
  }

  /** Opens the actions menu for id at a page point (an element outside the selection becomes the selection). */
  function showMenu(id, x, y, fromCanvas = false) {
    if (!selection.has(id)) select(id, false, {}, !fromCanvas); // the pointer is on it: do not scroll the pane away
    menuChunk()
      .then((M) => M.openMenu({ items: M.menuItems({ doc: st.doc, selection: [...selection], selected, kinds: boot.kinds, reuse: !!reuse, device }), x, y, onPick: (action) => dispatch(action, fromCanvas), restore: () => tree.focus() }))
      .catch(() => warn(tx(bsT(), "admin.js.bs_menu_failed", "The menu did not load. Reload the page.")));
  }

  /** The designops chunk, or null after announcing that it did not load. */
  const loadDesignOps = () =>
    designOps().catch((err) => {
      console.error("hatamoto builder: designops", err);
      warn(tx(bsT(), "admin.js.bs_style_clip_failed", "Copy and paste style did not load. Reload the page."));
      return null;
    });

  async function copySelected() {
    const id = selected; // the element the key was pressed on, whatever is selected when the chunk arrives
    const D = await loadDesignOps(); // the copy / paste builders are a lazy chunk (designops.js), prefetched when idle
    const n = D && id && find(st.doc, id);
    if (!n) return;
    D.copyStyle(n);
    announce(tx(bsT(), "admin.js.bs_copied_style", "Copied the style of {name}", { name: label(id) }));
  }

  async function pasteSelected() {
    const id = selected;
    const D = await loadDesignOps();
    const n = D && id && find(st.doc, id);
    if (!n) return;
    if (!clipboard.has()) return announce(tx(bsT(), "admin.js.bs_copy_style_first", "Copy a style first"));
    const parent = locate(st.doc, id)?.parent;
    const parentHover = takesParentHover(parent);
    const ops = D.pasteOps(n, st.doc, { parentHover });
    if (!ops.length) return announce(tx(bsT(), "admin.js.bs_nothing_to_paste", "Nothing to paste here"));
    if (!run(ops, { label: tx(bsT(), "admin.js.bs_hl_paste_style", "Paste style") })) return;
    announce(!parentHover && clipboard.hasParentHover() ? tx(bsT(), "admin.js.bs_pasted_style_no_hover", "Pasted the style onto {name}, minus Parent hover", { name: label(id) }) : tx(bsT(), "admin.js.bs_pasted_style", "Pasted the style onto {name}", { name: label(id) }));
  }

  /** The restore dialog (noderestore.js, lazy): the versions that held id, put back as one commit. */
  function restoreNode(id) {
    if (!id || !boot.urls.nodeVersions) return;
    import("@hm/builder/noderestore")
      .then((M) => M.openRestore({ id, doc: () => st.doc, url: `${boot.urls.nodeVersions}?node=${encodeURIComponent(id)}`, kindName, label, commit: (ops, o) => run(ops, o), announce, returnFocus: (nid) => requestAnimationFrame(() => root.querySelector(`[data-hm-bs-tree] [role="treeitem"][data-id="${nid}"]`)?.focus()) }))
      .catch(() => warn(tx(bsT(), "admin.js.bs_restore_failed", "The restore dialog did not load. Reload the page.")));
  }

  /** Hides or shows id on the device (the whole selection on a multi-selection). */
  async function toggleHide(picked) {
    const id = hideTarget(st.doc, picked, device) ?? picked; // a collapsed section row: its container, or its component when only that is hidden
    const M = await showOnChunk().catch(() => {
      warn(tx(bsT(), "admin.js.bs_showhide_failed", "Show and hide did not load. Reload the page."));
      return null;
    });
    const n = M && find(st.doc, id);
    if (!n) return;
    const on = !hiddenAt(n, device);
    const ids = selection.size > 1 && (selection.has(id) || selection.has(picked)) ? flat(st.doc).filter((x) => selection.has(x.id)) : [n];
    const ops = ids.flatMap((x) => M.showOnWrites(x, device, !on, boot.kinds.find((k) => k.kind === x.t)?.display).map(({ bp, key, value }) => ({ op: "setStyle", id: x.id, bp, key, value })));
    const dev = { device: BP_NAME[device] };
    const label =
      ids.length > 1
        ? on
          ? txn(bsT(), "admin.js.bs_hl_hide_n", ids.length, "Hide {n} elements on {device}", "Hide {n} element on {device}", dev)
          : txn(bsT(), "admin.js.bs_hl_show_n", ids.length, "Show {n} elements on {device}", "Show {n} element on {device}", dev)
        : on
          ? tx(bsT(), "admin.js.bs_hl_hide", "Hide {name} on {device}", { name: kindName(n.t), ...dev })
          : tx(bsT(), "admin.js.bs_hl_show", "Show {name} on {device}", { name: kindName(n.t), ...dev });
    if (run(ops, { label })) {
      const where = BP_NAME[device];
      announce(
        ids.length > 1
          ? on
            ? txn(bsT(), "admin.js.bs_n_hidden_on", ids.length, "{n} elements hidden on {device}", "{n} element hidden on {device}", { device: where })
            : txn(bsT(), "admin.js.bs_n_shown_on", ids.length, "{n} elements shown on {device}", "{n} element shown on {device}", { device: where })
          : on
            ? tx(bsT(), "admin.js.bs_hidden_on", "{name} hidden on {device}", { name: label(id), device: where })
            : tx(bsT(), "admin.js.bs_shown_on", "{name} shown on {device}", { name: label(id), device: where }),
      );
    }
  }

  function moveSelected(action) {
    const op = moveOp(st.doc, selectionInfo(st.doc, selected)?.subject ?? selected, action, boot.kinds); // a collapsed section moves whole
    if (!op) return announce(tx(bsT(), "admin.js.bs_cannot_move", "It cannot move further that way"));
    if (run([op], { label: "Move" })) {
      announce(op.parent && (action === "indent" || action === "outdent") ? tx(bsT(), "admin.js.bs_moved_into", "Moved {name} into {parent} to {position}", { name: label(selected), parent: label(op.parent), position: position(selected) }) : tx(bsT(), "admin.js.bs_moved_to", "Moved {name} to {position}", { name: label(selected), position: position(selected) }));
    }
  }

  let cmdk = null;
  function showAdd(patterns = false) {
    panes.toggle("nav", true);
    leftTabs.pick("add");
    phonePane("add");
    return openPalette(patterns);
  }

  /** "/": section cards at the selection (the Insert tab on a phone or with nothing selected); a pick lands after the selected section. */
  function openSlash() {
    if (dock.stacked() || !selected) return showAdd();
    addTarget = null; // a pending "+" spot must not redirect this pick
    const pick = $(canvasEl, "[data-hm-pe-outline]:not(.hm-pe__outline--member):not(.hm-pe__outline--field)") ?? canvasEl;
    const items = itemsOf(boot.kinds, boot.sections, { slot: !!reuse && wantsSlot(reuse) })
      .concat(reuse ? paletteExtra(reuse, boot.entity) : [])
      .filter(isSectionItem);
    if (!items.length) return showAdd(); // nothing to list here: the Insert tab says why
    slashChunk()
      .then((M) => M.openSlashPopover({ anchorRect: pick.getBoundingClientRect(), items, onPick: (item) => insertFrom(item, {}), restore: () => tree.focus() }))
      .catch(() => warn(tx(bsT(), "admin.js.bs_sections_failed", "The section list did not load. Reload the page.")));
  }

  /** A command picked in the palette: the same actions as the buttons and keys. */
  function runCommand(id) {
    if (id.startsWith("device-")) return $(bar, `[data-hm-bs-device="${id.slice(7)}"]`)?.click();
    if (id === "sitestyles") return $(bar, "[data-hm-bs-sitestyles]")?.click();
    if (id === "preview") return openPreview();
    dispatch(id);
  }

  /** Preview, for the button, its narrow-width proxy and the palette. A draft is saved, then opened by a 1-hour
   * preview link; a published page is never saved: clean opens the live page, unsaved edits are rendered as posted. */
  let previewing = false; // a second trigger while the first runs would save twice and rotate the link under it
  async function openPreview() {
    const u = boot.urls;
    if (u.previewLink) {
      if (previewing) return;
      const w = window.open("about:blank", "_blank"); // before any await: a popup needs the click
      if (!w) return warn(tx(bsT(), "admin.js.bs_popup_blocked", "The browser blocked the preview tab. Allow pop-ups for this site."));
      w.opener = null;
      previewing = true;
      try {
        if (saver.dirty || saver.q.state === "saving") {
          const res = await saver.save("save");
          if (res.conflict) return w.close(); // the status line already shows the conflict
          if (res.ok && res.status === "pending_review") {
            // held for review: the stored page is unchanged, so do what Save does
            w.close();
            if (res.note) rememberNote(noteKey, res.note);
            return location.reload();
          }
          if (!res.ok) throw new Error(res.message || tx(bsT(), "admin.js.bs_preview_save_first", "Save the draft first: the preview shows the saved draft."));
          if (res.note) showNote(res.note);
        }
        const r = await fetch(u.previewLink, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() }, body: "{}" });
        const out = await r.json().catch(() => ({}));
        if (!r.ok || !out.url) throw new Error(out.error || tx(bsT(), "admin.js.bs_preview_open_failed", "The preview could not be opened."));
        w.location.href = out.url;
      } catch (err) {
        w.close();
        warn(err.message);
      } finally {
        previewing = false;
      }
      return;
    }
    if (!u.view) return;
    if (!saver.dirty || !u.preview) return void window.open(u.view, "_blank", "noopener");
    const field = (name, value) => h("input", { type: "hidden", name, value });
    const f = h("form", { method: "post", action: u.preview, target: "_blank", hidden: "" }, field("_csrf", csrf()), field("doc", JSON.stringify(st.doc)), field("name", nameInput?.value ?? boot.name));
    document.body.append(f);
    f.submit();
    f.remove();
  }
  $(bar, "[data-hm-bs-preview]")?.addEventListener("click", (e) => {
    if (e.currentTarget.getAttribute("aria-disabled") === "true") return;
    e.preventDefault();
    openPreview();
  });

  function dispatch(action, fromCanvas = false) {
    switch (action) {
      case "save":
        return saveNow("save");
      case "undo":
        doUndo();
        return announce(tx(bsT(), "admin.js.bs_undone", "Undone"));
      case "redo":
        doRedo();
        return announce(tx(bsT(), "admin.js.bs_redone", "Redone"));
      case "duplicate":
        return duplicateSelected();
      case "history":
        if (historyUI) return historyUI.close();
        return historyChunk()
          .then((M) => {
            historyBtn?.setAttribute("aria-expanded", "true");
            historyUI = M.openHistory({ anchor: historyBtn, getStore: () => st, onJump: (n) => step((s) => jump(s, n)), onClose: () => (historyUI = null, historyBtn?.setAttribute("aria-expanded", "false")) });
          })
          .catch(() => warn(tx(bsT(), "admin.js.bs_history_failed", "The history did not load. Reload the page.")));
      case "menu": {
        const r = tree.rect(selected) ?? canvasEl.getBoundingClientRect();
        return showMenu(selected, r.left + 24, r.bottom);
      }
      case "addafter": {
        // the More menu's entry: the layout picker at the position right after the selection
        const l = selected && locate(st.doc, selectionInfo(st.doc, selected)?.subject ?? selected);
        return l && addAt({ parent: l.parentId, index: l.index + 1 }, canvasEl);
      }
      case "pasteinside":
        return bulk("paste", { inside: true });
      case "savetpl":
      case "mkcomp":
      case "mkblock":
        panes.toggle("nav", true);
        return reuseUI?.open(action === "savetpl" ? "tpl-sel" : "blk");
      case "copystyle":
        return copySelected();
      case "pastestyle":
        return pasteSelected();
      case "restore":
        return restoreNode(selected);
      case "remove":
        return removeSelected();
      case "togglehide":
        return toggleHide(selected); // resolved like the Navigator row: a section hides whole, or its component when only that is hidden
      case "togglenav":
        return dock.stacked() ? dock.toggle("nav") : panes.toggle("nav");
      case "toggleinspector":
        return dock.stacked() ? dock.toggle("insp") : panes.toggle("insp");
      case "inspect":
        panes.toggle("insp", true);
        phonePane("insp");
        return inspector.focus();
      case "commandk":
        return commandChunk()
          .then((m) => (cmdk ??= m.createCommandK({ getItems: () => [...itemsOf(boot.kinds, boot.sections, { slot: !!reuse && wantsSlot(reuse) }), ...(reuse ? paletteExtra(reuse, boot.entity) : [])], canStyle: !!boot.canStyle, preview: !!(boot.urls.view || boot.urls.previewLink), user: boot.user ?? "", onInsert: insertFrom, onRun: runCommand, announce })).open())
          .catch(() => warn(tx(bsT(), "admin.js.bs_cmdk_failed", "The command palette did not load. Reload the page.")));
      case "palette":
        return showAdd();
      case "slash":
        return openSlash();
      case "edittext": {
        const n = selected && find(st.doc, selected);
        if (!ownsText(n)) return; // only the element's own text, as Enter in the frame (never a descendant's)
        const { sel, key } = frameRef(n, locate(st.doc, selected));
        return canvas.edit(key, sel);
      }
      case "sheet":
        return sheetChunk()
          .then((m) => (sheet ??= m.createSheet()).open())
          .catch((err) => announce(tx(bsT(), "admin.js.bs_sheet_failed", "The shortcut list did not load. Reload the page. {error}", { error: err.message })));
      case "moveup":
      case "movedown":
      case "outdent":
      case "indent":
        return moveSelected(action);
      case "parent":
        return select(escapeTarget(st.doc, selected, selectedField));
      case "prevsection":
      case "nextsection":
        return select(stepSection(st.doc, selected, action === "prevsection" ? -1 : 1));
      case "enter": {
        const n = selected && find(st.doc, selected);
        return ownsText(n) ? dispatch("edittext") : select(firstChildOf(st.doc, selected));
      }
      case "rename":
        panes.toggle("nav", true); // the name is typed into the structure row
        leftTabs.pick("nav");
        phonePane("nav"); // on a phone the dock opens the pane
        // a canvas pick names the whole v1 section; in the tree the focused row is renamed
        return tree.rename(fromCanvas ? moveSubject(st.doc, selected) : selected);
      default:
        if (fieldGuard(action, selectedField)) announce(fieldGuard(action, selectedField));
        else if (CLIP[action]) bulk(CLIP[action]);
        else tree.act(action);
    }
  }

  /** Whether a page or canvas key would change anything now: a key that would do nothing is left to the browser. */
  function acts(action) {
    const n = selected && find(st.doc, selected);
    switch (action) {
      case "parent":
        return (!!selectedField || !!parentOf(st.doc, selected)) && !document.querySelector(":popover-open, dialog[open]");
      case "prevsection":
      case "nextsection":
        return !!stepSection(st.doc, selected, action === "prevsection" ? -1 : 1);
      case "enter":
        return ownsText(n) || !!firstChildOf(st.doc, selected);
      case "moveup":
      case "movedown":
        return !!moveOp(st.doc, selectionInfo(st.doc, selected)?.subject ?? selected, action, boot.kinds);
      default:
        return true;
    }
  }

  /** Runs a keyed action; false (nothing done) for a no-op. The device keys are the top bar's own buttons. */
  function perform(action, fromCanvas, inTree = false) {
    // In the Navigator a refused move still runs, so moveSelected announces why nothing moved.
    if (!acts(action) && !(inTree && (action === "moveup" || action === "movedown"))) return false;
    if (action.startsWith("device-")) runCommand(action);
    else dispatch(action, fromCanvas);
    return true;
  }

  // Keys from the canvas frame arrive as the bridge's {key, shift} plus optional alt and mod. An absent mod is the
  // older frame: every key but Delete is a Ctrl chord; mod:false marks a plain key (never a Ctrl chord).
  function keyAction(key, shift, c = {}) {
    const mod = c.mod ?? key !== "Delete";
    const e = { key, ctrlKey: mod, shiftKey: shift, altKey: !!c.alt };
    if (key === "Escape") quiet = false;
    const action = resolveKey(e, { free: true, selected: !!selected, quiet });
    if (action) perform(action, true);
  }

  // Typing on a selected heading, text or button (its Layers row or the page has the focus) types into it on the canvas: the edit
  // starts with the caret at the end and the key typed there. Single-key shortcuts (A, H, digits, Backspace aside) stay for everything else.
  const PRINTABLE = /^(?:[^\u0000-\u001f\u007f\uD800-\uDFFF]|[\uD800-\uDBFF][\uDC00-\uDFFF])$/;
  function typeStart(e, ctx) {
    if (e.defaultPrevented || ctx.text || ctx.control || !(ctx.free || ctx.tree) || e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return false;
    if (typeof e.key !== "string" || !PRINTABLE.test(e.key) || e.key === "/" || e.key === "?" || selection.size > 1) return false;
    const n = selected && find(st.doc, selected);
    if (!ownsText(n)) return false;
    const { sel, key } = frameRef(n, locate(st.doc, selected));
    if (!canvas.edit(key, sel, { caret: "end", text: e.key })) return false;
    e.preventDefault();
    quiet = false;
    return true;
  }

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") quiet = false;
    const t = e.target;
    const tr = !!t.closest?.("[data-hm-bs-tree]");
    const ctx = {
      text: !!t.closest?.("input, textarea, select, [contenteditable]"),
      tree: tr,
      free: tr || t === document.body || !!t.closest?.("[data-hm-bs-canvas]"),
      control: !!t.closest?.("button, a, summary, [role=button], [role=tab], [role=menuitem]"),
      selected: !!selected,
      quiet,
      range: !!getSelection()?.toString(),
    };
    if (typeStart(e, ctx)) return;
    const action = resolveKey(e, ctx);
    if (!action || (action === "parent" && e.defaultPrevented)) return;
    if (perform(action, false, tr)) e.preventDefault();
  });

  const noteKey = `hm-builder-note:${boot.entity}`;
  // The publish note crosses the reload in session storage; read it as short plain text or not at all.
  const rememberNote = (key, note) => {
    try {
      sessionStorage.setItem(key, note);
    } catch {
      /* storage blocked: the note is not shown after the reload */
    }
  };
  const takeNote = (key) => {
    try {
      const v = sessionStorage.getItem(key);
      sessionStorage.removeItem(key);
      return typeof v === "string" && v.length <= 300 ? v : "";
    } catch {
      return "";
    }
  };

  async function saveNow(op) {
    const res = await saver.save(op);
    if (!res.ok) return;
    if ((op === "publish" && res.status === "published") || res.status === "pending_review") {
      // the page reloads (published, or waiting for review): carry the note (slug taken) across
      if (res.note) rememberNote(noteKey, res.note);
      return location.reload();
    }
    // saved, but the server says something the person should know (not published, slug taken)
    if (res.note) showNote(res.note);
  }

  $(bar, "[data-hm-bs-keys]")?.addEventListener("click", (e) => {
    e.currentTarget.closest("[popover]")?.hidePopover?.(); // the menu closes first and hands focus back to ⋯, so the sheet returns there
    dispatch("sheet");
  });
  // Fit ▾: the zoom menu in the tools group. The trigger says what is applied; the menu items are radios.
  const zoomTrigger = $(bar, "[data-hm-bs-zoomtrigger]");
  const zoomItems = $$(bar, "#bs-zoom [data-zoom]");
  const showZoom = () => {
    const z = String(canvas.zoom);
    const text = z === "fit" ? tx(bsT(), "admin.js.bs_zoom_fit", "Fit") : `${z}%`;
    zoomItems.forEach((i) => i.setAttribute("aria-checked", String(i.dataset.zoom === z)));
    const label = $(zoomTrigger, "span");
    if (label) label.textContent = text;
    zoomTrigger?.setAttribute("aria-label", tx(bsT(), "admin.js.bs_zoom_aria", "Zoom: {zoom}", { zoom: text }));
  };
  zoomSync = showZoom;
  zoomItems.forEach((i) =>
    i.addEventListener("click", () => {
      const m = i.dataset.zoom;
      canvas.setZoom(m === "fit" ? "fit" : Number(m));
      i.closest("[popover]")?.hidePopover?.();
      announce(m === "fit" ? tx(bsT(), "admin.js.bs_zoom_fit_said", "Zoom: fit to the pane.") : tx(bsT(), "admin.js.bs_zoom_said", "Zoom: {n}%.", { n: m }));
    }),
  );
  const siteBtn = $(bar, "[data-hm-bs-sitestyles]");
  const railStyles = $(root, "[data-hm-bs-railstyles]");
  if (boot.canStyle && boot.siteStyles && siteBtn) {
    siteBtn.hidden = false;
    if (railStyles) {
      railStyles.hidden = false;
      railStyles.addEventListener("click", () => siteBtn.click());
    }
    // a save re-stages the page and refreshes the colour swatches the Inspector shows
    const saved = (colours) => (design.palette && Object.assign(design.palette.colors, colours), renderer.stage(), inspector.draw(), announce(tx(bsT(), "admin.js.bs_site_styles_saved", "Site styles saved.")));
    siteBtn.addEventListener("click", () => {
      siteBtn.closest("[popover]")?.hidePopover?.();
      siteChunk().then((m) => m.open({ boot, csrf: csrf(), onSaved: saved })).catch(() => warn(tx(bsT(), "admin.js.bs_site_styles_failed", "Site styles did not load. Reload the page.")));
    });
  }
  if (seoBtn && seoRoot) {
    idle(() => seoChunk().then((m) => (seoBadge = m.mountSEOBadge({ btn: seoBtn, root, urls: boot.urls, getDoc: () => st.doc, getName: () => nameInput?.value ?? boot.name, csrf })).refresh()).catch(() => {}));
    // Mounted on first use: the drawer module and the SEO panel stay out of first paint.
    seoBtn.addEventListener("click", () =>
      seoChunk()
        .then((m) => {
          if (seoDrawer) return;
          seoDrawer = m.mountSEODrawer({
            btn: seoBtn,
            root: seoRoot,
            urls: boot.urls,
            getDoc: () => st.doc,
            getName: () => nameInput?.value ?? boot.name,
            onScore: (el) => seoBadge?.set(el),
            onEdit: (v) => {
              seoState = v;
              saver.changed();
            },
            onError: () => warn(tx(bsT(), "admin.js.bs_seo_failed", "The SEO panel did not load. Reload the page.")),
          });
          return seoDrawer.open();
        })
        .catch(() => warn(tx(bsT(), "admin.js.bs_seo_failed", "The SEO panel did not load. Reload the page."))),
    );
  }
  let trDrawer = null;
  if (trBtn && trRoot) {
    const bad = () => warn(tx(bsT(), "admin.js.bs_translations_failed", "The translations did not load. Reload the page."));
    trBtn.addEventListener("click", () => trChunk().then((m) => (trDrawer ??= m.mountTranslationsDrawer({ btn: trBtn, root: trRoot, url: boot.urls.translations, onError: bad })).toggle()).catch(bad));
  }
  undoBtn?.addEventListener("click", doUndo);
  redoBtn?.addEventListener("click", doRedo);
  // The press light-dismisses the open panel before the click: that click closes, it must not reopen.
  let historyWasOpen = false;
  historyBtn?.addEventListener("pointerdown", () => (historyWasOpen = !!historyUI));
  historyBtn?.addEventListener("click", () => {
    const was = historyWasOpen;
    historyWasOpen = false;
    if (!was) dispatch("history");
  });
  $$(bar, "[data-hm-bs-save]").forEach((b) => b.addEventListener("click", () => saveNow(b.dataset.hmBsSave)));
  nameInput?.addEventListener("input", () => saver.changed());
  mountToolItems(bar, matchMedia.bind(window));
  $$(bar, "[data-hm-bs-device]").forEach((b) => {
    const d = b.dataset.hmBsDevice; // the icon stays; real widths (muted) in the label, the short name on a phone (CSS)
    const limit = BREAKPOINT_MAX[d];
    [...b.childNodes].filter((n) => n.nodeType === 3).forEach((n) => n.remove()); // the template's plain label: the spans below carry it
    b.append(h("span", { class: "hm-bs__dlong" }, BP_NAME[d], ...(limit ? [" ", h("span", { class: "hm-bs__dmute", text: `≤${limit}` })] : [])), h("span", { class: "hm-bs__dshort", text: BP_NAME[d] }));
    b.addEventListener("click", () => {
      device = d;
      root.dataset.hmDevice = d;
      announce(tx(bsT(), "admin.js.bs_editing_styles", "Editing {device} styles.", { device: BP_NAME[d] }));
      $$(bar, "[data-hm-bs-device]").forEach((x) => x.setAttribute("aria-pressed", String(x === b)));
      canvas.setViewport(WIDTHS[device], paneWidth());
      canvas.setDevice(d);
      inspector.draw();
      tree.draw();
    });
  });
  new ResizeObserver(() => canvas.fit(paneWidth())).observe(canvasEl);
  window.addEventListener("beforeunload", (e) => {
    saver.flushLocal();
    if (saver.dirty) e.preventDefault();
  });

  if (new URLSearchParams(location.search).get("qa") === "1") {
    root.dataset.hmQa = "";
    window.__hmBuilder = { doc: () => st.doc, selected: () => selected, selectedField: () => (selectedField ? fieldId(selectedField.componentId, selectedField.key) : null), selection: () => [...selection], insertAt: (pos, what) => api.insertAt(pos, what) };
  }

  const kept = takeNote(noteKey);
  if (kept) {
    showNote(kept);
  }

  const itemFor = (what) => {
    const w = what?.pattern ?? what;
    if (w && typeof w === "object") return w;
    return [...itemsOf(boot.kinds, boot.sections), ...(reuse ? paletteExtra(reuse, boot.entity) : [])].find((i) => i.key === w || i.kind === w) ?? null;
  };
  api = {
    mountInspector: (el) => inspector.attach?.(el) ?? null,
    insertAt: (pos, what) => {
      const item = itemFor(what);
      if (!item || !pos) return Promise.resolve(false);
      pos = { parent: pos.parent ?? "", index: pos.index }; // the document root is parent ""
      return Promise.resolve(item.kind === "template" || item.kind === "block" ? insertReuse(item, pos) : insertItem(item, pos));
    },
  };

  // An empty page opens the Insert tab and a start panel of patterns; two hints show once per user.
  if (!st.doc.nodes.length) {
    leftTabs.pick("add");
    startChunk()
      .then((m) => {
        if (st.doc.nodes.length) return;
        const patterns = [...itemsOf(boot.kinds, boot.sections), ...(reuse ? paletteExtra(reuse, boot.entity) : [])].filter((i) => i.group === "Patterns");
        startUI = m.mountStart(canvasEl, { patterns, urls: reuse?.urls, onPattern: (i) => api.insertAt({ parent: "", index: 0 }, i), onBlank: () => dispatch("palette") });
      })
      .catch(() => {});
  }
  idle(() => hintChunk().then((m) => (inserted ? m.dismissAll(localStorage, boot.user ?? "") : (hints = m.mountCoachmarks({ canvasEl, user: boot.user ?? "", empty: !st.doc.nodes.length })))).catch(() => {}));

  canvas.setViewport(WIDTHS.base, paneWidth());
  select(null);
  paintTools();
  renderer.stage();
  offerRecovery();
}

const root = document.querySelector("[data-hm-builder]");
const bootEl = document.getElementById("hm-builder-boot");
if (root && bootEl) start(root, JSON.parse(bootEl.textContent));
