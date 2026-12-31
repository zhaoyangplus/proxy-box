"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const util = require("../ui/shared/util.js");
const tools = require("../ui/features/routing/logic.js");

// Mount the sheet with the same action and menu hooks used by the shell.
function fixture(reply, apps = [], sites = []) {
  const fields = {}, calls = [];
  const pb = {
    ...util, state: { appRoutes: apps }, current: () => "monitor",
    registerTab() {}, setBadge() {},
    on(name, fn) { if (name === "sitesChanged") this.loadSites = fn; },
    mountSeg(el, change) { el.choose = change; },
    openMenu(el, options) { el.menu = options; },
    openSheet(options) {
      this.sheet = options;
      fields.form = {};
      for (const [, id] of options.body.matchAll(/ id="([^"]+)"/g)) {
        fields[id] = {
          id, focus() { fields.focused = id; },
          setAttribute(k, v) { this[k] = v; }, removeAttribute(k) { delete this[k]; }
        };
      }
      options.onMount({querySelector: s => s === ".route-preview" ? fields.form : fields[s.slice(1)]});
    },
    api(method, url, body) {
      if (url === "/api/routes/sites") return Promise.resolve({sites});
      assert.equal(method, "POST");
      assert.equal(url, "/api/routes/preview");
      calls.push({...body});
      return reply(body);
    }
  };
  const ctx = vm.createContext({PB: pb, URL, window: {PBTools: tools, PBUtil: util}});
  for (const file of ["policy.js", "preview.js", "page.js"]) {
    vm.runInContext(fs.readFileSync(path.join(__dirname, "../ui/features/routing", file), "utf8"), ctx);
  }
  return {pb, calls, fields, submit: () => fields.form.onsubmit({preventDefault() {}})};
}

test("preview from a connection explains priority, conflicts and uncertainty without rendering user HTML", async () => {
  const {pb, calls, fields} = fixture(async () => ({
    mode: "rule", channel: "ai", port: 27892, running: false, uncertain: true,
    policy: "需进一步确认", host: "api.example.com", process: "editor.exe",
    notes: ["还需完整路径", "<script>alert(1)</script>"],
    matches: [
      {order: 3, state: "shadowed", source: "网站规则", rule: "example.com", policy: "直连", reason: "应用规则优先", conflict: true},
      {order: 1, state: "possible", source: "目录规则", rule: "<img>", policy: "指定节点 · <node>", reason: "缺少路径"},
      {order: 2, state: "hit", source: "应用规则", rule: "editor.exe", policy: "专属通道", reason: "按名称匹配"}
    ]
  }));
  const input = {target: "api.example.com", process: "editor.exe", channel: "ai"};
  pb.openRoutePreview(input);
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(calls, [input]);
  assert.match(pb.sheet.sub, /不联网/);
  const html = fields.routePreviewResult.innerHTML;
  assert.match(html, /专属通道 · 27892 · 规则分流.*内核未运行.*需进一步确认.*指定节点 · &lt;node&gt;/);
  assert.match(html, /优先级.*可能命中.*缺少路径.*预计命中.*按名称匹配.*被覆盖.*策略冲突.*应用规则优先/);
  assert.doesNotMatch(html, /<node>|<script>|<img>/);
  assert.equal(fields.routePreviewRun.disabled, false);
});

test("both toolbars open preview and configured rules supply editable domain and executable shortcuts", async () => {
  const {pb, fields, calls, submit} = fixture(async () => ({mode: "global", policy: "全局代理"}), [
    {name: "编辑器", matchMode: "dir", appRoot: "C:\\App\\", exeName: "edit.exe", enabled: true},
    {name: "无规则", policy: "default", enabled: true, exeName: "skip"},
    {exeName: "curl", exePath: "/usr/bin/curl", enabled: true}
  ], [{domain: "a.test", enabled: true}, {domain: "a.test", enabled: true}, {domain: "b.test", enabled: false}]);
  assert.match(tools.topbarHTML(), /rtPreview.*rtRefresh.*rtAdd/);
  assert.match(tools.topbarHTML(pb.policy.siteActions()), /rtPreview.*siteAdd/);
  await pb.loadSites();
  pb.openRoutePreview();
  const app = fields.routePreviewProcessPick, site = fields.routePreviewTargetPick;
  app.onclick();
  site.onclick();
  assert.deepEqual(Array.from(app.menu.items, i => i.v), ["C:\\App\\edit.exe", "/usr/bin/curl"]);
  assert.equal(site.menu.items.length, 1);
  app.menu.onPick(app.menu.items[0].v);
  site.menu.onPick(site.menu.items[0].v);
  assert.equal(calls.length, 0);
  await submit();
  assert.deepEqual(calls, [{target: "a.test", process: "C:\\App\\edit.exe", channel: "daily"}]);
  assert.match(fields.routePreviewResult.innerHTML, /全局代理/);
  fields.routePreviewChannel.choose("ai");
  assert.equal(fields.routePreviewResult.hidden, true);
  fields.routePreviewTarget.value = "  [::1]:443  ";
  await submit();
  assert.equal(calls[1].target, "[::1]:443");
  assert.equal(calls[1].channel, "ai");
});

test("preview validates inputs and handles server errors without closing the sheet", async () => {
  const {pb, fields, calls, submit} = fixture(async () => { throw new Error("无效目标 <input>"); });
  pb.openRoutePreview();
  for (const target of [" ", " bad host ", "ftp://a.test", "https://name:pw@a.test", "a.test:0", "a.test:65536", "a".repeat(2049),
                        "127.1", "https://2130706433/", "http://0x7f000001", "0177.0.0.1:80"]) {
    fields.routePreviewTarget.value = target;
    await submit();
    assert.equal(fields.routePreviewError.hidden, false);
    assert.equal(fields.focused, "routePreviewTarget");
  }
  fields.routePreviewTarget.value = "localhost";
  fields.routePreviewProcess.value = "a\tb";
  await submit();
  assert.equal(fields.focused, "routePreviewProcess");
  assert.equal(calls.length, 0);
  fields.routePreviewProcess.value = "";
  for (const target of ["localhost", "::", "::1", "127.0.0.1:1234", "https://a.test:443/path?token=secret#fragment"]) {
    fields.routePreviewTarget.value = target;
    await submit();
    assert.equal(calls.at(-1).target, target.split("/path")[0]);
    assert.equal(fields.routePreviewError.textContent, "无效目标 <input>");
    assert.equal(fields.routePreviewRun.disabled, false);
  }
});

test("edits invalidate outdated responses and duplicate submissions are ignored", async () => {
  const first = Promise.withResolvers();
  const {pb, fields, calls, submit} = fixture(({target}) => target === "old.test" ? first.promise : Promise.resolve({mode: "direct", host: target}));
  pb.openRoutePreview();
  fields.routePreviewTarget.value = "old.test";
  const pending = submit();
  await submit();
  assert.equal(calls.length, 1);
  fields.routePreviewTarget.value = "new.test";
  fields.routePreviewTarget.oninput();
  await submit();
  first.resolve({mode: "global", host: "old.test"});
  await pending;
  assert.match(fields.routePreviewResult.innerHTML, /全部直连.*new\.test/);
  assert.doesNotMatch(fields.routePreviewResult.innerHTML, /old\.test/);
});
