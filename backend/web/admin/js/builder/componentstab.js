// The Components tab body (a lazy chunk, mounted the first time the rail tab shows): a search field and the
// site's components. A click or Enter on one inserts an instance at the insert point.
import { h } from "@hm/builder/dom";

/** The items whose name contains q (case-insensitive); all of them for a blank q. */
export const filterComponents = (items, q) => {
  const s = q.trim().toLowerCase();
  return s ? items.filter((i) => i.name.toLowerCase().includes(s)) : items;
};

/**
 * mountComponents(root, {items, onInsert, announce}) -> {repaint}
 * items() -> [{key, name, hint}]; onInsert(item, {keyboard}) inserts one; repaint() redraws from items().
 */
export function mountComponents(root, { items, onInsert, announce = () => {} }) {
  const search = h("input", { type: "search", class: "hm-field__control", id: "hm-bs-comps-q", placeholder: "Search components", autocomplete: "off", "aria-controls": "hm-bs-comps-list" });
  const list = h("ul", { class: "hm-bs-comps", id: "hm-bs-comps-list" });
  const empty = h("div", { class: "hm-bs-comps__empty" });
  const ico = () => document.querySelector?.("template[data-hm-bs-ico]")?.content?.querySelector('[data-ico="component"]')?.cloneNode(true) ?? null;
  const row = (i) =>
    h(
      "li",
      {},
      h("button", { type: "button", class: "hm-bs-pal__item hm-bs-comps__item", title: i.hint || "", onclick: (e) => onInsert(i, { keyboard: e.detail === 0 }) }, h("span", { class: "hm-bs-pal__ico", "aria-hidden": "true" }, ico()), h("span", { class: "hm-bs-pal__n", text: i.name })),
    );

  function repaint(say = false) {
    const all = items();
    const shown = filterComponents(all, search.value);
    list.replaceChildren(...shown.map(row));
    if (!all.length) empty.replaceChildren(h("p", { class: "hm-bs-pal__t", text: "No components yet" }), h("p", { class: "hm-muted", text: "Select an element on the page, then choose Make component in its toolbar or in the Inspector." }));
    else empty.replaceChildren(...(shown.length ? [] : [h("p", { class: "hm-muted", text: "Nothing matches." })]));
    search.hidden = !all.length;
    if (say) announce(`${shown.length} ${shown.length === 1 ? "match" : "matches"}`);
  }

  search.addEventListener("input", () => repaint(true));
  root.replaceChildren(h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: "hm-bs-comps-q", text: "Search components" }), search), list, empty);
  repaint();
  return { repaint: () => repaint() };
}
