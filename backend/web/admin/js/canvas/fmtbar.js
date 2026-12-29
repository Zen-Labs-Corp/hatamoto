// The formatting bar over a heading/text being edited on the canvas, and its link dialog: a lazy chunk,
// loaded on the first `selection` report. The bar is a sibling of the outline marks inside the stage
// (drawMarks rebuilds the marks, never this). Its buttons keep focus in the frame (pointerdown is
// prevented); only the link field takes focus, and the frame keeps the edit and its saved selection
// meanwhile. Format commands go out through canvas.format; nothing here reads or writes the page text.
import { h } from "@hm/builder/dom";
import { validateLinkURL } from "@hm/editor/links";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

const GAP = 6;
// [command, label, mark it shows as pressed, accessible name]
const BUTTONS = [
  ["bold", "B", "bold", tx(editorT(), "admin.js.ed_bold", "Bold")],
  ["italic", "I", "italic", tx(editorT(), "admin.js.ed_italic", "Italic")],
  ["underline", "U", "underline", tx(editorT(), "admin.js.ed_underline", "Underline")],
  ["strike", "S", "strike", tx(editorT(), "admin.js.ed_strike", "Strikethrough")],
  ["code", "</>", "code", tx(editorT(), "admin.js.ed_code_mark", "Code")],
  ["link", tx(editorT(), "admin.js.ed_link", "Link"), "link", tx(editorT(), "admin.js.ed_link", "Link")],
  ["clear", tx(editorT(), "admin.js.cv_lbl_clear", "Clear"), null, tx(editorT(), "admin.js.cv_clear_formatting", "Clear formatting")],
];
const KEYS = { bold: "Ctrl/Cmd+B", italic: "Ctrl/Cmd+I", underline: "Ctrl/Cmd+U", link: "Ctrl/Cmd+K" };
/** The tooltip of a bar button: its name and its shortcut. Pure. */
export const titleOf = (cmd, name) => (KEYS[cmd] ? tx(editorT(), "admin.js.cv_with_shortcut", "{name} ({keys})", { name, keys: KEYS[cmd] }) : name);
/** A heading takes only these; a text takes them all. */
export const HEADING_CMDS = ["bold", "italic", "link", "clear"];
export const cmdsFor = (kind) => (kind === "heading" ? HEADING_CMDS : BUTTONS.map(([cmd]) => cmd));

/**
 * Where the bar goes: centred above the selected range's box (document space, times the preview scale), below it when
 * there is no room above in the visible part of the stage (view: {top, height}, stage space), kept inside the view and
 * the stage's edges, and the bar never leaves the view: a range that fills it gets the bar over its words, not off-screen. Pure.
 */
export function placeBar({ rect, scale, barW, barH, stageW, view = { top: 0, height: Infinity } }) {
  const y0 = rect.y * scale;
  const y1 = (rect.y + rect.h) * scale;
  const above = y0 - barH - GAP;
  const want = above >= view.top ? above : y1 + GAP;
  const top = Math.max(view.top, Math.min(want, view.top + view.height - barH));
  const cx = (rect.x + rect.w / 2) * scale;
  return { top, left: Math.max(0, Math.min(cx - barW / 2, stageW - barW)) };
}

/**
 * Whether a selection report is a caret, not a range of text: the frame reports a caret as a zero-width rect, and
 * (in an empty block, where it has no caret box) as the element's own box. The bar shows only over a range. Pure.
 */
export function isCollapsed({ rect, el }) {
  return rect.w < 1 || (!!el && rect.x === el.x && rect.y === el.y && rect.w === el.w && rect.h === el.h);
}

/** What the link dialog does with the typed address: {href} to apply, or {error} to show. Pure. */
export function linkInput(raw) {
  const v = validateLinkURL(raw);
  return v.ok ? { href: v.href } : { error: v.error };
}

/** Mounts the bar in canvas.stage. pages() lists the addresses the link field offers (pages, then #anchors). Returns {show(selection), hide(), link()}. */
export function mountBar(canvas, { announce = () => {}, pages = () => [] } = {}) {
  let sel = null; // the latest selection report {id, rect, marks, el?, link?}
  let applied = 0; // when the link dialog last applied (ms), until the frame reports the result
  const frame = () => canvas.stage.querySelector("iframe:not(.hm-pe__frame--idle)");
  // Focusing a frame that already has focus blurs its editor in Chromium, which ends the edit: only after the link field had it.
  const refocus = () => {
    const f = frame();
    if (f && document.activeElement !== f) f.focus();
  };
  const send = (cmd, opts) => sel && canvas.format(sel.id, cmd, opts);

  const buttons = BUTTONS.map(([cmd, text, mark, name]) =>
    h("button", { type: "button", class: "hm-btn hm-btn--sm", "data-cmd": cmd, "aria-label": name, title: titleOf(cmd, name), "aria-pressed": mark ? "false" : null, "aria-expanded": cmd === "link" ? "false" : null, "aria-controls": cmd === "link" ? "hm-fmt-link" : null, text }),
  );
  const linkBtn = buttons[BUTTONS.findIndex(([cmd]) => cmd === "link")];
  const href = h("input", { type: "text", id: "hm-fmt-href", class: "hm-field__control", inputmode: "url", autocomplete: "off", "aria-describedby": "hm-fmt-err", placeholder: tx(editorT(), "admin.js.cv_link_placeholder", "https:// or /page") });
  const choices = h("datalist", { id: "hm-fmt-pages" });
  href.setAttribute("list", "hm-fmt-pages");
  const tab = h("input", { type: "checkbox", id: "hm-fmt-tab", class: "hm-field__box", role: "switch" });
  const error = h("p", { class: "hm-field__error", id: "hm-fmt-err", role: "alert", hidden: true });
  const form = h("form", { class: "hm-pe__fmt-link", id: "hm-fmt-link", hidden: true, "aria-label": tx(editorT(), "admin.js.cv_link_form", "Link") },
    h("label", { class: "hm-pe__fmt-addr", for: "hm-fmt-href", text: tx(editorT(), "admin.js.ed_link_address", "Link address") }), href, choices,
    h("label", { class: "hm-field__check hm-switch hm-pe__fmt-tab", for: "hm-fmt-tab" }, tab, h("span", { text: tx(editorT(), "admin.js.cv_open_new_tab", "Open in new tab") })),
    h("button", { type: "submit", class: "hm-btn hm-btn--sm hm-btn--primary", text: tx(editorT(), "admin.js.ed_apply", "Apply") }),
    h("button", { type: "button", class: "hm-btn hm-btn--sm", "data-cmd": "unlink", text: tx(editorT(), "admin.js.cv_remove_link", "Remove link") }),
    error,
  );
  const bar = h("div", { class: "hm-pe__fmt", role: "toolbar", "aria-label": tx(editorT(), "admin.js.cv_text_formatting", "Text formatting"), hidden: true }, h("div", { class: "hm-pe__fmt-row" }, ...buttons), form);

  const reveal = () => {
    const shows = cmdsFor(sel.kind);
    buttons.forEach((b, i) => (b.hidden = !shows.includes(BUTTONS[i][0])));
    bar.hidden = false;
    buttons.forEach((b, i) => BUTTONS[i][2] && b.setAttribute("aria-pressed", String(sel.marks.includes(BUTTONS[i][2]))));
    place();
  };
  const place = () => {
    if (!sel || bar.hidden) return;
    const scroller = canvas.stage.parentElement;
    const inset = canvas.inset ?? 0; // the sticky strip covers the top of the scroller
    const view = scroller ? { top: scroller.scrollTop - canvas.stage.offsetTop + inset, height: scroller.clientHeight - inset } : undefined;
    const { top, left } = placeBar({ rect: sel.rect, scale: canvas.scale, barW: bar.offsetWidth, barH: bar.offsetHeight, stageW: canvas.stage.clientWidth, view });
    bar.style.top = `${top}px`;
    bar.style.left = `${left}px`;
  };
  const closeLink = (back) => {
    form.hidden = true;
    error.hidden = true;
    href.removeAttribute("aria-invalid");
    linkBtn.setAttribute("aria-expanded", "false");
    if (back) refocus();
  };
  const hide = () => {
    sel = null;
    bar.hidden = true;
    closeLink(false);
  };

  // Buttons and the dialog's labels and padding must not take focus: a press on a label would move it to <main>, which the
  // focusout below reads as leaving the dialog. The label still activates its checkbox, which takes the focus itself.
  const keepFocus = (e) => {
    if (e.target !== href && e.target !== tab) e.preventDefault();
  };
  bar.addEventListener("pointerdown", keepFocus);
  bar.addEventListener("mousedown", keepFocus);
  bar.addEventListener("click", (e) => {
    const cmd = e.target.closest?.("button[data-cmd]")?.dataset.cmd;
    if (!cmd) return;
    if (cmd === "link") return openLink();
    if (cmd === "unlink") closeLink(true);
    send(cmd);
    if (cmd !== "unlink") refocus();
  });
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const r = linkInput(href.value);
    if (r.error) {
      error.textContent = r.error;
      error.hidden = false;
      href.setAttribute("aria-invalid", "true");
      href.focus();
      return;
    }
    send("link", { href: r.href, newTab: tab.checked });
    closeLink(true);
    applied = Date.now(); // announced when the frame reports the link under the selection (a collapsed caret outside a link applies nothing)
  });
  // tabbing out of the dialog into the page ends the edit instead of leaving it open behind the focus
  form.addEventListener("focusout", (e) => {
    const to = e.relatedTarget;
    if (to && !bar.contains(to) && to !== frame()) {
      send("done");
      hide();
    }
  });
  form.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    e.preventDefault();
    e.stopPropagation();
    closeLink(true);
  });
  // a press anywhere outside the bar and the preview ends the edit (a press in the frame never reaches this document)
  document.addEventListener("pointerdown", (e) => {
    if (sel && !bar.contains(e.target) && !canvas.stage.contains(e.target)) {
      send("done");
      hide();
    }
  }, true);
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(place).observe(canvas.stage);
  canvas.stage.parentElement?.addEventListener("scroll", place, { passive: true }); // the visible part of the stage moved

  function openLink() {
    if (!sel) return;
    reveal(); // Ctrl/Cmd+K from a caret: the bar is hidden then
    error.hidden = true;
    href.removeAttribute("aria-invalid");
    href.value = sel.link?.href ?? ""; // the link under the selection, else nothing carried over from the last one
    choices.replaceChildren(...pages().map((o) => h("option", { value: o })));
    tab.checked = !!sel.link?.blank;
    linkBtn.setAttribute("aria-expanded", "true");
    form.hidden = false;
    place();
    href.focus();
    href.select();
  }
  canvas.stage.append(bar);

  return {
    show(s) {
      sel = s;
      if (isCollapsed(s) && form.hidden) bar.hidden = true; // typing: no bar over the line; the link form keeps it
      else reveal();
      if (applied && Date.now() - applied < 1500 && s.marks.includes("link")) announce(tx(editorT(), "admin.js.cv_link_applied", "Link applied"));
      applied = 0;
    },
    hide,
    link: openLink,
  };
}
