"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
require("../ui/util.js");
const T = require("../ui/tools-logic.js");

test("app route filters keep configured and running rows", function () {
  const apps = [
    { id: "a", name: "Windsurf", exeName: "Windsurf.exe", policy: "dedicated", running: true },
    { id: "b", name: "Discord", exeName: "Discord.exe", policy: "default", running: true },
    { id: "c", name: "Notes", exeName: "Notes.exe", policy: "direct", running: false }
  ];
  assert.equal(T.filterApps(apps, "disc", "all").length, 1);
  assert.equal(T.filterApps(apps, "", "configured").length, 2);
  assert.equal(T.filterApps(apps, "", "running").length, 2);
  const html = T.pageHTML([], { routing: true, apps: apps, tun: { enabled: false, serviceInstalled: false }, filter: "all" });
  assert.match(html, /TUN|免 TUN/);
  assert.match(html, /Windsurf/);
  assert.match(html, /常用 AI 工具/);
  assert.equal(html.includes("backdrop-filter"), false);
  assert.match(html, /id="route-filter"/);
  assert.match(html, /data-v="all"/);
  assert.match(html, /data-v="configured"/);
  assert.match(html, /data-v="running"/);
  assert.match(html, /seg-thumb/);
  assert.match(html, /data-v="dedicated"/);
  var payload = T.routePayload({ id: "windsurf", name: "Windsurf", exeName: "Windsurf.exe", appRoot: "C:\\Program Files\\Windsurf", matchMode: "dir" }, "proxy");
  assert.equal(payload.exeName, "Windsurf.exe");
  assert.equal(payload.appRoot, "C:\\Program Files\\Windsurf");
  assert.equal(payload.matchMode, "dir");
  assert.equal(payload.policy, "proxy");
  assert.equal(payload.enabled, true);
  var sigA = T.routingSignature({ apps: apps, query: "", filter: "all", tun: { enabled: false } });
  var sigB = T.routingSignature({ apps: apps, query: "disc", filter: "all", tun: { enabled: false } });
  assert.notEqual(sigA, sigB);
});
