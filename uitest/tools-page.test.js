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
    contains(other) {
      let current = other;
      while (current) {
        if (current === this) return true;
        current = current.parent;
      }
      return false;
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
  Object.defineProperty(node, "outerHTML", {
    set(html) {
      const parsed = parseFragment(html);
      const parent = this.parent;
      if (!parent) return;
      const index = parent.children.indexOf(this);
      parsed.children.forEach(function (child) { child.parent = parent; });
      parent.children.splice.apply(parent.children, [index, 1].concat(parsed.children));
      this.parent = null;
    }
  });
  return node;
}

function textNode(value) {
  return { textContent: value, children: [], parent: null, tag: "#text" };
}

function matches(el, selector) {
  if (!el || el.tag === "#text") return false;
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
      if (!match[4]) stack.push(node);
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

function card(root, id) {
  return root.querySelectorAll(".tool").find(function (node) {
    return node.getAttribute("data-tid") === id;
  });
}

function switchButton(root, id) {
  const node = card(root, id);
  assert.ok(node, "missing card " + id);
  const button = node.querySelectorAll(".sw").find(function (item) {
    return item.getAttribute("data-act") === "toggle";
  });
  assert.ok(button, "missing switch " + id);
  return button;
}

function flush() {
  return new Promise(function (resolve) { setImmediate(resolve); });
}

test("AI tool switches update in place without leaving the page", async function () {
  const badges = [];
  let release = null;
  const targets = ["cursor", "antigravity", "claude_code", "codex"].map(function (id) {
    return { id: id, enabledByUser: false, running: false, installed: true, settingsPath: "C:\\sandbox\\" + id };
  });
  const PB = {
    state: {
      current: "tools",
      core: { aiDedicatedPort: 27892 },
      snapshot: { targets: targets }
    },
    current() { return this.state.current; },
    registerTab(id, tab) { this.tab = tab; },
    setBadge(key, text) { badges.push([key, text]); },
    api(method, url, body) {
      return new Promise(function (resolve) {
        release = function () {
          PB.state.snapshot = {
            targets: targets.map(function (target) {
              if (target.id !== body.targetId) return Object.assign({}, target);
              return Object.assign({}, target, { enabledByUser: !!body.enabled });
            })
          };
          targets.forEach(function (target) {
            if (target.id === body.targetId) target.enabledByUser = !!body.enabled;
          });
          resolve({ snapshot: PB.state.snapshot, message: body.enabled ? "已开启" : "已关闭" });
        };
      });
    },
    toast() {},
    topbar() {},
    refreshSnapshot() { return Promise.resolve(PB.state.snapshot); },
    copyText() {},
    confirmSheet() {}
  };
  global.window = global;
  global.PB = PB;
  global.PBUtil = require("../ui/util.js");
  global.PBTools = require("../ui/tools-logic.js");
  global.document = {
    activeElement: null,
    addEventListener() {},
    getElementById() { return null; }
  };
  const source = fs.readFileSync(path.join(__dirname, "../ui/tab-tools.js"), "utf8");
  eval(source);
  const root = element("div");
  PB.tab.enter(root);

  const order = ["antigravity", "claude_code", "codex"];
  for (let i = 0; i < order.length; i++) {
    const id = order[i];
    const before = switchButton(root, id);
    assert.equal(before.getAttribute("aria-checked"), "false", id + " starts off");
    assert.equal(before.disabled, false, id + " starts enabled");
    root.onclick({ target: before });
    const pending = switchButton(root, id);
    const pendingCard = card(root, id);
    assert.equal(pending.getAttribute("aria-checked"), "true", id + " checks immediately");
    assert.equal(pendingCard.className.split(/\s+/).indexOf("off") >= 0, false, id + " drops off");
    assert.match(pendingCard.textContent, /AI 通道 :27892/, id + " shows the AI channel");
    assert.deepEqual(badges[badges.length - 1], ["tools", String(i + 1)]);
    assert.equal(card(root, "cursor").className.split(/\s+/).indexOf("off") >= 0, true);
    release();
    await flush();
    await flush();
    const settled = switchButton(root, id);
    assert.equal(settled.getAttribute("aria-checked"), "true", id + " stays on");
    assert.equal(settled.disabled, false, id + " leaves the busy state");
    assert.match(card(root, id).textContent, /AI 通道 :27892/);
    assert.equal(PB.state.current, "tools");
  }
});
