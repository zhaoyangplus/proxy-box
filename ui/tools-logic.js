(function (root, factory) {
  "use strict";
  var api = factory();
  if (typeof module !== "undefined" && module && module.exports) module.exports = api;
  if (root) root.PBTools = api;
})(typeof window !== "undefined" ? window : globalThis, function () {
  "use strict";

  var ORDER = ["cursor", "antigravity", "claude_code", "codex"];
  var BRANDS = {
    cursor: { name: "Cursor", desc: "AI 代码编辑器", glyph: "C", bg: "linear-gradient(145deg,#3a3a3c,#0b0b0d)", kind: "ide" },
    antigravity: { name: "Antigravity", desc: "Google AI 开发环境", glyph: "A", bg: "linear-gradient(145deg,#6b95ff,#2f5bea)", kind: "ide" },
    claude_code: { name: "Claude Code", desc: "Anthropic 终端编程助手", glyph: "\u2733", bg: "linear-gradient(145deg,#ea946a,#c4623a)", kind: "cli" },
    codex: { name: "Codex", desc: "OpenAI 编程智能体 CLI", glyph: "\u203a_", bg: "linear-gradient(145deg,#1fbf8f,#0d8a66)", kind: "cli" }
  };
  var DISABLED = "未开启托管（保持应用默认设置）";

  function util() {
    var u = globalThis.PBUtil;
    if (!u) throw new Error("ui/util.js must load before tools-logic.js");
    return u;
  }

  function portNumber(port) {
    if (typeof port === "number" && Number.isInteger(port) && port >= 1 && port <= 65535) return port;
    if (typeof port === "string" && /^\d{1,5}$/.test(port)) {
      var n = Number(port);
      if (n >= 1 && n <= 65535) return n;
    }
    return 0;
  }

  function envSnippet(port, platform) {
    var n = portNumber(port);
    if (!n) return "";
    var proxy = "http://127.0.0.1:" + n;
    var host = globalThis.PBUtil;
    var os = host && host.platformOS ? host.platformOS(platform) : "windows";
    if (os === "windows") {
      return '$env:HTTP_PROXY="' + proxy + '"; $env:HTTPS_PROXY="' + proxy + '"; $env:NO_PROXY="localhost,127.0.0.1"';
    }
    return 'export HTTP_PROXY="' + proxy + '" HTTPS_PROXY="' + proxy + '" NO_PROXY="localhost,127.0.0.1"';
  }

  function normalizeTarget(id, found) {
    found = found || {};
    var brand = BRANDS[id];
    return {
      id: id,
      name: found.name || brand.name,
      desc: brand.desc,
      glyph: brand.glyph,
      bg: brand.bg,
      kind: brand.kind,
      enabledByUser: !!found.enabledByUser,
      running: !!found.running,
      installed: !!found.installed,
      http2Disabled: !!found.http2Disabled,
      terminalEnvConfigured: !!found.terminalEnvConfigured,
      settingsPath: found.settingsPath == null ? "" : String(found.settingsPath),
      statusText: found.statusText == null ? "" : String(found.statusText)
    };
  }

  function orderedTargets(targets) {
    var byId = Object.create(null);
    (targets || []).forEach(function (target) {
      if (target && ORDER.indexOf(target.id) >= 0) byId[target.id] = target;
    });
    return ORDER.map(function (id) {
      return normalizeTarget(id, byId[id] || {});
    });
  }

  function applyEnabled(targets, id, enabled) {
    return orderedTargets(targets).map(function (target) {
      if (target.id !== id) return target;
      return Object.assign({}, target, { enabledByUser: !!enabled });
    });
  }

  function enabledCount(targets) {
    var n = 0;
    orderedTargets(targets).forEach(function (target) {
      if (target.enabledByUser) n += 1;
    });
    return n;
  }

  function chips(target, port) {
    if (!target || !target.enabledByUser) return [];
    var n = portNumber(port);
    var list = [{ tone: "indigo", text: n ? "AI 通道 :" + n : "AI 通道" }];
    if (target.http2Disabled) list.push({ tone: "green", text: "HTTP/2 已禁用" });
    if (target.terminalEnvConfigured) list.push({ tone: "green", text: "环境变量已写入" });
    var status = String(target.statusText || "").trim();
    if (status) list.push({ tone: "", text: status });
    return list;
  }

  function cardHTML(target, port, busyId) {
    var u = util();
    var on = !!target.enabledByUser;
    var path = target.settingsPath || "";
    var busy = busyId === target.id;
    var stateHTML = on
      ? chips(target, port).map(function (chip) {
        var cls = chip.tone ? " " + u.safeClass(chip.tone) : "";
        return '<span class="pill' + cls + '">' + u.esc(chip.text) + "</span>";
      }).join("")
      : '<span class="caption">' + DISABLED + "</span>";
    var envBtn = target.kind === "cli"
      ? '<button type="button" class="btn sm plain" data-act="env">' + u.ic("terminal") + "复制终端环境变量</button>"
      : "";
    return '<article class="card tool' + (on ? "" : " off") + '" data-tid="' + u.esc(target.id) + '">' +
      '<div class="tool-top">' +
        '<span class="app-ic" style="background:' + target.bg + '">' + u.esc(target.glyph) + "</span>" +
        '<div class="row-main"><div class="tool-name"><span class="card-t">' + u.esc(target.name) + "</span></div>" +
        '<div class="caption"><span class="run-dot' + (target.running ? "" : " off") + '"></span>' +
          (target.running ? "运行中" : "未运行") + " · " + u.esc(target.desc) + "</div></div>" +
        u.sw(on, 'data-act="toggle" aria-label="' + u.esc("托管 " + target.name) + '"', busy) +
      "</div>" +
      '<div class="tool-state">' + stateHTML + "</div>" +
      '<div class="path"><span class="mono ellipsis" title="' + u.esc(path) + '">' + (path ? u.esc(path) : "未找到配置路径") + "</span>" +
        '<button type="button" class="ibtn" data-act="copy" title="复制路径" aria-label="复制路径">' + u.ic("copy") + "</button>" +
        '<button type="button" class="ibtn" data-act="dir" title="打开所在目录" aria-label="打开所在目录">' + u.ic("folder") + "</button></div>" +
      '<div class="tool-acts">' +
        '<button type="button" class="btn sm' + (on ? " prominent" : "") + '" data-act="launch">' + u.ic("play") + (target.running ? "重启" : "代理启动") + "</button>" +
        '<button type="button" class="btn sm plain" data-act="shortcut">' + u.ic("desktop") + "创建桌面快捷方式</button>" +
        envBtn +
      "</div></article>";
  }

  function targetSignature(target, port, busyId) {
    var id = target && ORDER.indexOf(target.id) >= 0 ? target.id : "";
    var view = id ? normalizeTarget(id, target) : {
      id: "",
      enabledByUser: false,
      running: false,
      installed: false,
      http2Disabled: false,
      terminalEnvConfigured: false,
      settingsPath: "",
      statusText: ""
    };
    return [
      view.id, view.enabledByUser ? 1 : 0, view.running ? 1 : 0, view.installed ? 1 : 0,
      view.http2Disabled ? 1 : 0, view.terminalEnvConfigured ? 1 : 0, view.settingsPath,
      view.statusText, busyId === view.id ? 1 : 0, portNumber(port)
    ].join("\u0001");
  }

  function toolsSignature(targets, port, busyId) {
    return orderedTargets(targets).map(function (target) {
      return targetSignature(target, port, busyId);
    }).join("\u0002");
  }

  function diffTargets(prev, next, prevPort, nextPort, prevBusyId, nextBusyId) {
    var before = orderedTargets(prev);
    var after = orderedTargets(next);
    var changed = [];
    for (var i = 0; i < after.length; i++) {
      if (targetSignature(before[i], prevPort, prevBusyId) !== targetSignature(after[i], nextPort, nextBusyId)) {
        changed.push(after[i].id);
      }
    }
    return changed;
  }

  function pageHTML(targets, state) {
    state = state || {};
    var view = state.pending ? applyEnabled(targets, state.pending.id, state.pending.enabled) : orderedTargets(targets);
    var tools = '<div class="tools">' + view.map(function (target) {
      return cardHTML(target, state.port, state.busyId);
    }).join("") + "</div>";
    if (!state.routing) return tools;
    return routingHTML(state) + '<h3 class="group-t">常用 AI 工具</h3>' + tools;
  }

  var POLICIES = [
    ["default", "默认"],
    ["dedicated", "专属"],
    ["proxy", "代理"],
    ["direct", "直连"]
  ];

  function filterApps(apps, query, mode) {
    var q = String(query || "").trim().toLowerCase();
    return (apps || []).filter(function (app) {
      if (!app) return false;
      if (mode === "configured" && (!app.policy || app.policy === "default")) return false;
      if (mode === "running" && !app.running) return false;
      if (!q) return true;
      return String(app.name || "").toLowerCase().indexOf(q) >= 0 || String(app.exeName || "").toLowerCase().indexOf(q) >= 0;
    });
  }

  function routingHTML(state) {
    var u = util();
    var tun = state.tun || {};
    var modeText = tun.enabled ? "TUN 全协议接管" : "免 TUN 精准模式";
    var capsule = !tun.serviceInstalled ? "未安装" : (tun.serviceRunning ? "运行中" : "已授权");
    var apps = filterApps(state.apps, state.query, state.filter);
    var rows = apps.map(function (app) {
      var policy = app.policy || "default";
      var segs = u.segHTML("route-" + app.id, POLICIES.map(function (item) {
        return { v: item[0], html: u.esc(item[1]) };
      }), policy, "sm").replace("<div ", '<div data-app="' + u.esc(app.id) + '" ');
      var where = app.matchMode === "name" ? app.exeName : (app.appRoot || app.exeName || "");
      return '<div class="route-row" data-app="' + u.esc(app.id) + '">' +
        '<div class="row-main"><div class="row-title">' + u.esc(app.name || app.exeName || app.id) + "</div>" +
        '<div class="caption"><span class="run-dot' + (app.running ? "" : " off") + '"></span>' +
        (app.running ? "运行中 · " + (app.processCount || 1) + " 个进程" : "未运行") +
        " · " + u.esc(where) + "</div></div>" +
        segs +
        '<button type="button" class="btn sm plain" data-act="remove-route" data-app="' + u.esc(app.id) + '">移除</button></div>';
    }).join("");
    return '<section class="card tun-card"><div class="tool-top"><div class="row-main"><div class="card-t">' + u.esc(modeText) + '</div>' +
      '<div class="caption">三端服务 <span class="pill">' + u.esc(capsule) + "</span></div></div>" +
      u.sw(!!tun.enabled, 'data-act="tun-toggle" aria-label="开启 TUN"', false) + "</div>" +
      '<div class="tool-acts"><button type="button" class="btn sm" data-act="tun-install">安装服务</button>' +
      '<button type="button" class="btn sm plain" data-act="tun-uninstall">卸载服务</button></div></section>' +
      '<section class="card route-card"><div class="route-tools">' +
      '<input class="field" data-act="route-search" placeholder="搜索应用" value="' + u.esc(state.query || "") + '">' +
      '<div class="seg sm"><button type="button" class="seg-btn' + (state.filter !== "configured" && state.filter !== "running" ? " is-active" : "") + '" data-act="route-filter" data-filter="all">全部</button>' +
      '<button type="button" class="seg-btn' + (state.filter === "configured" ? " is-active" : "") + '" data-act="route-filter" data-filter="configured">已配置</button>' +
      '<button type="button" class="seg-btn' + (state.filter === "running" ? " is-active" : "") + '" data-act="route-filter" data-filter="running">运行中</button></div>' +
      '<button type="button" class="btn sm" data-act="route-refresh">刷新进程</button>' +
      '<button type="button" class="btn sm" data-act="route-add">添加应用</button></div>' +
      '<div class="list">' + (rows || '<p class="caption">没有匹配的应用</p>') + "</div></section>";
  }

  function routingSignature(state) {
    state = state || {};
    var tun = state.tun || {};
    var apps = (state.apps || []).map(function (app) {
      return [app && app.id, app && app.name, app && app.exeName, app && app.appRoot, app && app.matchMode, app && app.policy, app && app.enabled ? 1 : 0, app && app.running ? 1 : 0, app && app.processCount || 0].join("\u0001");
    }).join("\u0002");
    return [state.query || "", state.filter || "all", tun.enabled ? 1 : 0, tun.serviceInstalled ? 1 : 0, tun.serviceRunning ? 1 : 0, tun.stack || "", tun.message || "", apps].join("\u0003");
  }

  function routePayload(app, policy) {
    app = app || {};
    var mode = app.matchMode || (app.appRoot ? "dir" : "name");
    return {
      id: app.id || "",
      name: app.name || "",
      exeName: app.exeName || "",
      appRoot: app.appRoot || "",
      matchMode: mode,
      policy: policy,
      enabled: policy !== "default"
    };
  }

  function topbarHTML() {
    var u = util();
    return '<button type="button" class="btn sm cl" id="tlRestore" title="还原全部">' + u.ic("undo") + '<span class="lbl">还原全部</span></button>' +
      '<button type="button" class="btn sm prominent" id="tlSync">' + u.ic("refresh") + "同步已开启</button>";
  }

  return {
    ORDER: ORDER,
    DISABLED: DISABLED,
    portNumber: portNumber,
    envSnippet: envSnippet,
    orderedTargets: orderedTargets,
    applyEnabled: applyEnabled,
    enabledCount: enabledCount,
    chips: chips,
    pageHTML: pageHTML,
    cardHTML: cardHTML,
    filterApps: filterApps,
    routingSignature: routingSignature,
    routePayload: routePayload,
    POLICIES: POLICIES,
    toolsSignature: toolsSignature,
    diffTargets: diffTargets,
    topbarHTML: topbarHTML
  };
});
