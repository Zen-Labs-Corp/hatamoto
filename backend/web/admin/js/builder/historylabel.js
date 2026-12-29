// History labels (a lazy chunk, loaded when idle): "Insert Heading", "Delete Container", "Move Button",
// "Change Text colour (Tablet)". Derived from the ops and the document BEFORE the commit, so a removed
// element can still be named. Callers that pass a specific label ("Paste 3 elements") keep it.
import { find } from "@hm/builder/store";
import { BP_NAME, NAMES } from "@hm/builder/bp";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const GENERIC = new Set(["Add", "Insert", "Move", "Remove", "Delete", "Duplicate", "Style", "Change"]);

/** Whether a label is missing or only a verb the derivation replaces ("Edit text" too). */
export const isGeneric = (l) => !l || GENERIC.has(l) || /^Edit \w+$/.test(l);

const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1).replace(/_/g, " ");

/**
 * The label for ops committed on `before`. ctx = {kindName(kind), label} where label is the caller's own (generic) one.
 * The first op decides the verb; several elements of one kind of op read "<verb> N elements".
 */
export function derive(ops, before, { kindName, label = "" }) {
  const o = ops[0];
  if (!o) return label;
  const nameOf = (n) => (n ? kindName(n.t) : tx(bsT(), "admin.js.bs_hl_element", "element"));
  const ids = (op) => new Set(ops.filter((x) => x.op === op).map((x) => x.id ?? x.node?.id));
  switch (o.op) {
    case "insert": {
      const dup = label === "Duplicate";
      const n = ids("insert").size;
      if (n > 1) return dup ? txn(bsT(), "admin.js.bs_hl_duplicate_n", n, "Duplicate {n} elements", "Duplicate {n} element") : txn(bsT(), "admin.js.bs_hl_insert_n", n, "Insert {n} elements", "Insert {n} element");
      return dup ? tx(bsT(), "admin.js.bs_hl_duplicate", "Duplicate {name}", { name: nameOf(o.node) }) : tx(bsT(), "admin.js.bs_hl_insert", "Insert {name}", { name: nameOf(o.node) });
    }
    case "remove": {
      const n = ids("remove").size;
      return n > 1 ? txn(bsT(), "admin.js.bs_hl_delete_n", n, "Delete {n} elements", "Delete {n} element") : tx(bsT(), "admin.js.bs_hl_delete", "Delete {name}", { name: nameOf(find(before, o.id)) });
    }
    case "move": {
      const n = ids("move").size;
      return n > 1 ? txn(bsT(), "admin.js.bs_hl_move_n", n, "Move {n} elements", "Move {n} element") : tx(bsT(), "admin.js.bs_hl_move", "Move {name}", { name: nameOf(find(before, o.id)) });
    }
    case "setStyle": {
      const keys = new Set(ops.filter((x) => x.op === "setStyle").map((x) => x.key));
      if (keys.size > 1) return tx(bsT(), "admin.js.bs_hl_change_style", "Change style");
      const prop = NAMES[o.key] ?? o.key;
      return o.bp && o.bp !== "base" ? tx(bsT(), "admin.js.bs_hl_change_at", "Change {prop} ({device})", { prop, device: BP_NAME[o.bp] ?? o.bp }) : tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop });
    }
    case "setProp":
      return tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: o.key === "text" ? "text" : cap(o.key).toLowerCase() });
    case "setBind":
      return tx(bsT(), "admin.js.bs_hl_bind", "Bind {prop}", { prop: cap(o.key).toLowerCase() });
    default:
      return label;
  }
}
