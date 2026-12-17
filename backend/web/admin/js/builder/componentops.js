// Component helpers (pure, no DOM, no fetch): the names the wire format uses for component props and per-use values,
// and the ops the editor builds from them. Lazy: loaded with reuse.js. Run: node --test scripts/admin-qa/unit/builder-components.test.mjs
export const PROPS = "props"; // ref p key: {key: string | boolean}; absent = default; removing it resets
export const DOC_PROPS = "props"; // block doc defs [{key, type, label}] (no stored default); GET/make replies add `default`
export const PROP_TYPES = ["text", "link", "image", "toggle"];
export const TOGGLE_FIELD = "hidden"; // a toggle binds only p.hidden, on = shown
export const MAX_PROPS = 32;
export const LABEL_MAX = 80;
export const BIND_TYPE = { text: "text", url: "link", image: "image" }; // element prop `bind` class -> prop type
const PREFIX = "prop.";
export const bindOf = (key) => PREFIX + key;
export const keyOf = (src) => (typeof src === "string" && src.startsWith(PREFIX) ? src.slice(PREFIX.length) : null);
export const keyOk = (k) => /^[a-z][a-z0-9_]{0,31}$/.test(k);
export const detachURL = (urls, id) => `${urls.blocks}/${encodeURIComponent(id)}/detach`;
/** {key: default} from a reply's props ([{key, type, label, default}]). */
export const defaultsOf = (items) => Object.fromEntries((items ?? []).map((p) => [p.key, p.default]));
