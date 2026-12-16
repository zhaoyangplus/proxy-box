"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

function parseAttrs(raw) {
  const attrs = {};
  const re = /([A-Za-z_:][-A-Za-z0-9_:.]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|(\S+)))?/g;
  let match;
  while ((match = re.exec(raw))) {
    if (match[2] != null) attrs[match[1]] = match[2];
    else if (match[3] != null) attrs[match[1]] = match[3];
    else if (match[4] != null) attrs[match[1]] = match[4];
    else attrs[match[1]] = "";
  }
  return attrs;
}

function element(tag, attrs) {
  const node = {
    tag: tag,
    attrs: attrs || {},
    children: [],
    parent: null,
    className: (attrs && attrs.class) || "",
    get disabled() { return Object.prototype.hasOwnProperty.call(this.attrs, "disabled"); },
    getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
    setAttribute(name, value) {
      this.attrs[name] = String(value);
      if (name === "class") this.className = this.attrs.class;
    },
    closest(selector) {
      let current = this;
      while (current) {
        if (matches(current, selector)) return current;
        current = current.parent;
      }
      return null;
    },
    querySelector(selector) {
      const found = this.querySelectorAll(selector);
      return found.length ? found[0] : null;
    },
    querySelectorAll(selector) {
      const out = [];
      walk(this, function (el) {
        if (el !== node && matches(el, selector)) out.push(el);
      });
      return out;
    }
  };
  Object.defineProperty(node, "textContent", {
    get() {
      return this.children.map(function (child) { return child.textContent || ""; }).join("");
    }
  });
  Object.defineProperty(node, "innerHTML", {
    set(html) {
      const parsed = parseFragment(html);
      this.children = parsed.children;
      this.children.forEach(function (child) { child.parent = node; });
    }
  });
  return node;
}

function textNode(value) {
  return { textContent: value, children: [], parent: null, tag: "#text" };
}

function matches(el, selector) {
  if (!el || el.tag === "#text") return false;
  if (selector.indexOf(" ") >= 0) {
    const parts = selector.split(/\s+/);
    if (!matches(el, parts[parts.length - 1])) return false;
    let p = el.parent;
    while (p) {
      if (matches(p, parts[0])) return true;
      p = p.parent;
    }
    return false;
  }
  if (selector.charAt(0) === "#") {
    return el.getAttribute("id") === selector.slice(1);
  }
  if (selector.charAt(0) === ".") {
    return el.className.split(/\s+/).indexOf(selector.slice(1)) >= 0;
  }
  const attr = /^\[([A-Za-z0-9_:-]+)(?:='([^']*)'|="([^"]*)")?\]$/.exec(selector);
  if (!attr) return false;
  if (attr[2] == null && attr[3] == null) return el.getAttribute(attr[1]) != null;
  return el.getAttribute(attr[1]) === (attr[2] != null ? attr[2] : attr[3]);
}

function walk(node, visit) {
  (node.children || []).forEach(function (child) {
    if (child.tag === "#text") return;
    visit(child);
    walk(child, visit);
  });
}

function parseFragment(html) {
  const root = element("fragment");
  const stack = [root];
  const re = /<!--[\s\S]*?-->|<\/([A-Za-z0-9]+)>|<([A-Za-z0-9]+)([^>]*?)(\/)?\s*>|([^<]+)/g;
  let match;
  while ((match = re.exec(html))) {
    if (match[1]) {
      const tag = match[1].toLowerCase();
      while (stack.length > 1 && stack[stack.length - 1].tag !== tag) stack.pop();
      if (stack.length > 1) stack.pop();
      continue;
    }
    if (match[2]) {
      const node = element(match[2].toLowerCase(), parseAttrs(match[3] || ""));
      stack[stack.length - 1].children.push(node);
      node.parent = stack[stack.length - 1];
      const selfClose = !!match[4] || node.tag === "input";
      if (!selfClose) stack.push(node);
      continue;
    }
    if (match[5]) {
      const parent = stack[stack.length - 1];
      const text = textNode(match[5]);
      text.parent = parent;
      parent.children.push(text);
    }
  }
  return root;
}

function flush() {
  return new Promise(function (resolve) { setImmediate(resolve); });
}

test("app routing page updates policy, badge, and TUN toggle in place", async function () {
  const badges = [];
  const calls = [];
  const segCallbacks = new Map();
  let apps = [
    { id: "cursor", name: "Cursor", exeName: "Cursor.exe", appRoot: "C:\\Apps\\Cursor", matchMode: "dir", policy: "default", enabled: false, running: true, processCount: 2 },
    { id: "chrome", name: "Chrome", exeName: "chrome.exe", appRoot: "C:\\Apps\\Chrome", matchMode: "dir", policy: "default", enabled: false, running: true, processCount: 4 }
  ];
  let tun = { enabled: false, serviceInstalled: true, serviceRunning: true, stack: "mixed" };
  let coreRefreshed = 0;

  const PB = {
    state: { current: "tools", appRoutes: [], tun: {} },
    current() { return this.state.current; },
    registerTab(id, tab) { this.tab = tab; },
    setBadge(key, text) { badges.push([key, text]); },
    mountSeg(seg, cb) { segCallbacks.set(seg.getAttribute("data-app") || seg.getAttribute("id"), cb); },
    api(method, url, body) {
      calls.push([method, url, body]);
      if (url === "/api/apps/discover") return Promise.resolve({ ok: true, apps: apps.map(function (a) { return Object.assign({}, a); }) });
      if (url === "/api/tun/status") return Promise.resolve(Object.assign({}, tun));
      if (url === "/api/apps/routes") {
        apps = apps.map(function (a) {
          if (a.id !== body.id) return a;
          return Object.assign({}, a, { policy: body.policy, enabled: body.policy !== "default" });
        });
        return Promise.resolve({ ok: true });
      }
      if (url === "/api/tun/set") {
        tun = Object.assign({}, tun, { enabled: !!body.enabled, active: !!body.enabled });
        return Promise.resolve(Object.assign({}, tun));
      }
      return Promise.resolve({ ok: true });
    },
    refreshCore() { coreRefreshed += 1; return Promise.resolve(); },
    refreshSnapshot() { return Promise.resolve(); },
    toast() {},
    topbar() {},
    confirmSheet(cfg) { if (cfg && cfg.onOk) cfg.onOk(); }
  };

  global.window = global;
  global.PB = PB;
  global.PBUtil = require("../ui/shared/util.js");
  global.PBTools = require("../ui/features/routing/logic.js");
  global.document = {
    activeElement: null,
    addEventListener() {},
    getElementById() { return null; }
  };

  const source = fs.readFileSync(path.join(__dirname, "../ui/features/routing/page.js"), "utf8");
  eval(source);
  const root = element("div");
  PB.tab.enter(root);
  await flush();
  await flush();

  assert.equal(root.querySelectorAll(".route-row").length, 2);
  assert.equal(root.querySelectorAll(".tool").length, 0);

  // Switch Cursor to dedicated policy via mounted segmented control.
  segCallbacks.get("cursor")("dedicated");
  await flush();
  await flush();
  assert.equal(calls.some(function (c) { return c[1] === "/api/apps/routes" && c[2].id === "cursor" && c[2].policy === "dedicated"; }), true);
  assert.deepEqual(badges[badges.length - 1], ["tools", "1"]);

  // Toggle TUN on.
  const sw = root.querySelector(".sw");
  assert.ok(sw);
  root.onclick({ target: sw });
  await flush();
  await flush();
  assert.equal(calls.some(function (c) { return c[1] === "/api/tun/set" && c[2].enabled === true; }), true);
  assert.equal(coreRefreshed, 1);
  assert.match(root.textContent, /TUN 已开启/);
});
