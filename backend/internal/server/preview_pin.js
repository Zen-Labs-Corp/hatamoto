(function () {
  "use strict";
  var toggle = document.querySelector("[data-hm-pin-toggle]");
  if (!toggle || !window.fetch) return;
  var API = "/-/preview/";
  var ts = "";
  var pins = [];
  var markers = [];
  var mode = false;
  var layer = document.createElement("div");
  layer.setAttribute("data-hm-pin-layer", "");
  layer.style.cssText = "position:absolute;left:0;top:0;width:0;height:0;z-index:2147483000";
  document.body.appendChild(layer);

  function css(el, props) {
    for (var k in props) el.style[k] = props[k];
    return el;
  }
  function make(tag, props, text) {
    var el = document.createElement(tag);
    if (props) css(el, props);
    if (text != null) el.textContent = text;
    return el;
  }
  function inside(el) {
    return !!(el.closest && (el.closest("[data-hm-pin-layer]") || el.closest("[data-hm-pin-toggle]") || el.closest(".hm-pvsite-bar")));
  }
  function nth(el) {
    var n = 1;
    for (var s = el.previousElementSibling; s; s = s.previousElementSibling) n++;
    return n;
  }
  function selectorFor(el) {
    var parts = [];
    for (var cur = el; cur && cur !== document.documentElement; cur = cur.parentElement) {
      if (cur.id) {
        var id = "#" + CSS.escape(cur.id);
        if (document.querySelectorAll(id).length === 1) {
          parts.unshift(id);
          break;
        }
      }
      if (cur === document.body) {
        parts.unshift("body");
        break;
      }
      parts.unshift(cur.tagName.toLowerCase() + ":nth-child(" + nth(cur) + ")");
    }
    return parts.join(" > ");
  }
  function clamp(v) {
    return v < 0 ? 0 : v > 1 ? 1 : v;
  }
  function find(sel) {
    try {
      return sel ? document.querySelector(sel) : null;
    } catch (e) {
      return null;
    }
  }
  function place(m) {
    var el = find(m.pin.selector);
    var x, y;
    if (el) {
      var r = el.getBoundingClientRect();
      x = r.left + window.pageXOffset + r.width * m.pin.x;
      y = r.top + window.pageYOffset + r.height * m.pin.y;
    } else {
      var d = document.documentElement;
      x = d.scrollWidth * m.pin.x;
      y = d.scrollHeight * m.pin.y;
    }
    css(m.btn, { left: Math.round(x) - 12 + "px", top: Math.round(y) - 12 + "px" });
  }
  function addMarker(pin) {
    var btn = make("button", {
      position: "absolute", width: "24px", height: "24px", borderRadius: "50%", border: "2px solid #fff",
      background: "#c2410c", color: "#fff", font: "600 12px/1 sans-serif", padding: "0", cursor: "pointer"
    }, String(pin.seq));
    btn.type = "button";
    btn.setAttribute("aria-label", "Comment " + pin.seq + " by " + pin.name);
    var note = make("div", {
      position: "absolute", left: "28px", top: "0", width: "220px", padding: "8px", background: "#fff",
      color: "#111", border: "1px solid #888", borderRadius: "6px", font: "13px/1.4 sans-serif",
      textAlign: "left", display: "none", whiteSpace: "pre-wrap", overflowWrap: "anywhere"
    });
    note.appendChild(make("strong", null, pin.name));
    note.appendChild(make("div", { marginTop: "4px" }, pin.body));
    btn.appendChild(note);
    btn.addEventListener("click", function (e) {
      e.stopPropagation();
      note.style.display = note.style.display === "none" ? "block" : "none";
    });
    layer.appendChild(btn);
    var m = { pin: pin, btn: btn, note: note };
    markers.push(m);
    place(m);
    return m;
  }
  function focusHash() {
    var h = /^#hm-pin=([0-9a-f-]{36})$/.exec(location.hash);
    if (!h) return;
    for (var i = 0; i < markers.length; i++) {
      if (markers[i].pin.id === h[1]) {
        css(markers[i].btn, { outline: "3px solid #2563eb", outlineOffset: "2px" });
        markers[i].note.style.display = "block";
        markers[i].btn.scrollIntoView({ block: "center", inline: "center" });
        return;
      }
    }
  }
  function load() {
    return fetch(API + "pins?path=" + encodeURIComponent(location.pathname), { credentials: "same-origin" })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (d) {
        if (!d) return;
        ts = d.ts || "";
        pins = d.pins || [];
        pins.forEach(addMarker);
        focusHash();
      })
      .catch(function () {});
  }
  function setMode(on) {
    mode = on;
    toggle.setAttribute("aria-pressed", on ? "true" : "false");
    document.documentElement.style.cursor = on ? "crosshair" : "";
  }

  var pop = null;
  function closePop() {
    if (pop) {
      pop.remove();
      pop = null;
      toggle.focus();
    }
  }
  function field(label, control) {
    var wrap = make("label", { display: "block", marginBottom: "8px" });
    wrap.appendChild(make("span", { display: "block", fontSize: "12px" }, label));
    css(control, { display: "block", width: "100%", boxSizing: "border-box" });
    wrap.appendChild(control);
    return wrap;
  }
  function openPop(target, ev) {
    closePop();
    var r = target.getBoundingClientRect();
    var spot = {
      selector: selectorFor(target),
      x: r.width ? clamp((ev.clientX - r.left) / r.width) : 0,
      y: r.height ? clamp((ev.clientY - r.top) / r.height) : 0
    };
    pop = make("form", {
      position: "absolute", width: "260px", padding: "12px", background: "#fff", color: "#111",
      border: "1px solid #888", borderRadius: "8px", font: "13px/1.4 sans-serif", textAlign: "left",
      left: Math.max(8, Math.min(ev.pageX, document.documentElement.scrollWidth - 280)) + "px",
      top: ev.pageY + 12 + "px"
    });
    pop.setAttribute("role", "dialog");
    pop.setAttribute("aria-label", "New comment");
    var name = make("input"); name.name = "name"; name.required = true; name.maxLength = 100; name.autocomplete = "name";
    var email = make("input"); email.name = "email"; email.type = "email"; email.maxLength = 254; email.autocomplete = "email";
    var body = make("textarea"); body.name = "body"; body.required = true; body.maxLength = 2000; body.rows = 4;
    var trap = make("input", { position: "absolute", left: "-9999px", width: "1px", height: "1px", opacity: "0" });
    trap.name = "website"; trap.tabIndex = -1; trap.autocomplete = "off"; trap.setAttribute("aria-hidden", "true");
    var status = make("p", { margin: "0 0 8px", color: "#b91c1c" });
    status.setAttribute("role", "status");
    var cancel = make("button", { marginRight: "8px" }, "Cancel"); cancel.type = "button";
    var post = make("button", null, "Post"); post.type = "submit";
    pop.appendChild(field("Name", name));
    pop.appendChild(field("Email (optional)", email));
    pop.appendChild(field("Comment", body));
    pop.appendChild(trap);
    pop.appendChild(status);
    var row = make("div", { textAlign: "right" });
    row.appendChild(cancel);
    row.appendChild(post);
    pop.appendChild(row);
    cancel.addEventListener("click", closePop);
    pop.addEventListener("keydown", function (e) { if (e.key === "Escape") closePop(); });
    pop.addEventListener("submit", function (e) {
      e.preventDefault();
      post.disabled = true;
      var form = new URLSearchParams({
        path: location.pathname, selector: spot.selector, x: spot.x, y: spot.y, vw: window.innerWidth,
        name: name.value, email: email.value, body: body.value, website: trap.value, hm_ts: ts
      });
      fetch(API + "pin", {
        method: "POST", credentials: "same-origin",
        headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: form
      }).then(function (resp) {
        if (resp.status !== 201) throw new Error("rejected");
        return resp.json();
      }).then(function (d) {
        addMarker({ id: d.id, seq: d.seq, selector: spot.selector, x: spot.x, y: spot.y, name: name.value, body: body.value });
        closePop();
        setMode(false);
      }).catch(function () {
        status.textContent = "Could not post, try again";
        post.disabled = false;
      });
    });
    layer.appendChild(pop);
    name.focus();
  }

  toggle.addEventListener("click", function () { setMode(!mode); });
  document.addEventListener("click", function (e) {
    if (!mode || !(e.target instanceof Element) || inside(e.target)) return;
    e.preventDefault();
    e.stopPropagation();
    openPop(e.target, e);
  }, true);
  window.addEventListener("resize", function () { markers.forEach(place); });
  window.addEventListener("hashchange", focusHash);
  load();
})();
