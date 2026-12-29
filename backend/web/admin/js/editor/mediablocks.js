// Long-form media blocks: pull quote, gallery, audio and file. Each serialises through
// longform.js to the markup the server sanitiser keeps. The admin CSP frames and plays
// nothing, so audio shows as a card and the gallery as thumbnails; a click on one edits its
// alt text and caption in the image details popover (kit.js).
import { Node } from "@tiptap/core";
import { gallerySpec, audioSpec, fileSpec, clampColumns, CLASSES } from "@hm/editor/longform";
import { openImageDetails } from "@hm/editor/kit";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

const MAX_IMAGES = 12;

/** Applies attrs to the node at getPos() through one undoable transaction. */
function patchAttrs(editor, getPos, current, patch) {
  const pos = getPos();
  if (typeof pos === "number") editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { ...current.attrs, ...patch }));
}

function textField(label, value, placeholder, onInput) {
  const input = document.createElement("input");
  input.type = "text";
  input.className = "hm-field__control";
  input.value = value ?? "";
  input.placeholder = placeholder;
  input.setAttribute("aria-label", label);
  input.addEventListener("input", () => onInput(input.value));
  return input;
}

function blockButton(label, onClick) {
  const b = document.createElement("button");
  b.type = "button";
  b.className = "hm-ed__blockbtn";
  b.textContent = label;
  b.addEventListener("click", onClick);
  return b;
}

export const PullQuote = Node.create({
  name: "pullQuote",
  group: "block",
  content: "paragraph+",
  defining: true,
  parseHTML: () => [{ tag: `blockquote.${CLASSES.pullquote}`, priority: 60 }],
  renderHTML: () => ["blockquote", { class: CLASSES.pullquote }, 0],
});

export const Gallery = Node.create({
  name: "gallery",
  group: "block",
  atom: true,
  draggable: true,
  addOptions: () => ({ pickImage: null }), // (cb) => opens the library picker, cb(url)
  addAttributes: () => ({ columns: { default: 3, rendered: false }, images: { default: [], rendered: false } }),
  parseHTML: () => [
    {
      tag: `figure.${CLASSES.gallery}`,
      priority: 61, // before the captioned image, which takes any figure with a picture
      getAttrs: (el) => ({
        columns: clampColumns((String(el.className).match(/hm-gallery--(\d)/) || [])[1]),
        images: [...el.querySelectorAll(":scope > figure")]
          .map((f) => ({
            src: f.querySelector("img")?.getAttribute("src") ?? "",
            alt: f.querySelector("img")?.getAttribute("alt") ?? "",
            caption: f.querySelector("figcaption")?.textContent ?? "",
          }))
          .filter((i) => i.src),
      }),
    },
  ],
  renderHTML: ({ node }) => gallerySpec(node.attrs.columns, node.attrs.images),
  addNodeView() {
    const pickImage = this.options.pickImage;
    return ({ node, editor, getPos }) => {
      let current = node;
      const dom = document.createElement("div");
      dom.className = "hm-ed__gallery";
      dom.setAttribute("contenteditable", "false");
      const set = (patch) => patchAttrs(editor, getPos, current, patch);
      const setImage = (i, patch) => set({ images: current.attrs.images.map((im, j) => (j === i ? { ...im, ...patch } : im)) });
      const build = () => {
        dom.replaceChildren();
        const columns = document.createElement("select");
        columns.className = "hm-field__control";
        columns.setAttribute("aria-label", tx(editorT(), "admin.js.ed_images_per_row", "Images per row"));
        for (const n of [2, 3, 4]) {
          const o = document.createElement("option");
          o.value = String(n);
          o.textContent = tx(editorT(), "admin.js.ed_n_per_row", "{n} per row", { n });
          o.selected = n === clampColumns(current.attrs.columns);
          columns.append(o);
        }
        columns.addEventListener("change", () => set({ columns: clampColumns(columns.value) }));
        dom.append(columns);
        current.attrs.images.forEach((im, i) => {
          const item = document.createElement("div");
          item.className = "hm-ed__gallery-item";
          const img = document.createElement("img");
          img.src = im.src;
          img.alt = "";
          // The picture is the button for its alt text and caption (no fields in the text).
          const open = document.createElement("button");
          open.type = "button";
          open.className = "hm-ed__gallery-img";
          open.setAttribute("aria-label", im.alt ? tx(editorT(), "admin.js.ed_gallery_img_alt", "Alt text and caption for image {n}: {alt}", { n: i + 1, alt: im.alt }) : tx(editorT(), "admin.js.ed_gallery_img_noalt", "Alt text and caption for image {n} (no alt text yet)", { n: i + 1 }));
          open.title = tx(editorT(), "admin.js.ed_gallery_edit_alt", "Edit alt text and caption");
          open.append(img);
          open.addEventListener("click", () =>
            openImageDetails({
              attrs: im,
              second: "caption",
              focus: "alt",
              anchor: () => {
                const r = open.isConnected ? open.getBoundingClientRect() : null;
                return r && { left: r.left, top: r.top, bottom: r.bottom };
              },
              onSave: (vals) => setImage(i, vals),
              restoreFocus: () => editor.commands.focus(),
            }),
          );
          item.append(open);
          if (im.caption) {
            const cap = document.createElement("span");
            cap.className = "hm-muted hm-ed__gallery-caption";
            cap.textContent = im.caption;
            item.append(cap);
          }
          item.append(
            blockButton(tx(editorT(), "admin.js.ed_remove_image_n", "Remove image {n}", { n: i + 1 }), () => set({ images: current.attrs.images.filter((_, j) => j !== i) })),
          );
          dom.append(item);
        });
        if (current.attrs.images.length < MAX_IMAGES) {
          dom.append(blockButton(tx(editorT(), "admin.js.ed_add_an_image", "Add an image"), () => pickImage?.((url) => set({ images: [...current.attrs.images, { src: url, alt: "", caption: "" }] }))));
        }
      };
      build();
      return {
        dom,
        stopEvent: (e) => e.target instanceof HTMLElement && e.target.closest("input, select, button") !== null,
        ignoreMutation: () => true,
        update: (n) => {
          if (n.type !== current.type) return false;
          const typing = dom.contains(document.activeElement) && document.activeElement instanceof HTMLInputElement;
          const sameShape = n.attrs.images.length === current.attrs.images.length && n.attrs.columns === current.attrs.columns;
          current = n;
          if (!(typing && sameShape)) build();
          return true;
        },
      };
    };
  },
});

export const Audio = Node.create({
  name: "audioBlock",
  group: "block",
  atom: true,
  draggable: true,
  addAttributes: () => ({ src: { default: "", rendered: false }, name: { default: "", rendered: false } }),
  parseHTML: () => [
    {
      tag: `figure.${CLASSES.audio}`,
      priority: 60,
      getAttrs: (el) => {
        const s = el.querySelector("audio")?.getAttribute("src");
        return s ? { src: s, name: s.split("/").pop() } : false;
      },
    },
  ],
  renderHTML: ({ node }) => audioSpec(node.attrs.src),
  addNodeView() {
    return ({ node }) => {
      const dom = document.createElement("div");
      dom.className = "hm-ed__mediacard";
      dom.setAttribute("contenteditable", "false");
      dom.textContent = tx(editorT(), "admin.js.ed_audio_card", "Audio: {name}. It plays on the published page.", { name: node.attrs.name || node.attrs.src });
      return { dom };
    };
  },
});

export const FileBlock = Node.create({
  name: "fileBlock",
  group: "block",
  atom: true,
  draggable: true,
  addAttributes: () => ({ href: { default: "", rendered: false }, name: { default: "", rendered: false }, meta: { default: "", rendered: false } }),
  parseHTML: () => [
    {
      tag: `p.${CLASSES.file}`,
      priority: 60,
      getAttrs: (el) => {
        const a = el.querySelector("a");
        if (!a) return false;
        return { href: a.getAttribute("href"), name: a.textContent, meta: (el.querySelector("span")?.textContent ?? "").replace(/^\(|\)$/g, "") };
      },
    },
  ],
  renderHTML: ({ node }) => fileSpec(node.attrs.href, node.attrs.name, node.attrs.meta),
  addNodeView() {
    return ({ node, editor, getPos }) => {
      let current = node;
      const dom = document.createElement("div");
      dom.className = "hm-ed__mediacard";
      dom.setAttribute("contenteditable", "false");
      const meta = document.createElement("span");
      meta.textContent = `(${node.attrs.meta})`;
      const name = textField(tx(editorT(), "admin.js.ed_link_text", "Link text"), node.attrs.name, tx(editorT(), "admin.js.ed_link_text", "Link text"), (v) => patchAttrs(editor, getPos, current, { name: v }));
      dom.append(name, meta);
      return {
        dom,
        stopEvent: (e) => e.target instanceof HTMLInputElement,
        ignoreMutation: () => true,
        update: (n) => {
          if (n.type !== current.type) return false;
          current = n;
          if (document.activeElement !== name) name.value = n.attrs.name ?? "";
          meta.textContent = `(${n.attrs.meta})`;
          return true;
        },
      };
    };
  },
});
