/* Loads the comment form, with a fresh per-visitor token, into the placeholder a cached page carries.
   Static mode: from the live origin in the hm-live-origin meta, without cookies. Served mode (no meta):
   from this origin, with cookies, so a signed-in commenter sees their state. The form loads when the
   placeholder nears the viewport. Without JS or on failure the placeholder's link stays. */
(function () {
  'use strict';
  if (!window.fetch || !window.URL) return;
  var meta = document.querySelector('meta[name="hm-live-origin"]');
  var live = meta ? meta.getAttribute('content') : location.origin;
  var creds = meta ? 'omit' : 'same-origin';
  var q = new URLSearchParams(location.search);
  function load(el) {
    var u;
    try { u = new URL(el.getAttribute('data-hm-live-form'), location.href); } catch (e) { return; }
    if (u.origin !== live) return; /* only the configured live origin, or this one */
    ['creply', 'cnotice', 'cerror'].forEach(function (k) { var v = q.get(k); if (v) u.searchParams.set(k, v); });
    fetch(u.href, { credentials: creds, cache: 'no-store' })
      .then(function (r) { return r.ok ? r.text() : null; })
      .then(function (html) {
        if (!html) return;
        var t = document.createElement('template');
        t.innerHTML = html; /* scripts in a template never run */
        /* The theme wraps the form in #hm-comment-form and the fragment brings its own copy, so swap the
           wrapper: replacing only the placeholder would nest a second element with that id. */
        var box = el.closest('#hm-comment-form') || el;
        var parent = box.parentNode;
        var nodes = Array.prototype.slice.call(t.content.children);
        box.replaceWith(t.content);
        /* Themes hook late initialisation (captcha, validation) on this bubbling event. */
        nodes.forEach(function (n) { n.dispatchEvent(new CustomEvent('hm:formloaded', { bubbles: true })); });
        /* A theme's htmx must pick up the swapped form (same origin only: a cross-origin form posts natively). */
        if (!meta && window.htmx && parent) window.htmx.process(parent);
      })
      .catch(function () {});
  }
  var els = document.querySelectorAll('[data-hm-live-form]');
  if (!('IntersectionObserver' in window)) {
    Array.prototype.forEach.call(els, load);
    return;
  }
  var io = new IntersectionObserver(function (entries) {
    entries.forEach(function (e) {
      if (e.isIntersecting) { io.unobserve(e.target); load(e.target); }
    });
  }, { rootMargin: '600px 0px' });
  Array.prototype.forEach.call(els, function (el) { io.observe(el); });
})();
