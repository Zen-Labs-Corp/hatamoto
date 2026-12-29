// One label map for element kinds, shared by the navigator, canvas tag, palette and announcements.
// Tiny: it is on the first-paint path; names are read at call time, so the pack owner is found when it is needed.
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** The fixed names of kinds the server does not label. */
const fixName = (kind) => {
  switch (kind) {
    case "ref": return tx(bsT(), "admin.js.bs_kind_ref", "Component");
    case "component": return tx(bsT(), "admin.js.bs_kind_component", "Theme section");
    case "accorditem": return tx(bsT(), "admin.js.bs_kind_accorditem", "Accordion item");
    case "tabpanel": return tx(bsT(), "admin.js.bs_kind_tabpanel", "Tab panel");
    case "loopempty": return tx(bsT(), "admin.js.bs_kind_loopempty", "Empty state");
    case "richtext": return tx(bsT(), "admin.js.bs_kind_richtext", "Rich text");
    default: return undefined;
  }
};

/** kinds = boot.kinds [{kind, label}]. Returns kindName(kind) -> the kind's own label, else a plain title-cased name. */
export function makeKindNames(kinds = []) {
  const m = new Map(kinds.filter((k) => k.label).map((k) => [k.kind, k.label]));
  return (kind) => m.get(kind) ?? fixName(kind) ?? String(kind ?? "").replace(/^./, (c) => c.toUpperCase());
}

/** The row name of a component use. */
export const refName = (name) => tx(bsT(), "admin.js.bs_ref_name", "Component: {name}", { name });

/** Separates an element's name from its text in a row. */
export const SEP = " · ";
