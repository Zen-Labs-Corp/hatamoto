package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

// hmFormHarness runs hm.js against a tiny fake DOM holding one enhanced form
// (the hosted form page /f/<slug> renders it), submits it, answers the post
// with the JSON in REPLY and prints what replaced the form.
const hmFormHarness = `
const fs = require('fs');
const reply = JSON.parse(process.env.REPLY);
const attrs = JSON.parse(process.env.SCRIPT_ATTRS || '{}');
class El {
  constructor(tag) { this.tagName = tag.toUpperCase(); this.children = []; this.parentNode = null; this.attrs = {};
    this.listeners = {}; this.className = ''; this.textContent = ''; this.elements = {}; }
  getAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  hasAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k); }
  appendChild(c) { c.parentNode = this; this.children.push(c); return c; }
  replaceWith(n) { const p = this.parentNode; p.children[p.children.indexOf(this)] = n; n.parentNode = p; this.parentNode = null; }
  addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); }
  querySelector() { return null; }
  querySelectorAll() { return []; }
  focus() { out.focused = this.className; }
}
const form = new El('form');
form.className = 'hm-form';
form.attrs = { action: '/forms/request-a-quote/submit', 'data-hm-form': 'request-a-quote', method: 'post' };
const main = new El('main');
main.appendChild(form);
global.document = {
  readyState: 'complete', referrer: '',
  currentScript: { getAttribute: k => (k in attrs ? attrs[k] : null) },
  querySelector: () => null,
  querySelectorAll: sel => (sel === 'form.hm-form' ? [form] : []),
  createElement: t => new El(t),
  addEventListener() {}, dispatchEvent() {},
};
global.window = global;
global.CustomEvent = function (n, o) { this.detail = o && o.detail; };
global.location = { href: 'https://site.test/f/request-a-quote', origin: 'https://site.test', search: '', assign(u) { out.assigned = u; } };
global.sessionStorage = { getItem: () => null, setItem() {}, removeItem() {} };
global.FormData = function () { this.forEach = () => {}; };
global.matchMedia = () => ({ matches: true, addEventListener() {} });
global.fetch = url => /\/submit$/.test(url)
  ? Promise.resolve({ ok: true, status: 201, json: () => Promise.resolve(reply) })
  : Promise.resolve({ ok: false, json: () => Promise.resolve({}) });
const out = { text: null, assigned: null };
(0, eval)(fs.readFileSync(process.argv[2], 'utf8'));
(form.listeners.submit || []).forEach(f => f({ preventDefault() {} }));
setTimeout(() => {
  const p = main.children[0];
  if (p !== form) out.text = p.textContent;
  console.log(JSON.stringify(out));
}, 50);
`

func runHMForm(t *testing.T, reply, attrs string) (text string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	harness := filepath.Join(t.TempDir(), "harness.js")
	if err := os.WriteFile(harness, []byte(hmFormHarness), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", harness, filepath.Join("themes", "default", "assets", "js", "hm.js"))
	cmd.Env = append(os.Environ(), "REPLY="+reply, "SCRIPT_ATTRS="+attrs)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := jsonx.Unmarshal([]byte(strings.TrimSpace(string(raw))), &out); err != nil {
		t.Fatalf("output %q: %v", raw, err)
	}
	if out.Text == nil {
		t.Fatalf("the form was not replaced: %s", raw)
	}
	return *out.Text
}

// The hosted form page shows the form's own success message, as the form
// widget does, not one fixed sentence for every form.
func TestHMFormShowsTheFormsSuccessMessage(t *testing.T) {
	t.Parallel()
	got := runHMForm(t, `{"success":true,"message":"Thanks, we will send your quote within two business days.","submission_id":"1"}`, "{}")
	if got != "Thanks, we will send your quote within two business days." {
		t.Errorf("success text = %q, want the form's own message", got)
	}
	if got := runHMForm(t, `{"success":true,"submission_id":"1"}`, "{}"); got != "Thank you, your message has been sent." {
		t.Errorf("without a message the text is %q, want the default", got)
	}
	if got := runHMForm(t, `{"success":true,"submission_id":"1"}`, `{"data-hm-sent":"[fr] Sent"}`); got != "[fr] Sent" {
		t.Errorf("with data-hm-sent the text is %q, want the owner text", got)
	}
}
