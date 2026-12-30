// The Content and Advanced tab bodies of the inspector: native prop fields, the Bind
// control, the rich text prop and the component form. A lazy chunk (inspector.js loads
// it on first Content/Advanced draw) so first paint carries only the tab shell.
import { h, actButton, warnNote, switchRow } from "@hm/builder/dom";
import { find, unchanged } from "@hm/builder/store";
import { bindOps, unbindOps, sourcesFor, chipText, inLoop } from "@hm/builder/bindops";
import { keyOf, DOC_PROPS } from "@hm/builder/componentops";
import { seedNode } from "@hm/builder/palette";
import { plainLabel } from "@hm/builder/inspector";
import { MAX_FILTERS, MAX_DAYS, MAX_VALUE, attrsFor, sortable, opsFor, valueKind, cleanFilters, staleAfterSchemaChange } from "@hm/builder/loopattrs";
import { declFor, cleanParams, setCount, nextParams, filtersLabel, tooLong, MAX_PARAM_BYTES } from "@hm/builder/loopparams";
import { tx, txn } from "@hm/shelllogic";
import { adminURL } from "@hm/adminpath";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

export const PROP_NAMES = {
  text: tx(bsT(), "admin.js.bs_pn_text", "Text"),
  level: tx(bsT(), "admin.js.bs_pn_level", "Level"),
  href: tx(bsT(), "admin.js.bs_pn_href", "Link"),
  src: tx(bsT(), "admin.js.bs_pn_src", "Image address"),
  url: tx(bsT(), "admin.js.bs_pn_url", "Video address"),
  poster: tx(bsT(), "admin.js.bs_pn_poster", "Poster image"),
  linktext: tx(bsT(), "admin.js.bs_pn_linktext", "Link text"),
  count: tx(bsT(), "admin.js.bs_pn_count", "Number of columns"),
  slug: tx(bsT(), "admin.js.bs_pn_slug", "Form"),
  single: tx(bsT(), "admin.js.bs_pn_single", "Open one item at a time"),
  ordered: tx(bsT(), "admin.js.bs_pn_ordered", "Numbered"),
  alt: tx(bsT(), "admin.js.bs_pn_alt", "Alt text"),
  layout: tx(bsT(), "admin.js.bs_pn_layout", "Layout"),
  tag: tx(bsT(), "admin.js.bs_pn_tag", "HTML tag"),
  hidden: tx(bsT(), "admin.js.bs_pn_hidden", "Disabled (not rendered)"),
  decorative: tx(bsT(), "admin.js.bs_pn_decorative", "Decorative (no alt text needed)"),
};
const title = (s) => s.charAt(0).toUpperCase() + s.slice(1);
export const propName = (k) => plainLabel(PROP_NAMES[k] ?? title(k));
// Props edited on the Advanced tab, or not by a plain control at all.
const ADVANCED = new Set(["hidden", "tag", "v1"]);
const SKIP = new Set(["type", "content", "extra", "target", "rel"]); // target/rel: the element settings chunk
const INLINE = new Set(["heading", "text"]); // edited with the inline editor
const ITEMS = new Set(["tabs", "accordion", "gallery", "list"]); // the Items panel (items.js) edits their entries
// icon ids as names: "alert-circle" -> "Alert circle" (no preview: the client has no icon set)
const plainEnum = (v) => title(String(v).replaceAll("-", " "));

// The Contact button's own wording: the channel as labelled choices, the number/address field with its hint.
const CONTACT_CHANNELS = { whatsapp: "WhatsApp", call: tx(bsT(), "admin.js.bs_ct_call", "Phone"), sms: "SMS", email: tx(bsT(), "admin.js.bs_ct_email", "Email") };
// The Loop's Order choices as the client reads them (an unknown value shows as itself).
const LOOP_ORDERS = {
  newest: tx(bsT(), "admin.js.bs_ord_newest", "Newest"),
  oldest: tx(bsT(), "admin.js.bs_ord_oldest", "Oldest"),
  updated: tx(bsT(), "admin.js.bs_ord_updated", "Recently updated"),
  name: tx(bsT(), "admin.js.bs_ord_name", "Name"),
  name_desc: tx(bsT(), "admin.js.bs_ord_name_desc", "Name, Z to A"),
  manual: tx(bsT(), "admin.js.bs_ord_manual", "Manual order"),
  popular_7: tx(bsT(), "admin.js.bs_ord_popular_7", "Most viewed, last 7 days"),
  popular_30: tx(bsT(), "admin.js.bs_ord_popular_30", "Most viewed, last 30 days"),
  popular_90: tx(bsT(), "admin.js.bs_ord_popular_90", "Most viewed, last 90 days"),
};
const CONTACT_FIELDS = {
  to: { name: tx(bsT(), "admin.js.bs_ct_to", "Number / address"), placeholder: tx(bsT(), "admin.js.bs_ct_to_ph", "Blank = business profile"), help: tx(bsT(), "admin.js.bs_ct_to_help", "A phone number or an email address. Leave it blank to use the business profile.") },
  message: { name: tx(bsT(), "admin.js.bs_ct_message", "Prefilled message"), placeholder: tx(bsT(), "admin.js.bs_ct_message_ph", "Hello, I have a question"), help: "" },
  label: { name: tx(bsT(), "admin.js.bs_ct_label", "Label"), placeholder: tx(bsT(), "admin.js.bs_ct_label_ph", "Chat on WhatsApp"), help: "" },
};

// The order the Content tab lists a kind's props in: the first ones in this order, any other after them (as the server lists them).
const ORDER = { heading: ["text", "level"], button: ["text", "href"], image: ["src", "alt", "caption", "href", "lightbox"] };
/** The preview line of a Fact: the field's label and its stored value, from a /pick/fact-fields answer. */
export const factPreview = (data, path) => {
  const f = (data?.fields ?? []).find((x) => x.path === path);
  return f ? tx(bsT(), "admin.js.bs_fact_preview", "Preview: {label}: {value}", { label: f.label, value: f.value }) : "";
};

export const orderProps = (node, props) => {
  const first = ORDER[node.t];
  return first ? [...first.map((k) => props.find((p) => p.key === k)).filter(Boolean), ...props.filter((p) => !first.includes(p.key))] : props;
};

/** Which control a prop gets: the server's widget hint first, then its type; "src" props take a library picker. */
export function controlOf(p) {
  if (p.type === "boolean") return "check";
  if (p.enum?.length) return "select";
  if (p.type === "integer") return "number";
  const w = p.widget ?? "";
  if (w === "richtext" || w === "media" || w === "textarea" || w === "lines" || w === "code") return w;
  if (w.startsWith("datalist:")) return "datalist";
  return p.key === "src" ? "media" : "text";
}

/** Whether an image without alt text and not marked decorative needs the "Add alt text" warning. */
/** The props the Content group lists for a node (kind: its boot kinds-table row). */
export const contentProps = (node, kind) => (kind?.props ?? []).filter((p) => !ADVANCED.has(p.key) && !SKIP.has(p.key) && p.type !== "object" && p.type !== "array" && !(p.key === "html" && INLINE.has(node.t)) && !(node.t === "list" && p.key === "items"));

/** Whether the Content group has anything to show, decided from the kind and not from the DOM (a theme section's form and the Items panel arrive later). */
export const hasContent = (node, kind) => node.t === "ref" || node.t === "component" || ITEMS.has(node.t) || contentProps(node, kind).length > 0;

export const needsAlt = (node) => node.t === "image" && node.p?.decorative !== true && !(typeof node.p?.alt === "string" && node.p.alt.trim());

let uid = 0;
const filtersOpen = new Map(); // node id -> whether its Filters group was opened (a redraw rebuilds the panel)

/** The bound-data chip: the server-rendered mono badge cloned from its template, with the source text. */
function boundChip(root, id, text) {
  const chip = root.closest("[data-hm-builder]")?.querySelector("template[data-hm-bs-badge]")?.content.firstElementChild?.cloneNode(true);
  if (!chip) return h("span", { id, text });
  chip.id = id;
  chip.textContent = text;
  return chip;
}

/**
 * createContent(ctx) -> {propField, contentPanel, advancedPanel}
 * ctx: {api, root, visibilityGroup(node) (a promise of the Visibility group), commit, draw, kindInfo, gen() (the draw generation), pushRich(ctl), setFields(f)}
 */
export function createContent(ctx) {
  const { api, root, visibilityGroup, commit, draw, kindInfo, gen, pushRich, setFields } = ctx;

  const setProp = (id, key, value, opts = {}) => commit([{ op: "setProp", id, key, value }], { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: propName(key) }), ...opts });

  /** The ops for a change of a loop's From, Schema or Context: the sort and filters belong to the schema (and a query loop) they were set for, so they clear in the same step.
   * base: the loop's props before the change (the ones a typing run started with); while the run is on, they are written back or cleared again as the value changes. */
  const loopOps = (node, key, value, base) => {
    const ops = [{ op: "setProp", id: node.id, key, value }];
    if (node.t !== "loop" || !["from", "schema", "context"].includes(key) || !(base?.order_by || base?.filters)) return ops;
    const stale = staleAfterSchemaChange(base, { ...base, [key]: value });
    for (const k of ["order_by", "filters"]) ops.push({ op: "setProp", id: node.id, key: k, value: stale ? null : base[k] ?? null });
    return ops;
  };

  function propField(node, p) {
    const field = baseField(node, p);
    field.dataset.prop = p.key;
    if (p.key === "text" && INLINE.has(node.t) && !chipText(node, "text")) inlineField(node, field);
    return p.bind && api.bindSources?.length ? bindField(node, p, field) : field;
  }

  // a lazy chunk over the plain field, which stays if it does not load
  function inlineField(node, field) {
    const mine = gen();
    import("@hm/builder/inlinefield")
      .then((m) => m.upgrade(field, node, { commit, label: PROP_NAMES.text, announce: api.announce, current: () => find(api.getDoc(), node.id) ?? node, live: () => mine === gen() && field.isConnected }))
      .then((ctl) => ctl && pushRich(ctl))
      .catch(console.error);
  }

  /** The Bind control of a bindable prop: a "Bind to" select, or a chip with Unbind (the control is disabled while bound). */
  function bindField(node, p, field) {
    const key = p.key;
    const bound = chipText(node, key);
    const ctl = field.querySelector(".hm-field__control");
    const id = `hm-bs-b${++uid}`;
    const again = (focus) => {
      draw();
      root.querySelector(`[data-focus="${focus}"]`)?.focus();
    };
    const tail = h("div", { class: "hm-bs-bind" });
    if (bound) {
      // a component prop keeps the literal editable: it is the default every use starts from
      const pk = keyOf(bound);
      const def = pk ? (api.getDoc()?.[DOC_PROPS] ?? []).find((d) => d.key === pk) : null;
      if (!pk) ctl.disabled = true;
      ctl.setAttribute("aria-describedby", `${id}-c`);
      tail.append(
        boundChip(root, `${id}-c`, pk ? tx(bsT(), "admin.js.bs_ic_prop_chip", "Prop: {name}", { name: def?.label || pk }) : bound),
        actButton(tx(bsT(), "admin.js.bs_ic_unbind", "Unbind"), { "data-focus": "bind", "aria-label": tx(bsT(), "admin.js.bs_ic_unbind_aria", "Unbind {prop}", { prop: propName(key).toLowerCase() }), onclick: () => commit(unbindOps(node.id, key), { label: tx(bsT(), "admin.js.bs_hl_unbind", "Unbind {prop}", { prop: propName(key) }) }) && (api.announce(tx(bsT(), "admin.js.bs_ic_unbound", "{prop} unbound", { prop: propName(key) })), again("bind")) }),
      );
    } else {
      // collapsed: the "Use data" toggle opens the source picker under the field and closes it again
      const open = actButton(tx(bsT(), "admin.js.bs_ic_use_data", "Use data"), { class: "hm-btn--ghost hm-bs-bindtoggle", "data-focus": "bind", "aria-expanded": "false", "aria-label": tx(bsT(), "admin.js.bs_ic_use_data_for", "Use data for {prop}", { prop: propName(key).toLowerCase() }) });
      let form = null;
      const build = () => {
        const rows = sourcesFor(api.bindSources, p.bind, inLoop(api.getDoc(), node.id));
        const sel = h("select", { id, class: "hm-field__control", "data-focus": "bind-source" });
        sel.append(h("option", { value: "", text: tx(bsT(), "admin.js.bs_ic_literal", "Literal value") }), ...rows.map((r) => h("option", { value: r.source, text: `${r.group}: ${r.label}` })));
        const path = h("input", { type: "text", class: "hm-field__control", autocomplete: "off", spellcheck: "false", hidden: true, "aria-label": tx(bsT(), "admin.js.bs_ic_path", "Path after the dot") });
        const done = (src) => {
          if (commit(bindOps(node.id, key, src), { label: tx(bsT(), "admin.js.bs_hl_bind", "Bind {prop}", { prop: propName(key) }) })) api.announce(tx(bsT(), "admin.js.bs_ic_bound", "{prop} bound to {source}", { prop: propName(key), source: src }));
          again("bind");
        };
        sel.addEventListener("change", () => {
          const pre = sel.value.endsWith(">") ? sel.value.slice(0, sel.value.lastIndexOf("<")) : "";
          path.hidden = !pre;
          if (pre) path.focus();
          else if (sel.value) done(sel.value);
        });
        path.addEventListener("keydown", (e) => {
          if (e.key !== "Enter") return;
          e.preventDefault();
          if (path.value.trim()) done(sel.value.slice(0, sel.value.lastIndexOf("<")) + path.value.trim());
        });
        return h("div", { class: "hm-bs-bind__form" }, h("label", { class: "hm-field__label", for: id, text: tx(bsT(), "admin.js.bs_ic_bind_to", "Bind to") }), sel, path);
      };
      open.addEventListener("click", () => {
        if (form) form.hidden = !form.hidden;
        else tail.append((form = build()));
        open.setAttribute("aria-expanded", String(!form.hidden));
        if (!form.hidden) form.querySelector("select")?.focus();
      });
      tail.append(open);
      // the row's menu offers the same toggle; the button above stays the keyboard path
      import("@hm/builder/propmenu")
        .then((m) => {
          const x = m.propMenu({ name: propName(key), device: api.device?.() ?? "base", onData: () => open.click() });
          const lab = field.querySelector(".hm-field__label");
          if (!x || !lab?.isConnected) return;
          const head = h("div", { class: "hm-bs-head" }); // label and menu button on one line
          lab.replaceWith(head);
          head.append(lab, x.button, x.menu);
        })
        .catch(console.error);
    }
    field.append(tail);
    return field;
  }

  // The Fact's entry and field: read-only text and one Pick button that sets both props in one command.
  const factFieldRows = new Map(); // node id -> the Field row's text, so Pick can redraw it
  function factField(node, p, id, name) {
    const cur = node.p ?? {};
    if (p.key === "field") {
      const path = h("p", { class: "hm-muted", "aria-labelledby": id, text: cur.field || tx(bsT(), "admin.js.bs_ic_not_set", "Not set") });
      factFieldRows.set(node.id, path);
      return h("div", { class: "hm-field hm-bs-field" }, h("span", { class: "hm-field__label", id, text: name }), path);
    }
    const shown = h("p", { class: "hm-muted", id, text: cur.entry ? tx(bsT(), "admin.js.bs_fact_entry", "Entry: {label}", { label: cur.entry }) : tx(bsT(), "admin.js.bs_ic_not_set", "Not set") });
    const status = h("p", { class: "hm-muted", role: "status" });
    const load = (entry, path) => {
      if (!entry || !path) return void (status.textContent = "");
      fetch(adminURL(`/pick/fact-fields?entry=${encodeURIComponent(entry)}`), { credentials: "same-origin", headers: { accept: "application/json" } })
        .then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
        .then((data) => {
          if (data.entry?.label) shown.textContent = tx(bsT(), "admin.js.bs_fact_entry", "Entry: {label}", { label: data.entry.label });
          status.textContent = factPreview(data, path);
        })
        .catch(() => void (status.textContent = ""));
    };
    const pick = h("button", { type: "button", class: "hm-btn hm-btn--sm", "aria-label": tx(bsT(), "admin.js.bs_fact_pick_aria", "Pick an entry and field"), text: tx(bsT(), "admin.js.bs_fact_pick", "Pick\u2026") });
    pick.addEventListener("click", () => {
      import("@hm/factpicker")
        .then(({ pickFact }) => pickFact({ adminPath: adminURL(), current: { entry: cur.entry, field: cur.field } }))
        .then((r) => {
          if (!r) return;
          const now = find(api.getDoc(), node.id)?.p ?? {};
          if (now.entry === r.entry && now.field === r.field) return;
          const ops = [{ op: "setProp", id: node.id, key: "entry", value: r.entry }, { op: "setProp", id: node.id, key: "field", value: r.field }];
          if (!commit(ops, { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: name }) })) return;
          shown.textContent = tx(bsT(), "admin.js.bs_fact_entry", "Entry: {label}", { label: r.entryLabel || r.entry });
          const row = factFieldRows.get(node.id);
          if (row) row.textContent = r.field;
          status.textContent = tx(bsT(), "admin.js.bs_fact_preview", "Preview: {label}: {value}", { label: r.fieldLabel || r.field, value: r.preview ?? "" });
        })
        .catch(console.error);
    });
    load(cur.entry, cur.field);
    return h("div", { class: "hm-field hm-bs-field" }, h("span", { class: "hm-field__label", text: name }), shown, pick, status);
  }

  function baseField(node, p) {
    const id = `hm-bs-p${++uid}`;
    const cur = node.p?.[p.key];
    const contact = node.t === "contactbutton" ? CONTACT_FIELDS[p.key] : undefined;
    const name = contact?.name ?? (p.accept === "document" ? tx(bsT(), "admin.js.bs_ic_document", "Document") : propName(p.key));
    const err = h("span", { class: "hm-bs-err", id: `${id}-e`, hidden: true, text: tx(bsT(), "admin.js.bs_ic_required", "A value is required.") });
    let el;
    let run = null; // a typing run's start: the loop's props when the field took focus, and its undo session
    const extra = [];
    const kind = controlOf(p);
    if (kind === "richtext") return richField(node, p, id, name);
    if (node.t === "fact" && (p.key === "entry" || p.key === "field")) return factField(node, p, id, name);
    if (kind === "check") {
      const sw = switchRow(id, name);
      el = sw.input;
      el.checked = cur === true;
      el.addEventListener("change", () => commit(loopOps(node, p.key, el.checked ? true : null, find(api.getDoc(), node.id)?.p), { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: propName(p.key) }) }));
      return h("div", { class: "hm-field hm-bs-field hm-bs-field--check" }, sw.label);
    }
    const apply = (raw, opts) => {
      const empty = raw === "";
      if (empty && p.required) {
        el.setAttribute("aria-invalid", "true");
        err.hidden = false;
        return;
      }
      el.removeAttribute("aria-invalid");
      err.hidden = true;
      const value = empty ? null : p.type === "integer" ? Number(raw) : raw;
      const cur = () => find(api.getDoc(), node.id)?.p ?? {};
      if (unchanged(api.getDoc(), node.id, p.key, value)) return; // the store's value now, not the one drawn
      // the plain field of a heading/text (until the editor loads, or when it never does) must also drop the html, which wins at render
      if (p.key === "text" && INLINE.has(node.t)) commit([{ op: "setProp", id: node.id, key: "text", value }, { op: "setProp", id: node.id, key: "html", value: null }], { label: tx(bsT(), "admin.js.bs_hl_change_text", "Change Text"), ...opts });
      else if (p.key === "tag" && node.t === "container" && (value === null || value === "div") && cur().aria && !cur().href && !find(api.getDoc(), node.id)?.b?.href) {
        // a plain div takes no accessible name: drop the one it had in the same step
        commit([{ op: "setProp", id: node.id, key: "tag", value }, { op: "setProp", id: node.id, key: "aria", value: null }], { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: propName("tag") }), ...opts });
      } else {
        const ops = loopOps(node, p.key, value, run?.base ?? cur());
        commit(ops, { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: name }), ...opts, ...(run && ops.length > 1 ? { coalesce: run.session } : {}) });
      }
    };
    if (node.t === "columns" && p.key === "count") {
      // the count and the child containers change together (columnsops.js): empty ones are added or removed, never content
      el = h("input", { id, type: "number", class: "hm-field__control", min: String(p.min ?? 2), max: String(p.max ?? 6), step: "1", "aria-describedby": `${id}-e` });
      el.value = String(node.c?.length ?? cur ?? 2);
      el.addEventListener("change", () => {
        const n = Math.min(p.max ?? 6, Math.max(p.min ?? 2, Math.round(Number(el.value)) || 2));
        import("@hm/builder/columnsops")
          .then(({ columnsOps }) => {
            const r = columnsOps(find(api.getDoc(), node.id) ?? node, n);
            err.hidden = !r.refuse;
            err.textContent = r.refuse ?? "";
            if (r.refuse) return void (el.value = String(node.c?.length ?? n), el.setAttribute("aria-invalid", "true"));
            el.removeAttribute("aria-invalid");
            if (r.ops.length && commit(r.ops, { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: propName("count") }) })) (api.announce(txn(bsT(), "admin.js.bs_ic_n_columns", n, "{n} columns", "{n} column")), draw());
          })
          .catch(console.error);
      });
      err.setAttribute("role", "alert");
      return h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: id, text: name }), el, err);
    }
    if (kind === "datalist" && p.widget === "datalist:forms") {
      // a select of the site's forms (the stored slug is unchanged)
      const forms = api.options?.forms ?? [];
      el = h("select", { id, class: "hm-field__control", "aria-describedby": `${id}-e` });
      el.append(h("option", { value: "", text: tx(bsT(), "admin.js.bs_ic_choose_form", "Choose a form") }), ...(cur && !forms.includes(cur) ? [cur, ...forms] : forms).map((v) => h("option", { value: v, text: v })));
      el.value = cur ?? "";
      el.addEventListener("change", () => apply(el.value));
      return h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: id, text: name }), el, err);
    }
    if (node.t === "heading" && p.key === "level") {
      // H1 to H6 as one segmented group (one click each, the current level pressed); the schema gives min and max, not a list
      const lid = `${id}-l`;
      const levels = p.enum?.length ? p.enum : Array.from({ length: (p.max ?? 6) - (p.min ?? 1) + 1 }, (_, i) => (p.min ?? 1) + i);
      const btns = levels.map((v) => {
        const b = h("button", { type: "button", class: "hm-bs-opt", "aria-pressed": String(String(v) === String(cur ?? levels[0])), text: `H${v}` });
        b.addEventListener("click", () => {
          for (const o of btns) o.setAttribute("aria-pressed", String(o === b));
          apply(String(v));
        });
        return b;
      });
      el = h("div", { class: "hm-bs-opts", role: "group", "aria-labelledby": lid }, ...btns);
      return h("div", { class: "hm-field hm-bs-field" }, h("span", { class: "hm-field__label", id: lid, text: name }), el, err);
    }
    if (node.t === "contactbutton" && p.key === "channel") {
      // the channel as labelled choices (one click each, the current one pressed), not the raw ids
      const lid = `${id}-l`;
      const cur2 = String(cur ?? p.enum[0]);
      const btns = p.enum.map((v) => {
        const b = h("button", { type: "button", class: "hm-bs-opt", "aria-pressed": String(String(v) === cur2), text: CONTACT_CHANNELS[v] ?? plainEnum(v) });
        b.addEventListener("click", () => {
          for (const o of btns) o.setAttribute("aria-pressed", String(o === b));
          apply(String(v));
        });
        return b;
      });
      el = h("div", { class: "hm-bs-opts", role: "group", "aria-labelledby": lid }, ...btns);
      return h("div", { class: "hm-field hm-bs-field" }, h("span", { class: "hm-field__label", id: lid, text: name }), el, err);
    }
    if (kind === "select") {
      el = h("select", { id, class: "hm-field__control", "aria-describedby": `${id}-e` });
      if (!p.required) el.append(h("option", { value: "", text: tx(bsT(), "admin.js.bs_ic_not_set", "Not set") }));
      const plain = p.key === "icon" || (node.t === "icon" && p.key === "name");
      for (const v of p.enum) el.append(h("option", { value: String(v), text: plain ? plainEnum(v) : node.t === "loop" && p.key === "order" ? (LOOP_ORDERS[v] ?? String(v)) : String(v) }));
      el.value = cur === undefined ? (p.required ? String(p.enum[0]) : "") : String(cur);
      el.addEventListener("change", () => apply(el.value));
    } else if (kind === "number") {
      el = h("input", { id, type: "number", class: "hm-field__control", min: p.min ?? false, max: p.max ?? false, step: "1", "aria-describedby": `${id}-e` });
      el.value = cur ?? "";
      el.addEventListener("change", () => apply(el.value.trim()));
    } else {
      const area = kind === "textarea" || kind === "lines" || kind === "code" || (node.t === "text" && p.key === "text");
      el = h(area ? "textarea" : "input", { id, class: "hm-field__control", "aria-describedby": `${id}-e`, ...(area ? { rows: "4" } : { type: "text" }) });
      if (kind === "code") {
        el.setAttribute("spellcheck", "false");
        el.classList.add("hm-bs-code");
      }
      if (p.maxLength) el.setAttribute("maxlength", String(p.maxLength));
      if (kind === "datalist") {
        const opts = api.options?.[p.widget.slice("datalist:".length)] ?? [];
        el.setAttribute("list", `${id}-l`);
        el.setAttribute("autocomplete", "off");
        extra.push(h("datalist", { id: `${id}-l` }, ...opts.map((o) => h("option", { value: o }))));
      }
      if (kind === "media") {
        const doc = p.accept === "document";
        extra.push(actButton(doc ? tx(bsT(), "admin.js.bs_ic_choose_pdf", "Choose PDF") : tx(bsT(), "admin.js.bs_ic_choose_library", "Choose from library"), { "data-hm-media-picker": id, ...(doc ? { "data-hm-media-type": "document" } : {}) }));
      }
      if (kind === "lines") {
        el.setAttribute("aria-describedby", `${id}-e ${id}-h`);
        extra.push(h("span", { class: "hm-muted", id: `${id}-h`, text: tx(bsT(), "admin.js.bs_ic_one_per_line", "One item per line.") }));
      }
      if (contact?.placeholder) el.setAttribute("placeholder", contact.placeholder);
      if (node.t === "pdf" && p.key === "linktext") el.setAttribute("placeholder", tx(bsT(), "admin.js.bs_ic_pdf_ph", "Download PDF: title (size)"));
      if (contact?.help) {
        el.setAttribute("aria-describedby", `${id}-e ${id}-h`);
        extra.push(h("span", { class: "hm-muted", id: `${id}-h`, text: contact.help }));
      }
      el.value = cur ?? "";
      if (node.t === "loop" && p.key === "schema") {
        el.addEventListener("focus", () => (run = { base: find(api.getDoc(), node.id)?.p ?? {}, session: `schema:${node.id}:${++uid}` }));
        el.addEventListener("blur", () => (run = null));
      }
      el.addEventListener("input", () => apply(el.value, { coalesce: true, label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: name }) }));
    }
    return h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: id, text: name }), el, ...extra, err);
  }

  /** The rich text prop: the Tiptap kit on a textarea; changes coalesce into one undo step. */
  function richField(node, p, id, name) {
    const area = h("textarea", { id, class: "hm-field__control", rows: "6" });
    area.value = node.p?.[p.key] ?? "";
    const holder = h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: id, text: name }), area);
    const mine = gen();
    import("@hm/editor/kit")
      .then((kit) => {
        if (mine !== gen() || !area.isConnected) return;
        const ctl = kit.mountRichText(area, {
          label: name,
          onChange: (html) => {
            const value = html === "" ? null : html;
            if (!unchanged(api.getDoc(), node.id, p.key, value)) setProp(node.id, p.key, value, { coalesce: true, label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: name }) });
          },
        });
        pushRich(ctl);
      })
      .catch((err) => console.error("hatamoto: the rich text editor could not be loaded; the plain field still works", err));
    area.addEventListener("input", () => setProp(node.id, p.key, area.value === "" ? null : area.value, { coalesce: true, label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: name }) }));
    return holder;
  }

  /** A query loop's Filters group: one control per param its plugin source declares, behind a disclosure button; null when it declares none. */
  function filtersGroup(node) {
    const now = find(api.getDoc(), node.id) ?? node;
    const decl = now.p?.from === "source" ? declFor(api.loopSources, now.p.source) : [];
    if (!decl.length) return null;
    const gid = `hm-bs-p${++uid}`;
    const open = filtersOpen.get(node.id) ?? false;
    const toggle = h("button", { type: "button", class: "hm-bs-morebtn", "aria-expanded": String(open), "aria-controls": gid, text: filtersLabel(setCount(decl, now.p.params)) });
    const box = h("div", { id: gid, class: "hm-bs-grp__more" });
    box.hidden = !open;
    toggle.addEventListener("click", () => {
      const next = toggle.getAttribute("aria-expanded") !== "true";
      toggle.setAttribute("aria-expanded", String(next));
      box.hidden = !next;
      filtersOpen.set(node.id, next);
    });
    const stored = () => find(api.getDoc(), node.id)?.p?.params;
    const change = (d, raw, opts = {}) => {
      const value = nextParams(decl, stored(), d.name, raw);
      if (!commit([{ op: "setProp", id: node.id, key: "params", value }], { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: d.label }), ...opts })) return;
      toggle.textContent = filtersLabel(setCount(decl, value));
    };
    for (const d of decl) {
      const id = `${gid}-${d.name}`;
      const cur = stored()?.[d.name];
      if (d.type === "bool") {
        const sw = switchRow(id, d.label);
        sw.input.checked = cur === true;
        sw.input.addEventListener("change", () => change(d, sw.input.checked));
        box.append(h("div", { class: "hm-field hm-bs-field hm-bs-field--check" }, sw.label));
        continue;
      }
      let el, msg;
      if (d.type === "select") {
        el = h("select", { id, class: "hm-field__control" }, h("option", { value: "", text: tx(bsT(), "admin.js.bs_ic_not_set", "Not set") }), ...(d.options ?? []).map((o) => h("option", { value: o.value, text: o.label || o.value })));
        el.value = typeof cur === "string" ? cur : "";
        el.addEventListener("change", () => change(d, el.value));
      } else if (d.type === "number") {
        el = h("input", { id, type: "number", class: "hm-field__control", step: "any" });
        el.value = typeof cur === "number" ? String(cur) : "";
        el.addEventListener("change", () => change(d, el.value));
      } else {
        el = h("input", { id, type: "text", class: "hm-field__control", maxlength: "200" });
        el.value = typeof cur === "string" ? cur : "";
        el.setAttribute("aria-describedby", `${id}-e`);
        el.addEventListener("input", () => {
          const bad = tooLong(el.value);
          if (bad) el.setAttribute("aria-invalid", "true");
          else el.removeAttribute("aria-invalid");
          msg.hidden = !bad;
          if (!bad) change(d, el.value, { coalesce: true });
        });
        msg = h("span", { class: "hm-bs-err", id: `${id}-e`, hidden: true, text: tx(bsT(), "admin.js.bs_ic_max_bytes", "At most {n} bytes (some characters take more than one).", { n: MAX_PARAM_BYTES }) });
      }
      box.append(h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: id, text: d.label }), el, ...(msg ? [msg] : [])));
    }
    return h("div", { class: "hm-bs-field" }, toggle, box);
  }

  /** A query loop's own-attribute rows (Sort by attribute, Filters): the loop schema's attributes from the boot; a hint when the schema is unknown; null when the loop reads a plugin source or the archive. */
  function attrGroup(node) {
    const now = find(api.getDoc(), node.id) ?? node;
    if (now.p?.from && now.p.from !== "query") return null;
    const attrs = now.p?.context ? [] : attrsFor(api.schemaAttrs, now.p?.schema);
    if (!attrs.length) return h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_ic_pick_schema", "Pick a schema to sort or filter by its fields") });
    const byKey = new Map(attrs.map((a) => [a.key, a]));
    const gid = `hm-bs-p${++uid}`;
    const field = (label, id, control) => h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: id, text: label }), control);
    const select = (props, options, value) => {
      const el = h("select", { class: "hm-field__control", ...props }, ...options.map(([v, text]) => h("option", { value: v, text })));
      el.value = value;
      return el;
    };

    // Sort by attribute: one attribute and a direction; the Order field above is used when none is picked.
    const sorts = sortable(attrs);
    const ob = now.p?.order_by;
    const sortAttr = select({ id: `${gid}-sort` }, [["", tx(bsT(), "admin.js.bs_ic_none", "None")], ...sorts.map((a) => [a.key, a.label])], sorts.some((a) => a.key === ob?.attr) ? ob.attr : "");
    const sortDir = select({ id: `${gid}-dir` }, [["asc", tx(bsT(), "admin.js.bs_ic_asc", "Ascending")], ["desc", tx(bsT(), "admin.js.bs_ic_desc", "Descending")]], ob?.dir === "desc" ? "desc" : "asc");
    const sortChange = () => {
      dirField.hidden = !sortAttr.value;
      setProp(node.id, "order_by", sortAttr.value ? { attr: sortAttr.value, dir: sortDir.value } : null, { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: tx(bsT(), "admin.js.bs_ic_sort_attr", "Sort by attribute") }) });
    };
    sortAttr.addEventListener("change", sortChange);
    sortDir.addEventListener("change", sortChange);
    const dirField = field(tx(bsT(), "admin.js.bs_ic_direction", "Direction"), `${gid}-dir`, sortDir);
    dirField.hidden = !sortAttr.value;

    // Filters: rows live here so a half-filled row is kept; only complete rows are stored.
    const rows = (Array.isArray(now.p?.filters) ? now.p.filters : [])
      .filter((f) => byKey.has(f?.attr))
      .slice(0, MAX_FILTERS)
      .map((f) => ({ attr: f.attr, op: f.op, value: f.value === undefined ? "" : String(f.value), days: f.days === undefined ? "" : String(f.days) }));
    const box = h("div", { class: "hm-bs-grp__more" });
    const store = (opts = {}) => {
      const value = cleanFilters(rows, attrs);
      const cur = find(api.getDoc(), node.id)?.p?.filters ?? null;
      if (JSON.stringify(value) !== JSON.stringify(cur)) setProp(node.id, "filters", value, { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: tx(bsT(), "admin.js.bs_ic_filters", "Filters") }), ...opts });
    };
    const add = actButton(tx(bsT(), "admin.js.bs_ic_add_filter", "Add filter"), {
      onclick: () => {
        const a = attrs[0];
        rows.push({ attr: a.key, op: opsFor(a.type)[0][0], value: "", days: "" });
        draw1(rows.length - 1);
        store();
      },
    });
    const rowEl = (row, i) => {
      const a = byKey.get(row.attr);
      const n = i + 1;
      const ctl = (kind, props) => {
        const el = kind === "select" ? select({ ...props }, [["", tx(bsT(), "admin.js.bs_ic_pick_value", "Pick a value")], ...(a.enum ?? []).map((v) => [v, v])], row.value) : h("input", { class: "hm-field__control", ...props });
        if (kind !== "select") el.value = kind === "days" ? row.days : row.value;
        return el;
      };
      const kind = valueKind(a.type, row.op);
      const attrSel = select({ "aria-label": tx(bsT(), "admin.js.bs_ic_f_attr", "Filter {n} attribute", { n }), "data-focus": `f${n}a` }, attrs.map((x) => [x.key, x.label]), row.attr);
      const opSel = select({ "aria-label": tx(bsT(), "admin.js.bs_ic_f_op", "Filter {n} operator", { n }), "data-focus": `f${n}o` }, opsFor(a.type), row.op);
      attrSel.addEventListener("change", () => {
        row.attr = attrSel.value;
        row.op = opsFor(byKey.get(row.attr).type)[0][0];
        row.value = row.days = "";
        draw1(i, "a");
        store();
      });
      opSel.addEventListener("change", () => {
        if (valueKind(a.type, opSel.value) !== valueKind(a.type, row.op)) row.value = row.days = "";
        row.op = opSel.value;
        draw1(i, "o");
        store();
      });
      let val = null;
      if (kind === "select") {
        val = ctl("select", { "aria-label": tx(bsT(), "admin.js.bs_ic_f_value", "Filter {n} value", { n }) });
        val.addEventListener("change", () => ((row.value = val.value), store()));
      } else if (kind !== "none") {
        const days = kind === "days";
        val = ctl(kind, days ? { type: "number", min: "0", max: String(MAX_DAYS), step: "1", "aria-label": tx(bsT(), "admin.js.bs_ic_f_days", "Filter {n} days", { n }) } : kind === "number" ? { type: "number", step: "any", "aria-label": tx(bsT(), "admin.js.bs_ic_f_value", "Filter {n} value", { n }) } : { type: "text", maxlength: String(MAX_VALUE), "aria-label": tx(bsT(), "admin.js.bs_ic_f_value", "Filter {n} value", { n }) });
        val.addEventListener("input", () => {
          row[days ? "days" : "value"] = val.value;
          store({ coalesce: true });
        });
      }
      const remove = actButton(tx(bsT(), "admin.js.bs_ic_remove", "Remove"), {
        "aria-label": tx(bsT(), "admin.js.bs_ic_f_remove", "Remove filter {n}", { n }),
        onclick: () => {
          rows.splice(i, 1);
          draw1(Math.min(i, rows.length - 1), "a");
          if (!rows.length) add.focus();
          store();
          api.announce(tx(bsT(), "admin.js.bs_ic_f_removed", "Filter {n} removed", { n }));
        },
      });
      return h("div", { class: "hm-bs-frow" }, attrSel, remove, opSel, val);
    };
    const draw1 = (focusRow, part = "a") => {
      box.replaceChildren(...rows.map(rowEl), add);
      add.hidden = rows.length >= MAX_FILTERS;
      if (focusRow >= 0) box.querySelector(`[data-focus="f${focusRow + 1}${part}"]`)?.focus();
    };
    draw1(-1);
    return h("div", { class: "hm-bs-attrs" }, field(tx(bsT(), "admin.js.bs_ic_sort_attr_opt", "Sort by attribute (optional)"), `${gid}-sort`, sortAttr), dirField, h("span", { class: "hm-field__label", text: tx(bsT(), "admin.js.bs_ic_filters", "Filters") }), box);
  }

  /** opts.only: [key, ...aliases] of the one content field to show (the Inspector's field mode); the other fields stay in the form, hidden. */
  function contentPanel(node, opts = {}) {
    if (node.t === "ref") {
      // The ref panel is a lazy chunk (reuse.js); the slot is filled unless the panel was redrawn meanwhile.
      const slot = h("div", { class: "hm-bs-content" });
      const mine = gen();
      import("@hm/builder/reuse")
        .then(({ refPanel }) => {
          if (mine === gen() && slot.isConnected) slot.replaceWith(refPanel(node, { reuse: api.reuse, getDoc: api.getDoc, commit, select: api.select, announce: api.announce, csrf: api.csrf }));
        })
        .catch((err) => slot.replaceChildren(h("p", { class: "hm-muted", role: "alert", text: tx(bsT(), "admin.js.bs_ic_comp_failed", "The component panel did not load. Reload the page. {error}", { error: err.message }) })));
      return slot;
    }
    const panel = h("div", { class: "hm-bs-content" });
    // field mode (opts.only) edits one content field: the section's own props (its Title) are not that field's
    const props = opts.only ? [] : contentProps(node, kindInfo(node.t));
    // a query loop's Sort by attribute and Filters follow its Order field (set up below, after the props)
    const attrSlot = node.t === "loop" && !opts.only ? h("div") : null;
    for (const p of orderProps(node, props)) {
      panel.append(propField(node, p));
      if (attrSlot && p.key === "order") panel.append(attrSlot);
    }
    if (ITEMS.has(node.t))
      import("@hm/builder/items")
        .then((m) => {
          const items = panel.isConnected && m.itemsPanel(find(api.getDoc(), node.id) ?? node, { api, commit, draw });
          if (items) panel.prepend(items);
        })
        .catch(console.error);
    if (node.t === "loop" && !opts.only) {
      // the group follows the Source field: it appears, changes or goes as the source does (not while a filter itself is edited)
      const slot = attrSlot;
      // the attribute rows are rebuilt only when what they depend on changes: a half-filled row survives edits elsewhere
      let seen = null;
      const sync = (e) => {
        if (e?.target && slot.contains?.(e.target)) return;
        const p = find(api.getDoc(), node.id)?.p ?? node.p ?? {};
        const sig = [p.from, p.source, p.schema, p.context].join("|");
        if (sig === seen) return;
        seen = sig;
        const g = filtersGroup(node) ?? attrGroup(node);
        slot.replaceChildren(...(g ? [g] : []));
      };
      sync();
      if (!slot.parentNode) panel.append(slot); // no Order field: after the props
      panel.addEventListener("input", sync);
      panel.addEventListener("change", sync);
    }
    if (node.t !== "component") import("@hm/builder/elementsettings").then((m) => m.contentExtras(node, panel, { api, commit })).catch(console.error);
    if (node.t === "loop" && !(node.c ?? []).some((c) => c.t === "loopempty")) {
      const add = seedNode({ t: "loopempty", c: [{ t: "text", p: { text: "Nothing here yet." } }] });
      panel.append(actButton(tx(bsT(), "admin.js.bs_ic_add_empty", "Add empty state"), { onclick: () => commit([{ op: "insert", parent: node.id, index: (node.c ?? []).length, node: add }], { label: tx(bsT(), "admin.js.bs_hl_add_empty", "Add empty state") }) && (api.announce(tx(bsT(), "admin.js.bs_ic_empty_added", "Empty state added")), draw()) }));
    }
    if (node.t === "image") {
      const warn = warnNote(tx(bsT(), "admin.js.bs_ic_alt_warn", "Add alt text, or mark the image as decorative."), { role: "status" });
      const sync = () => {
        const now = find(api.getDoc(), node.id);
        warn.hidden = !now || !needsAlt(now);
      };
      sync();
      panel.append(warn);
      panel.addEventListener("input", sync);
      panel.addEventListener("change", sync);
    }
    if (node.t === "component") {
      const type = node.p?.type;
      if (!api.sections.some((s) => s.type === type)) {
        panel.append(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_ic_unknown_section", "The section type “{type}” is not in this theme. Its content is kept as it is; you can still move, style or remove it.", { type: type ?? "" }) }));
      } else {
        const holder = h("div", { class: "hm-bs-fieldsholder" });
        panel.append(holder);
        const id = node.id;
        // fields.js is a lazy chunk (prefetched when idle); a redraw before it arrives cancels the mount.
        const mine = gen();
        const wait = h("p", { class: "hm-muted", role: "status", text: tx(bsT(), "admin.js.bs_fields_loading", "Loading the section form…") });
        holder.append(wait);
        let real = null;
        setFields({ destroy: () => real?.destroy(), sync: (next, prev) => !!real?.sync?.(next.p?.content, prev.p?.content) });
        import("@hm/builder/fields")
          .then(({ mountFields }) => {
            if (mine !== gen() || !holder.isConnected) return;
            wait.remove();
            real = mountFields(holder, {
              node: id,
              type,
              getContent: () => find(api.getDoc(), id)?.p?.content,
              urls: api.urls,
              csrf: api.csrf,
              only: opts.only ?? null,
              onReady: (form) => {
                const take = ctx.takeFieldFocus?.(id); // always consumed, even for a stale mount
                const at = document.activeElement;
                const free = !at || at === document.body || !!at.closest?.("[data-hm-bs-tree], [data-hm-bs-palette]"); // not typing in a dialog, popover or field elsewhere, nor on the canvas (the frame has the focus: its text is being typed in)
                if (take && mine === gen() && free) form.querySelector('[contenteditable="true"], input:not([readonly]):not([type="hidden"]), select, textarea')?.focus();
              },
              onContent: (content) => {
                const now = find(api.getDoc(), id);
                if (!now || JSON.stringify(now.p?.content ?? {}) === JSON.stringify(content)) return;
                commit([{ op: "setProp", id, key: "content", value: content }], { coalesce: true, label: tx(bsT(), "admin.js.bs_hl_section_content", "Change section content") });
              },
            });
          })
          .catch((err) => wait.replaceWith(h("p", { class: "hm-muted", role: "alert", text: tx(bsT(), "admin.js.bs_ic_form_failed", "The section form did not load. Reload the page. {error}", { error: err.message }) })));
      }
    } else if (!props.length && !ITEMS.has(node.t)) {
      panel.append(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_ic_no_content", "This element has no content settings.") }));
    }
    return panel;
  }

  /** The Advanced tab's type scale: its shared fields keep their own classes and take the builder's `hm-bs-fs` (see builderinspector.css). */
  const scaled = (el) => {
    for (const f of el.querySelectorAll(".hm-field__control, .hm-field__label, .hm-field__check, .hm-switch, .hm-muted")) f.classList.add("hm-bs-fs");
    return el;
  };

  function advancedPanel(node) {
    const panel = h("div", { class: "hm-bs-advanced" });
    const idf = `hm-bs-id${++uid}`;
    const idEl = h("input", { id: idf, class: "hm-field__control", type: "text", readonly: true });
    idEl.value = node.id;
    panel.append(h("div", { class: "hm-field hm-bs-field" }, h("label", { class: "hm-field__label", for: idf, text: tx(bsT(), "admin.js.bs_ic_element_id", "Element ID (read only)") }), idEl));
    for (const p of kindInfo(node.t)?.props ?? []) if (p.key === "hidden" || (p.key === "tag" && p.enum)) panel.append(propField(node, { ...p }));
    // Show on and Show as live here, not on the Design tab; the slot keeps their place while the style chunk loads.
    const visibility = h("div", { class: "hm-bs-visibility" });
    panel.append(visibility);
    const mine = gen();
    visibilityGroup(node)
      .then((group) => mine === gen() && visibility.isConnected && visibility.replaceWith(scaled(group)))
      .catch(console.error);
    panel.append(h("h4", { class: "hm-bs-grp__hd", text: tx(bsT(), "admin.js.bs_ic_anchor_attrs", "Anchor & attributes") }));
    import("@hm/builder/elementsettings").then((m) => (m.advancedExtras(node, panel, { api, commit }), scaled(panel))).catch(console.error);
    return scaled(panel);
  }

  return { propField, contentPanel, advancedPanel, hasContent: (node) => hasContent(node, kindInfo(node.t)) };
}
