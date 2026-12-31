"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
require("../ui/shared/util.js");
const D = require("../ui/features/diagnostics/logic.js");

test("local status distinguishes a configured listener, server and per-node health", function () {
  const state = { channel: "daily", running: false, port: 27890, mode: "rule", node: "stale", tunEnabled: true, tunStack: "mixed", dnsMode: "fake-ip" };
  let html = D.localHTML(state, true);
  assert.match(html, /配置入口/);
  assert.match(html, /127.0.0.1:27890/);
  assert.match(html, /未实测/);
  assert.match(html, /mixed · fake-ip/);
  assert.doesNotMatch(html, /stale/);
  state.running = true;
  state.node = "<img src=x>";
  state.systemProxyStatus = "other";
  state.health = { node: "previous", delayMs: 72, checkedAt: "2026-12-22T08:00:00Z" };
  html = D.localHTML(state, true);
  assert.match(html, /&lt;img/);
  assert.match(html, /系统代理已变更/);
  assert.doesNotMatch(html, /<img|72 ms/);
  state.health.node = state.node;
  assert.match(D.localHTML(state, true), /72 ms/);
  state.server = true;
  state.chainName = "Tokyo";
  state.chainPath = ["A", "B"];
  html = D.localHTML(state, false);
  assert.match(html, /服务器模式不接管/);
  assert.match(html, /Tokyo · A → B/);
  assert.doesNotMatch(html, /模拟分流|72 ms|fake-ip/);
});

test("switching channels aborts old diagnostics and stale reports cannot reappear", async function () {
  const requests = [];
  const root = { innerHTML: "" };
  let tab, choose, preview;
  const PB = {
    state: { core: { running: true } },
    current: () => "diag",
    registerTab: (_, spec) => { tab = spec; },
    setBadge() {}, setChannel() {}, topbar() {},
    mountSeg: (_, cb) => { choose = cb; },
    openRoutePreview: (opt) => { preview = opt.channel; },
    api: (method, path, body, signal) => new Promise(resolve => requests.push({ method, path, body, signal, resolve }))
  };
  vm.runInNewContext(fs.readFileSync(require.resolve("../ui/features/diagnostics/page.js"), "utf8"), {
    PB, window: { PBDiag: D }, document: { getElementById: () => null }, AbortController
  });
  const flush = () => new Promise(resolve => setImmediate(resolve));
  tab.enter(root);
  choose("daily");
  assert.equal(requests[0].signal.aborted, true);
  assert.equal(requests[1].signal.aborted, true);
  assert.equal(requests[3].body.channel, "daily");
  requests[2].resolve({ channel: "daily", running: true, node: "Tokyo", mode: "rule" });
  requests[3].resolve({ channel: "daily", exitIp: "192.0.2.2", items: [] });
  requests[0].resolve({ channel: "ai", running: true, node: "old" });
  requests[1].resolve({ channel: "ai", exitIp: "192.0.2.1", items: [] });
  await flush();
  assert.match(root.innerHTML, /Tokyo/);
  assert.match(root.innerHTML, /192\.0\.2\.2/);
  assert.doesNotMatch(root.innerHTML, /old|192\.0\.2\.1/);
  root.onclick({ target: { closest: sel => sel === "[data-act='preview']" } });
  assert.equal(preview, "daily");
  tab.onSSE({ type: "sync" });
  requests[4].resolve({ channel: "daily", running: true, node: "Singapore", mode: "rule" });
  await flush();
  assert.match(root.innerHTML, /Singapore/);
  assert.doesNotMatch(root.innerHTML, /Tokyo|192\.0\.2\.2/);
  PB.state.core.running = false;
  tab.onCore();
  assert.equal(requests.length, 6);
  assert.match(requests[5].path, /local=1/);
  requests[5].resolve({ channel: "daily", running: false, port: 3000 });
  await flush();
  assert.match(root.innerHTML, /内核已停止/);
  assert.doesNotMatch(root.innerHTML, /Singapore|192\.0\.2\.2/);
  PB.state.core.running = true;
  tab.onCore();
  tab.leave();
  assert.equal(requests.at(-1).signal.aborted, true);
  assert.equal(requests.at(-2).signal.aborted, true);
});
