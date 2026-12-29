// Host side of the plugin page bridge. A plugin's admin page runs in a
// sandboxed iframe (opaque origin, no cookies, no network). It asks this script
// for things with postMessage; this script forwards only what the plugin may do
// to the bridge endpoint, which runs as the signed-in user and enforces the
// plugin's granted permissions again on the server.
//
//   iframe -> {hm:1, id, op:"ready"}                         -> {hm:1, type:"hello", plugin, functions, timeZone, camera, nonce}
//   iframe -> {hm:1, id, nonce, op:"route", method, path, query, body}  (the plugin's own routes)
//   iframe -> {hm:1, id, nonce, op:"host", fn, args}                    (a granted host function; owner only)
//   iframe -> {hm:1, id, nonce, op:"inputs", values}                    (run inputs, kept in core's start form; no request is made)
//   iframe -> {hm:1, id, nonce, op:"run.start", run, inputs}            (owner only, needs a recent click: core's confirm names the run and inputs; Start posts to the owner-only start route)
//   iframe -> {hm:1, id, nonce, op:"admin.open", screen, item}         (a fixed core screen, needs a recent click: core checks the item and the user's role and returns its address to this script only; the whole admin window moves there, the page gets {ok} back)
//   iframe -> {hm:1, id, nonce, op:"download", path, query}            (a GET of the plugin's own route saved as a file, needs a recent click: core checks the route's answer (200, CSV/PDF/JSON, size, filename); the bytes go to the admin window's download, the page gets {ok} back)
//   iframe -> {hm:1, id, nonce, op:"camera.capture"}                    (only with the owner's camera grant and a recent click: core's own dialog, one JPEG back; no request is made)
//   iframe -> {hm:1, nonce, op:"height", height}                       (the page's height; only the screen tab's frame follows it, clamped 320..20000 px; no request, no reply)
//
// The bridge belongs to the ONE document the frame loads first. A sandboxed
// frame can still navigate itself, and the next document has the same opaque
// origin, so it could keep using the bridge. The frame is therefore created
// here, with its load listener in place before it starts loading; the first
// load is the plugin's page, and any later load means it navigated: relaying
// stops for good, the frame is blanked (its one-time URL ticket is spent, so
// it cannot be loaded again) and a notice asks for a reload. Replies go only to the frame's own window, only while it
// is still in that first document, and every request must carry the nonce the
// first document was greeted with.
//
// Not stopped here: a page can still leave through ONE navigation, with
// whatever it had already read in the URL (docs/PLUGIN_API.md, "Admin page").

// The camera module is loaded only for a page that holds the grant, so an
// ungranted page fetches nothing extra.

/**
 * bridgeAnswer turns the bridge's HTTP answer into the value the page gets. A JSON body is the
 * bridge's own answer and passes through unchanged; anything else (core's "Request blocked" page
 * after the session or form token expired, a sign-in page after a redirect, a proxy's error page)
 * becomes a readable Error instead of a JSON parse failure. Neither the body nor the address
 * reaches the page. messages = {signedOut, expired, failed}: the texts for a redirect, a 403 and
 * any other status.
 */
export function bridgeAnswer({ status, contentType, text, redirected }, messages) {
  if (/\bjson\b/i.test(contentType || "")) {
    try {
      return JSON.parse(text);
    } catch { /* not the bridge's JSON: fall through to the status message */ }
  }
  if (redirected) throw new Error(messages.signedOut);
  if (status === 403) throw new Error(messages.expired);
  throw new Error(messages.failed);
}

function init() {
  const holder = document.querySelector("[data-hm-pluginframe]");
  if (!holder || holder.dataset.bound) return;
  holder.dataset.bound = "1";
  const tpl = holder.querySelector("template");
  const frame = tpl?.content.querySelector("iframe")?.cloneNode(true);
  if (!frame) return;
  const src = holder.dataset.src;
  const plugin = holder.dataset.plugin;
  const bridge = holder.dataset.bridge;
  const camera = holder.dataset.camera === "1";
  const zone = holder.dataset.zone || undefined; // the site time zone (IANA name), for the page's own dates; absent when the host names none
  const fit = holder.dataset.fit === "1"; // only the screen tab sizes its frame to the page
  const functions = new Set((holder.dataset.functions || "").split(",").filter(Boolean));
  let runs = new Map();
  try {
    runs = new Map(JSON.parse(holder.dataset.runs || "[]").map((r) => [r.name, r]));
  } catch { /* no runs: the page is not the owner's */ }
  const notice = holder.querySelector("[data-hm-pluginframe-notice]");
  const csrf = () => document.querySelector('meta[name="csrf-token"]')?.content ?? "";

  const bytes = crypto.getRandomValues(new Uint8Array(16));
  const nonce = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  let loads = 0;
  let dead = false;

  // The page reports its height; only this frame is resized, within bounds.
  const MIN_HEIGHT = 320;
  const MAX_HEIGHT = 20000;
  // A page whose own height follows the frame (body { min-height: 100vh } plus a margin, or
  // height: 110vh) reports a taller page right after every resize of ours. A taller report inside
  // the echo window (max(ECHO_MS, ECHO_FRAMES host animation frames) after the last resize that
  // changed the height) is taken as that echo, whatever its step. After RUNAWAY echoes in a row
  // the frame freezes: it never drops a report, it keeps the latest as `pending` and applies it
  // once, TRAILING_MS after the last report. If that apply is echoed again the page is a runaway
  // and the frame stops growing until a report arrives outside the window (the user, say "Load
  // more"), which is applied and ends the freeze. A shrinking report always applies.
  // A report dropped that way may be real growth, so it is retried: after RETRY_MS, doubling up
  // to RETRY_CAP_MS, at most RETRY_MAX times per chain. A retry applies the latest `pending` if it
  // is still taller than the frame, as one more probe: if it is echoed again the guard trips and
  // the next, longer retry is armed. A report outside the echo window (or a shrink) ends the chain.
  const RUNAWAY = 4;
  const ECHO_MS = 150;
  const ECHO_FRAMES = 4;
  const ECHO_CAP_MS = 1000;
  const TRAILING_MS = 250;
  const RETRY_MS = 300, RETRY_CAP_MS = 1200, RETRY_MAX = 3;
  let retryTimer = 0, retries = 0;
  let pending = 0, scheduled = false, lastSeen = 0, streak = 0;
  let frozen = false, runaway = false, trailing = false, timer = 0;
  let echoUntil = -Infinity, epoch = 0;
  const reset = () => {
    streak = 0;
    frozen = runaway = trailing = false;
    clearTimeout(timer);
    timer = 0;
    clearTimeout(retryTimer);
    retryTimer = 0;
    retries = 0;
  };
  // write sets the frame to `pending`. A write that changes nothing leaves the echo window alone.
  const write = () => {
    const edge = frame.offsetHeight - frame.clientHeight; // borders (box-sizing: border-box)
    if (pending + edge === frame.offsetHeight) return false;
    frame.style.minHeight = "0";
    frame.style.height = pending + edge + "px";
    const at = performance.now(), mine = ++epoch;
    echoUntil = at + ECHO_CAP_MS; // open until ECHO_FRAMES host frames have passed (a hidden tab runs none)
    let ticks = 0;
    const tick = () => {
      if (mine !== epoch) return;
      if (++ticks < ECHO_FRAMES) requestAnimationFrame(tick);
      else echoUntil = Math.min(at + ECHO_CAP_MS, Math.max(at + ECHO_MS, performance.now()));
    };
    requestAnimationFrame(tick);
    return true;
  };
  const apply = () => {
    scheduled = false;
    if (!frozen) write();
  };
  const applyTrailing = () => {
    timer = 0;
    trailing = write();
  };
  const applyRetry = () => {
    retryTimer = 0;
    if (pending <= frame.clientHeight) return;
    runaway = false;
    trailing = write();
  };
  const retry = () => {
    if (retryTimer || retries >= RETRY_MAX) return;
    retryTimer = setTimeout(applyRetry, Math.min(RETRY_CAP_MS, RETRY_MS * 2 ** retries++));
  };
  const setHeight = (h) => {
    if (typeof h !== "number" || !Number.isFinite(h)) return;
    const n = Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, Math.ceil(h)));
    if (n === lastSeen) return;
    lastSeen = n;
    pending = n;
    if (n > frame.clientHeight && performance.now() < echoUntil) {
      if (runaway) {
        retry();
        return;
      }
      if (trailing) {
        runaway = true;
        clearTimeout(timer);
        timer = 0;
        retry();
        return;
      }
      if (++streak >= RUNAWAY) frozen = true;
      if (frozen) {
        clearTimeout(timer);
        timer = setTimeout(applyTrailing, TRAILING_MS);
        return;
      }
    } else {
      reset();
    }
    if (!scheduled) {
      scheduled = true;
      requestAnimationFrame(apply);
    }
  };

  const reply = (msg) => {
    if (!dead && loads <= 1) frame.contentWindow?.postMessage({ hm: 1, ...msg }, "*");
  };

  // The run inputs the page collected go into the hidden fields of core's own
  // start form, only for the names the form declares, and never over the network:
  // the owner starts the run with core's button, outside the frame.
  const MAX_INPUT = 4096;
  function setRunInputs(values) {
    if (!values || typeof values !== "object" || Array.isArray(values)) throw new Error("values must be an object");
    const form = document.querySelector("[data-hm-run-form]");
    if (!form) throw new Error("no run form on this page");
    for (const name of (form.dataset.hmRunInputNames || "").split(" ").filter(Boolean)) {
      const field = form.querySelector(`input[name="input_${CSS.escape(name)}"]`);
      if (field) field.value = String(values[name] ?? "").slice(0, MAX_INPUT);
    }
    return { ok: true };
  }

  // Starting a run from the page: only the owner's page carries data-runs. Core asks in its own
  // dialog (run title and every input, values cut to 80 characters in the message only), and
  // only Start posts to the owner-only start route. Values are refused, never cut, in the POST.
  const MAX_RUN_INPUTS = 16;
  // shown quotes a value for the dialog: control and bidi characters become spaces, and a cut
  // value ends in "…" with its full length, so a long value cannot pass as a short one.
  const shown = (v) => {
    const t = v.replace(/[\u0000-\u001f\u007f-\u009f\u061c\u200b-\u200f\u2028-\u202e\u2066-\u2069\ufeff]/g, " ");
    return JSON.stringify(t.length > 80 ? t.slice(0, 79) + "… (" + t.length + " characters)" : t);
  };
  let starting = false;
  // A cancel cools the frame down: 3 s, and after 3 cancels no more starts until the page reloads.
  const COOLDOWN_MS = 3000, MAX_CANCELS = 3, CLICK_GUARD_MS = 500;
  let cancels = 0, coolUntil = 0;
  // askConfirm is core's #hm-confirm (openConfirm) without the post: true when the person presses
  // Start, false on Cancel, Esc, or when the dialog is missing or busy. Both listeners go on the first answer.
  function askConfirm(openConfirm, opts) {
    return new Promise((resolve) => {
      const dlg = document.getElementById("hm-confirm");
      if (!dlg || dlg.open) return resolve(false);
      const form = dlg.querySelector("form");
      const done = (v) => {
        form.removeEventListener("submit", onSubmit);
        dlg.removeEventListener("close", onClose);
        resolve(v);
      };
      const openedAt = Date.now();
      // A double-click on the page lands on Start as the dialog opens: ignore submits for a moment.
      const onSubmit = (e) => { e.preventDefault(); if (Date.now() - openedAt < CLICK_GUARD_MS) return; done(true); dlg.close(); };
      const onClose = () => done(false);
      if (!openConfirm({ action: "", ...opts })) return resolve(false);
      form.addEventListener("submit", onSubmit);
      dlg.addEventListener("close", onClose);
    });
  }
  async function startRun(name, inputs) {
    if (!runs.size) throw new Error("only the site owner can start runs");
    const run = runs.get(name);
    if (!run) throw new Error(`no run named "${name}"`);
    const values = inputs ?? {};
    if (typeof values !== "object" || Array.isArray(values)) throw new Error("inputs must be an object");
    const entries = Object.entries(values).map(([k, v]) => [k, String(v ?? "")]);
    if (entries.length > MAX_RUN_INPUTS) throw new Error(`more than ${MAX_RUN_INPUTS} inputs`);
    for (const [k, v] of entries) {
      if (!run.inputs.includes(k)) throw new Error(`unknown input "${k}"`);
      if (new TextEncoder().encode(v).length > MAX_INPUT) throw new Error(`input "${k}" is longer than ${MAX_INPUT} bytes`);
    }
    if (!navigator.userActivation?.isActive) throw new Error("starting a run needs a click on the page first");
    if (starting) throw new Error("a run start is already waiting");
    if (cancels >= MAX_CANCELS) throw new Error("the owner cancelled too many starts; reload the page to try again");
    if (Date.now() < coolUntil) throw new Error("the owner just cancelled a start; wait a few seconds before asking again");
    starting = true;
    try {
      const { openConfirm } = await import("@hm/components");
      const { tx } = await import("@hm/shelllogic");
      const list = entries.map(([k, v]) => `${shown(k)}: ${shown(v)}`).join("\n");
      const label = run.title || run.name;
      const net = run.host ? tx(holder, "admin.js.run_reach", "It may reach {host}.", { host: shown(run.host) }) : tx(holder, "admin.js.run_reach_none", "It may reach no other site.");
      const head = list ? tx(holder, "admin.js.run_start_with", "Start run {name} with:", { name: shown(label) }) : tx(holder, "admin.js.run_start", "Start run {name}", { name: shown(label) });
      const ok = await askConfirm(openConfirm, { title: tx(holder, "admin.js.run_start_title", "Start run?"), okLabel: tx(holder, "admin.js.run_start_ok", "Start"), message: [head, list, net].filter(Boolean).join("\n"), opener: frame });
      if (!ok) {
        cancels++;
        coolUntil = Date.now() + COOLDOWN_MS;
        return { ok: false, error: "cancelled" };
      }
      const res = await fetch(run.start, {
        method: "POST",
        credentials: "same-origin",
        headers: { Accept: "application/json", "X-CSRF-Token": csrf() },
        body: new URLSearchParams(entries.map(([k, v]) => ["input_" + k, v])),
      });
      const out = await res.json().catch(() => null);
      if (!out || typeof out.ok !== "boolean") return { ok: false, error: `the run could not be started (${res.status})` };
      if (out.ok) document.dispatchEvent(new CustomEvent("hm:toast", { detail: { kind: "success", message: tx(holder, "admin.js.run_started", "Started the {name} run.", { name: label }) } }));
      return out;
    } finally {
      starting = false;
    }
  }

  // openAdmin moves the admin window to one fixed core screen. Core checks that the item
  // exists and that the user may open it and answers the address; the page never sees it.
  async function openAdmin(m) {
    // Moving the whole admin needs a person's click (in the page or its frame), not a script.
    if (!navigator.userActivation?.isActive) throw new Error("opening a core screen needs a click on the page first");
    if (m.screen !== "form.submission" && m.screen !== "entity.edit") throw new Error("unknown screen");
    const res = await fetch(bridge, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() },
      body: JSON.stringify({ op: "admin.open", screen: m.screen, id: String(m.item ?? "") }),
    });
    const out = await res.json().catch(() => null);
    // An on-site path: "/" then a character that is not "/" or "\" (browsers read "\" as "/").
    if (res.ok && out?.ok && typeof out.url === "string" && /^\/[^/\\]/.test(out.url)) {
      window.location.assign(out.url);
      return { ok: true };
    }
    // Only core's own refusal (403 with an error object) is shown as one; any other failure is an error of the call.
    if (res.status !== 403 || !out || typeof out.error !== "object" || out.error === null) throw new Error(`the admin could not open that screen (${res.status})`);
    document.dispatchEvent(new CustomEvent("hm:toast", { detail: { kind: "error", message: out.error.message } }));
    return { ok: false, error: out.error };
  }

  const ACTIVATION_MS = 5000;
  let lastDownload = -Infinity;

  // download saves one of the plugin's own GET routes as a file. Core runs the route as the
  // signed-in user and checks its answer; the bytes reach the admin window only, never the page.
  async function download(m) {
    if (typeof m.path !== "string" || !m.path.startsWith("/")) throw new Error("path must start with /");
    // A file download needs a person's click (in the page or its frame), not a script,
    // and one click pays for one download: a second one inside the activation window is refused.
    if (!navigator.userActivation?.isActive) throw new Error("a download needs a click on the page first");
    if (performance.now() - lastDownload < ACTIVATION_MS) throw new Error("one download per click; try again in a moment");
    const mine = (lastDownload = performance.now());
    // No file is saved when the call fails, so a failure gives its own slot back (never a newer call's) and a retry works.
    let res;
    try {
      res = await fetch(bridge, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() },
        body: JSON.stringify({ op: "download", path: m.path, query: m.query || {} }),
      });
    } catch (e) {
      if (lastDownload === mine) lastDownload = -Infinity;
      throw e;
    }
    if (!res.ok && lastDownload === mine) lastDownload = -Infinity;
    if (res.ok) {
      const blob = await res.blob();
      const u = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = u;
      a.download = fileName(res.headers.get("Content-Disposition"));
      a.hidden = true;
      document.body.append(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(u), 60000);
      return { ok: true };
    }
    const out = await res.json().catch(() => null);
    // Only core's own refusal (403 with an error object) is shown as one; any other failure is an error of the call.
    if (res.status !== 403 || !out || typeof out.error !== "object" || out.error === null) throw new Error(`the file could not be downloaded (${res.status})`);
    document.dispatchEvent(new CustomEvent("hm:toast", { detail: { kind: "error", message: out.error.message } }));
    return { ok: false, error: out.error };
  }

  // fileName reads the name core set (already checked there); "download" when it cannot.
  function fileName(cd) {
    const star = /filename\*=utf-8''([^;]+)/i.exec(cd || "");
    if (star) {
      try {
        return decodeURIComponent(star[1]);
      } catch {
        /* fall through to the plain name */
      }
    }
    const plain = /filename="([^"]*)"|filename=([^";]+)/i.exec(cd || "");
    return plain ? plain[1] ?? plain[2] : "download";
  }

  async function forward(m) {
    let body;
    if (m.op === "inputs") {
      return setRunInputs(m.values);
    } else if (m.op === "run.start") {
      return startRun(m.run, m.inputs);
    } else if (m.op === "admin.open") {
      return openAdmin(m);
    } else if (m.op === "download") {
      return download(m);
    } else if (m.op === "camera.capture") {
      if (!camera) throw new Error("camera is not available to this plugin's page");
      // Starting the camera needs a person's click (in the page or its frame), not a script.
      if (!navigator.userActivation?.isActive) throw new Error("camera needs a click on the page first");
      const { capture } = await import("@hm/plugincamera");
      const { tx } = await import("@hm/shelllogic");
      return capture(document.getElementById("plugin-camera"), { denied: tx(holder, "admin.js.camera_denied", "Camera access was blocked. Allow it in the browser to use it here."), unavailable: tx(holder, "admin.js.camera_unavailable", "No camera is available.") });
    } else if (m.op === "route") {
      if (typeof m.path !== "string" || !m.path.startsWith("/")) throw new Error("path must start with /");
      body = { op: "route", method: String(m.method || "GET").toUpperCase(), path: m.path, query: m.query || {}, body: typeof m.body === "string" ? m.body : m.body == null ? "" : JSON.stringify(m.body) };
    } else if (m.op === "host") {
      if (!functions.has(m.fn)) return { ok: false, error: { code: "permission_denied", message: `${m.fn} is not available to this plugin's page` } };
      body = { op: "host", fn: m.fn, args: m.args ?? {} };
    } else {
      throw new Error("unknown op");
    }
    const res = await fetch(bridge, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() },
      body: JSON.stringify(body),
    });
    const { tx } = await import("@hm/shelllogic");
    const messages = {
      signedOut: tx(holder, "admin.js.bridge_signed_out", "You are signed out of the admin. Reload the page to sign in again."),
      expired: tx(holder, "admin.js.bridge_expired", "Your admin session ended or this page is out of date. Reload the page and try again."),
      failed: tx(holder, "admin.js.bridge_failed", "The admin could not answer (HTTP {status}). Reload the page and try again.", { status: res.status }),
    };
    return bridgeAnswer({ status: res.status, contentType: res.headers.get("Content-Type"), text: await res.text(), redirected: res.redirected }, messages);
  }

  // The frame may announce itself before its load event, so the host greets it
  // on "ready" and again when the first load has finished.
  const hello = () => reply({ type: "hello", plugin, functions: [...functions], timeZone: zone, camera, nonce });

  frame.addEventListener("load", () => {
    loads++;
    if (loads === 1) {
      hello();
      return;
    }
    if (!dead) {
      dead = true;
      frame.src = "about:blank"; // the ticket in src is spent; the page is no longer bridged
      if (notice) notice.hidden = false;
    }
  });

  window.addEventListener("message", async (e) => {
    if (dead || loads > 1 || !frame.contentWindow || e.source !== frame.contentWindow) return;
    const m = e.data;
    if (!m || m.hm !== 1 || typeof m.op !== "string") return;
    if (m.op === "ready") {
      hello();
      return;
    }
    if (m.nonce !== nonce) return;
    if (m.op === "height") {
      if (fit) setHeight(m.height);
      return; // local only: nothing is forwarded or replied
    }
    try {
      const result = await forward(m);
      reply({ type: "result", id: m.id, result });
    } catch (err) {
      reply({ type: "result", id: m.id, error: String(err?.message || err) });
    }
  });

  frame.src = src;
  tpl.replaceWith(frame);
}

if (typeof document !== "undefined") {
  init();
  document.addEventListener("htmx:afterSettle", init);
}
