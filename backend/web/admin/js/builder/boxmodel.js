// The spacing box model (a lazy chunk): padding nested in margin, one number per side. Each number is a text field
// (top, right, bottom, left is the DOM and tab order; CSS grid areas only place them): drag it to scrub (vertical for
// top and bottom, horizontal for left and right), click to type ("2rem" works), ArrowUp/ArrowDown step by 1 and 10
// with Shift. One link toggle makes the four sides of a ring move together; the 0/S/M/L/XL presets write the theme's
// spacing steps. A linked or preset write is one batch (one undo step) and a whole scrub is one undo step.
// A side keeps its own row state: set here is solid, inherited is muted and italic and the accessible name says so
// ("Padding top, 96px, inherited"); a "Reset <ring>" button (in the tools row, next to the presets) clears the ring's sides set here.
// The centre shows the selected element's rendered size ("1280 × 460") when size() gives one; the screen repaints it on
// every canvas layout through an "hm-layout" event on the centre element.
// Hovering or focusing a padding side dispatches a bubbling "hm-pad-hover" event ({side} or {side: null}).
// Each ring's caption carries its total (the four sides in px, "Padding 96"); a hint line under the rings says how to edit.
// The pure parts (ring order, link sets, typed values, scrub maths) are controls.js and scrub.js.
import { h, actButton } from "@hm/builder/dom";
import { linkSets, writesFor, stepFor, stepValue, boundsFor, sourceOf } from "@hm/builder/controls";
import { parseTyped, displayOf, presetSteps, attachScrub, axisOf } from "@hm/builder/scrub";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

let ids = 0;
/** The admin's link icon, cloned from the server-rendered icon template (nothing when the template is missing). */
const linkIcon = () => document.querySelector?.("template[data-hm-bs-ico]")?.content?.querySelector('[data-ico="link"]')?.cloneNode(true) ?? h("span", { "data-ico": "link" });
/** The ring's name ("Margin", "Padding") and its reset label, whole per ring. */
const ringName = (ring) => (ring === "margin" ? tx(bsT(), "admin.js.bs_bm_margin", "Margin") : tx(bsT(), "admin.js.bs_bm_padding", "Padding"));
const ringReset = (ring) => (ring === "margin" ? tx(bsT(), "admin.js.bs_bm_reset_margin", "Reset margin") : tx(bsT(), "admin.js.bs_bm_reset_padding", "Reset padding"));
const SIDES = ["top", "right", "bottom", "left"];
const NUM = /^(-?\d+(?:\.\d+)?)([a-z%]*)$/i;

/**
 * boxModel({entries, name, palette, stateOf, commit, commitBatch, valid, hint, announce, size}) -> {el, keys, paint()}.
 * entries: the table entries of the group; name(key) its label ("Padding top"); stateOf(key) -> controls.rowState;
 * commit(key, value, opts) and commitBatch([{key, value}], opts) -> bool write at the style-map key being edited;
 * valid(entry, value) -> bool the table's verdict; hint the text of a refused value; announce(text) speaks a change a keyboard step made. size() -> {w, h} | null the selected element's rendered size in CSS px. keys: the keys it draws (the rest of the group stays single rows).
 * With both rings the padding ring is drawn inside the margin ring.
 */
export function boxModel({ entries, name, palette, stateOf, commit, commitBatch, valid, hint, announce = () => {}, size = () => null }) {
  const by = new Map(entries.map((e) => [e.key, e]));
  const rings = linkSets(entries.map((e) => e.key));
  const own = (k) => {
    const s = stateOf(k);
    return s.dot === "set" ? s.value : null;
  };
  /** The number and unit a side shows (own, else inherited), a space token resolved through the palette; auto and unknown values count as 0px. */
  const numberFrom = (value) => {
    let v = value;
    v = v === null || v === undefined ? "" : String(v);
    if (/^space-\d+$/.test(v)) v = palette?.space?.[v.slice(6)] ?? v;
    const m = NUM.exec(v);
    return m ? { n: Number(m[1]), unit: m[2] ? m[2].toLowerCase() : "px" } : { n: 0, unit: "px" };
  };
  const numberOf = (k) => numberFrom(stateOf(k).value);
  /** A side in px for the caption total: rem and em count 16, a unit that has no fixed px size counts 0. */
  const px = ({ n, unit }) => Math.round(unit === "px" ? n : unit === "rem" || unit === "em" ? n * 16 : 0);
  const painters = [];
  // Starts linked when something is set and every ring with a value has the same one on all four sides.
  const alike = ({ keys }) => keys.every((k) => own(k) === own(keys[0]));
  const linked = { on: rings.some(({ keys }) => keys.some((k) => own(k) !== null)) && rings.every((r) => r.keys.every((k) => own(k) === null) || alike(r)) };
  const writer = new Map(); // ring name -> writeKeys(list, value, opts)
  const built = rings.map(({ name: ring, keys }) => {
    const rid = `hm-bs-b${++ids}`;
    const label = ringName(ring);
    const err = h("p", { class: "hm-bs-err", id: `${rid}-e`, role: "alert", hidden: true, text: tx(bsT(), "admin.js.bs_st_not_allowed", "That value is not allowed here. {hint}", { hint }) });
    const inputs = [];
    /** Flags (or clears) a side as refused; only a refused side points at the error text. */
    const mark = (input, bad) => {
      if (bad) {
        input.setAttribute("aria-invalid", "true");
        input.setAttribute("aria-describedby", `${rid}-e`);
      } else {
        input.removeAttribute("aria-invalid");
        input.removeAttribute("aria-describedby");
      }
    };
    /** Writes value (null clears) to every key of list: one commit, or one batch (one undo step) for several. A refused value marks the sides and writes nothing. */
    const writeKeys = (list, v, opts) => {
      const bad = v !== null && !list.every((k) => valid(by.get(k), v));
      for (const [i, k] of keys.entries()) {
        mark(inputs[i], bad && list.includes(k));
      }
      err.hidden = !bad;
      if (bad) return false;
      return list.length > 1 ? commitBatch(writesFor(list, v), opts) : commit(list[0], v, opts);
    };
    writer.set(ring, writeKeys);
    const resetText = ringReset(ring);
    const reset = actButton(resetText, { class: "hm-bs-reset", "aria-label": resetText, title: resetText, hidden: true });
    reset.addEventListener("click", () => commitBatch(keys.filter((k) => own(k) !== null).map((key) => ({ key, value: null }))));

    keys.forEach((key, i) => {
      const entry = by.get(key);
      const input = h("input", { class: `hm-bs-bm__n hm-bs-bm__n--${SIDES[i]}`, type: "text", autocomplete: "off", spellcheck: "false", "data-side": SIDES[i] });
      let shown = ""; // what the field was last painted with: a different value is text the user typed and has not committed
      const write = (v, opts) => writeKeys(linked.on && v !== null ? keys : [key], v, opts);
      input.addEventListener("change", () => {
        const typed = parseTyped(entry, input.value);
        if (!typed.ok) {
          mark(input, true);
          err.hidden = false;
          return;
        }
        write(typed.value);
      });
      input.addEventListener("keydown", (e) => {
        if (e.key === "Escape" && input.value !== shown) {
          e.stopPropagation(); // abandon the typed text: the field shows the stored value again
          paint();
          inputs.forEach((x) => mark(x, false)); // a refused linked write marked every side
          err.hidden = true;
          return;
        }
        if ((e.key !== "ArrowUp" && e.key !== "ArrowDown") || e.altKey || e.ctrlKey || e.metaKey) return;
        e.preventDefault();
        const typed = input.value !== shown ? parseTyped(entry, input.value) : null; // step from text typed but not yet committed
        const { n, unit } = typed?.ok && typed.value !== null ? numberFrom(typed.value) : numberOf(key);
        const next = stepValue(n, e.key === "ArrowUp" ? 1 : -1, stepFor(entry, unit), e.shiftKey, boundsFor(key, entry, unit));
        const value = next === 0 ? "0" : `${next}${unit}`;
        if (write(value)) announce(`${name(key)} ${value}`); // each press is its own undo step
      });
      // A drag works in px (1 unit per pixel): a rem or em start is converted, any other unit is kept.
      let unit = "px";
      attachScrub(input, {
        axis: axisOf(SIDES[i]),
        session: "bm",
        bounds: boundsFor(key, entry, "px"),
        get: () => {
          const s = numberOf(key);
          const rel = s.unit === "rem" || s.unit === "em";
          unit = rel ? "px" : s.unit;
          return rel ? s.n * 16 : s.n;
        },
        apply: (n, opts) => write(n === 0 ? "0" : `${n}${unit}`, opts),
      });
      if (ring === "padding" && typeof CustomEvent === "function") {
        // The canvas hatches the padding of the selected section while its field is hovered or focused (contract: keep this event).
        const hover = (side) => () => input.dispatchEvent(new CustomEvent("hm-pad-hover", { bubbles: true, detail: { side } }));
        for (const t of ["pointerenter", "focusin"]) input.addEventListener(t, hover(SIDES[i]));
        for (const t of ["pointerleave", "focusout"]) input.addEventListener(t, hover(null));
      }
      const paint = () => {
        const s = stateOf(key);
        const d = displayOf(s.dot === "none" ? null : s.value, palette);
        shown = input.value = d.text + d.unit;
        input.dataset.dot = s.dot;
        mark(input, false);
        const spoken = /\d$/.test(d.text) ? `${d.text}${d.unit || "px"}` : d.text;
        const src = sourceOf(s);
        const note = s.dot === "none" ? tx(bsT(), "admin.js.bs_bm_not_set", "not set") : s.dot === "inherited" || src.kind === "custom" ? src.text : "";
        input.setAttribute("aria-label", note ? tx(bsT(), "admin.js.bs_bm_side_note", "{name}, {value}, {note}", { name: name(key), value: spoken, note }) : tx(bsT(), "admin.js.bs_bm_side", "{name}, {value}", { name: name(key), value: spoken }));
      };
      painters.push(paint);
      inputs.push(input);
    });
    painters.push(() => {
      reset.hidden = !keys.some((k) => own(k) !== null);
      err.hidden = true;
    });
    const core = h("div", { class: "hm-bs-bm__c" }); // the element, or the padding ring inside the margin ring
    const total = h("span", { class: "hm-bs-bm__tot" }); // the caption's number: the four sides added up, in px
    painters.push(() => (total.textContent = ` ${keys.reduce((sum, k) => sum + px(numberOf(k)), 0)}`));
    const el = h("div", { class: `hm-bs-bm__${ring === "margin" ? "m" : "p"}`, role: "group", "aria-label": label }, h("span", { class: "hm-bs-bm__t" }, h("span", { text: label }), total), ...inputs, core, err);
    return { el, core, reset };
  });

  const [outer, inner] = built;
  const centre = h("div", { class: "hm-bs-bm__el", "aria-hidden": "true", "data-hm-size": "" });
  const paintSize = () => {
    const box = size();
    centre.textContent = box ? `${Math.round(box.w)} × ${Math.round(box.h)}` : tx(bsT(), "admin.js.bs_bm_element", "Element");
  };
  centre.addEventListener("hm-layout", paintSize);
  painters.push(paintSize);
  if (inner) {
    outer.core.append(inner.el);
    inner.core.append(centre);
  } else if (outer) outer.core.append(centre);

  // Presets set the padding: all four sides when linked, else top and bottom.
  const pad = rings.find((r) => r.name === "padding");
  const tools = [];
  if (pad) {
    const steps = presetSteps(palette);
    const presets = steps.map(({ label, value }) => {
      const b = h("button", { type: "button", class: "hm-bs-opt hm-bs-quick", "aria-label": tx(bsT(), "admin.js.bs_bm_padding_preset", "Padding: {size}", { size: label }), "aria-pressed": "false", text: label });
      b.addEventListener("click", () => writer.get("padding")(linked.on ? pad.keys : [pad.keys[0], pad.keys[2]], value));
      return { b, label, value };
    });
    painters.push(() => {
      const sides = linked.on ? pad.keys : [pad.keys[0], pad.keys[2]];
      for (const { b, label, value } of presets) {
        b.setAttribute("aria-pressed", String(sides.every((k) => own(k) === value)));
        // Unlinked, a preset leaves left and right alone.
        b.setAttribute("aria-label", linked.on ? tx(bsT(), "admin.js.bs_bm_padding_preset", "Padding: {size}", { size: label }) : tx(bsT(), "admin.js.bs_bm_padding_tb_preset", "Padding top and bottom: {size}", { size: label }));
      }
    });
    tools.push(h("div", { class: "hm-bs-bm__presets", role: "group", "aria-label": tx(bsT(), "admin.js.bs_bm_padding_sizes", "Padding sizes") }, ...presets.map((p) => p.b)));
  }
  if (rings.length) {
    const linkText = tx(bsT(), "admin.js.bs_bm_link_all", "Link all sides");
    const link = actButton("", { class: "hm-bs-linkbtn", "aria-label": linkText, "aria-pressed": String(linked.on), title: linkText });
    link.append(linkIcon());
    link.addEventListener("click", () => {
      linked.on = !linked.on;
      link.setAttribute("aria-pressed", String(linked.on));
      painters.forEach((p) => p());
    });
    tools.push(link, ...built.map((b) => b.reset));
  }
  const hintLine = outer ? h("p", { class: "hm-bs-hintline", text: tx(bsT(), "admin.js.bs_bm_hint", "Drag a number or a handle. Shift moves by 10.") }) : null;
  const el = h("div", { class: `hm-bs-bm${inner ? " hm-bs-bm--nested" : ""}` }, ...(tools.length ? [h("div", { class: "hm-bs-bm__tools" }, ...tools)] : []), ...(outer ? [outer.el] : []), hintLine);
  return { el, keys: rings.flatMap((r) => r.keys), paint: () => painters.forEach((p) => p()) };
}
