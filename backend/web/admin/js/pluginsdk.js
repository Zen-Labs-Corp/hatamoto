// Client for plugin admin pages: <script src="/plugin-ui/_sdk/bridge.js"></script>
// Defines window.hatamoto:
//   hatamoto.ready                     resolves with {plugin, functions, camera, timeZone}
//   hatamoto.timeZone                  the site time zone (IANA name, e.g. "Europe/Berlin"); also in the ready value;
//                                      undefined on a core that predates it
//   hatamoto.route(method, path, body, query)  call one of the plugin's own routes
//                                      -> {status, content_type, body} (body is text)
//   hatamoto.host(fn, args)            call a host function the owner granted
//                                      -> {ok, result|error}   (owner only; an editor's page uses routes)
//   hatamoto.runInputs(values)         hand the run's input values to core's start form (Runs tab)
//                                      -> {ok:true}   (declared inputs only; core starts the run)
//   hatamoto.runInputs(run, inputs)    start the declared run: core asks the owner first, outside the frame
//                                      -> {ok:true, run_id, url} | {ok:false, error}   ("cancelled" when the owner says no)
//                                      Owner only; needs a click in the page just before, else the promise rejects.
//   hatamoto.openAdmin({screen, id})   open a core screen in the admin window: screen "form.submission" (id = submission id)
//                                      or "entity.edit" (id = entity id). Core checks the item and the user's role; the page never
//                                      sees the address. -> {ok:true} | {ok:false, error:{code, message}}
//                                      Needs a click in the page just before, else the promise rejects. Any other screen rejects.
//   hatamoto.download({path, query})   save one of the plugin's own GET routes as a file: core runs the route as the signed-in
//                                      user and serves only a 200 CSV, PDF or JSON attachment of at most the output cap.
//                                      The bytes go to the admin window's download, never to the page.
//                                      -> {ok:true} | {ok:false, error:{code, message}}
//                                      Needs a click in the page just before, else the promise rejects.
//   hatamoto.camera.available          true when the owner granted the camera (also in the ready value)
//   hatamoto.camera.capture()          ask for one photo from the camera (only if the owner granted it)
//                                      -> {ok:true, image:"data:image/jpeg;base64,...", width, height}
//                                         | {ok:false, error:"cancelled"|"denied"|"unavailable"}
//                                      Needs a click in the page just before; without the grant, or without
//                                      the click, the promise rejects with an Error.
//                                      (core shows its own dialog; a person presses Capture; longest side <= 1280px)
//   (automatic) the page's height is reported to the admin, which sizes the frame to it (min 320px, max 20000px);
//   keep content in normal flow and do not size the page to 100vh/100%.
// The page has no network access of its own; this is its only way out.
(() => {
  const pending = new Map();
  let seq = 0;
  let hello;
  let nonce = ""; // the host's greeting carries it; every request echoes it
  const ready = new Promise((resolve) => {
    hello = resolve;
  });

  addEventListener("message", (e) => {
    if (e.source !== parent) return;
    const m = e.data;
    if (!m || m.hm !== 1) return;
    if (m.type === "hello") {
      nonce = m.nonce || "";
      window.hatamoto.camera.available = m.camera === true;
      const timeZone = typeof m.timeZone === "string" ? m.timeZone : undefined;
      window.hatamoto.timeZone = timeZone;
      hello({ plugin: m.plugin, functions: m.functions, camera: m.camera === true, timeZone });
      reportHeight();
    }
    if (m.type === "result" && pending.has(m.id)) {
      const p = pending.get(m.id);
      pending.delete(m.id);
      if (m.error) p.reject(new Error(m.error));
      else p.resolve(m.result);
    }
  });

  // The admin sizes the frame to the page: report the document height (rAF-throttled,
  // only changes) once the host's greeting gave us the nonce. No reply is expected.
  let sizing = false;
  function reportHeight() {
    if (sizing) return; // the host may greet twice
    sizing = true;
    let last = 0;
    let queued = false;
    const post = () => {
      queued = false;
      const height = Math.ceil(document.documentElement.getBoundingClientRect().height);
      if (!height || height === last) return;
      last = height;
      parent.postMessage({ hm: 1, nonce, op: "height", height }, "*");
    };
    const queue = () => {
      if (queued) return;
      queued = true;
      requestAnimationFrame(post);
    };
    if (typeof ResizeObserver === "function") {
      const ro = new ResizeObserver(queue);
      ro.observe(document.documentElement);
      if (document.body) ro.observe(document.body);
    }
    queue();
  }

  function send(msg) {
    return new Promise((resolve, reject) => {
      const id = ++seq;
      pending.set(id, { resolve, reject });
      parent.postMessage({ hm: 1, id, nonce, ...msg }, "*");
    });
  }

  window.hatamoto = {
    ready,
    route: (method, path, body, query) => send({ op: "route", method, path, body, query }),
    host: (fn, args) => send({ op: "host", fn, args }),
    runInputs: (nameOrValues, inputs) => (typeof nameOrValues === "string" ? send({ op: "run.start", run: nameOrValues, inputs }) : send({ op: "inputs", values: nameOrValues })),
    openAdmin: (target) => send({ op: "admin.open", screen: target?.screen, item: target?.id }),
    download: (target) => send({ op: "download", path: target?.path, query: target?.query }),
    camera: { available: false, capture: () => send({ op: "camera.capture" }) },
  };
  parent.postMessage({ hm: 1, op: "ready" }, "*");
})();
