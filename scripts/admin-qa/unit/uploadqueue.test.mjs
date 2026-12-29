// Batching, concurrency, retries and the failure list of the media upload queue.
// Run: node --test scripts/admin-qa/unit/uploadqueue.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { createQueue, formatSize, outcome, percent, planBatches } from "../../../backend/web/admin/js/uploadqueue.js";

// English texts, as mediaupload.js builds them with tx
const reasons = { network: () => "Network error.", answered: (s) => `The server answered ${s}.`, failed: (s) => `The upload failed (HTTP ${s}).` };

const files = (n, size = 1024, prefix = "f") => Array.from({ length: n }, (_, i) => ({ name: `${prefix}${i}.jpg`, size }));
const ok = (batch) => ({ status: 200, json: { results: batch.map((f, i) => ({ name: f.name, ok: true, id: f.name + "-id", note: "" })) } });
const tick = () => new Promise((r) => setImmediate(r));

// fakeSend answers with handler(batch, callNumber) and records concurrency.
function fakeSend(handler) {
  const log = { calls: [], live: 0, maxLive: 0 };
  const send = async (batch) => {
    log.calls.push(batch.map((f) => f.name));
    log.live++;
    log.maxLive = Math.max(log.maxLive, log.live);
    try {
      await tick();
      return await handler(batch, log.calls.length);
    } finally {
      log.live--;
    }
  };
  return { send, log };
}

test("planBatches: 45 files make 20/20/5", () => {
  assert.deepEqual(planBatches(files(45)).map((b) => b.length), [20, 20, 5]);
});

test("planBatches: the byte cap splits earlier and the order is kept", () => {
  const items = files(10, 1000);
  const batches = planBatches(items, { maxBytes: 8192 + 3 * 2024 });
  assert.deepEqual(batches.map((b) => b.length), [3, 3, 3, 1]);
  assert.deepEqual(batches.flat(), items);
});

test("planBatches: an item above the cap goes alone", () => {
  const items = [...files(2, 100), { name: "big", size: 1e6 }, ...files(2, 100, "g")];
  const batches = planBatches(items, { maxBytes: 20000 });
  assert.deepEqual(batches.map((b) => b.length), [2, 1, 2]);
  assert.equal(batches[1][0].name, "big");
});

test("outcome classifies answers", () => {
  assert.equal(outcome(0), "network");
  assert.equal(outcome(undefined), "network");
  assert.equal(outcome(502), "transient");
  assert.equal(outcome(413), "split");
  assert.equal(outcome(200, { results: [] }), "results");
  assert.equal(outcome(422, { results: [{}] }), "results");
  assert.equal(outcome(422, { errors: ["x"] }), "refused");
  assert.equal(outcome(403, { errors: ["x"] }), "refused");
});

test("100 files: two in flight, at most 20 per request, all done", async () => {
  const { send, log } = fakeSend(ok);
  const q = createQueue({ reasons, send });
  q.add(files(100));
  const s = await q.run();
  assert.equal(log.maxLive, 2);
  assert.ok(log.calls.every((c) => c.length <= 20));
  assert.equal(s.done, 100);
  assert.equal(s.failed.length, 0);
  assert.equal(s.ids.length, 100);
  assert.equal(s.inFlight, 0);
});

test("a network error is retried file by file", async () => {
  const { send, log } = fakeSend((b, n) => {
    if (n === 1) throw new Error("offline");
    return ok(b);
  });
  const q = createQueue({ reasons, send });
  q.add(files(3));
  const s = await q.run();
  assert.equal(s.done, 3);
  assert.deepEqual(log.calls, [["f0.jpg", "f1.jpg", "f2.jpg"], ["f0.jpg"], ["f1.jpg"], ["f2.jpg"]]);
});

test("a file that always answers 500 fails after 3 attempts with the server reason", async () => {
  const { send, log } = fakeSend((b) => {
    if (b.some((f) => f.name === "bad.jpg")) return { status: 500, json: { files: [], errors: ["Storage is down."] } };
    return ok(b);
  });
  const q = createQueue({ reasons, send });
  q.add([...files(2), { name: "bad.jpg", size: 10 }, ...files(2, 10, "g")]);
  const s = await q.run();
  assert.equal(s.done, 4);
  assert.equal(s.failed.length, 1);
  assert.equal(s.failed[0].file.name, "bad.jpg");
  assert.equal(s.failed[0].transient, true);
  assert.equal(s.failed[0].reason, "Storage is down.");
  assert.equal(log.calls.filter((c) => c.includes("bad.jpg")).length, 3);
});

test("failure reasons without a JSON body", async () => {
  const net = createQueue({ reasons, send: fakeSend(() => { throw new Error("x"); }).send });
  net.add(files(1));
  assert.equal((await net.run()).failed[0].reason, "Network error.");
  const srv = createQueue({ reasons, send: fakeSend(() => ({ status: 503, json: null })).send });
  srv.add(files(1));
  assert.equal((await srv.run()).failed[0].reason, "The server answered 503.");
});

test("413 on a 20-file batch splits it into single sends", async () => {
  const { send, log } = fakeSend((b) => (b.length > 1 ? { status: 413, json: null } : ok(b)));
  const q = createQueue({ reasons, send });
  q.add(files(20));
  const s = await q.run();
  assert.equal(s.done, 20);
  assert.equal(log.calls.length, 21);
  assert.equal(log.calls.slice(1).every((c) => c.length === 1), true);
});

test("a single file answering 413 counts as an attempt", async () => {
  const { send, log } = fakeSend(() => ({ status: 413, json: { errors: ["Too large."] } }));
  const q = createQueue({ reasons, send });
  q.add(files(1));
  const s = await q.run();
  assert.equal(log.calls.length, 3);
  assert.deepEqual([s.failed[0].transient, s.failed[0].reason], [true, "Too large."]);
});

test("a per-file validation error is listed and never retried", async () => {
  const { send, log } = fakeSend((b) => ({
    status: 422,
    json: { results: b.map((f, i) => (i === 1 ? { name: f.name, ok: false, error: "Not an image." } : { name: f.name, ok: true, id: "id" + i, note: i === 2 ? "Cleaned." : "" })) },
  }));
  const q = createQueue({ reasons, send });
  q.add(files(3));
  const s = await q.run();
  assert.equal(log.calls.length, 1);
  assert.equal(s.done, 2);
  assert.deepEqual(s.failed.map((f) => [f.file.name, f.reason, f.transient]), [["f1.jpg", "Not an image.", false]]);
  assert.deepEqual(s.notes, ["Cleaned."]);
});

test("a results count that does not match the batch is a refusal", async () => {
  const { send } = fakeSend(() => ({ status: 200, json: { results: [] } }));
  const q = createQueue({ reasons, send });
  q.add(files(2));
  const s = await q.run();
  assert.equal(s.failed.length, 2);
  assert.equal(s.failed[0].transient, false);
});

test("a refusal fails every pending file and stops", async () => {
  const { send, log } = fakeSend(() => ({ status: 403, json: { files: [], errors: ["Session expired."] } }));
  const q = createQueue({ reasons, send });
  q.add(files(100));
  const s = await q.run();
  assert.equal(s.failed.length, 100);
  assert.ok(s.failed.every((f) => !f.transient && f.reason === "Session expired."));
  assert.equal(log.calls.length, 2);
});

test("retryFailed re-sends only transient failures", async () => {
  let down = true;
  const { send, log } = fakeSend((b) => {
    if (b[0].name === "t.jpg" && down) return { status: 500, json: null };
    if (b[0].name === "v.jpg") return { status: 422, json: { results: [{ name: "v.jpg", ok: false, error: "Not an image." }] } };
    return ok(b);
  });
  const q = createQueue({ reasons, send, maxFiles: 1 });
  q.add([{ name: "t.jpg", size: 1 }, { name: "v.jpg", size: 1 }]);
  let s = await q.run();
  assert.equal(s.failed.length, 2);
  const before = log.calls.length;
  down = false;
  s = await q.retryFailed();
  assert.deepEqual(log.calls.slice(before), [["t.jpg"]]);
  assert.equal(s.done, 1);
  assert.deepEqual(s.failed.map((f) => f.file.name), ["v.jpg"]);
});

test("a batch that fails transiently after a refusal is listed, not lost", async () => {
  const { send } = fakeSend((batch) => {
    if (batch[0].name === "f0.jpg") return { status: 403, json: { files: [], errors: ["Session expired."] } };
    throw new Error("offline");
  });
  const q = createQueue({ reasons, send, maxFiles: 2 });
  q.add(files(4));
  const s = await q.run();
  assert.equal(s.failed.length + s.done, 4);
  assert.equal(s.pending, 0);
  assert.ok(s.failed.every((f) => f.reason === "Session expired."));
});

test("progress: send gets a callback and summary().sending reports bytes", async () => {
  const seen = [];
  const send = async (batch, progress) => {
    progress(50, 100);
    await tick();
    return ok(batch);
  };
  const q = createQueue({ reasons, send, onChange: (s) => seen.push(s) });
  q.add(files(1, 5e6));
  await q.run();
  const mid = seen.map((s) => s.sending[0]).find((r) => r && r.loaded === 50);
  assert.deepEqual({ loaded: mid.loaded, total: mid.total, files: mid.files.length }, { loaded: 50, total: 100, files: 1 });
});

test("progress: a multi-file batch is one sending record", async () => {
  let rec;
  const send = async (batch, progress) => {
    progress(10, 3000);
    await tick();
    return ok(batch);
  };
  const q = createQueue({ reasons, send, onChange: (s) => (rec ||= s.sending[0]) });
  q.add(files(3, 1000));
  await q.run();
  assert.equal(rec.files.length, 3);
  assert.equal(rec.size, 3000);
});

test("progress: sending is empty after the run and late progress is ignored", async () => {
  let cb;
  let calls = 0;
  const send = async (batch, progress) => {
    cb = progress;
    return ok(batch);
  };
  const q = createQueue({ reasons, send, onChange: () => calls++ });
  q.add(files(1));
  const s = await q.run();
  assert.deepEqual(s.sending, []);
  const before = calls;
  cb(5, 10);
  assert.equal(calls, before);
  assert.deepEqual(q.summary().sending, []);
});

test("progress: a retried request starts again at 0", async () => {
  const starts = [];
  let n = 0;
  const send = async (batch, progress) => {
    n++;
    if (n === 1) {
      progress(80, 100);
      return { status: 500, json: null };
    }
    await tick();
    return ok(batch);
  };
  const q = createQueue({
    send,
    reasons,
    onChange: (s) => {
      if (n === 2 && s.sending[0] && !starts.length) starts.push(s.sending[0].loaded);
    },
  });
  q.add(files(1));
  await q.run();
  assert.deepEqual(starts, [0]);
});

test("formatSize and percent", () => {
  assert.equal(formatSize(50_541_363), "48.2 MB");
  assert.equal(formatSize(1000), "1 KB");
  assert.equal(percent(62, 100), 62);
  assert.equal(percent(5, 0), 0);
  assert.equal(percent(150, 100), 100);
});
