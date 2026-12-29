// The designer's shortcut list for the help sheet, in the shape of the page builder's
// (builder/keys.js): [group, [[keys, what], ...]]. Key chords are data; the group titles and descriptions are read
// from the page's forms owner element (tx). Keep it in step with keymap.js.
import { tx } from "@hm/shelllogic";

const fdT = () => globalThis.document?.querySelector?.("[data-hm-fd-t]");

export const GROUPS = [
  [
    tx(fdT(), "admin.js.fd_keys_fields", "Fields"),
    [
      ["Alt + Up / Down", tx(fdT(), "admin.js.fd_key_move", "Move the field")],
      ["Ctrl/Cmd + D", tx(fdT(), "admin.js.fd_key_duplicate", "Duplicate")],
      ["Delete", tx(fdT(), "admin.js.fd_key_delete", "Delete the field")],
      ["Up / Down", tx(fdT(), "admin.js.fd_key_prev_next", "Select previous / next")],
      ["Esc", tx(fdT(), "admin.js.fd_key_deselect", "Deselect")],
    ],
  ],
  [
    tx(fdT(), "admin.js.fd_keys_edit", "Edit"),
    [
      ["Ctrl/Cmd + Z", tx(fdT(), "admin.js.fd_key_undo", "Undo")],
      ["Ctrl/Cmd + Shift + Z or Ctrl + Y", tx(fdT(), "admin.js.fd_key_redo", "Redo")],
      ["Ctrl/Cmd + S", tx(fdT(), "admin.js.fd_key_save", "Save")],
      ["?", tx(fdT(), "admin.js.fd_key_help", "Show this list")],
    ],
  ],
];

// The same shortcuts as a table of key caps for the inspector's idle view: [[combo, ...], what].
// A combo is key names; "Mod" is Cmd on a Mac and Ctrl elsewhere. Keep it in step with keymap.js.
export const KEYS = [
  [[["Mod", "S"]], tx(fdT(), "admin.js.fd_key_save", "Save")],
  [[["Mod", "Z"], ["Mod", "Shift", "Z"]], tx(fdT(), "admin.js.fd_key_undo_redo", "Undo, redo")],
  [[["Up"], ["Down"]], tx(fdT(), "admin.js.fd_key_select_field", "Select previous or next field")],
  [[["Alt", "Up"], ["Alt", "Down"]], tx(fdT(), "admin.js.fd_key_move_selected", "Move the selected field")],
  [[["Mod", "D"]], tx(fdT(), "admin.js.fd_key_duplicate", "Duplicate")],
  [[["Delete"]], tx(fdT(), "admin.js.fd_key_remove", "Remove the field")],
  [[["Esc"]], tx(fdT(), "admin.js.fd_key_deselect", "Deselect")],
  [[["?"]], tx(fdT(), "admin.js.fd_key_help", "Show this list")],
];

export const isMac = () => /Mac|iPhone|iPad/.test(globalThis.navigator?.platform || globalThis.navigator?.userAgent || "");

const MAC = { Mod: "⌘", Shift: "⇧", Alt: "⌥", Up: "↑", Down: "↓" };
const MAC_ORDER = ["Alt", "Shift", "Mod"]; // the Mac way: Option, Shift, Command, then the key
const OTHER = { Mod: "Ctrl", Up: "↑", Down: "↓" };

/** One combo as the text of a key cap: "⇧⌘Z" on a Mac, "Ctrl+Shift+Z" elsewhere. */
export function keyCap(combo, mac = isMac()) {
  if (!mac) return combo.map((k) => OTHER[k] ?? k).join("+");
  const mods = MAC_ORDER.filter((m) => combo.includes(m));
  return [...mods, ...combo.filter((k) => !MAC_ORDER.includes(k))].map((k) => MAC[k] ?? k).join("");
}
