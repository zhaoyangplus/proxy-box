"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const monitor = require("../ui/features/monitor/page.js");
const util = require("../ui/shared/util.js");

function connection(id, overrides) {
  return {
    id, host: "app.example.org", port: "443", process: "editor.exe", inbound: "Mixed",
    start: "2026-01-01T09:00:00Z", network: "tcp", chains: ["JP", "PROXY"],
    upload: 2, download: 4, rule: "Match", rulePayload: "", ...overrides
  };
}

test("default rules group unique connection samples by target, application, inbound and channel", () => {
  const active = [
    connection("a"), connection("b", { rule: " FINAL ", host: "APP.example.org" }),
    connection("c", { inbound: "proxybox-ai-dedicated" }), connection("d", { chains: ["DIRECT"] }),
    connection("e", { process: "Browser" }), connection("f", { port: "8443" }),
    connection("g", { host: "other.example.org" }), connection("h", { rule: "" }),
    connection("i", { rule: "Domain", rulePayload: "match" }), connection("j", { rule: "FinalSuffix" })
  ];
  let cache = monitor.capture(monitor.newArchive(), active, 100);
  cache = monitor.capture(cache, active.slice(1).concat(active[1]), 200);
  const records = [...cache.records.values()];
  assert.equal(records.length, active.length);
  const defaults = monitor.groupSamples(records, true);
  assert.equal(defaults.length, 6);
  assert.equal(defaults[0].count, 2);
  assert.equal(defaults[0].active, 1);
  assert.equal(defaults[0].latest.id, "b");
  assert.equal(defaults[0].latest.seenAt, 200);
  assert.equal(records.find(c => c.id === "a").closed, 200);
  assert.equal(active[0].closed, undefined);
  assert.equal(active[0].seenAt, undefined);
});

test("rule hits separate payloads and channels, keep missing rules distinct and never count polls", () => {
  const active = [
    connection("a", { rule: "DomainSuffix", rulePayload: "example.org" }),
    connection("b", { rule: "domainsuffix", rulePayload: "example.org", process: "Browser", host: "news.example.org" }),
    connection("c", { rule: "DomainSuffix", rulePayload: "other.org" }),
    connection("d", { rule: "DomainSuffix", rulePayload: "example.org", chains: ["DIRECT"] }),
    connection("e", { rule: " " }), connection("f")
  ];
  let cache = monitor.newArchive();
  for (let i = 0; i < 12; i++) cache = monitor.capture(cache, active, 100 + i);
  const groups = monitor.groupSamples([...cache.records.values()], false);
  assert.equal(groups.length, 5);
  assert.equal(groups[0].count, 2);
  assert.equal(groups.reduce((n, g) => n + g.count, 0), 6);
  cache = monitor.capture(cache, [connection("a", { start: "2026-01-02T09:00:00Z" })], 200);
  assert.equal(cache.records.size, 7);
});

test("directory matchers stay distinct without storing the original paths", () => {
  const hits = monitor.groupSamples(["r1","r2","r1"].map((ruleId,i) =>
    connection(String(i), { rule:"ProcessPathRegex", ruleId, rulePayload:"" })), false);
  assert.deepEqual(hits.map(g=>g.count), [2,1]);
});

test("bounded archive retains the latest samples and clearing skips still-open identities", () => {
  let cache = monitor.capture(monitor.newArchive(), Array.from({ length: 1200 }, (_, i) => connection("id" + i)), 100);
  assert.equal(cache.records.size, 1000);
  cache = monitor.capture(cache, [connection("new"), connection("id0"), connection("")], 200);
  assert.equal(cache.records.size, 1000);
  assert.equal([...cache.records.values()].filter(c => !c.closed).length, 2);
  monitor.clearArchive(cache);
  assert.equal(cache.records.size, 0);
  assert.equal(cache.ignored.size, 2);
  cache = monitor.capture(cache, [connection("new"), connection("next")], 300);
  assert.deepEqual([...cache.records.values()].map(c => c.id), ["next"]);
  assert.equal(cache.ignored.size, 1);
  cache = monitor.capture(cache, [], 400);
  assert.equal(cache.ignored.size, 0);
  assert.equal([...cache.records.values()][0].closed, 400);
});

test("simulation accepts plain hosts and addresses, only valid domains can become website rules", () => {
  for (const host of ["news.example.org", "EXAMPLE.org.", "xn--fsq.org"]) assert.equal(monitor.targetKind(host), "site", host);
  for (const host of ["::1", "2001:db8::2", "127.0.0.1"]) assert.equal(monitor.targetKind(host), "ip", host);
  assert.equal(monitor.targetKind("localhost"), "local");
  for (const host of ["", "bad", "bad..org", "10.20.30.256", ":::", "192.168.0.1:80", "https://example.org", "<img>.example.org"])
    assert.equal(monitor.targetKind(host), "", host);
});

// Drive the actual tab and one polling cycle at a time, with no network or DOM dependencies.
function mount() {
  const elements = {};
  const element = key => elements[key] ||= { id: key, dataset: {}, querySelectorAll() { return []; } };
  const root = { querySelector: element };
  let timer, current = "monitor", data = [];
  const PB = {
    state: { core: { running: true } }, current: () => current,
    esc: util.esc, nodeLabel: util.esc, ic: util.ic, fmt: { bytes: n => n + " B" },
    segHTML: util.segHTML, choiceHTML: () => "", topbar() {},
    mountSeg(_, fn) { this.view = fn; },
    mountChoice(_, title, items, fn) { this.scope = fn; },
    openSheet(cfg) { this.sheet = cfg; },
    openRoutePreview(cfg) { this.preview = cfg; },
    policy: { editSite(_, host) { PB.site = host; } },
    registerTab(_, tab) { this.tab = tab; },
    on(_, fn) { this.navigate = fn; },
    async api() { return { connections: data, uploadTotal: 5, downloadTotal: 8 }; }
  };
  const doc = { addEventListener() {}, getElementById: id => id === "livePreview" ? null : element(id) };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, "../ui/features/monitor/page.js"), "utf8"), {
    PB, document: doc, URL, performance,
    setTimeout(fn) { timer = fn; }, clearTimeout() { timer = null; }
  });
  const flush = () => new Promise(resolve => setImmediate(resolve));
  return {
    PB, element, html: () => element("#connectionRows").innerHTML,
    click(selector, dataset = {}) {
      root.onclick({ target: { closest: name => name === selector ? { dataset } : null } });
    },
    async enter(snapshot) {
      data = snapshot;
      current = "monitor";
      PB.tab.enter(root);
      await flush();
    },
    leave() { PB.tab.leave(); current = "settings"; PB.navigate(); },
    async tick(snapshot) { data = snapshot; timer(); await flush(); },
    async pause() { element("pauseMonitor").onclick(); await flush(); }
  };
}

test("the monitor preserves samples through pause and navigation, drills into filtered hits and clears on stop", async () => {
  const page = mount();
  const { PB, element, html, click } = page;
  const c = connection("a", { inbound: "proxybox-ai-dedicated", process: "<editor>" });
  const other = connection("b", { rule: "", chains: ["DIRECT"] });
  await page.enter([c, other]);
  PB.view("defaults");
  assert.match(html(), /1 次/);
  assert.match(html(), /&lt;editor&gt;/);
  assert.doesNotMatch(html(), /<editor>|未知规则/);
  click("[data-site]", { site: "0" });
  assert.equal(PB.site, c.host);
  await page.pause();
  await page.pause();
  page.leave();
  await page.enter([c, other]);
  await page.tick([c, connection("c", { inbound: c.inbound, process: c.process })]);
  PB.view("hits");
  assert.match(html(), /未知规则/);
  assert.match(html(), /2 次/);
  PB.scope("日常");
  assert.doesNotMatch(html(), /未知规则/);
  element("input").value = "editor";
  element("input").oninput();
  click("[data-row]", { row: "0" });
  assert.equal(element("#resultCount").textContent, "2 条样本");
  click("[data-row]", { row: "0" });
  assert.match(PB.sheet.body, /最近采样/);
  assert.equal(PB.sheet.actions.find(a => a.label === "模拟分流").fn(), false);
  assert.deepEqual({ ...PB.preview }, { target: c.host, process: c.process, channel: "ai" });
  click("#connBack");
  click("#clearHistory");
  await page.tick([c]);
  assert.equal(element("#resultCount").textContent, "0 组");
  PB.view("recent");
  PB.scope("");
  element("input").value = "";
  element("input").oninput();
  assert.match(html(), /未知规则/);
  await page.tick([connection("d")]);
  PB.view("defaults");
  assert.match(html(), /1 次/);
  PB.state.core.running = false;
  PB.tab.onCore();
  assert.equal(element("#resultCount").textContent, "0 组");
  PB.view("recent");
  assert.equal(element("#resultCount").textContent, "0 条连接");
});

test("detail actions use inbound instead of outbound and hide unsupported actions", async () => {
  const { PB, click, enter } = mount();
  await enter([connection("a", { host: "::1", chains: ["JP", "🤖 AI-IDE"] }), connection("b", { host: "bad..org" })]);
  click("[data-row]", { row: "0" });
  assert.deepEqual(Array.from(PB.sheet.actions, a => a.label), ["关闭", "模拟分流"]);
  PB.sheet.actions[1].fn();
  assert.equal(PB.preview.channel, "daily");
  click("[data-row]", { row: "1" });
  assert.deepEqual(Array.from(PB.sheet.actions, a => a.label), ["关闭"]);
});
