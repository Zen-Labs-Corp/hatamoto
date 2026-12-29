// Pure upload queue of the media upload screen: batching, two requests in flight,
// retries and the failure list. No DOM and no imports, so node tests it
// (scripts/admin-qa/unit/uploadqueue.test.mjs); js/mediaupload.js wires it to the form.
//
// Exported API:
//   PART_OVERHEAD, REQUEST_OVERHEAD    bytes counted per file part / per request on top of file sizes.
//   planBatches(items, {maxFiles, maxBytes})
//                                      groups items ({size}) in order into batches (arrays of items).
//   outcome(status, json)              "network" | "transient" | "split" | "results" | "refused".
//   formatSize(bytes)                  "48.2 MB" (MiB, like the server limits) or "512 KB".
//   percent(loaded, total)             integer 0..100; 0 while the total is unknown.
//   createQueue({send, reasons, maxFiles, maxBytes, maxInFlight, retries, onChange})
//     reasons {network(), answered(status), failed(status)} -> string: the texts of a failure the server gave
//       no message for. Required: this module holds no English; mediaupload.js reads them with tx.
//     send(files, progress) -> Promise<{status, json}>; it rejects on a network error.
//       progress(loaded, total) may be called any number of times while the request is in flight;
//       a send that takes one argument keeps working.
//     queue.add(files)       appends Files (anything with a size) as pending items.
//     queue.run()            Promise<summary>; resolves when nothing is pending or sending.
//     queue.retryFailed()    re-queues transient failures (attempts reset) and returns run().
//     queue.summary()        {total, done, failed:[{file, reason, transient}], notes:[string],
//                             ids:[id], inFlight, pending, sending}; ids and notes are in pick order.
//                             sending is one {files:[File], size, loaded, total} per request in flight,
//                             in start order (a retry starts again at loaded 0).
//   A batch that fails transiently or answers 413 is retried as single-file requests.
//   onChange(summary) is called after every state change.

export const PART_OVERHEAD = 1024;
export const REQUEST_OVERHEAD = 8192;

const MIB = 1 << 20;

// formatSize is a byte count for people: MB from 1 MiB up, KB below.
export function formatSize(bytes) {
  const b = Math.max(0, bytes || 0);
  return b >= MIB ? `${(b / MIB).toFixed(1)} MB` : `${Math.max(1, Math.round(b / 1024))} KB`;
}

// percent is the share of total already loaded, clamped to 0..100.
export function percent(loaded, total) {
  return total > 0 ? Math.min(100, Math.max(0, Math.floor((loaded / total) * 100))) : 0;
}

const cost = (item) => (item.size || 0) + PART_OVERHEAD;

// planBatches groups items ({size}) in order: <= maxFiles each and under maxBytes;
// an item too big for any batch goes alone.
export function planBatches(items, { maxFiles = 20, maxBytes = Infinity } = {}) {
  const batches = [];
  let cur = [];
  let bytes = REQUEST_OVERHEAD;
  for (const item of items) {
    const c = cost(item);
    if (cur.length && (cur.length >= maxFiles || bytes + c > maxBytes)) {
      batches.push(cur);
      cur = [];
      bytes = REQUEST_OVERHEAD;
    }
    cur.push(item);
    bytes += c;
  }
  if (cur.length) batches.push(cur);
  return batches;
}

// outcome classifies one answer: "network" | "transient" (>=500) | "split" (413) | "results" | "refused".
export function outcome(status, json) {
  if (!status) return "network";
  if (status >= 500) return "transient";
  if (status === 413) return "split";
  if ((status === 200 || status === 422) && Array.isArray(json?.results)) return "results";
  return "refused";
}

export function createQueue({ send, reasons, maxFiles = 20, maxBytes = Infinity, maxInFlight = 2, retries = 2, onChange = () => {} }) {
  const items = [];
  let inFlight = 0;
  let stopped = false;
  let stopReason = "";
  let waiters = [];
  const sending = []; // one record per request in flight

  const summary = () => {
    const done = items.filter((i) => i.state === "done");
    return {
      total: items.length,
      done: done.length,
      failed: items.filter((i) => i.state === "failed").map((i) => ({ file: i.file, reason: i.reason, transient: i.transient })),
      notes: done.map((i) => i.note).filter(Boolean),
      ids: done.map((i) => i.id).filter((id) => id != null),
      inFlight,
      sending: sending.map((r) => ({ files: r.files, size: r.size, loaded: r.loaded, total: r.total || r.size })),
      pending: items.filter((i) => i.state === "pending").length,
    };
  };

  const fail = (item, reason, transient) => {
    item.state = "failed";
    item.reason = reason;
    item.transient = transient;
  };

  const attempt = (batch, status, json, isNetwork) => {
    const reason = json?.errors?.[0] ?? (isNetwork ? reasons.network() : reasons.answered(status));
    for (const item of batch) {
      item.attempts++;
      // A failed multi-file batch is retried file by file, so one bad file cannot sink the others.
      if (batch.length > 1) item.alone = true;
      if (item.attempts <= retries) item.state = "pending";
      else fail(item, reason, true);
    }
  };

  const refuse = (batch, status, json) => {
    const reason = json?.errors?.[0] ?? reasons.failed(status);
    for (const item of batch) fail(item, reason, false);
    for (const item of items) if (item.state === "pending") fail(item, reason, false);
    stopped = true;
    stopReason = reason;
  };

  const settle = (batch, res, thrown) => {
    const status = thrown ? 0 : res?.status;
    const json = thrown ? null : res?.json;
    const kind = outcome(status, json);
    if (kind === "results" && json.results.length !== batch.length) return refuse(batch, status, json);
    if (kind === "network" || kind === "transient") return attempt(batch, status, json, kind === "network");
    if (kind === "split") {
      if (batch.length === 1) return attempt(batch, status, json, false);
      for (const item of batch) {
        item.alone = true;
        item.state = "pending";
      }
      return;
    }
    if (kind === "refused") return refuse(batch, status, json);
    batch.forEach((item, i) => {
      const r = json.results[i] || {};
      if (r.ok) {
        item.state = "done";
        item.id = r.id;
        item.note = r.note;
      } else {
        fail(item, r.error || reasons.failed(status), false);
      }
    });
  };

  // nextBatch takes the next batch from the pending items; files marked "alone" go one by one.
  const nextBatch = () => {
    const pending = items.filter((i) => i.state === "pending");
    if (!pending.length) return null;
    if (pending[0].alone) return [pending[0]];
    const run = [];
    for (const item of pending) {
      if (item.alone) break;
      run.push(item);
    }
    return planBatches(run, { maxFiles, maxBytes })[0];
  };

  const pump = () => {
    while (!stopped && inFlight < maxInFlight) {
      const batch = nextBatch();
      if (!batch) break;
      for (const item of batch) item.state = "sending";
      inFlight++;
      const files = batch.map((i) => i.file);
      const req = { files, size: files.reduce((n, f) => n + (f.size || 0), 0), loaded: 0, total: 0 };
      sending.push(req);
      const progress = (loaded, total) => {
        if (!sending.includes(req)) return; // a late event after the request settled
        req.loaded = loaded;
        req.total = total;
        onChange(summary());
      };
      const done = () => sending.splice(sending.indexOf(req), 1);
      let p;
      try {
        p = Promise.resolve(send(files, progress));
      } catch (e) {
        p = Promise.reject(e);
      }
      p.then(
        (res) => (done(), settle(batch, res, false)),
        () => (done(), settle(batch, null, true)),
      ).then(() => {
        inFlight--;
        pump();
      });
    }
    onChange(summary());
    if (inFlight === 0 && (stopped || !items.some((i) => i.state === "pending"))) {
      // A batch still in flight when the queue stopped may have put its files back to pending.
      if (stopped) for (const item of items) if (item.state === "pending") fail(item, stopReason, false);
      const ws = waiters;
      waiters = [];
      for (const w of ws) w(summary());
    }
  };

  const run = () => {
    stopped = false;
    return new Promise((resolve) => {
      waiters.push(resolve);
      pump();
    });
  };

  return {
    add(files) {
      for (const file of files) items.push({ file, attempts: 0, state: "pending", id: null, note: "", reason: "", transient: false, alone: false });
      onChange(summary());
    },
    run,
    retryFailed() {
      for (const item of items) {
        if (item.state === "failed" && item.transient) {
          item.state = "pending";
          item.attempts = 0;
          item.alone = false;
          item.reason = "";
        }
      }
      return run();
    },
    summary,
  };
}
