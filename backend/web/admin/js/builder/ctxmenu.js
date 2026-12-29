// The element actions menu (right-click, Shift+F10, the menu key): a lazy chunk. menuItems is
// the pure availability model; openMenu builds an hm-menu popover at a point. The popover has
// no opener, so it is placed here and focus goes back through restore() when it closes.
import { h, focusKept } from "@hm/builder/dom";
import { find } from "@hm/builder/store";
import { hideTarget } from "@hm/builder/selinfo";
import { hiddenAt } from "@hm/builder/bp";
import { canMakeBlock } from "@hm/builder/reuseops";
import { canWrap, canUnwrap, pastePoint, topmost } from "@hm/builder/clipops";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const MOD = /Mac|iPhone|iPad/.test(globalThis.navigator?.platform ?? "") ? "⌘" : "Ctrl+";

/**
 * The menu rows for a selection: [{id, label, shortcut?, disabled?, danger?}] and {sep: true} dividers.
 * id is the screen action the row runs. ctx: {doc, selection (ids), selected (primary), kinds, reuse (templates and blocks on), device (the width being edited)}.
 */
export function menuItems({ doc, selection, selected, kinds, reuse, device = "base" }) {
  const node = find(doc, selected);
  if (!node) return [];
  const top = topmost(doc, selection);
  const one = selection.length === 1;
  const row = (id, label, shortcut, extra = {}) => ({ id, label, ...(shortcut ? { shortcut: shortcut.replace("^", MOD) } : {}), ...extra });
  return [
    row("inspect", tx(bsT(), "admin.js.bs_menu_edit", "Edit"), "Enter", { disabled: !one }),
    row("togglehide", hiddenAt(find(doc, hideTarget(doc, selected, device)) ?? node, device) ? tx(bsT(), "admin.js.bs_menu_show", "Show on this device") : tx(bsT(), "admin.js.bs_menu_hide", "Hide on this device"), "H"),
    { sep: true },
    row("copynode", tx(bsT(), "admin.js.bs_menu_copy", "Copy"), "^C"),
    row("cutnode", tx(bsT(), "admin.js.bs_menu_cut", "Cut"), "^X"),
    row("pastenode", tx(bsT(), "admin.js.bs_menu_paste_after", "Paste after"), "^V"),
    row("pasteinside", tx(bsT(), "admin.js.bs_menu_paste_inside", "Paste inside"), "", { disabled: !one || !pastePoint(doc, selected, kinds, true) }),
    row("duplicate", tx(bsT(), "admin.js.bs_menu_duplicate", "Duplicate"), "^D"),
    row("addafter", tx(bsT(), "admin.js.bs_menu_insert_after", "Insert after"), "", { disabled: !one }),
    { sep: true },
    row("rename", tx(bsT(), "admin.js.bs_menu_rename", "Rename"), "F2", { disabled: !one }),
    row("wrap", tx(bsT(), "admin.js.bs_menu_wrap", "Wrap in container"), "^G", { disabled: !canWrap(doc, selection) }),
    row("unwrap", tx(bsT(), "admin.js.bs_menu_unwrap", "Unwrap"), "^⇧G", { disabled: !canUnwrap(doc, selection) }),
    row("copystyle", tx(bsT(), "admin.js.bs_menu_copy_style", "Copy style"), "", { disabled: !one }),
    row("pastestyle", tx(bsT(), "admin.js.bs_menu_paste_style", "Paste style"), "", { disabled: !one }),
    row("restore", tx(bsT(), "admin.js.bs_menu_restore", "Restore from an earlier version…"), "", { disabled: !one }),
    ...(reuse ? [{ sep: true }, row("savetpl", tx(bsT(), "admin.js.bs_save_template", "Save as template…"), "", { disabled: !one }), row("mkblock", tx(bsT(), "admin.js.bs_make_component", "Make component…"), "", { disabled: !one || !canMakeBlock(doc, selected, kinds) })] : []),
    { sep: true },
    row("remove", top.length > 1 ? txn(bsT(), "admin.js.bs_menu_delete_n", top.length, "Delete {n} elements", "Delete {n} element") : tx(bsT(), "admin.js.bs_menu_delete", "Delete"), "Del", { danger: true }),
  ];
}

/**
 * Opens the menu at the page point (x, y). onPick(id) runs after the menu has closed and focus is back;
 * restore() puts focus where the person was. Resolves when the popover is shown.
 */
export function openMenu({ items, x, y, onPick, restore }) {
  let pending = null;
  const rows = items.map((it) =>
    it.sep
      ? h("div", { role: "separator" })
      : h("button", { type: "button", role: "menuitem", disabled: it.disabled, "data-tone": it.danger ? "danger" : false, onclick: () => {
          pending = it.id;
          m.hidePopover();
        } }, h("span", { text: it.label }), it.shortcut && h("span", { class: "hm-menu__key", text: it.shortcut })),
  );
  const m = h("div", { class: "hm-menu", popover: "auto", role: "menu", "aria-label": tx(bsT(), "admin.js.bs_menu_aria", "Element actions") }, ...rows);
  const keptFocus = focusKept(m);
  m.addEventListener("toggle", (e) => {
    if (e.newState !== "closed") return;
    m.remove();
    if (keptFocus()) restore?.();
    if (pending) onPick(pending);
  });
  document.body.append(m);
  m.showPopover();
  const vw = document.documentElement.clientWidth;
  m.style.left = `${Math.max(8, Math.min(x, vw - m.offsetWidth - 8))}px`;
  m.style.top = `${Math.max(8, Math.min(y, innerHeight - m.offsetHeight - 8))}px`;
}
