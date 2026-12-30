// Keeps imported markup intact in the rich text editor. The plain schema drops every
// element it has no node for, so a body is read block by block here: a block the schema
// can hold without loss parses as usual, a wrapper becomes a RawContainer whose text
// stays editable, and anything else is one RawHtml block (htmlblocks.js has both nodes).
import { Extension, Mark, Node, getSchema } from "@tiptap/core";
import { DOMParser as PMDOMParser, DOMSerializer } from "@tiptap/pm/model";
import { RawContainer, RawHtml, closeTag, inertDocument, openTag, rawContainerView, rawHtmlView, serializeDomNode } from "@hm/editor/htmlblocks";

const words = (s) => new Set(s.split(" "));
const BLOCK = "address article aside audio blockquote center dd details div dl dt figcaption figure footer form h1 h2 h3 h4 h5 h6 header hr iframe li main nav object ol p pre section summary table ul video";
const BLOCKS = words(BLOCK);
const BLOCK_SELECTOR = BLOCK.replaceAll(" ", ",");
const MARKS = words("a strong em s u code span");
const CONTAINERS = words("address article aside blockquote center details div figcaption figure footer h1 h5 h6 header main nav pre section summary");
const TABLE_PARTS = words("thead tbody tfoot tr");
const TABLE_CELLS = words("caption td th");
/** Elements the editor's own nodes may hold; every other element is a wrapper or raw. */
const NATIVE = "p,h2,h3,h4,ul,ol,blockquote,pre,hr,img,table,div.callout,div.faq,div.embed,div.html-block,figure.hm-gallery,figure.hm-audio,figure:not([class]):not([id])";
/** The blog editor's atoms: their nodes rebuild the markup from its data. */
const OWN_ATOMS = { embed: "div.embed", gallery: "figure.hm-gallery", audioBlock: "figure.hm-audio", fileBlock: "p.hm-file", footnotes: "ol.hm-footnotes", cut: "hr.hm-cut" };

const isElement = (n) => n.nodeType === 1;
const solid = (text) => text.replace(/[ \t\r\n\f]+/g, "");
const fragmentOf = (html) => {
  const tpl = inertDocument().createElement("template");
  tpl.innerHTML = html;
  return tpl.content;
};

// ---- nodes ---------------------------------------------------------------------------

const KEPT = { paragraph: ["class", "id"], heading: ["class", "id"], bulletList: ["class", "id"], orderedList: ["class", "id"], listItem: ["class", "id"], blockquote: ["class", "id"], codeBlock: ["class", "id"], horizontalRule: ["class", "id"], image: ["class", "id", "loading"], link: ["id", "title"] };
for (const names of Object.values(KEPT)) names.push("style");
/** Set on a list item whose text had no paragraph of its own; toFragment takes the editor's paragraph out again. */
const BARE = "data-keep-bare";

/** The colours of a style attribute, the only part of one the site stores. */
const coloursOf = (el) => ["color", "background-color"].map((p) => [p, el.style?.getPropertyValue(p)]).filter(([, v]) => v).map((d) => d.join(": ")).join("; ");

/** Attributes of stored blocks. They are read from data-keep-* (set by prepare), so pasted markup brings none, and Enter does not copy them. */
const KeepAttrs = Extension.create({
  name: "keepAttrs",
  addGlobalAttributes() {
    return Object.entries(KEPT).map(([type, names]) => ({
      types: [type],
      attributes: Object.fromEntries(
        [...names, ...(type === "listItem" ? ["bare"] : [])].map((name) => [name === "bare" ? BARE : name, name === "bare" ? { default: null, parseHTML: (el) => el.getAttribute(BARE), renderHTML: (attrs) => (attrs[BARE] ? { [BARE]: "1" } : {}) } : { default: null, keepOnSplit: false, parseHTML: (el) => el.getAttribute(`data-keep-${name}`), renderHTML: (attrs) => (attrs[name] ? { [name]: attrs[name] } : {}) }]),
      ),
    }));
  },
});

/** A span with a class or an id around text. Ranked below the link mark: <a><span> keeps its order. */
const KeptSpan = Mark.create({
  name: "keptSpan",
  priority: 900,
  excludes: "",
  addAttributes: () => ({ class: { default: null }, id: { default: null }, style: { default: null, parseHTML: (el) => el.getAttribute("data-keep-style") } }),
  parseHTML: () => [{ tag: "span[data-keep-span]" }],
  renderHTML: ({ HTMLAttributes }) => ["span", HTMLAttributes, 0],
});

/** Text that sits directly in a wrapper, without a paragraph of its own. */
const LooseText = Node.create({
  name: "looseText",
  group: "block",
  content: "inline*",
  parseHTML: () => [{ tag: "div[data-raw-text]", priority: 1000 }],
  renderHTML: () => ["div", { "data-raw-text": "" }, 0],
  addKeyboardShortcuts() {
    // Two loose texts in a row would run together, so Enter breaks the line instead.
    return { Enter: () => this.editor.state.selection.$from.parent.type.name === this.name && this.editor.commands.setHardBreak() };
  },
});

/** An element inside a line of text that has no node or mark: a picture, an empty anchor, a player. */
const RawInline = Node.create({
  name: "rawInline",
  group: "inline",
  inline: true,
  atom: true,
  addAttributes: () => ({ html: { default: "", rendered: false } }),
  parseHTML: () => [{ tag: "span[data-raw-inline]", priority: 1000, getAttrs: (el) => ({ html: el.getAttribute("data-raw-inline") ?? "" }) }],
  renderHTML: ({ node }) => ["span", { "data-raw-inline": node.attrs.html }],
  renderText: ({ node }) => fragmentOf(node.attrs.html).textContent,
  addNodeView: () => ({ node }) => {
    // Only the text and picture addresses are read: the markup never enters the page.
    const src = fragmentOf(node.attrs.html);
    const dom = document.createElement("span");
    dom.className = "hm-ed__inline";
    for (const from of src.querySelectorAll("img[src]")) {
      const img = document.createElement("img");
      img.src = from.getAttribute("src");
      img.alt = from.getAttribute("alt") ?? "";
      dom.append(img);
    }
    dom.append(src.textContent.trim());
    const media = src.querySelector("iframe, audio, video");
    if (media) dom.append({ iframe: "Embed", audio: "Audio", video: "Video" }[media.localName]);
    return { dom };
  },
});

const NAMES = { p: "Picture", details: "Details", summary: "Summary", figure: "Figure", figcaption: "Caption", blockquote: "Quote", h1: "Heading 1", h5: "Heading 5", h6: "Heading 6", pre: "Preformatted text" };

/** <div class="wp-block-media-text"> is "Media text"; a wrapper without a known name is "Section". */
export function wrapperName(open) {
  const el = fragmentOf(open).firstElementChild;
  const block = /(?:^|\s)wp-block-([a-z][a-z0-9-]*)/.exec(el?.getAttribute("class") ?? "")?.[1].replace(/[-_]+/g, " ").trim();
  return NAMES[el?.localName] ?? (block ? block[0].toUpperCase() + block.slice(1) : "Section");
}

/** A table the table node would change (header or footer group, caption, classes), shown as a table. */
const tableNode = (name, group, content, extra = {}) =>
  RawContainer.extend({
    name,
    group,
    content,
    draggable: false,
    ...extra,
    parseHTML: () => [{ tag: `div[data-raw-container="${name}"]`, priority: 1001, getAttrs: (el) => ({ open: el.getAttribute("data-open") ?? "", close: el.getAttribute("data-close") ?? "" }) }],
    renderHTML: ({ node }) => ["div", { "data-raw-container": name, "data-open": node.attrs.open, "data-close": node.attrs.close }, 0],
    addNodeView: () => ({ node }) => {
      const from = fragmentOf(node.attrs.open).firstElementChild;
      const dom = document.createElement(from?.localName ?? "div");
      for (const a of ["colspan", "rowspan"]) if (from?.hasAttribute(a)) dom.setAttribute(a, from.getAttribute(a));
      return { dom, contentDOM: dom };
    },
  });

const WRAPPERS = ["rawContainer", "keptTable", "keptTablePart", "keptTableCell"];

/** Added to the rich text editor's extensions. */
export const keepExtensions = () => [
  KeepAttrs,
  KeptSpan,
  LooseText,
  RawInline,
  RawHtml.extend({ group: "block", renderText: ({ node }) => fragmentOf(node.attrs.html).textContent, addNodeView: () => rawHtmlView() }),
  RawContainer.extend({ group: "block", content: "block*", addNodeView: () => rawContainerView(wrapperName) }),
  tableNode("keptTable", "block", "tablePart*"),
  tableNode("keptTablePart", "tablePart", "tablePart*"),
  tableNode("keptTableCell", "tablePart", "block*"),
];

// ---- document to HTML ----------------------------------------------------------------

const serializers = new WeakMap();
/** The serializer must return an element: this one stands around content that has none and is unwrapped again. */
const LOOSE = "hm-loose";
const loose = (...kids) => {
  const el = inertDocument().createElement(LOOSE);
  el.append(...kids);
  return el;
};

function toFragment(content, schema) {
  let s = serializers.get(schema);
  if (!s) {
    const nodes = DOMSerializer.nodesFromSchema(schema);
    nodes.rawHtml = nodes.rawInline = (n) => ({ dom: loose(fragmentOf(String(n.attrs.html ?? ""))) });
    nodes.looseText = () => {
      const el = loose();
      return { dom: el, contentDOM: el };
    };
    for (const name of WRAPPERS) {
      nodes[name] = (n) => {
        const el = fragmentOf(String(n.attrs.open ?? "") + String(n.attrs.close ?? "")).firstElementChild ?? inertDocument().createElement("div");
        return { dom: el, contentDOM: el };
      };
    }
    s = new DOMSerializer(nodes, DOMSerializer.marksFromSchema(schema));
    serializers.set(schema, s);
  }
  const out = s.serializeFragment(content, { document: inertDocument() });
  for (const el of out.querySelectorAll(LOOSE)) el.replaceWith(...el.childNodes);
  for (const li of out.querySelectorAll(`[${BARE}]`)) {
    li.removeAttribute(BARE);
    const [p, ...more] = li.children;
    if (p?.localName === "p" && !p.attributes.length && !more.some((c) => c.localName === "p")) p.replaceWith(...p.childNodes);
  }
  return out;
}

const KEPT_NODES = new Set(["rawHtml", "rawInline", "looseText", ...WRAPPERS]);

function holdsKept(doc) {
  let found = false;
  doc.descendants((n) => !(found ||= KEPT_NODES.has(n.type.name)));
  return found;
}

/** The HTML of a rich text document, with every kept element written as it was. */
export function richToHtml(doc) {
  let content = doc.content;
  // The editor adds an empty paragraph after a last block that is not one, to type in: it is not part of an imported body.
  const last = doc.lastChild;
  if (doc.childCount > 1 && last.type.name === "paragraph" && !last.content.size && doc.child(doc.childCount - 2).type.name !== "paragraph" && holdsKept(doc)) {
    content = content.cut(0, content.size - last.nodeSize);
  }
  const box = inertDocument().createElement("div");
  box.append(toFragment(content, doc.type.schema));
  return box.innerHTML;
}

// ---- what would be lost --------------------------------------------------------------

const RENAMED = { b: "strong", i: "em", del: "s", strike: "s" };
const tagOf = (el) => RENAMED[el.localName] ?? el.localName;

/** The attributes that matter, as one string. Left out: what the editor adds or the sanitiser removes. Of a style, its colours count. */
function attrsOf(el) {
  const out = [];
  for (const { name, value } of el.attributes) {
    if (name === "rel" || name === "target" || name === BARE) continue;
    if (name === "style") {
      const c = coloursOf(el);
      if (c) out.push(`style=${c}`);
      continue;
    }
    if (name === "class") {
      const c = value.split(/\s+/).filter((x) => x && x !== "entity-link" && x !== "tiptap-table");
      if (c.length) out.push(`class=${c.sort().join(" ")}`);
    } else if (!(value === "" && ["alt", "id", "title"].includes(name)) && !(value === "1" && ["colspan", "rowspan", "start"].includes(name))) {
      out.push(`${name}=${value}`);
    }
  }
  return out.sort().join("|");
}

const onlyImage = (el) => el.children.length === 1 && el.firstElementChild.localName === "img" && !solid(el.textContent);

/** Plain elements the editor adds or drops without a visible change. */
function transparent(el, tag) {
  if (attrsOf(el)) return false;
  if (tag === "p") return ["li", "td", "th"].includes(el.parentNode?.localName);
  return tag === "tbody" || (tag === "figure" && onlyImage(el));
}

/**
 * The content of nodes as comparable text: tags with their attributes and the text with
 * its marks. Spacing, the order of nested marks and the editor's own additions are left
 * out, so two equal strings mean nothing was lost.
 */
function canon(nodes) {
  const out = [];
  let text = null;
  const push = (s) => {
    text = null;
    out.push(s);
  };
  const walk = (list, marks, pre) => {
    for (const n of list) {
      if (n.nodeType === 3) {
        const t = pre ? n.data : solid(n.data);
        if (!t) continue;
        const key = [...new Set(marks)].sort().join("\u0001");
        if (text?.key === key) out[text.at] += t;
        else {
          text = { key, at: out.length + 1 };
          out.push(`\u0002${key}`, t);
        }
      } else if (isElement(n)) {
        const tag = tagOf(n);
        const attrs = attrsOf(n);
        const bare = tag === "colgroup" && [n, ...n.children].every((c) => !attrsOf(c));
        if (bare) continue;
        // The code element the editor puts in a plain <pre>.
        if (tag === "code" && !attrs && n.parentNode?.localName === "pre") {
          walk(n.childNodes, marks, pre);
          continue;
        }
        if (MARKS.has(tag) && (solid(n.textContent) || (!attrs && !n.children.length))) walk(n.childNodes, tag === "span" && !attrs ? marks : [...marks, `${tag} ${attrs}`], pre);
        else if ((tag === "span" && !attrs) || transparent(n, tag)) walk(n.childNodes, marks, pre);
        else {
          push(`<${tag} ${attrs}>`);
          walk(n.childNodes, marks, pre || tag === "pre");
          push(`</${tag}>`);
        }
      }
    }
  };
  walk(nodes, [], false);
  return out.join("\n");
}

// ---- HTML to document ----------------------------------------------------------------

/** {schema} for richToDoc, from the editor's own extension list. */
export const createKeepContext = (extensions) => ({ schema: getSchema(extensions) });

const raw = (nodes) => ({ type: "rawHtml", attrs: { html: nodes.map(serializeDomNode).join("") } });
const isRaw = (n) => n.type === "rawHtml";
const wrapper = (type, el, content) => ({ type, attrs: { open: openTag(el), close: closeTag(el) }, content });
const isInline = (n) => n.nodeType === 3 || (isElement(n) && !BLOCKS.has(n.localName) && !n.querySelector(BLOCK_SELECTOR));

function ownAtom(el, schema) {
  return Object.keys(OWN_ATOMS).find((name) => schema.nodes[name] && el.matches(OWN_ATOMS[name]));
}

/** Marks up copies of stored nodes for the parser. strict: an inline element that would lose something becomes a RawInline too. */
function prepare(box, ctx, strict) {
  const atom = (el) => {
    const s = inertDocument().createElement("span");
    s.setAttribute("data-raw-inline", serializeDomNode(el));
    el.replaceWith(s);
  };
  const walk = (parent, inText) => {
    for (const el of Array.from(parent.children)) {
      if (ownAtom(el, ctx.schema) || el.matches("div.html-block")) continue;
      const tag = tagOf(el);
      if (BLOCKS.has(tag) || /^(t(able|head|body|foot|r|d|h)|col(group)?|caption)$/.test(tag)) {
        // A picture is a block of its own, except inside a line of text.
        walk(el, tag === "li" ? !el.querySelector(":scope > p") : /^(p|h[1-6])$/.test(tag));
      } else if (tag === "br" && !attrsOf(el)) continue;
      else if (tag === "img" && !inText) continue;
      else if (tag === "sup" && ctx.schema.nodes.footnoteRef && el.matches(".hm-fn-ref")) continue;
      else if (tag === "span" && ctx.schema.nodes.factEmbed && el.matches("span[data-fact-entry]")) continue;
      else if (!MARKS.has(tag) || (tag === "a" && !el.hasAttribute("href")) || (attrsOf(el) && !solid(el.textContent) && !el.querySelector("img")) || (strict && !parseInline([el], ctx, false))) atom(el);
      else {
        if (tag === "span" && attrsOf(el)) {
          el.setAttribute("data-keep-span", "");
          if (coloursOf(el)) el.setAttribute("data-keep-style", coloursOf(el));
        }
        walk(el, true);
      }
    }
  };
  walk(box, box.hasAttribute("data-text"));
  for (const el of box.querySelectorAll("p,h2,h3,h4,ul,ol,li,blockquote,pre,hr,img,a")) {
    for (const name of ["class", "id", "title", "loading"]) if (el.getAttribute(name)) el.setAttribute(`data-keep-${name}`, el.getAttribute(name));
    if (coloursOf(el)) el.setAttribute("data-keep-style", coloursOf(el));
    if (el.localName === "li" && !el.querySelector(":scope > p")) el.setAttribute(BARE, "1");
  }
}

function boxOf(nodes, ctx, { strict, text }) {
  const box = inertDocument().createElement("div");
  if (text) box.setAttribute("data-text", "");
  box.append(...nodes.map((n) => n.cloneNode(true)));
  prepare(box, ctx, strict);
  return box;
}

/** A run of inline nodes as a looseText node, or null when something would be lost. */
function parseInline(nodes, ctx, strict, pre = false) {
  const node = PMDOMParser.fromSchema(ctx.schema).parse(boxOf(nodes, ctx, { strict, text: true }), { topNode: ctx.schema.nodes.looseText.create(), preserveWhitespace: pre ? "full" : false });
  return canon(toFragment(node.content, ctx.schema).childNodes) === canon(nodes) ? node : null;
}

/** One element as the editor's own block, or null when something would be lost. */
function parseBlock(el, ctx) {
  // A <pre> without <code> is not a code block (a verse, preformatted text), except a plain one.
  if (el.localName === "pre" && attrsOf(el) && !el.querySelector(":scope > code")) return null;
  const own = ownAtom(el, ctx.schema);
  for (const strict of [false, true]) {
    const box = boxOf([el], ctx, { strict });
    // A footnote marker reads its note from the list elsewhere in the body.
    if (!own && el.querySelector("sup.hm-fn-ref")) box.append(...ctx.notes.map((n) => n.cloneNode(true)));
    const doc = PMDOMParser.fromSchema(ctx.schema).parse(box, { from: 0, to: 1 });
    if (doc.childCount !== 1) continue;
    if (own ? doc.firstChild.type.name === own : canon(toFragment(doc.content, ctx.schema).childNodes) === canon([el])) return doc.firstChild.toJSON();
  }
  return null;
}

function inlineRun(nodes, ctx, top, pre) {
  const run = nodes.slice();
  if (!pre) {
    const blank = (n) => n.nodeType === 3 && !solid(n.data);
    while (run.length && blank(run[0])) run.shift();
    while (run.length && blank(run.at(-1))) run.pop();
  }
  if (!run.length) return [];
  if (run.length === 1 && run[0].localName === "img") return [parseBlock(run[0], ctx) ?? raw(run)];
  if (!run.some((n) => solid(n.textContent) || n.localName === "br")) return [raw(run)];
  const node = parseInline(run, ctx, false, pre) ?? parseInline(run, ctx, true, pre);
  return [node ? { ...node.toJSON(), type: top ? "paragraph" : "looseText" } : raw(run)];
}

function table(el, ctx) {
  const parts = (parent) => {
    const out = [];
    for (const c of parent.children) {
      if (TABLE_CELLS.has(c.localName)) {
        const content = blocks(c, ctx, false);
        out.push(wrapper("keptTableCell", c, content.length ? content : [{ type: "looseText" }]));
      } else if (TABLE_PARTS.has(c.localName)) {
        const inner = parts(c);
        if (!inner) return null;
        out.push(wrapper("keptTablePart", c, inner));
      } else return null;
    }
    return out;
  };
  const content = parts(el);
  return content?.length ? wrapper("keptTable", el, content) : raw([el]);
}

function block(el, ctx, top) {
  const tag = el.localName;
  // A plain <div> line of text is a paragraph, as the schema reads it.
  if (top && tag === "div" && !attrsOf(el) && solid(el.textContent) && Array.from(el.childNodes).every(isInline)) return inlineRun(Array.from(el.childNodes), ctx, true, false)[0];
  const picture = tag === "p" && onlyImage(el);
  const node = el.matches(NATIVE) && !picture ? parseBlock(el, ctx) : null;
  if (node) return node;
  if (tag === "table") return table(el, ctx);
  if (CONTAINERS.has(tag) || picture) {
    const content = blocks(el, ctx, false, tag === "pre");
    if (!content.every(isRaw)) return wrapper("rawContainer", el, content);
  }
  return raw([el]);
}

function blocks(parent, ctx, top, pre = false) {
  const out = [];
  let run = [];
  const flush = () => {
    out.push(...inlineRun(run, ctx, top, pre));
    run = [];
  };
  for (const n of parent.childNodes) {
    if (isInline(n)) run.push(n);
    else if (isElement(n)) {
      flush();
      out.push(block(n, ctx, top));
    }
  }
  flush();
  return out;
}

/** Stored HTML as the editor's document (JSON). */
export function richToDoc(html, ctx) {
  const body = fragmentOf(html);
  const content = blocks(body, { ...ctx, notes: Array.from(body.querySelectorAll("ol.hm-footnotes")) }, true);
  return { type: "doc", content: content.length ? content : [{ type: "paragraph" }] };
}
