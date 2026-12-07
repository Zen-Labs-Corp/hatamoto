// Long-form block markup shared by the editor nodes. Pure: no imports, so Node can load it.
// It must equal the server fixtures (internal/entity/testdata/longform) byte for byte:
// the server sanitiser is the authority, so a contract change is an edit here plus the fixtures.

export const CLASSES = {
  fnRef: "hm-fn-ref",
  footnotes: "hm-footnotes",
  fnBack: "hm-fn-back",
  pullquote: "hm-pullquote",
  gallery: "hm-gallery",
  audio: "hm-audio",
  file: "hm-file",
};
export const BACK_TEXT = "Back to text";

export const fnId = (n) => `fn-${n}`;
export const fnRefId = (n) => `fnref-${n}`;
export const clampColumns = (n) => Math.min(4, Math.max(2, Number(n) || 3));

// ProseMirror DOMOutputSpecs. Attribute key order is the serialised order.
export const footnoteRefSpec = (n) => ["sup", { class: CLASSES.fnRef }, ["a", { href: `#${fnId(n)}`, id: fnRefId(n) }, String(n)]];
export const footnoteItemSpec = (n, note) => ["li", { id: fnId(n) }, `${note} `, ["a", { href: `#${fnRefId(n)}`, class: CLASSES.fnBack }, BACK_TEXT]];
export const footnotesSpec = (notes) => ["ol", { class: CLASSES.footnotes }, ...notes.map((t, i) => footnoteItemSpec(i + 1, t))];
export const gallerySpec = (columns, images) => [
  "figure",
  { class: `${CLASSES.gallery} ${CLASSES.gallery}--${clampColumns(columns)}` },
  ...images.map((im) => {
    const img = ["img", { src: im.src, alt: im.alt ?? "" }];
    return im.caption ? ["figure", {}, img, ["figcaption", {}, im.caption]] : ["figure", {}, img];
  }),
];
// controls is "" (not true): the sanitiser serialises controls="" and the round trip must match.
export const audioSpec = (src) => ["figure", { class: CLASSES.audio }, ["audio", { controls: "", src }]];
export const fileSpec = (href, name, meta) => ["p", { class: CLASSES.file }, ["a", { href }, name], " ", ["span", {}, `(${meta})`]];

/** Footnote numbers follow marker order: notes in marker order -> [{n, note}]. */
export const numberNotes = (notes) => notes.map((note, i) => ({ n: i + 1, note }));

/** Mirrors Go admin/media.go humanSize ("%.1f MB", "%.0f KB", "%d bytes"). */
export function humanSize(bytes) {
  const n = Math.max(0, Math.floor(Number(bytes) || 0));
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) {
    const kb = n / (1 << 10);
    const floor = Math.floor(kb);
    const diff = kb - floor;
    // Go rounds exact halves to even; toFixed rounds them up.
    const rounded = diff === 0.5 ? (floor % 2 === 0 ? floor : floor + 1) : Math.round(kb);
    return `${rounded} KB`;
  }
  return `${n} bytes`;
}

/** "PDF" for application/pdf, else the upper-cased extension of name, else "FILE". Never empty. */
export function fileKind(mime, name) {
  if (mime === "application/pdf") return "PDF";
  const m = /\.([A-Za-z0-9]{1,8})$/.exec(String(name ?? ""));
  return m ? m[1].toUpperCase() : "FILE";
}
/** The contract's (TYPE, SIZE) span text: both parts are always present. */
export const fileMeta = (mime, name, bytes) => `${fileKind(mime, name)}, ${humanSize(bytes)}`;

// Provider templates (shared with embed.js). Mirror Go entity.playerPattern.
export const PLACEHOLDER = /\{([a-z]{1,20})\}/g;
export const VALUE_CLASS = "[A-Za-z0-9._~:@%-]+";
const escapeRe = (s) => s.replace(/[.*+?^${}()|[\]\\\/]/g, "\\$&");

// Walks a template: literal parts through lit(), placeholders through ph(name, seenBefore).
function compile(template, lit, ph) {
  let out = "";
  let last = 0;
  const seen = new Set();
  for (const m of template.matchAll(PLACEHOLDER)) {
    out += lit(template.slice(last, m.index)) + ph(m[1], seen.has(m[1]));
    seen.add(m[1]);
    last = m.index + m[0].length;
  }
  return out + lit(template.slice(last));
}

/** Prefix-matching RegExp for a player template (no "$", like the Go sanitiser pattern). */
export function playerRegExp(template) {
  const rest = String(template).replace(/^https:\/\//, "");
  return new RegExp("^https://" + compile(rest, escapeRe, () => VALUE_CLASS));
}

/** RegExp for a link template; each placeholder is a named group (a repeat is a backreference). */
export function linkRegExp(template) {
  const rest = String(template).replace(/^https?:\/\//, "").replace(/^www\./, "");
  const body = compile(
    rest,
    escapeRe,
    (name, again) => (again ? `\\k<${name}>` : `(?<${name}>[^/?#&]+)`),
  );
  return new RegExp("^https?://(?:www\\.)?" + body + "(?:[/?#&].*)?$");
}

/** Fills a template with encoded values; null when a value is missing, "." or "..". */
export function fillTemplate(template, values) {
  let ok = true;
  const out = compile(
    String(template),
    (s) => s,
    (name) => {
      const v = values?.[name];
      if (v == null || v === "" || v === "." || v === "..") {
        ok = false;
        return "";
      }
      return encodeURIComponent(v);
    },
  );
  return ok ? out : null;
}
