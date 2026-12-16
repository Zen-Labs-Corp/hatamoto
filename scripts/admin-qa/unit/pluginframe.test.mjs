// pluginframe.js: a frame that loads a second time is blanked, never reloaded
// from its (spent, one-time) ticket URL. Run: node --test scripts/admin-qa/unit/pluginframe.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../../backend/web/admin/js/pluginframe.js", import.meta.url), "utf8");

test("a second load blanks the frame and shows the notice", () => {
  const code = src.replace(/\/\/.*$/gm, "");
  assert.equal((code.match(/frame\.src\s*=/g) || []).length, 2, "the first load and the blanking, nothing else");
  assert.match(code, /dead = true;\s*frame\.src = "about:blank";\s*if \(notice\) notice\.hidden = false;/);
  assert.doesNotMatch(code, /frame\.src\s*=\s*src\s*;[\s\S]*frame\.src\s*=\s*src\s*;/, "the ticket URL is set once");
});

test("the height op is local: after the nonce check, before forward, no frame.src", () => {
  const code = src.replace(/\/\/.*$/gm, "");
  const nonce = code.indexOf("m.nonce !== nonce");
  const height = code.indexOf('m.op === "height"');
  const forward = code.indexOf("await forward(m)");
  assert.ok(nonce > 0 && nonce < height && height < forward, "source/nonce checks come first, forward last");
  assert.equal((code.match(/frame\.src\s*=/g) || []).length, 2, "the height op adds no navigation");
});

test("no code path opens a new window", () => {
  const code = src.replace(/\/\/.*$/gm, "");
  assert.doesNotMatch(code, /window\.open|top\.location/);
});

// Runs pluginframe.js against a fake page. The frame's content box is `style.height`
// minus a 2px border, as in a border-box iframe; reports come through window "message".
function mountFrame({ active = true, reply = { ok: true, url: "/admin/x" }, status = 200, json = true, disp = "", steps } = {}) {
  const frame = {
    style: {},
    contentWindow: {},
    listeners: {},
    addEventListener(t, f) { this.listeners[t] = f; },
    get offsetHeight() { return parseInt(this.style.height || "400", 10); },
    get clientHeight() { return this.offsetHeight - 2; },
    cloneNode() { return this; },
    postMessage() {},
  };
  frame.contentWindow.postMessage = () => {};
  const holder = {
    dataset: { fit: "1", src: "/x", plugin: "p", bridge: "/b", functions: "" },
    querySelector(sel) {
      if (sel === "template") return { content: { querySelector: () => frame }, replaceWith() {} };
      return null;
    },
  };
  const frames = [];
  const win = { handlers: {}, location: { assign: (u) => seen.assigned.push(u) }, addEventListener(t, f) { this.handlers[t] = f; } };
  const seen = { fetches: 0, assigned: [], toasts: [], posted: [], clicks: [], revoked: [] };
  const doc = {
    dispatchEvent: (ev) => { seen.toasts.push(ev.detail); },
    querySelector: (s) => (s === "[data-hm-pluginframe]" ? holder : null),
    addEventListener() {},
    getElementById: () => null,
    createElement: () => ({ click() { seen.clicks.push({ name: this.download, href: this.href }); }, remove() {} }),
    body: { append() {} },
  };
  const clock = { t: 1000 };
  const timers = new Map();
  let timerId = 0;
  const g = {
    navigator: { userActivation: { isActive: active } },
    fetch: async (_url, init) => { const step = steps?.(seen.fetches) || {}; seen.fetches++; seen.posted.push(JSON.parse(init.body)); if (step.wait) await step.wait; const status_ = step.status ?? status; return { ok: status_ >= 200 && status_ < 300, status: status_, headers: { get: () => disp }, blob: async () => ({ size: 1 }), json: async () => { if (!json) throw new SyntaxError("not json"); return reply; } }; },
    CustomEvent: class { constructor(type, init) { this.type = type; this.detail = init.detail; } },
    URL: { createObjectURL: () => "blob:x", revokeObjectURL: (u) => seen.revoked.push(u) },
    performance: { now: () => clock.t },
    window: win, document: doc, crypto: { getRandomValues: (a) => a },
    requestAnimationFrame: (f) => frames.push(f),
    setTimeout: (f, ms) => { const id = ++timerId; timers.set(id, { f, at: clock.t + ms }); return id; },
    clearTimeout: (id) => { timers.delete(id); },
  };
  new Function(...Object.keys(g), src)(...Object.values(g));
  frame.listeners.load?.();
  const nonce = "00".repeat(16);
  const replies = [];
  frame.contentWindow.postMessage = (m) => replies.push(m);
  const open = (msg, n = nonce) => win.handlers.message({ source: frame.contentWindow, data: { hm: 1, id: 7, nonce: n, op: "admin.open", ...msg } });
  const download = (msg, n = nonce) => win.handlers.message({ source: frame.contentWindow, data: { hm: 1, id: 8, nonce: n, op: "download", ...msg } });
  const report = (height) => win.handlers.message({ source: frame.contentWindow, data: { hm: 1, op: "height", nonce, height } });
  const flush = () => { const q = frames.splice(0); q.forEach((f) => f()); return q.length; };
  // run advances the clock 1 ms at a time: due timers fire, host animation frames run every
  // `period` ms, and onTick(t) lets a fake page report.
  const run = (ms, period, onTick = () => {}) => {
    const end = clock.t + ms;
    while (clock.t < end) {
      clock.t++;
      for (const [id, tm] of [...timers]) if (tm.at <= clock.t) { timers.delete(id); tm.f(); }
      if (clock.t % period === 0) flush();
      onTick(clock.t);
    }
  };
  return { setStatus: (v) => { status = v; }, frame, report, flush, frames, clock, run, seen, replies, open, download, timers };
}

test("a page whose height follows the frame stops growing", () => {
  const { frame, report, flush, clock } = mountFrame();
  report(1000);
  flush();
  for (let i = 0; i < 40; i++) {
    clock.t += 10; // the echo comes right after our resize
    report(frame.clientHeight + 16); // body { min-height: 100vh } + 8px margins
    flush();
  }
  assert.ok(frame.clientHeight < 1000 + 16 * 8, `frame ran away to ${frame.clientHeight}px`);
});

test("a page sized in proportion to the frame stops growing", () => {
  const { frame, report, flush, clock } = mountFrame();
  report(1000);
  flush();
  for (let i = 0; i < 30; i++) {
    clock.t += 10;
    report(Math.round(frame.clientHeight * 1.1)); // height: 110vh
    flush();
  }
  assert.ok(frame.clientHeight < 2000, `frame ran away to ${frame.clientHeight}px`);
});

test("growth in equal steps with time between them keeps growing", () => {
  const { frame, report, flush, clock } = mountFrame();
  report(1000);
  flush();
  for (let i = 1; i <= 12; i++) {
    clock.t += 1000; // a click on "Load more", 800px each time
    report(1000 + 800 * i);
    flush();
  }
  assert.equal(frame.clientHeight, 1000 + 800 * 12);
});

test("a user-driven report after a freeze resumes growth", () => {
  const { frame, report, flush, clock } = mountFrame();
  report(1000);
  flush();
  for (let i = 0; i < 10; i++) {
    clock.t += 10;
    report(frame.clientHeight + 16);
    flush();
  }
  const frozenAt = frame.clientHeight;
  clock.t += 1000;
  report(frozenAt + 800);
  flush();
  assert.equal(frame.clientHeight, frozenAt + 800);
});

test("real growth of changing steps is followed", () => {
  const { frame, report, flush, clock } = mountFrame();
  for (const h of [500, 650, 900, 1100, 1500, 1600]) {
    clock.t += 1000;
    report(h);
    flush();
  }
  assert.equal(frame.clientHeight, 1600);
});

test("unchanged heights are dropped and reports in one frame apply once", () => {
  const { frame, report, flush, frames } = mountFrame();
  report(700);
  report(800);
  report(900);
  assert.equal(frames.length, 1, "one apply per animation frame");
  flush();
  assert.equal(frame.clientHeight, 900);
  const queued = frames.length; // the echo-window frame counter
  report(900);
  assert.equal(frames.length, queued, "an unchanged height schedules nothing");
});

// A fake page that reports content(clientHeight) `latency` ms after each change of the frame height.
function echoPage(m, content, latency, period) {
  let seen = m.frame.clientHeight, due = -1;
  return (t) => {
    if (m.frame.clientHeight !== seen) { seen = m.frame.clientHeight; due = t + latency; }
    if (t === due) m.report(content(seen));
  };
}

for (const [name, latency, period] of [["60 Hz", 16, 16], ["30 Hz", 80, 33]]) {
  test(`a +16px echo loop stops well below the clamp at ${name}`, () => {
    const m = mountFrame();
    m.report(1000);
    m.run(20000, period, echoPage(m, (h) => h + 16, latency, period));
    assert.ok(m.frame.clientHeight < 2000, `frame ran away to ${m.frame.clientHeight}px`);
  });

  test(`a 110vh proportional loop stops well below the clamp at ${name}`, () => {
    const m = mountFrame();
    m.report(1000);
    m.run(20000, period, echoPage(m, (h) => Math.round(h * 1.1), latency, period));
    assert.ok(m.frame.clientHeight < 2000, `frame ran away to ${m.frame.clientHeight}px`);
  });
}

test("a CSS-transition burst of taller reports ends at the final height", () => {
  const m = mountFrame();
  m.report(1000);
  m.run(100, 16);
  let h = 1000;
  m.run(300, 16, (t) => { if (t % 16 === 0) m.report((h += 20)); });
  m.run(2000, 16);
  assert.equal(m.frame.clientHeight, h);
});

test("Load-more steps of equal size 1 s apart all apply", () => {
  const m = mountFrame();
  m.report(1000);
  for (let i = 1; i <= 10; i++) {
    m.run(1000, 16);
    m.report(1000 + 800 * i);
    m.run(16, 16);
    assert.equal(m.frame.clientHeight, 1000 + 800 * i);
  }
});

test("a runaway stops growing and a later user-driven report resumes", () => {
  const m = mountFrame();
  m.report(1000);
  m.run(5000, 16, echoPage(m, (h) => h + 16, 16, 16));
  const stuck = m.frame.clientHeight;
  m.run(2000, 16);
  assert.equal(m.frame.clientHeight, stuck, "no further growth once confirmed");
  m.report(stuck + 800);
  m.run(32, 16);
  assert.equal(m.frame.clientHeight, stuck + 800);
});

test("a resize that changes nothing does not reset the echo window", () => {
  const m = mountFrame();
  m.report(1000);
  m.run(500, 16); // the window after the first resize is over
  m.report(1100);
  m.report(1000); // same frame: the write is a no-op
  m.flush();
  for (let i = 1; i <= 4; i++) {
    m.clock.t += 10;
    m.report(1000 + 16 * i);
    m.flush();
  }
  assert.equal(m.frame.clientHeight, 1000 + 16 * 4, "the first taller report is not an echo");
});

const sid = "11111111-1111-1111-1111-111111111111";
const lastResult = (m) => m.replies.filter((r) => r.type === "result").at(-1);

test("admin.open: a granted target moves the window and the page gets {ok} only", async () => {
  const m = mountFrame();
  await m.open({ screen: "form.submission", item: sid });
  assert.deepEqual(m.seen.posted, [{ op: "admin.open", screen: "form.submission", id: sid }]);
  assert.deepEqual(m.seen.assigned, ["/admin/x"]);
  assert.deepEqual(lastResult(m).result, { ok: true });
  assert.doesNotMatch(JSON.stringify(m.replies), /\/admin\/x/, "the address never reaches the page");
});

test("admin.open: a refusal toasts and does not move", async () => {
  const error = { code: "permission_denied", message: "That item no longer exists or you cannot open it." };
  const m = mountFrame({ reply: { ok: false, error }, status: 403 });
  await m.open({ screen: "entity.edit", item: sid });
  assert.deepEqual(m.seen.assigned, []);
  assert.deepEqual(m.seen.toasts, [{ kind: "error", message: error.message }]);
  assert.deepEqual(lastResult(m).result, { ok: false, error });
});

test("admin.open: other failures are not shown as the refusal", async () => {
  const error = { code: "permission_denied", message: "That item no longer exists or you cannot open it." };
  for (const opts of [{ status: 401, reply: { ok: false, error } }, { status: 500, reply: { ok: false } }, { status: 404, json: false }, { status: 403, json: false }, { status: 429, reply: { error: "slow down" } }]) {
    const m = mountFrame(opts);
    await m.open({ screen: "entity.edit", item: sid });
    assert.deepEqual(m.seen.assigned, [], String(opts.status));
    assert.deepEqual(m.seen.toasts, [], String(opts.status));
    assert.match(lastResult(m).error, new RegExp(`\\(${opts.status}\\)`));
  }
});

test("admin.open: a wrong nonce, no click, an unknown screen or an off-site address do nothing", async () => {
  let m = mountFrame();
  await m.open({ screen: "entity.edit", item: sid }, "bad");
  assert.equal(m.seen.fetches, 0);
  assert.equal(m.replies.filter((r) => r.type === "result").length, 0);

  m = mountFrame({ active: false });
  await m.open({ screen: "entity.edit", item: sid });
  assert.equal(m.seen.fetches, 0);
  assert.match(lastResult(m).error, /click/);

  m = mountFrame();
  await m.open({ screen: "settings", item: sid });
  assert.equal(m.seen.fetches, 0);
  assert.equal(lastResult(m).error, "unknown screen");

  for (const url of ["//evil.example/x", "/\\evil.example", "https://evil.example/x"]) {
    m = mountFrame({ reply: { ok: true, url } });
    await m.open({ screen: "entity.edit", item: sid });
    assert.deepEqual(m.seen.assigned, []);
  }
});

test("download: a 200 saves the file named by core's header and the page gets {ok} only", async () => {
  const m = mountFrame({ disp: 'attachment; filename="export.csv"' });
  await m.download({ path: "/export", query: { month: "2026-12" } });
  assert.deepEqual(m.seen.posted, [{ op: "download", path: "/export", query: { month: "2026-12" } }]);
  assert.deepEqual(m.seen.clicks, [{ name: "export.csv", href: "blob:x" }]);
  m.run(1, 1000);
  assert.deepEqual(m.seen.revoked, [], "the URL outlives the next tick");
  m.run(60000, 1000);
  assert.deepEqual(m.seen.revoked, ["blob:x"]);
  assert.deepEqual(lastResult(m).result, { ok: true });
  assert.doesNotMatch(JSON.stringify(m.replies), /blob:/, "the object URL never reaches the page");
});

test("download: an RFC 2231 name is decoded, a missing header falls back to download", async () => {
  let m = mountFrame({ disp: "attachment; filename*=UTF-8''r%C3%A9sum%C3%A9.pdf" });
  await m.download({ path: "/export" });
  assert.equal(m.seen.clicks[0].name, "r\u00e9sum\u00e9.pdf");
  m = mountFrame();
  await m.download({ path: "/export" });
  assert.equal(m.seen.clicks[0].name, "download");
});

test("download: core's refusal toasts and saves nothing", async () => {
  const error = { code: "permission_denied", message: "This file could not be downloaded." };
  const m = mountFrame({ reply: { ok: false, error }, status: 403 });
  await m.download({ path: "/export" });
  assert.deepEqual(m.seen.clicks, []);
  assert.deepEqual(m.seen.toasts, [{ kind: "error", message: error.message }]);
  assert.deepEqual(lastResult(m).result, { ok: false, error });
});

test("download: other failures reject, no click or a bad path does nothing", async () => {
  let m = mountFrame({ status: 500, reply: { ok: false } });
  await m.download({ path: "/export" });
  assert.deepEqual(m.seen.clicks, []);
  assert.match(lastResult(m).error, /\(500\)/);

  m = mountFrame({ active: false });
  await m.download({ path: "/export" });
  assert.equal(m.seen.fetches, 0);
  assert.match(lastResult(m).error, /click/);

  m = mountFrame();
  await m.download({ path: "export" });
  assert.equal(m.seen.fetches, 0);
  await m.download({ path: "/export" }, "bad");
  assert.equal(m.seen.fetches, 0);
});

test("download: one click pays for one download inside the activation window", async () => {
  const m = mountFrame({ disp: 'attachment; filename="export.csv"' });
  await m.download({ path: "/export" });
  await m.download({ path: "/export" });
  assert.equal(m.seen.fetches, 1);
  assert.equal(m.seen.clicks.length, 1);
  assert.match(lastResult(m).error, /one download per click/);
  m.clock.t += 5000;
  await m.download({ path: "/export" });
  assert.equal(m.seen.fetches, 2);
});

test("download: a failed call gives the slot back, a bad path never takes it", async () => {
  const m = mountFrame({ status: 500, reply: { ok: false }, disp: 'attachment; filename="export.csv"' });
  await m.download({ path: "export" });
  assert.equal(m.seen.fetches, 0);
  await m.download({ path: "/export" });
  assert.match(lastResult(m).error, /\(500\)/);
  m.setStatus(403);
  await m.download({ path: "/export" });
  assert.equal(m.seen.fetches, 2);
  m.setStatus(200);
  await m.download({ path: "/export" });
  assert.equal(m.seen.fetches, 3);
  assert.equal(m.seen.clicks.length, 1);
});

test("download: a slow call that fails late does not give back a newer call's slot", async () => {
  let release;
  const wait = new Promise((r) => { release = r; });
  const m = mountFrame({ disp: 'attachment; filename="export.csv"', steps: (n) => (n === 0 ? { wait, status: 500 } : {}) });
  const a = m.download({ path: "/export" });
  m.clock.t += 6000;
  await m.download({ path: "/export" });
  assert.equal(m.seen.clicks.length, 1);
  release();
  await a;
  m.clock.t += 1000;
  await m.download({ path: "/export" });
  assert.equal(m.seen.fetches, 2);
  assert.equal(m.seen.clicks.length, 1);
  assert.match(lastResult(m).error, /one download per click/);
});

test("growth inside the echo window after a runaway is applied by the retry", () => {
  const m = mountFrame();
  m.report(1000);
  m.run(1500, 16, echoPage(m, (h) => h + 16, 16, 16)); // trips the guard
  m.run(5000, 16); // the retry chain is spent, the frame is settled
  const stuck = m.frame.clientHeight;
  m.report(stuck + 800);
  m.run(16, 16); // outside the window: applied, a new window opens
  const grown = m.frame.clientHeight;
  assert.equal(grown, stuck + 800);
  for (let i = 1; i <= 4; i++) { // fast growth inside the window freezes the frame
    m.clock.t += 10;
    m.report(m.frame.clientHeight + 100);
    m.flush();
  }
  m.run(300, 16); // the trailing apply writes the latest height and opens a window
  const trailed = m.frame.clientHeight;
  m.report(trailed + 600); // real growth right after that write: dropped as an echo
  m.run(16, 16);
  assert.equal(m.frame.clientHeight, trailed, "dropped inside the echo window");
  m.run(2000, 16);
  assert.equal(m.frame.clientHeight, trailed + 600, "applied by the retry");
});

for (const period of [16, 33]) {
  test(`a burst of taller reports of any length settles at the final height at ${period} ms`, () => {
    for (let len = 1; len <= 40; len++) {
      const m = mountFrame();
      m.report(1000);
      m.run(100, period);
      let h = 1000, n = 0;
      m.run(len * period, period, (t) => { if (t % period === 0 && n++ < len) m.report((h += 20)); });
      m.run(6000, period);
      assert.equal(m.frame.clientHeight, h, `burst of ${len}`);
    }
  });
}
