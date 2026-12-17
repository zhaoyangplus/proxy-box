"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const util = require("../ui/shared/util.js");

test("site proxy-only explains protection limits and posts its own policy", async () => {
  let sheet;
  let options;
  let changePolicy;
  let saved;
  const fields = {
    ruleType: { value: "exact" },
    ruleHost: { value: "protected.test" },
    rulePolicy: {},
    pinFields: {},
    pinChoices: {},
    pinQuery: {},
    routeChain: {},
    routeChoices: {},
    routePath: {},
    ruleError: {},
    proxyOnlyScope: {}
  };
  const card = { querySelector: (id) => fields[id.slice(1)] };
  global.PB = Object.assign({}, util, {
    state: { core: { mode: "rule" } },
    choiceHTML: function (id, label, items) {
      if (id === "rulePolicy") options = items;
      return "";
    },
    mountChoice: function (field, label, items, update) {
      if (field === fields.rulePolicy) changePolicy = update;
    },
    openSheet: (value) => { sheet = value; },
    api: async (method, path, body) => { saved = { method, path, body }; },
    toast: () => {},
    sitesChanged: () => {}
  });
  require("../ui/features/routing/policy.js");
  const policy = global.PB.policy;
  for (const section of ["sites", "apps"]) {
    assert.match(policy.sections(section), /仅走代理（失败即拒绝）.*进入本机代理.*不保护绕过代理/);
  }
  policy.editSite(null, "", null);
  assert.deepEqual(options.find((item) => item.v === "proxy-only"), { v: "proxy-only", label: "仅走代理（失败即拒绝）" });
  sheet.onMount(card);
  assert.equal(fields.proxyOnlyScope.hidden, true);
  changePolicy("proxy-only");
  assert.equal(fields.proxyOnlyScope.hidden, false);
  assert.equal(fields.pinFields.hidden, true);
  assert.equal(fields.routeChain.hidden, true);
  await sheet.actions[1].fn({}, card);
  assert.deepEqual(saved, { method: "POST", path: "/api/routes/sites", body: { domain: "protected.test", matchMode: "exact", policy: "proxy-only", enabled: true } });
  assert.match(policy.sitesHTML("", [saved.body], null), /仅走代理（失败即拒绝）/);
  delete global.PB;
});
