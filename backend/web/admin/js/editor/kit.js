// The shared editor kit. v1-12's page editor uses it for richtext fields, the html
// section's Visual tab and the canvas rich-text popover; v1-13's blog editor
// reuses mountRichText (toolbar, links with URL validation, images from the media
// library) and adds its own menus on top.
//
// Every editor is an enhancement of a <textarea>: the textarea keeps the value
// the form posts, is hidden while the editor is mounted and is shown again on
// destroy(). Without JavaScript the textarea is simply the editor.
import { tx } from "@hm/shelllogic";
import { adminBase } from "@hm/adminpath";
import { Editor, getSchema, getMarkRange } from "@tiptap/core";
import { Plugin, PluginKey, Selection } from "@tiptap/pm/state";
import { Decoration, DecorationSet } from "@tiptap/pm/view";
import Image from "@tiptap/extension-image";
import { createEditorExtensions, normalizeEmpty } from "@hm/editor/extensions";
import { validateLinkURL } from "@hm/editor/links";
import { proseExtensions, SingleBlock, flattenBlocks, canRoundTripProse } from "@hm/editor/prose";
import {
  RawContainerWithView, RawHtmlWithView, RawContainer, RawHtml, createHtmlBlockSchemaExtensions, createConvertContext,
  docToHtml, htmlToDoc, normalizeHtml, getHtmlBlocks,
} from "@hm/editor/htmlblocks";
import { createKeepContext, keepExtensions, richToDoc, richToHtml } from "@hm/editor/keephtml";
const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

let uid = 0;
const nextId = (p) => `${p}-${++uid}`;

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

/** Tell the form (and the canvas host) the textarea changed. */
function emitInput(textarea) {
  textarea.dispatchEvent(new Event("input", { bubbles: true }));
}

// ---- toolbar -------------------------------------------------------------------

/** One row of buttons with a roving tab stop (arrow keys, Home, End), like a native toolbar. */
function toolbar(label, specs) {
  const bar = h("div", { class: "hm-ed__bar", role: "toolbar", "aria-label": label });
  const buttons = specs.map((s) => {
    const b = h("button", { type: "button", class: "hm-ed__btn", title: s.title, "aria-label": s.title, text: s.label, "aria-pressed": s.active ? "false" : false, tabindex: "-1" });
    b.addEventListener("mousedown", (e) => e.preventDefault()); // keep the selection in the editor
    b.addEventListener("click", () => s.run());
    bar.append(b);
    return b;
  });
  const focusAt = (i) => {
    buttons.forEach((b, j) => b.setAttribute("tabindex", j === i ? "0" : "-1"));
    buttons[i].focus();
  };
  buttons[0]?.setAttribute("tabindex", "0");
  bar.addEventListener("keydown", (e) => {
    const i = buttons.indexOf(document.activeElement);
    if (i < 0) return;
    const move = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: buttons.length - 1 }[e.key];
    if (move === undefined) return;
    e.preventDefault();
    focusAt((move + buttons.length) % buttons.length);
  });
  bar.addEventListener("focusin", (e) => {
    const i = buttons.indexOf(e.target);
    if (i >= 0) buttons.forEach((b, j) => b.setAttribute("tabindex", j === i ? "0" : "-1"));
  });
  const refresh = (editor) => {
    specs.forEach((s, i) => {
      if (s.active) buttons[i].setAttribute("aria-pressed", String(!!s.active(editor)));
      if (s.can) buttons[i].disabled = !s.can(editor);
    });
  };
  return { bar, refresh, button: (key) => buttons[specs.findIndex((s) => s.key === key)] ?? null };
}

const CLOSE_ICON = '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>';

/**
 * A one-field modal popover (link address, image description, embed address, footnote):
 * a <dialog> opened with showModal(), so the page behind waits until it is answered or
 * dismissed. It sits next to open()'s anchor() rect (the selected words, the new image),
 * or in the middle of the screen without one. The close button, Cancel, Esc and a click
 * outside all dismiss it; onClose runs once however it closed.
 * Options: applyLabel (the primary button), cancelLabel, hint (one line under the field),
 * placeholder, validate(value) => {ok, value} | {ok: false, error}, second (a second, optional
 * field whose label, hint and value open() sets; onApply(value, second value)).
 */
export function askRow(label, { validate, onApply, onRemove, onClose, applyLabel = tx(editorT(), "admin.js.ed_apply", "Apply"), cancelLabel = tx(editorT(), "admin.common.cancel", "Cancel"), hint = "", placeholder = "", second = false } = {}) {
  const id = nextId("hm-ed-ask");
  const input = h("input", { class: "hm-field__control", type: "text", id, autocomplete: "off", spellcheck: "false", placeholder: placeholder || false, "aria-describedby": hint ? `${id}-hint` : false });
  const err = h("p", { class: "hm-ed__error", role: "alert", id: `${id}-err` });
  err.hidden = true;
  const apply = h("button", { type: "submit", class: "hm-btn hm-btn--sm hm-btn--primary", text: applyLabel });
  const cancel = h("button", { type: "button", class: "hm-btn hm-btn--sm", text: cancelLabel });
  const remove = onRemove ? h("button", { type: "button", class: "hm-btn hm-btn--sm hm-btn--ghost hm-ed__askremove", text: tx(editorT(), "admin.js.ed_remove", "Remove") }) : null;
  const x = h("button", { type: "button", class: "hm-btn hm-btn--sm hm-btn--ghost hm-ed__askclose", "aria-label": tx(editorT(), "admin.js.close", "Close"), title: tx(editorT(), "admin.js.close", "Close") });
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  for (const [k, v] of Object.entries({ class: "hm-icon", viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": "1.5", "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true", focusable: "false" })) svg.setAttribute(k, v);
  svg.innerHTML = CLOSE_ICON; // a constant, never user input
  x.append(svg);
  const form = h(
    "form",
    { class: "hm-ed__linkform", novalidate: true },
    h("div", { class: "hm-ed__askhead" }, h("label", { class: "hm-field__label", for: id, id: `${id}-label`, text: label }), x),
    input,
    ...(hint ? [h("p", { class: "hm-muted hm-ed__askhint", id: `${id}-hint`, text: hint })] : []),
    err,
  );
  const more = second && h("div", { class: "hm-ed__askfield" }, h("label", { class: "hm-field__label", for: `${id}-2` }), h("input", { class: "hm-field__control", type: "text", id: `${id}-2`, autocomplete: "off", "aria-describedby": `${id}-2h` }), h("p", { class: "hm-muted hm-ed__askhint", id: `${id}-2h` }));
  const [moreLabel, moreInput, moreHint] = more ? more.children : [];
  form.append(...(more ? [more] : []), h("div", { class: "hm-ed__askactions" }, ...(remove ? [remove] : []), cancel, apply));
  const dlg = h("dialog", { class: "hm-ed__linkpop", "aria-labelledby": `${id}-label` }, form);
  let back = null;
  let anchor = null;
  let open = false;
  const place = () => {
    const r = anchor?.();
    if (!r) {
      delete dlg.dataset.placed; // the stylesheet centres it
      return;
    }
    dlg.dataset.placed = "";
    const gap = 6;
    const m = 8;
    const vw = document.documentElement.clientWidth;
    const hgt = dlg.offsetHeight;
    let top = r.bottom + gap;
    if (top + hgt > innerHeight - m) top = r.top - gap - hgt >= m ? r.top - gap - hgt : innerHeight - hgt - m; // flip above, else pin to the bottom edge
    dlg.style.top = `${Math.max(m, top)}px`;
    dlg.style.left = `${Math.max(m, Math.min(r.left, vw - dlg.offsetWidth - m))}px`;
  };
  // Runs once however it closed (Apply, Cancel, the close button, Esc, a click outside).
  const closed = () => {
    if (!open) return;
    open = false;
    err.hidden = true;
    input.removeAttribute("aria-invalid");
    removeEventListener("scroll", place, true);
    removeEventListener("resize", place);
    onClose?.();
  };
  const close = () => {
    if (dlg.open) dlg.close();
    closed();
    back?.();
  };
  dlg.addEventListener("close", () => {
    if (open && !dlg.open) {
      closed();
      back?.();
    }
  });
  // Esc: close here (the page's own Esc handlers, such as leaving focus mode, must not see it).
  dlg.addEventListener("cancel", (e) => {
    e.preventDefault();
    close();
  });
  // A click on the backdrop (the dialog box itself has no padding: the form fills it).
  let downOutside = false;
  dlg.addEventListener("pointerdown", (e) => (downOutside = e.target === dlg));
  dlg.addEventListener("click", (e) => {
    if (e.target === dlg && downOutside) close();
    downOutside = false;
  });
  x.addEventListener("click", close);
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    e.stopPropagation();
    const r = validate ? validate(input.value) : { ok: true, value: input.value };
    if (!r.ok) {
      err.textContent = r.error;
      err.hidden = false;
      input.setAttribute("aria-invalid", "true");
      input.setAttribute("aria-describedby", hint ? `${id}-hint ${err.id}` : err.id);
      input.focus();
      return;
    }
    onApply(r.value ?? r.href, moreInput?.value);
    close();
  });
  cancel.addEventListener("click", close);
  remove?.addEventListener("click", () => {
    onRemove();
    close();
  });
  form.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  });
  return {
    /** The dialog. Callers may append it anywhere; open() moves it to <body>. */
    form: dlg,
    get isOpen() {
      return open;
    },
    close,
    /** Places it again (the anchor moved or changed size, e.g. an image finished loading). */
    place: () => open && place(),
    /**
     * anchor() returns the viewport rect {left, top, bottom} to sit next to (none: centred).
     * opts.applyLabel renames the primary button for this opening; opts.second {label, hint,
     * value, focus} shows the second field (focus: it takes the focus).
     */
    open(value, restoreFocus, anchorRect, opts = {}) {
      back = restoreFocus;
      anchor = anchorRect ?? null;
      input.value = value ?? "";
      apply.textContent = opts.applyLabel ?? applyLabel;
      if (remove) remove.hidden = !value;
      err.hidden = true;
      open = true;
      if (dlg.parentNode !== document.body) document.body.append(dlg);
      if (!dlg.open) dlg.showModal();
      const s = opts.second;
      if (more) {
        more.hidden = !s;
        if (s) [moreLabel.textContent, moreHint.textContent, moreInput.value] = [s.label, s.hint, s.value ?? ""];
      }
      place();
      addEventListener("scroll", place, true);
      addEventListener("resize", place);
      const f = s?.focus ? moreInput : input;
      f.focus();
      f.select();
    },
  };
}

// ---- link popover ----------------------------------------------------------------------

/**
 * The link address field as a popover under the selected words, so the sticky toolbar
 * and the selection bubble never cover it and the words stay in view. The range is
 * taken when it opens and kept highlighted (mapped through any edit meanwhile), so
 * Apply links those words even if the selection moved. A caret inside a link edits
 * the whole link; a caret elsewhere inserts the address as its own link text.
 */
export function linkPopover(editor) {
  const key = new PluginKey("hmLinkPending");
  editor.registerPlugin(
    new Plugin({
      key,
      state: {
        init: () => null,
        apply(tr, cur) {
          const meta = tr.getMeta(key);
          if (meta !== undefined) return meta;
          return cur && { from: tr.mapping.map(cur.from, 1), to: tr.mapping.map(cur.to, -1) };
        },
      },
      props: {
        decorations(state) {
          const r = key.getState(state);
          return r && r.from < r.to ? DecorationSet.create(state.doc, [Decoration.inline(r.from, r.to, { class: "hm-ed__pending" })]) : null;
        },
      },
    }),
  );
  const range = () => (editor.isDestroyed ? null : key.getState(editor.state));
  const setRange = (r) => {
    if (!editor.isDestroyed) editor.view.dispatch(editor.state.tr.setMeta(key, r).setMeta("addToHistory", false));
  };
  const rect = () => {
    const r = range();
    if (!r) return null;
    const a = editor.view.coordsAtPos(r.from, 1);
    const b = editor.view.coordsAtPos(r.to, -1);
    return { left: a.left, top: Math.min(a.top, b.top), bottom: Math.max(a.bottom, b.bottom) };
  };
  const row = askRow(tx(editorT(), "admin.js.ed_link_address", "Link address"), {
    applyLabel: tx(editorT(), "admin.js.ed_add_link", "Add link"),
    placeholder: tx(editorT(), "admin.js.ed_link_placeholder", "https://example.com or /a-page"),
    validate: validateLinkURL,
    onApply: (href) => {
      const r = range();
      if (!r) return;
      if (r.from === r.to) editor.chain().focus().insertContentAt(r.from, { type: "text", text: href, marks: [{ type: "link", attrs: { href } }] }).run();
      else editor.chain().focus().setTextSelection(r).setLink({ href }).run();
    },
    onRemove: () => {
      const r = range();
      if (r) editor.chain().focus().setTextSelection(r).unsetLink().run();
    },
    onClose: () => setRange(null),
  });
  return {
    form: row.form,
    open() {
      const { selection, schema } = editor.state;
      let { from, to } = selection;
      if (selection.empty && editor.isActive("link")) {
        const m = getMarkRange(selection.$from, schema.marks.link);
        if (m) ({ from, to } = m);
      }
      setRange({ from, to });
      const href = editor.getAttributes("link").href ?? "";
      row.open(href, () => editor.commands.focus(), rect, { applyLabel: href ? tx(editorT(), "admin.js.ed_update_link", "Update link") : tx(editorT(), "admin.js.ed_add_link", "Add link") });
    },
  };
}

// ---- image details: alt text and caption or title ---------------------------------
// Nothing is asked when a picture goes in, the way a word processor works. Clicking it
// selects it and shows a small bar on it ("Add alt text", "Add caption"); a double-click,
// or Enter while it is selected, opens the same popover with both fields.

const secondField = (k) =>
  k === "caption"
    ? [tx(editorT(), "admin.js.ed_caption", "Caption"), tx(editorT(), "admin.js.ed_caption_hint", "Shown under the picture.")]
    : k === "title"
      ? [tx(editorT(), "admin.js.ed_title", "Title"), tx(editorT(), "admin.js.ed_title_hint", "Shown when the pointer rests on the picture.")]
      : null;
let details = null;
let detailsSave = null;

/**
 * Opens the image details popover. attrs: {alt, caption | title}; second: "caption", "title" or
 * null; focus: "alt" or second; anchor() => rect | null; onSave({alt, [second]}); restoreFocus().
 */
export function openImageDetails({ attrs, second, focus, anchor, onSave, restoreFocus }) {
  details ??= askRow(tx(editorT(), "admin.js.ed_alt_text", "Alt text"), {
    applyLabel: tx(editorT(), "admin.js.save", "Save"),
    second: true,
    placeholder: tx(editorT(), "admin.js.ed_describe_image", "Describe the image"),
    hint: tx(editorT(), "admin.js.ed_alt_hint", "Read aloud to people who cannot see the picture and shown when it does not load. Leave it empty for a purely decorative image."),
    onApply: (alt, more) => detailsSave?.(alt.trim(), (more ?? "").trim()),
  });
  detailsSave = (alt, more) => onSave(second ? { alt, [second]: more } : { alt });
  const s = secondField(second);
  details.open(attrs.alt ?? "", restoreFocus, anchor, { second: s && { label: s[0], hint: s[1], value: attrs[second], focus: focus === second } });
}

const rectOf = (el) => () => {
  const r = el.isConnected ? el.getBoundingClientRect() : null;
  return r && { left: r.left, top: r.top, bottom: r.bottom };
};

const figLabel = (key, has) =>
  key === "alt"
    ? has ? tx(editorT(), "admin.js.ed_fig_edit_alt", "Edit alt text") : tx(editorT(), "admin.js.ed_fig_add_alt", "Add alt text")
    : key === "caption"
      ? has ? tx(editorT(), "admin.js.ed_fig_edit_caption", "Edit caption") : tx(editorT(), "admin.js.ed_fig_add_caption", "Add caption")
      : has ? tx(editorT(), "admin.js.ed_fig_edit_title", "Edit title") : tx(editorT(), "admin.js.ed_fig_add_title", "Add title");

/**
 * Node view of an image in the text: the picture, its bar and (second "caption") the caption
 * as plain text under it. second "title" edits the img title attribute.
 */
export function imageNodeView(second) {
  return ({ node, editor, getPos }) => {
    let cur = node;
    const img = h("img", { draggable: "false" });
    const btn = (key) => h("button", { type: "button", class: "hm-btn hm-btn--sm", "data-hm-fig-edit": key });
    const btns = [btn("alt"), btn(second)];
    const bar = h("div", { class: "hm-fig__bar", contenteditable: "false" }, ...btns);
    const cap = h("figcaption", { class: "hm-fig__caption" });
    const dom = h("figure", { class: "hm-fig" }, img, bar, ...(second === "caption" ? [cap] : []));
    const paint = () => {
      const a = cur.attrs;
      if (img.getAttribute("src") !== a.src) img.src = a.src;
      img.alt = a.alt ?? "";
      if (second === "title") img.title = a.title ?? "";
      const keys = ["alt", second];
      btns.forEach((b, i) => {
        b.textContent = figLabel(keys[i], !!a[keys[i]]);
      });
      cap.textContent = a.caption ?? "";
      cap.hidden = !a.caption;
    };
    paint();
    const edit = (focus) =>
      openImageDetails({
        attrs: cur.attrs,
        second,
        focus,
        anchor: rectOf(img),
        onSave: (vals) => {
          const p = getPos();
          const n = typeof p === "number" ? editor.state.doc.nodeAt(p) : null;
          if (n?.type === cur.type) editor.view.dispatch(editor.state.tr.setNodeMarkup(p, undefined, { ...n.attrs, ...vals }));
        },
        restoreFocus: () => editor.commands.focus(),
      });
    // mousedown would move the selection (and unselect the picture) before the click lands.
    bar.addEventListener("mousedown", (e) => e.preventDefault());
    bar.addEventListener("click", (e) => e.target.dataset.hmFigEdit && edit(e.target.dataset.hmFigEdit));
    img.addEventListener("dblclick", () => edit("alt"));
    dom.addEventListener("hm-image-details", () => edit("alt"));
    return {
      dom,
      stopEvent: (e) => bar.contains(e.target),
      ignoreMutation: () => true,
      selectNode: () => dom.classList.add("ProseMirror-selectednode"),
      deselectNode: () => dom.classList.remove("ProseMirror-selectednode"),
      update: (n) => n.type === cur.type && ((cur = n), paint(), true),
    };
  };
}

/** Enter on a selected picture opens its details (the bar's buttons are for the pointer). */
export function imageDetailsKeys(editor, name) {
  return {
    Enter: () => {
      const sel = editor.state.selection;
      if (sel.node?.type.name !== name) return false;
      editor.view.nodeDOM(sel.from)?.dispatchEvent(new Event("hm-image-details"));
      return true;
    },
  };
}

/** The rich text fields' image: alt text and title are edited from the picture. */
const DescribedImage = Image.extend({
  addNodeView: () => imageNodeView("title"),
  addKeyboardShortcuts() {
    return imageDetailsKeys(this.editor, this.name);
  },
});

// ---- media picker bridge ----------------------------------------------------------

/**
 * The library picker (content.js) works on a button carrying
 * data-hm-media-picker=<input id> and writes the chosen address into that input,
 * firing "change". This is that pair, kept out of sight, so the editor reuses the
 * one picker dialog instead of growing a second one. type ("document", "audio") picks
 * what the dialog lists; onPick(value, {size, mime, name, alt}) also gets the tile's metadata
 * (alt: the description saved in the library).
 */
export function mediaBridge(root, onPick, { type } = {}) {
  const input = h("input", { type: "hidden", id: nextId("hm-ed-media") });
  const button = h("button", { type: "button", "data-hm-media-picker": input.id, hidden: true, tabindex: "-1", "aria-hidden": "true", text: tx(editorT(), "admin.js.ed_choose_image", "Choose image") });
  if (type) button.dataset.hmMediaType = type;
  input.addEventListener("change", () => {
    const meta = { size: Number(input.dataset.hmPickSize) || 0, mime: input.dataset.hmPickMime ?? "", name: input.dataset.hmPickName ?? "", alt: input.dataset.hmPickAlt ?? "" };
    const value = input.value;
    input.value = "";
    for (const k of ["hmPickSize", "hmPickMime", "hmPickName", "hmPickAlt"]) delete input.dataset[k];
    // After the picker's click handler has closed the dialog, so the editor can take focus again.
    if (value) queueMicrotask(() => onPick(value, meta));
  });
  root.append(input, button);
  return () => button.click();
}

// ---- rich text ---------------------------------------------------------------------

function richSpecs(editor, { askLink, askImage, withImage, askFact, withFact }) {
  const chain = () => editor.chain().focus();
  const s = (key, title, label, run, active, can) => ({ key, title, label, run, active, can });
  return [
    s("bold", tx(editorT(), "admin.js.ed_bold", "Bold"), "B", () => chain().toggleBold().run(), (e) => e.isActive("bold")),
    s("italic", tx(editorT(), "admin.js.ed_italic", "Italic"), "I", () => chain().toggleItalic().run(), (e) => e.isActive("italic")),
    s("strike", tx(editorT(), "admin.js.ed_strike", "Strikethrough"), "S", () => chain().toggleStrike().run(), (e) => e.isActive("strike")),
    s("code", tx(editorT(), "admin.js.ed_inline_code", "Inline code"), "</>", () => chain().toggleCode().run(), (e) => e.isActive("code")),
    ...[2, 3, 4].map((level) => s(`h${level}`, tx(editorT(), "admin.js.ed_heading_n", "H{level} heading", { level }), `H${level}`, () => chain().toggleHeading({ level }).run(), (e) => e.isActive("heading", { level }))),
    s("bullets", tx(editorT(), "admin.js.ed_bullets", "Bulleted list"), tx(editorT(), "admin.js.ed_lbl_list", "• List"), () => chain().toggleBulletList().run(), (e) => e.isActive("bulletList")),
    s("numbers", tx(editorT(), "admin.js.ed_numbers", "Numbered list"), tx(editorT(), "admin.js.ed_lbl_numbered", "Numbered"), () => chain().toggleOrderedList().run(), (e) => e.isActive("orderedList")),
    s("quote", tx(editorT(), "admin.js.ed_quote", "Quote"), tx(editorT(), "admin.js.ed_quote", "Quote"), () => chain().toggleBlockquote().run(), (e) => e.isActive("blockquote")),
    s("codeblock", tx(editorT(), "admin.js.ed_code_block", "Code block"), tx(editorT(), "admin.js.ed_lbl_code", "Code"), () => chain().toggleCodeBlock().run(), (e) => e.isActive("codeBlock")),
    s("link", tx(editorT(), "admin.js.ed_link", "Link"), tx(editorT(), "admin.js.ed_link", "Link"), askLink, (e) => e.isActive("link")),
    ...(withFact ? [s("fact", tx(editorT(), "admin.js.ed_insert_fact", "Insert fact"), tx(editorT(), "admin.js.ed_lbl_fact", "Fact"), askFact)] : []),
    ...(withImage ? [s("image", tx(editorT(), "admin.js.ed_insert_image", "Insert image from the library"), tx(editorT(), "admin.js.ed_lbl_image", "Image"), askImage)] : []),
    s("table", tx(editorT(), "admin.js.ed_insert_table", "Insert table"), tx(editorT(), "admin.js.ed_lbl_table", "Table"), () => chain().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()),
    s("rule", tx(editorT(), "admin.js.ed_rule", "Horizontal rule"), tx(editorT(), "admin.js.ed_lbl_rule", "Rule"), () => chain().setHorizontalRule().run()),
    s("undo", tx(editorT(), "admin.js.ed_undo", "Undo"), tx(editorT(), "admin.js.ed_undo", "Undo"), () => chain().undo().run(), null, (e) => e.can().undo()),
    s("redo", tx(editorT(), "admin.js.ed_redo", "Redo"), tx(editorT(), "admin.js.ed_redo", "Redo"), () => chain().redo().run(), null, (e) => e.can().redo()),
  ];
}

/**
 * Turns textarea into a Tiptap rich text editor. opts: {placeholder, siteHosts,
 * media (default true: image button), facts (default true: the Insert fact button), onChange(html), container (append the editor
 * there instead of after the textarea), label (accessible name),
 * extensions (extra Tiptap extensions appended to the shared set),
 * toolbar (specs) => specs: reorders, drops or adds toolbar buttons,
 * image (replaces the Image extension: the blog editor's captioned image),
 * bar ("hidden": the toolbar stays mounted but is not shown until setBar(true); its
 * buttons are still clicked by code such as Ctrl+K and the slash commands)}.
 * Markup the schema has no node for is kept (keephtml.js), so read the value with getHTML()
 * here, not editor.getHTML(), and replace it with setHTML().
 * Returns {editor, element, getHTML, setHTML, focus, setBar, destroy}.
 */
export function mountRichText(textarea, opts = {}) {
  const wrap = h("div", { class: "hm-ed" });
  if (opts.bar === "hidden") wrap.dataset.hmBar = "hidden";
  const content = h("div", { class: "hm-ed__content" });
  if (textarea.dir) content.dir = textarea.dir; // the entry's text direction (the toolbar keeps the admin's)
  const label = opts.label || textarea.labels?.[0]?.textContent?.trim() || tx(editorT(), "admin.js.ed_rich_text", "Rich text");
  let lastEmitted = normalizeEmpty(textarea.value);
  let editor;
  const extensions = [...createEditorExtensions({ placeholder: opts.placeholder ?? "", siteHosts: opts.siteHosts ?? [], image: opts.image ?? DescribedImage }), ...keepExtensions(), ...(opts.extensions ?? [])];
  const ctx = createKeepContext(extensions);
  const read = () => normalizeEmpty(richToHtml(editor.state.doc));
  // What the untouched document reads as: a transaction that changes nothing must not write.
  let untouched = null;
  let settling = true;
  // A document that starts with a picture or a kept block starts with that block selected, and the
  // first key would replace it: put the caret in the first text instead.
  const settle = () => {
    settling = true;
    const { doc, selection, tr } = editor.state;
    const caret = selection.node && Selection.findFrom(doc.resolve(0), 1, true);
    if (caret) editor.view.dispatch(tr.setSelection(caret).setMeta("addToHistory", false));
    untouched = read();
    settling = false;
  };
  let link;
  // Image flow: pick from the library and insert it at the caret with the description saved in
  // the library. Nothing is asked: clicking the picture offers its alt text (and caption).
  const insertImage = (src, description = "") => {
    editor.chain().focus().setImage({ src, alt: description }).run();
  };
  const pick = opts.media === false ? null : mediaBridge(wrap, (src, meta) => insertImage(src, meta.alt));
  const askLink = () => link.open();
  const bar = { current: null };
  editor = new Editor({
    injectCSS: false,
    element: content,
    extensions,
    content: richToDoc(textarea.value, ctx),
    editorProps: { attributes: { role: "textbox", "aria-multiline": "true", "aria-label": label, class: "prose" } },
    onTransaction: () => bar.current?.refresh(editor),
    onUpdate: () => {
      if (settling) return;
      const html = read();
      if (html === lastEmitted || html === untouched || html === `${untouched}<p></p>`) return; // the editor adds the empty last paragraph itself
      lastEmitted = html;
      untouched = null;
      textarea.value = html;
      emitInput(textarea);
      opts.onChange?.(html);
    },
  });
  settle();
  link = linkPopover(editor);
  // Fact flow: pick one field of one entry and insert it at the caret; only the reference is stored.
  const askFact = async () => {
    const { pickFact } = await import("@hm/factpicker");
    const r = await pickFact({ adminPath: adminBase() });
    if (r) editor.chain().focus().insertContent({ type: "factEmbed", attrs: { entry: r.entry, field: r.field, preview: r.preview } }).run();
  };
  const specs = richSpecs(editor, {
    askLink,
    askImage: () => pick?.(),
    withImage: opts.media !== false,
    askFact,
    withFact: opts.facts !== false,
  });
  bar.current = toolbar(tx(editorT(), "admin.js.ed_formatting", "{label} formatting", { label }), opts.toolbar ? opts.toolbar(specs) : specs);
  wrap.append(bar.current.bar, content);
  if (opts.container) opts.container.append(wrap);
  else textarea.after(wrap);
  textarea.hidden = true;
  bar.current.refresh(editor);
  return {
    editor,
    element: wrap,
    getHTML: read,
    /** Pushes an external value in without echoing it back out. edit: it is the writer's own change, so it is written and can be undone. */
    setHTML(html, { edit = false } = {}) {
      const next = normalizeEmpty(html ?? "");
      if (edit) {
        editor.commands.setContent(richToDoc(next, ctx), { emitUpdate: true });
        return;
      }
      if (next === lastEmitted || next === read()) {
        lastEmitted = next;
        return;
      }
      lastEmitted = next;
      editor.chain().setMeta("addToHistory", false).setContent(richToDoc(next, ctx), { emitUpdate: false }).run();
      settle();
    },
    focus: () => editor.commands.focus(),
    /** The toolbar button of a spec key (bold, link, image, table, ...), or null. */
    button: (key) => bar.current.button(key),
    /** Inserts an image at the caret (alt text from the library). */
    insertImage,
    /** Shows or hides a toolbar mounted with bar: "hidden". */
    setBar(on) {
      if (on) delete wrap.dataset.hmBar;
      else wrap.dataset.hmBar = "hidden";
    },
    destroy() {
      link.form.remove();
      editor.destroy();
      wrap.remove();
      textarea.hidden = false;
    },
  };
}

// ---- html section: Code / Visual / Preview (/ Fields) -----------------------------------

/**
 * Visual editor for html sections, over the textarea. Opening it never writes:
 * only real document edits do, so untouched sections stay byte-identical.
 */
function mountVisual(textarea, host) {
  const defs = getHtmlBlocks();
  const base = createHtmlBlockSchemaExtensions(defs);
  const ctx = { schema: getSchema(base), blocks: defs };
  const extensions = base.map((e) => (e === RawHtml ? RawHtmlWithView : e === RawContainer ? RawContainerWithView : e));
  let lastHtml = null;
  const editor = new Editor({
    injectCSS: false,
    element: host,
    extensions,
    content: htmlToDoc(textarea.value, ctx),
    editorProps: { attributes: { role: "textbox", "aria-multiline": "true", "aria-label": tx(editorT(), "admin.js.ed_visual_editor", "Visual editor"), class: "prose" } },
    onUpdate: ({ editor: ed }) => {
      const html = docToHtml(ed.state.doc, ed.schema);
      lastHtml = html;
      textarea.value = html;
      emitInput(textarea);
    },
  });
  return {
    editor,
    /** Re-reads the textarea (typed in Code, or changed by the canvas); never emits and is not undoable. */
    sync() {
      const body = textarea.value;
      if (body === lastHtml) return;
      const current = lastHtml ?? docToHtml(editor.state.doc, editor.schema);
      const next = normalizeHtml(body);
      if (next === current) {
        lastHtml = current;
        return;
      }
      lastHtml = next;
      editor.chain().setMeta("addToHistory", false).setContent(htmlToDoc(body, ctx), { emitUpdate: false }).run();
    },
    destroy: () => editor.destroy(),
  };
}

/**
 * Wraps an html textarea in Code / Visual / Preview tabs (and Fields when
 * opts.fields(container, textarea) is given: the canvas panel). Returns {select,
 * destroy}. Code is the textarea itself, so the no-JavaScript form is unchanged.
 */
export function mountHtmlSection(textarea, opts = {}) {
  const id = nextId("hm-hs");
  const tabs = [{ key: "code", label: tx(editorT(), "admin.js.ed_tab_code", "Code") }, { key: "visual", label: tx(editorT(), "admin.js.ed_tab_visual", "Visual") }, { key: "preview", label: tx(editorT(), "admin.js.ed_tab_preview", "Preview") }];
  if (opts.fields) tabs.unshift({ key: "fields", label: tx(editorT(), "admin.js.ed_tab_fields", "Fields") });
  const wrap = h("div", { class: "hm-ed hm-ed--html" });
  const list = h("div", { class: "hm-ed__tabs", role: "tablist", "aria-label": tx(editorT(), "admin.js.ed_html_how", "How to edit this HTML") });
  const panels = {};
  const tabEls = {};
  for (const t of tabs) {
    const tab = h("button", { type: "button", class: "hm-ed__btn hm-ed__tab", role: "tab", id: `${id}-tab-${t.key}`, "aria-controls": `${id}-panel-${t.key}`, "aria-selected": "false", tabindex: "-1", text: t.label });
    const panel = h("div", { role: "tabpanel", id: `${id}-panel-${t.key}`, "aria-labelledby": tab.id, hidden: true });
    tabEls[t.key] = tab;
    panels[t.key] = panel;
    list.append(tab);
    wrap.append(panel);
  }
  wrap.prepend(list);
  textarea.after(wrap);
  panels.code.append(textarea);

  let visual = null;
  let fields = null;
  let preview = null;
  let current = null;
  const select = (key, focus = false) => {
    if (current === "visual" && key !== "visual") visual?.sync?.();
    current = key;
    for (const t of tabs) {
      const on = t.key === key;
      tabEls[t.key].setAttribute("aria-selected", String(on));
      tabEls[t.key].setAttribute("tabindex", on ? "0" : "-1");
      panels[t.key].hidden = !on;
    }
    if (key === "visual") {
      if (!visual) visual = mountVisual(textarea, panels.visual);
      else visual.sync();
    } else if (key === "preview") {
      if (!preview) {
        // Sandboxed without allow-scripts, and the admin CSP forbids inline script: the page's own scripts never run here.
        preview = h("iframe", { class: "hm-ed__preview", sandbox: "", title: tx(editorT(), "admin.js.ed_html_preview", "HTML preview") });
        panels.preview.append(preview);
      }
      preview.srcdoc = textarea.value;
    } else if (key === "fields") {
      fields?.destroy?.();
      panels.fields.replaceChildren();
      fields = opts.fields(panels.fields, textarea);
    }
    if (focus) tabEls[key].focus();
  };
  list.addEventListener("click", (e) => {
    const t = e.target.closest?.('[role="tab"]');
    if (t) select(tabs.find((x) => tabEls[x.key] === t).key);
  });
  list.addEventListener("keydown", (e) => {
    const i = tabs.findIndex((t) => tabEls[t.key] === document.activeElement);
    if (i < 0) return;
    const to = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: tabs.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    select(tabs[(to + tabs.length) % tabs.length].key, true);
  });
  // A change made elsewhere (the canvas edited a text node) refreshes the visible tab.
  textarea.addEventListener("hm:external", () => {
    if (current === "visual") visual?.sync();
    else if (current === "preview") preview.srcdoc = textarea.value;
    else if (current === "fields") select("fields");
  });
  select(opts.fields ? "fields" : "code");
  return {
    select,
    destroy() {
      visual?.destroy();
      fields?.destroy?.();
      wrap.after(textarea);
      wrap.remove();
    },
  };
}

// ---- prose regions (html Fields) ----------------------------------------------------

/**
 * A compact Rich Text editor for one prose region of an html field, over a
 * detached textarea holding the region's inner html. Block ids/classes are
 * preserved; inline regions are one paragraph. onChange(inner) may return false
 * to refuse the write, and the editor then re-shows what is stored.
 * An inline region may also keep marks: ["underline", "code"] (with their buttons), and take no
 * line break (hardBreak: false: a heading is one line).
 */
export function mountProseRegion(container, innerHtml, { inline = false, marks = [], hardBreak = true, onChange, label = tx(editorT(), "admin.js.ed_rich_text", "Rich text") }) {
  const ta = h("textarea");
  ta.value = innerHtml;
  const content = h("div", { class: "hm-ed__content" });
  const wrap = h("div", { class: "hm-ed" });
  let stored = innerHtml;
  let lastHtml = null;
  const editor = new Editor({
    injectCSS: false,
    element: content,
    extensions: inline ? [...proseExtensions({ inline, marks, hardBreak }), SingleBlock.configure({ hardBreak })] : proseExtensions(),
    content: innerHtml,
    editorProps: {
      transformPastedHTML: inline ? (hardBreak ? flattenBlocks : (html) => flattenBlocks(html).replace(/<br\s*\/?>/gi, " ")) : undefined,
      transformPastedText: inline ? (t) => t.replace(/\s*[\r\n]+\s*/g, " ") : undefined,
      attributes: { role: "textbox", "aria-multiline": "true", "aria-label": label, class: "prose" },
    },
    onUpdate: ({ editor: ed }) => {
      const out = ed.getHTML();
      lastHtml = out;
      if (onChange(out) === false) {
        lastHtml = stored;
        ed.chain().setMeta("addToHistory", false).setContent(stored, { emitUpdate: false }).run();
      } else {
        stored = out;
      }
    },
  });
  const chain = () => editor.chain().focus();
  const specs = [
    { key: "bold", title: tx(editorT(), "admin.js.ed_bold", "Bold"), label: "B", run: () => chain().toggleBold().run(), active: (e) => e.isActive("bold") },
    { key: "italic", title: tx(editorT(), "admin.js.ed_italic", "Italic"), label: "I", run: () => chain().toggleItalic().run(), active: (e) => e.isActive("italic") },
    ...(marks.includes("underline") ? [{ key: "underline", title: tx(editorT(), "admin.js.ed_underline", "Underline"), label: "U", run: () => chain().toggleUnderline().run(), active: (e) => e.isActive("underline") }] : []),
    { key: "strike", title: tx(editorT(), "admin.js.ed_strike", "Strikethrough"), label: "S", run: () => chain().toggleStrike().run(), active: (e) => e.isActive("strike") },
    ...(marks.includes("code") ? [{ key: "code", title: tx(editorT(), "admin.js.ed_code_mark", "Code"), label: "</>", run: () => chain().toggleCode().run(), active: (e) => e.isActive("code") }] : []),
    ...(inline
      ? []
      : [2, 3, 4].map((level) => ({ key: `h${level}`, title: tx(editorT(), "admin.js.ed_heading_n", "H{level} heading", { level }), label: `H${level}`, run: () => chain().toggleHeading({ level }).run(), active: (e) => e.isActive("heading", { level }) }))),
    ...(inline
      ? []
      : [
          { key: "bullets", title: tx(editorT(), "admin.js.ed_bullets", "Bulleted list"), label: tx(editorT(), "admin.js.ed_lbl_list", "• List"), run: () => chain().toggleBulletList().run(), active: (e) => e.isActive("bulletList") },
          { key: "numbers", title: tx(editorT(), "admin.js.ed_numbers", "Numbered list"), label: tx(editorT(), "admin.js.ed_lbl_numbered", "Numbered"), run: () => chain().toggleOrderedList().run(), active: (e) => e.isActive("orderedList") },
          { key: "quote", title: tx(editorT(), "admin.js.ed_quote", "Quote"), label: tx(editorT(), "admin.js.ed_quote", "Quote"), run: () => chain().toggleBlockquote().run(), active: (e) => e.isActive("blockquote") },
          { key: "rule", title: tx(editorT(), "admin.js.ed_rule", "Horizontal rule"), label: tx(editorT(), "admin.js.ed_lbl_rule", "Rule"), run: () => chain().setHorizontalRule().run() },
        ]),
    { key: "link", title: tx(editorT(), "admin.js.ed_link", "Link"), label: tx(editorT(), "admin.js.ed_link", "Link"), run: () => link.open(), active: (e) => e.isActive("link") },
  ];
  const link = linkPopover(editor);
  const tb = toolbar(tx(editorT(), "admin.js.ed_formatting", "{label} formatting", { label }), specs);
  editor.on("transaction", () => tb.refresh(editor));
  // inline regions (one field of a form): the editable comes first in the tab order, the toolbar right after it
  if (inline) wrap.append(content, tb.bar, link.form);
  else wrap.append(tb.bar, link.form, content);
  container.append(wrap);
  tb.refresh(editor);
  return {
    editor,
    /** Shows html from outside (an in-frame edit, undo) without emitting and without history. */
    setHTML(html) {
      if (html === lastHtml) return;
      const current = lastHtml ?? editor.getHTML();
      if (normalizeHtml(html) === normalizeHtml(current)) {
        lastHtml = current;
        return;
      }
      lastHtml = html;
      stored = html;
      editor.chain().setMeta("addToHistory", false).setContent(html, { emitUpdate: false }).run();
    },
    destroy() {
      editor.destroy();
      wrap.remove();
    },
  };
}

export { createConvertContext, canRoundTripProse };
