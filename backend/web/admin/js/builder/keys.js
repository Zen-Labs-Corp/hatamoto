// The shortcut sheet dialog (a lazy chunk, loaded on first "?"): grouped rows and a search box.
// The key -> action table is keymap.js.
import { h } from "@hm/builder/dom";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");
// The sheet chrome is shared with the forms designer (forms/screen.js opens createSheet with its own rows).
const ownerT = () => globalThis.document?.querySelector?.("[data-hm-bs-t],[data-hm-fd-t]");

/** [group, [[keys, what]...]] in reading order. */
export const GROUPS = [
  [
    tx(bsT(), "admin.js.bs_keys_insert", "Insert"),
    [
      ["/ or A", tx(bsT(), "admin.js.bs_key_insert_section", "Insert a section after the selection (/); open the Insert tab (A)")],
      ["Ctrl/Cmd + K", tx(bsT(), "admin.js.bs_key_search", "Search elements, patterns and commands")],
      [tx(bsT(), "admin.js.bs_key_enter_search", "Enter in the Insert search"), tx(bsT(), "admin.js.bs_key_insert_first", "Insert the first result shown")],
      [tx(bsT(), "admin.js.bs_key_shift_enter_search", "Shift + Enter in the Insert search"), tx(bsT(), "admin.js.bs_key_insert_keep", "Insert it and keep the search open for the next one")],
      ["Ctrl/Cmd + C / X / V", tx(bsT(), "admin.js.bs_key_clipboard", "Copy, cut and paste elements (paste goes after the selected one)")],
      ["Ctrl/Cmd + D", tx(bsT(), "admin.js.bs_key_duplicate", "Duplicate the element")],
    ],
  ],
  [
    tx(bsT(), "admin.js.bs_keys_select", "Select and move"),
    [
      ["Up / Down", tx(bsT(), "admin.js.bs_key_prev_next", "Select the previous / next element in the Navigator; on the page, the previous / next section")],
      ["Esc", tx(bsT(), "admin.js.bs_key_parent", "Select the parent of the selected element")],
      ["Left / Right", tx(bsT(), "admin.js.bs_key_collapse", "Collapse / expand, or go to the parent / first child")],
      ["Home / End", tx(bsT(), "admin.js.bs_key_first_last", "Select the first / last element")],
      ["Ctrl/Cmd + A", tx(bsT(), "admin.js.bs_key_siblings", "Select the element and its siblings")],
      ["Alt + Up / Down", tx(bsT(), "admin.js.bs_key_move", "Move the element among its siblings")],
      ["Alt + Left", tx(bsT(), "admin.js.bs_key_outdent", "Outdent: move it out, after its parent")],
      ["Alt + Right", tx(bsT(), "admin.js.bs_key_indent", "Indent: move it into the previous container")],
      ["Enter", tx(bsT(), "admin.js.bs_key_edit", "Edit the selected element in the inspector (Navigator); on the page, edit its text (a click on selected text does too) or select its first child")],
      ["Shift + F10 or Menu key", tx(bsT(), "admin.js.bs_key_menu", "Open the element's actions menu")],
    ],
  ],
  [
    tx(bsT(), "admin.js.bs_keys_edit", "Edit"),
    [
      [tx(bsT(), "admin.js.bs_key_enter_typing", "Enter while typing"), tx(bsT(), "admin.js.bs_key_paragraph", "New paragraph; in a Heading, ends the edit (Shift + Enter in a Text: a line break)")],
      [tx(bsT(), "admin.js.bs_key_format_typing", "Ctrl/Cmd + B / I / U / K while typing"), tx(bsT(), "admin.js.bs_key_format", "Bold, italic, underline, link")],
      ["F2", tx(bsT(), "admin.js.bs_key_rename", "Rename the element in the Navigator")],
      ["Delete", tx(bsT(), "admin.js.bs_key_delete", "Delete the element")],
      ["Backspace", tx(bsT(), "admin.js.bs_key_backspace", "Delete the element (on the page or in the Navigator)")],
      ["H", tx(bsT(), "admin.js.bs_key_hide", "Hide or show the element at the current screen width (in the Navigator)")],
      ["Ctrl/Cmd + G", tx(bsT(), "admin.js.bs_key_wrap", "Wrap the selected elements in a container")],
      ["Ctrl/Cmd + Shift + G", tx(bsT(), "admin.js.bs_key_unwrap", "Unwrap a container: its elements take its place")],
      ["Ctrl/Cmd + Alt + C", tx(bsT(), "admin.js.bs_key_copy_style", "Copy the element's style")],
      ["Ctrl/Cmd + Alt + V", tx(bsT(), "admin.js.bs_key_paste_style", "Paste the copied style onto the element")],
      ["Ctrl/Cmd + S", tx(bsT(), "admin.js.bs_key_save", "Save")],
    ],
  ],
  [
    tx(bsT(), "admin.js.bs_keys_view", "View and device"),
    [
      ["Ctrl/Cmd + Alt + [ / ]", tx(bsT(), "admin.js.bs_key_panes", "Show or hide the Navigator / Inspector pane")],
      [tx(bsT(), "admin.js.bs_key_pane_edge", "Left / Right on a pane edge"), tx(bsT(), "admin.js.bs_key_resize", "Resize the pane (Shift for bigger steps, Home / End for the limits, Enter to reset)")],
      ["1 / 2 / 3", tx(bsT(), "admin.js.bs_key_widths", "Desktop / Tablet / Phone width")],
      ["?", tx(bsT(), "admin.js.bs_key_help", "Show this list")],
    ],
  ],
  [
    tx(bsT(), "admin.js.bs_keys_history", "History"),
    [
      ["Ctrl/Cmd + Z", tx(bsT(), "admin.js.bs_key_undo", "Undo")],
      ["Ctrl/Cmd + Shift + Z or Ctrl + Y", tx(bsT(), "admin.js.bs_key_redo", "Redo")],
      ["Ctrl/Cmd + H", tx(bsT(), "admin.js.bs_key_history", "Open the change history")],
    ],
  ],
];

/** Every [keys, what] row, in reading order. */
export const SHORTCUTS = GROUPS.flatMap(([, rows]) => rows);

/** The groups with only the rows whose keys or description contain every word of q; empty groups drop out. */
export function filterGroups(groups, q) {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return groups;
  return groups
    .map(([name, rows]) => [name, rows.filter(([keys, what]) => words.every((w) => `${keys} ${what}`.toLowerCase().includes(w)))])
    .filter(([, rows]) => rows.length);
}

/** The shortcut sheet: a modal <dialog> built once; open() shows it, Escape closes it. */
export function createSheet(groups = GROUPS) {
  const close = h("button", { type: "button", class: "hm-btn hm-btn--primary", text: tx(ownerT(), "admin.js.bs_sheet_close", "Close"), command: "close", commandfor: "hm-bs-sheet" });
  const search = h("input", { type: "search", class: "hm-field__control", id: "hm-bs-sheet-q", autocomplete: "off", placeholder: tx(ownerT(), "admin.js.bs_sheet_search_ph", "Search shortcuts…"), "aria-label": tx(ownerT(), "admin.js.bs_sheet_search", "Search shortcuts"), "aria-controls": "hm-bs-sheet-body" });
  // The list scrolls inside the dialog: it takes a Tab stop (a keyboard user scrolls it with the arrows) and a name, as axe requires of a scroll region.
  const body = h("div", { class: "hm-dialog__body", id: "hm-bs-sheet-body", tabindex: "0", role: "region", "aria-label": tx(ownerT(), "admin.js.bs_sheet_list", "Shortcut list") });
  const status = h("p", { class: "hm-visually-hidden", role: "status" });
  const dlg = h(
    "dialog",
    { class: "hm-dialog", id: "hm-bs-sheet", "aria-labelledby": "hm-bs-sheet-t", "data-size": "lg" },
    h("div", { class: "hm-dialog__panel" }, h("h2", { class: "hm-dialog__title", id: "hm-bs-sheet-t", text: tx(ownerT(), "admin.js.bs_sheet_title", "Keyboard shortcuts") }), h("div", { class: "hm-field hm-bs-sheet__q" }, search), status, body, h("div", { class: "hm-dialog__foot" }, close)),
  );
  /** One keycap per key: "Ctrl/Cmd + Z" -> [Ctrl/Cmd] + [Z]. A phrase ("Enter in the Insert search") stays plain text. The separators keep the row's text as it was. */
  const caps = (keys) => {
    const parts = keys.split(/( \+ | or | \/ )/);
    const isKey = (p, i) => i % 2 === 1 || !/\s/.test(p) || /^Menu key$/.test(p);
    return parts.every(isKey) ? parts.map((p, i) => (i % 2 ? p : h("kbd", { class: "hm-bs-key", text: p }))) : [keys];
  };
  function paint() {
    const shown = filterGroups(groups, search.value);
    body.replaceChildren(
      ...(shown.length
        ? shown.map(([name, rows]) => h("table", { class: "hm-bs-keys" }, h("caption", { class: "hm-bs-keys__g", text: name }), h("tbody", {}, ...rows.map(([keys, what]) => h("tr", {}, h("th", { scope: "row", class: "hm-bs-keys__k" }, ...caps(keys)), h("td", { text: what }))))))
        : [h("p", { class: "hm-muted", text: tx(ownerT(), "admin.js.bs_sheet_none", "No shortcuts match.") })]),
    );
    const count = shown.reduce((n, [, r]) => n + r.length, 0);
    status.textContent = search.value ? txn(ownerT(), "admin.js.bs_sheet_n", count, "{n} shortcuts", "{n} shortcut") : "";
  }
  search.addEventListener("input", paint);
  paint();
  document.body.append(dlg);
  return { open: () => !dlg.open && dlg.showModal(), el: dlg };
}
