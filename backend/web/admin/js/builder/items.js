// The Items panel of the Content tab: the entries of Tabs, Accordion and Gallery (child elements) and of a List (its lines).
// Add item, Move up, Move down and Delete are the existing insert / move / remove / setProp ops, one commit each.
// A lazy chunk. Run: node --test scripts/admin-qa/unit/builder-items.test.mjs
import { h, actButton } from "@hm/builder/dom";
import { find } from "@hm/builder/store";
import { moveOp } from "@hm/builder/navigator";
import { makeNode } from "@hm/builder/palette";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** Which kinds have child items, with the prop that names an item and the word for it. */
export const ITEM_KINDS = { tabs: { child: "tabpanel", prop: "label", word: "tab" }, accordion: { child: "accorditem", prop: "title", word: "item" }, gallery: { child: "image", prop: "alt", word: "image" } };

/** The child-item sentences for one word (ITEM_KINDS[*].word): whole sentences per word, so a pack can inflect. Read at call time. */
export function itemWords(word) {
  switch (word) {
    case "tab":
    return {
      select: (name) => tx(bsT(), "admin.js.bs_it_select_tab", "Select tab {name}", { name }),
      up: (name) => tx(bsT(), "admin.js.bs_it_move_tab_up", "Move tab {name} up", { name }),
      down: (name) => tx(bsT(), "admin.js.bs_it_move_tab_down", "Move tab {name} down", { name }),
      del: (name) => tx(bsT(), "admin.js.bs_it_delete_tab", "Delete tab {name}", { name }),
      hlMove: () => tx(bsT(), "admin.js.bs_it_hl_move_tab", "Move tab"),
      hlDelete: () => tx(bsT(), "admin.js.bs_it_hl_delete_tab", "Delete tab"),
      add: () => tx(bsT(), "admin.js.bs_it_add_tab", "Add tab"),
      hlAdd: () => tx(bsT(), "admin.js.bs_it_hl_add_tab", "Add tab"),
      added: () => tx(bsT(), "admin.js.bs_it_tab_added", "Tab added"),
    };
    case "image":
    return {
      select: (name) => tx(bsT(), "admin.js.bs_it_select_image", "Select image {name}", { name }),
      up: (name) => tx(bsT(), "admin.js.bs_it_move_image_up", "Move image {name} up", { name }),
      down: (name) => tx(bsT(), "admin.js.bs_it_move_image_down", "Move image {name} down", { name }),
      del: (name) => tx(bsT(), "admin.js.bs_it_delete_image", "Delete image {name}", { name }),
      hlMove: () => tx(bsT(), "admin.js.bs_it_hl_move_image", "Move image"),
      hlDelete: () => tx(bsT(), "admin.js.bs_it_hl_delete_image", "Delete image"),
      add: () => tx(bsT(), "admin.js.bs_it_add_image", "Add image"),
      hlAdd: () => tx(bsT(), "admin.js.bs_it_hl_add_image", "Add image"),
      added: () => tx(bsT(), "admin.js.bs_it_image_added", "Image added"),
    };
    default:
    return {
      select: (name) => tx(bsT(), "admin.js.bs_it_select_item", "Select item {name}", { name }),
      up: (name) => tx(bsT(), "admin.js.bs_it_move_item_up", "Move item {name} up", { name }),
      down: (name) => tx(bsT(), "admin.js.bs_it_move_item_down", "Move item {name} down", { name }),
      del: (name) => tx(bsT(), "admin.js.bs_it_delete_item", "Delete item {name}", { name }),
      hlMove: () => tx(bsT(), "admin.js.bs_it_hl_move_item", "Move item"),
      hlDelete: () => tx(bsT(), "admin.js.bs_it_hl_delete_item", "Delete item"),
      add: () => tx(bsT(), "admin.js.bs_it_add_item", "Add item"),
      hlAdd: () => tx(bsT(), "admin.js.bs_it_hl_add_item", "Add item"),
      added: () => tx(bsT(), "admin.js.bs_it_item_added", "Item added"),
    };
  }
}

/** The visible name of the i-th child item. */
export const itemName = (kid, prop, i) => String(kid.p?.[prop] ?? "").trim() || (kid.t === "image" ? String(kid.p?.src ?? "").split("/").pop() : "") || tx(bsT(), "admin.js.bs_it_item_n", "Item {n}", { n: i + 1 });

/** The lines of a List's items prop, and back. */
export const linesOf = (text) => (text === "" || text == null ? [] : String(text).split("\n"));
export const swapLines = (lines, i, by) => {
  const j = i + by;
  if (j < 0 || j >= lines.length) return lines;
  const out = [...lines];
  [out[i], out[j]] = [out[j], out[i]];
  return out;
};

/**
 * itemsPanel(node, {api, commit, draw}) -> element | null (kinds without items).
 * Child items: Add item (the kind's default child) / Move up / Move down / Delete; a name button selects the child.
 * List: one text field per line with the same buttons, written back as the items prop.
 */
export function itemsPanel(node, { api, commit, draw }) {
  const spec = ITEM_KINDS[node.t];
  if (!spec && node.t !== "list") return null;
  const word = spec?.word ?? "item";
  const box = h("div", { class: "hm-bs-items", role: "group", "aria-label": tx(bsT(), "admin.js.bs_it_items", "Items") });
  const again = (focus) => {
    draw();
    document.querySelector?.(`[data-hm-items-focus="${focus}"]`)?.focus?.();
  };
  const btn = (label, name, disabled, onclick) => {
    const b = actButton(label, { class: "hm-bs-item__b", "aria-label": name, onclick });
    if (disabled) b.disabled = true;
    return b;
  };
  const list = h("ol", { class: "hm-bs-items__list" });

  if (node.t === "list") {
    const w = itemWords("item");
    const now = () => linesOf(find(api.getDoc(), node.id)?.p?.items); // read at click time: a line edit commits without a redraw
    const lines = now();
    const write = (next, label, say) => {
      if (commit([{ op: "setProp", id: node.id, key: "items", value: next.length ? next.join("\n") : null }], { label })) {
        say && api.announce(say);
        again("add");
      }
    };
    lines.forEach((text, i) => {
      const id = `hm-bs-li${i}-${node.id}`;
      const input = h("input", { id, type: "text", class: "hm-field__control", "aria-label": tx(bsT(), "admin.js.bs_it_item_n", "Item {n}", { n: i + 1 }), "data-hm-items-focus": `i${i}` });
      input.value = text;
      input.addEventListener("change", () => {
        const next = [...linesOf(find(api.getDoc(), node.id)?.p?.items)];
        next[i] = input.value;
        commit([{ op: "setProp", id: node.id, key: "items", value: next.join("\n") }], { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: tx(bsT(), "admin.js.bs_it_items", "Items") }) });
      });
      list.append(
        h("li", { class: "hm-bs-item" }, input,
          btn(tx(bsT(), "admin.js.bs_it_move_up", "Move up"), w.up(String(i + 1)), i === 0, () => write(swapLines(now(), i, -1), w.hlMove(), tx(bsT(), "admin.js.bs_it_item_moved_up", "Item {n} moved up", { n: i + 1 }))),
          btn(tx(bsT(), "admin.js.bs_it_move_down", "Move down"), w.down(String(i + 1)), i === lines.length - 1, () => write(swapLines(now(), i, 1), w.hlMove(), tx(bsT(), "admin.js.bs_it_item_moved_down", "Item {n} moved down", { n: i + 1 }))),
          btn(tx(bsT(), "admin.js.bs_it_delete", "Delete"), w.del(String(i + 1)), false, () => write(now().filter((_, k) => k !== i), w.hlDelete(), tx(bsT(), "admin.js.bs_it_item_deleted", "Item {n} deleted", { n: i + 1 })))),
      );
    });
    box.append(list, actButton(w.add(), { "data-hm-items-focus": "add", onclick: () => write([...now(), ""], w.hlAdd(), w.added()) }));
    return box;
  }

  const w = itemWords(word);
  const kids = node.c ?? [];
  const go = (ops, label, say) => commit(ops, { label }) && (api.announce(say), again("add"));
  kids.forEach((kid, i) => {
    const name = itemName(kid, spec.prop, i);
    const pick = actButton(name, { class: "hm-bs-item__name", "aria-label": w.select(name), onclick: () => api.select(kid.id) });
    const move = (action, by) => {
      const op = moveOp(api.getDoc(), kid.id, action);
      return btn(by < 0 ? tx(bsT(), "admin.js.bs_it_move_up", "Move up") : tx(bsT(), "admin.js.bs_it_move_down", "Move down"), by < 0 ? w.up(name) : w.down(name), !op, () => go([op], w.hlMove(), by < 0 ? tx(bsT(), "admin.js.bs_it_name_moved_up", "{name} moved up", { name }) : tx(bsT(), "admin.js.bs_it_name_moved_down", "{name} moved down", { name })));
    };
    list.append(h("li", { class: "hm-bs-item" }, pick, move("moveup", -1), move("movedown", 1), btn(tx(bsT(), "admin.js.bs_it_delete", "Delete"), w.del(name), false, () => go([{ op: "remove", id: kid.id }], w.hlDelete(), tx(bsT(), "admin.js.bs_it_name_deleted", "{name} deleted", { name })))));
  });
  box.append(list, actButton(w.add(), { "data-hm-items-focus": "add", onclick: () => go([{ op: "insert", parent: node.id, index: kids.length, node: makeNode({ kind: spec.child }, api.kinds) }], w.hlAdd(), w.added()) }));
  return box;
}
