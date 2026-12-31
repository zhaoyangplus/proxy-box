"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function mount() {
  const events = {}, timers = new Map(), requests = [], streams = [];
  const sheet = { hidden: true, addEventListener() {}, classList: { contains() { return false; } } };
  let next = 0;
  function timer(fn, delay) { timers.set(++next, { fn, delay }); return next; }
  const document = {
    documentElement: { dataset: {}, style: { setProperty() {} }, setAttribute() {} },
    getElementById(id) { return id === "sheet" || id === "sheetCard" ? sheet : null; },
    querySelectorAll() { return []; },
    addEventListener(name, cb) { events[name] = cb; }
  };
  const context = {
    PBUtil: require("../ui/shared/util.js"),
    document, location: {hash: "", pathname: "/"}, history: { replaceState() {} },
    matchMedia() { return { matches: false }; }, addEventListener() {},
    requestAnimationFrame(cb) { cb(); }, setInterval: timer, setTimeout: timer,
    clearInterval(id) { timers.delete(id); }, clearTimeout(id) { timers.delete(id); },
    EventSource: class {
      constructor() { streams.push(this); }
      close() { this.closed = true; }
    },
    fetch(url, opt) {
      requests.push({ url, body: opt.body && JSON.parse(opt.body) });
      return Promise.resolve({ ok: true, text: () => Promise.resolve("{}") });
    }
  };
  context.window = context;
  vm.runInNewContext(fs.readFileSync(path.resolve(__dirname,"../ui/app.js"), "utf8"),context);
  events.DOMContentLoaded();
  return {
    requests, sheet, streams, pb: context.PB,
    send(msg) { streams.at(-1).onmessage({ data: JSON.stringify(msg) }); },
    hide(value) { document.hidden = value; events.visibilitychange(); },
    fire(delay) {
      const matching = [...timers.entries()].filter(([,t]) => t.delay === delay);
      for (const [key, t] of matching) { timers.delete(key); t.fn(); }
      return matching.length;
    }
  };
}

const settle = () => new Promise(resolve => setImmediate(resolve));

test("tray suppresses refreshes and parks only an idle page in the current hide cycle", async () => {
  const a = mount();
  await settle();
  let dirty = true;
  a.pb.registerTab("settings", { enter() {}, keepAlive: () => dirty });
  a.pb.goTab("settings");
  const windowEvent = n => a.send({ type: "window", hidden: n % 2 === 1, sequence: n });
  windowEvent(0);
  const before = a.requests.length;
  windowEvent(1);
  a.hide(true);
  a.send({ type: "sync" });
  assert.equal(a.fire(10000), 0);
  assert.equal(a.fire(30000), 1);
  dirty = false;
  a.sheet.hidden = false;
  assert.equal(a.fire(30000), 1);
  assert.equal(a.requests.length, before);
  a.sheet.hidden = true;
  windowEvent(2);
  a.hide(false);
  windowEvent(1);
  assert.equal(a.fire(30000), 0);
  await settle();
  assert.equal(a.pb.state.hidden, false);
  assert.ok(a.requests.length > before);
  windowEvent(3);
  assert.equal(a.fire(30000), 1);
  assert.deepEqual(a.requests.at(-1), { url: "/api/tray/park", body: {tab:"settings",sequence:3} });
});

test("a background browser tab suspends polling without discarding the document", async () => {
  const a = mount();
  await settle();
  a.hide(true);
  assert.ok(a.streams[0].closed);
  assert.equal(a.fire(10000), 0);
  assert.equal(a.fire(30000), 0);
  a.hide(false);
  assert.equal(a.streams.length, 2);
  assert.equal(a.fire(10000), 1);
  assert.ok(!a.requests.some(r => r.url === "/api/tray/park"));
});
