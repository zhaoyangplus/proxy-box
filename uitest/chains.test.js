"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const L = require("../ui/features/chains/logic.js");
require("../ui/shared/util.js");
const O = require("../ui/features/overview/logic.js");
const T = require("../ui/features/routing/logic.js");

const first = { provider: "east", node: "香港 01", udp: false };
const exit = { provider: "west", node: "美国 02", udp: true };

test("chain latency follows the selected target across replacements and deduplicates pending probes", async () => {
  const a = { ...first }, b = { ...first, provider: "west" };
  const probes = [];
  function api(method, path, body) {
    assert.equal(method, "POST");
    assert.equal(path, "/api/nodes/test");
    return new Promise(resolve => probes.push({body, resolve}));
  }
  const pending = L.measure(a, api);
  assert.equal(a.measuring, true);
  await L.measure(a, api);
  const replacement = L.measure(b, api);
  assert.deepEqual(probes.map(p => p.body.provider), ["east", "west"]);
  assert.equal(probes[1].body.nodeName, first.node);
  probes[1].resolve({delayMs: 64});
  await replacement;
  probes[0].resolve({delayMs: 0});
  await pending;
  assert.equal(a.delayError, "未连通");
  assert.equal(b.delayMs, 64);
  assert.equal(b.measuring, false);
  assert.deepEqual(L.payload({name:"测试", hops:[b, exit], udpMode:"auto"}).hops[0], {provider:"west",node:first.node});
});

test("a failed node probe can be retried without carrying its old delay forward", async () => {
  const node = { ...exit, delayMs: 128 };
  await L.measure(node, async () => { throw new Error("offline"); });
  assert.equal(node.delayMs, 0);
  assert.equal(node.delayError, "检测失败");
  await L.measure(node, async () => ({delayMs: 79}));
  assert.equal(node.delayMs, 79);
  assert.equal(node.delayError, "");
});

test("chain picker blocks duplicates and cycles but permits same names on distinct providers", function () {
  assert.match(L.unavailable([first, null], 1, first, "auto"), /入口/);
  assert.match(L.problem([first, exit, first], "auto"), /已用作/);
  assert.equal(L.unavailable([first, null], 1, { ...first, provider: "west" }, "auto"), "");
  assert.equal(L.problem([first, exit], "auto"), "");
  assert.equal(L.suggest([first, exit]), "香港中转 · 美国落地");
  assert.match(L.problem([first, exit], "on"), /UDP/);
  assert.match(L.unavailable([first, null], 1, { ...exit, needsUDP: true }, "auto"), /UDP/);
  assert.match(L.problem([first, null], "auto"), /出口/);
  assert.equal(L.unavailable([first, null], 1, { ...exit, disabled: "节点缺失" }, "auto"), "节点缺失");
});

test("only subscription identities and original node names are posted in hop order", function () {
  const body = L.payload({ name: "  回程  ", hops: [exit, first], udpMode: "off", id: "c1" });
  assert.deepEqual(body, {
    id: "c1",
    name: "回程",
    udpMode: "off",
    hops: [
      { provider: "west", node: "美国 02" },
      { provider: "east", node: "香港 01" }
    ]
  });
});

test("overview and app rules escape the chain label and react to a missing hop", function () {
  const list = { currentSelect: "PB-CHAIN-demo", chainName: "<img src=x>", chainPath: ["<script>", "USA"] };
  const failed = { ...list, chainIssue: "节点缺失" };
  assert.notEqual(O.listSignature(list), O.listSignature(failed));
  const html = O.pageHTML({ daily: O.channelTile("daily", failed, true, 27890) });
  assert.match(html, /节点缺失/);
  assert.match(html, /&lt;script&gt;/);
  assert.doesNotMatch(html, /<img|PB-CHAIN-demo/);
  const tools = T.pageHTML([], {
    apps: [{ id: "app", exeName: "editor", policy: "chain", chainName: list.chainName, enabled: true }],
    tun: {}
  });
  assert.match(tools, /&lt;img/);
  assert.doesNotMatch(tools, /<img/);
});
